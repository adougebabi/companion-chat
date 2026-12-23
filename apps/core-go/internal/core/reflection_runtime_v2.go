package core

// StructuredAssembledWithToolsSchema remains the canonical assembled Eino task boundary.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// reflectionSelfReplyKey carries the character's own published reply for a
// conversation turn in the in-memory evidence copy.
const reflectionSelfReplyKey = "reflection_self_reply"

// attachReflectionSelfReplies adds the character's published replies to the
// conversation.turn evidence of this window.
func (a *App) attachReflectionSelfReplies(ctx context.Context, fluctlightID string, evidence []map[string]any) error {
	byFact := map[string]map[string]any{}
	ids := []string{}
	for _, item := range evidence {
		if stringValue(item["event_type"]) != "conversation.turn" {
			continue
		}
		id := stringValue(item["id"])
		if id == "" {
			continue
		}
		byFact[id] = mapValue(item["payload"])
		ids = append(ids, id)
	}
	if len(ids) == 0 || a.DB == nil {
		return nil
	}
	rows, err := a.DB.Pool().Query(ctx, `SELECT source_fact_id,text FROM public.conversation_messages WHERE author_actor_id=$1 AND kind='assistant' AND source_fact_id=ANY($2) ORDER BY created_at,id`, fluctlightID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var factID, text string
		if err := rows.Scan(&factID, &text); err != nil {
			return err
		}
		payload := byFact[factID]
		if payload == nil || strings.TrimSpace(text) == "" {
			continue
		}
		if previous := stringValue(payload[reflectionSelfReplyKey]); previous != "" {
			text = previous + "\n" + text
		}
		payload[reflectionSelfReplyKey] = text
	}
	return rows.Err()
}

func compactReflectionEvidenceV2(evidence []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(evidence))
	for _, item := range evidence {
		eventType := boundedReflectionScalarText(item["event_type"], 128)
		entry := map[string]any{"event_type": eventType, "evidence_ref": "sequence:" + fmt.Sprint(item["sequence"])}
		if eventType == "internal.wake_up" {
			entry["trigger_source"] = "periodic_check"
			entry["physiological_event"] = false
		}
		if occurredAt, ok := item["occurred_at"].(time.Time); ok && !occurredAt.IsZero() {
			entry["occurred_at"] = occurredAt.UTC().Format(time.RFC3339Nano)
		}
		payload := mapValue(item["payload"])
		switch eventType {
		case "conversation.turn":
			if observation, ok := payload["text"].(string); ok && strings.TrimSpace(observation) != "" {
				// This ref identifies the complete source message. Preserve its
				// original bytes so later qualifications or corrections survive.
				entry["observation"] = observation
			}
			if reply := boundedReflectionScalarText(payload[reflectionSelfReplyKey], 4000); reply != "" {
				entry["self_reply"] = reply
			}
		case ownerReflectionFeedbackFactType:
			candidate := mapValue(payload["candidate"])
			entry["owner_feedback"] = map[string]any{"text": boundedReflectionScalar(candidate["feedback"], 2000), "stance": boundedReflectionScalar(candidate["stance"], 32), "previous_reflection_summary_excerpt": boundedReflectionScalar(candidate["reflection_summary"], 2000), "evidence_semantics": "Opinion about an earlier reflection; not automatic agreement, a fact correction, or an applied personality change"}
		case "autonomy.result", "internal.wake_up":
			if outcomes := compactReflectionEvidencePayload("autonomy.result", payload); !isEmptyReflectionProviderValue(outcomes) {
				entry["action_outcomes"] = outcomes
			}
		default:
			semantic := map[string]any{}
			for _, key := range []string{"kind", "scene", "activity", "location", "current_task", "user_presence", "summary", "status", "reason_code"} {
				if value := boundedReflectionScalar(payload[key], 2000); value != nil {
					semantic[key] = value
				}
			}
			if len(semantic) > 0 {
				entry["observation"] = semantic
			}
		}
		if appraisal := compactReflectionAppraisalV2(mapValue(item["appraisal"])); len(appraisal) > 0 {
			entry["appraisal"] = appraisal
		}
		result = append(result, entry)
	}
	return result
}

func boundedReflectionScalar(value any, maxRunes int) any {
	switch typed := value.(type) {
	case string:
		if text := boundedReflectionScalarText(typed, maxRunes); text != "" {
			return text
		}
	case bool:
		return typed
	case float64:
		if unitFinite(typed) {
			return typed
		}
	case int:
		return typed
	case json.Number:
		if parsed, err := typed.Float64(); err == nil && unitFinite(parsed) {
			return parsed
		}
	}
	return nil
}

func boundedReflectionScalarText(value any, maxRunes int) string {
	text := strings.TrimSpace(stringValue(value))
	if text == "" || maxRunes < 1 {
		return ""
	}
	if runes := []rune(text); len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return text
}

func compactReflectionAppraisalV2(appraisal map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"direction", "event_kind"} {
		if value := boundedReflectionScalarText(appraisal[key], 128); value != "" {
			result[key] = value
		}
	}
	for _, key := range []string{"confidence", "relevance", "goal_congruence", "controllability", "relationship_significance"} {
		if value := boundedReflectionScalar(appraisal[key], 0); value != nil {
			result[key] = value
		}
	}
	drives := make([]map[string]any, 0)
	for _, raw := range arrayValue(appraisal["drive_signals"]) {
		signal := mapValue(raw)
		compact := map[string]any{}
		if ref := boundedReflectionScalarText(signal["ref"], maxContextReferenceRunes); contextReferencePattern.MatchString(ref) {
			compact["ref"] = ref
		}
		if direction := boundedReflectionScalarText(signal["direction"], 128); direction != "" {
			compact["direction"] = direction
		}
		for _, key := range []string{"strength", "confidence"} {
			if value := boundedReflectionScalar(signal[key], 0); value != nil {
				compact[key] = value
			}
		}
		if len(compact) > 0 {
			drives = append(drives, compact)
		}
	}
	if len(drives) > 0 {
		result["drive_signals"] = drives
	}
	return result
}

func (a *App) processReflectionV2(
	ctx context.Context,
	fluctlightID string,
	ownerActorID string,
	correlationID string,
	watermark int,
	toSequence int,
	stateRevision int,
	evidence []map[string]any,
	projection ContextProjection,
	memoryAllowedEvidence map[string]struct{},
	memoryEvidenceScopes map[string]reflectionMemoryEvidenceScope,
) (map[string]any, error) {
	reflectionAt := a.now().UTC()
	activeMemoryResult, err := a.retrieveActiveMemories(ctx, ActiveMemoryQuery{
		AuthorizationActorID: ownerActorID, OwnerFluctlightID: fluctlightID,
		ConversationID: projection.ConversationID, Cue: projection.CurrentUserText, At: reflectionAt, Limit: activeMemoryResultLimit,
	})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	if err := addActiveMemoryReferences(&projection.ReferenceIndex, activeMemoryResult.Items); err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	a.recordContextReferenceCapacity(ctx, projection, "reflection_context")
	providerEvidence := compactReflectionEvidenceV2(evidence)
	taskResult, err := a.RunReflectionProposalTask(ctx, ReflectionProposalTaskInput{Evidence: evidence, Projection: projection})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		if a.lifecycleCancellationRequested(ctx, providerCancellationMarker(ctx)) {
			return map[string]any{"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}, nil
		}
		if status, suppressed := providerSuppressionStatus(err); suppressed {
			reason := "fluctlight_not_active"
			if status == "paused" {
				reason = "fluctlight_paused"
			}
			return map[string]any{"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": status, "reason": reason}, nil
		}
		return nil, err
	}
	projection = taskResult.Projection
	completion := taskResult.Completion
	if a.lifecycleCancellationRequested(ctx, providerCancellationMarker(ctx)) {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return map[string]any{"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}, nil
	}
	if err := validateReflectionProviderCompletion(completion); err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	proposal, malformedCandidates, err := decodeReflectionProposalV2Partial(jsonBytes(normalizeReflectionProposalV2Header(completion.Structured)))
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	baseRevisions, err := a.reflectionEvolutionRevisions(ctx, fluctlightID)
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	evolutionEvidence := make([]EvolutionEvidence, 0, len(evidence))
	evolutionOutcomes := make([]ActionOutcome, 0)
	for index, item := range evidence {
		sequence := intValue(item["sequence"])
		occurredAt := reflectionAt
		if value, ok := item["occurred_at"].(time.Time); ok && !value.IsZero() {
			occurredAt = value.UTC()
		}
		summary := jsonString(providerEvidence[index])
		if runes := []rune(summary); len(runes) > 2000 {
			summary = string(runes[:2000])
		}
		evolutionEvidence = append(evolutionEvidence, EvolutionEvidence{Ref: fmt.Sprintf("sequence:%d", sequence), Kind: stringValue(item["event_type"]), Summary: summary, Sequence: sequence, OccurredAt: occurredAt})
		if stringValue(item["event_type"]) == "autonomy.result" || stringValue(item["event_type"]) == "internal.wake_up" {
			for _, raw := range reflectionActionOutcomeValues(mapValue(item["payload"])) {
				var outcome ActionOutcome
				if encoded := jsonBytes(raw); json.Unmarshal(encoded, &outcome) != nil || outcome.Validate() != nil || outcome.FluctlightID != fluctlightID {
					_ = a.setReflectionWindowIdle(ctx, fluctlightID)
					return nil, errors.New("reflection_action_outcome_invalid")
				}
				evolutionOutcomes = append(evolutionOutcomes, outcome)
			}
		}
	}
	sourceWindow := fmt.Sprintf("sequence:%d-%d", watermark+1, toSequence)
	evolution, err := BuildEvolutionContext(EvolutionContext{
		ProviderRole: "reflection", FluctlightID: fluctlightID, SourceWindow: sourceWindow,
		FromSequence: watermark + 1, ToSequence: toSequence, Watermark: watermark,
		Evidence: evolutionEvidence, Outcomes: evolutionOutcomes, ReferenceIndex: projection.ReferenceIndex, BaseRevisions: baseRevisions,
	})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	plan, err := CompileReflectionPlan(proposal, evolution, ReflectionPolicyV2{SupportedDomains: map[EvolutionDomain]bool{
		EvolutionActiveMemory: true, EvolutionMemory: true, EvolutionGoal: true, EvolutionIntention: true, EvolutionAffectProfile: true,
		EvolutionRelationship: true, EvolutionDrive: true, EvolutionPreference: true, EvolutionTrigger: true, EvolutionDevelopingSelf: true,
		EvolutionPersonality: true, EvolutionBehaviorPolicy: true,
	}}, reflectionAt)
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	for index := range plan.Candidates {
		candidatePlan := &plan.Candidates[index]
		if candidatePlan.Domain != EvolutionDevelopingSelf || candidatePlan.Disposition != EvolutionAccepted {
			continue
		}
		candidate := proposal.DevelopingSelfCandidates[candidatePlan.Index]
		for _, existing := range projection.DevelopingSelf {
			if stringValue(existing["category"]) == candidate.Category && stringValue(existing["claim"]) == candidate.Claim && numberOrZero(existing["confidence"]) == candidate.Confidence {
				candidatePlan.Disposition, candidatePlan.ReasonCode = EvolutionNoChange, "exact_duplicate"
				break
			}
		}
	}
	overlayBaseline := personaEvolutionBaselineFromProjection(projection)
	overlayState, err := loadPersonaEvolutionState(ctx, a.DB.Pool(), overlayBaseline, a.now())
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	overlayDecisions := make(map[string]EvolutionOverlayDecision)
	workingOverlayState := clonePersonaEvolutionState(overlayState)
	for index := range plan.Candidates {
		candidatePlan := &plan.Candidates[index]
		if candidatePlan.Disposition != EvolutionAccepted || (candidatePlan.Domain != EvolutionPersonality && candidatePlan.Domain != EvolutionBehaviorPolicy) {
			continue
		}
		var candidate ReflectionOverlayCandidateV2
		if candidatePlan.Domain == EvolutionPersonality {
			candidate = proposal.PersonalityEvolutionCandidates[candidatePlan.Index]
		} else {
			candidate = proposal.BehaviorPolicyEvolutionCandidates[candidatePlan.Index]
		}
		live, sourceErr := reflectionMemoryEvidenceLive(ctx, a.DB.Pool(), fluctlightID, candidate.EvidenceRefs, evolution.ReferenceIndex, a.now())
		if sourceErr != nil {
			_ = a.setReflectionWindowIdle(ctx, fluctlightID)
			return nil, sourceErr
		}
		if !live {
			candidatePlan.Disposition, candidatePlan.ReasonCode = EvolutionRejected, "reflection_memory_source_stale"
			continue
		}
		evidenceWindows, corroborating, windowErr := a.reflectionOverlayEvidenceWindows(ctx, fluctlightID, sourceWindow, candidatePlan.Domain, candidate)
		if windowErr != nil {
			_ = a.setReflectionWindowIdle(ctx, fluctlightID)
			return nil, windowErr
		}
		decision, compileErr := CompileEvolutionOverlay(workingOverlayState, EvolutionOverlayRequest{
			ExpectedRevision: workingOverlayState.Revision, Candidate: candidate,
			EvidenceWindows: evidenceWindows, CorroboratingEvidence: corroborating, OccurredAt: reflectionAt,
		}, EvolutionOverlayPolicy{})
		if compileErr != nil {
			rejectReflectionCandidatePlan(candidatePlan, compileErr)
			continue
		}
		if decision.Disposition != EvolutionAccepted {
			candidatePlan.Disposition, candidatePlan.ReasonCode = decision.Disposition, decision.ReasonCode
			continue
		}
		nextState, applyErr := ApplyEvolutionOverlay(workingOverlayState, decision)
		if applyErr != nil {
			rejectReflectionCandidatePlan(candidatePlan, applyErr)
			continue
		}
		overlayDecisions[candidatePlan.CandidateID] = decision
		workingOverlayState = nextState
	}
	var compiledOverlayPersona *CompiledWorkingPersona
	if workingOverlayState.Revision != overlayState.Revision {
		effective, composeErr := ComposeEffectivePersona(workingOverlayState)
		var item CompiledWorkingPersona
		compileErr := composeErr
		if composeErr == nil {
			item, compileErr = a.CompileWorkingPersona(ctx, PersonaCompilationInput{
				CorePersona: corePersonaData(projection.CorePersona), ProfileID: workingOverlayState.ProfileID,
				EffectivePersona: map[string]any{"personality": effective.Personality, "behavioral_policy": effective.BehaviorPolicy},
				SourceRevision:   projection.CorePersonaRevision, OverlayRevision: portraitOverlayRevision(workingOverlayState),
			})
		}
		if compileErr != nil {
			if ctx.Err() != nil {
				_ = a.setReflectionWindowIdle(ctx, fluctlightID)
				return nil, compileErr
			}
			rejectReflectionOverlayGroup(&plan, overlayDecisions, compileErr)
		} else {
			compiledOverlayPersona = &item
		}
	}
	hydrateReflectionChangedRefs(&plan, proposal, evolution, overlayDecisions)
	activeMemoryCommands, _, activeMemoryRejected, err := compileReflectionActiveMemoryCommandsPartial(reflectionV2AcceptedActiveMemoryCandidates(proposal, plan), reflectionActiveMemoryCompileRequest{
		FluctlightID: fluctlightID, OwnerActorID: ownerActorID,
		ProposalID: plan.ProposalID, SourceWindow: sourceWindow, Timezone: stringValue(projection.LifeContext["timezone"]), OccurredAt: reflectionAt,
		ReferenceIndex: projection.ReferenceIndex, AllowedEvidence: memoryAllowedEvidence, EvidenceScopes: memoryEvidenceScopes,
	})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	acceptedMemoryIndexes := reflectionV2AcceptedMemoryIndexes(plan)
	memoryCommands, _, memoryRejected, err := compileReflectionMemoryCommandsPartial(reflectionV2AcceptedMemoryProposal(proposal, plan), reflectionMemoryCompileRequest{
		FluctlightID: fluctlightID, OwnerActorID: ownerActorID,
		ActiveProfileID: projection.ReferenceIndex.ActiveProfileID,
		ProposalID:      plan.ProposalID, SourceWindow: sourceWindow, OccurredAt: reflectionAt,
		ReferenceIndex: projection.ReferenceIndex, AllowedEvidence: memoryAllowedEvidence,
		EvidenceScopes: memoryEvidenceScopes,
	})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return nil, err
	}
	rejectReflectionCompiledCandidates(&plan, EvolutionActiveMemory, activeMemoryRejected, nil)
	rejectReflectionCompiledCandidates(&plan, EvolutionMemory, memoryRejected, acceptedMemoryIndexes)
	coordinator := EvolutionState{FluctlightID: fluctlightID, Watermark: watermark, Revisions: cloneRevisionMap(baseRevisions)}
	var nextCoordinator EvolutionState
	var applyResult ReflectionApplyResult
	profileID := projection.ReferenceIndex.ActiveProfileID
	if strings.TrimSpace(profileID) == "" {
		profileID = "default"
	}
	if a.lifecycleCancellationRequested(ctx, providerCancellationMarker(ctx)) {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		return map[string]any{"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}, nil
	}
	profileRef := "personality:ctx_" + stableDigest(fluctlightID+"\x1f"+profileID)
	var memoryResults []MemoryApplyResult
	var activeMemoryResults []ActiveMemoryApplyResult
	// Dispositions decided inside the transaction (per-candidate savepoints)
	// start from this plan, so the result always describes one coherent run.
	basePlan := cloneReflectionPlan(plan)
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		plan = cloneReflectionPlan(basePlan)
		decisions := make(map[string]EvolutionOverlayDecision, len(overlayDecisions))
		for key, value := range overlayDecisions {
			decisions[key] = value
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || $1))`, fluctlightID); err != nil {
			return err
		}
		if a.ProviderCancellationRequested(ctx, providerCancellationMarker(ctx)) {
			return errLifecycleSupersededByCognition
		}
		if superseded, err := lifecycleIntentSupersededTx(ctx, tx); err != nil {
			return err
		} else if superseded {
			return errLifecycleSupersededByCognition
		}
		// The evidence window is a snapshot of processed facts. Turns settled
		// while the model was thinking (and their inner-state revisions) belong
		// to the next window, so they do not invalidate this one. Facts this
		// reflection relied on must still hold; facts added since do not matter.
		if err := validateActorFactSnapshotStillLiveTx(ctx, tx, fluctlightID, projection.ActorFacts, a.now().UTC()); err != nil {
			return err
		}
		activeMemoryResults = make([]ActiveMemoryApplyResult, 0, len(activeMemoryCommands))
		for _, command := range activeMemoryCommands {
			var result ActiveMemoryApplyResult
			applyErr := withReflectionSavepoint(ctx, tx, func(savepoint pgx.Tx) error {
				applied, err := a.applyActiveMemoryCommandTx(ctx, savepoint, command)
				if err != nil {
					return err
				}
				if applied.ActiveMemoryID != "" && applied.Status == "active" {
					if err := attachActorFactSnapshotTx(ctx, savepoint, fluctlightID, projection.ActorFacts, "active_memory", applied.ActiveMemoryID, applied.Revision, a.now().UTC()); err != nil {
						return err
					}
				}
				result = applied
				return nil
			})
			if applyErr != nil {
				if reflectionCandidateFailureIsFatal(ctx, applyErr) {
					return applyErr
				}
				result = ActiveMemoryApplyResult{Operation: command.Operation, Disposition: "rejected", ReasonCode: reflectionRejectionReason(applyErr)}
			}
			activeMemoryResults = append(activeMemoryResults, result)
		}
		reconcileReflectionActiveMemoryDispositions(&plan, activeMemoryResults)
		memoryResults = make([]MemoryApplyResult, 0, len(memoryCommands))
		for _, command := range memoryCommands {
			var result MemoryApplyResult
			applyErr := withReflectionSavepoint(ctx, tx, func(savepoint pgx.Tx) error {
				applied, err := a.applyMemoryCommandTx(ctx, savepoint, command)
				if err != nil {
					return err
				}
				if applied.MemoryID != "" && applied.Status == "active" {
					if err := attachActorFactSnapshotTx(ctx, savepoint, fluctlightID, projection.ActorFacts, "memory", applied.MemoryID, applied.Revision, a.now().UTC()); err != nil {
						return err
					}
				}
				result = applied
				return nil
			})
			if applyErr != nil {
				if reflectionCandidateFailureIsFatal(ctx, applyErr) {
					return applyErr
				}
				result = MemoryApplyResult{Operation: command.Operation, Disposition: "rejected", ReasonCode: reflectionRejectionReason(applyErr)}
			}
			memoryResults = append(memoryResults, result)
		}
		reconcileReflectionMemoryDispositions(&plan, memoryResults)
		now := a.now().UTC()
		if err := applyReflectionCandidatesIsolatedTx(ctx, tx, &plan, map[EvolutionDomain]bool{EvolutionGoal: true}, func(savepoint pgx.Tx, single *ReflectionEvolutionPlan) error {
			return applyReflectionGoalCandidatesV2Tx(ctx, savepoint, fluctlightID, proposal, *single, evolution, now)
		}); err != nil {
			return err
		}
		if err := applyReflectionCandidatesIsolatedTx(ctx, tx, &plan, map[EvolutionDomain]bool{EvolutionIntention: true}, func(savepoint pgx.Tx, single *ReflectionEvolutionPlan) error {
			return applyReflectionIntentionCandidatesV2Tx(ctx, savepoint, fluctlightID, proposal, *single, projection.ReferenceIndex, now)
		}); err != nil {
			return err
		}
		if err := applyReflectionDomainGroupTx(ctx, tx, &plan, EvolutionAffectProfile, func(savepoint pgx.Tx) error {
			return applyReflectionAffectProfileV2Tx(ctx, savepoint, fluctlightID, proposal, plan)
		}); err != nil {
			return err
		}
		if err := applyReflectionCandidatesIsolatedTx(ctx, tx, &plan, map[EvolutionDomain]bool{EvolutionRelationship: true}, func(savepoint pgx.Tx, single *ReflectionEvolutionPlan) error {
			return applyReflectionRelationshipObservationsV2Tx(ctx, savepoint, fluctlightID, proposal, *single, projection.ReferenceIndex)
		}); err != nil {
			return err
		}
		if err := applyReflectionCandidatesIsolatedTx(ctx, tx, &plan, map[EvolutionDomain]bool{EvolutionDrive: true, EvolutionPreference: true, EvolutionTrigger: true}, func(savepoint pgx.Tx, single *ReflectionEvolutionPlan) error {
			return a.applyReflectionSlotCandidatesV2Tx(ctx, savepoint, fluctlightID, proposal, *single, evolution)
		}); err != nil {
			return err
		}
		if err := applyReflectionCandidatesIsolatedTx(ctx, tx, &plan, map[EvolutionDomain]bool{EvolutionDevelopingSelf: true}, func(savepoint pgx.Tx, single *ReflectionEvolutionPlan) error {
			return a.applyReflectionDevelopingSelfV2Tx(ctx, savepoint, fluctlightID, proposal, single, evolution, projection.ActorFacts)
		}); err != nil {
			return err
		}
		// Persona overlays and the compiled persona built from them stand or
		// fall together: a moved persona revision or a stale overlay source
		// rejects the overlay group, not the reflection.
		if len(decisions) > 0 {
			overlayErr := withReflectionSavepoint(ctx, tx, func(savepoint pgx.Tx) error {
				return a.applyReflectionOverlaysTx(ctx, savepoint, fluctlightID, proposal, plan, decisions, overlayBaseline, overlayState, compiledOverlayPersona, evolution, projection.ActorFacts)
			})
			if overlayErr != nil {
				if reflectionCandidateFailureIsFatal(ctx, overlayErr) {
					return overlayErr
				}
				rejectReflectionOverlayGroup(&plan, decisions, overlayErr)
			}
		}
		var err error
		nextCoordinator, applyResult, err = ApplyReflectionPlan(coordinator, plan, nil)
		if err != nil {
			return err
		}
		_, err = persistReflectionApplyTx(ctx, tx, evolution, proposal, plan, nextCoordinator, applyResult, profileRef, "configured-reflection-model", "reflection.v2")
		return err
	})
	if err != nil {
		_ = a.setReflectionWindowIdle(ctx, fluctlightID)
		if errors.Is(err, errLifecycleSupersededByCognition) {
			return map[string]any{"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}, nil
		}
		return nil, err
	}
	return map[string]any{
		"fluctlight_id": fluctlightID, "correlation_id": correlationID, "status": applyResult.Status,
		"watermark": toSequence, "proposal_id": plan.ProposalID, "active_memory": reflectionActiveMemoryResultSummary(activeMemoryResults), "memory": reflectionMemoryResultSummary(memoryResults),
		"counts": applyResult.Counts, "changed_refs": applyResult.ChangedRefs, "revisions": applyResult.Revisions, "reason_codes": applyResult.ReasonCodes,
		"malformed_candidates": malformedCandidates,
	}, nil
}

// normalizeReflectionProposalV2Header fills only Core-owned/neutral header
// values. Local Providers may omit or paraphrase schema_version, but protocol
// versions are application authority rather than model-owned semantics. An
// omitted summary with empty candidate arrays is a no-change reflection, not a
// reason to strand the durable quiet-period workflow. All candidate fields
// remain subject to strict decoding.
func normalizeReflectionProposalV2Header(value map[string]any) map[string]any {
	result := make(map[string]any, len(value)+2)
	for key, item := range value {
		result[key] = item
	}
	result["schema_version"] = reflectionProposalV2SchemaVersion
	if strings.TrimSpace(stringValue(result["summary"])) == "" {
		result["summary"] = "no_change"
	}
	return result
}

func validateReflectionProviderCompletion(completion ProviderCompletion) error {
	if len(completion.ToolCalls) > 0 {
		return errors.New("reflection_tool_call_forbidden")
	}
	if completion.StructuredFallback || completion.Structured == nil {
		return errors.New("reflection_structured_response_invalid")
	}
	return nil
}

func reconcileReflectionActiveMemoryDispositions(plan *ReflectionEvolutionPlan, results []ActiveMemoryApplyResult) {
	if plan == nil {
		return
	}
	resultIndex := 0
	for index := range plan.Candidates {
		candidate := &plan.Candidates[index]
		if candidate.Domain != EvolutionActiveMemory || candidate.Disposition != EvolutionAccepted {
			continue
		}
		if resultIndex >= len(results) {
			return
		}
		result := results[resultIndex]
		resultIndex++
		switch result.Disposition {
		case "no_change":
			candidate.Disposition = EvolutionNoChange
		case "rejected":
			candidate.Disposition = EvolutionRejected
		case "deferred":
			candidate.Disposition = EvolutionDeferred
		}
		if result.ReasonCode != "" {
			candidate.ReasonCode = result.ReasonCode
		}
	}
}

func reconcileReflectionMemoryDispositions(plan *ReflectionEvolutionPlan, results []MemoryApplyResult) {
	if plan == nil {
		return
	}
	resultIndex := 0
	for index := range plan.Candidates {
		candidate := &plan.Candidates[index]
		if candidate.Domain != EvolutionMemory || candidate.Disposition != EvolutionAccepted {
			continue
		}
		if resultIndex >= len(results) {
			return
		}
		result := results[resultIndex]
		resultIndex++
		switch result.Disposition {
		case "no_change":
			candidate.Disposition = EvolutionNoChange
		case "rejected":
			candidate.Disposition = EvolutionRejected
		case "deferred":
			candidate.Disposition = EvolutionDeferred
		}
		if result.ReasonCode != "" {
			candidate.ReasonCode = result.ReasonCode
		}
	}
}

// reflectionOverlayEvidenceWindows finds earlier reflections that pushed the
// same persona field in the same direction with still-live evidence. It
// returns their windows (for audit and the in-transaction liveness re-check)
// and their evidence refs, which count toward the overlay's evidence total.
func (a *App) reflectionOverlayEvidenceWindows(ctx context.Context, fluctlightID, currentWindow string, domain EvolutionDomain, candidate ReflectionOverlayCandidateV2) ([]string, []string, error) {
	rows, err := a.DB.Pool().Query(ctx, `SELECT from_sequence,to_sequence,payload,context_snapshot FROM public.cognition_reflection_proposals WHERE fluctlight_id=$1 AND schema_version=$2 ORDER BY to_sequence DESC LIMIT 64`, fluctlightID, reflectionProposalV2SchemaVersion)
	if err != nil {
		return nil, nil, err
	}
	type historySource struct {
		from, to int
		payload  []byte
		context  []byte
	}
	var history []historySource
	for rows.Next() {
		var item historySource
		if err := rows.Scan(&item.from, &item.to, &item.payload, &item.context); err != nil {
			rows.Close()
			return nil, nil, err
		}
		history = append(history, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()
	windows := []string{currentWindow}
	var corroborating []string
	for _, source := range history {
		var prior ReflectionProposalV2
		var evolution EvolutionContext
		if json.Unmarshal(source.payload, &prior) != nil || json.Unmarshal(source.context, &evolution) != nil {
			return nil, nil, errors.New("reflection_overlay_history_invalid")
		}
		items := prior.PersonalityEvolutionCandidates
		if domain == EvolutionBehaviorPolicy {
			items = prior.BehaviorPolicyEvolutionCandidates
		}
		for _, item := range items {
			if reflectionOverlayCorroborates(item, candidate) {
				live, err := reflectionMemoryEvidenceLive(ctx, a.DB.Pool(), fluctlightID, item.EvidenceRefs, evolution.ReferenceIndex, a.now())
				if err != nil {
					return nil, nil, err
				}
				if live {
					windows = append(windows, fmt.Sprintf("sequence:%d-%d", source.from, source.to))
					corroborating = append(corroborating, item.EvidenceRefs...)
				}
				break
			}
		}
	}
	return mergeStableRefs(windows), mergeStableRefs(corroborating), nil
}

// reflectionOverlayCorroborates: an earlier candidate supports this one when
// it moved the same field in the same direction. The proposed wording of a
// categorical value is model prose and is not required to repeat.
func reflectionOverlayCorroborates(prior, candidate ReflectionOverlayCandidateV2) bool {
	return strings.TrimSpace(prior.FieldPath) == strings.TrimSpace(candidate.FieldPath) && strings.TrimSpace(prior.Direction) == strings.TrimSpace(candidate.Direction)
}

func hydrateReflectionChangedRefs(plan *ReflectionEvolutionPlan, proposal ReflectionProposalV2, evolution EvolutionContext, overlays map[string]EvolutionOverlayDecision) {
	if plan == nil {
		return
	}
	affectRef := ""
	for ref, entry := range evolution.ReferenceIndex.ByRef {
		if entry.Kind == ContextReferenceAffectProfile {
			affectRef = ref
			break
		}
	}
	for index := range plan.Candidates {
		candidate := &plan.Candidates[index]
		if candidate.Disposition != EvolutionAccepted || candidate.TargetRef != "" {
			continue
		}
		switch candidate.Domain {
		case EvolutionMemory:
			candidate.TargetRef = "memory:ctx_" + stableDigest(plan.ProposalID+"\x1f"+candidate.CandidateID)
		case EvolutionActiveMemory:
			candidate.TargetRef = "active_memory:ctx_" + stableDigest(plan.ProposalID+"\x1f"+candidate.CandidateID)
		case EvolutionGoal:
			entityID := "goal_reflection_" + stableDigest(fmt.Sprintf("reflection:%s:goal:%d", plan.ProposalID, candidate.Index))
			candidate.TargetRef = "goal:ctx_" + stableDigest(entityID)
		case EvolutionIntention:
			entityID := "intention_reflection_" + stableDigest(fmt.Sprintf("reflection:%s:intention:%d", plan.ProposalID, candidate.Index))
			candidate.TargetRef = "intention:ctx_" + stableDigest(entityID)
		case EvolutionAffectProfile:
			candidate.TargetRef = affectRef
		case EvolutionDrive:
			entityID := "drive_slot_" + stableDigest(plan.FluctlightID+":"+proposal.DriveCandidates[candidate.Index].Key)
			candidate.TargetRef = "drive:ctx_" + stableDigest(entityID)
		case EvolutionPreference:
			entityID := "preference_slot_" + stableDigest(plan.FluctlightID+":"+proposal.PreferenceCandidates[candidate.Index].Key)
			candidate.TargetRef = "preference:ctx_" + stableDigest(entityID)
		case EvolutionTrigger:
			entityID := "trigger_preference_" + stableDigest(plan.FluctlightID+":"+proposal.TriggerCandidates[candidate.Index].Key)
			candidate.TargetRef = "trigger:ctx_" + stableDigest(entityID)
		case EvolutionDevelopingSelf:
			item := proposal.DevelopingSelfCandidates[candidate.Index]
			entityID := "self_claim_" + stableDigest(plan.FluctlightID+":"+item.Category+":"+item.Claim)
			candidate.TargetRef = "developing_self:ctx_" + stableDigest(entityID)
		case EvolutionPersonality, EvolutionBehaviorPolicy:
			if decision := overlays[candidate.CandidateID]; decision.Overlay != nil {
				candidate.TargetRef = decision.Overlay.Ref
			}
		}
	}
}

func reflectionActionOutcomeValues(payload map[string]any) []any {
	if values := arrayValue(payload["outcomes"]); len(values) > 0 {
		return values
	}
	if value, ok := payload["outcome"]; ok && value != nil {
		return []any{value}
	}
	return nil
}

func (a *App) reflectionEvolutionRevisions(ctx context.Context, fluctlightID string) (map[string]int, error) {
	result := map[string]int{}
	var raw []byte
	err := a.DB.Pool().QueryRow(ctx, `SELECT evolution_revisions FROM public.cognition_reflection_windows WHERE fluctlight_id=$1`, fluctlightID).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	for key, value := range decodeObject(raw) {
		result[key] = intValue(value)
	}
	for _, domain := range []EvolutionDomain{EvolutionActiveMemory, EvolutionMemory, EvolutionRelationship, EvolutionGoal, EvolutionIntention, EvolutionAffectProfile, EvolutionDrive, EvolutionPreference, EvolutionTrigger, EvolutionDevelopingSelf, EvolutionPersonality, EvolutionBehaviorPolicy} {
		if _, exists := result[string(domain)]; !exists {
			result[string(domain)] = 0
		}
	}
	return result, nil
}

func reflectionV2AcceptedActiveMemoryCandidates(proposal ReflectionProposalV2, plan ReflectionEvolutionPlan) []reflectionAcceptedActiveMemoryCandidate {
	accepted := make(map[int]struct{})
	for _, candidate := range plan.Candidates {
		if candidate.Domain == EvolutionActiveMemory && candidate.Disposition == EvolutionAccepted {
			accepted[candidate.Index] = struct{}{}
		}
	}
	items := make([]reflectionAcceptedActiveMemoryCandidate, 0, len(accepted))
	for index, candidate := range proposal.ActiveMemoryCandidates {
		if _, ok := accepted[index]; ok {
			items = append(items, reflectionAcceptedActiveMemoryCandidate{Index: index, Candidate: candidate})
		}
	}
	return items
}

func reflectionV2AcceptedMemoryProposal(proposal ReflectionProposalV2, plan ReflectionEvolutionPlan) map[string]any {
	accepted := map[int]struct{}{}
	for _, candidate := range plan.Candidates {
		if candidate.Domain == EvolutionMemory && candidate.Disposition == EvolutionAccepted {
			accepted[candidate.Index] = struct{}{}
		}
	}
	items := make([]any, 0, len(accepted))
	for index, candidate := range proposal.MemoryCandidates {
		if _, ok := accepted[index]; !ok {
			continue
		}
		item := map[string]any{"operation": candidate.Operation, "evidence_refs": stringSliceAny(candidate.EvidenceRefs), "semantic_reason": candidate.SemanticReason}
		if candidate.TargetRef != "" {
			item["target_ref"] = candidate.TargetRef
		}
		if len(candidate.MergeRefs) > 0 {
			item["merge_refs"] = stringSliceAny(candidate.MergeRefs)
		}
		switch MemoryOperation(candidate.Operation) {
		case MemoryCreate, MemoryRevise, MemoryMerge, MemorySupersede:
			item["type"], item["content"] = candidate.Type, candidate.Content
			item["confidence"], item["importance"], item["emotional_significance"] = candidate.Confidence, candidate.Importance, candidate.EmotionalSignificance
		}
		items = append(items, item)
	}
	return map[string]any{"memory_candidates": items}
}
