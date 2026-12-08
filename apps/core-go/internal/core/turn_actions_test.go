package core

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestTurnActionStateLabelsWhoSpoke(t *testing.T) {
	projection := ContextProjection{FluctlightID: "fl-1", CurrentUserText: "不等，立刻！", RecentMessages: []map[string]any{
		{"author_actor_id": "owner-1", "text": "拍一张挂脖裙的照片给我看"},
		{"author_actor_id": "fl-1", "text": "等我换好再拍哦～"},
		{"author_actor_id": "owner-1", "text": "不等，立刻！"},
	}}
	state := turnActionState(projection)
	for _, want := range []string{"对方：拍一张挂脖裙的照片给我看", "角色：等我换好再拍哦～", "\"current_input\":\"不等，立刻！\""} {
		if !strings.Contains(state, want) {
			t.Fatalf("state lacks %q: %s", want, state)
		}
	}
	if strings.Count(state, "不等，立刻！") != 1 {
		t.Fatalf("current input repeated in the recent lines: %s", state)
	}
	if intent := turnPictureIntent(projection); !strings.Contains(intent, "挂脖裙") || !strings.Contains(intent, "立刻") {
		t.Fatalf("picture intent lacks the request: %s", intent)
	}
}

// Against PostgreSQL, through a real direct turn: the person asks for the
// boots and a picture; the reply never mentions either. Core wears the boots
// and starts the picture before the reply, the reply's prompt says so, and
// the post-reply reading does not run them again.
func TestTurnActionsDoWhatThePersonAsksBeforeTheReply(t *testing.T) {
	var mu sync.Mutex
	sawFacts := false
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			if encoded := jsonString(payload); strings.Contains(encoded, "turn_actions_done") && strings.Contains(encoded, "黑色短靴") {
				mu.Lock()
				sawFacts = true
				mu.Unlock()
			}
			call := nativePersonaToolCall("turn-actions-reply", conversationReplyCapabilityName, map[string]any{
				"parts":    []any{map[string]any{"type": "speech", "text": "遵命～这就来啦"}},
				"decision": map[string]any{"response_intent": "照做"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "turn-actions", router)
	for _, statement := range []string{
		`INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`,
	} {
		if _, err := repo.Pool().Exec(ctx, statement, owner, fid, conversation); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_wardrobe_items(id,fluctlight_id,category,slot,description,ownership,availability,source_kind,source_ref,source_item_key) VALUES('turn-actions-boots',$1,'boots','shoes','黑色短靴','owned','available','initialization','fixture:turn-actions','turn-actions-boots')`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_visual_identities(id,fluctlight_id,status,identity_snapshot) VALUES('turn-actions-identity',$1,'active','{"identity":{"name":"Fixture identity"}}')`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES('media.comfyui',$1) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, jsonString(map[string]any{"baseUrl": "http://comfy.invalid", "workflow": map[string]any{"prompt": "{{prompt}}"}})); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	systemOne, fake := replyEffectsInvoker(t, map[string]string{
		"asking the character to send a picture":          "yes",
		"who should be in it":                             "me",
		"asking the character to put on, change into":     "yes",
		"For the shoes slot, which owned item does the p": "item_1",
	}, nil)
	app.SystemOne = systemOne.app.SystemOne
	ctx = context.WithValue(ctx, turnActionsDebugKey{}, func(payload map[string]any) { t.Logf("turn action: %s", jsonString(payload)) })
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "穿上那双黑色短靴，拍一张给我看，立刻！", "idempotency_key": "turn-actions-1", "attachment_refs": []any{},
	})
	if err != nil || !strings.Contains(stringValue(result.Assistant["text"]), "这就来啦") {
		t.Fatalf("turn: err=%v assistant=%v", err, result.Assistant)
	}
	worn, err := readCurrentWornItems(ctx, repo.Pool(), fid)
	if err != nil || !strings.Contains(jsonString(worn), "黑色短靴") {
		t.Fatalf("boots not worn: %v %v\nasked=%v", worn, err, fake.questions)
	}
	var images int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.media_intents WHERE conversation_id=$1`, conversation).Scan(&images); err != nil || images != 1 {
		t.Fatalf("media intents=%d err=%v", images, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !sawFacts {
		t.Fatal("the reply was not told what already happened")
	}
	// The post-reply reading asked nothing about pictures or clothes again.
	asked := strings.Join(fake.questions, ",")
	if strings.Contains(asked, "reply_image") || strings.Contains(asked, "reply_outfit") {
		t.Fatalf("post-reply reading repeated executed actions: %s", asked)
	}
}
