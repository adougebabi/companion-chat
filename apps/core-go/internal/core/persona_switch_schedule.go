package core

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Scheduled persona switches are clock rules, not semantic judgements. A
// switching rule declared with kind=persistent_deterministic and a schedule
// window {start,end} ("HH:MM", the character's timezone) is evaluated by Core
// at the start of a run; System One and the chat model never see it.
//
// The switch is edge-triggered: its operation ID names the rule and the start
// of the current window, so the durable Tool receipt makes it apply at most
// once per window. A later semantic switch inside the same window is therefore
// not pulled back on every turn. A precondition that fails before execution
// (cooldown, revision) writes no receipt, so the next run retries.

type personaSwitchWindow struct {
	startMinute int
	endMinute   int
}

func parsePersonaSwitchClock(value string) (int, bool) {
	hours, minutes, found := strings.Cut(strings.TrimSpace(value), ":")
	if !found {
		return 0, false
	}
	h, errH := strconv.Atoi(hours)
	m, errM := strconv.Atoi(minutes)
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 || len(minutes) != 2 {
		return 0, false
	}
	return h*60 + m, true
}

// parsePersonaSwitchSchedule reads rule.Raw["schedule"]. start == end is not a
// window (an always-on profile is the default profile, not a schedule).
func parsePersonaSwitchSchedule(raw map[string]any) (personaSwitchWindow, bool) {
	schedule := mapValue(raw["schedule"])
	start, okStart := parsePersonaSwitchClock(stringValue(schedule["start"]))
	end, okEnd := parsePersonaSwitchClock(stringValue(schedule["end"]))
	if !okStart || !okEnd || start == end {
		return personaSwitchWindow{}, false
	}
	return personaSwitchWindow{startMinute: start, endMinute: end}, true
}

// activeSince reports whether now (already in the character's location) lies
// inside the window and, if so, when the current occurrence started. Windows
// may wrap midnight (18:00-08:00).
func (w personaSwitchWindow) activeSince(now time.Time) (time.Time, bool) {
	minute := now.Hour()*60 + now.Minute()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	at := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), w.startMinute/60, w.startMinute%60, 0, 0, d.Location())
	}
	if w.startMinute < w.endMinute {
		if minute >= w.startMinute && minute < w.endMinute {
			return at(day), true
		}
		return time.Time{}, false
	}
	if minute >= w.startMinute {
		return at(day), true
	}
	if minute < w.endMinute {
		return at(day.AddDate(0, 0, -1)), true
	}
	return time.Time{}, false
}

// dueScheduledPersonaSwitch picks the highest-priority enabled deterministic
// rule whose window contains now and that would change the current profile.
func dueScheduledPersonaSwitch(rules []personaSwitchRule, current string, now time.Time) (personaSwitchRule, time.Time, bool) {
	type due struct {
		rule  personaSwitchRule
		since time.Time
	}
	candidates := []due{}
	for _, rule := range rules {
		if !rule.Enabled || rule.Kind != switchRulePersistentDeterministic || !strings.HasPrefix(rule.Source, "switching") {
			continue
		}
		if rule.TargetProfileID == "" || rule.TargetProfileID == current || (rule.SourceProfileID != "" && rule.SourceProfileID != current) {
			continue
		}
		window, ok := parsePersonaSwitchSchedule(rule.Raw)
		if !ok {
			continue
		}
		if since, active := window.activeSince(now); active {
			candidates = append(candidates, due{rule, since})
		}
	}
	if len(candidates) == 0 {
		return personaSwitchRule{}, time.Time{}, false
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].rule.Priority != candidates[j].rule.Priority {
			return candidates[i].rule.Priority > candidates[j].rule.Priority
		}
		return candidates[i].rule.RuleID < candidates[j].rule.RuleID
	})
	return candidates[0].rule, candidates[0].since, true
}

func scheduledPersonaSwitchOperationID(ruleID string, since time.Time) string {
	return "schedule_switch:" + ruleID + ":" + since.UTC().Format(time.RFC3339)
}

// applyScheduledPersonaSwitch runs before the first model call of a run that
// may switch personas. It reports true only when a new switch was committed,
// so the caller refreshes the assembled context. It never fails the run.
func (a *App) applyScheduledPersonaSwitch(ctx context.Context, request ADKCapabilityRequest, agentID FormalAgentID) bool {
	if a == nil || a.DB == nil || ctx.Err() != nil {
		return false
	}
	projection := request.Projection
	current := workingProfileForToolExecution(projection, nil)
	rules := normalizePersonaSwitchRules(corePersonaData(projection.CorePersona), projection.PersonalityRuntime, current).Rules
	hasSchedule := false
	for _, rule := range rules {
		if rule.Kind == switchRulePersistentDeterministic {
			hasSchedule = true
			break
		}
	}
	if !hasSchedule {
		return false
	}
	timezone, err := readLifeContextTimezoneWith(ctx, a.DB.Pool(), request.FluctlightID)
	if err != nil {
		return false
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return false
	}
	rule, since, due := dueScheduledPersonaSwitch(rules, current, a.now().In(location))
	if !due {
		return false
	}
	operationID := scheduledPersonaSwitchOperationID(rule.RuleID, since)
	diagnostic := func(status, code string) {
		a.recordDiagnosticEvent(ctx, "persona.schedule_switch", "info", request.FluctlightID, request.SourceFactID, operationID, map[string]any{"rule_id": rule.RuleID, "from_profile_id": current, "target_profile_id": rule.TargetProfileID, "window_start": since.Format(time.RFC3339), "status": status, "code": code})
	}
	decisionInput := map[string]any{"decision": "switch", "from_profile_id": current, "target_profile_id": rule.TargetProfileID, "trigger_id": rule.RuleID}
	plan, err := a.preparePersonalityDecision(ctx, request.FluctlightID, decisionInput)
	if err != nil || plan == nil {
		// Cooldown or a concurrent change: no receipt is written, retry next run.
		code := "prepare_failed"
		if err != nil {
			code = err.Error()
		}
		diagnostic("deferred", code)
		return false
	}
	commitCtx := context.WithValue(ctx, systemOnePersonaExpectedRevisionKey{}, plan.ExpectedRevision)
	receipt, err := a.ExecuteTool(commitCtx, ToolExecutionRequest{
		CapabilityName: personaSwitchCapabilityName, OperationID: operationID,
		AuthorizationActorID: request.AuthorizationActorID, SubjectActorID: request.SubjectActorID,
		FluctlightID: request.FluctlightID, ConversationID: request.ConversationID, EvidenceID: request.SourceFactID,
		Surface: request.Surface, AuthorizationPolicy: request.AuthorizationPolicy, AgentID: agentID, RunID: request.OperationID,
		Arguments: jsonBytes(map[string]any{"decision": "switch", "source_profile_id": current, "target_profile_id": rule.TargetProfileID, "trigger_id": rule.RuleID, "reason": "Scheduled switch window " + stringValue(mapValue(rule.Raw["schedule"])["start"]) + "-" + stringValue(mapValue(rule.Raw["schedule"])["end"])}),
	})
	if err != nil {
		diagnostic("failed", err.Error())
		return false
	}
	if receipt.Replayed {
		// Already applied in this window; a later switch stands.
		return false
	}
	if receipt.Result.Status != "completed" || stringValue(mapValue(receipt.Result.Output)["disposition"]) != "applied" {
		diagnostic("not_applied", receipt.Result.ErrorCode)
		return false
	}
	diagnostic("applied", "")
	return true
}
