package core

import (
	"context"
	"encoding/json"
	"testing"
)

func goalLifeScreenApp(t *testing.T, answers map[string]string) (*App, *replyEffectsServer) {
	t.Helper()
	invoker, fake := replyEffectsInvoker(t, answers, nil)
	return invoker.app, fake
}

func TestLifeGoalScreenRejectsChatStrategiesAndMissingMeans(t *testing.T) {
	goals := []goalScreenCandidate{{ID: "g1", Outcome: "积极响应对方的搭配灵感，换装后拍照分享上身效果"}}
	for _, tc := range []struct {
		name    string
		answers map[string]string
		reason  string
	}{
		{"chat strategy", map[string]string{"rather than a way of chatting": "no"}, "chat_strategy"},
		{"online shopping", map[string]string{"rather than a way of chatting": "yes", "online shopping, online stores": "yes"}, "means_not_in_world"},
		{"life goal", map[string]string{"rather than a way of chatting": "yes", "online shopping, online stores": "no"}, ""},
		{"no reading keeps the goal", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, fake := goalLifeScreenApp(t, tc.answers)
			rejected := app.screenLifeGoals(context.Background(), "fl", "run", goals)
			if tc.reason == "" {
				if len(rejected) != 0 {
					t.Fatalf("rejected = %#v", rejected)
				}
			} else if len(rejected) != 1 || rejected[0].Reason != tc.reason || rejected[0].ID != "g1" {
				t.Fatalf("rejected = %#v, want %s", rejected, tc.reason)
			}
			if len(fake.requests) != 1 || len(fake.requests[0].Questions) != 2 {
				t.Fatalf("one batch with both questions expected: %#v", fake.requests)
			}
		})
	}
}

func TestGoalPlannerCommitPrepareReturnsScreenFeedback(t *testing.T) {
	app, _ := goalLifeScreenApp(t, map[string]string{"rather than a way of chatting": "no"})
	capability := goalPlannerCapability{app, goalPlannerCommit}
	args := map[string]any{"reason": "plan", "changes": []any{
		map[string]any{"id": "new-1", "operation": "create", "desired_outcome": "通过日常穿搭分享和对方建立默契"},
		map[string]any{"id": "old-1", "operation": "pause", "expected_revision": 2},
	}}
	inv := CapabilityInvocation{CallID: "call", CapabilityName: goalPlannerCommit, Arguments: json.RawMessage(jsonString(args)), Metadata: InvocationMetadata{FluctlightID: "fl", OperationID: "op"}}
	prepared, err := capability.Prepare(context.Background(), inv, CapabilityContext{})
	if err != nil {
		t.Fatal(err)
	}
	result, handled, err := preparedHandledCapabilityResult(prepared)
	if err != nil || !handled {
		t.Fatalf("expected handled feedback, handled=%v err=%v", handled, err)
	}
	if result.Status != "handled" || stringValue(mapValue(result.Output)["warning_code"]) != "goal_not_life_goal" {
		t.Fatalf("result = %#v", result)
	}
	rejected := arrayValue(decodeObject(jsonBytes(result.Output))["rejected_goals"])
	if len(rejected) != 1 || stringValue(mapValue(rejected[0])["id"]) != "new-1" {
		t.Fatalf("feedback = %#v", result.Output)
	}

	// Only creates are screened; a commit without new goals passes through.
	app2, fake := goalLifeScreenApp(t, map[string]string{"rather than a way of chatting": "no"})
	inv.Arguments = json.RawMessage(jsonString(map[string]any{"reason": "review", "reviewed_goal_ids": []any{"old-1"}}))
	unchanged, err := goalPlannerCapability{app2, goalPlannerCommit}.Prepare(context.Background(), inv, CapabilityContext{})
	if err != nil || len(unchanged.PreparedPayload) != 0 || len(fake.requests) != 0 {
		t.Fatalf("review-only commit was screened: %#v err=%v requests=%d", unchanged, err, len(fake.requests))
	}
}

func TestInitialGoalRejectionsKeepOriginalsAndRemapIntentions(t *testing.T) {
	prepared := map[string]any{
		"initial_goals": []any{
			map[string]any{"description": "积极响应对方的搭配灵感"},
			map[string]any{"id": "contest", "description": "给插画比赛投稿"},
			map[string]any{"id": "chat", "description": "和对方建立默契"},
		},
		"initial_intentions": []any{
			map[string]any{"action": "主动问对方喜欢什么风格", "goal_index": 0},
			map[string]any{"action": "画完第二张线稿", "goal_index": 1},
			map[string]any{"action": "多分享穿搭", "linked_goal_id": "chat"},
			map[string]any{"action": "周日去晨跑"},
		},
		"extensions": map[string]any{},
	}
	applyInitialGoalRejections(prepared, []goalScreenRejection{{ID: "0", Reason: "chat_strategy"}, {ID: "2", Reason: "chat_strategy"}})
	goals := arrayValue(prepared["initial_goals"])
	if len(goals) != 1 || stringValue(mapValue(goals[0])["description"]) != "给插画比赛投稿" {
		t.Fatalf("goals = %#v", goals)
	}
	intentions := arrayValue(prepared["initial_intentions"])
	if len(intentions) != 2 || stringValue(mapValue(intentions[0])["action"]) != "画完第二张线稿" || intValue(mapValue(intentions[0])["goal_index"]) != 0 || stringValue(mapValue(intentions[1])["action"]) != "周日去晨跑" {
		t.Fatalf("intentions = %#v", intentions)
	}
	extensions := mapValue(prepared["extensions"])
	recovered := mapValue(extensions["recovered_fields"])
	for _, path := range []string{"initial_goals[0]", "initial_goals[2]", "initial_intentions[0]", "initial_intentions[2]"} {
		if _, ok := recovered[path]; !ok {
			t.Fatalf("original %s not kept: %#v", path, recovered)
		}
	}
	if len(arrayValue(extensions["initialization_warnings"])) != 4 {
		t.Fatalf("warnings = %#v", extensions["initialization_warnings"])
	}
}
