package core

import (
	"errors"
	"strings"
	"time"
)

// "Going now" is laid out by Core (T-408). Asked to replan "现在出发去逛
// Lolita 店", the planner put the visit at 12:00 over the existing evening
// and bound no place, so nothing changed. When the character goes somewhere
// or starts something now, there is nothing left to plan: the activity starts
// this minute, everything before stays, and what it covers moves out of its
// way. Only what and where come from the model (go_now), and the place is an
// existing world place or one proposed through new_places.

const (
	goNowDefaultMinutes = 90
	goNowMinMinutes     = 15
	goNowMaxMinutes     = 480
	goNowPlaceKey       = "go_now_place"
)

func scheduleGoNowSchema() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []any{"activity"},
		"description": "Going somewhere or starting something right now: Core starts it this minute and moves what it covers. Give place_id of an existing place, or new_place when the place does not exist yet.",
		"properties": map[string]any{
			"activity":         map[string]any{"type": "string", "minLength": 1, "maxLength": 80},
			"duration_minutes": map[string]any{"type": "integer", "minimum": goNowMinMinutes, "maximum": goNowMaxMinutes},
			"item_type":        map[string]any{"type": "string", "maxLength": 32},
			"location":         map[string]any{"type": "string", "maxLength": 80},
			"place_id":         map[string]any{"type": "string", "maxLength": 128},
			"new_place": map[string]any{"type": "object", "additionalProperties": false, "required": []any{"name"}, "properties": map[string]any{
				"name": map[string]any{"type": "string", "minLength": 1, "maxLength": 40}, "description": map[string]any{"type": "string", "maxLength": 200}, "visual_prompt": map[string]any{"type": "string", "maxLength": 400},
			}},
		},
	}
}

// buildGoNowSchedulePlan returns replacement items and the boundary: the
// accepted items before this minute, the activity from this minute, then the
// accepted items after it, cut where the activity covers them.
func buildGoNowSchedulePlan(schedule, goNow map[string]any, now time.Time) (map[string]any, error) {
	if intValue(schedule["revision"]) <= 0 {
		return nil, errors.New("schedule_go_now_schedule_missing")
	}
	activity := strings.TrimSpace(stringValue(goNow["activity"]))
	if activity == "" {
		return nil, errors.New("schedule_go_now_activity_required")
	}
	location, err := time.LoadLocation(canonicalTimezone(stringValue(schedule["timezone"])))
	if err != nil {
		return nil, errors.New("schedule_timezone_invalid")
	}
	day, err := time.ParseInLocation("2006-01-02", stringValue(schedule["local_date"]), location)
	if err != nil {
		return nil, errors.New("schedule_replan_local_date_invalid")
	}
	dayEnd := day.AddDate(0, 0, 1)
	boundary := now.UTC().Truncate(time.Minute)
	if !boundary.Before(dayEnd.Add(-time.Minute)) {
		return nil, errors.New("schedule_go_now_day_over")
	}
	minutes := intValue(goNow["duration_minutes"])
	if minutes == 0 {
		minutes = goNowDefaultMinutes
	}
	minutes = min(max(minutes, goNowMinMinutes), goNowMaxMinutes)
	slotEnd := boundary.Add(time.Duration(minutes) * time.Minute)
	if slotEnd.After(dayEnd) {
		slotEnd = dayEnd
	}

	items, _, _ := scheduleHistoryBefore(schedule, boundary)
	place := strings.TrimSpace(stringValue(goNow["location"]))
	slot := map[string]any{
		"start_at": formatInstant(boundary), "end_at": formatInstant(slotEnd),
		"activity": activity, "scene": firstString(place, activity),
		"item_type": firstString(strings.TrimSpace(stringValue(goNow["item_type"])), "leisure"), "status": "planned",
		"priority": 0.7, "flexibility": 0.5, "interruption_cost": 0.4,
	}
	planned := map[string]any{"reschedule_policy": mapValue(schedule["reschedule_policy"])}
	if planned["reschedule_policy"] == nil {
		planned["reschedule_policy"] = map[string]any{}
	}
	if newPlace := mapValue(goNow["new_place"]); strings.TrimSpace(stringValue(newPlace["name"])) != "" {
		name := strings.TrimSpace(stringValue(newPlace["name"]))
		place = firstString(place, name)
		slot["place_ref"] = goNowPlaceKey
		proposal := map[string]any{"key": goNowPlaceKey, "name": name, "description": strings.TrimSpace(stringValue(newPlace["description"]))}
		if visual := strings.TrimSpace(stringValue(newPlace["visual_prompt"])); visual != "" {
			proposal["visual_prompt"] = visual
		}
		planned["new_places"] = []any{proposal}
	} else if id := strings.TrimSpace(stringValue(goNow["place_id"])); id != "" {
		slot["place_id"] = id
	}
	if place != "" {
		slot["location"], slot["scene"] = place, place
	}
	items = append(items, slot)
	for _, raw := range arrayValue(schedule["items"]) {
		old := mapValue(raw)
		end, endErr := parseScheduleTime(stringValue(old["end_at"]))
		start, startErr := parseScheduleTime(stringValue(old["start_at"]))
		if startErr != nil || endErr != nil || !end.After(slotEnd) {
			continue
		}
		kept := scheduleHistoryItem(old)
		if start.Before(slotEnd) {
			kept["start_at"] = formatInstant(slotEnd)
		}
		items = append(items, kept)
	}
	planned["items"] = items
	planned["completed_before"] = formatInstant(boundary)
	return planned, nil
}
