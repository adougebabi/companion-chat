package core

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWardrobeSelectionBodyCoverageFeedback(t *testing.T) {
	for _, tc := range []struct {
		name, selected string
		missing        []any
		legacy         bool
	}{
		{"top_only", "existing-top", []any{"lower_body"}, false},
		{"bottom_only", "existing-bottom", []any{"upper_body"}, false},
		{"outer_only", "existing-coat", []any{"upper_body", "lower_body"}, false},
		{"legacy_top", "existing-top", []any{"lower_body"}, true},
		{"full_body", "existing-dress", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := wardrobeSelectionTestItems()
			items = append(items,
				map[string]any{"id": "existing-coat", "slot": "outer", "source_verified": true, "availability": "available", "ownership": "owned"},
				map[string]any{"id": "existing-dress", "slot": "full_body", "source_verified": true, "availability": "available", "ownership": "owned"},
			)
			if tc.legacy {
				items[0]["slot"], items[1]["slot"] = "top", "bottom"
			}
			proposal := map[string]any{"items": []any{}, "plans": []any{}, "wear_item_refs": []any{tc.selected}, "reason": "保留当前上衣，裤子在描述中提到，所以逻辑上搭配完整"}
			before := jsonString([]any{proposal, items})
			_, selectionErr := wardrobeSelectionItemIDs(proposal, items)
			messages := wardrobePreparationMessages(nil, nil, nil, items, nil, true, proposal)
			input := decodeObject([]byte(stringValue(messages[1]["content"])))
			feedback := mapValue(input["selection_feedback"])
			if len(tc.missing) == 0 {
				if selectionErr != nil || len(feedback) != 0 {
					t.Fatal("complete full-body clothing was rejected", selectionErr, feedback)
				}
				return
			}
			if selectionErr == nil || selectionErr.Error() != "wardrobe_initial_wear_incomplete" {
				t.Fatal("incomplete candidate was accepted", selectionErr)
			}
			if !reflect.DeepEqual(decisionServiceRefValues(feedback["selected_item_refs"]), []string{tc.selected}) ||
				!reflect.DeepEqual(arrayValue(feedback["missing_body_slots"]), tc.missing) {
				t.Fatal("missing exact body-coverage feedback", feedback)
			}
			if before != jsonString([]any{proposal, items}) {
				t.Fatal("feedback changed the candidate or inventory")
			}
		})
	}
}

func TestWardrobeSelectionIncompleteBodyFeedbackControlledProvider(t *testing.T) {
	items := wardrobeSelectionTestItems()
	items[0]["description"], items[1]["description"] = "奶白色宽松针织衫", "高腰直筒牛仔裤"
	items = append(items, map[string]any{"id": "existing-shoes", "description": "平底帆布鞋", "slot": "shoes", "clothing_type": "shoes", "source_verified": true, "availability": "available", "ownership": "owned"})
	sections := map[string]any{"current_appearance": map[string]any{"wearing_state": "known", "worn_items": []any{items[0]}}}
	plans := []map[string]any{{"name": "日常学院风", "tags": []any{"daily"}, "items": []any{items[0], items[1], items[2]}}}
	calls := 0
	router := newFakeProviderRouter().on("wardrobe_preparation_v1", func(wire map[string]any) fakeProviderResult {
		calls++
		for _, key := range []string{"tools", "max_tokens", "max_completion_tokens"} {
			if _, exists := wire[key]; exists {
				t.Error("unexpected request field", key)
			}
		}
		messages := arrayValue(wire["messages"])
		input := decodeObject([]byte(stringValue(mapValue(messages[1])["content"])))
		catalog := arrayValue(input["registered_items"])
		if len(catalog) != len(items) {
			t.Error("registered inventory missing from physical request", input)
		}
		refs := []any{}
		for _, raw := range catalog {
			item := mapValue(raw)
			if stringValue(item["id"]) == "" || stringValue(item["slot"]) == "" || stringValue(item["clothing_type"]) == "" || strings.Count(jsonString(input), stringValue(item["description"])) != 1 {
				t.Error("inventory identity, metadata or unique catalogue changed", item)
			}
			refs = append(refs, item["id"])
		}
		if calls == 1 {
			return fakeProviderResult{Structured: map[string]any{"items": []any{}, "plans": []any{}, "wear_item_refs": []any{"existing-top"}, "reason": "保留当前上衣；虽然下装未选中，但逻辑上是完整穿搭"}}
		}
		feedback := mapValue(input["selection_feedback"])
		if feedback["error"] != "wardrobe_initial_wear_incomplete" || !reflect.DeepEqual(arrayValue(feedback["missing_body_slots"]), []any{"lower_body"}) || !reflect.DeepEqual(decisionServiceRefValues(feedback["selected_item_refs"]), []string{"existing-top"}) {
			t.Error("retry omitted the failed selection or missing lower body", feedback)
		}
		system := stringValue(mapValue(messages[0])["content"])
		if !strings.Contains(system, "最终完整穿搭") || !strings.Contains(system, "不是增量") {
			t.Error("full replacement selection is not explicit")
		}
		return fakeProviderResult{Structured: map[string]any{"items": []any{}, "plans": []any{}, "wear_item_refs": refs, "reason": "依据目录选择包含上衣、下装和鞋履的完整集合"}}
	})
	provider := &ProviderClient{HTTP: &http.Client{Transport: router}}
	var previous map[string]any
	for attempt := 0; attempt < 2; attempt++ {
		ctx := WithADKCapabilityInvoker(context.Background(), &adkFakeInvoker{}, &ADKCapabilityTrace{})
		completion, err := provider.generateWithEino(ctx, EinoModelCall{
			Assignment: providerAssignment{Role: "cognitive_assessment", BaseURL: "http://wardrobe.invalid", ModelID: "fake", Timeout: 10 * time.Second},
			Role:       "cognitive_assessment", Scenario: "wardrobe_preparation", Messages: formalPromptMessages(FormalAgentWardrobePreparation, wardrobePreparationMessages(nil, sections, nil, items, plans, true, previous)),
			JSONMode: true, SchemaName: "wardrobe_preparation_v1", ResponseSchema: wardrobePreparationSchema(),
		})
		if err != nil {
			t.Fatal(err)
		}
		previous = decodeObject([]byte(completion.Message.Content))
		selected, selectionErr := wardrobeSelectionItemIDs(previous, items)
		if attempt == 0 {
			if selectionErr == nil || selectionErr.Error() != "wardrobe_initial_wear_incomplete" || len(selected) != 0 {
				t.Fatal("reason prose replaced incomplete selection validation", selected, selectionErr)
			}
		} else if selectionErr != nil || !reflect.DeepEqual(selected, []string{"existing-bottom", "existing-shoes", "existing-top"}) {
			t.Fatal("corrected full selection failed", selected, selectionErr)
		}
	}
	if calls != 2 {
		t.Fatal("wrong model call count", calls)
	}
}
