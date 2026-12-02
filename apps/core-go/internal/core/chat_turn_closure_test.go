package core

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A suggestion the owner disabled or edited while the reply was generated is
// dropped from the binding list instead of failing publication.
func TestExpressionSuggestionChangedDuringReplyIsDroppedNotFatal(t *testing.T) {
	item := expressionSuggestionBinding{ID: "c1", Revision: 2, UseGeneration: 3, SourceMessageID: "m1", SourceConversation: "conv", SourceActor: "owner", SourceFingerprint: "f", SourceRevision: 1, Excerpt: "慢慢来呀", Situation: "安慰对方的时候", TriggerText: "当前轮"}
	if !expressionBindingCurrent(item, item, "enabled", 3, "owner", "conv") {
		t.Fatal("an unchanged suggestion must stay current")
	}
	edited := item
	edited.Revision = 3
	for name, current := range map[string]bool{
		"disabled":       expressionBindingCurrent(item, item, "disabled", 3, "owner", "conv"),
		"edited":         expressionBindingCurrent(item, edited, "enabled", 3, "owner", "conv"),
		"use_generation": expressionBindingCurrent(item, item, "enabled", 4, "owner", "conv"),
		"other_subject":  expressionBindingCurrent(item, item, "enabled", 3, "someone", "conv"),
	} {
		if current {
			t.Fatalf("%s suggestion stayed current", name)
		}
	}
	second := item
	second.ID = "c2"
	kept := currentExpressionBindings([]expressionSuggestionBinding{second, item, second}, map[string]bool{"c1": false, "c2": true})
	if len(kept) != 1 || kept[0].ID != "c2" {
		t.Fatalf("stale reference was kept or current one duplicated: %#v", kept)
	}
	// Scope mismatch needs no transaction: everything is dropped, no error.
	kept, err := validateExpressionSuggestionsTx(context.Background(), nil, "owner", "fid", "someone", "conv", []expressionSuggestionBinding{item})
	if err != nil || len(kept) != 0 {
		t.Fatalf("scope mismatch must drop, not fail: %#v %v", kept, err)
	}
	if got := string(jsonBytes(nonNilExpressionBindings(nil))); got != "[]" {
		t.Fatalf("empty binding list must encode as an array: %s", got)
	}
}

// An already open promise window is scheduled from now plus the planner lead;
// one too short to hold an appointment is not scheduled.
func TestChatPromiseScheduleStartClampsOpenWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 14, 2, 30, 0, time.UTC)
	future := now.Add(2 * time.Hour)
	if start, ok := chatPromiseScheduleStart(future, future.Add(time.Hour), now); !ok || !start.Equal(future) {
		t.Fatalf("a future window keeps its start: %v %v", start, ok)
	}
	start, ok := chatPromiseScheduleStart(now.Add(-time.Hour), now.Add(time.Hour), now)
	if want := time.Date(2026, 12, 1, 14, 8, 0, 0, time.UTC); !ok || !start.Equal(want) {
		t.Fatalf("an open window must start at the next minute after the lead: %v %v", start, ok)
	}
	if !start.After(now.Add(30 * time.Second)) {
		t.Fatal("the clamped start must satisfy the schedule request's future check")
	}
	if _, ok := chatPromiseScheduleStart(now.Add(-time.Hour), now.Add(chatPromiseScheduleLead+time.Minute), now); ok {
		t.Fatal("a nearly ended window cannot be scheduled")
	}
	if detail := chatPromiseScheduleDetail(now.Add(-time.Hour), now.Add(time.Hour), now); !strings.Contains(detail, "already started") {
		t.Fatalf("open-window detail is inaccurate: %s", detail)
	}
	if detail := chatPromiseScheduleDetail(future, future.Add(time.Hour), now); !strings.Contains(detail, "that day's schedule") {
		t.Fatalf("future detail changed: %s", detail)
	}
	if detail := chatPromiseScheduleDetail(now.Add(-time.Hour), now.Add(time.Minute), now); !strings.Contains(detail, "too little") {
		t.Fatalf("too-late detail is inaccurate: %s", detail)
	}
}

// Arrival at a promise's place inside its window completes the commitment
// with one satisfied judgment per criterion, citing the arrival event.
func TestPromiseArrivalFulfillmentRules(t *testing.T) {
	start := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	if !promiseArrivalInWindow(start, start, end) || !promiseArrivalInWindow(start.Add(10*time.Minute), start, end) {
		t.Fatal("arrival inside the window must count")
	}
	if promiseArrivalInWindow(start.Add(-time.Minute), start, end) || promiseArrivalInWindow(end, start, end) {
		t.Fatal("arrival outside the window must not count")
	}
	for status, want := range map[string]bool{"active": true, "blocked": true, "expired": true, "paused": false, "cancelled": false, "completed": false} {
		if promiseArrivalCompletes(status) != want {
			t.Fatalf("commitment status %s completes=%v", status, !want)
		}
	}
	judgments := promiseArrivalJudgments([]GoalCriterion{{ID: "criterion_a", Text: "在广场见面"}}, "life_event:event_1")
	if len(judgments) != 1 || judgments[0].CriterionID != "criterion_a" || judgments[0].Verdict != "satisfied" || len(judgments[0].EvidenceRefs) != 1 || judgments[0].EvidenceRefs[0] != "life_event:event_1" || goalEvidenceRefs(judgments)[0] != "life_event:event_1" {
		t.Fatalf("arrival judgments: %#v", judgments)
	}
	// The lifecycle the owner sees reads exactly the completed commitment.
	projected := projectPromiseLifecycle(map[string]any{"commitment_id": "c", "window_end": start.Format(time.RFC3339Nano), "commitment": map[string]any{"status": "completed"}}, end.Add(time.Hour))
	if projected["lifecycle"] != "fulfilled" {
		t.Fatalf("completed commitment must project as fulfilled: %v", projected["lifecycle"])
	}
}
