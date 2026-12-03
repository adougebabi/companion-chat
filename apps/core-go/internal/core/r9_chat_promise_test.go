package core

import (
	"strings"
	"testing"
	"time"
)

// Calling promise.propose in chat is the character's acceptance: the promise,
// its standing goal, commitment and intention exist in the same transaction,
// and the day schedule later gets the appointment at the agreed place.
func TestR9ChatPromiseIsAcceptedAndScheduledAtItsPlace(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	zone, err := readLifeContextTimezoneWith(f.ctx, f.repository.Pool(), f.fluctlightID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.life_worlds(id,owner_actor_id,timezone,name) VALUES('r9-world',$1,$2,'r9 world')`, f.ownerID, zone); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.fluctlight_world_bindings(fluctlight_id,world_id) VALUES($1,'r9-world') ON CONFLICT(fluctlight_id) DO UPDATE SET world_id=EXCLUDED.world_id`, f.fluctlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.world_places(id,world_id,name) VALUES('r9-square','r9-world','中央广场'),('r9-cafe','r9-world','街角咖啡馆')`); err != nil {
		t.Fatal(err)
	}
	title := "明天下午两点去广场会面，你记一下。"
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.conversation_messages(id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key) VALUES('r9-invite',$1,1,$2,'user',$3,'[]','r9-invite')`, f.conversationID, f.ownerID, title); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(zone)
	tomorrow := f.app.now().In(loc).AddDate(0, 0, 1)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 14, 0, 0, 0, loc)
	end := start.Add(time.Hour)
	args := map[string]any{"starts_at": start.Format(time.RFC3339Nano), "due_at": end.Format(time.RFC3339Nano), "activity": "在广场见面", "place": "广场", "reason": "答应了明天在广场见面"}
	request := f.request(chatPromiseCapabilityName, "r9-chat-proposal", args)
	request.Surface = CapabilitySurfaceConversation
	request.EvidenceID = "r9-invite"
	admitted, err := f.app.ExecuteTool(f.ctx, request)
	output := mapValue(admitted.Result.Output)
	if err != nil || admitted.Result.Status != "accepted" || output["accepted_by_character"] != true || output["promise_status"] != "accepted" || output["place"] != "中央广场" || output["place_matched"] != true {
		t.Fatal(admitted, err)
	}
	id := stringValue(output["promise_request_id"])
	p, err := f.app.OwnerPromise(f.ctx, f.ownerID, f.fluctlightID, id)
	if err != nil || p["title"] != title || p["lifecycle"] != "accepted" || p["intention_id"] == nil || p["commitment_id"] == nil || p["expected_result"] != "在广场见面" {
		t.Fatal("chat promise was not accepted", p, err)
	}
	var inbox, goalOutcome string
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT COALESCE(r.payload->>'source_fact_id',''),g.desired_outcome FROM public.owner_surface_records r JOIN public.owner_promise_links l ON l.request_id=r.id JOIN public.fluctlight_goals g ON g.id=l.goal_id WHERE r.id=$1`, id).Scan(&inbox, &goalOutcome); err != nil || inbox != "" || goalOutcome != chatPromiseGoalOutcome {
		t.Fatal("chat promise queued a second decision or used the wrong goal", inbox, goalOutcome, err)
	}
	repeat := f.request(chatPromiseCapabilityName, "r9-chat-proposal-again", args)
	repeat.Surface = CapabilitySurfaceConversation
	repeat.EvidenceID = request.EvidenceID
	again, err := f.app.ExecuteTool(f.ctx, repeat)
	if err != nil || mapValue(again.Result.Output)["promise_request_id"] != id {
		t.Fatal("duplicate proposal", again, err)
	}
	bad := request
	bad.OperationID = "r9-missing-message"
	bad.EvidenceID = "unrelated-message"
	notAdmitted, err := f.app.ExecuteTool(f.ctx, bad)
	if err != nil || notAdmitted.Result.Status != "handled" || mapValue(notAdmitted.Result.Output)["warning_code"] != "promise_source_required" {
		t.Fatal("unbound source accepted", notAdmitted, err)
	}

	// A second promise reuses the standing goal instead of adding goals.
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.conversation_messages(id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key) VALUES('r9-invite-2',$1,2,$2,'user','明晚七点一起喝咖啡','[]','r9-invite-2')`, f.conversationID, f.ownerID); err != nil {
		t.Fatal(err)
	}
	second := f.request(chatPromiseCapabilityName, "r9-chat-proposal-2", map[string]any{"starts_at": start.Add(5 * time.Hour).Format(time.RFC3339Nano), "due_at": start.Add(6 * time.Hour).Format(time.RFC3339Nano), "place": "火星", "reason": "答应了喝咖啡"})
	second.Surface = CapabilitySurfaceConversation
	second.EvidenceID = "r9-invite-2"
	secondResult, err := f.app.ExecuteTool(f.ctx, second)
	if err != nil || mapValue(secondResult.Result.Output)["place_matched"] != false {
		t.Fatal("unknown place must be kept as text only", secondResult, err)
	}
	var goals int
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT count(*) FROM public.fluctlight_goals WHERE fluctlight_id=$1 AND desired_outcome=$2`, f.fluctlightID, chatPromiseGoalOutcome).Scan(&goals); err != nil || goals != 1 {
		t.Fatal("standing promise goal duplicated", goals, err)
	}
	secondID := stringValue(mapValue(secondResult.Result.Output)["promise_request_id"])

	// The accepted promise reaches its day's schedule at the agreed place.
	day, _ := scheduleDay(start.In(loc).Format("2006-01-02"), zone)
	life := currentLifeForTest(t, f.ctx, f.app, f.fluctlightID, f.app.now())
	if _, err := f.app.AcceptSchedule(f.ctx, f.ownerID, f.fluctlightID, fullDaySchedulePayloadForTest(day.Add(12*time.Hour), "r9-baseline", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	item := func(from, to time.Time, activity string) map[string]any {
		return map[string]any{"start_at": from.Format(time.RFC3339), "end_at": to.Format(time.RFC3339), "activity": activity, "scene": "城里", "item_type": "planned", "status": "planned", "priority": 0.5, "flexibility": 0.5, "interruption_cost": 0.5}
	}
	slot := item(start, end, "随便写的")
	slot["planned_action_slot"] = true
	calls := 0
	f.app.Schedule.SetPlanner(fakeSchedulePlanner{calls: &calls, plan: map[string]any{"reschedule_policy": map[string]any{}, "items": []any{item(day, start, "日常生活"), slot, item(end, day.AddDate(0, 0, 1), "休息")}}})
	// One schedule request per day runs at a time; the later promise waits.
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 1 {
		t.Fatal("accepted promise never reached the calendar", count, err)
	}
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 0 {
		t.Fatal("calendar request duplicated", count, err)
	}
	var scheduleRequest string
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT id FROM public.owner_schedule_requests WHERE fluctlight_id=$1 AND payload->>'promise_id'=$2`, f.fluctlightID, id).Scan(&scheduleRequest); err != nil {
		t.Fatal(err)
	}
	scheduled, err := f.app.ProcessOwnerScheduleRequest(f.ctx, scheduleRequest)
	if err != nil || scheduled["disposition"] != "scheduled" {
		t.Fatal(scheduled, err)
	}
	var promiseID, placeID, activity string
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT promise_request_id,COALESCE(place_id,''),activity FROM public.life_schedule_items WHERE id=$1`, scheduled["schedule_item_id"]).Scan(&promiseID, &placeID, &activity); err != nil || promiseID != id || placeID != "r9-square" || activity != "在广场见面" {
		t.Fatal("calendar lost the promise, place or activity", promiseID, placeID, activity, err)
	}
	p, err = f.app.OwnerPromise(f.ctx, f.ownerID, f.fluctlightID, id)
	if err != nil || p["lifecycle"] != "accepted" || len(arrayValue(p["scheduled_items"])) != 1 {
		t.Fatal("scheduling fabricated fulfillment or lost the link", p, err)
	}

	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 1 {
		t.Fatal("the waiting promise was not requested after the day freed up", count, err)
	}
	// A failed attempt is retried after the cooldown, a bounded number of times.
	fail := func() {
		t.Helper()
		if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.owner_schedule_requests SET status='failed',updated_at=now()-interval '1 hour' WHERE fluctlight_id=$1 AND payload->>'promise_id'=$2 AND status IN ('queued','running')`, f.fluctlightID, secondID); err != nil {
			t.Fatal(err)
		}
	}
	for attempt := 1; attempt < chatPromiseScheduleAttempts; attempt++ {
		fail()
		if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 1 {
			t.Fatal("failed promise schedule was not retried", attempt, count, err)
		}
	}
	fail()
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 0 {
		t.Fatal("retries are not bounded", count, err)
	}
	// Moving the window starts a fresh round for the new time.
	if _, err := f.repository.Pool().Exec(f.ctx, `UPDATE public.owner_promise_links SET window_start=window_start+interval '1 hour',window_end=window_end+interval '1 hour' WHERE request_id=$1`, secondID); err != nil {
		t.Fatal(err)
	}
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 1 {
		t.Fatal("rescheduled promise was not placed again", count, err)
	}
	// Showing up at the agreed place inside the window fulfills the promise,
	// and the later deadline pass no longer reports it as missed.
	f.app.Clock = func() time.Time { return start.Add(10 * time.Minute) }
	if _, err := f.app.EnsureScheduledArrivals(f.ctx, 50); err != nil {
		t.Fatal(err)
	}
	p, err = f.app.OwnerPromise(f.ctx, f.ownerID, f.fluctlightID, id)
	if err != nil || p["lifecycle"] != "fulfilled" || len(arrayValue(p["evaluations"])) == 0 {
		t.Fatal("arrival at the promise place was not recorded as fulfillment", p["lifecycle"], p["evaluations"], err)
	}
	f.app.Clock = func() time.Time { return end.Add(time.Minute) }
	if _, err := f.app.RepairOwnerPromiseDeadlines(f.ctx, 50); err != nil {
		t.Fatal(err)
	}
	if p, err = f.app.OwnerPromise(f.ctx, f.ownerID, f.fluctlightID, id); err != nil || p["lifecycle"] != "fulfilled" {
		t.Fatal("deadline repair overrode the arrival fulfillment", p["lifecycle"], err)
	}
}

// A promise whose window already opened is scheduled from now, not skipped.
func TestR9ChatPromiseWithOpenWindowIsScheduledFromNow(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	zone, err := readLifeContextTimezoneWith(f.ctx, f.repository.Pool(), f.fluctlightID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(zone)
	local := f.app.now().In(loc)
	if local.Hour() >= 22 {
		t.Skip("the open window must end on the same local day")
	}
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.conversation_messages(id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key) VALUES('r9-open',$1,1,$2,'user','现在就来见我吧','[]','r9-open')`, f.conversationID, f.ownerID); err != nil {
		t.Fatal(err)
	}
	start := local.Add(-10 * time.Minute)
	end := time.Date(local.Year(), local.Month(), local.Day(), 23, 30, 0, 0, loc)
	request := f.request(chatPromiseCapabilityName, "r9-open-proposal", map[string]any{"starts_at": start.Format(time.RFC3339Nano), "due_at": end.Format(time.RFC3339Nano), "reason": "答应了现在见面"})
	request.Surface = CapabilitySurfaceConversation
	request.EvidenceID = "r9-open"
	admitted, err := f.app.ExecuteTool(f.ctx, request)
	if err != nil || admitted.Result.Status != "accepted" || !strings.Contains(stringValue(mapValue(admitted.Result.Output)["detail"]), "already started") {
		t.Fatal(admitted, err)
	}
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 1 {
		t.Fatal("an open promise window was never scheduled", count, err)
	}
	var requested time.Time
	if err := f.repository.Pool().QueryRow(f.ctx, `SELECT (payload->>'start_at')::timestamptz FROM public.owner_schedule_requests WHERE fluctlight_id=$1 AND payload->>'promise_id'=$2`, f.fluctlightID, mapValue(admitted.Result.Output)["promise_request_id"]).Scan(&requested); err != nil || !requested.After(f.app.now()) {
		t.Fatal("open window was not requested from now", requested, err)
	}
	if count, err := f.app.EnsureAcceptedChatPromiseSchedules(f.ctx, 50); err != nil || count != 0 {
		t.Fatal("open-window request duplicated", count, err)
	}
}

func TestChatTimeViewShowsYearWeekdayAndOffset(t *testing.T) {
	text := renderChatTimeView(map[string]any{"actor_self_local_time": "2026-12-06T14:05:00+08:00", "reference_timezone": "Asia/Shanghai"})
	if !strings.Contains(text, "2026年12月6日 周日 14:05（UTC+08:00）（Asia/Shanghai）") {
		t.Fatalf("time view lacks year/offset: %s", text)
	}
}
