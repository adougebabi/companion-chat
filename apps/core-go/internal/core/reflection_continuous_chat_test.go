package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// T-387: Reflection keeps working while the user keeps chatting.

type reflectionChatFixture struct {
	ctx          context.Context
	repository   *PostgresRepository
	ownerID      string
	fluctlightID string
	goalID       string
	turns        int
}

func seedReflectionChatFixture(t *testing.T, prefix string, turns int) reflectionChatFixture {
	t.Helper()
	ctx, repository := isolatedCoreTestRepository(t)
	f := reflectionChatFixture{ctx: ctx, repository: repository, ownerID: prefix + "-owner", fluctlightID: prefix + "-fluctlight", goalID: prefix + "-goal", turns: turns}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := repository.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	endpointID := prefix + "-endpoint"
	exec(`INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://reflection-chat.invalid','reflection-chat-secret','ready',now())`, endpointID)
	exec(`INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('reflection',$1,'reflection-chat-model','structured_output',4096,5,'{}')`, endpointID)
	exec(`INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active')`, f.ownerID, f.fluctlightID)
	exec(`INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{"personality_system":{"active_profile_id":"default","profiles":[{"id":"default","personality":{"openness":0.4},"behavioral_policy":{"response_style":"concise"}}]}}','{"timezone":"Asia/Shanghai"}','{"openness":0.4}','{"response_style":"concise"}','{}','{}')`, f.fluctlightID, f.ownerID)
	exec(`INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id) VALUES($1,'default')`, f.fluctlightID)
	exec(`INSERT INTO public.fluctlight_inner_states(fluctlight_id,revision,pad,mood,momentum,regulation,drives,conflicts,last_updated_at) VALUES($1,0,'{"pleasure":0,"arousal":0,"dominance":0}','{"label":"neutral","intensity":0}','{"value":0,"trend":0}','{"stress":0,"stability":0}','[]','[]',now())`, f.fluctlightID)
	exec(`INSERT INTO public.fluctlight_affect_profiles(fluctlight_id) VALUES($1)`, f.fluctlightID)
	exec(`INSERT INTO public.relationships(id,owner_fluctlight_id,profile_id,target_actor_id,role,metrics,trend,summary,emotional_association,provenance,revision) VALUES($1,$2,'default',$3,'{"label":"friend"}','{"familiarity":0.3,"trust":0.5,"affection":0.5}','stable','已有关系','{}','{}',0)`, prefix+"-relationship", f.fluctlightID, f.ownerID)
	now := time.Now().UTC()
	goal, goalRecord, err := CreateGoalAuthority(GoalAuthority{
		EntityID: f.goalID, SchemaVersion: goalAuthoritySchemaVersion, Ref: "goal:ctx_" + stableDigest(f.goalID),
		FluctlightID: f.fluctlightID, ProfileID: "default", DesiredOutcome: "学会做一道汤", SuccessCriteria: []string{"做出一锅汤"}, Motivation: "想照顾对方",
		Scope: "project", Importance: 0.7, Urgency: 0.5, Progress: 0, Status: GoalActive, Revision: 1, EvidenceRefs: []string{"foundation:goal"},
	}, []string{"foundation:goal"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := withTransaction(ctx, repository.Pool(), func(tx pgx.Tx) error {
		_, err := persistGoalAuthorityTx(ctx, tx, nil, goal, goalRecord, prefix+"-goal-create")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,$2,$3)`, f.fluctlightID, turns+1, turns)
	for sequence := 1; sequence <= turns; sequence++ {
		id := fmt.Sprintf("%s-turn-%d", prefix, sequence)
		exec(`INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,processed_at) VALUES($1,$2,$3,'conversation.turn',$4,$1,$1,$1,now(),'processed',now())`,
			id, f.fluctlightID, sequence, jsonBytes(map[string]any{"conversation_id": prefix + "-conversation", "text": fmt.Sprintf("第%d轮：今天一起试着做汤", sequence)}))
	}
	return f
}

func (f reflectionChatFixture) app(t *testing.T, respond func(body string) map[string]any) *App {
	t.Helper()
	transport := projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(request.Body)
		proposal := respond(string(body))
		response := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": jsonString(proposal)}}}}
		return embeddingHTTPResponse(request, http.StatusOK, string(jsonBytes(response))), nil
	})
	app := &App{DB: f.repository, Provider: &ProviderClient{DB: f.repository, HTTP: &http.Client{Transport: withControlledPersonaCompilation(transport)}}}
	seedLegacyTestWorkingPersonas(t, app)
	return app
}

// settleTurnDuringReflection does what a chat turn settled in the middle of a
// Reflection Provider call does: a newer inbox fact, cognition preemption, an
// inner-state step and a relationship step.
func (f reflectionChatFixture) settleTurnDuringReflection(t *testing.T, app *App) {
	t.Helper()
	sequence := f.turns + 1
	id := fmt.Sprintf("%s-late-turn", f.fluctlightID)
	if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status) VALUES($1,$2,$3,'conversation.turn','{"text":"我又来啦"}',$1,$1,$1,now(),'pending')`, id, f.fluctlightID, sequence); err != nil {
			return err
		}
		if err := supersedeLifecycleForCognitionTx(f.ctx, tx, f.fluctlightID); err != nil {
			return err
		}
		if _, err := tx.Exec(f.ctx, `UPDATE public.fluctlight_inner_states SET revision=revision+1 WHERE fluctlight_id=$1`, f.fluctlightID); err != nil {
			return err
		}
		_, err := tx.Exec(f.ctx, `UPDATE public.relationships SET revision=revision+1,metrics='{"familiarity":0.33,"trust":0.53,"affection":0.53}' WHERE owner_fluctlight_id=$1`, f.fluctlightID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.CancelLifecycleForCognition(f.ctx, f.fluctlightID, "cognition:"+id); err != nil {
		t.Fatal(err)
	}
}

func TestReflectionFinishesWhenUserKeepsChattingDuringIt(t *testing.T) {
	f := seedReflectionChatFixture(t, "t387-chatting", 3)
	intentID := "reflection_intent:t387-chatting"
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.platform_workflow_intents(intent_id,workflow_id,task_queue,intent_type,payload,status,started_at) VALUES($1,$1,'lifecycle','reflection.run',$2,'started',now())`, intentID, jsonBytes(map[string]any{"fluctlight_id": f.fluctlightID})); err != nil {
		t.Fatal(err)
	}
	var app *App
	app = f.app(t, func(body string) map[string]any {
		relationshipRef := regexp.MustCompile(`relationship:ctx_[a-f0-9]{32}`).FindString(body)
		if relationshipRef == "" {
			t.Fatalf("Reflection request omitted the relationship: %s", body)
		}
		// The user sends the next message while the model is still thinking.
		f.settleTurnDuringReflection(t, app)
		memory := reflectionMemorySemanticCandidate("create")
		memory["content"] = "我们约好一起学做汤"
		memory["evidence_refs"] = []any{"sequence:1", "sequence:2"}
		proposal := reflectionProposalV2Fixture([]any{memory})
		proposal["summary"] = "一起做汤这件事让关系更近"
		proposal["relationship_observations"] = []any{map[string]any{
			"target_ref": relationshipRef, "observation": "一起做事让彼此更亲近", "direction": "improve", "strength": 0.5, "confidence": 0.9,
			"evidence_refs": []any{"sequence:1", "sequence:2"}, "semantic_reason": "连续几轮都在一起计划",
		}}
		return proposal
	})
	result, err := app.ProcessReflection(WithLifecycleIntentID(f.ctx, intentID), f.fluctlightID, "t387-chatting")
	if err != nil || stringValue(result["status"]) != "applied" {
		t.Fatalf("Reflection did not finish while the user kept chatting: %#v err=%v", result, err)
	}
	var proposals, memories int
	var intentStatus string
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT
		(SELECT count(*) FROM public.cognition_reflection_proposals WHERE fluctlight_id=$1 AND status='applied'),
		(SELECT count(*) FROM public.memories WHERE owner_fluctlight_id=$1 AND content='我们约好一起学做汤'),
		(SELECT status FROM public.platform_workflow_intents WHERE intent_id=$2)`, f.fluctlightID, intentID).Scan(&proposals, &memories, &intentStatus); err != nil {
		t.Fatal(err)
	}
	if proposals != 1 || memories != 1 || intentStatus == "superseded" {
		t.Fatalf("proposals=%d memories=%d intent=%s", proposals, memories, intentStatus)
	}
	// The relationship step rebases on the turn that settled meanwhile.
	var revision int
	var metricsRaw []byte
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT revision,metrics FROM public.relationships WHERE owner_fluctlight_id=$1`, f.fluctlightID).Scan(&revision, &metricsRaw); err != nil {
		t.Fatal(err)
	}
	if trust := numberOrZero(decodeObject(metricsRaw)["trust"]); revision != 2 || trust <= 0.53 {
		t.Fatalf("relationship revision=%d metrics=%s, want the reflection step on top of the settled turn", revision, metricsRaw)
	}
	// The late turn belongs to the next window.
	var watermark int
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT watermark FROM public.cognition_reflection_windows WHERE fluctlight_id=$1`, f.fluctlightID).Scan(&watermark); err != nil || watermark != f.turns {
		t.Fatalf("watermark=%d err=%v, want %d", watermark, err, f.turns)
	}
}

func TestReflectionInvalidCandidateLeavesTheRestApplied(t *testing.T) {
	f := seedReflectionChatFixture(t, "t387-partial", 3)
	app := f.app(t, func(body string) map[string]any {
		goalRef := regexp.MustCompile(`goal:ctx_[a-f0-9]{32}`).FindString(body)
		relationshipRef := regexp.MustCompile(`relationship:ctx_[a-f0-9]{32}`).FindString(body)
		if goalRef == "" || relationshipRef == "" {
			t.Fatalf("Reflection request omitted refs: %s", body)
		}
		// The goal moves on while the model is thinking: its update is stale.
		if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.fluctlight_goals SET revision=revision+1 WHERE id=$1`, f.goalID); err != nil {
			t.Fatal(err)
		}
		memory := reflectionMemorySemanticCandidate("create")
		memory["content"] = "对方喜欢清淡的汤"
		memory["evidence_refs"] = []any{"sequence:1"}
		foreignMemory := reflectionMemorySemanticCandidate("create")
		foreignMemory["content"] = "来源不明的说法"
		foreignMemory["evidence_refs"] = []any{"sequence:999"}
		proposal := reflectionProposalV2Fixture([]any{foreignMemory, memory})
		proposal["summary"] = "部分候选有问题"
		proposal["goal_candidates"] = []any{map[string]any{
			"operation": "update", "target_ref": goalRef, "desired_outcome": "学会做两道汤", "success_criteria": []any{"做出两锅汤"},
			"motivation": "想照顾对方", "direction": "increase", "strength": 0.6, "confidence": 0.9, "evidence_refs": []any{"sequence:2"}, "semantic_reason": "对方很期待",
		}}
		proposal["relationship_observations"] = []any{map[string]any{
			"target_ref": relationshipRef, "observation": "聊得很投入", "direction": "improve", "strength": 0.5, "confidence": 0.9,
			"evidence_refs": []any{"sequence:2", "sequence:3"}, "semantic_reason": "连续几轮都很投入",
		}}
		// One item does not even fit its schema.
		proposal["preference_candidates"] = []any{map[string]any{"operation": "create", "key": "soup", "unexpected_field": true}}
		return proposal
	})
	result, err := app.ProcessReflection(f.ctx, f.fluctlightID, "t387-partial")
	if err != nil || stringValue(result["status"]) != "applied" {
		t.Fatalf("one bad candidate failed the whole reflection: %#v err=%v", result, err)
	}
	rows, err := f.repository.Pool().Query(f.ctx, `SELECT d.domain,d.candidate_index,d.disposition,d.reason_code FROM public.cognition_reflection_candidate_dispositions d WHERE d.fluctlight_id=$1 ORDER BY d.domain,d.candidate_index`, f.fluctlightID)
	if err != nil {
		t.Fatal(err)
	}
	dispositions := map[string]string{}
	for rows.Next() {
		var domain, disposition, reason string
		var index int
		if err := rows.Scan(&domain, &index, &disposition, &reason); err != nil {
			t.Fatal(err)
		}
		dispositions[fmt.Sprintf("%s/%d", domain, index)] = disposition + ":" + reason
	}
	rows.Close()
	for key := range dispositions {
		if strings.HasPrefix(key, "preference/") {
			t.Fatalf("schema-invalid preference item reached planning: %v", dispositions)
		}
	}
	want := map[string]string{
		"memory/0":       "rejected:foreign_evidence",
		"memory/1":       "accepted",
		"goal/0":         "rejected:reflection_goal_revision_stale",
		"relationship/0": "accepted",
	}
	for key, expected := range want {
		if got := dispositions[key]; !strings.HasPrefix(got, expected) {
			t.Fatalf("disposition %s=%q, want %q (all=%v)", key, got, expected, dispositions)
		}
	}
	var memories, relationshipRevision int
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT
		(SELECT count(*) FROM public.memories WHERE owner_fluctlight_id=$1 AND content='对方喜欢清淡的汤'),
		(SELECT revision FROM public.relationships WHERE owner_fluctlight_id=$1)`, f.fluctlightID).Scan(&memories, &relationshipRevision); err != nil {
		t.Fatal(err)
	}
	if memories != 1 || relationshipRevision != 1 {
		t.Fatalf("valid candidates were not applied: memories=%d relationship revision=%d", memories, relationshipRevision)
	}
	var desired string
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT desired_outcome FROM public.fluctlight_goals WHERE id=$1`, f.goalID).Scan(&desired); err != nil || desired != "学会做一道汤" {
		t.Fatalf("stale goal update leaked: %q err=%v", desired, err)
	}
}

func TestReflectionBecomesDueAfterEnoughTurnsWithoutQuietPeriod(t *testing.T) {
	enqueue := func(t *testing.T, f reflectionChatFixture, source string) (time.Time, map[string]any) {
		t.Helper()
		quietDue := time.Now().UTC().Add(reflectionQuietPeriod)
		if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
			return enqueueQuietPeriodReflectionIntentTx(f.ctx, tx, f.fluctlightID, source, quietDue, "conversation_quiet_period")
		}); err != nil {
			t.Fatal(err)
		}
		var due time.Time
		var payload []byte
		if err := f.repository.Pool().QueryRow(f.ctx, `SELECT next_attempt_at,payload FROM public.platform_workflow_intents WHERE intent_type='reflection.run' AND payload->>'fluctlight_id'=$1 AND status='pending'`, f.fluctlightID).Scan(&due, &payload); err != nil {
			t.Fatal(err)
		}
		return due, decodeObject(payload)
	}
	t.Run("fewer turns wait for the quiet period", func(t *testing.T) {
		f := seedReflectionChatFixture(t, "t387-few", reflectionTurnThreshold-1)
		due, payload := enqueue(t, f, "few-turns")
		if time.Until(due) < reflectionQuietPeriod-time.Minute || stringValue(payload["trigger"]) != "user_quiet_period" {
			t.Fatalf("due=%s payload=%v", due, payload)
		}
	})
	t.Run("enough unreflected turns are due now", func(t *testing.T) {
		f := seedReflectionChatFixture(t, "t387-many", reflectionTurnThreshold)
		due, payload := enqueue(t, f, "many-turns")
		if time.Until(due) > time.Minute || stringValue(payload["trigger"]) != "conversation_turn_count" {
			t.Fatalf("continuous chat did not trigger Reflection: due=%s payload=%v", due, payload)
		}
	})
	t.Run("turns already reflected do not count", func(t *testing.T) {
		f := seedReflectionChatFixture(t, "t387-reflected", reflectionTurnThreshold)
		if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.cognition_reflection_windows(fluctlight_id,watermark,state_revision,status) VALUES($1,$2,0,'idle')`, f.fluctlightID, reflectionTurnThreshold); err != nil {
			t.Fatal(err)
		}
		due, payload := enqueue(t, f, "reflected-turns")
		if time.Until(due) < reflectionQuietPeriod-time.Minute || stringValue(payload["trigger"]) != "user_quiet_period" {
			t.Fatalf("already reflected turns triggered again: due=%s payload=%v", due, payload)
		}
	})
	t.Run("a running reflection is not doubled", func(t *testing.T) {
		f := seedReflectionChatFixture(t, "t387-running", reflectionTurnThreshold)
		if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.platform_workflow_intents(intent_id,workflow_id,task_queue,intent_type,payload,status,started_at) VALUES('reflection_intent:t387-running','reflection:t387-running','lifecycle','reflection.run',$1,'started',now())`, jsonBytes(map[string]any{"fluctlight_id": f.fluctlightID})); err != nil {
			t.Fatal(err)
		}
		due, _ := enqueue(t, f, "running-turns")
		if time.Until(due) < reflectionQuietPeriod-time.Minute {
			t.Fatalf("a second Reflection was made due while one is running: due=%s", due)
		}
	})
}

func TestReflectionCandidateItemsAreJudgedOneByOne(t *testing.T) {
	schema := reflectionProposalV2ProviderSchema()
	memory := reflectionMemorySemanticCandidate("create")
	memory["evidence_refs"] = []any{"sequence:1"}
	value := reflectionProposalV2Fixture([]any{memory, map[string]any{"operation": "create"}})
	filtered, dropped := dropInvalidCandidateItems(value, schema, nil, "reflection", "reflection_proposal_v2")
	if len(dropped) != 1 || dropped[0].Field != "memory_candidates" || dropped[0].Index != 1 || len(arrayValue(filtered["memory_candidates"])) != 1 {
		t.Fatalf("filtered=%v dropped=%v", filtered["memory_candidates"], dropped)
	}
	if len(arrayValue(value["memory_candidates"])) != 2 {
		t.Fatal("the caller's value was mutated")
	}
	if _, dropped := dropInvalidCandidateItems(value, schema, nil, "cognitive_assessment", "cognitive_assessment_response"); dropped != nil {
		t.Fatal("other contracts must stay all-or-nothing")
	}
	allBad := reflectionProposalV2Fixture([]any{map[string]any{"operation": "create"}})
	if same, dropped := dropInvalidCandidateItems(allBad, schema, nil, "reflection", ""); dropped != nil || len(arrayValue(same["memory_candidates"])) != 1 {
		t.Fatal("a proposal whose every candidate is invalid must still fail validation")
	}

	raw := jsonBytes(map[string]any{
		"schema_version": reflectionProposalV2SchemaVersion, "summary": "s",
		"memory_candidates": []any{memory, map[string]any{"operation": "create", "unknown": 1}},
	})
	proposal, malformed, err := decodeReflectionProposalV2Partial(raw)
	if err != nil || len(proposal.MemoryCandidates) != 1 || len(malformed) != 1 {
		t.Fatalf("proposal=%#v malformed=%v err=%v", proposal, malformed, err)
	}
	if _, _, err := decodeReflectionProposalV2Partial(jsonBytes(map[string]any{"schema_version": reflectionProposalV2SchemaVersion, "summary": "s", "memory_candidates": []any{map[string]any{"unknown": 1}}})); err == nil {
		t.Fatal("all-malformed proposal became a successful no-change")
	}
	if _, _, err := decodeReflectionProposalV2Partial(jsonBytes(map[string]any{"schema_version": reflectionProposalV2SchemaVersion, "summary": "s", "legacy_candidates": []any{}})); err == nil {
		t.Fatal("unknown top-level key accepted")
	}
	if _, _, err := decodeReflectionProposalV2Partial(jsonBytes(map[string]any{"schema_version": reflectionProposalV2SchemaVersion, "summary": "s", "memory_candidates": map[string]any{}})); err == nil {
		t.Fatal("wrong container accepted")
	}
}
