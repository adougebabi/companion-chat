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
	// Only adjustments that change this NPC's plan are attached, so reads never
	// report a change (e.g. new working hours) that planning ignores.
	hasWork := stringValue(mapValue(npc["work_profile"])["work_place_id"]) != ""
	applied := []any{}
	for _, raw := range items {
		if npcScheduleApplies(stringValue(npc["position_mode"]), hasWork, stringValue(mapValue(raw)["mode"])) == nil {
			applied = append(applied, raw)
		}
	}
	npc["day_adjustments"] = applied
	return nil
}

// npcScheduleApplies reports whether a day adjustment of the given mode can
// change the plan of an NPC: only routine NPCs follow a daily plan, and new
// working hours need a work place from the work profile.
func npcScheduleApplies(positionMode string, hasWorkProfile bool, mode string) error {
	if positionMode != "routine" {
		return invalid("npc_schedule requires an NPC that follows a routine")
	}
	if mode == "work_hours" && !hasWorkProfile {
		return invalid("npc_schedule work_hours requires an NPC with a work profile")
	}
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

// npcWorkActivityWords mark a routine slot as work rather than leisure.
var npcWorkActivityWords = []string{"工作", "上班", "看店", "营业", "值班", "当班", "收银"}

func npcWorkActivity(activity string) bool {
	for _, word := range npcWorkActivityWords {
		if strings.Contains(activity, word) {
			return true
		}
	}
	return false
}

// npcWorkBreakMinutes is the longest stretch elsewhere (a meal) that still
// counts as a break inside one working block.
const npcWorkBreakMinutes = 90

// inferSeedNPCWorkProfile turns a default routine into a work profile only
// when it clearly is a work routine: the place where it spends the most time
// is only used for work activities, and the span from the first to the last
// work slot there is interrupted elsewhere by short breaks at most. Leisure
// routines (walks, reading, chatting) get no profile and stay as they are.
func inferSeedNPCWorkProfile(routine []any) map[string]any {
	minutes := map[string]int{}
	first, last := map[string]int{}, map[string]int{}
	type span struct {
		start, end int
		place      string
		activity   string
	}
	slots := []span{}
	for _, raw := range routine {
		s := mapValue(raw)
		start, ok1 := parseNPCClock(stringValue(s["start"]))
		end, ok2 := parseNPCClock(stringValue(s["end"]))
		place := stringValue(s["place_id"])
		if !ok1 || !ok2 || end <= start || place == "" || stringValue(s["day"]) != "daily" {
			return nil
		}
		slots = append(slots, span{start, end, place, stringValue(s["activity"])})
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
	for _, s := range slots {
		if s.place == best && !npcWorkActivity(s.activity) {
			return nil
		}
		if s.place != best && s.start < last[best] && first[best] < s.end && s.end-s.start > npcWorkBreakMinutes {
			return nil
		}
	}
	clock := func(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }
	return map[string]any{"work_place_id": best, "day": "daily", "start": clock(first[best]), "end": clock(last[best]), "activity": "工作", "inferred": true}
}

// ensureSeedNPCWorkProfilesTx gives untouched default NPCs a work profile and
// its derived routine. An NPC qualifies only while its routine still equals
// the shipped default routine and nobody has settled its work profile; every
// candidate is settled here, whether it got a profile or not, so the backfill
// never revisits it. Owner edits settle the NPC too (see updateWorldNPCTx), so
// an Owner-customised routine or a switched-off profile is never overwritten.
func (a *App) ensureSeedNPCWorkProfilesTx(ctx context.Context, tx pgx.Tx, world string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT id,name,routine,COALESCE(home_place_id,'') FROM public.world_npcs WHERE world_id=$1 AND `+seedNPCWorkProfileCandidate+` FOR UPDATE`, world, seedNPCBackground, seedNPCNames)
	if err != nil {
		return 0, err
	}
	type target struct {
		id, name, home string
		routine        []any
	}
	targets := []target{}
	for rows.Next() {
		var t target
		var raw []byte
		if err := rows.Scan(&t.id, &t.name, &raw, &t.home); err != nil {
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
		profile := seedNPCWorkProfile(t.name, t.routine, t.home)
		if profile == nil {
			// Not a shipped work routine: keep the routine, never look again.
			if _, err := tx.Exec(ctx, `UPDATE public.world_npcs SET work_profile_settled=true WHERE id=$1`, t.id); err != nil {
				return updated, err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE public.world_npcs SET work_profile=$2,routine=$3,work_profile_settled=true,revision=revision+1,updated_at=now() WHERE id=$1`, t.id, jsonBytes(profile), jsonBytes(npcRoutineFromProfile(profile, t.home))); err != nil {
			return updated, err
		}
		if err := invalidateNPCPresenceTx(ctx, tx, t.id, a.now().UTC(), "npc_definition_changed"); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// seedNPCWorkProfileCandidate selects the rows ensureSeedNPCWorkProfilesTx
// processes ($2 seed background, $3 seed names). EnsureWorldDefaults uses the
// same predicate, so every selected world makes progress.
const seedNPCWorkProfileCandidate = `background=$2 AND name=ANY($3) AND position_mode='routine' AND work_profile='{}'::jsonb AND NOT work_profile_settled AND routine<>'[]'::jsonb`

// seedNPCWorkProfile returns the normalized profile for a seed NPC whose
// routine is still exactly its shipped default and clearly a work routine.
func seedNPCWorkProfile(name string, routine []any, home string) map[string]any {
	index := -1
	for i, seed := range seedNPCNames {
		if seed == name {
			index = i
		}
	}
	if index < 0 || !isDefaultNPCRoutine(routine, index) {
		return nil
	}
	inferred := inferSeedNPCWorkProfile(routine)
	if inferred == nil {
		return nil
	}
	profile, err := normalizeNPCWorkProfile(inferred, home)
	if err != nil {
		return nil
	}
	return profile
}
