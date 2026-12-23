package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

func TestDurableTurnDiagnosticsUseTheSameInboxStatusAsChat(t *testing.T) {
	ctx, repository, app, owner, fid, conversation := durableReplyFixture(t, "diagnostic-source")
	accepted, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": fid, "text": "诊断必须找到这一条", "turn_id": "diagnostic-turn", "idempotency_key": "diagnostic-key"})
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"correlationId": {"turn:diagnostic-turn"}}
	for _, state := range []string{"pending", "claimed", "failed", "processed"} {
		if _, err := repository.Pool().Exec(ctx, `UPDATE public.cognition_inbox SET status=$2::varchar,error_code=CASE WHEN $2::varchar='failed' THEN 'provider_gateway_timeout' ELSE NULL END WHERE id=$1`, accepted.InboxID, state); err != nil {
			t.Fatal(err)
		}
		app.DiagnosticDebugReadEnabled = true // Explicit authorization for raw diagnostic assertions.
		page, err := app.OwnerDiagnosticRecords(ctx, owner, "turns", query)
		if err != nil || len(arrayValue(page["items"])) != 1 {
			t.Fatal(page, err)
		}
		data := mapValue(mapValue(arrayValue(page["items"])[0])["data"])
		want := map[string]string{"pending": "pending", "claimed": "running", "failed": "failed", "processed": "completed"}[state]
		if data["status"] != want || data["turn_id"] != "diagnostic-turn" {
			t.Fatal(state, data)
		}
	}
}

func TestStaleProviderRecoveryNeverFailsARunningDurableIntentByAge(t *testing.T) {
	ctx, repository, app, owner, fid, conversation := durableReplyFixture(t, "stale-intent")
	accepted, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": fid, "text": "仍在执行", "turn_id": "still-running", "idempotency_key": "still-running"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='started',started_at=now()-interval '2 hours' WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RecoverStaleModelRuns(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.platform_workflow_intents WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID).Scan(&status); err != nil || status != "started" {
		t.Fatal(status, err)
	}
}

func durableReplyFixture(t *testing.T, suffix string) (context.Context, *PostgresRepository, *App, string, string, string) {
	t.Helper()
	ctx, repository, app, ownerID, fluctlightID, conversationID := setupMixedMediaReplyTurn(t, suffix, fakeProviderResult{ToolCalls: mixedImageReplyToolCalls()})
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','revision-1') ON CONFLICT(human_actor_id) DO NOTHING`, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, repository, app, ownerID, fluctlightID, conversationID
}

func TestDurableBrowserObserverDisconnectDoesNotCancelWorker(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "disconnect")
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "断线后继续", "idempotency_key": "durable-disconnect", "turn_id": "durable-disconnect-turn", "attachment_refs": []any{}}
	observerCtx, disconnect := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- app.StreamDurableTurn(observerCtx, httptest.NewRecorder(), ownerID, conversationID, payload)
	}()
	inboxID := "inbox_" + stableDigest("turn:durable-disconnect")
	deadline := time.After(5 * time.Second)
	for {
		var count int
		if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("browser turn was not accepted")
		case <-time.After(10 * time.Millisecond):
		}
	}
	disconnect()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("observer disconnect error = %v", err)
	}
	var status string
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("inbox after disconnect = %q, err=%v", status, err)
	}
	result, err := app.ProcessCognitionInbox(ctx, inboxID)
	if err != nil || stringValue(result["status"]) != "committed" {
		t.Fatalf("worker result=%#v err=%v", result, err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&status); err != nil || status != "processed" {
		t.Fatal("reply committed without processed inbox", status, err)
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 || page.Messages[0].TurnStatus != "completed" || page.Messages[1].Text != "诶？真的要看啊。" {
		t.Fatalf("history after worker = %#v result=%#v", page.Messages, result)
	}
}

func TestDurableObserverEmitsWorkerCommittedReplyAndTerminal(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "observed-worker")
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "等待后台回复", "idempotency_key": "durable-observed", "turn_id": "durable-observed-turn", "attachment_refs": []any{}}
	response := httptest.NewRecorder()
	done := make(chan error, 1)
	go func() { done <- app.StreamDurableTurn(ctx, response, ownerID, conversationID, payload) }()
	inboxID := "inbox_" + stableDigest("turn:durable-observed")
	deadline := time.After(5 * time.Second)
	for {
		var count int
		if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("turn was not accepted")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err := app.ProcessCognitionInbox(ctx, inboxID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("observer did not see Worker completion")
	}
	frames := make([]map[string]any, 0)
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		var frame map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, frame)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || stringValue(frames[0]["type"]) != "action_result" || stringValue(frames[1]["type"]) != "action_result" || stringValue(mapValue(mapValue(frames[1]["payload"])["message"])["text"]) != "诶？真的要看啊。" || stringValue(frames[2]["type"]) != "completed" {
		t.Fatalf("durable observer frames=%#v", frames)
	}
}

func TestDurableObserverReceivesDirectMainReply(t *testing.T) {
	calls := 0
	router := newFakeProviderRouter().otherwise(func(map[string]any) fakeProviderResult {
		calls++
		decision := map[string]any{"action_type": "reply", "response_intent": "回应", "influences": []any{}}
		return fakeProviderResult{ToolCalls: []map[string]any{nativePersonaToolCall("durable-direct-reply", conversationReplyCapabilityName, map[string]any{"text": "这是主模型的一次回复。", "decision": decision})}}
	})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "durable-direct", router)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	payload := map[string]any{"fluctlight_id": fid, "text": "你好", "turn_id": "durable-direct-turn", "idempotency_key": "durable-direct", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, owner, conversation, payload)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	done := make(chan error, 1)
	go func() { done <- app.StreamDurableTurn(ctx, response, owner, conversation, payload) }()
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("durable observer did not receive the committed direct reply")
	}
	var frames []map[string]any
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		var frame map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, frame)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(frames) != 3 || frames[0]["type"] != "action_result" || frames[1]["type"] != "action_result" || stringValue(mapValue(mapValue(frames[1]["payload"])["message"])["text"]) != "这是主模型的一次回复。" || frames[2]["type"] != "completed" {
		t.Fatalf("durable direct frames=%#v model calls=%d", frames, calls)
	}
}

func TestExplicitCancelIsRetryableWithoutDuplicateUserMessage(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "cancel")
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "取消再试", "idempotency_key": "durable-cancel", "turn_id": "durable-cancel-turn", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.CancelTurn(ctx, "unrelated-actor", conversationID, accepted.TurnID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unauthorized cancellation error = %v", err)
	}
	if err := app.CancelTurn(ctx, ownerID, conversationID, accepted.TurnID); err != nil {
		t.Fatal(err)
	}
	var intentStatus string
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.platform_workflow_intents WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID).Scan(&intentStatus); err != nil || intentStatus != "cancelled" {
		t.Fatalf("cancelled workflow intent=%q err=%v", intentStatus, err)
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].TurnStatus != "cancelled" {
		t.Fatalf("cancelled history=%#v err=%v", page.Messages, err)
	}
	if result, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil || stringValue(result["status"]) != "failed" {
		t.Fatalf("cancelled worker result=%#v err=%v", result, err)
	}
	reopened, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil || reopened.InboxID != accepted.InboxID || stringValue(reopened.UserMessage["id"]) != stringValue(accepted.UserMessage["id"]) {
		t.Fatalf("reopened=%#v err=%v", reopened, err)
	}
	var retryWorkflowID string
	if err := repository.Pool().QueryRow(ctx, `SELECT status,workflow_id FROM public.platform_workflow_intents WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID).Scan(&intentStatus, &retryWorkflowID); err != nil || intentStatus != "pending" || retryWorkflowID == "cognition:"+accepted.InboxID {
		t.Fatalf("retried intent=%q/%q err=%v", intentStatus, retryWorkflowID, err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	page, err = repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].TurnStatus != "completed" {
		t.Fatalf("retried history=%#v err=%v", page.Messages, err)
	}
	var userCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE conversation_id=$1 AND kind='user'`, conversationID).Scan(&userCount); err != nil || userCount != 1 {
		t.Fatalf("user messages=%d err=%v", userCount, err)
	}
}

func TestWakeUpSupervisorRepairsStrandedSupersededClock(t *testing.T) {
	ctx, repository, app, _, fluctlightID, _ := durableReplyFixture(t, "wakeup-repair")
	intentID := "wake_up_intent:" + fluctlightID
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='superseded',next_attempt_at=NULL,last_error='superseded_by_cognition' WHERE intent_id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var due time.Time
	if err := repository.Pool().QueryRow(ctx, `SELECT status,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, intentID).Scan(&status, &due); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || time.Until(due) < 9*time.Minute || time.Until(due) > 11*time.Minute {
		t.Fatalf("repaired WakeUp status=%q due=%s", status, due)
	}
}

func TestAcceptedUserMessageOwnsWakeUpIdleEpochAndAbsolutePhases(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "idle-phases")
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "我回来了", "idempotency_key": "idle-phases-first", "turn_id": "idle-phases-turn", "attachment_refs": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	intentID := "wake_up_intent:" + fluctlightID
	var status string
	var payload []byte
	var due time.Time
	readClock := func() map[string]any {
		t.Helper()
		if err := repository.Pool().QueryRow(ctx, `SELECT status,payload,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, intentID).Scan(&status, &payload, &due); err != nil {
			t.Fatal(err)
		}
		return decodeObject(payload)
	}
	clock := readClock()
	t0, err := time.Parse(time.RFC3339Nano, stringValue(accepted.UserMessage["created_at"]))
	if err != nil {
		t.Fatal(err)
	}
	displayTime := t0
	if err := repository.Pool().QueryRow(ctx, `SELECT created_at FROM public.conversation_messages WHERE id=$1`, stringValue(accepted.UserMessage["id"])).Scan(&t0); err != nil {
		t.Fatal(err)
	}
	if !displayTime.Equal(t0.Truncate(time.Millisecond)) {
		t.Fatal("public timestamp violated millisecond contract")
	}
	if clock["idle_epoch"] != accepted.UserMessage["id"] || clock["idle_phase"] != "first_10m" || !due.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("accepted user message did not set first idle phase: status=%q payload=%s due=%s t0=%s", status, payload, due, t0)
	}
	if err := app.scheduleWakeUpAfterCognition(ctx, fluctlightID); err != nil {
		t.Fatal(err)
	}
	clock = readClock()
	if status != "completed" || !due.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("cognition completion shifted last-user idle clock: status=%q payload=%s due=%s", status, payload, due)
	}
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='running',payload=jsonb_set(payload,'{cycle}','1'::jsonb) WHERE intent_id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	if err := withTransaction(ctx, repository.Pool(), func(tx pgx.Tx) error {
		_, err := updateWakeUpNextDueTx(ctx, tx, fluctlightID, 1, t0.Add(10*time.Minute), wakeUpCadencePlan{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	clock = readClock()
	if clock["idle_phase"] != wakeUpPhaseRoutine || !due.Equal(t0.Add(40*time.Minute)) {
		t.Fatalf("first Wake-up without a short-term need did not schedule the 30-minute routine check: %s due=%s", payload, due)
	}
	if err := withTransaction(ctx, repository.Pool(), func(tx pgx.Tx) error {
		_, err := updateWakeUpNextDueTx(ctx, tx, fluctlightID, 1, t0.Add(11*time.Minute), wakeUpCadencePlan{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if replay := readClock(); replay["idle_phase"] != wakeUpPhaseRoutine || !due.Equal(t0.Add(40*time.Minute)) {
		t.Fatalf("duplicate Wake-up completion advanced phase twice: %s due=%s", payload, due)
	}
}

func TestNewUserIdleEpochFencesOldWakeUpFinalAndToolTransactions(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "idle-fence")
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "现在聊天", "idempotency_key": "idle-fence-message", "turn_id": "idle-fence-turn", "attachment_refs": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	intentID := "wake_up_intent:" + fluctlightID
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='running',payload=jsonb_set(payload,'{cycle}','1'::jsonb) WHERE intent_id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	staleCtx := WithWakeUpCycle(WithWakeUpIdleEpoch(WithLifecycleIntentID(ctx, intentID), "prior-message"), 1)
	beforeModel, err := app.ProcessWakeUp(staleCtx, fluctlightID, 1)
	if err != nil || beforeModel["status"] != "cancelled" {
		t.Fatalf("stale Wake-up started Provider work: %#v %v", beforeModel, err)
	}
	wakeID := "wake_up_" + stableDigest(fluctlightID+":"+jsonString(1))
	settlement, err := app.persistCommittedWakeUp(staleCtx, wakeID, fluctlightID, 1, ContextProjection{}, map[string]any{"action_type": "no_op"}, agentCommittedOutcome{}, conversationID, "no_op", "no_action_selected")
	if err != nil || settlement["status"] != "cancelled" {
		t.Fatalf("stale Wake-up final settlement was not cancelled: %#v %v", settlement, err)
	}
	called := false
	_, _, _, err = app.executeToolMutation(staleCtx, ToolExecutionRequest{FluctlightID: fluctlightID, Surface: CapabilitySurfaceWakeUp, CapabilityName: "moment.publish", OperationID: "stale-wake-tool"}, func(pgx.Tx) (CapabilityResult, error) {
		called = true
		return CapabilityResult{Status: "completed"}, nil
	})
	if err == nil || called {
		t.Fatalf("stale Wake-up Tool crossed locked execution fence: called=%v err=%v", called, err)
	}
	var wakeFacts int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.cognition_wakeups WHERE id=$1`, wakeID).Scan(&wakeFacts); err != nil || wakeFacts != 0 {
		t.Fatalf("stale Wake-up persisted a fact: count=%d err=%v", wakeFacts, err)
	}
	if accepted.UserMessage["id"] == "" {
		t.Fatal("accepted user message identity missing")
	}
}

func TestPublicationFailureDiagnosticRetainsBusinessCode(t *testing.T) {
	ctx, repo, app, owner, fluctlight, conversation := durableReplyFixture(t, "failure-code")
	accepted, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": fluctlight, "text": "回复失败诊断", "idempotency_key": "failure-code", "turn_id": "failure-code", "attachment_refs": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.failAgentTurnAfterRun(ctx, accepted.InboxID, agentCommittedOutcome{}, "agent_output_publication_failed", errors.New("cognition_visible_text_missing")); err != nil {
		t.Fatal(err)
	}
	var encoded []byte
	if err := repo.Pool().QueryRow(ctx, `SELECT payload FROM public.diagnostic_events WHERE event_type='agent.run.termination' AND correlation_id=$1 ORDER BY created_at DESC LIMIT 1`, accepted.CorrelationID).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	payload := decodeObject(encoded)
	if payload["failure_code"] != "agent_output_publication_failed" || payload["failure_stage"] != "output_publication" || payload["safe_cause"] != "cognition_visible_text_missing" {
		t.Fatal("post-run error boundary lost", payload)
	}
}

func TestCurrentFactsFailureDiagnosticIncludesBoundedGenerationSources(t *testing.T) {
	ctx, repo, app, owner, fluctlight, conversation := durableReplyFixture(t, "facts-source-diagnostic")
	accepted, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": fluctlight, "text": "事实冲突来源", "idempotency_key": "facts-source-diagnostic", "turn_id": "facts-source-diagnostic", "attachment_refs": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	expected, err := app.readCurrentFactsRevision(ctx, fluctlight)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `SELECT public.bump_fluctlight_context_generation_with_source($1,'memories','update','diagnostic-memory')`, fluctlight); err != nil {
		t.Fatal(err)
	}
	actual, err := app.readCurrentFactsRevision(ctx, fluctlight)
	if err != nil {
		t.Fatal(err)
	}
	mismatch := &currentFactsMismatch{Expected: expected, Actual: actual, Boundary: "settlement"}
	if err := app.failAgentTurnAfterRun(ctx, accepted.InboxID, agentCommittedOutcome{}, "agent_cognition_settlement_failed", mismatch); err != nil {
		t.Fatal(err)
	}
	var encoded []byte
	if err := repo.Pool().QueryRow(ctx, `SELECT payload FROM public.diagnostic_events WHERE event_type='agent.run.termination' AND correlation_id=$1 ORDER BY created_at DESC LIMIT 1`, accepted.CorrelationID).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	payload := decodeObject(encoded)
	provenance, ok := payload["current_facts_generation_sources"].(map[string]any)
	if !ok {
		t.Fatalf("generation provenance payload=%#v", payload["current_facts_generation_sources"])
	}
	if boolValue(provenance["available"]) != true || boolValue(provenance["complete"]) != true || intValue(provenance["observed_count"]) != 1 {
		t.Fatalf("generation provenance coverage missing: %#v", provenance)
	}
	sources := arrayValue(provenance["sources"])
	if len(sources) != 1 {
		t.Fatalf("generation provenance groups=%#v", sources)
	}
	source, ok := sources[0].(map[string]any)
	if !ok {
		t.Fatalf("generation provenance source type=%#v", sources[0])
	}
	if source["table"] != "memories" || source["operation"] != "update" || intValue(source["count"]) != 1 {
		t.Fatalf("generation provenance source=%#v", source)
	}
}

func TestCommittedReplyDegradationRearmsWakeUp(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "degraded-followup")
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "提交后结算失败", "idempotency_key": "durable-degraded", "turn_id": "durable-degraded-turn", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.conversation_heads SET next_sequence=3 WHERE conversation_id=$1`, conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_messages(id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key,turn_id,source_fact_id,correlation_id) VALUES($1,$2,2,$3,'assistant','已提交的回复','[]',$4,$5,$6,$7)`, "degraded-assistant", conversationID, fluctlightID, "assistant:"+accepted.TurnID, accepted.TurnID, accepted.InboxID, accepted.CorrelationID); err != nil {
		t.Fatal(err)
	}
	if err := app.failAgentTurnAfterRun(ctx, accepted.InboxID, agentCommittedOutcome{}, "agent_final_contract_invalid", errors.New("structured output missing required field")); err != nil {
		t.Fatal(err)
	}
	var termination []byte
	if err := repository.Pool().QueryRow(ctx, `SELECT payload FROM public.diagnostic_events WHERE event_type='agent.run.termination' AND correlation_id=$1 ORDER BY created_at DESC LIMIT 1`, accepted.CorrelationID).Scan(&termination); err != nil {
		t.Fatal(err)
	}
	if payload := decodeObject(termination); payload["safe_cause"] != "structured output missing required field" || payload["stage"] != "final_contract" {
		t.Fatalf("Agent termination cause missing: %#v", payload)
	}
	var wakeUpStatus string
	var nextWakeUp time.Time
	if err := repository.Pool().QueryRow(ctx, `SELECT status,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+fluctlightID).Scan(&wakeUpStatus, &nextWakeUp); err != nil || wakeUpStatus != "completed" || time.Until(nextWakeUp) < 9*time.Minute || time.Until(nextWakeUp) > 11*time.Minute {
		t.Fatalf("degraded reply WakeUp=%q due=%s err=%v", wakeUpStatus, nextWakeUp, err)
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].TurnStatus != "completed" {
		t.Fatalf("degraded reply history=%#v err=%v", page.Messages, err)
	}
}

func TestProviderFailureExposesRetryableTurnAndReusesUserMessage(t *testing.T) {
	failing := projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return embeddingHTTPResponse(request, http.StatusServiceUnavailable, `{"error":"temporary"}`), nil
	})
	ctx, repository, app, ownerID, fluctlightID, conversationID := setupMixedMediaReplyTurnWithTransport(t, "provider-failure", failing)
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "失败后重试", "idempotency_key": "durable-provider-failure", "turn_id": "durable-provider-failure-turn", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err == nil {
		t.Fatal("Provider failure was accepted as success")
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].TurnStatus != "failed" || page.Messages[0].TurnErrorCode == "" {
		t.Fatalf("failed history=%#v err=%v", page.Messages, err)
	}
	reply := []map[string]any{{"id": "call_retry_reply", "type": "function", "function": map[string]any{"name": "conversation.reply", "arguments": jsonString(map[string]any{"text": "重试成功"})}}}
	app.Provider.HTTP = &http.Client{Transport: newConversationToolLoopTransport(fakeProviderResult{ToolCalls: reply})}
	reopened, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil || reopened.InboxID != accepted.InboxID {
		t.Fatalf("retry acceptance=%#v err=%v", reopened, err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	page, err = repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].TurnStatus != "completed" || page.Messages[1].Text != "重试成功" {
		t.Fatalf("retry history=%#v err=%v", page.Messages, err)
	}
}

func TestWorkerPreservesOwnerAuthorizationForActorSender(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "actor-sender")
	senderID := "mixed-sender-actor-sender"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'fluctlight','active')`, senderID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, senderID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'member','active')`, conversationID, senderID); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"fluctlight_id": fluctlightID, "sender_actor_id": senderID, "text": "由另一位 Actor 发出", "idempotency_key": "durable-actor-sender", "turn_id": "durable-actor-sender-turn", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].AuthorActorID != senderID || page.Messages[0].TurnStatus != "completed" {
		t.Fatalf("actor sender history=%#v err=%v", page.Messages, err)
	}
}

func TestExplicitCancelStopsRunningProviderAndFencesLateReply(t *testing.T) {
	started := make(chan struct{})
	var signalOnce sync.Once
	blocking := projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		signalOnce.Do(func() { close(started) })
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	ctx, repository, app, ownerID, fluctlightID, conversationID := setupMixedMediaReplyTurnWithTransport(t, "running-cancel", blocking)
	redisServer, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer redisServer.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	defer redisClient.Close()
	app.Redis = redisClient
	app.Provider.redis = redisClient
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "停止正在运行的模型", "idempotency_key": "durable-running-cancel", "turn_id": "durable-running-cancel-turn", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, processErr := app.ProcessCognitionInbox(ctx, accepted.InboxID); done <- processErr }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Provider did not start")
	}
	if err := app.CancelTurn(ctx, ownerID, conversationID, accepted.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AcceptTurn(ctx, ownerID, conversationID, payload); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry before cancellation settlement error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Provider did not stop after explicit cancellation")
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].TurnStatus != "cancelled" || page.Messages[0].TurnRetryable {
		t.Fatalf("history after running cancellation=%#v err=%v", page.Messages, err)
	}
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='cancelled',completed_at=now() WHERE intent_id=$1 AND status='cancel_requested'`, "cognition_intent:"+accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	page, err = repository.History(ctx, conversationID, ownerID, nil, 50)
	if err != nil || !page.Messages[0].TurnRetryable {
		t.Fatalf("retry readiness after terminal cancellation=%#v err=%v", page.Messages, err)
	}
}

func TestNativeProseFailureDurableRetryPreservesSenderIdentity(t *testing.T) {
	prose := newConversationToolLoopTransport(fakeProviderResult{Text: "This final prose does not publish a private message"})
	ctx, repository, app, ownerID, fluctlightID, conversationID := setupMixedMediaReplyTurnWithTransport(t, "native-prose-retry", prose)
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "原生失败重试", "turn_id": "native-prose-retry-turn", "idempotency_key": "native-prose-retry-key", "attachment_refs": []any{}, "sender_timezone": "Asia/Shanghai", "sender_utc_offset_minutes": 480, "sender_sent_at": "2026-10-12T07:42:00.123Z"}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err == nil || !strings.Contains(err.Error(), "conversation_native_output_missing") {
		t.Fatalf("prose failure=%v", err)
	}
	page, err := repository.History(ctx, conversationID, ownerID, nil, 10)
	if err != nil || len(page.Messages) != 1 || !page.Messages[0].TurnRetryable || page.Messages[0].TurnStatus != "failed" {
		t.Fatalf("failed history=%#v err=%v", page, err)
	}
	original := page.Messages[0]
	var oldWorkflowID string
	if err := repository.Pool().QueryRow(ctx, `SELECT workflow_id FROM public.platform_workflow_intents WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID).Scan(&oldWorkflowID); err != nil {
		t.Fatal(err)
	}
	reply := []map[string]any{{"id": "native-prose-retry-reply", "type": "function", "function": map[string]any{"name": conversationReplyCapabilityName, "arguments": jsonString(map[string]any{"text": "真实重试回复"})}}}
	app.Provider.HTTP = &http.Client{Transport: newConversationToolLoopTransport(fakeProviderResult{ToolCalls: reply})}
	reopened, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil || reopened.InboxID != accepted.InboxID || reopened.TurnID != accepted.TurnID || stringValue(reopened.UserMessage["id"]) != original.ID {
		t.Fatalf("retry identity=%#v err=%v", reopened, err)
	}
	var workflowID string
	if err := repository.Pool().QueryRow(ctx, `SELECT workflow_id FROM public.platform_workflow_intents WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID).Scan(&workflowID); err != nil || workflowID == oldWorkflowID {
		t.Fatalf("retry did not create fresh attempt: %s %s %v", oldWorkflowID, workflowID, err)
	}
	if _, err := app.ProcessCognitionInbox(ctx, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	page, err = repository.History(ctx, conversationID, ownerID, nil, 10)
	if err != nil || len(page.Messages) != 2 || page.Messages[0].TurnStatus != "completed" || page.Messages[1].Text != "真实重试回复" {
		t.Fatalf("retry history=%#v err=%v", page, err)
	}
	user := page.Messages[0]
	if user.ID != original.ID || user.TurnID != original.TurnID || user.IdempotencyKey != original.IdempotencyKey || user.SenderTimezone == nil || original.SenderTimezone == nil || *user.SenderTimezone != *original.SenderTimezone || user.SenderUTCOffsetMinutes == nil || original.SenderUTCOffsetMinutes == nil || *user.SenderUTCOffsetMinutes != *original.SenderUTCOffsetMinutes || user.SenderSentAt == nil || original.SenderSentAt == nil || !user.SenderSentAt.Equal(*original.SenderSentAt) {
		t.Fatalf("sender snapshot changed: before=%#v after=%#v", original, user)
	}
	var users, replies int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FILTER(WHERE kind='user'),count(*) FILTER(WHERE kind='assistant') FROM public.conversation_messages WHERE conversation_id=$1`, conversationID).Scan(&users, &replies); err != nil || users != 1 || replies != 1 {
		t.Fatalf("message counts users=%d replies=%d err=%v", users, replies, err)
	}
}

func TestFailedConversationHistoryRetainsCommittedMutationRetryFence(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := durableReplyFixture(t, "partial-retry-history")
	payload := map[string]any{"fluctlight_id": fluctlightID, "text": "提交后的失败不能重放", "turn_id": "partial-retry-history-turn", "idempotency_key": "partial-retry-history-key", "attachment_refs": []any{}}
	accepted, err := app.AcceptTurn(ctx, ownerID, conversationID, payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, status string
		retryable    bool
	}{
		{"memory.recall", "completed", true}, {"memory_event", "failed", true}, {"memory_event", "completed", false}, {"media.image.generate", "accepted", false}, {"unknown_tool", "completed", false},
	} {
		partial := map[string]any{"capability_results": []any{map[string]any{"capability_name": test.name, "status": test.status}}}
		if _, err := repository.Pool().Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',error_code='agent_final_contract_invalid',payload=jsonb_set(payload,'{agent_partial}',$2::jsonb,true),processed_at=now() WHERE id=$1`, accepted.InboxID, jsonBytes(partial)); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='failed',completed_at=now() WHERE intent_id=$1`, "cognition_intent:"+accepted.InboxID); err != nil {
			t.Fatal(err)
		}
		page, err := repository.History(ctx, conversationID, ownerID, nil, 10)
		if err != nil || len(page.Messages) != 1 || page.Messages[0].TurnRetryable != test.retryable {
			t.Fatalf("%s/%s history=%#v err=%v", test.name, test.status, page, err)
		}
		if !test.retryable {
			if page.Messages[0].TurnErrorCode != "agent_partial_committed" {
				t.Fatalf("partial history=%#v", page.Messages[0])
			}
			if _, err := app.AcceptTurn(ctx, ownerID, conversationID, payload); err != nil {
				t.Fatal(err)
			}
			var status string
			if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.cognition_inbox WHERE id=$1`, accepted.InboxID).Scan(&status); err != nil || status != "failed" {
				t.Fatalf("committed turn reopened: %s %v", status, err)
			}
		}
	}
}
