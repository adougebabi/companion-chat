package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"github.com/jackc/pgx/v5"
)

// Intention follow-through (T-419).
//
// Intentions come from goal planning, initialization, promises and
// reflection. Only shopping, haircut and hair dye carry an executable action
// plan; every other intention ("画完第二张线稿", "周日去晨跑", "试穿长裙给对方看")
// used to stay a candidate until it expired, because qualifying it needed the
// chat model to call a tool. Core now follows each one through:
//
//   - System One reads it once: done / now / later / none, and for later when.
//   - done completes it; none cancels it.
//   - now / later asks the schedule planner (schedule.replan) to place it as a
//     plain item of that day linked by follow_through_intention_id; a later
//     day waits until that day.
//   - once its item has passed in the accepted schedule, the intention
//     completes. An item dropped by a later replan is placed again (3 tries).
//
// Executable intentions keep their own path (intention_id + action_plan).

const (
	followThroughPoint = "goal.replenish_plan"

	followThroughChoiceQuestion = "The state holds one intention the character formed (intention), the goal it serves, the time, what she is doing now, her schedule for today and the recent messages. What happens with it? done: it already happened (for example she already changed clothes, tried something on or sent the picture she promised, or the messages show it is done). now: she does it right now. later: she does it at a later time. none: drop it — it no longer fits, it is not something to do, or it is just a way of chatting."
	followThroughWhenQuestion   = "The state holds one intention the character formed and her situation. If she does it later, when? later_today: later today. tomorrow: tomorrow. this_week: in the next few days."

	followThroughDecided   = "decided"
	followThroughPlacing   = "placing"
	followThroughScheduled = "scheduled"
	followThroughDone      = "completed"
	followThroughDropped   = "cancelled"
	followThroughGaveUp    = "gave_up"

	followThroughMaxAttempts = 3
	followThroughMaxUnread   = 5
	followThroughRetryAfter  = 30 * time.Minute
)

var followThroughChoiceCriteria = map[string]string{
	"done":  "It already happened",
	"now":   "She does it right now",
	"later": "She does it at a later time",
	"none":  "Drop it",
}

var followThroughWhenCriteria = map[string]string{
	"later_today": "Later today",
	"tomorrow":    "Tomorrow",
	"this_week":   "In the next few days",
}

type followThroughPlacementKey struct{}

func withFollowThroughPlacement(ctx context.Context, entries []map[string]any) context.Context {
	return context.WithValue(ctx, followThroughPlacementKey{}, entries)
}

func followThroughPlacementFromContext(ctx context.Context) []map[string]any {
	entries, _ := ctx.Value(followThroughPlacementKey{}).([]map[string]any)
	return entries
}

type followThroughIntention struct {
	ID, FluctlightID, OwnerID, Action, Outcome, Goal string
	Choice, When                                     string
	Attempts                                         int
}

// FollowThroughIntentions runs one bounded pass for the worker.
func (a *App) FollowThroughIntentions(ctx context.Context, limit int) (int, error) {
	if a == nil || a.DB == nil || limit <= 0 {
		return 0, nil
	}
	handled := 0
	decided, err := a.decideNewIntentions(ctx, limit)
	handled += decided
	if err != nil {
		return handled, err
	}
	placed, err := a.placeFollowThroughIntentions(ctx, limit)
	handled += placed
	if err != nil {
		return handled, err
	}
	completed, err := a.completeFollowThroughIntentions(ctx, limit)
	return handled + completed, err
}

func (a *App) decideNewIntentions(ctx context.Context, limit int) (int, error) {
	at := a.now().UTC()
	rows, err := a.DB.Pool().Query(ctx, `SELECT i.id,i.fluctlight_id,f.created_by_actor_id,i.action,COALESCE(i.expected_outcome,''),COALESCE(g.description,'')
		FROM public.fluctlight_intentions i
		JOIN public.fluctlights f ON f.id=i.fluctlight_id AND f.status='active'
		LEFT JOIN public.fluctlight_goals g ON g.id=i.goal_id
		WHERE i.status='candidate' AND i.expiration>$1
		  AND NOT EXISTS(SELECT 1 FROM public.intention_follow_through t WHERE t.intention_id=i.id AND NOT (t.status='unread' AND t.place_after<=$1 AND t.attempts<$3))
		  AND NOT EXISTS(SELECT 1 FROM public.life_schedule_items item WHERE item.intention_id=i.id)
		ORDER BY i.created_at LIMIT $2`, at, limit, followThroughMaxUnread)
	if err != nil {
		return 0, err
	}
	pending := []followThroughIntention{}
	for rows.Next() {
		var item followThroughIntention
		if err := rows.Scan(&item.ID, &item.FluctlightID, &item.OwnerID, &item.Action, &item.Outcome, &item.Goal); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	handled := 0
	for _, item := range pending {
		if ctx.Err() != nil {
			return handled, ctx.Err()
		}
		state := a.followThroughState(ctx, item)
		scope := decision.Scope{ActorSelf: item.FluctlightID, ActorUser: item.OwnerID, Agent: "intention_follow_through", RunID: "intention-follow-through:" + item.ID, CorrelationID: "intention-follow-through:" + item.ID, StateVersion: stableDigest(state)}
		readings, err := a.systemOneReadings(ctx, followThroughPoint, scope, state, []decision.Candidate{
			{ID: "follow_through", Question: decision.Question{Type: "choice", Instructions: followThroughChoiceQuestion, Criteria: followThroughChoiceCriteria}},
			{ID: "follow_through_when", Question: decision.Question{Type: "choice", Instructions: followThroughWhenQuestion, Criteria: followThroughWhenCriteria}},
		})
		if err != nil || readings["follow_through"] == "" {
			// No reading: leave the intention as it is and ask again later.
			a.recordDiagnosticEvent(ctx, "intention.follow_through.unread", "warning", item.FluctlightID, item.ID, scope.CorrelationID, map[string]any{"intention_id": item.ID, "error": fmt.Sprint(err), "readings": readings})
			if _, markErr := a.DB.Pool().Exec(ctx, `INSERT INTO public.intention_follow_through(intention_id,fluctlight_id,choice,status,place_after,attempts,last_error) VALUES($1,$2,'','unread',$3,1,'no_reading')
				ON CONFLICT(intention_id) DO UPDATE SET attempts=public.intention_follow_through.attempts+1,place_after=excluded.place_after,updated_at=now() WHERE public.intention_follow_through.status='unread'`, item.ID, item.FluctlightID, at.Add(followThroughRetryAfter)); markErr != nil {
				return handled, markErr
			}
			continue
		}
		item.Choice, item.When = readings["follow_through"], readings["follow_through_when"]
		if err := a.applyFollowThroughDecision(ctx, item, readings, at); err != nil {
			a.recordDiagnosticEvent(ctx, "intention.follow_through.failed", "warning", item.FluctlightID, item.ID, scope.CorrelationID, map[string]any{"intention_id": item.ID, "stage": "decide", "error": err.Error()})
			continue
		}
		a.recordDiagnosticEvent(ctx, "intention.follow_through.decided", "info", item.FluctlightID, item.ID, scope.CorrelationID, map[string]any{"intention_id": item.ID, "action": item.Action, "choice": item.Choice, "when": item.When})
		handled++
	}
	return handled, nil
}

// followThroughPlaceAfter maps the reading to the earliest moment Core asks
// the planner to place the intention.
func followThroughPlaceAfter(choice, when string, at time.Time) time.Time {
	if choice == "now" {
		return at
	}
	switch when {
	case "tomorrow":
		return at.Add(20 * time.Hour)
	case "this_week":
		return at.Add(44 * time.Hour)
	default:
		return at
	}
}

func (a *App) applyFollowThroughDecision(ctx context.Context, item followThroughIntention, readings map[string]string, at time.Time) error {
	return withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		status := followThroughDecided
		var placeAfter *time.Time
		switch item.Choice {
		case "done":
			if err := transitionFollowThroughIntentionTx(ctx, tx, item.ID, IntentionComplete, "already done (System One)", at); err != nil {
				return err
			}
			status = followThroughDone
		case "none":
			if err := transitionFollowThroughIntentionTx(ctx, tx, item.ID, IntentionCancel, "dropped (System One)", at); err != nil {
				return err
			}
			status = followThroughDropped
		case "now", "later":
			value := followThroughPlaceAfter(item.Choice, item.When, at)
			placeAfter = &value
			status = followThroughPlacing
			// The placement may be days away: keep the intention open until then.
			if err := extendFollowThroughExpirationTx(ctx, tx, item.ID, value.Add(36*time.Hour), at); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown follow-through choice %q", item.Choice)
		}
		_, err := tx.Exec(ctx, `INSERT INTO public.intention_follow_through(intention_id,fluctlight_id,choice,status,place_after,readings) VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT(intention_id) DO UPDATE SET choice=excluded.choice,status=excluded.status,place_after=excluded.place_after,readings=excluded.readings,attempts=0,last_error=NULL,updated_at=now()
			WHERE public.intention_follow_through.status='unread'`, item.ID, item.FluctlightID, item.Choice, status, placeAfter, jsonBytes(readings))
		return err
	})
}

func transitionFollowThroughIntentionTx(ctx context.Context, tx pgx.Tx, intentionID string, operation IntentionLifecycleOperation, reason string, at time.Time) error {
	current, err := loadIntentionAuthorityByIDTx(ctx, tx, intentionID)
	if err != nil {
		return err
	}
	if current.GoalRef == "" {
		// An intention without a goal may only ever be a candidate (Validate);
		// it ends by expiring now, which every reader already honours.
		next, record, err := ApplyIntentionCommand(current, IntentionCommand{Operation: IntentionUpdate, ExpectedRevision: current.Revision, Patch: IntentionPatch{Expiration: &at}, EvidenceRefs: []string{"intention-follow-through:" + intentionID}, Reason: reason, OccurredAt: at})
		if err != nil {
			return err
		}
		_, err = persistIntentionAuthorityTx(ctx, tx, &current, next, record, fmt.Sprintf("intention-follow-through:%s:%s:%d", intentionID, operation, current.Revision))
		return err
	}
	next, record, err := ApplyIntentionCommand(current, IntentionCommand{Operation: operation, ExpectedRevision: current.Revision, EvidenceRefs: append([]string{"intention-follow-through:" + intentionID}, current.EvidenceRefs...), Reason: reason, OccurredAt: at})
	if err != nil {
		return err
	}
	_, err = persistIntentionAuthorityTx(ctx, tx, &current, next, record, fmt.Sprintf("intention-follow-through:%s:%s:%d", intentionID, operation, current.Revision))
	return err
}

func extendFollowThroughExpirationTx(ctx context.Context, tx pgx.Tx, intentionID string, until, at time.Time) error {
	current, err := loadIntentionAuthorityByIDTx(ctx, tx, intentionID)
	if err != nil {
		return err
	}
	if !current.Expiration.Before(until) {
		return nil
	}
	next, record, err := ApplyIntentionCommand(current, IntentionCommand{Operation: IntentionUpdate, ExpectedRevision: current.Revision, Patch: IntentionPatch{Expiration: &until}, EvidenceRefs: []string{"intention-follow-through:" + intentionID}, Reason: "kept open until it is placed on the schedule", OccurredAt: at})
	if err != nil {
		return err
	}
	_, err = persistIntentionAuthorityTx(ctx, tx, &current, next, record, fmt.Sprintf("intention-follow-through:%s:extend:%d", intentionID, current.Revision))
	return err
}

// placeFollowThroughIntentions asks the planner to put due intentions on
// today's schedule, one replan per character.
func (a *App) placeFollowThroughIntentions(ctx context.Context, limit int) (int, error) {
	at := a.now().UTC()
	rows, err := a.DB.Pool().Query(ctx, `SELECT t.intention_id,t.fluctlight_id,f.created_by_actor_id,i.action,COALESCE(i.expected_outcome,''),COALESCE(g.description,''),t.choice,COALESCE(t.readings->>'follow_through_when',''),t.attempts
		FROM public.intention_follow_through t
		JOIN public.fluctlight_intentions i ON i.id=t.intention_id AND i.status='candidate' AND i.expiration>$1
		JOIN public.fluctlights f ON f.id=t.fluctlight_id AND f.status='active'
		LEFT JOIN public.fluctlight_goals g ON g.id=i.goal_id
		WHERE t.status='placing' AND (t.place_after IS NULL OR t.place_after<=$1)
		ORDER BY t.place_after NULLS FIRST,t.created_at LIMIT $2`, at, limit)
	if err != nil {
		return 0, err
	}
	byCharacter := map[string][]followThroughIntention{}
	order := []string{}
	for rows.Next() {
		var item followThroughIntention
		if err := rows.Scan(&item.ID, &item.FluctlightID, &item.OwnerID, &item.Action, &item.Outcome, &item.Goal, &item.Choice, &item.When, &item.Attempts); err != nil {
			rows.Close()
			return 0, err
		}
		if _, seen := byCharacter[item.FluctlightID]; !seen {
			order = append(order, item.FluctlightID)
		}
		byCharacter[item.FluctlightID] = append(byCharacter[item.FluctlightID], item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	handled := 0
	for _, fid := range order {
		items := byCharacter[fid]
		entries := make([]map[string]any, 0, len(items))
		lines := []string{}
		for _, item := range items {
			when := "later_today"
			if item.Choice == "now" {
				when = "now"
			}
			entries = append(entries, map[string]any{"follow_through_ref": item.ID, "action": item.Action, "goal": item.Goal, "when": when})
			lines = append(lines, "- "+item.Action)
		}
		intent := "角色自己决定要做这些事，请排进今天的日程（when=now 的从现在开始），其余安排不变：\n" + strings.Join(lines, "\n")
		operation := fmt.Sprintf("intention-follow-through:%s:%s:%d", fid, items[0].ID, items[0].Attempts)
		receipt, err := a.ExecuteTool(withFollowThroughPlacement(ctx, entries), ToolExecutionRequest{
			CapabilityName: "schedule.replan", OperationID: operation, AuthorizationActorID: items[0].OwnerID, SubjectActorID: items[0].OwnerID,
			FluctlightID: fid, Surface: CapabilitySurfaceAutonomy, CorrelationID: operation, EvidenceID: "intention:" + items[0].ID,
			Arguments: jsonBytes(map[string]any{"intent": truncateRunes(intent, 4000)}),
		})
		ok := err == nil && receipt.Result.Status == "completed"
		if markErr := a.markFollowThroughPlacement(ctx, items, ok, receipt, err); markErr != nil {
			return handled, markErr
		}
		handled += len(items)
	}
	return handled, nil
}

func (a *App) markFollowThroughPlacement(ctx context.Context, items []followThroughIntention, ok bool, receipt ToolExecutionReceipt, runErr error) error {
	at := a.now().UTC()
	return withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		for _, item := range items {
			var placed bool
			if ok {
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.life_schedule_items item JOIN public.life_schedules s ON s.id=item.schedule_id AND s.status='accepted' WHERE item.follow_through_intention_id=$1 AND item.end_at>$2)`, item.ID, at).Scan(&placed); err != nil {
					return err
				}
			}
			status, lastError := followThroughScheduled, ""
			if !placed {
				status = followThroughPlacing
				lastError = firstString(receipt.Result.ErrorCode, fmt.Sprint(runErr))
				if !ok && runErr == nil {
					lastError = firstString(receipt.Result.ErrorCode, receipt.Result.Status)
				}
				if detail := stringValue(mapValue(receipt.Result.Output)["detail"]); detail != "" && !ok {
					lastError = truncateRunes(lastError+": "+detail, 500)
				}
				if ok {
					lastError = "planner_did_not_place"
				}
				if item.Attempts+1 >= followThroughMaxAttempts {
					status = followThroughGaveUp
				}
			}
			retryAt := at
			if !placed {
				retryAt = at.Add(followThroughRetryAfter)
			}
			if _, err := tx.Exec(ctx, `UPDATE public.intention_follow_through SET status=$2,attempts=attempts+$3,last_error=NULLIF($4,''),place_after=$6,updated_at=$5 WHERE intention_id=$1`, item.ID, status, map[bool]int{true: 0, false: 1}[placed], lastError, at, retryAt); err != nil {
				return err
			}
			eventType := "intention.follow_through.scheduled"
			if !placed {
				eventType = "intention.follow_through.unplaced"
			}
			a.recordDiagnosticEvent(ctx, eventType, "info", item.FluctlightID, item.ID, "intention-follow-through:"+item.ID, map[string]any{"intention_id": item.ID, "action": item.Action, "status": status, "error": lastError})
		}
		return nil
	})
}

// completeFollowThroughIntentions completes intentions whose placed item has
// passed, and sends back to placing those whose item a later replan dropped.
func (a *App) completeFollowThroughIntentions(ctx context.Context, limit int) (int, error) {
	at := a.now().UTC()
	rows, err := a.DB.Pool().Query(ctx, `SELECT t.intention_id,t.fluctlight_id,
		  EXISTS(SELECT 1 FROM public.life_schedule_items item JOIN public.life_schedules s ON s.id=item.schedule_id AND s.status='accepted' WHERE item.follow_through_intention_id=t.intention_id AND item.end_at<=$1),
		  EXISTS(SELECT 1 FROM public.life_schedule_items item JOIN public.life_schedules s ON s.id=item.schedule_id AND s.status='accepted' WHERE item.follow_through_intention_id=t.intention_id AND item.end_at>$1)
		FROM public.intention_follow_through t
		JOIN public.fluctlight_intentions i ON i.id=t.intention_id AND i.status='candidate'
		WHERE t.status='scheduled' ORDER BY t.updated_at LIMIT $2`, at, limit)
	if err != nil {
		return 0, err
	}
	type scheduled struct {
		ID, FluctlightID string
		passed, upcoming bool
	}
	items := []scheduled{}
	for rows.Next() {
		var item scheduled
		if err := rows.Scan(&item.ID, &item.FluctlightID, &item.passed, &item.upcoming); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	handled := 0
	for _, item := range items {
		switch {
		case item.passed && !item.upcoming:
			err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
				if err := transitionFollowThroughIntentionTx(ctx, tx, item.ID, IntentionComplete, "its schedule item has passed", at); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE public.intention_follow_through SET status=$2,updated_at=$3 WHERE intention_id=$1`, item.ID, followThroughDone, at)
				return err
			})
			if err != nil {
				a.recordDiagnosticEvent(ctx, "intention.follow_through.failed", "warning", item.FluctlightID, item.ID, "intention-follow-through:"+item.ID, map[string]any{"intention_id": item.ID, "stage": "complete", "error": err.Error()})
				continue
			}
			a.recordDiagnosticEvent(ctx, "intention.follow_through.completed", "info", item.FluctlightID, item.ID, "intention-follow-through:"+item.ID, map[string]any{"intention_id": item.ID})
			handled++
		case !item.passed && !item.upcoming:
			// A later replan dropped its item: place it again.
			if _, err := a.DB.Pool().Exec(ctx, `UPDATE public.intention_follow_through SET status=CASE WHEN attempts+1>=$3 THEN $4 ELSE $2 END,attempts=attempts+1,place_after=$5,last_error='item_dropped',updated_at=$5 WHERE intention_id=$1`, item.ID, followThroughPlacing, followThroughMaxAttempts, followThroughGaveUp, at); err != nil {
				return handled, err
			}
			handled++
		}
	}
	return handled, nil
}

// followThroughState is what System One reads: the intention, its goal, the
// time, what she is doing, today's schedule and the recent messages.
func (a *App) followThroughState(ctx context.Context, item followThroughIntention) string {
	state := map[string]any{
		"intention": map[string]any{"action": item.Action, "expected_outcome": item.Outcome},
		"now":       a.now().UTC().Format(time.RFC3339),
	}
	if item.Goal != "" {
		state["goal"] = item.Goal
	}
	if schedule, err := a.followThroughTodaySchedule(ctx, item.FluctlightID); err == nil && len(schedule) > 0 {
		state["schedule_today"] = schedule
	}
	if recent, err := a.followThroughRecentMessages(ctx, item.FluctlightID); err == nil && len(recent) > 0 {
		state["recent_messages"] = recent
	}
	return jsonString(state)
}

func (a *App) followThroughTodaySchedule(ctx context.Context, fluctlightID string) ([]string, error) {
	rows, err := a.DB.Pool().Query(ctx, `SELECT item.start_at,item.end_at,item.activity FROM public.life_schedule_items item
		JOIN public.life_schedules s ON s.id=item.schedule_id AND s.status='accepted' AND s.fluctlight_id=$1
		WHERE item.end_at>$2 AND item.start_at<$3 ORDER BY item.start_at LIMIT 12`, fluctlightID, a.now().UTC(), a.now().UTC().Add(24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []string{}
	for rows.Next() {
		var start, end time.Time
		var activity string
		if err := rows.Scan(&start, &end, &activity); err != nil {
			return nil, err
		}
		lines = append(lines, start.UTC().Format(time.RFC3339)+"–"+end.UTC().Format("15:04")+" "+activity)
	}
	return lines, rows.Err()
}

func (a *App) followThroughRecentMessages(ctx context.Context, fluctlightID string) ([]string, error) {
	rows, err := a.DB.Pool().Query(ctx, `SELECT CASE WHEN m.author_actor_id=$1 THEN 'character' ELSE 'other' END,m.text FROM public.conversation_messages m
		JOIN public.fluctlight_direct_conversations d ON d.conversation_id=m.conversation_id AND d.fluctlight_actor_id=$1
		ORDER BY m.created_at DESC LIMIT 8`, fluctlightID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lines := []string{}
	for rows.Next() {
		var who, text string
		if err := rows.Scan(&who, &text); err != nil {
			return nil, err
		}
		lines = append([]string{who + ": " + truncateRunes(text, 200)}, lines...)
	}
	return lines, rows.Err()
}
