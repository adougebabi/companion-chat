package core

import (
	"testing"
	"time"
)

func npcAt(t *testing.T, clock string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-12-02 is a Wednesday (weekday).
	value, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-02 "+clock, loc)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func shopkeeper(t *testing.T, home string) map[string]any {
	t.Helper()
	profile, err := normalizeNPCWorkProfile(map[string]any{"work_place_id": "shop", "day": "weekday", "start": "10:00", "end": "20:00", "activity": "看店"}, home)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"id": "npc-shop", "position_mode": "routine", "home_place_id": home, "work_profile": profile, "routine": npcRoutineFromProfile(profile, home)}
}

func plannedPlace(npc map[string]any, at time.Time) (string, string) {
	plan := npcPlannedPosition(npc, at)
	if plan == nil {
		return "", ""
	}
	return stringValue(plan["place_id"]), stringValue(plan["activity"])
}

func TestNPCWorkProfileDerivesWorkHomeAndSleepWithoutOverlap(t *testing.T) {
	npc := shopkeeper(t, "home")
	for clock, want := range map[string][2]string{
		"03:00": {"home", "睡觉"}, "08:00": {"home", "在家"}, "12:00": {"shop", "看店"},
		"21:00": {"home", "下班回家"}, "23:30": {"home", "睡觉"},
	} {
		place, activity := plannedPlace(npc, npcAt(t, clock))
		if place != want[0] || activity != want[1] {
			t.Fatalf("%s: got %s/%s want %v", clock, place, activity, want)
		}
	}
	// Weekend is a rest day at home for a weekday worker.
	saturday := npcAt(t, "12:00").AddDate(0, 0, 3)
	if place, activity := plannedPlace(npc, saturday); place != "home" || activity != "休息日在家" {
		t.Fatal("weekend rest day", place, activity)
	}
	// Derived slots never overlap (the same rule validateNPCRoutine enforces).
	routine := arrayValue(npc["routine"])
	for i := range routine {
		for j := 0; j < i; j++ {
			a, b := mapValue(routine[i]), mapValue(routine[j])
			if a["day"] != b["day"] && a["day"] != "daily" && b["day"] != "daily" {
				continue
			}
			as, _ := parseNPCClock(stringValue(a["start"]))
			ae, _ := parseNPCClock(stringValue(a["end"]))
			bs, _ := parseNPCClock(stringValue(b["start"]))
			be, _ := parseNPCClock(stringValue(b["end"]))
			inside := func(m, x, y int) bool {
				if y > x {
					return m >= x && m < y
				}
				return m >= x || m < y
			}
			for m := 0; m < 1440; m++ {
				if inside(m, as, ae) && inside(m, bs, be) {
					t.Fatalf("slots overlap at %d: %v %v", m, a, b)
				}
			}
		}
	}
}

func TestNPCWithoutHomeIsOffMapAfterWork(t *testing.T) {
	npc := shopkeeper(t, "")
	if place, _ := plannedPlace(npc, npcAt(t, "12:00")); place != "shop" {
		t.Fatal("at work", place)
	}
	if place, _ := plannedPlace(npc, npcAt(t, "21:00")); place != "" {
		t.Fatal("an NPC without a modelled home must not appear anywhere after work", place)
	}
}

func TestNPCWorkProfileRejectsInvalidHours(t *testing.T) {
	for _, raw := range []map[string]any{
		{"start": "10:00", "end": "20:00"},
		{"work_place_id": "shop", "start": "20:00", "end": "10:00"},
		{"work_place_id": "shop", "start": "10:00", "end": "20:00", "day": "sometimes"},
		{"work_place_id": "shop", "start": "06:00", "end": "20:00", "sleep_start": "23:00", "sleep_end": "07:00"},
		{"work_place_id": "shop", "start": "10:00", "end": "20:00", "unexpected": true},
	} {
		if _, err := normalizeNPCWorkProfile(raw, "home"); err == nil {
			t.Fatal("invalid profile accepted", raw)
		}
	}
	if profile, err := normalizeNPCWorkProfile(map[string]any{}, "home"); err != nil || len(profile) != 0 {
		t.Fatal("empty profile must clear", profile, err)
	}
}

func TestNPCDayAdjustmentsOverrideOnlyTheirDay(t *testing.T) {
	npc := shopkeeper(t, "home")
	// A sale: the shopkeeper works until 22:00 today.
	npc["day_adjustments"] = []any{map[string]any{"mode": "work_hours", "start_clock": "10:00", "end_clock": "22:00", "activity": "促销活动加班"}}
	if place, activity := plannedPlace(npc, npcAt(t, "21:00")); place != "shop" || activity != "促销活动加班" {
		t.Fatal("extended hours", place, activity)
	}
	if place, _ := plannedPlace(npc, npcAt(t, "22:30")); place != "home" {
		t.Fatal("home after extended hours", place)
	}
	// Feeling unwell: stays home all day and the shop is not staffed.
	npc["day_adjustments"] = []any{map[string]any{"mode": "day_off", "activity": "身体不适在家休息"}}
	if place, activity := plannedPlace(npc, npcAt(t, "12:00")); place != "home" || activity != "身体不适在家休息" {
		t.Fatal("day off", place, activity)
	}
	noHome := shopkeeper(t, "")
	noHome["day_adjustments"] = npc["day_adjustments"]
	if place, _ := plannedPlace(noHome, npcAt(t, "12:00")); place != "" {
		t.Fatal("day off without a home is off-map", place)
	}
	// A one-off errand takes priority over work.
	npc["day_adjustments"] = []any{map[string]any{"mode": "slot", "start_clock": "14:00", "end_clock": "15:00", "place_id": "market", "activity": "去市场进货"}}
	if place, _ := plannedPlace(npc, npcAt(t, "14:30")); place != "market" {
		t.Fatal("errand slot", place)
	}
	if place, _ := plannedPlace(npc, npcAt(t, "15:30")); place != "shop" {
		t.Fatal("back to work", place)
	}
	// No adjustment: the base routine applies again.
	delete(npc, "day_adjustments")
	if place, _ := plannedPlace(npc, npcAt(t, "21:00")); place != "home" {
		t.Fatal("base routine", place)
	}
}

func TestSeedRoutineInfersWorkProfile(t *testing.T) {
	profile := inferSeedNPCWorkProfile(defaultNPCRoutine([]string{"grocer", "food", "square"}, 0))
	if profile["work_place_id"] != "grocer" || profile["start"] != "09:00" || profile["end"] != "18:30" || profile["inferred"] != true {
		t.Fatal(profile)
	}
	if _, err := normalizeNPCWorkProfile(profile, ""); err != nil {
		t.Fatal(err)
	}
	if inferSeedNPCWorkProfile(nil) != nil {
		t.Fatal("empty routine has no workplace")
	}
}

func TestLeisureSeedRoutineGetsNoWorkProfile(t *testing.T) {
	places := []string{"grocer", "food", "square", "meeting"}
	// The walking/reading resident is not at work anywhere.
	if profile := inferSeedNPCWorkProfile(defaultNPCRoutine(places, 1)); profile != nil {
		t.Fatal("leisure routine became a work block", profile)
	}
	if seedNPCWorkProfile(seedNPCNames[1], defaultNPCRoutine(places, 1), "") != nil {
		t.Fatal("leisure seed NPC must keep its plain routine")
	}
	// A single place mixing work with meals and walks is not clearly work.
	if profile := inferSeedNPCWorkProfile(defaultNPCRoutine([]string{"only"}, 0)); profile != nil {
		t.Fatal("mixed routine became a work block", profile)
	}
	// Work interrupted by a long stay elsewhere is not one work block.
	long := []any{
		map[string]any{"day": "daily", "start": "09:00", "end": "11:00", "place_id": "shop", "activity": "看店"},
		map[string]any{"day": "daily", "start": "11:00", "end": "14:00", "place_id": "park", "activity": "散步"},
		map[string]any{"day": "daily", "start": "14:00", "end": "18:00", "place_id": "shop", "activity": "看店"},
	}
	if profile := inferSeedNPCWorkProfile(long); profile != nil {
		t.Fatal("long interruption accepted", profile)
	}
}

func TestSeedWorkProfileOnlyForUntouchedDefaultRoutine(t *testing.T) {
	places := []string{"grocer", "food", "square"}
	routine := defaultNPCRoutine(places, 0)
	if profile := seedNPCWorkProfile(seedNPCNames[0], routine, ""); profile == nil || profile["work_place_id"] != "grocer" {
		t.Fatal("untouched work seed routine must be inferred", profile)
	}
	// Same shape over a different place list is still the shipped default.
	if !isDefaultNPCRoutine(defaultNPCRoutine([]string{"a", "b", "c", "d"}, 0), 0) {
		t.Fatal("default over other places not recognised")
	}
	edited := defaultNPCRoutine(places, 0)
	mapValue(edited[1])["end"] = "13:00"
	if isDefaultNPCRoutine(edited, 0) || seedNPCWorkProfile(seedNPCNames[0], edited, "") != nil {
		t.Fatal("an Owner-edited routine must never be overwritten")
	}
	moved := defaultNPCRoutine(places, 0)
	mapValue(moved[2])["place_id"] = "square"
	if isDefaultNPCRoutine(moved, 0) {
		t.Fatal("moving one work slot to another place is an edit")
	}
	if seedNPCWorkProfile("其他人", routine, "") != nil {
		t.Fatal("only seed NPCs are backfilled")
	}
	if isDefaultNPCRoutine(defaultNPCRoutine(places, 1), 0) {
		t.Fatal("routines of different seeds must not match")
	}
}

func TestNPCScheduleAdjustmentsOnlyWhenTheyApply(t *testing.T) {
	if npcScheduleApplies("routine", true, "work_hours") != nil || npcScheduleApplies("routine", false, "day_off") != nil || npcScheduleApplies("routine", false, "slot") != nil {
		t.Fatal("applicable adjustment rejected")
	}
	if npcScheduleApplies("routine", false, "work_hours") == nil {
		t.Fatal("work_hours without a work profile changes nothing and must be rejected")
	}
	for _, mode := range []string{"fixed", "unknown"} {
		for _, kind := range []string{"work_hours", "day_off", "slot"} {
			if npcScheduleApplies(mode, true, kind) == nil {
				t.Fatal("adjustment for a non-routine NPC accepted", mode, kind)
			}
		}
	}
}

func TestNPCScheduleEventEffectIsClosed(t *testing.T) {
	valid := []map[string]any{
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "店庆加班", "schedule": map[string]any{"mode": "work_hours", "start": "10:00", "end": "22:00"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "身体不适", "schedule": map[string]any{"mode": "day_off"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "进货", "schedule": map[string]any{"mode": "slot", "start": "14:00", "end": "15:00", "place_id": "p", "activity": "去市场进货"}},
	}
	for _, effect := range valid {
		if err := validateWorldEventDefinition(worldEventTestDefinition(effect)); err != nil {
			t.Fatal(effect, err)
		}
	}
	invalidEffects := []map[string]any{
		{"kind": "npc_schedule", "scope": "place", "place_id": "p", "npc_id": "n", "value": "x", "schedule": map[string]any{"mode": "day_off"}},
		{"kind": "npc_schedule", "scope": "world", "value": "x", "schedule": map[string]any{"mode": "day_off"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "x", "schedule": map[string]any{"mode": "work_hours", "start": "22:00", "end": "10:00"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "x", "schedule": map[string]any{"mode": "slot", "start": "14:00", "end": "15:00"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "x", "schedule": map[string]any{"mode": "vanish"}},
		{"kind": "npc_schedule", "scope": "world", "npc_id": "n", "value": "x", "schedule": map[string]any{"mode": "day_off", "start": "10:00"}},
		{"kind": "weather", "scope": "world", "value": "雨", "schedule": map[string]any{"mode": "day_off"}},
	}
	for _, effect := range invalidEffects {
		if validateWorldEventDefinition(worldEventTestDefinition(effect)) == nil {
			t.Fatal("invalid npc_schedule accepted", effect)
		}
	}
	twice := worldEventTestDefinition(valid[0], valid[1])
	if validateWorldEventDefinition(twice) == nil {
		t.Fatal("two schedule changes for one NPC in one event are contradictory")
	}
}
