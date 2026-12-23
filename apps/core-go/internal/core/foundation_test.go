package core

import "testing"

func TestNormalizeFoundationCollectionsWrapsFlatProviderArrays(t *testing.T) {
	foundation := map[string]any{
		"initial_goals":      []any{"完成一组雨天街拍", "整理暗房流程"},
		"initial_intentions": []any{"每天早晨告知主人拍摄计划"},
	}

	normalizeFoundationCollections(foundation)

	goals, ok := foundation["initial_goals"].([]any)
	if !ok || len(goals) != 2 {
		t.Fatalf("goals = %#v, want two typed items", foundation["initial_goals"])
	}
	goal := goals[0].(map[string]any)
	if goal["description"] != "完成一组雨天街拍" || goal["importance"] != 0.5 || goal["urgency"] != 0.5 {
		t.Fatalf("goal = %#v, want preserved description and required numeric fields", goal)
	}
	intentions, ok := foundation["initial_intentions"].([]any)
	if !ok || len(intentions) != 1 {
		t.Fatalf("intentions = %#v, want one typed item", foundation["initial_intentions"])
	}
	intention := intentions[0].(map[string]any)
	if intention["action"] != "每天早晨告知主人拍摄计划" || intention["confidence"] != 0.5 || intention["goal_index"] != 0 {
		t.Fatalf("intention = %#v, want preserved action and required fields", intention)
	}
}

func TestNormalizeFoundationCollectionsPreservesTypedItems(t *testing.T) {
	foundation := map[string]any{
		"initial_goals":      []any{map[string]any{"description": "ship", "importance": 0.9, "urgency": 0.2}},
		"initial_intentions": []any{map[string]any{"action": "review", "goal_index": 0, "confidence": 0.8}},
	}
	normalizeFoundationCollections(foundation)
	goals := arrayValue(foundation["initial_goals"])
	intentions := arrayValue(foundation["initial_intentions"])
	if len(goals) != 1 || stringValue(mapValue(goals[0])["description"]) != "ship" {
		t.Fatalf("typed goal was not preserved: %#v", goals)
	}
	if len(intentions) != 1 || stringValue(mapValue(intentions[0])["action"]) != "review" {
		t.Fatalf("typed intention was not preserved: %#v", intentions)
	}
}

func TestJSONInitializationPreservesGoalsAndIntentionsAcrossAllShapes(t *testing.T) {
	// Case 1: more intentions than goals, without explicit goal_index, repeated 6 times
	rawJSON := `{
		"core_persona": {
			"identity": {"name": "林汐", "timezone": "Asia/Shanghai"},
			"personality": {"openness": 0.7},
			"behavioral_policy": {"message_length": "medium"},
			"life_profile": {},
			"personality_system": {"mode": "single", "profiles": []}
		},
		"initial_goals": [
			{"description": "整理旧书店日常"}
		],
		"initial_intentions": [
			{"action": "每天早上开窗通风"},
			{"description": "午后煮一壶热茶"},
			{"title": "记录每天的来访客人"}
		]
	}`
	for i := 0; i < 6; i++ {
		parsed, ok := parseStandardPersonaJSON(rawJSON)
		if !ok {
			t.Fatalf("run %d: expected parseStandardPersonaJSON true", i)
		}
		prepared, err := prepareInitializationResponse(parsed)
		if err != nil {
			t.Fatalf("run %d: prepareInitializationResponse failed: %v", i, err)
		}
		goals := arrayValue(prepared["initial_goals"])
		intentions := arrayValue(prepared["initial_intentions"])
		if len(goals) != 1 || stringValue(mapValue(goals[0])["description"]) != "整理旧书店日常" {
			t.Fatalf("run %d: goals lost: %#v", i, goals)
		}
		if len(intentions) != 3 {
			t.Fatalf("run %d: expected 3 intentions preserved, got %d: %#v", i, len(intentions), intentions)
		}
		wantActions := []string{"每天早上开窗通风", "午后煮一壶热茶", "记录每天的来访客人"}
		for idx, want := range wantActions {
			if got := stringValue(mapValue(intentions[idx])["action"]); got != want {
				t.Fatalf("run %d: intention[%d].action = %q, want %q", i, idx, got, want)
			}
		}
	}

	// Case 2: nested inside core_persona and standalone identity + initial_intentions without goals
	standaloneJSON := `{
		"identity": {"name": "小禾", "timezone": "Asia/Shanghai"},
		"initial_intentions": [
			{"action": "在阳台照看绿植"},
			{"intent": "晚上写一段日记"}
		]
	}`
	parsed, ok := parseStandardPersonaJSON(standaloneJSON)
	if !ok {
		t.Fatal("expected standalone JSON with initial_intentions to parse deterministically")
	}
	prepared, err := prepareInitializationResponse(parsed)
	if err != nil {
		t.Fatalf("standalone prepareInitializationResponse failed: %v", err)
	}
	if len(arrayValue(prepared["initial_goals"])) != 0 {
		t.Fatalf("expected no fabricated goals, got %#v", prepared["initial_goals"])
	}
	if intentions := arrayValue(prepared["initial_intentions"]); len(intentions) != 2 {
		t.Fatalf("expected 2 intentions preserved without goals, got %#v", intentions)
	}

	// Case 3: missing or empty fields do not fail or fabricate items
	emptyJSON := `{
		"core_persona": {
			"identity": {"name": "素白", "timezone": "Asia/Shanghai"},
			"personality": {},
			"behavioral_policy": {},
			"life_profile": {},
			"personality_system": {"mode": "single", "profiles": []}
		},
		"initial_goals": [],
		"initial_intentions": []
	}`
	parsedEmpty, ok := parseStandardPersonaJSON(emptyJSON)
	if !ok {
		t.Fatal("expected empty goals/intentions JSON to parse")
	}
	preparedEmpty, err := prepareInitializationResponse(parsedEmpty)
	if err != nil {
		t.Fatalf("empty prepareInitializationResponse failed: %v", err)
	}
	if len(arrayValue(preparedEmpty["initial_goals"])) != 0 || len(arrayValue(preparedEmpty["initial_intentions"])) != 0 {
		t.Fatalf("expected empty goals and intentions, got goals=%#v intentions=%#v", preparedEmpty["initial_goals"], preparedEmpty["initial_intentions"])
	}
}
