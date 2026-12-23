package core

import (
	"testing"
	"time"
)

func TestPersonaSwitchWindowWrapsMidnight(t *testing.T) {
	window, ok := parsePersonaSwitchSchedule(map[string]any{"schedule": map[string]any{"start": "18:00", "end": "08:00"}})
	if !ok {
		t.Fatal("valid window rejected")
	}
	shanghai, _ := time.LoadLocation("Asia/Shanghai")
	cases := []struct {
		now    time.Time
		active bool
		since  time.Time
	}{
		{time.Date(2026, 12, 3, 17, 59, 0, 0, shanghai), false, time.Time{}},
		{time.Date(2026, 12, 3, 18, 0, 0, 0, shanghai), true, time.Date(2026, 12, 3, 18, 0, 0, 0, shanghai)},
		{time.Date(2026, 12, 3, 23, 30, 0, 0, shanghai), true, time.Date(2026, 12, 3, 18, 0, 0, 0, shanghai)},
		{time.Date(2026, 12, 4, 7, 59, 0, 0, shanghai), true, time.Date(2026, 12, 3, 18, 0, 0, 0, shanghai)},
		{time.Date(2026, 12, 4, 8, 0, 0, 0, shanghai), false, time.Time{}},
	}
	for _, c := range cases {
		since, active := window.activeSince(c.now)
		if active != c.active || !since.Equal(c.since) {
			t.Fatalf("%s: got active=%v since=%s, want %v %s", c.now, active, since, c.active, c.since)
		}
	}
}

func TestPersonaSwitchWindowSameDay(t *testing.T) {
	window, _ := parsePersonaSwitchSchedule(map[string]any{"schedule": map[string]any{"start": "09:00", "end": "12:30"}})
	if _, active := window.activeSince(time.Date(2026, 12, 3, 12, 29, 0, 0, time.UTC)); !active {
		t.Fatal("12:29 should be inside 09:00-12:30")
	}
	if _, active := window.activeSince(time.Date(2026, 12, 3, 12, 30, 0, 0, time.UTC)); active {
		t.Fatal("end is exclusive")
	}
}

func TestPersonaSwitchScheduleRejectsInvalid(t *testing.T) {
	for _, schedule := range []map[string]any{
		{"start": "18:00", "end": "18:00"}, {"start": "24:00", "end": "08:00"}, {"start": "18:0", "end": "08:00"},
		{"start": "傍晚", "end": "08:00"}, {},
	} {
		if _, ok := parsePersonaSwitchSchedule(map[string]any{"schedule": schedule}); ok {
			t.Fatalf("accepted invalid schedule %v", schedule)
		}
	}
}

func scheduleTestPersona(rules ...any) map[string]any {
	return map[string]any{"personality_system": map[string]any{
		"mode":      "multiple",
		"profiles":  []any{map[string]any{"id": "day", "name": "白天"}, map[string]any{"id": "night", "name": "夜晚"}},
		"switching": map[string]any{"rules": rules},
	}}
}

func TestDueScheduledPersonaSwitch(t *testing.T) {
	persona := scheduleTestPersona(
		map[string]any{"id": "night_clock", "kind": "persistent_deterministic", "condition": "18:00-08:00", "schedule": map[string]any{"start": "18:00", "end": "08:00"}, "source_profile_id": "day", "target_profile_id": "night"},
		map[string]any{"id": "night_scene", "kind": "persistent_semantic", "condition": "进入夜晚场景", "target_profile_id": "night"},
	)
	rules := normalizePersonaSwitchRules(persona, map[string]any{"active_profile_id": "day"}, "day").Rules
	evening := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	rule, since, due := dueScheduledPersonaSwitch(rules, "day", evening)
	if !due || rule.RuleID != "switch:night_clock" || !since.Equal(time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v %s %v", rule.RuleID, since, due)
	}
	if _, _, due := dueScheduledPersonaSwitch(rules, "night", evening); due {
		t.Fatal("already on target profile")
	}
	if _, _, due := dueScheduledPersonaSwitch(rules, "day", time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)); due {
		t.Fatal("outside window")
	}
	a := scheduledPersonaSwitchOperationID(rule.RuleID, since)
	b := scheduledPersonaSwitchOperationID(rule.RuleID, since.In(time.FixedZone("CST", 8*3600)))
	if a != b || a != "schedule_switch:switch:night_clock:2026-12-03T18:00:00Z" {
		t.Fatalf("operation id not stable per window: %s %s", a, b)
	}
}

func TestDeterministicSwitchRuleWithoutScheduleIsDisabled(t *testing.T) {
	persona := scheduleTestPersona(map[string]any{"id": "clock", "kind": "persistent_deterministic", "condition": "18:00 - 08:00 时间段", "target_profile_id": "night"})
	result := normalizePersonaSwitchRules(persona, map[string]any{"active_profile_id": "day"}, "day")
	if len(result.Rules) == 0 || result.Rules[0].Enabled {
		t.Fatalf("rule without schedule must be disabled: %+v", result.Rules)
	}
	found := false
	for _, diagnostic := range result.Diagnostics {
		found = found || diagnostic.Code == personaSwitchDiagnosticScheduleInvalid
	}
	if !found {
		t.Fatal("missing switch_schedule_invalid diagnostic")
	}
}

func TestValidateDeclaredSwitchRules(t *testing.T) {
	valid := []any{
		map[string]any{"id": "night_clock", "kind": "persistent_deterministic", "condition": "每天 18:00-08:00", "schedule": map[string]any{"start": "18:00", "end": "08:00"}, "source_profile_id": "day", "target_profile_id": "night", "enabled": true},
		map[string]any{"id": "mall", "kind": "persistent_semantic", "condition": "去商场", "target_profile_id": "night"},
		map[string]any{"id": "legacy", "condition": "聊天变得暧昧", "target_profile_id": "night"},
	}
	if err := validateDeclaredSwitchRules(scheduleTestPersona(valid...)); err != nil {
		t.Fatalf("valid rules rejected: %v", err)
	}
	for name, rule := range map[string]map[string]any{
		"missing id":       {"condition": "x", "target_profile_id": "night"},
		"unknown target":   {"id": "a", "condition": "x", "target_profile_id": "ghost"},
		"source is target": {"id": "a", "condition": "x", "source_profile_id": "night", "target_profile_id": "night"},
		"bad kind":         {"id": "a", "kind": "turn_takeover", "condition": "x", "target_profile_id": "night"},
		"bad window":       {"id": "a", "kind": "persistent_deterministic", "condition": "x", "schedule": map[string]any{"start": "18:00", "end": "18:00"}, "target_profile_id": "night"},
		"scene no text":    {"id": "a", "kind": "persistent_semantic", "condition": " ", "target_profile_id": "night"},
		"enabled string":   {"id": "a", "condition": "x", "target_profile_id": "night", "enabled": "yes"},
	} {
		err := validateDeclaredSwitchRules(scheduleTestPersona(rule))
		surface, ok := err.(*SurfaceError)
		if !ok || surface.Code != "switch_rules_invalid" || surface.Status != 422 {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	duplicate := map[string]any{"id": "a", "condition": "x", "target_profile_id": "night"}
	if err := validateDeclaredSwitchRules(scheduleTestPersona(duplicate, duplicate)); err == nil {
		t.Fatal("duplicate id accepted")
	}
}
