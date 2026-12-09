package core

import (
	"strings"
	"testing"
)

func TestShopSKUFromRecordReadsSinglesAndSets(t *testing.T) {
	single, components, err := shopSKUFromRecord(map[string]any{"id": "sku_dress", "name": "白色蕾丝连衣裙", "place_id": "place_shop", "revision": 2,
		"definition": map[string]any{"item_kind": "wearable", "category": "连衣裙", "slot": "full_body", "description": "白色蕾丝及膝连衣裙"}})
	if err != nil || len(components) != 0 || single.Kind != "wearable" || single.Slot != "full_body" || single.PlaceID != "place_shop" || single.Revision != 2 {
		t.Fatalf("single=%+v components=%v err=%v", single, components, err)
	}
	set, components, err := shopSKUFromRecord(map[string]any{"id": "sku_set", "name": "海军风套装",
		"definition": map[string]any{"item_kind": "set", "description": "水手领上衣配百褶裙", "components": []any{"sku_top", "sku_skirt", "sku_top", "sku_set"}}})
	if err != nil || set.Kind != shopSKUKindSet || set.Category != "套装" || strings.Join(components, ",") != "sku_top,sku_skirt" {
		t.Fatalf("set=%+v components=%v err=%v", set, components, err)
	}
	for name, definition := range map[string]map[string]any{
		"wearable without slot": {"item_kind": "wearable", "category": "上衣", "description": "T恤"},
		"object with slot":      {"item_kind": "object", "category": "杯子", "slot": "upper_body", "description": "马克杯"},
		"empty set":             {"item_kind": "set", "description": "空套装", "components": []any{}},
		"unknown kind":          {"item_kind": "food", "category": "零食", "description": "薯片"},
	} {
		if _, _, err := shopSKUFromRecord(map[string]any{"id": "x", "name": "x", "definition": definition}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	object, _, err := shopSKUFromRecord(map[string]any{"id": "sku_mug", "definition": map[string]any{"item_kind": "object", "category": "杯子", "description": "猫爪马克杯"}})
	if err != nil || object.Name != "猫爪马克杯" || object.Slot != "" {
		t.Fatalf("object without name=%+v err=%v", object, err)
	}
}

func TestShopSKUPiecesAndModelView(t *testing.T) {
	top := shopSKU{ID: "sku_top", Name: "水手领上衣", Kind: "wearable", Slot: "upper_body", Description: "水手领上衣"}
	skirt := shopSKU{ID: "sku_skirt", Name: "藏青百褶裙", Kind: "wearable", Slot: "lower_body", Description: "藏青色百褶短裙"}
	set := shopSKU{ID: "sku_set", Name: "海军风套装", Kind: shopSKUKindSet, Description: "水手领上衣配百褶裙", Components: []shopSKU{top, skirt}}
	if pieces := set.pieces(); len(pieces) != 2 || pieces[1].ID != "sku_skirt" {
		t.Fatalf("set pieces=%v", pieces)
	}
	if pieces := top.pieces(); len(pieces) != 1 || pieces[0].ID != "sku_top" {
		t.Fatalf("single pieces=%v", pieces)
	}
	view := set.modelView()
	if view["set_pieces"] != "水手领上衣 + 藏青百褶裙" || view["description"] != "水手领上衣配百褶裙" {
		t.Fatalf("set view=%v", view)
	}
	if _, repeated := top.modelView()["description"]; repeated {
		t.Fatal("a description equal to the name is repeated")
	}
}

func TestMatchShopSKUByNameThenDescription(t *testing.T) {
	shop := []shopSKU{
		{ID: "a", Name: "白色蕾丝连衣裙", Description: "白色蕾丝及膝连衣裙"},
		{ID: "b", Name: "海军风套装", Description: "水手领上衣配藏青百褶裙"},
		{ID: "c", Name: "米色开衫", Description: "米色粗针织开衫"},
	}
	for name, want := range map[string]string{"白色蕾丝连衣裙": "a", "海军风套装": "b", "百褶裙": "b", "开衫": "c"} {
		if sku, ok := matchShopSKU(name, shop); !ok || sku.ID != want {
			t.Errorf("%s -> %v %v, want %s", name, sku.ID, ok, want)
		}
	}
	if _, ok := matchShopSKU("红色风衣", shop); ok {
		t.Error("an unsold garment matched")
	}
}

func TestReplyBuyTargets(t *testing.T) {
	tried := []map[string]any{
		{"id": "w_dress", "description": "白色蕾丝及膝连衣裙", "ownership": "borrowed", "source_world_item_id": "a"},
		{"id": "w_bag", "description": "草编小包", "ownership": "borrowed", "source_world_item_id": "d"},
	}
	worn := []map[string]any{{"id": "w_dress"}, {"id": "w_own_shoes"}}
	shop := []shopSKU{{ID: "a", Name: "白色蕾丝连衣裙"}, {ID: "c", Name: "米色开衫", Description: "米色粗针织开衫"}}

	items, skus, unresolved := replyBuyTargets(nil, tried, worn, shop)
	if strings.Join(items, ",") != "w_dress" || len(skus) != 0 || len(unresolved) != 0 {
		t.Fatalf("bare buy: items=%v skus=%v unresolved=%v", items, skus, unresolved)
	}
	items, skus, unresolved = replyBuyTargets([]string{"草编小包", "米色开衫", "红色风衣"}, tried, worn, shop)
	if strings.Join(items, ",") != "w_bag" || strings.Join(skus, ",") != "c" || strings.Join(unresolved, ",") != "红色风衣" {
		t.Fatalf("named buy: items=%v skus=%v unresolved=%v", items, skus, unresolved)
	}
	if items, skus, unresolved = replyBuyTargets(nil, tried, []map[string]any{{"id": "w_own_shoes"}}, shop); len(items)+len(skus) != 0 || len(unresolved) != 1 {
		t.Fatalf("bare buy without a worn try-on bought something: %v %v", items, skus)
	}
}

func TestWardrobeItemFromSKU(t *testing.T) {
	items := []map[string]any{{"id": "w1", "source_world_item_id": "sku_a"}, {"id": "w2"}}
	if wardrobeItemFromSKU("sku_a", items) != "w1" || wardrobeItemFromSKU("sku_b", items) != "" {
		t.Fatal("tried-on item lookup by SKU is wrong")
	}
}

func TestReplyBuyTagIsExtractedAndHidden(t *testing.T) {
	text := "好，就要这条了！\n[换装: 白色蕾丝连衣裙]\n【买下：白色蕾丝连衣裙、草编小包】\n[买下]"
	tags := extractReplyActionTags(text)
	if len(tags) != 3 || tags[1].Kind != replyTagBuy || tags[1].Text != "白色蕾丝连衣裙、草编小包" || tags[2].Kind != replyTagBuy || tags[2].Text != "" {
		t.Fatalf("tags=%+v", tags)
	}
	if got := stripReplyActionTags(text); got != "好，就要这条了！" {
		t.Fatalf("stripped=%q", got)
	}
	if got := stripPartialReplyActionTag("好的\n[买"); got != "好的" {
		t.Fatalf("partial buy tag shown: %q", got)
	}
	if names := replyTagItems(tags[1].Text); len(names) != 2 {
		t.Fatalf("names=%v", names)
	}
}

func TestChatWorldEnvironmentListsItemsForSale(t *testing.T) {
	text := renderChatWorldEnvironment(map[string]any{
		"current_place": map[string]any{"name": "星光服装店", "description": "商场二楼的女装店"},
		"items_for_sale": []any{
			map[string]any{"name": "白色蕾丝连衣裙", "description": "白色蕾丝及膝连衣裙"},
			map[string]any{"name": "海军风套装", "description": "水手领上衣配百褶裙", "set_pieces": "水手领上衣 + 藏青百褶裙"},
		},
	}, 0)
	for _, want := range []string{"这里在卖", "[换装: 名称]", "[买下: 名称]", "白色蕾丝连衣裙：白色蕾丝及膝连衣裙", "（套装：水手领上衣 + 藏青百褶裙）"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(renderChatWorldEnvironment(map[string]any{"name": "世界"}, 0), "这里在卖") {
		t.Error("a place that sells nothing shows a shop list")
	}
}

func TestWardrobeBuyDefinition(t *testing.T) {
	definition := wardrobeBuyDefinition()
	if definition.Name != "wardrobe.buy" || definition.Type != CapabilityTypeAction {
		t.Fatalf("definition=%+v", definition)
	}
	invocation := CapabilityInvocation{CallID: "buy", CapabilityName: definition.Name, SourceFactID: "fact", ProviderRequestID: "p", Arguments: jsonBytes(map[string]any{"reason": "买下", "world_item_ids": []any{"sku_a"}})}
	if err := invocation.Validate(definition); err != nil {
		t.Fatal(err)
	}
	invocation.Arguments = jsonBytes(map[string]any{"reason": "买下", "price": 3})
	if err := invocation.Validate(definition); err == nil {
		t.Fatal("unknown field accepted")
	}
	borrow := wardrobeBorrowDefinition(false)
	call := CapabilityInvocation{CallID: "try", CapabilityName: borrow.Name, SourceFactID: "fact", ProviderRequestID: "p", Arguments: jsonBytes(map[string]any{"lender": "试穿", "reason": "试穿", "items": []any{map[string]any{"category": "连衣裙", "slot": "full_body", "description": "白裙", "world_item_id": "sku_a"}}})}
	if err := call.Validate(borrow); err != nil {
		t.Fatalf("borrow rejects a SKU try-on: %v", err)
	}
}

func TestMediaPlaceViewPrefersVisualPrompt(t *testing.T) {
	place := mediaPlaceView("星光服装店", "商场二楼的女装店", map[string]any{"visual_prompt": "明亮的女装店，白色木质衣架", "scene": "试衣间旁"})
	if place["visual_prompt"] != "明亮的女装店，白色木质衣架" || place["description"] != nil || place["name"] != "星光服装店" {
		t.Fatalf("place=%v", place)
	}
	fallback := mediaPlaceView("卧室", "朝南的小卧室", map[string]any{"scene": "床边", "atmosphere": "安静"})
	if fallback["description"] != "朝南的小卧室；床边；安静" {
		t.Fatalf("fallback=%v", fallback)
	}
}

func TestCurrentPlaceReachesSelfEnvironmentOnly(t *testing.T) {
	concept := mediaPreparedConcept(t, "店里镜前自拍", mediaTestPlan("person", "present", "yes", "full"), mediaTestContext("SHOP"))
	concept["current_place"] = map[string]any{"name": "星光服装店", "visual_prompt": "明亮的女装店，白色木质衣架"}
	if err := validateBranchedMediaConcept(concept); err != nil {
		t.Fatal(err)
	}
	packet, err := mediaNormalizationInput(concept)
	if err != nil {
		t.Fatal(err)
	}
	environment := mapValue(mapValue(packet["allowed_subject_data"])["self_current_environment"])
	if mapValue(environment["place"])["visual_prompt"] != "明亮的女装店，白色木质衣架" || environment["scene"] != "测试房间" {
		t.Fatalf("environment=%v", environment)
	}
	scenery := mediaPreparedConcept(t, "一只猫", mediaTestPlan("animal", "none", "no", "unknown"), CapabilityContext{})
	scenery["current_place"] = concept["current_place"]
	if err := validateBranchedMediaConcept(scenery); err == nil {
		t.Fatal("a picture without the character accepted the current place")
	}
}

func TestPlaceProposalKeepsVisualPrompt(t *testing.T) {
	fields := placeProposalFields("world", "星光服装店", "", map[string]any{"description": "女装店", "visual_prompt": " 明亮的女装店 "})
	if fields["visual_prompt"] != "明亮的女装店" || fields["description"] != "女装店" {
		t.Fatalf("fields=%v", fields)
	}
	if _, present := placeProposalFields("world", "x", "", map[string]any{"description": "d"})["visual_prompt"]; present {
		t.Fatal("empty visual prompt stored")
	}
	created := replyEffectGoNowArgumentsFrom(map[string]any{"activity": "逛街", "duration_minutes": 60, "place": "new", "new_place_name": "星光服装店", "new_place_description": "女装店", "new_place_visual": "明亮的女装店"}, nil, true)
	if mapValue(created["new_place"])["visual_prompt"] != "明亮的女装店" {
		t.Fatalf("go-now new place lost its visual prompt: %v", created)
	}
}
