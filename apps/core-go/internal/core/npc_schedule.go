package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// An NPC's daily life is rule-based: a work profile (where and when it works,
// when it sleeps) derives the routine without any model call. World events
// change one local date at a time through day adjustments.

const (
	npcDefaultSleepStart = "23:00"
	npcDefaultSleepEnd   = "07:00"
)

func npcComplementDay(kind string) string {
	switch kind {
	case "weekday":
		return "weekend"
	case "weekend":
		return "weekday"
	}
	return ""
}

// normalizeNPCWorkProfile validates an Owner/backfill profile. An empty value
// clears the profile and keeps the hand-written routine authoritative.
func normalizeNPCWorkProfile(value any, home string) (map[string]any, error) {
	if value == nil {
		return map[string]any{}, nil
	}
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, invalid("workProfile must be an object")
	}
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	for key := range raw {
		switch key {
		case "work_place_id", "day", "start", "end", "sleep_start", "sleep_end", "activity", "inferred":
		default:
			return nil, invalid("unsupported workProfile field")
		}
	}
	profile := map[string]any{}
	place := strings.TrimSpace(stringValue(raw["work_place_id"]))
	if place == "" {
		return nil, invalid("workProfile requires a work place")
	}
	profile["work_place_id"] = place
	day := stringValue(raw["day"])
	if day == "" {
		day = "daily"
	}
	if day != "daily" && day != "weekday" && day != "weekend" {
		return nil, invalid("workProfile day is invalid")
	}
	profile["day"] = day
	start, okStart := parseNPCClock(stringValue(raw["start"]))
	end, okEnd := parseNPCClock(stringValue(raw["end"]))
	if !okStart || !okEnd || start >= end {
		return nil, invalid("workProfile hours must satisfy start < end within one day")
	}
	profile["start"], profile["end"] = stringValue(raw["start"]), stringValue(raw["end"])
	activity, err := boundedWorldText(raw, "activity", 128, false)
	if err != nil {
		return nil, err
	}
	if activity == "" {
		activity = "工作"
	}
	profile["activity"] = activity
	if raw["inferred"] == true {
		profile["inferred"] = true
	}
	sleepStart, sleepEnd := stringValue(raw["sleep_start"]), stringValue(raw["sleep_end"])
	if sleepStart == "" && sleepEnd == "" && home != "" {
		sleepStart, sleepEnd = npcDefaultSleepStart, npcDefaultSleepEnd
	}
	if sleepStart != "" || sleepEnd != "" {
		ss, ok1 := parseNPCClock(sleepStart)
		se, ok2 := parseNPCClock(sleepEnd)
		// Sleep crosses midnight and must enclose the working day.
		if !ok1 || !ok2 || !(ss > se && se <= start && end <= ss) {
			return nil, invalid("sleep hours must cross midnight and fall outside working hours")
		}
		profile["sleep_start"], profile["sleep_end"] = sleepStart, sleepEnd
	}
	return profile, nil
}

// npcRoutineFromProfile derives non-overlapping routine slots: work at the
// work place; with a home, waking hours at home and sleep at home. Without a
// home the NPC is simply not in a modelled place off work ("gone home").
func npcRoutineFromProfile(profile map[string]any, home string) []any {
	if len(profile) == 0 {
		return []any{}
	}
	day := stringValue(profile["day"])
	slot := func(kind, start, end, place, activity string) map[string]any {
		return map[string]any{"day": kind, "start": start, "end": end, "place_id": place, "activity": activity}
	}
	routine := []any{slot(day, stringValue(profile["start"]), stringValue(profile["end"]), stringValue(profile["work_place_id"]), stringValue(profile["activity"]))}
	sleepStart, sleepEnd := stringValue(profile["sleep_start"]), stringValue(profile["sleep_end"])
	if home == "" || sleepStart == "" {
		return routine
	}
	routine = append(routine, slot("daily", sleepStart, sleepEnd, home, "睡觉"))
	if sleepEnd != stringValue(profile["start"]) {
		routine = append(routine, slot(day, sleepEnd, stringValue(profile["start"]), home, "在家"))
	}
	if stringValue(profile["end"]) != sleepStart {
		routine = append(routine, slot(day, stringValue(profile["end"]), sleepStart, home, "下班回家"))
	}
	if other := npcComplementDay(day); other != "" {
		routine = append(routine, slot(other, sleepEnd, sleepStart, home, "休息日在家"))
	}
	return routine
}

// npcEffectiveRoutine applies the loaded adjustments for the current local
// date. Adjusted slots come first, so they win the first-match lookup.
func npcEffectiveRoutine(npc map[string]any) []any {
	routine := arrayValue(npc["routine"])
	adjustments := arrayValue(npc["day_adjustments"])
	if len(adjustments) == 0 {
		return routine
	}
	profile := mapValue(npc["work_profile"])
	work := stringValue(profile["work_place_id"])
	front := []any{}
	for _, raw := range adjustments {
		adj := mapValue(raw)
		switch adj["mode"] {
		case "work_hours":
			if work == "" {
				continue
			}
			activity := stringValue(adj["activity"])
			if activity == "" {
				activity = stringValue(profile["activity"])
			}
			front = append(front, map[string]any{"day": "daily", "start": adj["start_clock"], "end": adj["end_clock"], "place_id": work, "activity": activity})
			// The regular work slot no longer applies today.
			kept := []any{}
			for _, existing := range routine {
				s := mapValue(existing)
				if s["place_id"] == work && s["start"] == profile["start"] && s["end"] == profile["end"] {
					continue
				}
				kept = append(kept, existing)
			}
			routine = kept
		case "slot":
			front = append(front, map[string]any{"day": "daily", "start": adj["start_clock"], "end": adj["end_clock"], "place_id": adj["place_id"], "activity": adj["activity"]})
		}
	}
	return append(front, routine...)
}

func npcDayOff(npc map[string]any) map[string]any {
	for _, raw := range arrayValue(npc["day_adjustments"]) {
		if adj := mapValue(raw); adj["mode"] == "day_off" {
			return adj
		}
	}
	return nil
}

func npcLocalDate(at time.Time) string { return at.Format("2006-01-02") }

// attachNPCDayAdjustments loads today's adjustments (world-local date) onto
// the NPC map used by planning, so reads and the executor agree.
func attachNPCDayAdjustments(ctx context.Context, q lifeContextQuerier, npc map[string]any, local time.Time) error {
	items, err := readWorldObjects(ctx, q, `SELECT jsonb_build_object('id',id,'mode',mode,'start_clock',start_clock,'end_clock',end_clock,'place_id',place_id,'activity',activity,'note',note,'source_kind',source_kind,'source_ref',source_ref,'local_date',local_date) FROM public.world_npc_day_adjustments WHERE npc_id=$1 AND local_date=$2::date ORDER BY created_at,id`, stringValue(npc["id"]), npcLocalDate(local))
	if err != nil {
		return err
	}
	npc["day_adjustments"] = items
	return nil
}

// applyNPCScheduleEffectTx records one world-level adjustment for the event's
// world-local date. Several member runs of the same trigger share one id.
func (a *App) applyNPCScheduleEffectTx(ctx context.Context, tx pgx.Tx, world, sourceRef string, effect map[string]any, at time.Time) error {
	zone, err := readWorldTimezoneWith(ctx, tx, world)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return err
	}
	date := npcLocalDate(at.In(loc))
	npc := stringValue(effect["npc_id"])
	schedule := mapValue(effect["schedule"])
	mode := stringValue(schedule["mode"])
	id := "npc_adjust_" + stableDigest(fmt.Sprint(sourceRef, ":", npc, ":", date, ":", mode))
	tag, err := tx.Exec(ctx, `INSERT INTO public.world_npc_day_adjustments(id,world_id,npc_id,local_date,mode,start_clock,end_clock,place_id,activity,note,source_kind,source_ref) SELECT $1,$2,n.id,$4::date,$5,NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),$9,$10,'world_event',$11 FROM public.world_npcs n WHERE n.id=$3 AND n.world_id=$2 ON CONFLICT(id) DO NOTHING`,
		id, world, npc, date, mode, stringValue(schedule["start"]), stringValue(schedule["end"]), stringValue(schedule["place_id"]), stringValue(schedule["activity"]), stringValue(effect["value"]), sourceRef)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return invalidateNPCPresenceTx(ctx, tx, npc, at, "npc_day_adjusted")
}

func validateNPCScheduleEffect(e map[string]any) error {
	if e["scope"] != "world" || strings.TrimSpace(stringValue(e["npc_id"])) == "" {
		return invalid("npc_schedule requires world scope and an NPC")
	}
	s := mapValue(e["schedule"])
	if !eventKeys(s, "mode", "start", "end", "place_id", "activity") {
		return invalid("unknown npc_schedule field")
	}
	switch s["mode"] {
	case "day_off":
		if s["start"] != nil || s["end"] != nil || s["place_id"] != nil {
			return invalid("day_off takes no hours or place")
		}
	case "work_hours", "slot":
		start, ok1 := parseNPCClock(stringValue(s["start"]))
		end, ok2 := parseNPCClock(stringValue(s["end"]))
		if !ok1 || !ok2 || start >= end {
			return invalid("npc_schedule hours must satisfy start < end within one day")
		}
		if s["mode"] == "slot" && strings.TrimSpace(stringValue(s["place_id"])) == "" {
			return invalid("npc_schedule slot requires a place")
		}
		if s["mode"] == "work_hours" && s["place_id"] != nil {
			return invalid("work_hours keeps the NPC's work place")
		}
	default:
		return invalid("npc_schedule mode is invalid")
	}
	if activity, err := boundedWorldText(s, "activity", 128, false); err != nil || (s["mode"] == "slot" && activity == "") {
		return invalid("npc_schedule slot requires a bounded activity")
	}
	return nil
}

// inferSeedNPCWorkProfile picks the place where a default routine spends the
// most time and spans its first start to last end there.
func inferSeedNPCWorkProfile(routine []any) map[string]any {
	minutes := map[string]int{}
	first, last := map[string]int{}, map[string]int{}
	for _, raw := range routine {
		s := mapValue(raw)
		start, ok1 := parseNPCClock(stringValue(s["start"]))
		end, ok2 := parseNPCClock(stringValue(s["end"]))
		place := stringValue(s["place_id"])
		if !ok1 || !ok2 || end <= start || place == "" {
			continue
		}
		if _, seen := first[place]; !seen || start < first[place] {
			first[place] = start
		}
		if end > last[place] {
			last[place] = end
		}
		minutes[place] += end - start
	}
	best := ""
	for place, total := range minutes {
		if best == "" || total > minutes[best] || (total == minutes[best] && place < best) {
			best = place
		}
	}
	if best == "" {
		return nil
	}
	clock := func(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }
	return map[string]any{"work_place_id": best, "day": "daily", "start": clock(first[best]), "end": clock(last[best]), "activity": "工作", "inferred": true}
}

// ensureSeedNPCWorkProfilesTx gives untouched default NPCs a work profile and
// its derived routine. Owner-edited NPCs keep their own routine.
func (a *App) ensureSeedNPCWorkProfilesTx(ctx context.Context, tx pgx.Tx, world string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT id,routine,COALESCE(home_place_id,'') FROM public.world_npcs WHERE world_id=$1 AND background=$2 AND name=ANY($3) AND position_mode='routine' AND work_profile='{}'::jsonb AND routine<>'[]'::jsonb FOR UPDATE`, world, seedNPCBackground, seedNPCNames)
	if err != nil {
		return 0, err
	}
	type target struct {
		id, home string
		routine  []any
	}
	targets := []target{}
	for rows.Next() {
		var t target
		var raw []byte
		if err := rows.Scan(&t.id, &raw, &t.home); err != nil {
			rows.Close()
			return 0, err
		}
		t.routine = arrayValue(decodeJSONValue(raw))
		targets = append(targets, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	updated := 0
	for _, t := range targets {
		inferred := inferSeedNPCWorkProfile(t.routine)
		if inferred == nil {
			continue
		}
		profile, err := normalizeNPCWorkProfile(inferred, t.home)
		if err != nil {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE public.world_npcs SET work_profile=$2,routine=$3,revision=revision+1,updated_at=now() WHERE id=$1`, t.id, jsonBytes(profile), jsonBytes(npcRoutineFromProfile(profile, t.home))); err != nil {
			return updated, err
		}
		if err := invalidateNPCPresenceTx(ctx, tx, t.id, a.now().UTC(), "npc_definition_changed"); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}
