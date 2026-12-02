package core

import (
	"context"
	"testing"
	"time"
)

// The character was moved by a scene_event (source=event); the user says
// "把现在这项改成去咖啡馆". schedule.edit switches the scene to the edited item
// through an internal scene_event, which must carry the edit's evidence and
// must not outlive the item.
func TestScheduleEditSceneAlignmentCarriesEvidenceAndEndsWithItem(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 30, 0, 0, time.UTC)
	app := &App{Clock: fixedClock(now)}
	invocation := CapabilityInvocation{
		CallID: "call-edit", CapabilityName: scheduleEditCapabilityName, SourceFactID: "fact_user_cafe",
		Metadata: InvocationMetadata{FluctlightID: "fl_1", OperationID: "op-edit"},
	}
	life := map[string]any{"context_revision": "rev-1", "source": "event", "event_id": "event_walk", "event_revision": 2,
		"scene": "公园", "activity": "散步", "location": "公园"}
	itemEnd := now.Add(40 * time.Minute)
	item := map[string]any{"activity": "喝咖啡", "scene": "咖啡馆", "location": "咖啡馆",
		"start_at": now.Add(-20 * time.Minute).Format(time.RFC3339Nano), "end_at": itemEnd.Format(time.RFC3339Nano)}
	resolved := CapabilityContext{Life: &CurrentLifeContext{Data: life}}

	// Regression shape: the old alignment had no provenance and was rejected.
	bare := invocation
	bare.CapabilityName = "scene_event"
	bare.Arguments = jsonBytes(map[string]any{"operation": "switch", "scene": "咖啡馆", "activity": "喝咖啡", "location": "咖啡馆", "confidence": 1})
	if _, err := app.prepareSceneCapability(context.Background(), bare, resolved); err == nil {
		t.Fatal("scene_event without evidence must stay rejected")
	}

	align, err := sceneAlignmentInvocation(invocation, item)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := app.prepareSceneCapabilityUntil(context.Background(), align, resolved, itemEnd)
	if err != nil {
		t.Fatalf("aligned scene was rejected: %v", err)
	}
	plan, err := scenePlanFromInvocation(prepared)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.EvidenceRefs) != 1 || plan.EvidenceRefs[0] != "fact_user_cafe" || plan.Operation != "switch" || plan.Scene != "咖啡馆" || plan.ExpectedSource != "event" {
		t.Fatalf("aligned scene plan=%#v", plan)
	}
	if !plan.EndsAt.Equal(itemEnd) {
		t.Fatalf("aligned scene ends at %s, want the item end %s", plan.EndsAt, itemEnd)
	}
	// A longer item still gets at most the default scene duration.
	long, err := app.prepareSceneCapabilityUntil(context.Background(), align, resolved, now.Add(5*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if longPlan, _ := scenePlanFromInvocation(long); !longPlan.EndsAt.Equal(now.Add(sceneDefaultDuration)) {
		t.Fatalf("long item scene ends at %s", longPlan.EndsAt)
	}
	if _, err := app.prepareSceneCapabilityUntil(context.Background(), align, resolved, now); err == nil {
		t.Fatal("an item that already ended must not start a scene")
	}
	// Ordinary scene_event keeps the default duration.
	plain, err := app.prepareSceneCapability(context.Background(), align, resolved)
	if err != nil {
		t.Fatal(err)
	}
	if plainPlan, _ := scenePlanFromInvocation(plain); !plainPlan.EndsAt.Equal(now.Add(sceneDefaultDuration)) {
		t.Fatalf("default scene ends at %s", plainPlan.EndsAt)
	}
}

func TestScheduleItemCoveringAtReturnsItemEnd(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 30, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	schedule := map[string]any{"items": []any{
		map[string]any{"id": "a", "start_at": at(-2 * time.Hour), "end_at": at(-time.Hour)},
		map[string]any{"id": "b", "start_at": at(-time.Hour), "end_at": at(30 * time.Minute)},
		map[string]any{"id": "c", "start_at": at(30 * time.Minute), "end_at": at(2 * time.Hour)},
	}}
	item, end := scheduleItemCoveringAt(schedule, now)
	if stringValue(item["id"]) != "b" || !end.Equal(now.Add(30*time.Minute)) {
		t.Fatalf("covering item=%v end=%s", item, end)
	}
	if item, _ := scheduleItemCoveringAt(schedule, now.Add(3*time.Hour)); item != nil {
		t.Fatalf("no item covers a time after the schedule: %v", item)
	}
}

// Alignment is decided on the edited times as well: moving a later item to
// now aligns, editing a past or still-future item does not.
func TestScheduleEditCoversNowUsesPostEditTimes(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 30, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	future := map[string]any{"id": "item_cafe", "start_at": at(2 * time.Hour), "end_at": at(3 * time.Hour)}
	current := map[string]any{"id": "item_cafe", "start_at": at(-time.Hour), "end_at": at(time.Hour)}
	past := map[string]any{"id": "item_cafe", "start_at": at(-3 * time.Hour), "end_at": at(-2 * time.Hour)}
	args := map[string]any{"item_id": "item_cafe", "operation": "move"}
	plan := func(start, end time.Duration) map[string]any {
		return map[string]any{"items": []any{
			map[string]any{"source_item_id": "other", "start_at": at(-time.Hour), "end_at": at(time.Hour)},
			map[string]any{"source_item_id": "item_cafe", "start_at": at(start), "end_at": at(end)},
		}}
	}
	if !scheduleEditCoversNow(plan(0, time.Hour), args, future, now) {
		t.Fatal("moving a future item to now must align the scene")
	}
	if !scheduleEditCoversNow(plan(-time.Hour, time.Hour), args, current, now) {
		t.Fatal("editing the current item must align the scene")
	}
	if scheduleEditCoversNow(plan(4*time.Hour, 5*time.Hour), args, future, now) {
		t.Fatal("moving a future item to later must not align the scene")
	}
	if scheduleEditCoversNow(map[string]any{"items": []any{}}, args, past, now) {
		t.Fatal("editing an item that already ended must not align the scene")
	}
}
