package core

import (
	"sort"
	"strings"
	"testing"
)

func TestWardrobeOnePieceDisplacesTopAndBottom(t *testing.T) {
	worn := []map[string]any{{"slot": "top"}, {"slot": "bottom"}, {"slot": "shoes"}, {"slot": "accessory"}}
	if got := wardrobeConflictingWornSlots(worn, []string{"dress"}); strings.Join(got, ",") != "top,bottom" {
		t.Fatalf("dress displaces %v", got)
	}
	if got := wardrobeConflictingWornSlots([]map[string]any{{"slot": "dress"}, {"slot": "shoes"}}, []string{"top"}); strings.Join(got, ",") != "dress" {
		t.Fatalf("top displaces %v", got)
	}
	if got := wardrobeConflictingWornSlots(worn, []string{"shoes"}); len(got) != 0 {
		t.Fatalf("shoes displace %v", got)
	}
	if wardrobeArgmax(map[string]float64{"item_1": 0.3, "item_2": 0.3, "none": 0.2, "unclear": 0.5}) != "item_1" {
		t.Fatal("argmax ignores unclear and breaks ties by name")
	}
}

// Against PostgreSQL: changing into a dress wears a whole outfit. The old top,
// bottom, boots and necklace go; shoes, socks and accessories are chosen for
// the dress; the trial outfit is saved and becomes the current outfit. A
// saved outfit holding the dress is worn as it is.
func TestWardrobeOutfitChangeWearsAWholeSet(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	pool := f.repository.Pool()
	add := func(category, slot, description string) string {
		t.Helper()
		added, err := f.app.AddWardrobeItems(f.ctx, f.ownerID, f.fluctlightID, map[string]any{"item_kind": "wearable", "category": category, "slot": slot, "description": description, "ownership": "owned", "availability": "available"})
		if err != nil {
			t.Fatal(err)
		}
		return stringValue(mapValue(arrayValue(added["items"])[0])["id"])
	}
	dress := add("dress", "dress", "挂脖连衣裙")
	jeans := add("jeans", "bottom", "牛仔裤")
	sandals := add("sandals", "shoes", "白色凉鞋")
	socks := add("socks", "socks", "白色短袜")
	var boots string
	if err := pool.QueryRow(f.ctx, `SELECT id FROM public.fluctlight_wardrobe_items WHERE fluctlight_id=$1 AND description='黑色短靴'`, f.fluctlightID).Scan(&boots); err != nil {
		t.Fatal(err)
	}
	if receipt, err := f.app.ExecuteTool(f.ctx, f.request(wardrobeWearCapabilityName, "jeans-and-boots", map[string]any{"mode": "partial", "item_ids": []string{jeans, boots}})); err != nil || receipt.Result.Status != "completed" {
		t.Fatalf("setup wear: %v %#v", err, receipt.Result)
	}
	systemOne, fake := replyEffectsInvoker(t, map[string]string{
		"For the shoes slot":     "item_1",
		"For the socks slot":     "item_1",
		"For the accessory slot": "none",
	}, nil)
	f.app.SystemOne = systemOne.app.SystemOne

	receipt, err := f.app.ExecuteTool(f.ctx, f.request(wardrobeWearCapabilityName, "into-the-dress", map[string]any{"mode": "outfit", "item_ids": []string{dress}}))
	if err != nil || receipt.Result.Status != "completed" {
		t.Fatalf("outfit change: %v %#v", err, receipt.Result)
	}
	if !strings.Contains(jsonString(fake.requests), "挂脖连衣裙") {
		t.Fatalf("coordinating questions did not see the dress: %s", jsonString(fake.requests))
	}
	wornIDs := func() []string {
		worn, err := readCurrentWornItems(f.ctx, pool, f.fluctlightID)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, item := range worn {
			ids = append(ids, stringValue(item["id"]))
		}
		sort.Strings(ids)
		return ids
	}
	want := []string{dress, sandals, socks}
	sort.Strings(want)
	if got := wornIDs(); strings.Join(got, ",") != strings.Join(want, ",") {
		worn, _ := readCurrentWornItems(f.ctx, pool, f.fluctlightID)
		t.Fatalf("worn after the dress = %v, want %v\n%s\n%s", got, want, jsonString(worn), jsonString(receipt.Result.Output))
	}
	var current, kind string
	if err := pool.QueryRow(f.ctx, `SELECT s.current_outfit_id,o.kind FROM public.fluctlight_wardrobe_states s JOIN public.fluctlight_wardrobe_outfits o ON o.id=s.current_outfit_id WHERE s.fluctlight_id=$1`, f.fluctlightID).Scan(&current, &kind); err != nil || kind != wardrobeOutfitTrialKind {
		t.Fatalf("trial outfit not current: %q %q %v", current, kind, err)
	}
	if ids, err := readOutfitItemIDs(f.ctx, pool, f.fluctlightID, current); err != nil || len(ids) != 3 {
		t.Fatalf("trial outfit items = %v %v", ids, err)
	}

	// A saved outfit with the dress is worn whole: the boots come back.
	if saved, err := f.app.ExecuteTool(f.ctx, f.request(wardrobeOutfitSaveCapabilityName, "dress-and-boots", map[string]any{"name": "连衣裙配短靴", "item_ids": []string{dress, boots}})); err != nil || saved.Result.Status != "completed" {
		t.Fatalf("save outfit: %v %#v", err, saved.Result)
	}
	if receipt, err := f.app.ExecuteTool(f.ctx, f.request(wardrobeWearCapabilityName, "dress-again", map[string]any{"mode": "outfit", "item_ids": []string{dress}})); err != nil || receipt.Result.Status != "completed" || mapValue(receipt.Result.Output)["outfit_source"] != "saved_outfit" {
		t.Fatalf("saved outfit not chosen: %v %#v", err, receipt.Result)
	}
	want = []string{dress, boots}
	sort.Strings(want)
	if got := wornIDs(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("worn with the saved outfit = %v, want %v", got, want)
	}

	// A partial top takes the dress off instead of layering over it.
	if receipt, err := f.app.ExecuteTool(f.ctx, f.request(wardrobeWearCapabilityName, "jeans-over-dress", map[string]any{"mode": "partial", "item_ids": []string{jeans}})); err != nil || receipt.Result.Status != "completed" {
		t.Fatalf("partial bottom: %v %#v", err, receipt.Result)
	}
	for _, id := range wornIDs() {
		if id == dress {
			t.Fatal("the dress stayed on under the jeans")
		}
	}
}
