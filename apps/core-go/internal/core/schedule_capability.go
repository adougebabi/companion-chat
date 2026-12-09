package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func scheduleReplanCapabilityDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name:            "schedule.replan",
		Version:         "v1",
		Type:            CapabilityTypeAction,
		Description:     "Replan the current and future intervals of the local-day schedule.",
		Surfaces:        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceAutonomy, CapabilitySurfaceNativeCognition},
		FailurePolicy:   FailurePolicyRequiredForVisibleClaim,
		RequiredContext: []ContextSlot{SlotSchedule, SlotCurrentLife, SlotAgency},
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required":   []any{"intent"},
			"properties": map[string]any{"intent": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000}},
		},
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"schedule_id", "revision", "status"},
			"properties": map[string]any{
				"schedule_id":      map[string]any{"type": "string"},
				"revision":         map[string]any{"type": "integer"},
				"status":           map[string]any{"type": "string"},
				"completed_before": map[string]any{"type": "string"},
				"previous_version": map[string]any{"type": "string"},
			},
		},
		SideEffectClass: "native_projection", SuccessBoundary: "schedule_version_committed", ConcurrencyClass: "exclusive", SupportsCancel: false, SupportsRetry: true,
		ModelResultOmitFields: []string{"schedule_id", "revision", "previous_version"},
	}
}

type SchedulePlanInput struct {
	FluctlightID  string
	WorldPlaces   *scheduleWorldPlaceContext
	Identity      map[string]any
	OwnerRequest  map[string]any
	Intent        string
	PlannedAction map[string]any
	TargetEdit    map[string]any
	Schedule      map[string]any
	CurrentLife   map[string]any
	Agency        map[string]any
	SourceFactID  string
	Timezone      string
	// FollowThrough lists ordinary intentions Core asks the planner to place
	// as plain items today (T-419), each with its follow_through_ref.
	FollowThrough []map[string]any
}

type SchedulePlanner interface {
	Plan(context.Context, SchedulePlanInput) (map[string]any, error)
}

// providerSchedulePlanner is capability-local. Its strict planner schema is
// never included in a Main LLM catalog; the call happens before the schedule
// mutation transaction and returns a complete replacement DTO only.
type providerSchedulePlanner struct {
	provider *ProviderClient
	runner   interface {
		RunScheduleReplanTask(context.Context, SchedulePlanInput) (map[string]any, error)
	}
}

func (planner providerSchedulePlanner) Plan(ctx context.Context, input SchedulePlanInput) (map[string]any, error) {
	if placement := followThroughPlacementFromContext(ctx); len(placement) > 0 && len(input.FollowThrough) == 0 {
		input.FollowThrough = placement
	}
	var planned map[string]any
	var err error
	if planner.runner != nil {
		planned, err = planner.runner.RunScheduleReplanTask(ctx, input)
	} else if planner.provider == nil {
		return nil, errors.New("schedule_replan_planner_failed: provider unavailable")
	} else {
		instruction := scheduleReplanPlannerInstruction(input)
		messages := []map[string]any{
			{"role": "system", "content": instruction},
			{"role": "user", "content": jsonString(scheduleReplanModelInput(input))},
		}
		planned, err = planner.provider.StructuredWithSchema(WithProviderScenario(ctx, "schedule_replan_planner"), "cognitive_assessment", messages, "schedule_replan_plan", schedulePlannerOutputSchemaForInput(input), false)
	}
	if err != nil {
		return planned, err
	}
	adoptCompletedScheduleHistory(input, planned)
	return planned, nil
}

func compactSchedulePlannerAgency(agency map[string]any) map[string]any {
	result := map[string]any{}
	toRows := func(value any) []map[string]any {
		rows := make([]map[string]any, 0)
		for _, raw := range arrayValue(value) {
			if row := mapValue(raw); len(row) > 0 {
				rows = append(rows, row)
			}
		}
		return rows
	}
	goals := make([]map[string]any, 0)
	for _, source := range toRows(agency["goals"]) {
		goal := compactStateMap(source, []string{"scope", "success_criteria", "motivation", "status", "importance", "urgency", "progress", "deadline"})
		goal["desired_outcome"] = firstString(stringValue(source["desired_outcome"]), stringValue(source["description"]))
		goals = append(goals, goal)
	}
	if len(goals) > 0 {
		result["goals"] = goals
	}
	intentions := make([]map[string]any, 0)
	for _, source := range toRows(agency["intentions"]) {
		intention := compactStateMap(source, []string{"expected_outcome", "status", "confidence", "preferred_time", "expiration", "capability_constraints"})
		intention["action_intent"] = firstString(stringValue(source["action_intent"]), stringValue(source["action"]))
		intentions = append(intentions, intention)
	}
	if len(intentions) > 0 {
		result["intentions"] = intentions
	}
	return result
}

func scheduleReplanModelInput(input SchedulePlanInput) map[string]any {
	schedule := compactStateMap(input.Schedule, []string{"local_date", "timezone", "completed_before", "reschedule_policy"})
	// Times are shown in the character's zone with their offset: shown in UTC,
	// the planner rewrote "09:00Z" as "09:00+08:00". Finished items are not
	// shown at all; Core keeps them (adoptCompletedScheduleHistory).
	zone, zoneErr := time.LoadLocation(canonicalTimezone(firstString(stringValue(input.Schedule["timezone"]), input.Timezone)))
	if zoneErr != nil {
		zone = nil
	}
	localTime := func(value any) any {
		parsed, err := parseScheduleTime(stringValue(value))
		if err != nil || zone == nil {
			return value
		}
		return formatLocalInstant(parsed, zone)
	}
	boundary, boundaryErr := time.Parse(time.RFC3339Nano, stringValue(input.Schedule["completed_before"]))
	hideFinished := boundaryErr == nil && intValue(input.Schedule["revision"]) > 0
	if _, present := schedule["completed_before"]; present {
		schedule["completed_before"] = localTime(schedule["completed_before"])
	}
	items := make([]map[string]any, 0)
	for _, raw := range arrayValue(input.Schedule["items"]) {
		if end, err := parseScheduleTime(stringValue(mapValue(raw)["end_at"])); hideFinished && err == nil && !end.After(boundary) {
			continue
		}
		fields := []string{"start_at", "end_at", "activity", "scene", "location", "place_id", "item_type", "status", "action_status", "priority", "flexibility", "interruption_cost", "intention_id", "promise_request_id", "promise_schedule_valid", "promise_state"}
		if len(input.TargetEdit) > 0 {
			fields = append(fields, "id")
		}
		item := compactStateMap(raw, fields)
		for _, key := range []string{"start_at", "end_at"} {
			if _, present := item[key]; present {
				item[key] = localTime(item[key])
			}
		}
		if len(item) > 0 {
			items = append(items, item)
		}
	}
	schedule["items"] = items
	result := map[string]any{
		"intent":         input.Intent,
		"planned_action": copyPromptFields(input.PlannedAction, "goal", "action", "expected_outcome", "kind", "duration_minutes", "preferred_start_at", "action_plan"),
		"schedule":       schedule,
		"current_life":   compactMediaLifeContext(input.CurrentLife),
		"agency":         compactSchedulePlannerAgency(input.Agency),
		"timezone":       input.Timezone,
		"world_places":   input.WorldPlaces.modelView(),
		"identity":       scheduleIdentityPromptView(input.Identity),
	}
	if len(input.TargetEdit) > 0 {
		result["target_edit"] = input.TargetEdit
	}
	if len(input.OwnerRequest) > 0 {
		result["owner_request"] = input.OwnerRequest
	}
	if len(input.FollowThrough) > 0 {
		result["follow_through"] = input.FollowThrough
	}
	return result
}

func schedulePlannerOutputSchema() map[string]any {
	item := objectSchema(map[string]any{
		"start_at": stringSchema(), "end_at": stringSchema(), "activity": stringSchema(), "scene": stringSchema(), "location": stringSchema(), "place_id": stringSchema(), "place_ref": stringSchema(),
		"location_kind": enumStringSchema("place", "transit", "unknown"),
		"item_type":     stringSchema(), "status": stringSchema(), "priority": unitNumberSchema(), "flexibility": unitNumberSchema(), "interruption_cost": unitNumberSchema(),
		"intention_id":        stringSchema(),
		"promise_request_id":  stringSchema(),
		"source_item_id":      stringSchema(),
		"planned_action_slot": map[string]any{"type": "boolean"},
		"follow_through_ref":  stringSchema(),
	}, []string{"start_at", "end_at", "activity", "scene", "item_type", "status", "priority", "flexibility", "interruption_cost"}, false)
	return objectSchema(map[string]any{
		"items": arraySchema(item), "reschedule_policy": openObjectSchema(), "new_places": scheduleNewPlacesSchema(),
	}, []string{"items", "reschedule_policy"}, false)
}

// The model may carry an existing executable link forward, but the Core
// creates new intention IDs only after the plan is accepted. Restrict the
// planner's choices to links visible in the frozen current schedule.
func schedulePlannerOutputSchemaForInput(input SchedulePlanInput) map[string]any {
	schema := schedulePlannerOutputSchema()
	item := mapValue(mapValue(schema["properties"])["items"])
	itemProperties := mapValue(mapValue(item["items"])["properties"])
	links := []any{""}
	promises := []any{""}
	selections := []any{""}
	followThrough := []any{""}
	for _, entry := range input.FollowThrough {
		if ref := strings.TrimSpace(stringValue(entry["follow_through_ref"])); ref != "" {
			followThrough = append(followThrough, ref)
		}
	}
	for _, raw := range arrayValue(input.Schedule["items"]) {
		current := mapValue(raw)
		if ref := strings.TrimSpace(stringValue(current["follow_through_ref"])); ref != "" {
			followThrough = append(followThrough, ref)
		}
		if id := stringValue(current["promise_request_id"]); id != "" {
			promises = append(promises, id)
		}
		if id := strings.TrimSpace(stringValue(current["intention_id"])); id != "" {
			links = append(links, id)
		}
		if len(input.TargetEdit) > 0 {
			if id := strings.TrimSpace(stringValue(current["id"])); id != "" {
				selections = append(selections, id)
			}
		}
	}
	itemProperties["promise_request_id"] = map[string]any{"type": "string", "enum": promises}
	itemProperties["intention_id"] = map[string]any{"type": "string", "enum": links}
	itemProperties["follow_through_ref"] = map[string]any{"type": "string", "enum": followThrough}
	if len(input.TargetEdit) > 0 {
		itemProperties["source_item_id"] = map[string]any{"type": "string", "enum": selections}
	}
	return schema
}

func scheduleReplanPlannerInstruction(input SchedulePlanInput) string {
	instruction := "schedule.items lists only what is not finished yet. Return the items from schedule.completed_before to the end of the local day, and reschedule_policy; Core keeps everything before completed_before unchanged and ends the item running at that instant there, so to keep doing it, return its remainder starting at completed_before. Items must follow each other without gaps or overlaps. Write times in the supplied timezone with its offset, as the input shows them; Core binds schedule identity and revisions. If an existing future item has intention_id, preserve that exact intention_id on one corresponding item in the replacement; do not invent or drop executable intention links."
	if intValue(input.Schedule["revision"]) == 0 {
		instruction = "Return a complete current-local-day Schedule covering midnight to next midnight, with explicit free time. No accepted schedule exists yet."
	}
	if len(input.PlannedAction) > 0 && input.PlannedAction["start_now"] == true {
		instruction += " The character is going now: put the planned_action into exactly one item that starts exactly at planned_action.preferred_start_at (the start of this minute) and lasts at least planned_action.duration_minutes; end the current item at that instant. Mark that item planned_action_slot=true; all other items must omit it. Keep completed intervals unchanged."
	} else if len(input.PlannedAction) > 0 {
		instruction += " Place the planned_action into exactly one future item of the current local day. Mark that item planned_action_slot=true; all other items must omit it. The chosen item must last at least planned_action.duration_minutes. This is an appointment plan, not an activity already started or completed. Keep completed intervals unchanged."
	}
	instruction += " If an existing future item has follow_through_ref, keep that exact follow_through_ref on one corresponding item."
	if len(input.FollowThrough) > 0 {
		instruction += " follow_through lists things the character decided to do: put each into exactly one item of the current local day with its follow_through_ref — starting now when when=now, otherwise at a fitting later time today — lasting as long as it reasonably takes, with a short activity in her words. Other items stay as they are."
	}
	if len(input.TargetEdit) > 0 {
		instruction += " Apply target_edit to exactly the selected existing item. For move or revise, include source_item_id equal to target_edit.item_id on exactly one resulting item and satisfy every requested field. For cancel, omit that source_item_id and its intention_id, replacing its time with a sensible explicit activity. Preserve all other executable links. Do not copy or invent source_item_id for other items."
	}
	if input.OwnerRequest["purpose"] == "accepted_promise_appointment" {
		instruction = strings.ReplaceAll(instruction, "current local day", "supplied target local day")
		instruction += " This promise is already accepted and bound to actual execution objects. Use the supplied target local date, including a future date. Keep the exact Owner-requested interval and original promise meaning. Do not claim execution or fulfillment, invent an executable action link, or move any existing promise appointment."
	} else if len(input.OwnerRequest) > 0 {
		instruction += " The character has chosen to assess this Owner request with this Tool. Preserve its exact requested interval and semantic fields including explicit place_id; Core verifies it before commit. Acceptance is not completion. Never infer a place_id from a location name."
	}
	instruction += " Preserve every existing promise_request_id on its unchanged appointment interval. Never invent or drop promise references; these are accepted appointments, not executable action plans."
	instruction += " Retain explicit stable place_id on unchanged intervals. Location text alone does not identify a place; omit place_id when unknown."
	return instruction + "\n\n" + scheduleWorldPlaceInstruction
}

func scheduleReplanCompletedBefore(schedule map[string]any) string {
	if boundary := strings.TrimSpace(stringValue(schedule["completed_before"])); boundary != "" {
		return boundary
	}
	if intValue(schedule["revision"]) != 0 {
		return ""
	}
	location, err := time.LoadLocation(stringValue(schedule["timezone"]))
	if err != nil {
		return ""
	}
	day, err := time.ParseInLocation("2006-01-02", stringValue(schedule["local_date"]), location)
	if err != nil {
		return ""
	}
	return formatInstant(day)
}

func (a *App) applyScheduleReplanCapability(ctx context.Context, invocation CapabilityInvocation) (CapabilityResult, error) {
	return failedCapabilityResult(invocation, "caller_transaction_required", false), newCapabilityError("caller_transaction_required", false, ErrConflict)
}

func (a *App) applyScheduleReplanCapabilityTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	return a.applyScheduleReplanCapabilityWithTx(ctx, tx, invocation, resolved)
}

func (a *App) applyScheduleReplanCapabilityWithTx(ctx context.Context, callerTx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	fluctlightID, conversationID, sourceFactID := invocation.Metadata.FluctlightID, invocation.Metadata.ConversationID, invocation.SourceFactID
	rawPlan, found, err := capabilityPreparedData(invocation, "schedule_plan")
	if err != nil {
		return failedCapabilityResultDetail(invocation, "schedule_replan_arguments_invalid", false, err.Error()), err
	}
	args := mapValue(rawPlan)
	if !found || len(args) == 0 {
		return failedCapabilityResultDetail(invocation, "schedule_replan_planner_failed", true, "prepared schedule plan is required"), errors.New("schedule replan planner output is required")
	}
	if callerTx == nil {
		return failedCapabilityResult(invocation, "caller_transaction_required", false), newCapabilityError("caller_transaction_required", false, ErrConflict)
	}
	var providerArguments map[string]any
	if err := jsonUnmarshal(invocation.Arguments, &providerArguments); err != nil {
		return failedCapabilityResult(invocation, "schedule_replan_arguments_invalid", false), err
	}
	if err := validatePreparedSchedulePlan(args, providerArguments, resolved); err != nil {
		return failedCapabilityResult(invocation, "schedule_prepared_context_mismatch", false), newCapabilityError("schedule_prepared_context_mismatch", false, err)
	}
	frozenLifeContextRevision := stringValue(resolved.Life.Data["context_revision"])
	if _, err := a.requireLifeContextRevisionTx(ctx, callerTx, fluctlightID, frozenLifeContextRevision, a.now().UTC()); err != nil {
		if errors.Is(err, ErrLifeContextStale) {
			return failedCapabilityResult(invocation, "schedule_replan_context_stale", false), newCapabilityError("schedule_replan_context_stale", false, err)
		}
		return failedCapabilityResult(invocation, "schedule_replan_schedule_read_failed", true), err
	}
	items := arrayValue(args["items"])
	if len(items) == 0 {
		return failedCapabilityResultDetail(invocation, "schedule_replan_planner_failed", true, "planner output items are required"), errors.New("schedule replan planner output is required")
	}
	if err := validateScheduleReplanItems(items); err != nil {
		return failedCapabilityResultDetail(invocation, "schedule_plan_invalid", false, err.Error()), newCapabilityError("schedule_plan_invalid", false, err)
	}
	current, err := a.currentAcceptedScheduleTx(ctx, callerTx, fluctlightID)
	if err != nil {
		code := "schedule_replan_schedule_missing"
		if !errors.Is(err, pgx.ErrNoRows) {
			code = "schedule_replan_schedule_read_failed"
		}
		return failedCapabilityResultDetail(invocation, code, errors.Is(err, pgx.ErrNoRows) == false, err.Error()), err
	}
	ownerID := stringValue(current["owner_actor_id"])
	if ownerID == "" {
		return failedCapabilityResultDetail(invocation, "schedule_replan_owner_missing", false, "schedule owner is missing"), errors.New("schedule owner is missing")
	}
	payload := map[string]any{}
	for key, value := range args {
		payload[key] = value
	}
	if strings.TrimSpace(stringValue(payload["local_date"])) == "" || stringValue(payload["local_date"]) != stringValue(current["local_date"]) {
		return failedCapabilityResultDetail(invocation, "schedule_replan_local_date_invalid", false, "local_date must match the current local schedule date"), ErrLifeContextStale
	}
	if timezone := canonicalTimezone(stringValue(payload["timezone"])); timezone == "" || timezone != canonicalTimezone(stringValue(current["timezone"])) {
		return failedCapabilityResultDetail(invocation, "schedule_replan_timezone_invalid", false, "timezone must match the current schedule timezone"), ErrLifeContextStale
	} else {
		payload["timezone"] = timezone
	}
	if _, ok := payload["expected_revision"]; !ok || intValue(payload["expected_revision"]) <= 0 || intValue(payload["expected_revision"]) != intValue(current["revision"]) {
		return failedCapabilityResultDetail(invocation, "schedule_replan_revision_invalid", true, "expected_revision must match the current accepted schedule"), ErrConflict
	}
	if strings.TrimSpace(stringValue(payload["completed_before"])) == "" {
		return failedCapabilityResultDetail(invocation, "schedule_replan_completed_before_required", false, "completed_before is required"), ErrInvalidArguments
	}
	if len(arrayValue(payload["evidence_refs"])) == 0 {
		return failedCapabilityResultDetail(invocation, "schedule_replan_evidence_required", false, "evidence_refs is required"), ErrLifeContextStale
	}
	if sourceFactID != "" && !containsStringValue(arrayValue(payload["evidence_refs"]), sourceFactID) {
		payload["evidence_refs"] = append(arrayValue(payload["evidence_refs"]), sourceFactID)
	}
	if policy, ok := payload["reschedule_policy"].(map[string]any); !ok || policy == nil {
		return failedCapabilityResultDetail(invocation, "schedule_replan_planner_failed", true, "reschedule_policy is required"), ErrInvalidArguments
	}
	payload["generated_from"] = "model_replan"
	payload["source_fact_id"] = sourceFactID
	payload["conversation_id"] = conversationID
	payload["trigger"] = "capability:" + invocation.CapabilityName

	goNow := payload["go_now"] == true
	delete(payload, "go_now")
	var result map[string]any
	result, err = a.replanScheduleTx(ctx, callerTx, ownerID, fluctlightID, payload)
	if err != nil {
		return failedCapabilityResultDetail(invocation, "schedule_replan_failed", errors.Is(err, ErrConflict), err.Error()), err
	}
	if goNow && callerTx != nil {
		// Going now moves the character at once, as an edit of the current
		// item does; the worker would otherwise arrive on its next round.
		if err := a.alignCurrentSceneWithScheduleTx(ctx, callerTx, invocation); err != nil {
			return failedCapabilityResultDetail(invocation, "schedule_go_now_arrival_failed", true, err.Error()), err
		}
	}
	output := map[string]any{
		"schedule_id":      result["id"],
		"revision":         result["revision"],
		"status":           result["status"],
		"completed_before": payload["completed_before"],
	}
	if previous := stringValue(current["id"]); previous != "" {
		output["previous_version"] = previous
	}
	return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed", Output: output, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "schedule:" + stringValue(result["id"])}, nil
}

// validateScheduleReplanItems is intentionally stricter than the generic tool
// envelope. The provider-facing Definition documents required item fields, but
// the common ToolCall validator only checks that the arguments are JSON. A
// replan must never silently turn a missing semantic field into AcceptSchedule's
// legacy default, otherwise the model could appear to have changed the plan
// while the persisted schedule loses its status/priority semantics.
func validateScheduleReplanItems(items []any) error {
	if len(items) == 0 || len(items) > 64 {
		return errors.New("schedule replan items must contain between 1 and 64 items")
	}
	for index, raw := range items {
		item := mapValue(raw)
		if len(item) == 0 {
			return fmt.Errorf("schedule replan item %d must be an object", index)
		}
		for _, field := range []string{"start_at", "end_at", "activity", "scene", "item_type", "status"} {
			if strings.TrimSpace(stringValue(item[field])) == "" {
				return fmt.Errorf("schedule replan item %d field %q is required", index, field)
			}
		}
		if location, exists := item["location"]; exists && len([]rune(strings.TrimSpace(stringValue(location)))) > 512 {
			return fmt.Errorf("schedule replan item %d field %q is too long", index, "location")
		}
		for _, field := range []string{"priority", "flexibility", "interruption_cost"} {
			rawValue, ok := item[field]
			if !ok || rawValue == nil {
				return fmt.Errorf("schedule replan item %d field %q is required", index, field)
			}
			value, ok := numberFloat(normalizeScheduleScalar(rawValue))
			if !ok || value < 0 || value > 1 {
				return fmt.Errorf("schedule replan item %d field %q must be a number between 0 and 1", index, field)
			}
		}
	}
	return nil
}

type scheduleQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (a *App) currentAcceptedSchedule(ctx context.Context, fluctlightID string) (map[string]any, error) {
	if a == nil || a.DB == nil {
		return nil, errors.New("schedule service unavailable")
	}
	return currentAcceptedScheduleWith(ctx, a.DB.Pool(), fluctlightID, a.now())
}

func (a *App) currentAcceptedScheduleTx(ctx context.Context, tx pgx.Tx, fluctlightID string) (map[string]any, error) {
	return currentAcceptedScheduleWith(ctx, tx, fluctlightID, a.now())
}

func currentAcceptedScheduleWith(ctx context.Context, query scheduleQuerier, fluctlightID string, at time.Time) (map[string]any, error) {
	var ownerID, id, timezone string
	var localDate time.Time
	var revision int
	var policy []byte
	var identity []byte
	if err := query.QueryRow(ctx, `SELECT created_by_actor_id,identity FROM public.fluctlights WHERE id=$1`, fluctlightID).Scan(&ownerID, &identity); err != nil {
		return nil, err
	}
	timezone = canonicalTimezone(stringValue(decodeObject(identity)["timezone"]))
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("schedule_timezone_invalid: %w", err)
	}
	currentDate := at.In(location).Format("2006-01-02")
	if err := query.QueryRow(ctx, `
		SELECT s.id,s.local_date,s.timezone,s.revision,s.reschedule_policy
		FROM public.life_schedules s
		WHERE s.fluctlight_id=$1 AND s.status='accepted' AND s.local_date=$2
		ORDER BY s.revision DESC
		LIMIT 1`, fluctlightID, currentDate).Scan(&id, &localDate, &timezone, &revision, &policy); err != nil {
		return nil, err
	}
	rows, err := query.Query(ctx, `SELECT item.id,item.start_at,item.end_at,item.activity,item.scene,item.location,item.item_type,item.status,item.priority,item.flexibility,item.interruption_cost,COALESCE(item.intention_id,''),item.action_plan,COALESCE(i.status,''),COALESCE(item.place_id,''),COALESCE(item.promise_request_id,''),COALESCE(item.follow_through_intention_id,''),COALESCE(p.cancelled_at IS NULL AND pc.status NOT IN ('completed','cancelled','paused','blocked') AND item.start_at>=p.window_start AND item.end_at<=p.window_end,false),CASE WHEN p.cancelled_at IS NOT NULL THEN 'cancelled' WHEN pc.status='completed' THEN 'fulfilled' WHEN item.start_at<p.window_start OR item.end_at>p.window_end THEN 'window_changed' ELSE COALESCE(pc.status,'unknown') END FROM public.life_schedule_items item LEFT JOIN public.fluctlight_intentions i ON i.id=item.intention_id LEFT JOIN public.owner_promise_links p ON p.request_id=item.promise_request_id LEFT JOIN public.goal_commitments pc ON pc.id=p.commitment_id WHERE item.schedule_id=$1 ORDER BY item.start_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var itemID, activity, scene, itemType, itemStatus, priority, flexibility, interruptionCost, intentionID, actionStatus string
		var itemLocation *string
		var actionPlan []byte
		var placeID, promiseID, promiseState, followThroughRef string
		var promiseValid bool
		var start, end time.Time
		if err := rows.Scan(&itemID, &start, &end, &activity, &scene, &itemLocation, &itemType, &itemStatus, &priority, &flexibility, &interruptionCost, &intentionID, &actionPlan, &actionStatus, &placeID, &promiseID, &followThroughRef, &promiseValid, &promiseState); err != nil {
			return nil, err
		}
		entry := map[string]any{
			"id": itemID, "start_at": formatInstant(start), "end_at": formatInstant(end),
			"activity": activity, "scene": scene, "location": nullablePointerValue(itemLocation), "item_type": itemType, "status": itemStatus,
			"priority": priority, "flexibility": flexibility, "interruption_cost": interruptionCost,
		}
		if promiseID != "" {
			entry["promise_request_id"] = promiseID
			entry["promise_schedule_valid"], entry["promise_state"] = promiseValid, promiseState
		}
		if placeID != "" {
			entry["place_id"] = placeID
		}
		if followThroughRef != "" {
			entry["follow_through_ref"] = followThroughRef
		}
		if intentionID != "" {
			entry["intention_id"] = intentionID
			entry["action_plan"] = decodeObject(actionPlan)
			entry["action_status"] = actionStatus
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"owner_actor_id":    ownerID,
		"id":                id,
		"local_date":        localDate.Format("2006-01-02"),
		"timezone":          timezone,
		"revision":          revision,
		"reschedule_policy": decodeJSONValue(policy),
		"items":             items,
	}, nil
}
