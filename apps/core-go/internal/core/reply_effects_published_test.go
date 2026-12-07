package core

import (
	"context"
	"strings"
	"testing"

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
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
	app.SystemOne = systemOne.app.SystemOne
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "那你下次给我做饭？", "idempotency_key": "published-writer-promise", "attachment_refs": []any{},
	})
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
	// The committed message was read, not the model's empty arguments, and
	// the reading questions belong to the direct path only.
	effects := 0
	for _, request := range fake.requests {
		if !strings.Contains(request.State, "\"speech\"") {
			continue // tool selection and other System One points
		}
		effects++
		if !strings.Contains(request.State, "下次给你做饭") {
			t.Fatalf("effects did not read the committed message: %s", request.State)
		}
		for _, question := range request.Questions {
			if strings.Contains(question.Instructions, "move the character's own feelings") {
				t.Fatal("published path asked a turn-reading question")
			}
		}
	}
	if effects != 1 {
		t.Fatalf("reply effects requests = %d", effects)
	}
	var read int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.diagnostic_events WHERE fluctlight_id=$1 AND event_type='reply.effects.read'`, fid).Scan(&read); err != nil || read != 1 {
		t.Fatalf("reply.effects.read = %d %v", read, err)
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
