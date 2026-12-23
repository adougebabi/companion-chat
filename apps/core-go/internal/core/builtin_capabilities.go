package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The built-ins are direct Capability implementations. Provider codec values
// are converted to CapabilityInvocation before reaching this file; results
// leave the file as CapabilityResult without a second executor facade.

type imageCapabilityService interface {
	preflightImageCapability(context.Context) error
	preflightImageCapabilityTx(context.Context, pgx.Tx) error
	createMediaIntentTargetTx(context.Context, pgx.Tx, string, map[string]any, string, string, string, string, string, string) error
	requireLifeContextRevisionTx(context.Context, pgx.Tx, string, string, time.Time) (map[string]any, error)
}
type visualIdentityCapabilityService interface {
	EnsureVisualIdentityInitializationWithPersona(context.Context, string, string, string, map[string]any) (string, error)
	EnsureVisualIdentityInitializationWithPersonaTx(context.Context, pgx.Tx, string, string, string, map[string]any) (string, error)
}
type sceneCapabilityService interface {
	prepareSceneCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityInvocation, error)
	applySceneCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
	applySceneCapabilityTx(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
}
type presenceCapabilityService interface {
	preparePresenceCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityInvocation, error)
	applyPresenceCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
	applyPresenceCapabilityTx(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
}
type memoryCapabilityService interface {
	prepareMemoryCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityInvocation, error)
	applyMemoryCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
	applyMemoryCapabilityTx(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
}
type activeMemoryCapabilityService interface {
	prepareActiveMemoryCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityInvocation, error)
	applyActiveMemoryCapability(context.Context, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
	applyActiveMemoryCapabilityTx(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
}
type affectCapabilityService interface {
	applyAffectEvent(context.Context, string, string, normalizedAffectEvent, map[string]any) (map[string]any, error)
	applyAffectEventTx(context.Context, pgx.Tx, string, string, normalizedAffectEvent, map[string]any) (map[string]any, error)
}

type conversationReplyCapability struct{ publication *ToolPublicationService }
type momentPublishCapability struct{ publication *ToolPublicationService }
type imageGenerateCapability struct {
	contextResolver ContextResolver
	service         imageCapabilityService
	publication     *ToolPublicationService
}
type visualIdentityInitializeCapability struct {
	service visualIdentityCapabilityService
}
type sceneEventCapability struct{ service sceneCapabilityService }
type presenceEventCapability struct{ service presenceCapabilityService }
type scheduleReplanCapability struct {
	planner SchedulePlanner
	now     func() time.Time
	apply   func(context.Context, CapabilityInvocation) (CapabilityResult, error)
	applyTx func(context.Context, pgx.Tx, CapabilityInvocation, CapabilityContext) (CapabilityResult, error)
}
type memoryEventCapability struct{ service memoryCapabilityService }
type activeMemoryEventCapability struct{ service activeMemoryCapabilityService }
type memoryRecallCapability struct{ service MemoryRecallService }
type personaDetailCapability struct{ service personaDetailService }
type affectEventCapability struct{ service affectCapabilityService }
type relationshipLookupCapability struct{ service *relationshipLookupService }
type capabilityRequestCapability struct{ service *capabilityRequestService }

func builtinCapabilities(app *App) []Capability {
	var schedule scheduleReplanCapability
	var memory memoryCapabilityService
	var activeMemory activeMemoryCapabilityService
	var affect affectCapabilityService
	if app != nil {
		affect = app
		schedule.planner = app.SchedulePlanner
		schedule.now = app.now
		if app.Schedule != nil {
			schedule.apply = app.Schedule.ApplyScheduleReplanCapability
			schedule.applyTx = app.Schedule.ApplyScheduleReplanCapabilityTx
		} else {
			schedule.apply = app.applyScheduleReplanCapability
			schedule.applyTx = app.applyScheduleReplanCapabilityTx
		}
		if app.Memory != nil {
			memory = app.Memory
			activeMemory = app.Memory
		} else {
			memory = app
			activeMemory = app
		}
	}
	var lifeScene sceneCapabilityService
	var lifePresence presenceCapabilityService
	if app != nil {
		if app.LifeContext != nil {
			lifeScene = app.LifeContext
			lifePresence = app.LifeContext
		} else {
			lifeScene = app
			lifePresence = app
		}
	}
	publication := NewToolPublicationService(app)
	personaActions := newPersonaActionService(app)
	wardrobe := newWardrobeService(app)
	habits := &habitService{app: app}
	intentions := &intentionService{}
	if app != nil {
		intentions.repository = app.DB
		intentions.clock = app.now
	}
	activities := &lifeActivityService{app: app}
	facts := &actorFactService{clock: app.now}
	if app != nil {
		facts.repository = app.DB
	}
	var appearanceRepository *PostgresRepository
	if app != nil {
		appearanceRepository = app.DB
	}
	capabilities := []Capability{
		newNPCEncounterCapability(app, ""),
		capabilityCatalogCapability{catalog: func(surface CapabilitySurface) []CapabilityDefinition {
			return capabilityCatalog(app.capabilityRegistry(), surface)
		}, lookup: func(name string) (CapabilityDefinition, bool) { return app.capabilityRegistry().Definition(name) }},
		goalCapability{service: newGoalCapabilityService(app), name: "goal.inspect"}, goalCapability{service: newGoalCapabilityService(app), name: "goal.decide"}, goalCapability{service: newGoalCapabilityService(app), name: "goal.evaluate"}, goalCapability{service: newGoalCapabilityService(app), name: "goal.review"},
		conversationReplyCapability{publication: publication}, sceneEventCapability{service: lifeScene}, schedule,
		presenceEventCapability{service: lifePresence}, memoryEventCapability{service: memory}, activeMemoryEventCapability{service: activeMemory}, affectEventCapability{service: affect},
		memoryRecallCapability{service: newMemoryRecallService(app)},
		chatPromiseCapability{service: newChatPromiseService(app)},
		actorInspectCapability{service: facts}, actorFactCapability{service: facts},
		personaDetailCapability{service: newPersonaDetailService(app)},
		wardrobeInspectCapability{service: wardrobe}, wardrobeWearCapability{service: wardrobe},
		wardrobeBorrowCapability{service: wardrobe}, wardrobeBorrowCapability{service: wardrobe, returning: true}, wardrobeBuyCapability{service: wardrobe}, itemUseCapability{service: wardrobe}, wardrobeOutfitSaveCapability{service: wardrobe},
		habitInspectCapability{service: habits}, habitDecideCapability{service: habits},
		intentionInspectCapability{service: intentions}, intentionDecideCapability{service: intentions}, scheduleInspectCapability{service: app}, scheduleEditCapability{service: app, planner: schedule.planner, intents: intentions},
		scheduleActivityCapability{service: app, planner: schedule.planner, intents: intentions},
		lifeActivityStartCapability{service: activities}, lifeActivityAdvanceCapability{service: activities},
		appearanceStyleCapability{repository: appearanceRepository, clock: app.now},
		relationshipLookupCapability{service: &relationshipLookupService{app: app}},
		capabilityRequestCapability{service: &capabilityRequestService{app: app}},
		personaActionCapability{name: personaTakeoverCapabilityName, service: personaActions},
		personaActionCapability{name: personaSwitchCapabilityName, service: personaActions},
	}
	capabilities = append(capabilities, goalPlannerCapabilities(app)...)
	capabilities = append(capabilities, goalEvaluationCapabilities(app)...)
	for _, plugin := range builtInDomainPlugins {
		capabilities = append(capabilities, plugin.Register(app, publication)...)
	}
	return capabilities
}

var (
	_ Capability                   = conversationReplyCapability{}
	_ Capability                   = momentPublishCapability{}
	_ Capability                   = imageGenerateCapability{}
	_ Capability                   = visualIdentityInitializeCapability{}
	_ Capability                   = sceneEventCapability{}
	_ Capability                   = presenceEventCapability{}
	_ Capability                   = scheduleReplanCapability{}
	_ Capability                   = memoryEventCapability{}
	_ Capability                   = activeMemoryEventCapability{}
	_ Capability                   = memoryRecallCapability{}
	_ Capability                   = personaDetailCapability{}
	_ Capability                   = wardrobeInspectCapability{}
	_ Capability                   = wardrobeWearCapability{}
	_ Capability                   = wardrobeBorrowCapability{}
	_ Capability                   = wardrobeBuyCapability{}
	_ Capability                   = wardrobeOutfitSaveCapability{}
	_ Capability                   = habitInspectCapability{}
	_ Capability                   = habitDecideCapability{}
	_ Capability                   = intentionInspectCapability{}
	_ Capability                   = scheduleInspectCapability{}
	_ Capability                   = scheduleEditCapability{}
	_ TransactionalCapability      = scheduleEditCapability{}
	_ Capability                   = intentionDecideCapability{}
	_ Capability                   = lifeActivityStartCapability{}
	_ Capability                   = lifeActivityAdvanceCapability{}
	_ Capability                   = appearanceStyleCapability{}
	_ TransactionalCapability      = wardrobeWearCapability{}
	_ TransactionalCapability      = wardrobeBorrowCapability{}
	_ TransactionalCapability      = wardrobeBuyCapability{}
	_ TransactionalCapability      = wardrobeOutfitSaveCapability{}
	_ TransactionalCapability      = habitDecideCapability{}
	_ TransactionalCapability      = intentionDecideCapability{}
	_ TransactionalCapability      = lifeActivityStartCapability{}
	_ TransactionalCapability      = lifeActivityAdvanceCapability{}
	_ TransactionalCapability      = appearanceStyleCapability{}
	_ CapabilityPreparer           = wardrobeWearCapability{}
	_ CapabilityPreparer           = wardrobeBorrowCapability{}
	_ CapabilityPreparer           = wardrobeBuyCapability{}
	_ CapabilityPreparer           = wardrobeOutfitSaveCapability{}
	_ CapabilityPreparer           = habitDecideCapability{}
	_ CapabilityPreparer           = lifeActivityAdvanceCapability{}
	_ CapabilityPreparer           = appearanceStyleCapability{}
	_ Capability                   = affectEventCapability{}
	_ Capability                   = relationshipLookupCapability{}
	_ Capability                   = capabilityRequestCapability{}
	_ TransactionalCapability      = memoryEventCapability{}
	_ TransactionalCapability      = activeMemoryEventCapability{}
	_ TransactionalCapability      = affectEventCapability{}
	_ TransactionalCapability      = capabilityRequestCapability{}
	_ TransactionalCapability      = sceneEventCapability{}
	_ TransactionalCapability      = presenceEventCapability{}
	_ TransactionalCapability      = scheduleReplanCapability{}
	_ TransactionalCapability      = visualIdentityInitializeCapability{}
	_ CapabilityCandidateValidator = relationshipLookupCapability{}
	_ Capability                   = personaActionCapability{}
	_ TransactionalCapability      = personaActionCapability{}
	_ DirectToolCapability         = conversationReplyCapability{}
	_ DirectToolCapability         = momentPublishCapability{}
	_ DirectToolCapability         = imageGenerateCapability{}
)

func executeToolRequired(invocation CapabilityInvocation) (CapabilityResult, error) {
	err := newCapabilityError("execute_tool_required", false, ErrCapabilityExecution)
	return failedCapabilityResult(invocation, "execute_tool_required", false), err
}

func (c conversationReplyCapability) Definition() CapabilityDefinition {
	return conversationReplyCapabilityDefinition()
}
func (c conversationReplyCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCurrentLife}
}
func (c conversationReplyCapability) Execute(_ context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(invocation)
}

func (c conversationReplyCapability) ExecuteDirectTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext, target DirectToolTarget) (CapabilityResult, error) {
	if c.publication == nil || c.publication.app == nil {
		return failedCapabilityResultDetail(invocation, "conversation_publication_unavailable", true, "conversation publication is unavailable"), errors.New("conversation publication unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "reply_context_unavailable", true), err
	}
	var args map[string]any
	if err := json.Unmarshal(invocation.Arguments, &args); err != nil {
		return failedCapabilityResult(invocation, "reply_arguments_invalid", false), newCapabilityError("reply_arguments_invalid", false, err)
	}
	text := strings.TrimSpace(stringValue(args["text"]))
	resource, err := c.publication.PublishConversationReplyTx(ctx, tx, ConversationReplyPublication{
		WorkingProfileID:        invocation.Metadata.WorkingProfileID,
		SuppressRecentDuplicate: target.AuthorizationPolicy == "autonomy",
		TopicKey:                stringValue(args["topic_key"]), Purpose: stringValue(args["purpose"]),
		AuthorizationActorID:        target.AuthorizationActorID,
		FluctlightID:                target.FluctlightID,
		ConversationID:              target.ConversationID,
		OperationID:                 capabilityOperationID(invocation),
		CorrelationID:               invocation.Metadata.CorrelationID,
		Text:                        text,
		ExpectedLifeContextRevision: stringValue(resolved.Life.Data["context_revision"]),
	})
	if err != nil {
		code, retryable := publicationCapabilityError(err, "reply_publication_failed")
		return failedCapabilityResultDetail(invocation, code, retryable, err.Error()), newCapabilityError(code, retryable, err)
	}
	output := map[string]any{"text": resource.Text, "target_kind": "conversation_message", "target_ref": resource.ID, "replayed": resource.Replayed}
	if resource.DuplicateSuppressed {
		output["delivery_status"] = "duplicate_suppressed"
	}
	return CapabilityResult{
		CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed",
		Output:            output,
		ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "reply:" + resource.ID,
	}, nil
}
func (c momentPublishCapability) Definition() CapabilityDefinition {
	return momentPublishCapabilityDefinition()
}
func (c momentPublishCapability) RequiredContext() []ContextSlot { return nil }
func (c momentPublishCapability) Execute(_ context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(invocation)
}

func (c momentPublishCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityInvocation, error) {
	text := stringValue(decodeObject(invocation.Arguments)["text"])
	currentInput := ""
	if current := replyRunFromContext(ctx); current != nil {
		currentInput = current.CurrentInput
	}
	if !momentMediaMayNeedHistory(text, currentInput) {
		return withCapabilityPreparedData(invocation, "moment_media_prepared", true)
	}
	scope, ok := ctx.Value(momentPublicationScopeKey{}).(ToolExecutionRequest)
	if !ok || c.publication == nil || c.publication.app == nil {
		return invocation, newCapabilityError("moment_media_check_unavailable", false, ErrUnauthorized)
	}
	run := &privateReplyRun{Scope: scope, CurrentInput: currentInput}
	service := &factOnlyMomentService{app: c.publication.app, run: run}
	prepared, err := service.prepareUnattachedMediaClaims(ctx, invocation, ReplyDraft{Text: text})
	if err != nil {
		return invocation, err
	}
	return withCapabilityPreparedData(prepared, "moment_media_prepared", true)
}

func (c momentPublishCapability) ExecuteDirectTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, _ CapabilityContext, target DirectToolTarget) (CapabilityResult, error) {
	if c.publication == nil {
		return failedCapabilityResultDetail(invocation, "moment_publication_unavailable", true, "Moment publication is unavailable"), errors.New("moment publication unavailable")
	}
	var args map[string]any
	if err := json.Unmarshal(invocation.Arguments, &args); err != nil {
		return failedCapabilityResult(invocation, "moment_arguments_invalid", false), newCapabilityError("moment_arguments_invalid", false, err)
	}
	text := strings.TrimSpace(stringValue(args["text"]))
	if err := requireMomentHistoricalMediaTx(ctx, tx, invocation, target); err != nil {
		code, retryable := capabilityErrorInfo(err, "moment_media_delivery_stale", false)
		return failedCapabilityResult(invocation, code, retryable), err
	}
	resource, err := c.publication.app.publishInvocationMomentTx(ctx, tx, invocation, target, text)
	if err != nil {
		code, retryable := publicationCapabilityError(err, "moment_publication_failed")
		return failedCapabilityResultDetail(invocation, code, retryable, err.Error()), newCapabilityError(code, retryable, err)
	}
	if err := c.publication.app.requireMomentSelectedMediaTx(ctx, tx, invocation, target, resource.ID); err != nil {
		code, retryable := capabilityErrorInfo(err, "moment_media_check_failed", true)
		return failedCapabilityResult(invocation, code, retryable), err
	}
	return CapabilityResult{
		CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed",
		Output:            map[string]any{"text": resource.Text, "target_kind": "moment", "target_ref": resource.ID, "replayed": resource.Replayed},
		ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "moment:" + resource.ID,
	}, nil
}
func (c imageGenerateCapability) Definition() CapabilityDefinition {
	d := imageCapabilityDefinition()
	d.InputSchema = imageCapabilityInputSchema()
	d.RequiredContext = nil
	return d
}
func (c imageGenerateCapability) RequiredContext() []ContextSlot {
	return c.Definition().RequiredContext
}
func (c imageGenerateCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var args map[string]any
	if err := json.Unmarshal(invocation.Arguments, &args); err != nil {
		return invocation, err
	}
	intent := stringValue(args["intent"])
	if strings.TrimSpace(intent) == "" {
		return invocation, errors.New("media intent is required")
	}
	dimensions, err := requestedImageDimensions(args)
	if err != nil {
		return invocation, err
	}
	if raw, found, err := capabilityPreparedData(invocation, "media_concept"); err != nil {
		return invocation, err
	} else if found {
		if isBranchedMedia(mapValue(raw)) && stringValue(mapValue(raw)["input_digest"]) != stableDigest(jsonString(args)) {
			return invocation, errors.New("media_prepared_arguments_conflict")
		}
		if err := validatePreparedMediaConcept(mapValue(raw), intent, mapValue(args["capture"])); err != nil {
			return invocation, err
		}
		return invocation, nil
	}
	var app *App
	if c.publication != nil {
		app = c.publication.app
	}
	explicit := explicitMediaPlan(args)
	if count, known := args["human_count"]; known && intValue(count) == 0 {
		if explicit["human_presence"] != nil && explicit["human_presence"] != "none" {
			return invocation, errors.New("media_human_count_conflict")
		}
		explicit["human_presence"] = "none"
		if explicit["self_in_frame"] == "yes" {
			return invocation, errors.New("media_human_count_conflict")
		}
		explicit["self_in_frame"] = "no"
	}
	if err := explicitMediaSubjects(args, invocation.Metadata.FluctlightID, explicit); err != nil {
		return invocation, err
	}
	var service *decision.Service
	var original func(context.Context, map[string]any) (map[string]any, error)
	if app != nil {
		service = app.systemOneService()
		original = app.parseMediaPlan
	}
	bindings := cloneMap(mapValue(args["referent_bindings"]))
	if len(bindings) == 0 {
		firstPerson := "unknown"
		if invocation.Metadata.Source == "model_tool" {
			firstPerson = "task_actor"
		}
		bindings = map[string]any{"first_person": firstPerson}
	}
	ctx = withMediaReferents(ctx, bindings)
	mediaID, _, _ := mediaInvocationIdentity(invocation)
	mediaCorrelation := "media:" + mediaID
	plan, sources, err := ResolveMediaCapturePlan(withMediaCaptureHints(WithProviderCorrelation(ctx, mediaCorrelation), mapValue(args["capture"])), service, decision.Scope{ActorSelf: invocation.Metadata.FluctlightID, ActorUser: invocation.Metadata.AuthorizationActorID, Agent: "media_prompt", RunID: mediaID, CorrelationID: mediaCorrelation, EventID: invocation.SourceFactID}, intent, explicit, original)
	if err != nil {
		return invocation, err
	}
	slots := []ContextSlot{}
	if mediaPlanNeedsAppearance(plan) {
		slots = append(slots, SlotCurrentLife, SlotAppearance)
	}
	if mediaPlanHasSelfIdentity(plan) {
		slots = append(slots, SlotVisualIdentity)
	}
	if (app != nil || c.contextResolver != nil) && len(slots) > 0 {
		var resolver ContextResolver = c.contextResolver
		if resolver == nil {
			resolver = NewAppContextResolver(app)
		}
		snapshotComplete := true
		for _, slot := range slots {
			if len(mapValue(invocation.ContextSnapshot[string(slot)])) == 0 {
				snapshotComplete = false
			}
		}
		if snapshotComplete {
			resolver = NewSnapshotContextResolver(invocation.ContextSnapshot)
		}
		resolved, err = resolver.Resolve(ctx, ContextRequest{FluctlightID: invocation.Metadata.FluctlightID, ConversationID: invocation.Metadata.ConversationID, SourceFactID: invocation.SourceFactID, ActionID: invocation.ActionID}, slots)
		if err != nil {
			return invocation, err
		}
	}
	concept := map[string]any{"intent": intent, "media_plan_version": mediaPlanVersion, "media_capture_plan": plan, "explicit_constraints": explicit, "field_sources": sources, "referent_bindings": bindings, "task_actor_id": invocation.Metadata.FluctlightID, "source_surface": string(invocation.Metadata.Surface), "input_digest": stableDigest(jsonString(args)), "source": invocation.Metadata.Source, "context_binding": mediaContextForPlan(plan, resolved)}
	concept["image_dimensions"] = dimensions
	if count, known := args["human_count"]; known {
		concept["human_count"] = count
	}
	if subjects := arrayValue(args["visible_subjects"]); len(subjects) > 0 {
		if app == nil && len(subjects) > 1 {
			return invocation, errors.New("media_subject_resolver_unavailable")
		}
		if app != nil {
			contexts, err := app.readMediaSubjectContexts(ctx, invocation, subjects)
			if err != nil {
				return invocation, err
			}
			if len(contexts) > 0 {
				concept["subject_contexts"] = contexts
			}
		}
	}
	if asset := mapValue(args["reference_asset"]); len(asset) > 0 {
		concept["reference_asset"] = cloneMap(asset)
	}
	if capture := mapValue(args["capture"]); len(capture) > 0 {
		concept["capture"] = cloneMap(capture)
	}
	if mediaPlanNeedsAppearance(plan) && app != nil && app.DB != nil {
		if life := mapValue(mapValue(concept["context_binding"])["current_life"]); stringValue(life["place_id"]) != "" {
			place, err := readMediaCurrentPlace(ctx, app.DB.Pool(), invocation.Metadata.FluctlightID, stringValue(life["place_id"]))
			if err != nil {
				return invocation, err
			}
			if len(place) > 0 {
				concept["current_place"] = place
			}
		}
	}
	if mediaPlanNeedsAppearance(plan) && resolved.Outfit != nil {
		concept["appearance_snapshot_digest"] = stableDigest(appearanceSnapshotIdentity(resolved.Outfit.Data))
	}
	if err := validateBranchedMediaConcept(concept); err != nil {
		return invocation, err
	}
	// Keep only this request's allowed snapshot, even if the caller carried a
	// chat projection containing all Slot types.
	projectedContext := CapabilityContext{Identity: resolved.Identity}
	for key, value := range mapValue(concept["context_binding"]) {
		if err := projectedContext.set(ContextSlot(key), value); err != nil {
			return invocation, err
		}
	}
	invocation.ContextSnapshot = capabilityContextSnapshotForSlots(projectedContext, slots)
	if app != nil && app.DB != nil {
		app.recordDiagnosticEvent(ctx, "media.capture.prepared", "info", invocation.Metadata.FluctlightID, mediaID, mediaCorrelation, map[string]any{"parent_correlation_id": invocation.Metadata.CorrelationID, "media_request_id": mediaID, "intent": intent, "plan": plan, "field_sources": sources, "allowed_slots": slots, "excluded_sources": []string{"core_persona", "history", "goals", "current_state"}, "version": mediaPlanVersion})
	}
	return withCapabilityPreparedData(invocation, "media_concept", concept)
}

func validatePreparedMediaConcept(concept map[string]any, intent string, capture ...map[string]any) error {
	if strings.TrimSpace(stringValue(concept["intent"])) == "" || strings.TrimSpace(stringValue(concept["intent"])) != strings.TrimSpace(intent) {
		return errors.New("prepared media intent does not match provider arguments")
	}
	if len(capture) > 0 && jsonString(mapValue(concept["capture"])) != jsonString(capture[0]) {
		return errors.New("prepared media capture does not match provider arguments")
	}
	if isBranchedMedia(concept) {
		return validateBranchedMediaConcept(concept)
	}
	// Historical payloads remain readable by migration tooling; execution
	// validates the versioned branch before any new Provider submission.
	for _, key := range []string{"visual_identity", "current_life", "appearance", "current_state"} {
		if len(mapValue(mapValue(concept["context_binding"])[key])) == 0 {
			return fmt.Errorf("prepared media context %q is missing", key)
		}
	}
	return nil
}

func (c imageGenerateCapability) Execute(_ context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(invocation)
}

func (c imageGenerateCapability) ExecuteDirectTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext, target DirectToolTarget) (CapabilityResult, error) {
	if c.service == nil || c.publication == nil || c.publication.app == nil {
		return failedCapabilityResultDetail(invocation, "media_capability_unavailable", true, "media capability is unavailable"), errors.New("media capability unavailable")
	}
	if stringValue(decodeObject(invocation.Arguments)["delivery_target"]) == "current_moment" && target.Kind != "moment" {
		err := errors.New("an authorized Moment target is required")
		return failedCapabilityResultDetail(invocation, "moment_media_target_required", false, err.Error()), newCapabilityError("moment_media_target_required", false, err)
	}
	preparedConcept, found, err := capabilityPreparedData(invocation, "media_concept")
	if err != nil || !found || len(mapValue(preparedConcept)) == 0 {
		if err == nil {
			err = errors.New("image invocation was not prepared")
		}
		return failedCapabilityResultDetail(invocation, "media_prepare_required", false, err.Error()), newCapabilityError("media_prepare_required", false, err)
	}
	concept := mapValue(preparedConcept)
	if stringValue(concept["purpose"]) != "" {
		return failedCapabilityResult(invocation, "media_prepared_purpose_invalid", false), ErrInvalidArguments
	}
	if err := validateBranchedMediaConcept(concept); err != nil {
		return failedCapabilityResult(invocation, "media_context_invalid", false), err
	}
	// Preparation freezes both the media concept and the allowed capability
	// snapshot. Replacing only the concept's Life/appearance carrier must not
	// turn a stale decision into a fresh authorized request.
	for slot, value := range mapValue(concept["context_binding"]) {
		if jsonString(value) != jsonString(invocation.ContextSnapshot[slot]) {
			return failedCapabilityResult(invocation, "media_prepared_context_mismatch", false), ErrConflict
		}
	}
	if err := lockMediaSubjectSnapshots(ctx, tx, invocation.Metadata.FluctlightID, concept, c.publication.app.now().UTC()); err != nil {
		return failedCapabilityResult(invocation, "media_snapshot_stale", false), err
	}
	if mediaPlanNeedsAppearance(mapValue(concept["media_capture_plan"])) {
		binding := mapValue(concept["context_binding"])
		revision := stringValue(mapValue(binding["current_life"])["context_revision"])
		if _, err := c.service.requireLifeContextRevisionTx(ctx, tx, invocation.Metadata.FluctlightID, revision, c.publication.app.now().UTC()); err != nil {
			return failedCapabilityResult(invocation, "media_context_stale", false), err
		}
		live, _, _, err := readEffectiveLifeSnapshotWith(ctx, tx, invocation.Metadata.FluctlightID, c.publication.app.now().UTC())
		if err != nil {
			return failedCapabilityResult(invocation, "media_snapshot_missing", true), err
		}
		if stableDigest(appearanceSnapshotIdentity(live)) != stringValue(concept["appearance_snapshot_digest"]) {
			return failedCapabilityResult(invocation, "media_snapshot_stale", false), ErrConflict
		}
	}
	conversationID, messageID, momentID, err := c.publication.ValidateMediaTargetTx(ctx, tx, MediaPublicationTarget{
		AuthorizationActorID: target.AuthorizationActorID, FluctlightID: target.FluctlightID,
		ConversationID: target.ConversationID, Kind: target.Kind, Ref: target.Ref,
	})
	if err != nil {
		code, retryable := publicationCapabilityError(err, "media_target_invalid")
		return failedCapabilityResultDetail(invocation, code, retryable, err.Error()), newCapabilityError(code, retryable, err)
	}
	intentID, workflowID, providerRequestID := mediaInvocationIdentity(invocation)
	replayed, intentStatus, err := c.publication.CreateMediaIntentTx(ctx, tx, c.service, invocation.Metadata.FluctlightID, concept, intentID, workflowID, providerRequestID, conversationID, messageID, momentID)
	if err != nil {
		code, retryable := publicationCapabilityError(err, "media_intent_failed")
		return failedCapabilityResultDetail(invocation, code, retryable, err.Error()), newCapabilityError(code, retryable, err)
	}
	status := "accepted"
	switch intentStatus {
	case "pending", "running":
	case "completed":
		status = "completed"
	case "failed":
		err := newCapabilityError("media_task_failed", true, errors.New("media task previously failed"))
		return failedCapabilityResultDetail(invocation, "media_task_failed", true, err.Error()), err
	default:
		err := newCapabilityError("media_intent_status_invalid", false, fmt.Errorf("unsupported media intent status %q", intentStatus))
		return failedCapabilityResultDetail(invocation, "media_intent_status_invalid", false, err.Error()), err
	}
	return CapabilityResult{
		CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: status,
		Output: map[string]any{
			"media_intent_id": intentID, "task_id": workflowID, "status": intentStatus,
			"target_kind": target.Kind, "target_ref": target.Ref, "replayed": replayed,
		},
		ProviderRequestID: providerRequestID, CorrelationID: "image:" + intentID,
	}, nil
}
func (c imageGenerateCapability) Preflight(ctx context.Context, _ CapabilityContext) error {
	if c.service == nil {
		return errors.New("media capability unavailable")
	}
	return c.service.preflightImageCapability(ctx)
}
func (c imageGenerateCapability) PreflightTx(ctx context.Context, tx pgx.Tx) error {
	if c.service == nil {
		return errors.New("media capability unavailable")
	}
	return c.service.preflightImageCapabilityTx(ctx, tx)
}
func (c visualIdentityInitializeCapability) Definition() CapabilityDefinition {
	return visualIdentityInitializeCapabilityDefinition()
}
func (c visualIdentityInitializeCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCorePersona, SlotVisualIdentity}
}
func (c visualIdentityInitializeCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResult(invocation, "visual_identity_unavailable", true), errors.New("visual identity unavailable")
	}
	if resolved.Visual == nil || resolved.Persona == nil {
		return failedCapabilityResultDetail(invocation, "context_resolve_failed", true, "visual identity context missing"), errors.New("visual identity context missing")
	}
	if status := stringValue(resolved.Visual.Data["status"]); status == "active" {
		return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed", Output: map[string]any{"session_id": stringValue(resolved.Visual.Data["active_session_id"]), "status": "already_active"}, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "visual_identity:" + invocation.CallID}, nil
	}
	sessionID, err := c.service.EnsureVisualIdentityInitializationWithPersona(ctx, invocation.Metadata.FluctlightID, visualIdentityTriggerType(invocation), invocation.SourceFactID, resolved.Persona.Data)
	if err != nil {
		return failedCapabilityResult(invocation, "visual_identity_initialization_failed", true), err
	}
	return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "accepted", Output: map[string]any{"session_id": sessionID, "status": "queued"}, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "visual_identity:" + sessionID}, nil
}
func (c visualIdentityInitializeCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResult(invocation, "visual_identity_unavailable", true), errors.New("visual identity unavailable")
	}
	if resolved.Visual == nil || resolved.Persona == nil {
		return failedCapabilityResultDetail(invocation, "context_resolve_failed", true, "visual identity context missing"), errors.New("visual identity context missing")
	}
	if status := stringValue(resolved.Visual.Data["status"]); status == "active" {
		return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed", Output: map[string]any{"session_id": stringValue(resolved.Visual.Data["active_session_id"]), "status": "already_active"}, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "visual_identity:" + invocation.CallID}, nil
	}
	sessionID, err := c.service.EnsureVisualIdentityInitializationWithPersonaTx(ctx, tx, invocation.Metadata.FluctlightID, visualIdentityTriggerType(invocation), invocation.SourceFactID, resolved.Persona.Data)
	if err != nil {
		return failedCapabilityResult(invocation, "visual_identity_initialization_failed", true), err
	}
	return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "accepted", Output: map[string]any{"session_id": sessionID, "status": "queued"}, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "visual_identity:" + sessionID}, nil
}

func visualIdentityTriggerType(invocation CapabilityInvocation) string {
	if invocation.Metadata.Surface == CapabilitySurfaceWakeUp {
		return "wakeup"
	}
	return "initialization"
}

func (c sceneEventCapability) Definition() CapabilityDefinition {
	return sceneCapabilityDefinition()
}
func (c sceneEventCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCurrentLife}
}
func (c sceneEventCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if c.service == nil {
		return invocation, errors.New("scene capability unavailable")
	}
	return c.service.prepareSceneCapability(ctx, invocation, resolved)
}
func (c sceneEventCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "scene_capability_unavailable", true, "scene capability is unavailable"), errors.New("scene capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applySceneCapability(ctx, invocation, resolved)
}
func (c sceneEventCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "scene_capability_unavailable", true, "scene capability is unavailable"), errors.New("scene capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applySceneCapabilityTx(ctx, tx, invocation, resolved)
}

func (c presenceEventCapability) Definition() CapabilityDefinition {
	return presenceCapabilityDefinition()
}
func (c presenceEventCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCurrentLife}
}
func (c presenceEventCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if c.service == nil {
		return invocation, errors.New("presence capability unavailable")
	}
	return c.service.preparePresenceCapability(ctx, invocation, resolved)
}
func (c presenceEventCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "presence_capability_unavailable", true, "presence capability is unavailable"), errors.New("presence capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyPresenceCapability(ctx, invocation, resolved)
}
func (c presenceEventCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "presence_capability_unavailable", true, "presence capability is unavailable"), errors.New("presence capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyPresenceCapabilityTx(ctx, tx, invocation, resolved)
}

func (c scheduleReplanCapability) Definition() CapabilityDefinition {
	d := scheduleReplanCapabilityDefinition()
	d.InputSchema = map[string]any{"type": "object", "additionalProperties": false, "required": []any{"intent"}, "properties": map[string]any{"intent": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000}, "go_now": scheduleGoNowSchema()}}
	d.RequiredContext = []ContextSlot{SlotSchedule, SlotCurrentLife, SlotAgency}
	return d
}
func (c scheduleReplanCapability) RequiredContext() []ContextSlot {
	return c.Definition().RequiredContext
}
func (c scheduleReplanCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if err := requireCapabilityContext(resolved, SlotSchedule, SlotCurrentLife, SlotAgency); err != nil {
		return invocation, err
	}
	var args map[string]any
	if err := json.Unmarshal(invocation.Arguments, &args); err != nil {
		return invocation, err
	}
	// A frozen/replayed invocation already contains the capability-local plan.
	// Do not call the planner a second time or produce a different replacement.
	if rawPlan, found, err := capabilityPreparedData(invocation, "schedule_plan"); err != nil {
		return invocation, err
	} else if found {
		if err := validatePreparedSchedulePlan(mapValue(rawPlan), args, resolved); err != nil {
			return invocation, newCapabilityError("schedule_replan_planner_failed", true, err)
		}
		return invocation, nil
	}
	if goNow := mapValue(args["go_now"]); len(goNow) > 0 {
		return c.prepareGoNow(invocation, resolved, args, goNow)
	}
	planner := c.planner
	if planner == nil {
		return invocation, newCapabilityError("schedule_replan_planner_failed", true, errors.New("schedule planner is not configured"))
	}
	timezone := stringValue(resolved.Life.Data["timezone"])
	if timezone == "" {
		timezone = stringValue(resolved.Schedule.Data["timezone"])
	}
	planned, err := planner.Plan(ctx, SchedulePlanInput{FluctlightID: invocation.Metadata.FluctlightID, OwnerRequest: ownerScheduleRequestFromContext(ctx), Intent: stringValue(args["intent"]), Schedule: resolved.Schedule.Data, CurrentLife: resolved.Life.Data, Agency: resolved.Agency.Data, SourceFactID: invocation.SourceFactID, Timezone: timezone})
	if err != nil {
		return invocation, newCapabilityError("schedule_replan_planner_failed", true, err)
	}
	if err := preserveScheduledActionPlans(planned, resolved.Schedule.Data); err != nil {
		return invocation, newCapabilityError("schedule_action_invalid", false, err)
	}
	planned["local_date"] = resolved.Schedule.Data["local_date"]
	planned["timezone"] = resolved.Schedule.Data["timezone"]
	planned["expected_revision"] = intValue(resolved.Schedule.Data["revision"])
	planned["completed_before"] = scheduleReplanCompletedBefore(resolved.Schedule.Data)
	planned["expected_life_context_revision"] = stringValue(resolved.Life.Data["context_revision"])
	planned["intent"] = stringValue(args["intent"])
	planned["evidence_refs"] = []any{invocation.SourceFactID}
	planned["idempotency_key"] = "tool:" + capabilityOperationID(invocation)
	if err := validatePreparedSchedulePlan(planned, args, resolved); err != nil {
		code := "schedule_replan_planner_failed"
		if errors.Is(err, ErrConflict) {
			code = "schedule_replan_revision_conflict"
		}
		return invocation, newCapabilityError(code, true, err)
	}
	return withCapabilityPreparedData(invocation, "schedule_plan", planned)
}

// prepareGoNow lays out "going now" without the planner (T-408).
func (c scheduleReplanCapability) prepareGoNow(invocation CapabilityInvocation, resolved CapabilityContext, args, goNow map[string]any) (CapabilityInvocation, error) {
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	if strings.TrimSpace(stringValue(goNow["place_id"])) == "" && strings.TrimSpace(stringValue(mapValue(goNow["new_place"])["name"])) == "" {
		// Starting something without going anywhere happens where she is:
		// the new item keeps the current place, so a shop's shelf (T-415)
		// and the place's photo prompt stay with her.
		if here := stringValue(resolved.Life.Data["place_id"]); here != "" {
			goNow = cloneMap(goNow)
			goNow["place_id"] = here
			if strings.TrimSpace(stringValue(goNow["location"])) == "" {
				goNow["location"] = truncateRunes(stringValue(resolved.Life.Data["location"]), 80)
			}
		}
	}
	planned, err := buildGoNowSchedulePlan(resolved.Schedule.Data, goNow, now())
	if err != nil {
		return invocation, newCapabilityError("schedule_go_now_invalid", false, err)
	}
	if err := preserveScheduledActionPlans(planned, resolved.Schedule.Data); err != nil {
		return invocation, newCapabilityError("schedule_action_invalid", false, err)
	}
	planned["local_date"] = resolved.Schedule.Data["local_date"]
	planned["timezone"] = resolved.Schedule.Data["timezone"]
	planned["expected_revision"] = intValue(resolved.Schedule.Data["revision"])
	planned["expected_life_context_revision"] = stringValue(resolved.Life.Data["context_revision"])
	planned["intent"] = stringValue(args["intent"])
	planned["go_now"] = true
	planned["evidence_refs"] = []any{invocation.SourceFactID}
	planned["idempotency_key"] = "tool:" + capabilityOperationID(invocation)
	if err := validatePreparedSchedulePlan(planned, args, resolved); err != nil {
		code := "schedule_go_now_invalid"
		if errors.Is(err, ErrConflict) {
			code = "schedule_replan_revision_conflict"
		}
		return invocation, newCapabilityError(code, true, err)
	}
	return withCapabilityPreparedData(invocation, "schedule_plan", planned)
}

func validatePreparedSchedulePlan(planned, arguments map[string]any, resolved CapabilityContext) error {
	if strings.TrimSpace(stringValue(planned["intent"])) == "" || strings.TrimSpace(stringValue(planned["intent"])) != strings.TrimSpace(stringValue(arguments["intent"])) {
		return newCapabilityError("schedule_plan_invalid", false, errors.New("prepared schedule intent does not match provider arguments"))
	}
	if len(arrayValue(planned["items"])) == 0 {
		return newCapabilityError("schedule_plan_invalid", false, errors.New("schedule planner returned no items"))
	}
	if strings.TrimSpace(stringValue(planned["expected_life_context_revision"])) == "" || stringValue(planned["expected_life_context_revision"]) != stringValue(resolved.Life.Data["context_revision"]) {
		return ErrConflict
	}
	for _, field := range []string{"local_date", "timezone", "completed_before", "expected_life_context_revision"} {
		if strings.TrimSpace(stringValue(planned[field])) == "" {
			return newCapabilityError("schedule_plan_invalid", false, fmt.Errorf("schedule planner field %s missing", field))
		}
	}
	policy, policyOK := planned["reschedule_policy"].(map[string]any)
	if intValue(planned["expected_revision"]) <= 0 || !policyOK || policy == nil {
		return newCapabilityError("schedule_plan_invalid", false, errors.New("schedule planner boundary fields missing"))
	}
	if resolved.Schedule == nil {
		return fmt.Errorf("%w: schedule context is missing", ErrContextResolve)
	}
	if expected := intValue(resolved.Schedule.Data["revision"]); expected > 0 && intValue(planned["expected_revision"]) != expected {
		return ErrConflict
	}
	if err := validateScheduleReplanItems(arrayValue(planned["items"])); err != nil {
		return newCapabilityError("schedule_plan_invalid", false, err)
	}
	return nil
}

func (c scheduleReplanCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	preparedPlan, found, err := capabilityPreparedData(invocation, "schedule_plan")
	if err != nil {
		return failedCapabilityResult(invocation, "invalid_arguments", false), err
	}
	if !found || len(arrayValue(mapValue(preparedPlan)["items"])) == 0 {
		prepared, err := c.Prepare(ctx, invocation, resolved)
		if err != nil {
			code, retryable := capabilityErrorInfo(err, "schedule_replan_planner_failed", true)
			return failedCapabilityResultDetail(invocation, code, retryable, err.Error()), err
		}
		invocation = prepared
	}
	if c.apply == nil {
		return failedCapabilityResultDetail(invocation, "schedule_replan_persist_failed", true, "schedule service is unavailable"), errors.New("schedule service is unavailable")
	}
	return c.apply(ctx, invocation)
}

func (c scheduleReplanCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	preparedPlan, found, err := capabilityPreparedData(invocation, "schedule_plan")
	if err != nil {
		return failedCapabilityResult(invocation, "invalid_arguments", false), err
	}
	if !found || len(arrayValue(mapValue(preparedPlan)["items"])) == 0 {
		return failedCapabilityResultDetail(invocation, "schedule_replan_planner_failed", true, "prepared schedule plan is required before transactional apply"), errors.New("prepared schedule plan is required")
	}
	if err := requireCapabilityContext(resolved, SlotSchedule, SlotCurrentLife, SlotAgency); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	if c.applyTx == nil {
		return failedCapabilityResultDetail(invocation, "schedule_replan_persist_failed", true, "schedule service is unavailable"), errors.New("schedule service is unavailable")
	}
	return c.applyTx(ctx, tx, invocation, resolved)
}

func (c memoryEventCapability) Definition() CapabilityDefinition {
	return memoryCapabilityDefinition()
}
func (c memoryEventCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCorePersona, SlotMemoryScope}
}
func (c memoryEventCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if c.service == nil {
		return invocation, errors.New("memory capability unavailable")
	}
	return c.service.prepareMemoryCapability(ctx, invocation, resolved)
}
func (c memoryEventCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "memory_capability_unavailable", true, "memory capability is unavailable"), errors.New("memory capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCorePersona, SlotMemoryScope); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyMemoryCapability(ctx, invocation, resolved)
}

func (c memoryEventCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "memory_capability_unavailable", true, "memory capability is unavailable"), errors.New("memory capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotCorePersona, SlotMemoryScope); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyMemoryCapabilityTx(ctx, tx, invocation, resolved)
}

func (c activeMemoryEventCapability) Definition() CapabilityDefinition {
	return activeMemoryEventCapabilityDefinition()
}
func (c activeMemoryEventCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotMemoryScope, SlotCurrentLife}
}
func (c activeMemoryEventCapability) Prepare(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityInvocation, error) {
	if c.service == nil {
		return invocation, errors.New("active memory capability unavailable")
	}
	return c.service.prepareActiveMemoryCapability(ctx, invocation, resolved)
}
func (c activeMemoryEventCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "active_memory_capability_unavailable", true, "active memory capability is unavailable"), errors.New("active memory capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotMemoryScope, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyActiveMemoryCapability(ctx, invocation, resolved)
}
func (c activeMemoryEventCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "active_memory_capability_unavailable", true, "active memory capability is unavailable"), errors.New("active memory capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotMemoryScope, SlotCurrentLife); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.applyActiveMemoryCapabilityTx(ctx, tx, invocation, resolved)
}

func (c memoryRecallCapability) Definition() CapabilityDefinition {
	return memoryRecallCapabilityDefinition()
}
func (c memoryRecallCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotMemoryScope}
}
func (c memoryRecallCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "memory_recall_unavailable", true, "memory recall is unavailable"), errors.New("memory recall unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotMemoryScope); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	args, err := capabilityExecutionArguments(invocation, memoryRecallCapabilityDefinition())
	if err != nil {
		return failedCapabilityResult(invocation, "invalid_arguments", false), err
	}
	viewers := decisionServiceRefValues(resolved.Memory.Data["viewer_actor_ids"])
	request := MemoryRecallRequest{
		AuthorizationActorID: stringValue(resolved.Memory.Data["owner_actor_id"]), FluctlightID: invocation.Metadata.FluctlightID,
		ConversationID: invocation.Metadata.ConversationID, ViewerActorIDs: viewers, SpeakerActorID: invocation.Metadata.SubjectActorID,
		ConversationMode: MemoryConversationScopeMode(stringValue(resolved.Memory.Data["conversation_mode"])),
		ActiveProfileID:  stringValue(resolved.Memory.Data["active_profile_id"]), Intent: stringValue(args["intent"]),
	}
	items, truncated, err := c.service.Recall(ctx, request)
	if err != nil {
		return failedCapabilityResultDetail(invocation, "memory_recall_failed", true, err.Error()), err
	}
	state := "found"
	if len(items) == 0 {
		state = "no_match"
	}
	output := map[string]any{"items": items, "count": len(items), "truncated": truncated, "state": state}
	return CapabilityResult{CallID: invocation.CallID, CapabilityName: invocation.CapabilityName, Status: "completed", Output: output, ProviderRequestID: invocation.ProviderRequestID, CorrelationID: "memory-recall:" + stableDigest(invocation.CallID)}, nil
}

func (c affectEventCapability) Definition() CapabilityDefinition {
	return affectEventCapabilityDefinition()
}
func (c affectEventCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCurrentState}
}
func (c affectEventCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if err := requireCapabilityContext(resolved, SlotCurrentState); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return (&affectEventService{service: c.service}).execute(ctx, invocation, resolved)
}

func (c affectEventCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if err := requireCapabilityContext(resolved, SlotCurrentState); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return (&affectEventService{service: c.service}).executeTx(ctx, tx, invocation, resolved)
}

func (c relationshipLookupCapability) Definition() CapabilityDefinition {
	return relationshipLookupCapabilityDefinition()
}
func (c relationshipLookupCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotRelationshipScope}
}

// ValidateCandidate authorizes relationship.lookup against the frozen
// relationship scope before the Judge. It deliberately has no access to the
// service or App: resolving actor aliases and checking the allowlist must use
// only the snapshot that Core already captured for this candidate. The actual
// relationship row lookup remains winner-only Execute work.
func (c relationshipLookupCapability) ValidateCandidate(_ context.Context, invocation CapabilityInvocation, resolved CapabilityContext) error {
	if resolved.Relation == nil {
		return fmt.Errorf("%w: relationship scope is missing", ErrContextResolve)
	}
	var args map[string]any
	if err := json.Unmarshal(invocation.Arguments, &args); err != nil || args == nil {
		return fmt.Errorf("%w: relationship lookup arguments must be an object", ErrInvalidArguments)
	}
	target := strings.TrimSpace(stringValue(args["target_actor_id"]))
	if target == "" {
		return fmt.Errorf("%w: relationship lookup target is required", ErrInvalidArguments)
	}
	// Alias resolution is intentionally a lookup in a frozen, explicit map. An
	// unknown alias is left untouched and will fail the allowlist check; there is
	// no DB fallback on the Judge path.
	canonical, _, targetErr := resolveRelationshipTargetFromScope(resolved.Relation, target)
	if targetErr != nil {
		return fmt.Errorf("%w: %v", ErrUnauthorized, targetErr)
	}
	target = canonical
	if !resolved.Relation.Allows(target) {
		return fmt.Errorf("%w: relationship lookup target %q is outside the frozen scope", ErrUnauthorized, target)
	}
	return nil
}

func (c relationshipLookupCapability) Execute(ctx context.Context, invocation CapabilityInvocation, resolved CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "relationship_capability_unavailable", true, "relationship capability is unavailable"), errors.New("relationship capability unavailable")
	}
	if err := requireCapabilityContext(resolved, SlotRelationshipScope); err != nil {
		return failedCapabilityResult(invocation, "context_resolve_failed", true), err
	}
	return c.service.execute(ctx, invocation, resolved)
}

func (c capabilityRequestCapability) Definition() CapabilityDefinition {
	return capabilityRequestDefinition()
}
func (c capabilityRequestCapability) RequiredContext() []ContextSlot { return nil }
func (c capabilityRequestCapability) Execute(ctx context.Context, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "capability_request_unavailable", true, "capability request service is unavailable"), errors.New("capability request service unavailable")
	}
	return c.service.execute(ctx, invocation)
}
func (c capabilityRequestCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, invocation CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	if c.service == nil {
		return failedCapabilityResultDetail(invocation, "capability_request_unavailable", true, "capability request service is unavailable"), errors.New("capability request service unavailable")
	}
	return c.service.executeWith(ctx, tx, invocation)
}

func (a *App) preflightImageCapability(ctx context.Context) error {
	config, err := a.runtimeValue(ctx, "media.comfyui")
	if err != nil {
		return imageProviderUnavailable(err)
	}
	_, _, err = comfyConfig(config)
	return err
}

func (a *App) preflightImageCapabilityTx(ctx context.Context, tx pgx.Tx) error {
	var raw string
	if err := tx.QueryRow(ctx, `SELECT value_json FROM public.runtime_settings WHERE key='media.comfyui'`).Scan(&raw); err != nil {
		return imageProviderUnavailable(err)
	}
	var config map[string]any
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return err
	}
	_, _, err := comfyConfig(config)
	return err
}

func requireCapabilityContext(resolved CapabilityContext, slots ...ContextSlot) error {
	for _, slot := range slots {
		if !resolved.Has(slot) {
			return fmt.Errorf("%w: required context slot %q missing", ErrContextResolve, slot)
		}
	}
	return nil
}

func mediaInvocationIdentity(invocation CapabilityInvocation) (string, string, string) {
	base := invocation.Metadata.FluctlightID + ":" + invocation.CapabilityName + ":" + capabilityOperationID(invocation)
	return "media_intent_" + stableDigest(base), "media_workflow_" + stableDigest(base), "media_request_" + stableDigest(base)
}

func publicationCapabilityError(err error, fallback string) (string, bool) {
	if code, retryable := capabilityErrorInfo(err, "", false); code != "" {
		return code, retryable
	}
	switch {
	case errors.Is(err, ErrLifeContextStale):
		return "life_context_stale", false
	case errors.Is(err, ErrReplyAlreadyPublished):
		return "reply_already_published", false
	case errors.Is(err, ErrUnauthorized):
		return "tool_target_unauthorized", false
	case errors.Is(err, ErrNotFound):
		return "tool_target_not_found", false
	case errors.Is(err, ErrInvalidArguments):
		return "invalid_arguments", false
	case errors.Is(err, ErrConflict):
		return "operation_id_conflict", false
	default:
		return fallback, true
	}
}

func firstInt(value any, fallback int) int {
	if n := intValue(value); n != 0 {
		return n
	}
	return fallback
}
