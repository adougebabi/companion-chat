package core

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// T-289 cadence: first wake 10 minutes after the last message, short-term
// wakes every 10 minutes or at a bounded character-given time, otherwise a
// 30-minute routine check.
func TestWakeUpCadencePlanDue(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		plan        wakeUpCadencePlan
		stored      time.Time
		wantDue     time.Time
		wantPhase   string
		wantPending time.Time
	}{
		{"undeclared_routine", wakeUpCadencePlan{}, time.Time{}, now.Add(30 * time.Minute), wakeUpPhaseRoutine, time.Time{}},
		{"none_routine", wakeUpCadencePlan{Need: wakeUpNextNeedNone}, time.Time{}, now.Add(30 * time.Minute), wakeUpPhaseRoutine, time.Time{}},
		{"every_10_minutes", wakeUpCadencePlan{Need: wakeUpNextNeedInterval}, time.Time{}, now.Add(10 * time.Minute), wakeUpPhaseShortTerm, time.Time{}},
		{"requested_before_routine", wakeUpCadencePlan{Need: wakeUpNextNeedAt, RequestedAt: now.Add(20 * time.Minute)}, time.Time{}, now.Add(20 * time.Minute), wakeUpPhaseRequested, now.Add(20 * time.Minute)},
		{"requested_after_routine_stays_pending", wakeUpCadencePlan{Need: wakeUpNextNeedAt, RequestedAt: now.Add(2 * time.Hour)}, time.Time{}, now.Add(30 * time.Minute), wakeUpPhaseRoutine, now.Add(2 * time.Hour)},
		{"undeclared_keeps_stored_request", wakeUpCadencePlan{}, now.Add(15 * time.Minute), now.Add(15 * time.Minute), wakeUpPhaseRequested, now.Add(15 * time.Minute)},
		{"none_clears_stored_request", wakeUpCadencePlan{Need: wakeUpNextNeedNone}, now.Add(15 * time.Minute), now.Add(30 * time.Minute), wakeUpPhaseRoutine, time.Time{}},
		{"past_stored_request_dropped", wakeUpCadencePlan{}, now.Add(-time.Minute), now.Add(30 * time.Minute), wakeUpPhaseRoutine, time.Time{}},
		{"life_boundary_first", wakeUpCadencePlan{Need: wakeUpNextNeedInterval, Boundary: now.Add(4 * time.Minute)}, time.Time{}, now.Add(4 * time.Minute), wakeUpPhaseBoundary, time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			due, phase, pending := tc.plan.due(now, tc.stored)
			if !due.Equal(tc.wantDue) || phase != tc.wantPhase || !pending.Equal(tc.wantPending) {
				t.Fatalf("due=%s phase=%s pending=%s; want %s %s %s", due, phase, pending, tc.wantDue, tc.wantPhase, tc.wantPending)
			}
		})
	}
}

func TestWakeUpCadencePlanFromAssessmentBoundsRequestedTime(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	at := func(d time.Duration) map[string]any {
		return map[string]any{"next_wake": map[string]any{"need": "at", "at": now.Add(d).In(time.FixedZone("CST", 8*3600)).Format(time.RFC3339), "reason": "等快递"}}
	}
	for _, tc := range []struct {
		name           string
		assessment     map[string]any
		wantNeed       string
		wantAt         time.Time
		wantAdjustment any
	}{
		{"undeclared", map[string]any{}, "", time.Time{}, nil},
		{"in_range", at(45 * time.Minute), wakeUpNextNeedAt, now.Add(45 * time.Minute), nil},
		{"too_soon", at(time.Minute), wakeUpNextNeedAt, now.Add(5 * time.Minute), "clamped_to_min"},
		{"past", at(-time.Hour), wakeUpNextNeedAt, now.Add(5 * time.Minute), "clamped_to_min"},
		{"too_late", at(48 * time.Hour), wakeUpNextNeedAt, now.Add(24 * time.Hour), "clamped_to_max"},
		{"invalid_time", map[string]any{"next_wake": map[string]any{"need": "at", "at": "明天下午"}}, wakeUpNextNeedInterval, time.Time{}, "invalid_time_used_interval"},
		{"unknown_need", map[string]any{"next_wake": map[string]any{"need": "hourly"}}, "", time.Time{}, "unknown_need_ignored"},
		{"interval", map[string]any{"next_wake": map[string]any{"need": "every_10_minutes"}}, wakeUpNextNeedInterval, time.Time{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, diagnostics := wakeUpCadencePlanFromAssessment(tc.assessment, now)
			if plan.Need != tc.wantNeed || !plan.RequestedAt.Equal(tc.wantAt) || diagnostics["adjustment"] != tc.wantAdjustment {
				t.Fatalf("plan=%#v diagnostics=%#v", plan, diagnostics)
			}
		})
	}
}

func TestWakeUpPlannedDueReadsRetiredCadenceRows(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	if due, ok := wakeUpPlannedDue(map[string]any{"idle_backoff_until": t0.Add(40 * time.Minute).Format(time.RFC3339Nano)}); !ok || !due.Equal(t0.Add(40*time.Minute)) {
		t.Fatalf("retired backoff due lost: %s %v", due, ok)
	}
	if due, ok := wakeUpPlannedDue(map[string]any{"idle_version": 1, "idle_since": t0.Format(time.RFC3339Nano), "idle_slot": 2}); !ok || !due.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("retired slot due lost: %s %v", due, ok)
	}
	if due, ok := wakeUpPlannedDue(map[string]any{wakeUpNextDuePayload: t0.Add(30 * time.Minute).Format(time.RFC3339Nano), "idle_backoff_until": t0.Format(time.RFC3339Nano)}); !ok || !due.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("current planned due not preferred: %s %v", due, ok)
	}
	if _, ok := wakeUpPlannedDue(map[string]any{}); ok {
		t.Fatal("empty payload reported a due")
	}
}

// End to end through ProcessWakeUp: each cycle's next_wake declaration moves
// the durable clock, and an activity retry of the same cycle keeps its due.
func TestWakeUpCadenceFollowsDeclarationsAndReplayKeepsDue(t *testing.T) {
	ctx, repo := isolatedCoreTestRepository(t)
	owner, self := "wake-cadence-owner", "wake-cadence-self"
	seedLifeContextFluctlight(t, ctx, repo, owner, self)
	seedCognitiveProviderRole(t, ctx, repo, "wake-cadence-provider")
	persistConversationReplyMode(t, ctx, repo, "legacy")
	now := time.Now().UTC().Truncate(time.Second)
	steps := []struct {
		nextWake   any
		delay      time.Duration
		phase      string
		adjustment any
	}{
		{map[string]any{"need": "none"}, 30 * time.Minute, wakeUpPhaseRoutine, nil},
		{map[string]any{"need": "every_10_minutes"}, 10 * time.Minute, wakeUpPhaseShortTerm, nil},
		{map[string]any{"need": "at", "at": "+20m"}, 20 * time.Minute, wakeUpPhaseRequested, nil},
		{map[string]any{"need": "at", "at": "+2m"}, 5 * time.Minute, wakeUpPhaseRequested, "clamped_to_min"},
		{nil, 30 * time.Minute, wakeUpPhaseRoutine, nil},
	}
	calls, current := 0, now
	router := newFakeProviderRouter().otherwise(func(map[string]any) fakeProviderResult {
		step := steps[calls]
		calls++
		final := map[string]any{"action_type": "no_op", "response_intent": "fixture", "influences": []any{}, "evidence_refs": []any{}}
		if declared, ok := step.nextWake.(map[string]any); ok {
			next := map[string]any{"need": declared["need"]}
			if offset, ok := declared["at"].(string); ok {
				d, _ := time.ParseDuration(offset[1:])
				next["at"] = current.Add(d).Format(time.RFC3339)
			}
			final["next_wake"] = next
		}
		return fakeProviderResult{Structured: final}
	})
	app := newTestApp(t, repo, router)
	app.Clock = fixedClock(now)
	life := currentLifeForTest(t, ctx, app, self, now)
	if _, err := app.AcceptSchedule(ctx, owner, self, fullDaySchedulePayloadForTest(now, "wake-cadence-schedule", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureDirectConversation(ctx, owner, self); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	for index, step := range steps {
		cycle := index + 1
		app.Clock = fixedClock(current)
		if _, err := repo.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='started',started_at=now(),payload=jsonb_set(payload,'{cycle}',to_jsonb($2::int)) WHERE intent_id=$1`, "wake_up_intent:"+self, cycle); err != nil {
			t.Fatal(err)
		}
		wakeCtx := WithWakeUpCycle(WithLifecycleIntentID(ctx, "wake_up_intent:"+self), cycle)
		result, err := app.ProcessWakeUp(wakeCtx, self, cycle)
		if err != nil || result["status"] != "no_op" {
			t.Fatalf("cycle %d result=%#v err=%v", cycle, result, err)
		}
		due, err := time.Parse(time.RFC3339Nano, stringValue(result["next_due_at"]))
		if err != nil || (due.Sub(current)-step.delay).Abs() > time.Second {
			t.Fatalf("cycle %d delay=%s want=%s err=%v", cycle, due.Sub(current), step.delay, err)
		}
		if diagnostics := mapValue(mapValue(result["result"])["next_wake"]); diagnostics["adjustment"] != step.adjustment {
			t.Fatalf("cycle %d diagnostics=%#v want adjustment %v", cycle, diagnostics, step.adjustment)
		}
		var raw []byte
		if err := repo.Pool().QueryRow(ctx, `SELECT payload FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+self).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if payload := decodeObject(raw); payload["idle_phase"] != step.phase || payload[wakeUpNextDuePayload] == nil || payload["idle_noop_streak"] != nil || payload["idle_backoff_until"] != nil {
			t.Fatalf("cycle %d clock payload=%s want phase %s", cycle, raw, step.phase)
		}
		if _, err := repo.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='started' WHERE intent_id=$1`, "wake_up_intent:"+self); err != nil {
			t.Fatal(err)
		}
		replayed, err := app.ProcessWakeUp(wakeCtx, self, cycle)
		if err != nil || replayed["next_due_at"] != result["next_due_at"] || calls != cycle {
			t.Fatalf("replay moved due or called Provider again: calls=%d result=%#v err=%v", calls, replayed, err)
		}
		current = due
	}
}

func TestWakeUpLostRedisHintKeepsDurableFutureDue(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	backgroundTriggerRedis(t, f)
	if _, err := f.app.EnsureWakeUpIntents(f.ctx); err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(30 * time.Minute)
	seedRoutineWakeUpForTest(t, f.ctx, f.repository, f.fluctlightID, due)
	if _, err := f.app.ScheduleWakeUpTriggers(f.ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var cycle int
	var saved time.Time
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT status,(payload->>'cycle')::int,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+f.fluctlightID).Scan(&status, &cycle, &saved); err != nil || status != "completed" || cycle != 0 || saved.Sub(due).Abs() > time.Millisecond {
		t.Fatalf("lost Redis key released future WakeUp: status=%s cycle=%d due=%s want=%s err=%v", status, cycle, saved, due, err)
	}
	ttl := f.app.Redis.PTTL(f.ctx, wakeUpTriggerPrefix+f.fluctlightID).Val()
	if ttl < 29*time.Minute || ttl > 30*time.Minute+time.Second {
		t.Fatalf("recovered hint did not mirror durable due: %s", ttl)
	}
}

// seedRoutineWakeUpForTest puts the clock in a routine wait with a pending
// character-requested time further out.
func seedRoutineWakeUpForTest(t *testing.T, ctx context.Context, repo *PostgresRepository, self string, due time.Time) {
	t.Helper()
	_, err := repo.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='completed',next_attempt_at=$2,payload=payload||jsonb_build_object('idle_phase','routine_30m','wake_next_due',$3::text,'wake_requested_at',$4::text) WHERE intent_id=$1`, "wake_up_intent:"+self, due, due.Format(time.RFC3339Nano), due.Add(2*time.Hour).Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
}

func TestWakeUpNewMessageRestartsFirstWakeAndManualTriggerRunsNow(t *testing.T) {
	ctx, repo, app, owner, self, conversation := durableReplyFixture(t, "cadence-reset")
	if _, err := app.EnsureWakeUpIntents(ctx); err != nil {
		t.Fatal(err)
	}
	seedRoutineWakeUpForTest(t, ctx, repo, self, time.Now().UTC().Add(30*time.Minute))
	accepted := time.Now().UTC()
	if _, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": self, "text": "新的消息", "turn_id": "cadence-reset-turn", "idempotency_key": "cadence-reset-message", "attachment_refs": []any{}}); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	var due time.Time
	if err := repo.Pool().QueryRow(ctx, `SELECT payload,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+self).Scan(&raw, &due); err != nil {
		t.Fatal(err)
	}
	p := decodeObject(raw)
	if p["idle_phase"] != wakeUpPhaseFirst || p[wakeUpRequestedAtPayload] != nil || due.Sub(accepted.Add(10*time.Minute)).Abs() > 5*time.Second {
		t.Fatalf("new message did not restart the 10-minute first wake: %s due=%s", raw, due)
	}
	seedRoutineWakeUpForTest(t, ctx, repo, self, time.Now().UTC().Add(30*time.Minute))
	if result, err := app.TriggerWakeUp(ctx, owner, self); err != nil || result["status"] != "queued" {
		t.Fatalf("manual trigger: %#v %v", result, err)
	}
	if err := repo.Pool().QueryRow(ctx, `SELECT next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+self).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if time.Until(due) > time.Second {
		t.Fatalf("manual trigger kept routine wait: due=%s", due)
	}
}

func TestWakeUpNewNativeFactPullsRoutineWaitButReplayPreserves(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	if _, err := f.app.EnsureWakeUpIntents(f.ctx); err != nil {
		t.Fatal(err)
	}
	routineDue := time.Now().UTC().Add(30 * time.Minute)
	seedRoutineWakeUpForTest(t, f.ctx, f.repository, f.fluctlightID, routineDue)
	enqueue := func() {
		t.Helper()
		if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
			_, err := f.app.enqueueNativeFactTx(f.ctx, tx, f.fluctlightID, f.conversationID, "cadence-source", "life.presence.updated", "cadence-native", map[string]any{})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	var raw []byte
	var due time.Time
	read := func() {
		t.Helper()
		if err := f.repository.Pool().QueryRow(f.ctx, `SELECT payload,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+f.fluctlightID).Scan(&raw, &due); err != nil {
			t.Fatal(err)
		}
	}
	enqueue()
	read()
	planned, ok := wakeUpPlannedDue(decodeObject(raw))
	if time.Until(due) > 10*time.Minute+time.Second || !ok || planned.Sub(due).Abs() > time.Millisecond {
		t.Fatalf("new fact did not pull the routine wait in: %s due=%s", raw, due)
	}
	seedRoutineWakeUpForTest(t, f.ctx, f.repository, f.fluctlightID, routineDue)
	enqueue()
	if err := f.app.scheduleWakeUpAfterCognition(f.ctx, f.fluctlightID); err != nil {
		t.Fatal(err)
	}
	read()
	if due.Sub(routineDue).Abs() > time.Millisecond {
		t.Fatalf("replayed fact moved the routine wait: %s due=%s want=%s", raw, due, routineDue)
	}
}

func TestWakeUpPendingGoalCapsDurableDue(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	if _, err := f.app.EnsureWakeUpIntents(f.ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	goalID := createDialogueGoalForClosure(t, f, []string{"actual evidence"})
	review := now.Add(6 * time.Minute)
	if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.fluctlight_goals SET execution_hint=$2 WHERE id=$1`, goalID, jsonBytes(map[string]any{"execution_handoff": map[string]any{"status": "pending", "attempts": 0, "not_before": now.Add(3 * time.Minute).Format(time.RFC3339Nano)}, "next_review_at": review.Format(time.RFC3339Nano)})); err != nil {
		t.Fatal(err)
	}
	if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
		due, err := updateWakeUpNextDueTx(f.ctx, tx, f.fluctlightID, 1, now, wakeUpCadencePlan{Need: wakeUpNextNeedNone})
		if err == nil && !due.Equal(review) {
			t.Fatalf("pending Goal waited for the routine check: due=%s want=%s", due, review)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWakeUpActivityBoundaryThenShortTermInterval(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	if _, err := f.app.EnsureWakeUpIntents(f.ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	boundary := now.Add(4 * time.Minute)
	plan := wakeUpCadencePlan{Need: wakeUpNextNeedNone, Boundary: wakeUpLifeBoundary(ContextProjection{ActiveActivities: []map[string]any{{"active_until": boundary.Format(time.RFC3339Nano)}}}, now)}
	if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
		due, err := updateWakeUpNextDueTx(f.ctx, tx, f.fluctlightID, 1, now, plan)
		if err == nil && !due.Equal(boundary) {
			t.Fatalf("activity boundary delayed: due=%s want=%s", due, boundary)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := withTransaction(f.ctx, f.repository.Pool(), func(tx pgx.Tx) error {
		due, err := updateWakeUpNextDueTx(f.ctx, tx, f.fluctlightID, 2, boundary, wakeUpCadencePlan{Need: wakeUpNextNeedInterval})
		if err == nil && !due.Equal(boundary.Add(10*time.Minute)) {
			t.Fatalf("short-term need did not wake in 10 minutes: %s", due)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWakeUpSupersededRecoveryKeepsFutureDue(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	if _, err := f.app.EnsureWakeUpIntents(f.ctx); err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(30 * time.Minute)
	for _, tc := range []struct{ name, seed string }{{"ensure", "current"}, {"audit", "current"}, {"ensure", "retired_backoff"}} {
		t.Run(tc.name+"_"+tc.seed, func(t *testing.T) {
			if tc.seed == "current" {
				seedRoutineWakeUpForTest(t, f.ctx, f.repository, f.fluctlightID, due)
			} else if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.platform_workflow_intents SET next_attempt_at=$2,payload=(payload-'wake_next_due')||jsonb_build_object('idle_noop_streak',3,'idle_backoff_until',$3::text) WHERE intent_id=$1`, "wake_up_intent:"+f.fluctlightID, due, due.Format(time.RFC3339Nano)); err != nil {
				t.Fatal(err)
			}
			if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.platform_workflow_intents SET status='superseded' WHERE intent_id=$1`, "wake_up_intent:"+f.fluctlightID); err != nil {
				t.Fatal(err)
			}
			var err error
			if tc.name == "ensure" {
				_, err = f.app.EnsureWakeUpIntents(f.ctx)
			} else {
				_, err = f.app.AuditWakeUpClocks(f.ctx, 10)
			}
			if err != nil {
				t.Fatal(err)
			}
			var status string
			var saved time.Time
			if err := f.repository.Pool().QueryRow(f.ctx, `SELECT status,next_attempt_at FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+f.fluctlightID).Scan(&status, &saved); err != nil || status != "completed" || saved.Sub(due).Abs() > time.Millisecond {
				t.Fatalf("recovery moved future due: status=%s due=%s want=%s err=%v", status, saved, due, err)
			}
		})
	}
}
