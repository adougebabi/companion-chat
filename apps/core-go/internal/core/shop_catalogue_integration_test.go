package core

import (
	"strings"
	"testing"
	"time"
)

// A shop seeded by plain SQL (no Studio source, no creator character) is
// listed at its place, tried on as linked loans and bought (T-414..T-416).
func TestShopCatalogueSeededBySQLIsBrowsedTriedOnAndBought(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	now := time.Date(2026, 10, 19, 6, 0, 30, 0, time.UTC) // 14:00 Asia/Shanghai
	f.app.Clock = func() time.Time { return now }
	pool := f.repository.Pool()
	if _, err := f.app.DispatchWorldSurface(f.ctx, "PUT", "/internal/fluctlights/"+f.fluctlightID+"/world", nil, f.ownerID, map[string]any{"name": "日常世界", "creation_preset": "daily", "expected_revision": 0, "reason": "shop test", "idempotency_key": "shop-world"}); err != nil {
		t.Fatal(err)
	}
	var world string
	if err := pool.QueryRow(f.ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id=$1`, f.fluctlightID).Scan(&world); err != nil {
		t.Fatal(err)
	}
	shop, other := "place_shop_"+f.suffix, "place_other_"+f.suffix
	sku := func(name string) string { return "sku_" + name + "_" + f.suffix }
	// The owner's SQL template, verbatim in shape.
	for _, seed := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO public.world_places(id,world_id,name,description,details) VALUES
 ($1,$3,'星光服装店','商场二楼的女装店','{"atmosphere":"明亮","visual_prompt":"明亮的女装店，白色木质衣架，落地试衣镜"}'),
 ($2,$3,'街角书店','安静的小书店','{}')`, []any{shop, other, world}},
		{`INSERT INTO public.world_items(id,world_id,name,definition,place_id) VALUES
 ($3,$1,'白色蕾丝连衣裙','{"item_kind":"wearable","category":"连衣裙","slot":"full_body","description":"白色蕾丝及膝连衣裙"}',$2),
 ($4,$1,'水手领上衣','{"item_kind":"wearable","category":"上衣","slot":"upper_body","description":"白色水手领短袖上衣"}',$2),
 ($5,$1,'藏青百褶裙','{"item_kind":"wearable","category":"半身裙","slot":"lower_body","description":"藏青色百褶短裙"}',$2)`, []any{world, shop, sku("dress"), sku("top"), sku("skirt")}},
		{`INSERT INTO public.world_items(id,world_id,name,definition,place_id) VALUES ($1,$2,'书签','{"item_kind":"object","category":"文具","description":"黄铜书签"}',$3)`, []any{sku("bookmark"), world, other}},
		{`INSERT INTO public.world_items(id,world_id,name,definition,place_id) VALUES ($1,$2,'海军风套装',jsonb_build_object('item_kind','set','description','水手领上衣配藏青百褶裙','components',jsonb_build_array($4::text,$5::text)),$3)`, []any{sku("set"), world, shop, sku("top"), sku("skirt")}},
	} {
		if _, err := pool.Exec(f.ctx, seed.sql, seed.args...); err != nil {
			t.Fatalf("SQL seed rejected: %v", err)
		}
	}
	for _, statement := range []string{`DELETE FROM public.life_schedule_items WHERE schedule_id IN (SELECT id FROM public.life_schedules WHERE fluctlight_id=$1)`, `DELETE FROM public.life_schedules WHERE fluctlight_id=$1`} {
		if _, err := pool.Exec(f.ctx, statement, f.fluctlightID); err != nil {
			t.Fatal(err)
		}
	}
	life := currentLifeForTest(t, f.ctx, f.app, f.fluctlightID, now)
	if _, err := f.app.AcceptSchedule(f.ctx, f.ownerID, f.fluctlightID, fullDaySchedulePayloadForTest(now, "shop-baseline", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	f.app.Capabilities = nil
	f.app.Runtime = nil
	run := func(name, operation string, args map[string]any) ToolExecutionReceipt {
		t.Helper()
		receipt, err := f.app.ExecuteTool(f.ctx, f.request(name, operation, args))
		if err != nil {
			t.Fatalf("%s %s: %v %#v", name, operation, err, receipt.Result)
		}
		return receipt
	}
	if receipt := run("schedule.replan", "shop-go", map[string]any{"intent": "现在去服装店", "go_now": map[string]any{"activity": "逛服装店", "duration_minutes": 60, "place_id": shop, "location": "星光服装店"}}); receipt.Result.Status != "completed" {
		t.Fatalf("go to shop: %#v", receipt.Result)
	}

	environment, err := f.app.worldEnvironmentContext(f.ctx, f.fluctlightID, "default")
	if err != nil {
		t.Fatal(err)
	}
	listed := jsonString(environment["items_for_sale"])
	if len(arrayValue(environment["items_for_sale"])) != 4 || strings.Contains(listed, "书签") || !strings.Contains(listed, "水手领上衣 + 藏青百褶裙") {
		t.Fatalf("items for sale=%s", listed)
	}
	if place, err := readMediaCurrentPlace(f.ctx, pool, f.fluctlightID, shop); err != nil || place["visual_prompt"] != "明亮的女装店，白色木质衣架，落地试衣镜" {
		t.Fatalf("photo place=%v err=%v", place, err)
	}
	// The chat prompt itself carries the shelf, not only the environment value.
	seedCognitiveProviderRole(t, f.ctx, f.repository, "shop-prompt-endpoint-"+f.suffix)
	projection, err := f.app.BuildContextProjection(f.ctx, f.ownerID, f.fluctlightID, "", "", "店里都有什么？")
	if err != nil {
		t.Fatal(err)
	}
	prompt, _, err := f.app.assembleProjectionPromptForSurface(f.ctx, ProviderContextSurfaceConversationMain, projection, "cognitive_assessment", nil, "店里都有什么？", nil, "conversation_turn_response", cognitiveTurnResponseSchema())
	if err != nil {
		t.Fatalf("assemble main prompt: %v", err)
	}
	if text := jsonString(prompt.Messages); !strings.Contains(text, "白色蕾丝连衣裙") || !strings.Contains(text, "海军风套装") {
		t.Fatalf("main chat prompt lacks the shelf:\n%s", text)
	}
	// Starting something here ("pick an outfit and try it on") without going
	// anywhere keeps her in the shop, so the shelf stays.
	if receipt := run("schedule.replan", "shop-try-here", map[string]any{"intent": "现在挑一套试穿", "go_now": map[string]any{"activity": "挑衣服试穿", "duration_minutes": 30}}); receipt.Result.Status != "completed" {
		t.Fatalf("start here: %#v", receipt.Result)
	}
	if environment, err := f.app.worldEnvironmentContext(f.ctx, f.fluctlightID, "default"); err != nil || len(arrayValue(environment["items_for_sale"])) != 4 {
		t.Fatalf("shelf lost after starting something in the shop: %v %v", environment["current_place"], err)
	}
	inspected := run("wardrobe.inspect", "shop-inspect", map[string]any{"operation": "shop"})
	if len(arrayValue(mapValue(inspected.Result.Output)["items"])) != 4 {
		t.Fatalf("inspect shop=%v", inspected.Result.Output)
	}

	// Try on: the piece's fields come from the SKU, not from the arguments.
	tried := run("wardrobe.borrow", "shop-try", map[string]any{"lender": "试穿", "reason": "在店里试穿", "items": []any{map[string]any{"category": "随便", "slot": "full_body", "description": "模型写错的描述", "item_kind": "wearable", "world_item_id": sku("dress")}}})
	if tried.Result.Status != "completed" {
		t.Fatalf("try on: %#v", tried.Result)
	}
	dressItem := stringValue(mapValue(arrayValue(mapValue(tried.Result.Output)["items"])[0])["item_id"])
	var ownership, description, source string
	if err := pool.QueryRow(f.ctx, `SELECT ownership,description,COALESCE(source_world_item_id,'') FROM public.fluctlight_wardrobe_items WHERE id=$1`, dressItem).Scan(&ownership, &description, &source); err != nil || ownership != "borrowed" || description != "白色蕾丝及膝连衣裙" || source != sku("dress") {
		t.Fatalf("try-on item: %s %s %s %v", ownership, description, source, err)
	}

	// Buy the try-on, then a whole set that was never tried on.
	if bought := run("wardrobe.buy", "shop-buy-dress", map[string]any{"reason": "就要这条", "item_ids": []any{dressItem}}); bought.Result.Status != "completed" {
		t.Fatalf("buy try-on: %#v", bought.Result)
	}
	if err := pool.QueryRow(f.ctx, `SELECT ownership FROM public.fluctlight_wardrobe_items WHERE id=$1`, dressItem).Scan(&ownership); err != nil || ownership != "owned" {
		t.Fatalf("bought try-on ownership=%s err=%v", ownership, err)
	}
	if bought := run("wardrobe.buy", "shop-buy-set", map[string]any{"reason": "整套买下", "world_item_ids": []any{sku("set")}}); bought.Result.Status != "completed" || len(arrayValue(mapValue(bought.Result.Output)["items"])) != 2 {
		t.Fatalf("buy set: %#v", bought.Result)
	}
	var owned int
	if err := pool.QueryRow(f.ctx, `SELECT count(*) FROM public.fluctlight_wardrobe_items i WHERE i.fluctlight_id=$1 AND i.ownership='owned' AND i.source_world_item_id IN ($2,$3,$4) AND `+inventorySourceVerifiedSQL, f.fluctlightID, sku("dress"), sku("top"), sku("skirt")).Scan(&owned); err != nil || owned != 3 {
		t.Fatalf("owned verified shop items=%d err=%v", owned, err)
	}
	if again := run("wardrobe.buy", "shop-buy-set-again", map[string]any{"reason": "再买一次", "world_item_ids": []any{sku("set")}}); mapValue(again.Result.Output)["warning_code"] != "purchase_already_owned" {
		t.Fatalf("buying an owned set again: %#v", again.Result)
	}
	if elsewhere := run("wardrobe.buy", "shop-buy-bookmark", map[string]any{"reason": "顺便买", "world_item_ids": []any{sku("bookmark")}}); mapValue(elsewhere.Result.Output)["warning_code"] != "shop_place_required" {
		t.Fatalf("bought an item sold elsewhere: %#v", elsewhere.Result)
	}
	var purchases int
	if err := pool.QueryRow(f.ctx, `SELECT count(*) FROM public.life_events WHERE fluctlight_id=$1 AND kind='wardrobe_purchase' AND status='confirmed'`, f.fluctlightID).Scan(&purchases); err != nil || purchases != 2 {
		t.Fatalf("purchase events=%d err=%v", purchases, err)
	}
}
