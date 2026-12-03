package core

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A one-off scheduled trip whose window passed is closed (expired), not left
// paused forever; asking for the same trip again books a new window under the
// still-open goal instead of failing with intention_already_active.
func TestMissedScheduledShoppingExpiresAndCanBeRescheduled(t *testing.T) {
	for _, legacyPaused := range []bool{false, true} {
		name := "missed_window_expires"
		if legacyPaused {
			name = "legacy_paused_intention_is_retired"
		}
		t.Run(name, func(t *testing.T) {
			fixture := seedWardrobeToolFixture(t)
			fixture.seedAcceptedSchedule(t)
			location, _ := time.LoadLocation("Asia/Shanghai")
			now := time.Now().In(location)
			dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
			dayEnd := dayStart.AddDate(0, 0, 1)
			if !now.Add(30 * time.Minute).Before(dayEnd) {
				t.Skip("not enough time remains in the local day for a future appointment")
			}
			item := func(from, to time.Time, activity, scene string, selected bool) map[string]any {
				value := map[string]any{"start_at": from.Format(time.RFC3339Nano), "end_at": to.Format(time.RFC3339Nano), "activity": activity, "scene": scene,
					"item_type": "planned", "status": "planned", "priority": 0.5, "flexibility": 0.5, "interruption_cost": 0.5}
				if selected {
					value["planned_action_slot"] = true
				}
				return value
			}
			fixture.app.SchedulePlanner = scheduledPlannerFunc(func(_ context.Context, input SchedulePlanInput) (map[string]any, error) {
				boundary, err := parseScheduleTime(stringValue(input.Schedule["completed_before"]))
				if err != nil {
					return nil, err
				}
				start := time.Now().In(location).Add(5 * time.Minute).Truncate(time.Minute)
				end := start.Add(15 * time.Minute)
				// Like the real planner, keep the accepted history before the
				// boundary unchanged (truncating an item that crosses it) and
				// only plan the rest of the day.
				var items []any
				for _, raw := range arrayValue(input.Schedule["items"]) {
					old := cloneMap(mapValue(raw))
					oldStart, startErr := parseScheduleTime(stringValue(old["start_at"]))
					oldEnd, endErr := parseScheduleTime(stringValue(old["end_at"]))
					if startErr != nil || endErr != nil || !oldStart.Before(boundary) {
						continue
					}
					if oldEnd.After(boundary) {
						old["end_at"] = boundary.Format(time.RFC3339Nano)
					}
					items = append(items, old)
				}
				if len(items) == 0 {
					items = append(items, item(dayStart, boundary, "阅读", "书房", false))
				}
				items = append(items, item(boundary, start, "阅读", "书房", false),
					item(start, end, "去商场买衣服", "商场", true), item(end, dayEnd, "休息", "家", false))
				return map[string]any{"reschedule_policy": map[string]any{}, "items": items}, nil
			})
			fixture.app.Capabilities = nil
			fixture.app.Runtime = nil
			args := map[string]any{
				"goal": "买一件新外套", "action": "安排去商场买衣服", "expected_outcome": "衣柜里多一件外套", "reason": "用户提议去买衣服",
				"action_plan": map[string]any{"kind": "virtual_shopping", "duration_minutes": 15, "category": "coat", "slot": "outerwear", "description": "一件新外套"},
			}
			first, err := fixture.app.ExecuteTool(fixture.ctx, fixture.request(scheduleActivityCapabilityName, "plan-shopping-first", args))
			if err != nil || first.Result.Status != "completed" {
				t.Fatalf("first schedule receipt=%#v err=%v", first, err)
			}
			firstOutput := mapValue(first.Result.Output)
			intentionID, itemID := stringValue(firstOutput["intention_id"]), stringValue(firstOutput["schedule_item_id"])
			// The window passes without the trip starting.
			missedStart := time.Now().UTC().Add(-40 * time.Minute)
			missedEnd := missedStart.Add(15 * time.Minute)
			if !missedStart.After(dayStart) {
				t.Skip("not enough of the local day has passed to place a missed appointment")
			}
			// Move the trip into the past while keeping the accepted day
			// contiguous: reading | missed trip | reading (to the old trip end) | rest.
			if _, err := fixture.repository.Pool().Exec(fixture.ctx, `
				WITH target AS (SELECT schedule_id,start_at AS old_start,end_at AS old_end FROM public.life_schedule_items WHERE id=$1),
				ordered AS (
					SELECT i.id,row_number() OVER (ORDER BY i.start_at) AS n FROM public.life_schedule_items i, target t
					WHERE i.schedule_id=t.schedule_id AND i.start_at<t.old_start
				)
				UPDATE public.life_schedule_items i SET start_at=CASE
						WHEN i.id=$1 THEN $2::timestamptz
						WHEN o.n=1 THEN i.start_at
						ELSE $3::timestamptz END,
					end_at=CASE
						WHEN i.id=$1 THEN $3::timestamptz
						WHEN o.n=1 THEN $2::timestamptz
						ELSE t.old_end END
				FROM target t LEFT JOIN ordered o ON true
				WHERE i.schedule_id=t.schedule_id AND (i.id=$1 OR i.id=o.id)`, itemID, missedStart, missedEnd); err != nil {
				t.Fatal(err)
			}
			if _, err := fixture.repository.Pool().Exec(fixture.ctx, `UPDATE public.fluctlight_intentions SET trigger=jsonb_set(trigger,'{due_at}',to_jsonb($2::text),true),preferred_time=$3 WHERE id=$1`, intentionID, missedStart.Format(time.RFC3339Nano), missedStart); err != nil {
				t.Fatal(err)
			}
			if legacyPaused {
				// Older runtimes paused the intention on a missed window.
				if err := withTransaction(fixture.ctx, fixture.repository.Pool(), func(tx pgx.Tx) error {
					_, err := transitionLinkedIntentionTx(fixture.ctx, tx, fixture.fluctlightID, "default", intentionID, IntentionPause,
						"schedule-item:"+itemID, missedScheduledWindowReason, "schedule-missed:"+itemID, time.Now().UTC())
					return err
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				result, err := fixture.app.ProcessIntentionTrigger(fixture.ctx, intentionID)
				if err != nil || stringValue(result["status"]) != "missed" {
					t.Fatalf("missed window result=%#v err=%v", result, err)
				}
				var status string
				if err := fixture.repository.Pool().QueryRow(fixture.ctx, `SELECT status FROM public.fluctlight_intentions WHERE id=$1`, intentionID).Scan(&status); err != nil || status != string(IntentionExpired) {
					t.Fatalf("missed intention status=%q err=%v", status, err)
				}
			}
			again, err := fixture.app.ExecuteTool(fixture.ctx, fixture.request(scheduleActivityCapabilityName, "plan-shopping-again", args))
			if err != nil || again.Result.Status != "completed" {
				t.Fatalf("rescheduling after a missed window failed: receipt=%#v err=%v", again, err)
			}
			againOutput := mapValue(again.Result.Output)
			if stringValue(againOutput["intention_id"]) == intentionID || stringValue(againOutput["schedule_item_id"]) == itemID {
				t.Fatalf("reschedule reused the missed intention: %#v", againOutput)
			}
			if stringValue(againOutput["goal_id"]) != stringValue(firstOutput["goal_id"]) {
				t.Fatalf("reschedule should keep the open goal: first=%#v again=%#v", firstOutput, againOutput)
			}
			var oldStatus, newStatus string
			if err := fixture.repository.Pool().QueryRow(fixture.ctx, `SELECT status FROM public.fluctlight_intentions WHERE id=$1`, intentionID).Scan(&oldStatus); err != nil || oldStatus != string(IntentionExpired) {
				t.Fatalf("old intention status=%q err=%v", oldStatus, err)
			}
			if err := fixture.repository.Pool().QueryRow(fixture.ctx, `SELECT status FROM public.fluctlight_intentions WHERE id=$1`, stringValue(againOutput["intention_id"])).Scan(&newStatus); err != nil || newStatus != string(IntentionQualified) {
				t.Fatalf("new intention status=%q err=%v", newStatus, err)
			}
		})
	}
}
