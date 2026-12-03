package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const scheduleEditCapabilityName = "schedule.edit"

type scheduleEditCapability struct {
	service scheduleEditService
	planner SchedulePlanner
	intents *intentionService
}

type scheduleEditService interface {
	currentAcceptedScheduleTx(context.Context, pgx.Tx, string) (map[string]any, error)
	applyScheduleReplanCapabilityWithTx(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
	alignCurrentSceneWithScheduleTx(context.Context, pgx.Tx, CapabilityInvocation) error
	now() time.Time
}

func scheduleEditDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name: scheduleEditCapabilityName, Version: "v1", Type: CapabilityTypeAction,
		Description:     "Inspect ID/revision, then edit future/interruptible current remainder. Move: changes.start_at/end_at; revise: activity/scene/location; cancel: no changes.",
		Surfaces:        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceNativeCognition},
		FailurePolicy:   FailurePolicyRequiredForVisibleClaim,
		RequiredContext: []ContextSlot{SlotSchedule, SlotCurrentLife, SlotAgency},
		InputSchema: objectSchema(map[string]any{
			"operation":         enumStringSchema("move", "revise", "cancel"),
			"item_id":           stringSchema(),
			"expected_revision": map[string]any{"type": "integer", "minimum": 1},
			"intent":            stringSchema(),
			"reason":            stringSchema(),
			"changes":           openObjectSchema(),
		}, []string{"operation", "item_id", "intent", "reason"}, false),
		OutputSchema:    scheduleReplanCapabilityDefinition().OutputSchema,
		SideEffectClass: "native_projection", SuccessBoundary: "schedule_version_committed", ConcurrencyClass: "exclusive", SupportsRetry: true,
		ModelResultOmitFields: []string{"schedule_id", "revision", "previous_version"},
	}
}

func (c scheduleEditCapability) Definition() CapabilityDefinition { return scheduleEditDefinition() }
func (c scheduleEditCapability) RequiredContext() []ContextSlot {
	return scheduleEditDefinition().RequiredContext
}

func (c scheduleEditCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if err := requireCapabilityContext(resolved, SlotSchedule, SlotCurrentLife, SlotAgency); err != nil {
		return invocation, err
	}
	args, err := capabilityExecutionArguments(invocation, scheduleEditDefinition())
	if err != nil {
		return invocation, err
	}
	if err := validateScheduleEditArguments(args); err != nil {
		return invocation, err
	}
	if _, present := args["expected_revision"]; !present && invocation.Metadata.Source == "model_tool" {
		args["expected_revision"] = intValue(resolved.Schedule.Data["revision"])
		invocation.Arguments = jsonBytes(args)
	}
	if intValue(args["expected_revision"]) != intValue(resolved.Schedule.Data["revision"]) {
		return invocation, newCapabilityError("schedule_edit_revision_stale", true, ErrConflict)
	}
	target := scheduleItemByID(resolved.Schedule.Data, stringValue(args["item_id"]))
	if target == nil {
		return invocation, newCapabilityError("schedule_item_not_found", false, ErrNotFound)
	}
	start, err := parseScheduleTime(stringValue(target["start_at"]))
	end, endErr := parseScheduleTime(stringValue(target["end_at"]))
	at := c.intents.now()
	if err != nil || endErr != nil || !end.After(at) {
		return invocation, newCapabilityError("schedule_edit_history_immutable", false, ErrConflict)
	}
	if !start.After(at) && (numberOrZero(target["flexibility"]) <= 0 || numberOrZero(target["interruption_cost"]) >= 1 || target["action_status"] == "in_progress" || target["status"] == "completed") {
		return invocation, newCapabilityError("schedule_current_item_not_interruptible", false, ErrConflict)
	}
	if raw, found, err := capabilityPreparedData(invocation, "schedule_plan"); err != nil {
		return invocation, err
	} else if found {
		if err := validateScheduleEditPlan(mapValue(raw), args, target, resolved); err != nil {
			return invocation, err
		}
		return invocation, nil
	}
	if c.planner == nil {
		return invocation, newCapabilityError("schedule_edit_planner_unavailable", true, errors.New("schedule planner is not configured"))
	}
	timezone := firstString(stringValue(resolved.Life.Data["timezone"]), stringValue(resolved.Schedule.Data["timezone"]))
	planned, err := c.planner.Plan(ctx, SchedulePlanInput{FluctlightID: invocation.Metadata.FluctlightID, OwnerRequest: ownerScheduleRequestFromContext(ctx), Intent: stringValue(args["intent"]), TargetEdit: args, Schedule: resolved.Schedule.Data, CurrentLife: resolved.Life.Data, Agency: resolved.Agency.Data, SourceFactID: invocation.SourceFactID, Timezone: timezone})
	if err != nil {
		return invocation, newCapabilityError("schedule_edit_planner_failed", true, err)
	}
	if err := preserveScheduledActionPlans(planned, resolved.Schedule.Data); err != nil {
		return invocation, newCapabilityError("schedule_edit_link_invalid", false, err)
	}
	planned["local_date"] = resolved.Schedule.Data["local_date"]
	planned["timezone"] = resolved.Schedule.Data["timezone"]
	planned["expected_revision"] = intValue(resolved.Schedule.Data["revision"])
	planned["completed_before"] = scheduleReplanCompletedBefore(resolved.Schedule.Data)
	planned["expected_life_context_revision"] = stringValue(resolved.Life.Data["context_revision"])
	planned["intent"] = stringValue(args["intent"])
	planned["reason"] = stringValue(args["reason"])
	planned["evidence_refs"] = []any{invocation.SourceFactID}
	planned["idempotency_key"] = "tool:" + capabilityOperationID(invocation)
	if err := validateScheduleEditPlan(planned, args, target, resolved); err != nil {
		return invocation, newCapabilityError("schedule_edit_plan_invalid", false, err)
	}
	return withCapabilityPreparedData(invocation, "schedule_plan", planned)
}

func validateScheduleEditArguments(args map[string]any) error {
	if len([]rune(stringValue(args["item_id"]))) > 128 || len([]rune(stringValue(args["intent"]))) > 4000 || len([]rune(stringValue(args["reason"]))) > 500 {
		return newCapabilityError("schedule_edit_arguments_invalid", false, ErrInvalidArguments)
	}
	changes := mapValue(args["changes"])
	switch stringValue(args["operation"]) {
	case "move":
		start, startErr := parseScheduleTime(stringValue(changes["start_at"]))
		end, endErr := parseScheduleTime(stringValue(changes["end_at"]))
		if startErr != nil || endErr != nil || !end.After(start) {
			return newCapabilityError("schedule_edit_time_invalid", false, ErrInvalidArguments)
		}
	case "revise":
		if strings.TrimSpace(stringValue(changes["activity"])) == "" && strings.TrimSpace(stringValue(changes["scene"])) == "" && strings.TrimSpace(stringValue(changes["location"])) == "" {
			return newCapabilityError("schedule_edit_changes_required", false, ErrInvalidArguments)
		}
	case "cancel":
	default:
		return newCapabilityError("schedule_edit_operation_invalid", false, ErrInvalidArguments)
	}
	for key, raw := range changes {
		switch key {
		case "start_at", "end_at", "activity", "scene", "location":
			if _, ok := raw.(string); !ok || len([]rune(stringValue(raw))) > 2000 {
				return newCapabilityError("schedule_edit_arguments_invalid", false, ErrInvalidArguments)
			}
		default:
			return newCapabilityError("schedule_edit_arguments_invalid", false, ErrInvalidArguments)
		}
	}
	return nil
}

func scheduleItemByID(schedule map[string]any, itemID string) map[string]any {
	for _, raw := range arrayValue(schedule["items"]) {
		item := mapValue(raw)
		if stringValue(item["id"]) == itemID {
			return item
		}
	}
	return nil
}

func validateScheduleEditPlan(planned, args, target map[string]any, resolved CapabilityContext) error {
	if err := validatePreparedSchedulePlan(planned, args, resolved); err != nil {
		return err
	}
	if stringValue(args["operation"]) == "cancel" {
		oldStart, startErr := parseScheduleTime(stringValue(target["start_at"]))
		oldEnd, endErr := parseScheduleTime(stringValue(target["end_at"]))
		if startErr != nil || endErr != nil || findScheduleItemWithFields(arrayValue(planned["items"]), target, oldStart, oldEnd) {
			return errors.New("cancelled item remains unchanged in replacement")
		}
	}
	matched := 0
	changes := mapValue(args["changes"])
	for _, raw := range arrayValue(planned["items"]) {
		item := mapValue(raw)
		boundary, _ := parseScheduleTime(stringValue(planned["completed_before"]))
		end, endErr := parseScheduleTime(stringValue(item["end_at"]))
		if endErr == nil && !end.After(boundary) {
			continue
		}
		if stringValue(item["source_item_id"]) != stringValue(args["item_id"]) {
			if stringValue(args["operation"]) == "cancel" && stringValue(target["intention_id"]) != "" && stringValue(item["intention_id"]) == stringValue(target["intention_id"]) {
				return errors.New("cancelled intention link remains in replacement")
			}
			continue
		}
		matched++
		if stringValue(args["operation"]) == "cancel" {
			return errors.New("cancelled item remains in replacement")
		}
		for _, key := range []string{"activity", "scene", "location"} {
			if requested, exists := changes[key]; exists && stringValue(item[key]) != stringValue(requested) {
				return fmt.Errorf("edited item %s does not match request", key)
			}
		}
		if stringValue(args["operation"]) == "move" {
			for _, key := range []string{"start_at", "end_at"} {
				want, wantErr := parseScheduleTime(stringValue(changes[key]))
				got, gotErr := parseScheduleTime(stringValue(item[key]))
				if wantErr != nil || gotErr != nil || !want.Equal(got) {
					return fmt.Errorf("edited item %s does not match request", key)
				}
			}
		}
		if stringValue(args["operation"]) == "revise" {
			oldStart, startErr := parseScheduleTime(stringValue(target["start_at"]))
			newStart, newStartErr := parseScheduleTime(stringValue(item["start_at"]))
			oldEnd, endErr := parseScheduleTime(stringValue(target["end_at"]))
			newEnd, newEndErr := parseScheduleTime(stringValue(item["end_at"]))
			boundary, _ := parseScheduleTime(stringValue(planned["completed_before"]))
			if oldStart.Before(boundary) && oldEnd.After(boundary) {
				oldStart = boundary
			}
			if startErr != nil || newStartErr != nil || endErr != nil || newEndErr != nil || !oldStart.Equal(newStart) || !oldEnd.Equal(newEnd) {
				return errors.New("revised item changed its time")
			}
		}
		if link := stringValue(target["intention_id"]); link != "" && stringValue(item["intention_id"]) != link {
			return errors.New("edited item lost intention link")
		}
	}
	if stringValue(args["operation"]) == "cancel" && matched == 0 {
		return nil
	}
	if matched != 1 {
		return errors.New("edited item selection is ambiguous")
	}
	return nil
}

func (c scheduleEditCapability) Execute(_ context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(invocation)
}

func (c scheduleEditCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil || tx == nil {
		return failedCapabilityResult(invocation, "schedule_edit_unavailable", true), errors.New("schedule service unavailable")
	}
	args, err := capabilityExecutionArguments(invocation, scheduleEditDefinition())
	if err != nil {
		return failedCapabilityResult(invocation, "invalid_arguments", false), err
	}
	rawPlan, found, err := capabilityPreparedData(invocation, "schedule_plan")
	if err != nil || !found {
		return failedCapabilityResult(invocation, "schedule_edit_plan_missing", false), errors.New("prepared schedule edit plan required")
	}
	current, err := c.service.currentAcceptedScheduleTx(ctx, tx, invocation.Metadata.FluctlightID)
	if err != nil {
		return failedCapabilityResult(invocation, "schedule_edit_schedule_read_failed", true), err
	}
	if intValue(current["revision"]) != intValue(args["expected_revision"]) {
		return failedCapabilityResult(invocation, "schedule_edit_revision_stale", true), ErrConflict
	}
	target := scheduleItemByID(current, stringValue(args["item_id"]))
	if target == nil {
		return failedCapabilityResult(invocation, "schedule_item_not_found", false), ErrNotFound
	}
	if err := validateScheduleEditPlan(mapValue(rawPlan), args, target, resolved); err != nil {
		return failedCapabilityResultDetail(invocation, "schedule_edit_plan_invalid", false, err.Error()), err
	}
	if stringValue(target["action_status"]) == "in_progress" {
		return failedCapabilityResult(invocation, "schedule_active_activity_replan_blocked", false), ErrConflict
	}
	if stringValue(args["operation"]) == "cancel" && stringValue(target["intention_id"]) != "" {
		if c.intents == nil {
			return failedCapabilityResult(invocation, "intention_unavailable", true), errors.New("intention service unavailable")
		}
		cancel := invocation
		cancel.CapabilityName = intentionDecideCapabilityName
		cancel.Metadata.OperationID = capabilityOperationID(invocation) + ":cancel-linked"
		cancel.Arguments, _ = json.Marshal(map[string]any{"operation": "cancel", "intention_id": target["intention_id"], "reason": args["reason"]})
		cancel.PreparedPayload = nil
		if _, err := (intentionDecideCapability{service: c.intents}).ExecuteTx(ctx, tx, cancel, CapabilityContext{}); err != nil {
			return failedCapabilityResultDetail(invocation, "schedule_edit_intention_cancel_failed", false, err.Error()), err
		}
	}
	result, err := c.service.applyScheduleReplanCapabilityWithTx(ctx, tx, invocation, resolved)
	if err != nil || result.Status != "completed" {
		return result, err
	}
	// Editing what you are doing right now, or moving an item to now, also
	// moves you there. The decision uses the edited (post-edit) times too.
	if scheduleEditCoversNow(mapValue(rawPlan), args, target, c.service.now()) {
		if err := c.service.alignCurrentSceneWithScheduleTx(ctx, tx, invocation); err != nil {
			return failedCapabilityResultDetail(invocation, "schedule_edit_scene_align_failed", true, err.Error()), err
		}
	}
	return result, nil
}

// alignCurrentSceneWithScheduleTx makes the character's current scene follow an
// edit of the current schedule item. Without an active event the world already
// follows the accepted schedule; an earlier scene/activity event would mask the
// edit, so the scene is switched to the item, exactly as scene_event would do.
func (a *App) alignCurrentSceneWithScheduleTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation) error {
	fluctlightID := invocation.Metadata.FluctlightID
	at := a.now().UTC()
	if err := lockLifeContextTx(ctx, tx, fluctlightID); err != nil {
		return err
	}
	_, life, err := resolveLifeContextSnapshotWith(ctx, tx, fluctlightID, at)
	if err != nil {
		return err
	}
	if life["source"] == "schedule" || life["event_kind"] == scheduleArrivalEventKind {
		// The character was where the schedule put them: follow the edited
		// item by re-arriving, which keeps place presence for the world.
		if _, err := cancelScheduleArrivalTx(ctx, tx, fluctlightID, life, at); err != nil {
			return err
		}
		_, err := a.arriveAtScheduledPlaceTx(ctx, tx, fluctlightID)
		return err
	}
	if stringValue(life["source"]) != "event" {
		return nil
	}
	schedule, err := a.currentAcceptedScheduleTx(ctx, tx, fluctlightID)
	if err != nil {
		return err
	}
	item, itemEnd := scheduleItemCoveringAt(schedule, at)
	if item == nil {
		return nil
	}
	activity := strings.TrimSpace(stringValue(item["activity"]))
	scene := firstString(strings.TrimSpace(stringValue(item["scene"])), activity)
	location := strings.TrimSpace(stringValue(item["location"]))
	if activity == "" || (scene == stringValue(life["scene"]) && activity == stringValue(life["activity"]) && location == stringValue(life["location"])) {
		return nil
	}
	align, err := sceneAlignmentInvocation(invocation, item)
	if err != nil {
		return err
	}
	resolved := CapabilityContext{Life: &CurrentLifeContext{Data: life}}
	// The aligned scene lasts only as long as the item it follows, so the
	// next schedule items are not masked by a default-length scene event.
	prepared, err := a.prepareSceneCapabilityUntil(ctx, align, resolved, itemEnd)
	if err != nil {
		return err
	}
	result, err := a.applySceneCapabilityWithTx(ctx, tx, prepared, resolved)
	if err != nil {
		return err
	}
	if result.Status != "completed" {
		return fmt.Errorf("scene alignment %s", result.ErrorCode)
	}
	return nil
}

// scheduleItemCoveringAt returns the schedule item active at the instant and
// its end.
func scheduleItemCoveringAt(schedule map[string]any, at time.Time) (map[string]any, time.Time) {
	for _, raw := range arrayValue(schedule["items"]) {
		candidate := mapValue(raw)
		start, startErr := parseScheduleTime(stringValue(candidate["start_at"]))
		end, endErr := parseScheduleTime(stringValue(candidate["end_at"]))
		if startErr == nil && endErr == nil && !start.After(at) && end.After(at) {
			return candidate, end
		}
	}
	return nil, time.Time{}
}

// scheduleEditCoversNow reports whether a schedule.edit touches what the
// character is doing now: the target covered now before the edit, or the
// edited item covers now afterwards (e.g. a later item moved to now).
func scheduleEditCoversNow(plan, args, target map[string]any, now time.Time) bool {
	covers := func(item map[string]any) bool {
		start, startErr := parseScheduleTime(stringValue(item["start_at"]))
		end, endErr := parseScheduleTime(stringValue(item["end_at"]))
		return startErr == nil && endErr == nil && !start.After(now) && end.After(now)
	}
	if target != nil && covers(target) {
		return true
	}
	itemID := stringValue(args["item_id"])
	for _, raw := range arrayValue(plan["items"]) {
		item := mapValue(raw)
		if itemID != "" && stringValue(item["source_item_id"]) == itemID && covers(item) {
			return true
		}
	}
	return false
}

// sceneAlignmentInvocation builds the internal scene_event switch that follows
// a schedule item. Like any capability call it carries the provenance of the
// originating invocation (its source fact as evidence and a derived
// idempotency key); scene_event refuses a mutation without evidence.
func sceneAlignmentInvocation(invocation CapabilityInvocation, item map[string]any) (CapabilityInvocation, error) {
	activity := strings.TrimSpace(stringValue(item["activity"]))
	scene := firstString(strings.TrimSpace(stringValue(item["scene"])), activity)
	args := map[string]any{"operation": "switch", "scene": scene, "activity": activity, "confidence": 1}
	if location := strings.TrimSpace(stringValue(item["location"])); location != "" {
		args["location"] = location
	}
	if place := strings.TrimSpace(stringValue(item["place_id"])); place != "" {
		args["place_id"] = place
	}
	align := invocation
	align.CallID = invocation.CallID + ":align-scene"
	align.CapabilityName = "scene_event"
	align.Arguments = jsonBytes(args)
	align.PreparedPayload = nil
	align.Metadata.OperationID = capabilityOperationID(invocation) + ":align-scene"
	return augmentCapabilityInvocationProvenance(align, sceneCapabilityDefinition())
}
