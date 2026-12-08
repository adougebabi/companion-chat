package core

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRoutineWindowsDueAndNext(t *testing.T) {
	shanghai, _ := time.LoadLocation("Asia/Shanghai")
	morning := routineAction{Key: "selfie", Start: "07:00", End: "10:00", Days: "daily"}
	weekend := routineAction{Key: "weekend", Start: "14:00", End: "17:00", Days: "weekends"}
	routines := []routineAction{morning, weekend}
	monday := time.Date(2026, 12, 7, 8, 30, 0, 0, shanghai)
	if due := dueRoutines(routines, monday, nil); len(due) != 1 || due[0].Key != "selfie" {
		t.Fatalf("due on a Monday morning = %v", due)
	}
	if due := dueRoutines(routines, monday, map[string]bool{"selfie": true}); len(due) != 0 {
		t.Fatalf("a routine done today ran again: %v", due)
	}
	if next, ok := nextRoutineStart(routines, monday, nil); !ok || !next.Equal(monday.Add(15*time.Minute)) {
		t.Fatalf("open window not checked again soon: %v", next)
	}
	if next, ok := nextRoutineStart(routines, monday, map[string]bool{"selfie": true}); !ok || !next.Equal(time.Date(2026, 12, 8, 7, 0, 0, 0, shanghai)) {
		t.Fatalf("next window after today's run = %v", next)
	}
	friday := time.Date(2026, 12, 11, 20, 0, 0, 0, shanghai)
	if next, ok := nextRoutineStart([]routineAction{weekend}, friday, nil); !ok || !next.Equal(time.Date(2026, 12, 12, 14, 0, 0, 0, shanghai)) {
		t.Fatalf("weekend routine next = %v", next)
	}
	if got := routineActionsFrom(map[string]any{"routines": []any{map[string]any{"subject": "selfie", "channel": "moment", "start": "07:00", "end": "10:00", "days": "daily", "description": "每天早上发自拍到动态"}}}); len(got) != 1 || got[0].Key == "" || got[0].Kind != "share_photo" {
		t.Fatalf("routines = %#v", got)
	}
}

// Against PostgreSQL: "每天早上发一张自拍到动态" becomes a routine; in its
// window Core posts the Moment and binds the selfie to it, once per day; the
// WakeUp clock is brought forward to the next window.
func TestRoutineSelfieIsPostedOnceInItsWindow(t *testing.T) {
	extractions := 0
	sawTopic := false
	router := newFakeProviderRouter().
		on(routineActionsSchema, func(map[string]any) fakeProviderResult {
			extractions++
			return fakeProviderResult{Structured: map[string]any{"routines": []any{map[string]any{"subject": "selfie", "channel": "moment", "start": "07:00", "end": "10:00", "days": "daily", "description": "每天早上发一张自拍到动态"}}}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			if strings.Contains(jsonString(payload), "每天早上发一张自拍到动态") {
				sawTopic = true
			}
			return fakeProviderResult{Text: "早安，今天也元气满满～"}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "routine-selfie", router)
	pool := repo.Pool()
	if _, err := pool.Exec(ctx, `UPDATE public.fluctlights SET identity=jsonb_set(COALESCE(identity,'{}'::jsonb),'{timezone}','"Asia/Shanghai"'),life_profile=jsonb_set(COALESCE(life_profile,'{}'::jsonb),'{recurring_commitments}','["每天早上发一张自拍到动态"]') WHERE id=$1`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.fluctlight_visual_identities(id,fluctlight_id,status,identity_snapshot) VALUES('routine-identity',$1,'active','{"identity":{"name":"Fixture identity"}}')`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES('media.comfyui',$1) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, jsonString(map[string]any{"baseUrl": "http://comfy.invalid", "workflow": map[string]any{"prompt": "{{prompt}}"}})); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC) // 08:30 Asia/Shanghai
	app.Clock = func() time.Time { return now }

	due, location, err := app.dueRoutineActions(ctx, fid)
	if err != nil || len(due) != 1 {
		t.Fatalf("due routines = %v %v", due, err)
	}
	facts := app.runDueRoutines(ctx, due, location, fid, owner, conversation, "wake-routine-1")
	if len(facts) != 1 || facts[0]["status"] != "done" || facts[0]["moment_text"] != "早安，今天也元气满满～" {
		var detail []byte
		_ = pool.QueryRow(ctx, `SELECT detail FROM public.fluctlight_routine_runs WHERE fluctlight_id=$1`, fid).Scan(&detail)
		t.Fatalf("facts = %v\n%s", facts, detail)
	}
	var moments, bound int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.moments WHERE owner_fluctlight_id=$1),(SELECT count(*) FROM public.media_intents WHERE moment_id IN (SELECT id FROM public.moments WHERE owner_fluctlight_id=$1))`, fid).Scan(&moments, &bound); err != nil || moments != 1 || bound != 1 {
		t.Fatalf("moments=%d pictures bound=%d err=%v", moments, bound, err)
	}
	// Done for today: nothing is due, and the clock looks at tomorrow 07:00.
	if again, _, err := app.dueRoutineActions(ctx, fid); err != nil || len(again) != 0 || extractions != 1 {
		t.Fatalf("routine due again: %v %v extractions=%d", again, err, extractions)
	}
	var next time.Time
	if err := withTransaction(ctx, pool, func(tx pgx.Tx) error {
		var capErr error
		next, capErr = capWakeUpDueForRoutinesTx(ctx, tx, fid, now, now.Add(48*time.Hour))
		return capErr
	}); err != nil || !next.Equal(time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("next WakeUp = %v %v", next, err)
	}
	if facts := app.runDueRoutines(ctx, due, location, fid, owner, conversation, "wake-routine-2"); len(facts) != 0 {
		t.Fatalf("a second WakeUp posted again: %v", facts)
	}
	if !sawTopic {
		t.Fatal("the Moment Writer was not told the routine")
	}
}
