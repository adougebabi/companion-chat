package core

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// wakeUpCadencePlan is what one settled WakeUp asks of the durable clock.
// Need is the character's declaration ("" when the cycle declared nothing,
// e.g. a failed run, sleep or disabled timer); Boundary is the earliest typed
// life boundary (Schedule item start/end, activity not_before/active_until).
type wakeUpCadencePlan struct {
	Need        string
	RequestedAt time.Time
	Boundary    time.Time
}

// due returns the next wake, its phase and the character-requested time that
// is still pending. Without a short-term need the routine check runs after 30
// minutes; every_10_minutes wakes after 10; a requested time wins when it is
// earlier. An undeclared cycle keeps an earlier request; "none" clears it.
func (p wakeUpCadencePlan) due(now, storedRequest time.Time) (time.Time, string, time.Time) {
	now = now.UTC()
	due, phase := now.Add(wakeUpRoutineInterval), wakeUpPhaseRoutine
	if p.Need == wakeUpNextNeedInterval {
		due, phase = now.Add(wakeUpShortTermInterval), wakeUpPhaseShortTerm
	}
	request := storedRequest
	switch p.Need {
	case wakeUpNextNeedAt:
		request = p.RequestedAt
	case wakeUpNextNeedNone:
		request = time.Time{}
	}
	if !request.After(now) {
		request = time.Time{}
	}
	if !request.IsZero() && !request.After(due) {
		due, phase = request.UTC(), wakeUpPhaseRequested
	}
	if p.Boundary.After(now) && p.Boundary.Before(due) {
		due, phase = p.Boundary.UTC(), wakeUpPhaseBoundary
	}
	return due, phase, request
}

// wakeUpCadencePlanFromAssessment reads the optional next_wake declaration.
// A requested time is bounded to [now+5m, now+24h]; malformed declarations
// never fail the cycle. The returned diagnostics go into the persisted wake
// result so every adjustment stays visible.
func wakeUpCadencePlanFromAssessment(assessment map[string]any, now time.Time) (wakeUpCadencePlan, map[string]any) {
	now = now.UTC()
	raw, declared := assessment["next_wake"]
	if !declared || raw == nil {
		return wakeUpCadencePlan{}, map[string]any{"need": "undeclared"}
	}
	value := mapValue(raw)
	need := strings.TrimSpace(stringValue(value["need"]))
	diagnostics := map[string]any{"need": need}
	if reason := strings.TrimSpace(stringValue(value["reason"])); reason != "" {
		diagnostics["reason"] = truncateRunes(reason, 200)
	}
	switch need {
	case wakeUpNextNeedNone, wakeUpNextNeedInterval:
		return wakeUpCadencePlan{Need: need}, diagnostics
	case wakeUpNextNeedAt:
	default:
		diagnostics["adjustment"] = "unknown_need_ignored"
		return wakeUpCadencePlan{}, diagnostics
	}
	diagnostics["requested_at"] = stringValue(value["at"])
	requested, ok := parseWakeUpInstant(value["at"])
	if !ok {
		diagnostics["adjustment"] = "invalid_time_used_interval"
		diagnostics["need"] = wakeUpNextNeedInterval
		return wakeUpCadencePlan{Need: wakeUpNextNeedInterval}, diagnostics
	}
	if earliest := now.Add(wakeUpRequestedMinDelay); requested.Before(earliest) {
		requested = earliest
		diagnostics["adjustment"] = "clamped_to_min"
	} else if latest := now.Add(wakeUpRequestedMaxDelay); requested.After(latest) {
		requested = latest
		diagnostics["adjustment"] = "clamped_to_max"
	}
	diagnostics["effective_requested_at"] = formatWakeUpInstant(requested)
	return wakeUpCadencePlan{Need: wakeUpNextNeedAt, RequestedAt: requested}, diagnostics
}

func formatWakeUpInstant(at time.Time) string {
	return at.UTC().Format(time.RFC3339Nano)
}

func parseWakeUpInstant(value any) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(stringValue(value)))
	return at.UTC(), err == nil
}

// clearRetiredWakeUpCadence drops the idle-slot and 20/40/60 backoff fields of
// the retired cadence from a clock payload.
func clearRetiredWakeUpCadence(payload map[string]any) {
	delete(payload, "idle_noop_streak")
	delete(payload, "idle_backoff_until")
	delete(payload, "idle_slot")
}

// wakeUpPlannedDue is the due time the clock last decided, used when a
// preempting cognition hands the clock back. Rows written before the current
// cadence keep their retired backoff/slot due.
func wakeUpPlannedDue(payload map[string]any) (time.Time, bool) {
	if due, ok := parseWakeUpInstant(payload[wakeUpNextDuePayload]); ok {
		return due, true
	}
	if due, ok := parseWakeUpInstant(payload["idle_backoff_until"]); ok {
		return due, true
	}
	if intValue(payload["idle_version"]) == 1 {
		if since, ok := parseWakeUpInstant(payload["idle_since"]); ok && intValue(payload["idle_slot"]) >= 0 {
			return since.Add(time.Duration(intValue(payload["idle_slot"])+1) * wakeUpFirstIdleDelay), true
		}
	}
	return time.Time{}, false
}

// wakeUpLifeBoundary is the earliest future Schedule item start/end or active
// activity not_before/active_until; the clock never sleeps past it.
func wakeUpLifeBoundary(projection ContextProjection, now time.Time) time.Time {
	var boundary time.Time
	consider := func(value any) {
		due, ok := parseWakeUpInstant(value)
		if ok && due.After(now) && (boundary.IsZero() || due.Before(boundary)) {
			boundary = due
		}
	}
	for _, raw := range arrayValue(projection.Schedule["items"]) {
		item := mapValue(raw)
		if item["status"] == "cancelled" || item["status"] == "invalidated" || item["status"] == "skipped" {
			continue
		}
		consider(item["start_at"])
		consider(item["end_at"])
	}
	for _, item := range projection.ActiveActivities {
		consider(item["not_before"])
		consider(item["active_until"])
	}
	return boundary
}

// Accepted Goal handoffs retain their own review time even when they are not
// yet offered to the current WakeUp. These are persisted typed times, not a
// model's free-text wait condition.
func capWakeUpDueForGoalsTx(ctx context.Context, tx pgx.Tx, owner string, now, due time.Time) (time.Time, error) {
	rows, err := tx.Query(ctx, `
		SELECT g.execution_hint
		FROM public.fluctlight_goals g
		WHERE g.fluctlight_id=$1 AND g.status='active' AND NOT g.context_review_required
		  AND g.execution_hint#>>'{execution_handoff,status}'='pending'
		  AND COALESCE((g.execution_hint#>>'{execution_handoff,attempts}')::int,0)<$3
		  AND (g.profile_id IS NULL OR g.profile_id='' OR g.profile_id=COALESCE(
			(SELECT active_profile_id FROM public.fluctlight_personality_runtime WHERE fluctlight_id=$1),'default'))
		  AND NOT (g.deadline_policy='hard' AND g.deadline IS NOT NULL AND g.deadline<=$2)`, owner, now, goalExecutionReconsiderations)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return time.Time{}, err
		}
		hint := decodeObject(raw)
		var review time.Time
		for _, value := range []any{mapValue(hint["execution_handoff"])["not_before"], hint["next_review_at"]} {
			if at, err := time.Parse(time.RFC3339Nano, stringValue(value)); err == nil && at.After(review) {
				review = at
			}
		}
		if !review.After(now) {
			review = now.Add(wakeUpShortTermInterval)
		}
		if review.Before(due) {
			due = review.UTC()
		}
	}
	return due, rows.Err()
}
