package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	capabilitycontract "github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
)

// Reflection applies its candidates one by one. A candidate that is malformed,
// points at something outside the reflection's context, or whose target moved
// on while the model was thinking is rejected on its own; the remaining
// candidates and the watermark still commit. Only infrastructure failures
// (the transaction itself breaking, cancellation) fail the whole reflection.

// ReflectionMalformedCandidate is a proposal array item that could not be
// decoded into its candidate type. It is dropped before planning and reported
// in the reflection result.
type ReflectionMalformedCandidate struct {
	Field  string `json:"field"`
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

var errReflectionSavepointBroken = errors.New("reflection_savepoint_broken")

// decodeReflectionProposalV2Partial keeps the proposal closed (unknown
// top-level keys, wrong containers and a bad header still fail) but decodes
// each candidate array item strictly on its own, dropping the items that do
// not fit their schema. If every candidate item is malformed the proposal
// fails: a broken proposal never becomes a successful no-change.
func decodeReflectionProposalV2Partial(raw []byte) (ReflectionProposalV2, []ReflectionMalformedCandidate, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var top map[string]json.RawMessage
	if err := decoder.Decode(&top); err != nil {
		return ReflectionProposalV2{}, nil, fmt.Errorf("reflection_v2_schema_invalid: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ReflectionProposalV2{}, nil, errors.New("reflection_v2_trailing_payload")
	}
	if top == nil {
		return ReflectionProposalV2{}, nil, errors.New("reflection_v2_schema_invalid: proposal is not an object")
	}
	elementTypes := reflectionProposalArrayFields()
	var malformed []ReflectionMalformedCandidate
	total := 0
	for field, value := range top {
		elementType, isArray := elementTypes[field]
		if !isArray || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		var items []json.RawMessage
		if err := json.Unmarshal(value, &items); err != nil {
			return ReflectionProposalV2{}, nil, fmt.Errorf("reflection_v2_schema_invalid: %s is not an array", field)
		}
		kept := make([]json.RawMessage, 0, len(items))
		for index, item := range items {
			total++
			itemDecoder := json.NewDecoder(bytes.NewReader(item))
			itemDecoder.DisallowUnknownFields()
			if err := itemDecoder.Decode(reflect.New(elementType).Interface()); err != nil {
				malformed = append(malformed, ReflectionMalformedCandidate{Field: field, Index: index, Reason: boundedReflectionReason(err.Error())})
				continue
			}
			kept = append(kept, item)
		}
		top[field] = jsonBytes(kept)
	}
	if total > 0 && len(malformed) == total {
		return ReflectionProposalV2{}, malformed, errors.New("reflection_v2_candidates_all_malformed")
	}
	proposal, err := DecodeReflectionProposalV2(jsonBytes(top))
	if err != nil {
		return ReflectionProposalV2{}, malformed, err
	}
	return proposal, malformed, nil
}

// reflectionProposalArrayFields maps each candidate array's JSON key to its
// element type.
func reflectionProposalArrayFields() map[string]reflect.Type {
	result := map[string]reflect.Type{}
	proposalType := reflect.TypeOf(ReflectionProposalV2{})
	for i := 0; i < proposalType.NumField(); i++ {
		field := proposalType.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name != "" && name != "-" {
			result[name] = field.Type.Elem()
		}
	}
	return result
}

func boundedReflectionReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if runes := []rune(reason); len(runes) > 200 {
		reason = string(runes[:200])
	}
	return reason
}

// withReflectionSavepoint runs fn in a savepoint. A failure inside fn rolls
// back only fn's writes and returns fn's error; a failure of the savepoint
// itself is wrapped in errReflectionSavepointBroken.
func withReflectionSavepoint(ctx context.Context, tx pgx.Tx, fn func(pgx.Tx) error) error {
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("%w: %v", errReflectionSavepointBroken, err)
	}
	if err := fn(savepoint); err != nil {
		if rollbackErr := savepoint.Rollback(ctx); rollbackErr != nil {
			return fmt.Errorf("%w: %v", errReflectionSavepointBroken, rollbackErr)
		}
		return err
	}
	if err := savepoint.Commit(ctx); err != nil {
		return fmt.Errorf("%w: %v", errReflectionSavepointBroken, err)
	}
	return nil
}

// reflectionCandidateFailureIsFatal reports errors that must fail the whole
// reflection instead of rejecting one candidate.
func reflectionCandidateFailureIsFatal(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, errReflectionSavepointBroken) || errors.Is(err, errLifecycleSupersededByCognition)
}

// applyReflectionCandidatesIsolatedTx applies each accepted candidate of the
// given domains through apply, one savepoint per candidate. apply sees a plan
// in which only that candidate is accepted, so the existing domain appliers
// work unchanged.
func applyReflectionCandidatesIsolatedTx(ctx context.Context, tx pgx.Tx, plan *ReflectionEvolutionPlan, domains map[EvolutionDomain]bool, apply func(pgx.Tx, *ReflectionEvolutionPlan) error) error {
	for index := range plan.Candidates {
		if !domains[plan.Candidates[index].Domain] || plan.Candidates[index].Disposition != EvolutionAccepted {
			continue
		}
		single := singleReflectionCandidatePlan(*plan, index)
		err := withReflectionSavepoint(ctx, tx, func(savepoint pgx.Tx) error { return apply(savepoint, &single) })
		if err != nil {
			if reflectionCandidateFailureIsFatal(ctx, err) {
				return err
			}
			rejectReflectionCandidatePlan(&plan.Candidates[index], err)
			continue
		}
		// Appliers may downgrade their own candidate (e.g. stale memory source).
		plan.Candidates[index] = single.Candidates[index]
	}
	return nil
}

// applyReflectionDomainGroupTx applies all accepted candidates of one domain
// in a single savepoint, for domains whose applier folds every candidate into
// one revisioned row (the affect profile). A failure rejects the group only.
func applyReflectionDomainGroupTx(ctx context.Context, tx pgx.Tx, plan *ReflectionEvolutionPlan, domain EvolutionDomain, apply func(pgx.Tx) error) error {
	err := withReflectionSavepoint(ctx, tx, apply)
	if err == nil {
		return nil
	}
	if reflectionCandidateFailureIsFatal(ctx, err) {
		return err
	}
	for index := range plan.Candidates {
		if plan.Candidates[index].Domain == domain && plan.Candidates[index].Disposition == EvolutionAccepted {
			rejectReflectionCandidatePlan(&plan.Candidates[index], err)
		}
	}
	return nil
}

func singleReflectionCandidatePlan(plan ReflectionEvolutionPlan, keep int) ReflectionEvolutionPlan {
	single := plan
	single.Candidates = append([]EvolutionCandidatePlan(nil), plan.Candidates...)
	for index := range single.Candidates {
		if index != keep && single.Candidates[index].Disposition == EvolutionAccepted {
			single.Candidates[index].Disposition = EvolutionDeferred
		}
	}
	return single
}

func rejectReflectionCandidatePlan(candidate *EvolutionCandidatePlan, err error) {
	candidate.Disposition = EvolutionRejected
	candidate.ReasonCode = reflectionRejectionReason(err)
}

// rejectReflectionCompiledCandidates marks compile-time rejections in the
// plan. indexes maps a compile index to the candidate index in the plan's
// domain (identity when nil).
func rejectReflectionCompiledCandidates(plan *ReflectionEvolutionPlan, domain EvolutionDomain, rejected []reflectionCompileRejection, indexes []int) {
	for _, item := range rejected {
		candidateIndex := item.Index
		if indexes != nil {
			if item.Index < 0 || item.Index >= len(indexes) {
				continue
			}
			candidateIndex = indexes[item.Index]
		}
		for index := range plan.Candidates {
			candidate := &plan.Candidates[index]
			if candidate.Domain == domain && candidate.Index == candidateIndex && candidate.Disposition == EvolutionAccepted {
				rejectReflectionCandidatePlan(candidate, item.Err)
			}
		}
	}
}

func cloneReflectionPlan(plan ReflectionEvolutionPlan) ReflectionEvolutionPlan {
	clone := plan
	clone.Candidates = append([]EvolutionCandidatePlan(nil), plan.Candidates...)
	clone.ExpectedRevisions = cloneRevisionMap(plan.ExpectedRevisions)
	return clone
}

// applyReflectionOverlaysTx writes the accepted persona overlays and the
// working persona compiled from them. Any conflict fails the whole overlay
// group; the caller runs it in a savepoint.
func (a *App) applyReflectionOverlaysTx(ctx context.Context, tx pgx.Tx, fluctlightID string, proposal ReflectionProposalV2, plan ReflectionEvolutionPlan, decisions map[string]EvolutionOverlayDecision, baseline, overlayState PersonaEvolutionState, compiled *CompiledWorkingPersona, evolution EvolutionContext, actorFacts []map[string]any) error {
	if compiled != nil {
		var currentPersonaRevision int
		if err := tx.QueryRow(ctx, `SELECT current_revision FROM public.fluctlights WHERE id=$1 FOR SHARE`, fluctlightID).Scan(&currentPersonaRevision); err != nil {
			return err
		}
		if currentPersonaRevision != compiled.SourceRevision {
			return errors.New("persona_revision_conflict")
		}
	}
	liveOverlayState, err := loadPersonaEvolutionState(ctx, tx, baseline, a.now())
	if err != nil {
		return err
	}
	if liveOverlayState.Revision != overlayState.Revision {
		return errors.New("evolution_overlay_revision_conflict")
	}
	for _, candidatePlan := range plan.Candidates {
		decision, ok := decisions[candidatePlan.CandidateID]
		if !ok {
			continue
		}
		live, err := reflectionMemoryEvidenceLive(ctx, tx, fluctlightID, decision.Overlay.EvidenceRefs, evolution.ReferenceIndex, a.now())
		if err != nil {
			return err
		}
		if !live {
			return errors.New("reflection_memory_source_stale")
		}
		var candidate ReflectionOverlayCandidateV2
		if candidatePlan.Domain == EvolutionBehaviorPolicy {
			candidate = proposal.BehaviorPolicyEvolutionCandidates[candidatePlan.Index]
		} else {
			candidate = proposal.PersonalityEvolutionCandidates[candidatePlan.Index]
		}
		historyLive, err := reflectionOverlayHistoryMemoryEvidenceLive(ctx, tx, fluctlightID, decision.Overlay.EvidenceWindows, evolution.SourceWindow, candidate, candidatePlan.Domain, a.now())
		if err != nil {
			return err
		}
		if !historyLive {
			return errors.New("reflection_memory_source_stale")
		}
		nextState, err := ApplyEvolutionOverlay(liveOverlayState, decision)
		if err != nil {
			return err
		}
		if _, err := persistEvolutionOverlayTx(ctx, tx, liveOverlayState, nextState, *decision.Overlay); err != nil {
			return err
		}
		if err := attachActorFactSnapshotTx(ctx, tx, fluctlightID, actorFacts, "evolution_overlay", decision.Overlay.ID, decision.Overlay.Revision, a.now().UTC()); err != nil {
			return err
		}
		liveOverlayState = nextState
	}
	if compiled != nil {
		if portraitOverlayRevision(liveOverlayState) != compiled.OverlayRevision {
			return errors.New("persona_overlay_revision_conflict")
		}
		if err := insertCompiledWorkingPersonasTx(ctx, tx, fluctlightID, []CompiledWorkingPersona{*compiled}); err != nil {
			return err
		}
	}
	return nil
}

// rejectReflectionOverlayGroup rejects every overlay candidate that had an
// accepted overlay decision and forgets those decisions.
func rejectReflectionOverlayGroup(plan *ReflectionEvolutionPlan, decisions map[string]EvolutionOverlayDecision, cause error) {
	for index := range plan.Candidates {
		candidate := &plan.Candidates[index]
		if _, ok := decisions[candidate.CandidateID]; ok && candidate.Disposition == EvolutionAccepted {
			rejectReflectionCandidatePlan(candidate, cause)
		}
	}
	for key := range decisions {
		delete(decisions, key)
	}
}

// reflectionV2AcceptedMemoryIndexes lists accepted memory candidate indexes in
// the order reflectionV2AcceptedMemoryProposal emits them.
func reflectionV2AcceptedMemoryIndexes(plan ReflectionEvolutionPlan) []int {
	indexes := make([]int, 0)
	for _, candidate := range plan.Candidates {
		if candidate.Domain == EvolutionMemory && candidate.Disposition == EvolutionAccepted {
			indexes = append(indexes, candidate.Index)
		}
	}
	sort.Ints(indexes)
	return indexes
}

// itemTolerantArrayFields lists the arrays of a structured final output whose
// items are independent candidates, judged one by one. Today that is the
// Reflection proposal; every other contract stays all-or-nothing.
func itemTolerantArrayFields(role, schemaName string) map[string]reflect.Type {
	if strings.TrimSpace(role) == "reflection" || strings.TrimSpace(schemaName) == "reflection_proposal_v2" {
		return reflectionProposalArrayFields()
	}
	return nil
}

// dropInvalidCandidateItems removes, from the item-tolerant arrays, every item
// whose context refs do not decode or that fails its item schema. Kept items
// stay undecoded; the caller decodes and validates the whole value next. When
// those arrays held items and none survive, value is returned unchanged so the
// whole-value validation fails as before (and the format repair can run).
func dropInvalidCandidateItems(value map[string]any, outputSchema map[string]any, refs *providerContextRefCodec, role, schemaName string) (map[string]any, []ReflectionMalformedCandidate) {
	fields := itemTolerantArrayFields(role, schemaName)
	if len(fields) == 0 || value == nil {
		return value, nil
	}
	properties := mapValue(outputSchema["properties"])
	result := make(map[string]any, len(value))
	for key, item := range value {
		result[key] = item
	}
	var dropped []ReflectionMalformedCandidate
	total := 0
	for field := range fields {
		items, ok := value[field].([]any)
		if !ok {
			continue
		}
		itemSchema := mapValue(mapValue(properties[field])["items"])
		kept := make([]any, 0, len(items))
		for index, item := range items {
			total++
			decoded, err := refs.decode(item)
			if err == nil && len(itemSchema) > 0 {
				err = capabilitycontract.ValidateCapabilitySchemaValue(decoded, itemSchema)
			}
			if err != nil {
				dropped = append(dropped, ReflectionMalformedCandidate{Field: field, Index: index, Reason: boundedReflectionReason(err.Error())})
				continue
			}
			kept = append(kept, item)
		}
		result[field] = kept
	}
	if len(dropped) == 0 || len(dropped) == total {
		return value, nil
	}
	return result, dropped
}
