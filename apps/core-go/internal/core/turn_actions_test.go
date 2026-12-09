package core

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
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

// In a shop, "try on that set" tries the shelf's SKU on (loans linked to it)
// and wears it before the picture, so the photo shows the new outfit.
func TestTurnActionsTryOnTheShopSetBeforeThePicture(t *testing.T) {
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		otherwise(func(map[string]any) fakeProviderResult {
			call := nativePersonaToolCall("shop-turn-reply", conversationReplyCapabilityName, map[string]any{
				"parts":    []any{map[string]any{"type": "speech", "text": "好呀，换上啦"}},
				"decision": map[string]any{"response_intent": "照做"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "shop-turn", router)
	pool := repo.Pool()
	if _, err := pool.Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DispatchWorldSurface(ctx, "PUT", "/internal/fluctlights/"+fid+"/world", nil, owner, map[string]any{"name": "日常世界", "creation_preset": "daily", "expected_revision": 0, "reason": "shop turn test", "idempotency_key": "shop-turn-world"}); err != nil {
		t.Fatal(err)
	}
	var world string
	if err := pool.QueryRow(ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id=$1`, fid).Scan(&world); err != nil {
		t.Fatal(err)
	}
	shop, other := "place_shop_turn_"+fid, "place_other_turn_"+fid
	top, skirt, set := "sku_turn_top_"+fid, "sku_turn_skirt_"+fid, "sku_turn_set_"+fid
	for _, seed := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO public.world_places(id,world_id,name,description,details) VALUES($1,$3,'星光服装店','女装店','{"visual_prompt":"明亮的女装店"}'),($2,$3,'仓库','仓库','{}')`, []any{shop, other, world}},
		// The pieces sit elsewhere so the shelf here shows only the set.
		{`INSERT INTO public.world_items(id,world_id,name,definition,place_id) VALUES
 ($1,$3,'水手领上衣','{"item_kind":"wearable","category":"上衣","slot":"upper_body","description":"白色水手领短袖上衣"}',$4),
 ($2,$3,'藏青百褶裙','{"item_kind":"wearable","category":"半身裙","slot":"lower_body","description":"藏青色百褶短裙"}',$4)`, []any{top, skirt, world, other}},
		{`INSERT INTO public.world_items(id,world_id,name,definition,place_id) VALUES ($1,$2,'海军风套装',jsonb_build_object('item_kind','set','description','水手领上衣配藏青百褶裙','components',jsonb_build_array($4::text,$5::text)),$3)`, []any{set, world, shop, top, skirt}},
	} {
		if _, err := pool.Exec(ctx, seed.sql, seed.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	now := app.now().UTC()
	for _, statement := range []string{`DELETE FROM public.life_schedule_items WHERE schedule_id IN (SELECT id FROM public.life_schedules WHERE fluctlight_id=$1)`, `DELETE FROM public.life_schedules WHERE fluctlight_id=$1`} {
		if _, err := pool.Exec(ctx, statement, fid); err != nil {
			t.Fatal(err)
		}
	}
	localDate := now.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	if _, err := pool.Exec(ctx, `INSERT INTO public.life_schedules(id,fluctlight_id,local_date,timezone,status,generated_from,evidence_refs,revision,reschedule_policy,idempotency_key,request_digest,result) VALUES('shop-turn-schedule',$1,$2,'Asia/Shanghai','accepted','test','["fact"]',1,'{}','shop-turn-schedule',$3,'{"id":"shop-turn-schedule","status":"accepted","revision":1,"expected_context_revision":"life_ctx_before","resulting_context_revision":"life_ctx_after","replayed":false}')`, fid, localDate, stableDigest("shop-turn-schedule")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.life_schedule_items(id,schedule_id,start_at,end_at,activity,scene,location,item_type,status,priority,flexibility,interruption_cost,place_id) VALUES('shop-turn-item','shop-turn-schedule',$1,$2,'逛服装店','服装店','星光服装店','planned','planned','0.5','0.5','0.5',$3)`, now.Add(-time.Hour), now.Add(2*time.Hour), shop); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureScheduledArrivals(ctx, 50); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.fluctlight_visual_identities(id,fluctlight_id,status,identity_snapshot) VALUES('shop-turn-identity',$1,'active','{"identity":{"name":"Fixture identity"}}')`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES('media.comfyui',$1) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, jsonString(map[string]any{"baseUrl": "http://comfy.invalid", "workflow": map[string]any{"prompt": "{{prompt}}"}})); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	systemOne, fake := replyEffectsInvoker(t, map[string]string{
		"asking the character to send a picture":      "yes",
		"who should be in it":                         "me",
		"asking the character to put on, change into": "yes",
		"and she is in a shop":                        "shop_1",
	}, nil)
	app.SystemOne = systemOne.app.SystemOne
	ctx = context.WithValue(ctx, turnActionsDebugKey{}, func(payload map[string]any) { t.Logf("turn action: %s", jsonString(payload)) })
	if _, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "试穿一下店里那套海军风套装，拍给我看", "idempotency_key": "shop-turn-1", "attachment_refs": []any{},
	}); err != nil {
		t.Fatal(err)
	}
	worn, err := readCurrentWornItems(ctx, pool, fid)
	if err != nil || !strings.Contains(jsonString(worn), "白色水手领短袖上衣") || !strings.Contains(jsonString(worn), "藏青色百褶短裙") {
		t.Fatalf("shop set not worn: %v %v\nasked=%v", worn, err, fake.questions)
	}
	var loans int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.fluctlight_wardrobe_items WHERE fluctlight_id=$1 AND ownership='borrowed' AND source_world_item_id IN ($2,$3)`, fid, top, skirt).Scan(&loans); err != nil || loans != 2 {
		t.Fatalf("linked try-on loans=%d err=%v", loans, err)
	}
	var images int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.media_intents WHERE conversation_id=$1`, conversation).Scan(&images); err != nil || images != 1 {
		t.Fatalf("media intents=%d err=%v", images, err)
	}
}
