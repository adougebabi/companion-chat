package core

import (
	"sort"
	"time"
)

// Completed schedule history belongs to Core (T-407). The planner used to
// copy every completed item back field by field and cut the running item at
// the exact completed_before instant; one changed word or a UTC time written
// as local time rejected the whole replan (observed 12-07:
// schedule_replan_completed_history_changed). The planner now only writes
// what happens from completed_before on, and Core puts the accepted history
// in front of it:
//
//   - items of the current version that started before the boundary are
//     copied unchanged; the one still running ends at the boundary;
//   - planner items that end by the boundary are dropped, and one that
//     crosses it starts at the boundary;
//   - when the planner's first item starts after the boundary, the running
//     item continues until then, so the day stays contiguous.
//
// The result is still checked by the replan validation; this only stops the
// planner from being asked to repeat what Core already knows.
func adoptCompletedScheduleHistory(input SchedulePlanInput, planned map[string]any) {
	if planned == nil || intValue(input.Schedule["revision"]) <= 0 {
		return
	}
	boundary, err := time.Parse(time.RFC3339Nano, stringValue(input.Schedule["completed_before"]))
	if err != nil {
		return
	}
	history, running, runningEnd := scheduleHistoryBefore(input.Schedule, boundary)

	newPlaceKeys := map[string]bool{}
	for _, raw := range arrayValue(planned["new_places"]) {
		if key := stringValue(mapValue(raw)["key"]); key != "" {
			newPlaceKeys[key] = true
		}
	}
	type futureItem struct {
		item  map[string]any
		start time.Time
	}
	future := make([]futureItem, 0)
	unparsed := make([]any, 0)
	for _, raw := range arrayValue(planned["items"]) {
		item := mapValue(raw)
		if item == nil {
			continue
		}
		normalizePlannedItemPlace(item, newPlaceKeys)
		if len(input.PlannedAction) == 0 {
			delete(item, "planned_action_slot")
		}
		start, startErr := parseScheduleTime(stringValue(item["start_at"]))
		end, endErr := parseScheduleTime(stringValue(item["end_at"]))
		if startErr != nil || endErr != nil {
			// Left for the replan validation to reject with its own reason.
			unparsed = append(unparsed, item)
			continue
		}
		if !end.After(boundary) {
			continue
		}
		if start.Before(boundary) {
			item["start_at"] = formatInstant(boundary)
			start = boundary
		}
		future = append(future, futureItem{item: item, start: start})
	}
	sort.SliceStable(future, func(i, j int) bool { return future[i].start.Before(future[j].start) })

	items := append(make([]any, 0, len(history)+len(future)+len(unparsed)+1), history...)
	if running != nil {
		continueUntil := runningEnd
		if len(future) > 0 {
			continueUntil = future[0].start
		}
		if continueUntil.After(boundary) {
			continuation := scheduleHistoryItem(running)
			continuation["start_at"] = formatInstant(boundary)
			if continueUntil.After(runningEnd) {
				continueUntil = runningEnd
			}
			continuation["end_at"] = formatInstant(continueUntil)
			items = append(items, continuation)
		}
	}
	for _, entry := range future {
		items = append(items, entry.item)
	}
	planned["items"] = append(items, unparsed...)
}

// scheduleHistoryBefore copies the accepted items that started before the
// boundary, the running one ending at it, and returns that running item.
func scheduleHistoryBefore(schedule map[string]any, boundary time.Time) ([]any, map[string]any, time.Time) {
	history := make([]any, 0)
	var running map[string]any
	var runningEnd time.Time
	for _, raw := range arrayValue(schedule["items"]) {
		old := mapValue(raw)
		start, startErr := parseScheduleTime(stringValue(old["start_at"]))
		end, endErr := parseScheduleTime(stringValue(old["end_at"]))
		if startErr != nil || endErr != nil || !start.Before(boundary) {
			continue
		}
		kept := scheduleHistoryItem(old)
		if end.After(boundary) {
			kept["end_at"] = formatInstant(boundary)
			running, runningEnd = old, end
		}
		history = append(history, kept)
	}
	return history, running, runningEnd
}

// scheduleHistoryItem copies an accepted item as a replacement item: the
// stored semantics and links stay, read-model fields go.
func scheduleHistoryItem(old map[string]any) map[string]any {
	item := cloneMap(old)
	for _, key := range []string{"id", "action_status", "promise_schedule_valid", "promise_state", "planned_action_slot"} {
		delete(item, key)
	}
	return item
}

// normalizePlannedItemPlace keeps one place reference per item. A planner
// cannot know the runtime ID of a place it proposes, so a new place key put
// in place_id is the reference; when both are given, place_ref decides.
func normalizePlannedItemPlace(item map[string]any, newPlaceKeys map[string]bool) {
	ref, id := stringValue(item["place_ref"]), stringValue(item["place_id"])
	switch {
	case id != "" && newPlaceKeys[id]:
		item["place_ref"] = id
		delete(item, "place_id")
	case ref != "" && id != "" && ref != id:
		delete(item, "place_id")
	}
}
