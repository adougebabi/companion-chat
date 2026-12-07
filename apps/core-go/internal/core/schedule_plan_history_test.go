package core

import (
	"strings"
	"testing"
	"time"
)

func scheduleHistoryFixtureItem(start, end, activity, place string) map[string]any {
	return map[string]any{"id": "item-" + activity, "start_at": start, "end_at": end, "activity": activity, "scene": "家", "location": "卧室", "place_id": place, "item_type": "routine", "status": "planned", "priority": "0.5", "flexibility": "0.5", "interruption_cost": "0.5"}
}

// The 12-07 replan: the planner wrote the finished items with UTC digits and
// a +08:00 offset and reworded one, and kept the running free time whole.
// Core keeps the history itself, so the plan is accepted as history-valid.
func TestScheduleReplanKeepsCompletedHistoryWhateverThePlannerCopied(t *testing.T) {
	current := map[string]any{"revision": 1, "local_date": "2026-12-07", "timezone": "Asia/Shanghai", "completed_before": "2026-12-07T09:25:30.000+00:00", "items": []any{
		scheduleHistoryFixtureItem("2026-12-06T16:00:00.000+00:00", "2026-12-07T00:00:00.000+00:00", "整理直播设备与个人私密用品", "place-bedroom"),
		scheduleHistoryFixtureItem("2026-12-07T00:00:00.000+00:00", "2026-12-07T09:00:00.000+00:00", "直播", "place-living"),
		scheduleHistoryFixtureItem("2026-12-07T09:00:00.000+00:00", "2026-12-07T12:00:00.000+00:00", "自由时间", "place-bedroom"),
		scheduleHistoryFixtureItem("2026-12-07T12:00:00.000+00:00", "2026-12-07T16:00:00.000+00:00", "休息与睡眠", "place-bedroom"),
	}}
	shopping := scheduleHistoryFixtureItem("2026-12-07T18:00:00.000+08:00", "2026-12-07T20:00:00.000+08:00", "去商场挑衣服", "")
	shopping["place_id"], shopping["place_ref"] = "mall-key", "mall-key"
	shopping["planned_action_slot"] = true
	delete(shopping, "id")
	planned := map[string]any{"items": []any{
		scheduleHistoryFixtureItem("2026-12-06T16:00:00.000+08:00", "2026-12-07T00:00:00.000+08:00", "整理直播设备与个人其他用品", "place-bedroom"),
		shopping,
		scheduleHistoryFixtureItem("2026-12-07T20:00:00.000+08:00", "2026-12-08T00:00:00.000+08:00", "休息与睡眠", "place-bedroom"),
	}, "new_places": []any{map[string]any{"key": "mall-key", "name": "嘉年华时尚广场", "description": "商场"}}}

	adoptCompletedScheduleHistory(SchedulePlanInput{Schedule: current}, planned)

	if err := validateCompletedScheduleHistory(current, planned, mustParseScheduleTime(t, "2026-12-07T09:25:30Z")); err != nil {
		t.Fatalf("history not kept: %v\n%s", err, jsonString(planned["items"]))
	}
	items := arrayValue(planned["items"])
	wantActivities := []string{"整理直播设备与个人私密用品", "直播", "自由时间", "自由时间", "去商场挑衣服", "休息与睡眠"}
	if len(items) != len(wantActivities) {
		t.Fatalf("items = %s", jsonString(items))
	}
	var previousEnd string
	for index, raw := range items {
		item := mapValue(raw)
		if stringValue(item["activity"]) != wantActivities[index] {
			t.Fatalf("item %d = %q, want %q: %s", index, item["activity"], wantActivities[index], jsonString(items))
		}
		if _, leaked := item["id"]; leaked && index < 4 {
			t.Fatalf("history kept the read-model id: %v", item)
		}
		if index > 0 && !mustParseScheduleTime(t, stringValue(item["start_at"])).Equal(mustParseScheduleTime(t, previousEnd)) {
			t.Fatalf("items %d and %d are not contiguous: %s", index-1, index, jsonString(items))
		}
		previousEnd = stringValue(item["end_at"])
	}
	running, continuation := mapValue(items[2]), mapValue(items[3])
	if !mustParseScheduleTime(t, stringValue(running["end_at"])).Equal(mustParseScheduleTime(t, "2026-12-07T09:25:30Z")) || !mustParseScheduleTime(t, stringValue(continuation["end_at"])).Equal(mustParseScheduleTime(t, "2026-12-07T10:00:00Z")) {
		t.Fatalf("running item not cut at the boundary and continued until the new plan: %v / %v", running, continuation)
	}
	place := mapValue(items[4])
	if place["place_ref"] != "mall-key" || place["place_id"] != nil || place["planned_action_slot"] != nil {
		t.Fatalf("new place key or slot flag not normalized: %v", place)
	}
}

func TestScheduleReplanPlannerSeesOnlyUnfinishedItemsInLocalTime(t *testing.T) {
	input := SchedulePlanInput{Timezone: "Asia/Shanghai", Schedule: map[string]any{"revision": 2, "local_date": "2026-12-07", "timezone": "Asia/Shanghai", "completed_before": "2026-12-07T09:25:30.000+00:00", "items": []any{
		scheduleHistoryFixtureItem("2026-12-07T00:00:00.000+00:00", "2026-12-07T09:00:00.000+00:00", "直播", "place-living"),
		scheduleHistoryFixtureItem("2026-12-07T09:00:00.000+00:00", "2026-12-07T12:00:00.000+00:00", "自由时间", "place-bedroom"),
	}}}
	encoded := jsonString(scheduleReplanModelInput(input))
	if strings.Contains(encoded, "直播") {
		t.Fatalf("finished item shown to the planner: %s", encoded)
	}
	for _, want := range []string{"自由时间", "17:00:00.000+08:00", "17:25:30.000+08:00"} {
		if !strings.Contains(encoded, want) {
			t.Fatalf("planner input missing %q: %s", want, encoded)
		}
	}
}

func mustParseScheduleTime(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := parseScheduleTime(value)
	if err != nil {
		t.Fatalf("time %q: %v", value, err)
	}
	return at
}
