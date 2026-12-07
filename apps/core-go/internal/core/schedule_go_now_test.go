package core

import (
	"testing"
	"time"
)

// "我现在就去逛逛": the activity starts this minute, history stays, the item
// it covers is cut and continues after it.
func TestGoNowStartsThisMinuteAndMovesWhatItCovers(t *testing.T) {
	schedule := map[string]any{"revision": 3, "local_date": "2026-12-07", "timezone": "Asia/Shanghai", "items": []any{
		scheduleHistoryFixtureItem("2026-12-06T16:00:00.000+00:00", "2026-12-07T09:00:00.000+00:00", "直播", "place-living"),
		scheduleHistoryFixtureItem("2026-12-07T09:00:00.000+00:00", "2026-12-07T12:00:00.000+00:00", "自由时间", "place-bedroom"),
		scheduleHistoryFixtureItem("2026-12-07T12:00:00.000+00:00", "2026-12-07T16:00:00.000+00:00", "休息与睡眠", "place-bedroom"),
	}}
	now := time.Date(2026, 12, 7, 9, 25, 40, 0, time.UTC)
	planned, err := buildGoNowSchedulePlan(schedule, map[string]any{"activity": "去商场逛 Lolita 店", "duration_minutes": 150, "location": "嘉年华时尚广场", "new_place": map[string]any{"name": "嘉年华时尚广场", "description": "商场"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	boundary := time.Date(2026, 12, 7, 9, 25, 0, 0, time.UTC)
	if err := validateCompletedScheduleHistory(schedule, planned, boundary); err != nil {
		t.Fatalf("history changed: %v\n%s", err, jsonString(planned["items"]))
	}
	items := arrayValue(planned["items"])
	want := []struct {
		activity, start, end string
	}{
		{"直播", "2026-12-06T16:00:00Z", "2026-12-07T09:00:00Z"},
		{"自由时间", "2026-12-07T09:00:00Z", "2026-12-07T09:25:00Z"},
		{"去商场逛 Lolita 店", "2026-12-07T09:25:00Z", "2026-12-07T11:55:00Z"},
		{"自由时间", "2026-12-07T11:55:00Z", "2026-12-07T12:00:00Z"},
		{"休息与睡眠", "2026-12-07T12:00:00Z", "2026-12-07T16:00:00Z"},
	}
	if len(items) != len(want) {
		t.Fatalf("items = %s", jsonString(items))
	}
	for index, expected := range want {
		item := mapValue(items[index])
		if item["activity"] != expected.activity || !mustParseScheduleTime(t, stringValue(item["start_at"])).Equal(mustParseScheduleTime(t, expected.start)) || !mustParseScheduleTime(t, stringValue(item["end_at"])).Equal(mustParseScheduleTime(t, expected.end)) {
			t.Fatalf("item %d = %v, want %+v", index, item, expected)
		}
	}
	slot := mapValue(items[2])
	if slot["place_ref"] != goNowPlaceKey || slot["location"] != "嘉年华时尚广场" || len(arrayValue(planned["new_places"])) != 1 || planned["completed_before"] != formatInstant(boundary) {
		t.Fatalf("slot place or boundary: %v %v", slot, planned)
	}
	if err := validateScheduleReplanItems(items); err != nil {
		t.Fatal(err)
	}
}

func TestGoNowExtractionMapsPlaceLabels(t *testing.T) {
	places := map[string]map[string]any{"place_1": {"id": "place-mall", "name": "商场"}}
	existing := replyEffectGoNowArgumentsFrom(map[string]any{"activity": "逛商场", "duration_minutes": 60, "item_type": "leisure", "place": "place_1"}, places, true)
	if existing["place_id"] != "place-mall" || existing["location"] != "商场" || existing["new_place"] != nil {
		t.Fatalf("existing place = %v", existing)
	}
	created := replyEffectGoNowArgumentsFrom(map[string]any{"activity": "逛 Lolita 店", "duration_minutes": 60, "place": "new", "new_place_name": "嘉年华时尚广场", "new_place_description": "商场"}, places, true)
	if mapValue(created["new_place"])["name"] != "嘉年华时尚广场" || created["place_id"] != nil {
		t.Fatalf("new place = %v", created)
	}
	if noWorld := replyEffectGoNowArgumentsFrom(map[string]any{"activity": "逛街", "place": "new", "new_place_name": "步行街"}, nil, false); noWorld["new_place"] != nil || noWorld["location"] != "步行街" {
		t.Fatalf("without a world only the name stays: %v", noWorld)
	}
}

// Against PostgreSQL: going now to an existing place and to a new one
// commits a schedule version from this minute and moves the character there;
// a replay changes nothing.
func TestGoNowReplanMovesTheCharacterNow(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	now := time.Date(2026, 10, 19, 6, 0, 30, 0, time.UTC) // 14:00 Asia/Shanghai
	f.app.Clock = func() time.Time { return now }
	pool := f.repository.Pool()
	if _, err := f.app.DispatchWorldSurface(f.ctx, "PUT", "/internal/fluctlights/"+f.fluctlightID+"/world", nil, f.ownerID, map[string]any{"name": "日常世界", "creation_preset": "daily", "expected_revision": 0, "reason": "go now test", "idempotency_key": "go-now-world"}); err != nil {
		t.Fatal(err)
	}
	var world, grocer string
	if err := pool.QueryRow(f.ctx, `SELECT b.world_id,p.id FROM public.fluctlight_world_bindings b JOIN public.world_places p ON p.world_id=b.world_id AND p.framework_key='["shops","grocer"]' WHERE b.fluctlight_id=$1`, f.fluctlightID).Scan(&world, &grocer); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`DELETE FROM public.life_schedule_items WHERE schedule_id IN (SELECT id FROM public.life_schedules WHERE fluctlight_id=$1)`, `DELETE FROM public.life_schedules WHERE fluctlight_id=$1`} {
		if _, err := pool.Exec(f.ctx, statement, f.fluctlightID); err != nil {
			t.Fatal(err)
		}
	}
	life := currentLifeForTest(t, f.ctx, f.app, f.fluctlightID, now)
	if _, err := f.app.AcceptSchedule(f.ctx, f.ownerID, f.fluctlightID, fullDaySchedulePayloadForTest(now, "go-now-baseline", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	f.app.Capabilities = nil
	f.app.Runtime = nil

	goTo := func(operation string, goNow map[string]any) ToolExecutionReceipt {
		t.Helper()
		receipt, err := f.app.ExecuteTool(f.ctx, f.request("schedule.replan", operation, map[string]any{"intent": "我现在就过去", "go_now": goNow}))
		if err != nil || receipt.Result.Status != "completed" {
			t.Fatalf("go now %s: %v %#v", operation, err, receipt.Result)
		}
		return receipt
	}
	goTo("go-now-grocer", map[string]any{"activity": "去杂货店买东西", "duration_minutes": 60, "place_id": grocer, "location": "杂货店"})
	schedule, life, err := f.app.readLifeContextSnapshotAt(f.ctx, f.fluctlightID, now)
	if err != nil {
		t.Fatal(err)
	}
	if intValue(schedule["revision"]) != 2 || life["place_id"] != grocer || life["activity"] != "去杂货店买东西" {
		t.Fatalf("not at the grocer now: revision=%v life=%v", schedule["revision"], life)
	}

	now = now.Add(70 * time.Minute)
	created := map[string]any{"activity": "去商场逛 Lolita 店", "duration_minutes": 120, "location": "嘉年华时尚广场", "new_place": map[string]any{"name": "嘉年华时尚广场", "description": "有很多服装店的商场"}}
	goTo("go-now-mall", created)
	var mall string
	if err := pool.QueryRow(f.ctx, `SELECT id FROM public.world_places WHERE world_id=$1 AND name='嘉年华时尚广场'`, world).Scan(&mall); err != nil {
		t.Fatalf("new place not registered: %v", err)
	}
	schedule, life, err = f.app.readLifeContextSnapshotAt(f.ctx, f.fluctlightID, now)
	if err != nil {
		t.Fatal(err)
	}
	if intValue(schedule["revision"]) != 3 || life["place_id"] != mall {
		t.Fatalf("not at the new mall now: revision=%v life=%v", schedule["revision"], life)
	}

	goTo("go-now-mall", created)
	var places, versions int
	if err := pool.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM public.world_places WHERE world_id=$1 AND name='嘉年华时尚广场'),(SELECT count(*) FROM public.life_schedules WHERE fluctlight_id=$2)`, world, f.fluctlightID).Scan(&places, &versions); err != nil || places != 1 || versions != 3 {
		t.Fatalf("replay changed things: places=%d versions=%d err=%v", places, versions, err)
	}
}
