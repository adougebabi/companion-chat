package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"github.com/jackc/pgx/v5"
)

// Turn reading (T-386): the local character model almost never filled the
// nine appraisal numbers, so 54 replies produced no appraisal, mood stayed at
// its server default, relationships never moved and no goal was linked. System
// One now reads every direct reply in the same request as the reply effects:
// which way the character's feelings moved and how strongly, whether the
// exchange brought the two closer or pushed them apart, and which offered
// active goal (if any) it concerns. Core turns those answers into the bounded
// appraisal, the relationship revision and the goal evidence candidate; the
// model never writes numbers. An unclear answer, a disabled point or a System
// One failure changes nothing.
const (
	replyAffectPoint       = "reply.affect"
	replyRelationshipPoint = "reply.relationship"
	replyGoalPoint         = "reply.goal_relevance"
	turnReadingNone        = "none"
	turnReadingGoalLimit   = 4
	turnRelationshipStep   = 0.03
)

const replyAffectInstructions = "The state holds what the other person just said and the character's reply (speech and visible action). How did this exchange move the character's own feelings?"

var replyAffectCriteria = map[string]string{
	"much_better": "clearly happier, moved, relieved or excited",
	"better":      "a little happier, warmer or more at ease",
	"none":        "no real change in how they feel",
	"tense":       "anxious, embarrassed, nervous or on edge",
	"worse":       "a little hurt, annoyed, sad or let down",
	"much_worse":  "clearly hurt, angry, sad or upset",
}

const replyRelationshipInstructions = "The state holds what the other person just said and the character's reply. How did this exchange affect the relationship between the character and the other person?"

var replyRelationshipCriteria = map[string]string{
	"closer":  "brings them closer: warmth, care, trust, shared fun, an apology accepted, being understood",
	"none":    "an ordinary exchange; the relationship does not really change",
	"distant": "pushes them apart: hurt, disappointment, conflict, coldness, broken trust",
}

const replyGoalInstructions = "The state holds what the other person just said and the character's reply. Is this exchange about one of the character's goals listed below (progress, a setback, a plan for it, or news that matters to it)? Choose none when it is not clearly about any of them."

// turnAffectAppraisal is the fixed Core policy from a feeling direction to
// the appraisal dimensions the affect reducer consumes. Pleasure is
// reward-0.5-loss, arousal follows threat, dominance follows controllability.
var turnAffectAppraisal = map[string]map[string]float64{
	"much_better": {"reward": 0.9, "loss": 0, "social_threat": 0, "controllability": 0.65, "expected_effect": 0.7, "relevance": 0.8},
	"better":      {"reward": 0.7, "loss": 0, "social_threat": 0, "controllability": 0.6, "expected_effect": 0.6, "relevance": 0.6},
	"tense":       {"reward": 0.45, "loss": 0.1, "social_threat": 0.5, "controllability": 0.3, "expected_effect": 0.5, "relevance": 0.7},
	"worse":       {"reward": 0.4, "loss": 0.2, "social_threat": 0.1, "controllability": 0.5, "expected_effect": 0.4, "relevance": 0.6},
	"much_worse":  {"reward": 0.2, "loss": 0.5, "social_threat": 0.3, "controllability": 0.4, "expected_effect": 0.3, "relevance": 0.8},
}

// turnReading is what System One read from one reply.
type turnReading struct {
	Affect       string   `json:"affect,omitempty"`
	Relationship string   `json:"relationship,omitempty"`
	GoalRefs     []string `json:"goal_refs,omitempty"`
}

func (r turnReading) empty() bool {
	return (r.Affect == "" || r.Affect == turnReadingNone) && (r.Relationship == "" || r.Relationship == turnReadingNone) && len(r.GoalRefs) == 0
}

// turnReadingGoalOptions offers at most four active goals of the projection
// under short labels; only refs the projection index holds can be chosen.
func turnReadingGoalOptions(projection ContextProjection) (map[string]string, map[string]string) {
	criteria := map[string]string{}
	labels := map[string]string{}
	for _, goal := range projection.Goals {
		if len(labels) >= turnReadingGoalLimit {
			break
		}
		ref := strings.TrimSpace(stringValue(goal["ref"]))
		if ref == "" || stringValue(goal["status"]) != "active" {
			continue
		}
		if entry, ok := projection.ReferenceIndex.ByRef[ref]; !ok || entry.Kind != ContextReferenceGoal {
			continue
		}
		description := truncateRunes(firstNonEmpty(strings.TrimSpace(stringValue(goal["description"])), strings.TrimSpace(stringValue(goal["desired_outcome"]))), 160)
		if description == "" {
			continue
		}
		label := fmt.Sprintf("goal_%d", len(labels)+1)
		criteria[label], labels[label] = description, ref
	}
	if len(labels) == 0 {
		return nil, nil
	}
	criteria[turnReadingNone] = "not clearly about any of these goals"
	return criteria, labels
}

func turnReadingCandidates(projection ContextProjection, enabled func(string) bool) ([]decision.Candidate, map[string]string) {
	var candidates []decision.Candidate
	if enabled(replyAffectPoint) {
		candidates = append(candidates, decision.Candidate{Point: replyAffectPoint, ID: "reply_affect", Question: decision.Question{Type: "choice", Instructions: replyAffectInstructions, Criteria: replyAffectCriteria}})
	}
	if enabled(replyRelationshipPoint) {
		candidates = append(candidates, decision.Candidate{Point: replyRelationshipPoint, ID: "reply_relationship", Question: decision.Question{Type: "choice", Instructions: replyRelationshipInstructions, Criteria: replyRelationshipCriteria}})
	}
	var goalLabels map[string]string
	if enabled(replyGoalPoint) {
		var criteria map[string]string
		if criteria, goalLabels = turnReadingGoalOptions(projection); len(goalLabels) > 0 {
			candidates = append(candidates, decision.Candidate{Point: replyGoalPoint, ID: "reply_goal", Question: decision.Question{Type: "choice", Instructions: replyGoalInstructions, Criteria: criteria}})
		}
	}
	return candidates, goalLabels
}

// readTurnResult applies one admitted answer to the reading and returns the
// decision status it is recorded with.
func (r *turnReading) readTurnResult(candidateID string, outcome decision.Outcome, goalLabels map[string]string) (bool, string, string) {
	answer := string(outcome)
	switch candidateID {
	case "reply_affect":
		if replyAffectCriteria[answer] == "" {
			return true, "original_used", ""
		}
		r.Affect = answer
		return true, "applied", "reply_affect_" + answer
	case "reply_relationship":
		if replyRelationshipCriteria[answer] == "" {
			return true, "original_used", ""
		}
		r.Relationship = answer
		return true, "applied", "reply_relationship_" + answer
	case "reply_goal":
		if ref := goalLabels[answer]; ref != "" {
			r.GoalRefs = []string{ref}
			return true, "applied", "reply_concerns_goal"
		}
		if answer == turnReadingNone {
			return true, "applied", "reply_concerns_no_goal"
		}
		return true, "original_used", ""
	}
	return false, "", ""
}

// turnReadingAppraisal is the Core-computed appraisal for a reading. No
// change of feeling yields no appraisal and therefore no state revision.
func turnReadingAppraisal(reading turnReading) map[string]any {
	values, ok := turnAffectAppraisal[reading.Affect]
	if !ok {
		return nil
	}
	significance := 0.0
	if reading.Relationship == "closer" || reading.Relationship == "distant" {
		significance = 0.6
	}
	congruence := 0.5
	if len(reading.GoalRefs) > 0 {
		congruence = 0.5 + (values["reward"]-0.5)/2 - values["loss"]/2
	}
	direction := "neutral"
	switch reading.Affect {
	case "much_better", "better":
		direction = "positive"
	case "worse", "much_worse", "tense":
		direction = "negative"
	}
	return map[string]any{
		"relevance": values["relevance"], "goal_congruence": clampUnit(congruence), "reward": values["reward"], "loss": values["loss"],
		"social_threat": values["social_threat"], "controllability": values["controllability"], "responsibility": 0.5,
		"relationship_significance": significance, "expected_effect": values["expected_effect"],
		// The settlement binds current_message to the turn's source fact.
		"evidence_refs": []any{"current_message"}, "event_kind": "conversation_turn", "direction": direction,
	}
}

// applyTurnReadingToDecision writes the reading into the frozen decision the
// unified turn settlement already consumes: the appraisal (replacing any
// model-written numbers) and the goal evidence candidates.
func applyTurnReadingToDecision(decision map[string]any, reading turnReading) {
	if appraisal := turnReadingAppraisal(reading); appraisal != nil {
		decision["appraisal"] = appraisal
		delete(decision, "cognitive_state_transition")
	}
	if len(reading.GoalRefs) == 0 {
		return
	}
	candidates := arrayValue(decision["goal_event_candidates"])
	for _, ref := range reading.GoalRefs {
		present := false
		for _, raw := range candidates {
			if strings.TrimSpace(stringValue(mapValue(raw)["goal_ref"])) == ref {
				present = true
			}
		}
		if !present && len(candidates) < 8 {
			candidates = append(candidates, map[string]any{"goal_ref": ref, "source": "system_one_turn_reading"})
		}
	}
	decision["goal_event_candidates"] = candidates
}

func (run *privateReplyRun) storeTurnReading(callID string, reading turnReading) {
	if run == nil || strings.TrimSpace(callID) == "" {
		return
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.TurnReadings == nil {
		run.TurnReadings = map[string]turnReading{}
	}
	run.TurnReadings[callID] = reading
}

// publishedTurnReading is the reading of the last committed reply in
// results that the published-message path read (T-398); it travels on the
// reply's result as "turn_reading".
func publishedTurnReading(results []CapabilityResult) (turnReading, string, bool) {
	var found turnReading
	var messageID string
	ok := false
	for _, reply := range committedConversationReplyResults(results) {
		raw, present := mapValue(reply.Output)["turn_reading"]
		if !present {
			continue
		}
		var reading turnReading
		if err := json.Unmarshal(jsonBytes(raw), &reading); err != nil || reading.empty() {
			continue
		}
		found, messageID, ok = reading, stringValue(mapValue(reply.Output)["target_ref"]), true
	}
	return found, messageID, ok
}

func publishedReplyEffectKey(messageID string) string { return "message:" + messageID }

func (run *privateReplyRun) turnReading(callID string) (turnReading, bool) {
	if run == nil {
		return turnReading{}, false
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	reading, ok := run.TurnReadings[callID]
	return reading, ok
}

// Relationship metrics are open keys in 0..1. These three are the ones the
// creation editor offers; a row created without numbers, including NPC rows
// from world encounters, starts from this baseline.
var relationshipMetricKeys = []string{"familiarity", "trust", "affection"}

func relationshipBaselineMetrics(targetActorType string) map[string]any {
	if targetActorType == "npc" {
		return map[string]any{"familiarity": 0.1, "trust": 0.4, "affection": 0.4}
	}
	return map[string]any{"familiarity": 0.3, "trust": 0.5, "affection": 0.5}
}

// withRelationshipBaseline fills missing metric keys from the baseline and
// reports whether anything was filled.
func withRelationshipBaseline(metrics map[string]any, targetActorType string) (map[string]any, bool) {
	result := cloneMap(metrics)
	if result == nil {
		result = map[string]any{}
	}
	filled := false
	for key, value := range relationshipBaselineMetrics(targetActorType) {
		if _, ok := numberFloat(result[key]); !ok {
			result[key], filled = value, true
		}
	}
	return result, filled
}

// turnRelationshipDelta is the Core policy step for one judged exchange.
func turnRelationshipDelta(direction string) (map[string]float64, string, bool) {
	switch direction {
	case "closer":
		return map[string]float64{"familiarity": turnRelationshipStep, "trust": turnRelationshipStep, "affection": turnRelationshipStep}, "improving", true
	case "distant":
		return map[string]float64{"trust": -turnRelationshipStep, "affection": -turnRelationshipStep}, "declining", true
	}
	return nil, "", false
}

// applyTurnRelationshipTx revises the Fluctlight's relationship with the
// person it is talking to after System One judged the exchange moved it. A
// missing row is created from the baseline; empty metrics are filled first.
func applyTurnRelationshipTx(ctx context.Context, tx pgx.Tx, fluctlightID, targetActorID, profileID, direction, evidenceID string) error {
	delta, trend, ok := turnRelationshipDelta(direction)
	targetActorID = strings.TrimSpace(targetActorID)
	if !ok || targetActorID == "" || targetActorID == fluctlightID {
		return nil
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		_ = tx.QueryRow(ctx, `SELECT COALESCE(active_profile_id,'default') FROM public.fluctlight_personality_runtime WHERE fluctlight_id=$1`, fluctlightID).Scan(&profileID)
	}
	if profileID == "" {
		profileID = "default"
	}
	var actorType string
	if err := tx.QueryRow(ctx, `SELECT actor_type FROM public.actors WHERE id=$1`, targetActorID).Scan(&actorType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	var id, rowTrend string
	var roleRaw, metricsRaw, emotionalRaw []byte
	var summary *string
	var revision int
	err := tx.QueryRow(ctx, `SELECT id,role,metrics,trend,summary,emotional_association,revision FROM public.relationships WHERE owner_fluctlight_id=$1 AND target_actor_id=$2 AND (profile_id=$3 OR profile_id IS NULL) ORDER BY CASE WHEN profile_id=$3 THEN 0 ELSE 1 END,updated_at DESC LIMIT 1 FOR UPDATE`, fluctlightID, targetActorID, profileID).Scan(&id, &roleRaw, &metricsRaw, &rowTrend, &summary, &emotionalRaw, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		id = "relationship_" + stableDigest(fluctlightID+":"+profileID+":"+targetActorID)
		roleRaw, metricsRaw, emotionalRaw, rowTrend, revision = jsonBytes(map[string]any{"label": "unknown", "addressing": map[string]any{}}), jsonBytes(map[string]any{}), jsonBytes(map[string]any{}), "stable", 0
		if _, err = tx.Exec(ctx, `INSERT INTO public.relationships(id,owner_fluctlight_id,profile_id,target_actor_id,role,metrics,trend,summary,emotional_association,provenance,revision) VALUES($1,$2,$3,$4,$5,'{}','stable',NULL,'{}',$6,0) ON CONFLICT (id) DO NOTHING`, id, fluctlightID, nullableString(profileID), targetActorID, roleRaw, jsonBytes(map[string]any{"source": "turn_reading", "evidence_refs": []any{evidenceID}})); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	metrics, err := validateRelationshipMetrics(decodeObject(metricsRaw))
	if err != nil {
		metrics = map[string]any{}
	}
	metrics, _ = withRelationshipBaseline(metrics, actorType)
	for key, step := range delta {
		metrics[key] = clampUnit(numberOrZero(metrics[key]) + step)
	}
	next := revision + 1
	provenance := map[string]any{"source": "turn_reading", "direction": direction, "evidence_refs": []any{evidenceID}}
	command, err := tx.Exec(ctx, `UPDATE public.relationships SET metrics=$2,trend=$3,provenance=$4,revision=$5,last_meaningful_interaction_at=now(),updated_at=now() WHERE id=$1 AND revision=$6`, id, jsonBytes(metrics), trend, jsonBytes(provenance), next, revision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.relationship_revisions(id,relationship_id,revision,base_revision,role,metrics,trend,summary,emotional_association,evidence_refs,actor_id,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT DO NOTHING`,
		"relationship_revision_"+stableDigest("turn:"+evidenceID+":"+id), id, next, revision, roleRaw, jsonBytes(metrics), trend, summary, emotionalRaw, jsonBytes([]any{evidenceID}), fluctlightID, "turn-reading:"+evidenceID+":"+id)
	return err
}

// settleWakeUpTurnReadingTx applies the reading of a proactive message with
// its WakeUp fact: the Core appraisal (source: the fact) and one relationship
// step with the conversation's owner. A goal reading is not linked here; goal
// evidence binds to conversation turns.
func (a *App) settleWakeUpTurnReadingTx(ctx context.Context, tx pgx.Tx, fluctlightID, factID, actionType, actionID string, stateRevision int, conversationID string, projection ContextProjection, reading turnReading) error {
	stages := map[string]any{}
	applyTurnReadingToDecision(stages, turnReading{Affect: reading.Affect, Relationship: reading.Relationship})
	if len(mapValue(stages["appraisal"])) > 0 {
		if _, err := freezeDecisionInfluences(stages, projection, false); err != nil {
			return err
		}
		if err := a.applyFrozenCognitiveStagesTx(ctx, tx, fluctlightID, factID, stages, actionType, actionID, stateRevision); err != nil {
			return err
		}
	}
	owner := ""
	if conversationID != "" {
		if err := tx.QueryRow(ctx, `SELECT owner_actor_id FROM public.fluctlight_direct_conversations WHERE fluctlight_actor_id=$1 AND conversation_id=$2`, fluctlightID, conversationID).Scan(&owner); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	return applyTurnRelationshipTx(ctx, tx, fluctlightID, owner, projection.ReferenceIndex.ActiveProfileID, reading.Relationship, factID)
}
