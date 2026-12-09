package core

import (
	"context"
	"strings"
	"testing"

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/jackc/pgx/v5"
)

// T-397: a fact-only (Writer) reply only has its text once published; Core
// reads the committed message and runs what it says happened.
func TestPublishedWriterReplyRecordsThePromiseItMakes(t *testing.T) {
	extracted := map[string]any{"is_promise": true, "title": "下次给他做饭", "has_time": false, "starts_at": nil, "due_at": nil, "activity": "做饭", "place": ""}
	router := newFakeProviderRouter().
		on(replyEffectPromiseSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: extracted}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			if payload["model"] == "effects-writer" {
				return fakeProviderResult{Text: "好呀，说定了，下次给你做饭。"}
			}
			return fakeProviderResult{ToolCalls: []map[string]any{nativePersonaToolCall("writer-promise-reply", conversationReplyCapabilityName, map[string]any{})}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "published-writer-promise", router)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id,revision) VALUES($1,'default',0) ON CONFLICT(fluctlight_id) DO NOTHING`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "fact_only")
	writerRole := agentModelBindingKey(FormalAgentConversationReply, "private_reply")
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,timeout_seconds) VALUES($1,'mixed-endpoint-published-writer-promise','effects-writer',30)`, writerRole); err != nil {
		t.Fatal(err)
	}
	systemOne, fake := replyEffectsInvoker(t, map[string]string{"make or accept a promise": "yes"}, nil)
	// T-398: the Writer reply's reading settles with the turn.
	fake.probabilities = map[string]map[string]float64{
		"move the character's own feelings": {"much_better": 0.39, "better": 0.26, "none": 0.16, "tense": 0.12, "worse": 0.04, "much_worse": 0.03},
		"affect the relationship":           {"closer": 0.56, "none": 0.37, "distant": 0.07},
	}
	app.SystemOne = systemOne.app.SystemOne
	turn := map[string]any{"fluctlight_id": fid, "text": "那你下次给我做饭？", "idempotency_key": "published-writer-promise", "attachment_refs": []any{}}
	result, err := app.HandleTurn(ctx, owner, conversation, turn)
	if err != nil || !strings.Contains(stringValue(result.Assistant["text"]), "说定了") {
		t.Fatalf("turn: err=%v assistant=%v", err, result.Assistant)
	}
	var title string
	if err := repo.Pool().QueryRow(ctx, `SELECT title FROM public.owner_promise_links WHERE fluctlight_id=$1`, fid).Scan(&title); err != nil || title != "下次给他做饭" {
		rows, _ := repo.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'reply.%' OR event_type='adk.tool.result' ORDER BY created_at`)
		for rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Logf("%s %s", kind, truncateRunes(payload, 500))
		}
		rows.Close()
		t.Fatalf("Writer reply promise not recorded: %q %v", title, err)
	}
	// The committed message was read, not the model's empty arguments.
	effects := 0
	for _, request := range fake.requests {
		if !strings.Contains(request.State, "\"speech\"") {
			continue // tool selection and other System One points
		}
		effects++
		if !strings.Contains(request.State, "下次给你做饭") {
			t.Fatalf("effects did not read the committed message: %s", request.State)
		}
	}
	if effects != 1 {
		t.Fatalf("reply effects requests = %d", effects)
	}
	var read int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.diagnostic_events WHERE fluctlight_id=$1 AND event_type='reply.effects.read'`, fid).Scan(&read); err != nil || read != 1 {
		t.Fatalf("reply.effects.read = %d %v", read, err)
	}
	var readingDiag int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.diagnostic_events WHERE fluctlight_id=$1 AND event_type='reply.turn_reading' AND payload->>'message_id'=$2`, fid, stringValue(result.Assistant["id"])).Scan(&readingDiag); err != nil || readingDiag != 1 {
		t.Fatalf("reply.turn_reading with message_id=%q: count=%d err=%v", stringValue(result.Assistant["id"]), readingDiag, err)
	}
	var revisions, appraisals int
	var direction string
	if err := repo.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM public.relationship_revisions v JOIN public.relationships r ON r.id=v.relationship_id WHERE r.owner_fluctlight_id=$1 AND r.target_actor_id=$2 AND v.idempotency_key LIKE 'turn-reading:%'),(SELECT count(*) FROM public.cognition_appraisals a JOIN public.cognition_inbox i ON i.id=a.source_fact_id WHERE i.fluctlight_id=$1),(SELECT COALESCE(provenance->>'direction','') FROM public.relationships WHERE owner_fluctlight_id=$1 AND target_actor_id=$2)`, fid, owner).Scan(&revisions, &appraisals, &direction); err != nil || revisions != 1 || appraisals != 1 || direction != "closer" {
		t.Fatalf("Writer reading not settled: relationship revisions=%d appraisals=%d direction=%q err=%v", revisions, appraisals, direction, err)
	}
	// The same turn again is a replay: nothing moves a second time.
	if _, err := app.HandleTurn(ctx, owner, conversation, turn); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.relationship_revisions v JOIN public.relationships r ON r.id=v.relationship_id WHERE r.owner_fluctlight_id=$1 AND v.idempotency_key LIKE 'turn-reading:%'`, fid).Scan(&revisions); err != nil || revisions != 1 {
		t.Fatalf("replayed turn moved the relationship again: %d %v", revisions, err)
	}
}

// A replayed or suppressed publication runs nothing again.
func TestPublishedReplyReplayRunsNothing(t *testing.T) {
	for _, output := range []map[string]any{
		{"text": "我换好衣服了，拍给你看。", "target_kind": "conversation_message", "target_ref": "message_1", "replayed": true},
		{"text": "我换好衣服了，拍给你看。", "target_kind": "conversation_message", "target_ref": "message_1", "replayed": false, "delivery_status": "duplicate_suppressed"},
	} {
		invoker, fake := replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes", "changes into, puts on": "yes"}, nil)
		invoker.request.Surface = CapabilitySurfaceWakeUp
		invoker.applyPublishedReplyEffects(context.Background(), factOnlyReplyCapability{}, aiagent.ADKToolCallModelIdentity{ProviderRequestID: "p", ModelCallSequence: 1}, CapabilityResult{Status: "completed", Output: output})
		if len(fake.requests) != 0 {
			t.Fatalf("replayed publication asked System One: %v", output)
		}
	}
	// The direct reply is not handled here (it ran before commit).
	invoker, fake := replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes"}, nil)
	invoker.applyPublishedReplyEffects(context.Background(), directMainReplyCapability{}, aiagent.ADKToolCallModelIdentity{}, CapabilityResult{Status: "completed", Output: map[string]any{"text": "拍给你看", "target_kind": "conversation_message", "target_ref": "m"}})
	if len(fake.requests) != 0 {
		t.Fatal("direct reply effects ran twice")
	}
}

// What the proactive message says (clothes changed, a picture) is read from
// the committed text with the inner voice left out.
func TestPublishedReplyTextSplitsSpeechAndAction(t *testing.T) {
	speech, action := replyEffectPublishedText("我换好新裙子啦！\n（对着镜子拍了一张）\n（心声：希望他喜欢）")
	if !strings.Contains(speech, "换好新裙子") || !strings.Contains(action, "对着镜子拍了一张") || strings.Contains(speech+action, "希望他喜欢") {
		t.Fatalf("speech=%q action=%q", speech, action)
	}
}

// A proactive message's reading settles with its WakeUp fact: one appraisal
// sourced from the fact and one relationship step with the owner, once.
func TestWakeUpProactiveReadingSettlesWithTheFact(t *testing.T) {
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "wake-reading", newFakeProviderRouter())
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	factID := "wake_fact_reading"
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,100,0) ON CONFLICT DO NOTHING`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,processed_at) VALUES($1,$2,99,'internal.wake_up','{}','wake-reading','wake-reading','wake-reading',now(),'processed',now())`, factID, fid); err != nil {
		t.Fatal(err)
	}
	results := []CapabilityResult{{CallID: "wake-reply", CapabilityName: conversationReplyCapabilityName, Status: "completed",
		Output: map[string]any{"target_kind": "conversation_message", "target_ref": "message-wake", "turn_reading": turnReading{Affect: "much_better", Relationship: "closer"}}}}
	reading, messageID, read := publishedTurnReading(results)
	if !read || messageID != "message-wake" || reading.Relationship != "closer" {
		t.Fatalf("reading not carried on the result: %#v %q %v", reading, messageID, read)
	}
	projection, err := app.BuildContextProjectionFor(ctx, ContextProjectionRequest{AuthorizationActorID: owner, SpeakerActorID: owner, FluctlightID: fid, ConversationID: conversation, MemoryOperation: MemoryForConversation, MemoryConversationMode: MemoryConversationExact})
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := withTransaction(ctx, repo.Pool(), func(tx pgx.Tx) error {
			return app.settleWakeUpTurnReadingTx(ctx, tx, fid, factID, "proactive_message", "agent_wake_reading", -1, conversation, projection, reading)
		}); err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}
	var appraisals, revisions int
	if err := repo.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM public.cognition_appraisals WHERE source_fact_id=$1),(SELECT count(*) FROM public.relationship_revisions v JOIN public.relationships r ON r.id=v.relationship_id WHERE r.owner_fluctlight_id=$2 AND r.target_actor_id=$3 AND v.idempotency_key LIKE 'turn-reading:%')`, factID, fid, owner).Scan(&appraisals, &revisions); err != nil || appraisals != 1 || revisions != 1 {
		t.Fatalf("appraisals=%d relationship revisions=%d err=%v", appraisals, revisions, err)
	}
}

func TestPublishedTurnReadingDiagnosticIncludesMessageID(t *testing.T) {
	payload := replyTurnReadingDiagnosticPayload(publishedReplyEffectKey("msg-writer-1"), turnReading{
		Affect:       "better",
		Relationship: "closer",
	})
	if payload["message_id"] != "msg-writer-1" {
		t.Fatalf("expected message_id msg-writer-1, got %v", payload["message_id"])
	}
	if payload["call_id"] != "message:msg-writer-1" {
		t.Fatalf("expected call_id message:msg-writer-1, got %v", payload["call_id"])
	}
	stages := map[string]any{}
	applyTurnReadingToDecision(stages, turnReading{Affect: "much_better", Relationship: "closer", GoalRefs: []string{"goal:ctx_abc"}})
	if len(arrayValue(stages["goal_event_candidates"])) != 1 {
		t.Fatalf("expected 1 goal_event_candidates, got %#v", stages["goal_event_candidates"])
	}
}
