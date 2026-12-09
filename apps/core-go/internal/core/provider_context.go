package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ProviderContextSurface names the operation-owned Provider egress policy.
// ContextProjection is deliberately broader because Core needs its complete
// read model for validation, replay and capability execution. A surface is the
// final semantic allowlist used to build Working Memory and the wire prompt.
type ProviderContextSurface string

const (
	ProviderContextSurfaceDefault          ProviderContextSurface = "default"
	ProviderContextSurfaceMomentReply      ProviderContextSurface = "moment_reply"
	ProviderContextSurfaceConversationMain ProviderContextSurface = "conversation_main"
	ProviderContextSurfaceTakeoverReply    ProviderContextSurface = "takeover_reply"
	ProviderContextSurfacePersistentSwitch ProviderContextSurface = "persistent_switch_assessment"
	ProviderContextSurfaceWakeUp           ProviderContextSurface = "wake_up"
	ProviderContextSurfaceDailyReview      ProviderContextSurface = "daily_review"
	ProviderContextSurfaceNativeCognition  ProviderContextSurface = "native_cognition"
	ProviderContextSurfaceReflection       ProviderContextSurface = "reflection"
	ProviderContextSurfaceGoalEvaluation   ProviderContextSurface = "goal_evaluation"
)

type providerStableTaskContextKey struct{}

// withProviderStableTaskContext attaches operation-owned facts that change
// more slowly than the request's clock, transient state, and evidence. The
// value remains user-level task context; the prompt assembler never promotes
// it into System policy.
func withProviderStableTaskContext(ctx context.Context, value map[string]any) context.Context {
	if ctx == nil || len(value) == 0 {
		return ctx
	}
	return context.WithValue(ctx, providerStableTaskContextKey{}, cloneMap(value))
}

func providerStableTaskContext(ctx context.Context) map[string]any {
	if ctx == nil {
		return nil
	}
	value, _ := ctx.Value(providerStableTaskContextKey{}).(map[string]any)
	return cloneMap(value)
}

func providerContextSurfaceForSchema(schemaName string) ProviderContextSurface {
	switch strings.TrimSpace(schemaName) {
	case "conversation_turn_response":
		return ProviderContextSurfaceConversationMain
	case "takeover_reply_response":
		return ProviderContextSurfaceTakeoverReply
	case "persistent_switch_assessment":
		return ProviderContextSurfacePersistentSwitch
	case "wake_up_response":
		return ProviderContextSurfaceWakeUp
	case "daily_review_response":
		return ProviderContextSurfaceDailyReview
	case "native_cognition_response":
		return ProviderContextSurfaceNativeCognition
	case "goal_evaluation_v1":
		return ProviderContextSurfaceGoalEvaluation
	case "reflection_proposal_v2":
		return ProviderContextSurfaceReflection
	default:
		return ProviderContextSurfaceDefault
	}
}

func (a *App) assembleProjectionPrompt(ctx context.Context, projection ContextProjection, role string, operationRules []string, currentInput string, definitions []CapabilityDefinition, schemaName string, schema map[string]any) (PromptAssemblyResult, ContextProjection, error) {
	return a.assembleProjectionPromptForSurface(ctx, providerContextSurfaceForSchema(schemaName), projection, role, operationRules, currentInput, definitions, schemaName, schema)
}

func (a *App) assembleProjectionPromptForSurface(ctx context.Context, surface ProviderContextSurface, projection ContextProjection, role string, operationRules []string, currentInput string, definitions []CapabilityDefinition, schemaName string, schema map[string]any) (PromptAssemblyResult, ContextProjection, error) {
	if a == nil || a.DB == nil || a.Provider == nil {
		return PromptAssemblyResult{}, projection, errors.New("prompt_assembler_dependencies_missing")
	}
	if config, version, _, readErr := a.systemOneService().Settings.Read(ctx); readErr == nil && config.Enabled {
		ctx = decision.WithStageBudget(ctx, time.Duration(config.BudgetMS)*time.Millisecond)

		if config.Allows("context.select") {
			projection.SystemOneContextSelected = true
			projection.SystemOneContextVersion = version
		}
	}
	if surface != ProviderContextSurfaceDefault && len(definitions) > 0 {
		agentID, _ := formalAgentForSchema(schemaName)
		selectedCtx, _, selectionErr := a.prepareSystemOneTools(ctx, ADKStructuredTaskInput{AgentID: agentID, Definitions: definitions, Prompt: PromptAssemblyResult{Messages: []map[string]any{{"role": "user", "content": currentInput}}}, Capability: &ADKCapabilityRequest{Projection: projection, Surface: capabilitySurfaceForProviderSurface(surface)}})
		if selectionErr != nil {
			return PromptAssemblyResult{}, projection, selectionErr
		}
		ctx = selectedCtx
		if selection := systemOneSelection(ctx); selection != nil {
			projection.SystemOneTools = selection
			definitions, selectionErr = selection.definitions(ctx)
			if selectionErr != nil {
				return PromptAssemblyResult{}, projection, selectionErr
			}
		}
	}
	assignmentCtx := ctx
	if agent, ok := agentModelRouteForSchema(schemaName); ok {
		assignmentCtx = withAgentModelRoute(ctx, agent, schemaName)
	}
	assignment, err := a.Provider.assignment(assignmentCtx, role)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	activeResult := ActiveMemoryRetrievalResult{Items: projection.ActiveMemories, Trace: projection.ActiveMemoryTrace}
	if activeResult.Items == nil {
		activeResult, err = a.retrieveActiveMemories(ctx, ActiveMemoryQuery{
			AuthorizationActorID: projection.OwnerActorID, OwnerFluctlightID: projection.FluctlightID,
			ConversationID: projection.ConversationID, Cue: currentInput, At: a.now().UTC(), Limit: activeMemoryResultLimit,
		})
		if err != nil {
			return PromptAssemblyResult{}, projection, err
		}
	}
	if err := addActiveMemoryReferences(&projection.ReferenceIndex, activeResult.Items); err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	a.recordContextReferenceCapacity(ctx, projection, "prompt_assembly")
	var summaries []map[string]any
	var summaryTrace ConversationSummaryRetrievalTrace
	if strings.TrimSpace(projection.ConversationID) != "" && providerContextSurfaceAllowsSummaries(surface) {
		summaryResult, summaryErr := a.retrieveRuntimeSummary(ctx, ConversationSummaryQuery{
			AuthorizationActorID: projection.OwnerActorID, FluctlightID: projection.FluctlightID,
			ConversationID: projection.ConversationID, Limit: conversationSummaryMaxResults, MaxRunes: 2048,
		}, projection.RecentMessages)
		if summaryErr != nil {
			return PromptAssemblyResult{}, projection, summaryErr
		}
		summaries = summaryResult.Items
		summaryTrace = summaryResult.Trace
	}
	if surface == ProviderContextSurfaceFactOnlyCognition {
		if run := replyRunFromContext(ctx); run != nil && run.Settings.Mode == "fact_only" {
			projection = privateTextChatProjection(projection)
			at, parseErr := time.Parse(time.RFC3339Nano, projection.AsOf)
			if parseErr != nil {
				return PromptAssemblyResult{}, projection, parseErr
			}
			coFacts, readErr := readActorFactsWith(ctx, a.DB.Pool(), projection.FluctlightID, stringValue(projection.CurrentSpeaker["actor_id"]), at, false, 2, "co_located")
			if readErr != nil {
				return PromptAssemblyResult{}, projection, readErr
			}
			projection.ActorFacts = appendPrivateCoFacts(projection.ActorFacts, coFacts)
			if err := enrichPrivateCommunicationFacts(ctx, a.DB.Pool(), projection.FluctlightID, stringValue(projection.CurrentSpeaker["actor_id"]), projection.ActorFacts); err != nil {
				return PromptAssemblyResult{}, projection, err
			}
		}
		if err := a.backfillFactOnlyHistory(ctx, &projection); err != nil {
			return PromptAssemblyResult{}, projection, err
		}
	}
	includeRelationshipInfluences := false
	if run := replyRunFromContext(ctx); run != nil && run.Settings.Mode == "direct" && surface == ProviderContextSurfaceConversationMain {
		includeRelationshipInfluences = true
	}
	workingInput := workingMemoryInputForSurface(projection, surface, activeResult.Items, summaries, includeRelationshipInfluences)
	contextSelection := a.startSystemOneContextSelection(ctx, projection, surface, currentInput, workingInput)
	defer contextSelection.cancel()
	policy, err := promptBudgetPolicyForAssignment(assignment)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	compiled, err := a.loadCompiledWorkingPersona(ctx, projection)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	workingInput, err = contextSelection.wait(ctx)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	workingPolicy := DefaultWorkingMemoryPolicy()
	workingPolicy, err = reserveRequiredWorkingMemory(workingInput, workingPolicy, policy.MaxInputTokens)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	workingMemory, err := ResolveWorkingMemory(workingInput, workingPolicy)
	if err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	if err := a.attachDailyMemoryMessageRefs(ctx, projection, &workingMemory); err != nil {
		return PromptAssemblyResult{}, projection, err
	}
	composer, composerErr := NewPromptComposer(policy)
	if composerErr != nil {
		return PromptAssemblyResult{}, projection, composerErr
	}
	workingPersona := renderCompiledWorkingPersona(compiled)
	systemPersona := systemPersonaForProjectionWithWorking(projection, schemaName, workingPersona)
	if schemaName == "goal_evaluation_v1" {
		// This read-only evaluator selects actors/objects through its frozen
		// short-ref binding; persona switching identifiers are not its inputs.
		systemPersona = mapValue(goalEvaluationPersonaSemantics(systemPersona))
	}
	result, err := composer.ComposeAssembly(PromptAssemblyInput{
		Surface: surface, Role: role, OperationRules: operationRules, CorePersona: systemPersona,
		StableTaskContext: providerStableTaskContext(ctx), WorkingMemory: workingMemory, CurrentInput: currentInput, Tools: RenderCapabilityTools(definitions),
		ResponseFormat: providerResponseFormatForSchema(role, schemaName, schema), Policy: policy,
	})
	if err == nil {
		result.providerBinding = &promptProviderBinding{role: role, assignment: assignment}
		latestSummarySequence := 0
		for _, summary := range summaries {
			latestSummarySequence = max(latestSummarySequence, intValue(summary["to_sequence"]))
		}
		result.Diagnostics = map[string]any{
			"fluctlight_id": projection.FluctlightID, "conversation_id": projection.ConversationID,
			"working_persona": map[string]any{"profile_id": compiled.ProfileID, "source_revision": compiled.SourceRevision, "source_hash_prefix": compiled.SourceHash[:12], "overlay_revision": compiled.OverlayRevision, "rules_version": compiled.RulesVersion, "cache_hit": false},
			"prompt_budget":   result.Trace, "working_memory": workingMemory.Trace,
			"active_memory": activeResult.Trace, "long_term_memory": projection.MemoryRetrievalTrace,
			"resident_memory": projection.ResidentMemoryTrace, "resident_budget_tokens": workingPolicy.ResidentTokens,
			"conversation_summary": summaryTrace,
			"history_coverage":     map[string]any{"summary_count": len(summaries), "latest_summary_sequence": latestSummarySequence, "raw_fetched": len(projection.RecentMessages), "raw_candidates": len(workingInput.RecentMessages)},
		}
		if surface == ProviderContextSurfaceFactOnlyCognition {
			view := factOnlyContextFacts(projection, true)
			view.Selection["memory"] = factOnlyMemoryCandidates(projection, activeResult.Items, summaries, true).Diagnostics
			result.Diagnostics["context_view"] = view.Selection
		}
	}
	return result, projection, err
}

func workingMemoryInputFromProjection(projection ContextProjection, active, summaries []map[string]any) WorkingMemoryInput {
	return workingMemoryInputFromProjectionForSurface(projection, ProviderContextSurfaceDefault, active, summaries)
}

func workingMemoryInputFromProjectionForSurface(projection ContextProjection, surface ProviderContextSurface, active, summaries []map[string]any) WorkingMemoryInput {
	return workingMemoryInputForSurface(projection, surface, active, summaries, false)
}

func workingMemoryInputForSurface(projection ContextProjection, surface ProviderContextSurface, active, summaries []map[string]any, includeRelationshipInfluences bool) WorkingMemoryInput {
	if surface == ProviderContextSurfaceFactOnlyCognition {
		return factOnlyCognitionMemoryInput(projection, active, summaries)
	}
	compact := compactCognitionContextForSurface(projection, surface)
	if includeRelationshipInfluences && surface == ProviderContextSurfaceConversationMain {
		if relationships := compactRelationshipsForSurface(projection.Relationships, projection.Actors, projection.ReferenceIndex, surface, true); len(relationships) > 0 {
			compact["relationships"] = relationships
		}
	}
	compact["time_view"] = projectionTimeView(projection)
	if len(projection.CommunicationState) > 0 {
		compact["communication_state"] = projection.CommunicationState
	}
	if facts := compactActorBackground(projection); len(facts) > 0 {
		compact["actor_background"] = facts
	}
	if surface == ProviderContextSurfaceConversationMain && projection.Wardrobe != nil {
		compact["wardrobe"] = projection.Wardrobe
	}
	if surface == ProviderContextSurfaceConversationMain && len(projection.SharedExperiences) > 0 {
		compact["shared_experiences"] = projection.SharedExperiences
	}
	refIndex := projection.ReferenceIndex
	if surface == ProviderContextSurfacePersistentSwitch || surface == ProviderContextSurfaceReflection || surface == ProviderContextSurfaceGoalEvaluation || surface == ProviderContextSurfaceDefault {
		refIndex = ContextReferenceIndex{}
	}
	// Persona material belongs to the System Persona (the Working Persona).
	// Repeating it in the runtime context gave the model two copies of the same
	// persona to reconcile.
	for _, key := range []string{"core_persona", "memories", "recent_messages", "effective_persona", "personality_system"} {
		delete(compact, key)
	}
	input := WorkingMemoryInput{}
	keys := make([]string, 0, len(compact))
	for key := range compact {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := compact[key]
		priority := 50
		if key == "schedule" || key == "presence" || key == "relationships" {
			priority = 100
		}
		critical := surface == ProviderContextSurfaceConversationMain || surface == ProviderContextSurfaceWakeUp || surface == ProviderContextSurfaceNativeCognition || surface == ProviderContextSurfaceDailyReview
		switch key {
		case "actor_background", "time_view":
			priority = 135
		case "goals", "intentions", "goal_policy":
			priority = 128
		case "current_state":
			priority = 130
		case "self_actor":
			priority = 125
		case "current_speaker":
			priority = 120
		default:
			critical = false
		}
		encoded := value
		if key != "goals" && key != "related_goals" {
			encoded = providerEncodeContextRefs(value, refIndex)
		}
		// Goal refs are not shortenable; nested fields belong to Goal data, not
		// to the reference codec, even when their names end in _ref.
		input.RuntimeFacts = append(input.RuntimeFacts, PromptFragment{Kind: PromptFragmentRuntimeFact, Priority: priority, Required: critical, Content: map[string]any{"kind": key, "value": encoded}, SourceRefs: []string{"runtime:" + key}})
	}
	for _, item := range compactActiveMemoriesForSurface(active, surface, projection.ReferenceIndex) {
		cleaned := mapValue(cleanPromptValue(item))
		if len(cleaned) > 0 {
			input.ActiveCandidates = append(input.ActiveCandidates, PromptFragment{Kind: PromptFragmentActiveMemory, Priority: int(numberOrZero(cleaned["importance"]) * 100), Content: providerEncodeContextRefs(cleaned, refIndex), SourceRefs: promptItemSourceRefs(cleaned, "active")})
		}
	}
	for _, item := range compactMemoriesForProfileForSurface(projection.Memories, stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"]), surface, projection.ReferenceIndex) {
		cleaned := mapValue(cleanPromptValue(item))
		if len(cleaned) > 0 {
			input.RetrievedMemories = append(input.RetrievedMemories, PromptFragment{Kind: PromptFragmentRetrievedMemory, Priority: int(numberOrZero(cleaned["importance"]) * 100), Content: providerEncodeContextRefs(cleaned, refIndex), SourceRefs: promptItemSourceRefs(cleaned, "memory")})
		}
	}
	for _, item := range compactMemoriesForProfileForSurface(projection.ResidentMemories, stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"]), surface, projection.ReferenceIndex) {
		cleaned := mapValue(cleanPromptValue(item))
		if len(cleaned) > 0 {
			input.ResidentCandidates = append(input.ResidentCandidates, PromptFragment{Kind: PromptFragmentResidentMemory, Priority: int(numberOrZero(cleaned["importance"]) * 100), Content: providerEncodeContextRefs(cleaned, refIndex), SourceRefs: promptItemSourceRefs(cleaned, "resident")})
		}
	}
	if providerContextSurfaceAllowsSummaries(surface) {
		for _, item := range summaries {
			compact := compactSummaryForSurface(item, surface)
			if len(compact) == 0 {
				continue
			}
			sourceRefs := promptItemSourceRefs(compact, "summary")
			for _, raw := range arrayValue(item["source_message_refs"]) {
				if ref := strings.TrimSpace(stringValue(raw)); strings.HasPrefix(ref, "message:") {
					sourceRefs = append(sourceRefs, ref)
				}
			}
			input.Summaries = append(input.Summaries, PromptFragment{Kind: PromptFragmentSummary, Required: item["required"] == true, Priority: intValue(item["to_sequence"]), Content: compact, SourceRefs: sourceRefs})
		}
	}
	if providerContextSurfaceAllowsRecentHistory(surface) {
		input.RecentMessages = recentPromptFragmentsForSurface(projection, surface)
	}
	return input
}

func providerContextSurfaceAllowsRecentHistory(surface ProviderContextSurface) bool {
	switch surface {
	case ProviderContextSurfaceConversationMain, ProviderContextSurfaceTakeoverReply,
		ProviderContextSurfaceFactOnlyCognition, ProviderContextSurfaceFactOnlyReply,
		ProviderContextSurfaceWakeUp, ProviderContextSurfacePersistentSwitch:
		return true
	default:
		return false
	}
}

func providerContextSurfaceAllowsSummaries(surface ProviderContextSurface) bool {
	return providerContextSurfaceAllowsRecentHistory(surface)
}

func promptItemSourceRefs(item map[string]any, fallback string) []string {
	if ref := strings.TrimSpace(stringValue(item["ref"])); ref != "" {
		return []string{ref}
	}
	return []string{fallback + ":" + stableDigest(jsonString(item))}
}

func recentPromptFragments(projection ContextProjection) []PromptFragment {
	return recentPromptFragmentsForSurface(projection, ProviderContextSurfaceDefault)
}

func recentPromptFragmentsForSurface(projection ContextProjection, surface ProviderContextSurface) []PromptFragment {
	skipIndex := currentInputRecentMessageIndex(projection.RecentMessages, projection.CurrentUserText)
	defaultTz := canonicalTimezone(stringValue(projection.LifeContext["timezone"]))
	if defaultTz == "" {
		defaultTz = "Asia/Shanghai"
	}
	result := make([]PromptFragment, 0, len(projection.RecentMessages))
	for index, message := range projection.RecentMessages {
		if index == skipIndex {
			continue
		}
		role := strings.TrimSpace(stringValue(message["kind"]))
		if role != "user" && role != "assistant" {
			continue
		}
		content, _ := message["text"].(string)
		if strings.TrimSpace(content) == "" {
			continue
		}
		msgTz := defaultTz
		stamp := formatMessageTimeWithTimezone(stringValue(message["created_at"]), msgTz)
		sender := "actor_self"
		if role == "user" {
			sender = "actor_user"
		}
		if actor := actorRefForID(projection.Actors, stringValue(message["author_actor_id"])); len(actor) > 0 {
			if stringValue(actor["type"]) == "human" {
				sender = firstString(actor["ref"], "actor:"+stableDigest(stringValue(message["author_actor_id"]))[:12])
			} else if display := stringValue(compactActorForSurface(actor)["display_name"]); display != "" {
				sender = display
			}
		}
		if surface != ProviderContextSurfaceWakeUp && (stamp != "" || sender != "") {
			content = fmt.Sprintf("[sender=%s time=%s]\n%s", sender, stamp, content)
		}
		ref := "message:" + stringValue(message["id"])
		if ref == "message:" {
			ref += stableDigest(jsonString(message))
		}
		groupKey := strings.TrimSpace(stringValue(message["turn_id"]))
		if groupKey == "" {
			groupKey = "sequence-pair:" + fmt.Sprint((intValue(message["sequence"])+1)/2)
		}
		providerMessage := map[string]any{"role": role, "content": content}
		if surface == ProviderContextSurfaceWakeUp {
			providerMessage["sender"] = sender
			providerMessage["source_kind"] = "conversation_message"
			if stamp != "" {
				providerMessage["occurred_at"] = stamp
			}
		}
		result = append(result, PromptFragment{Kind: PromptFragmentRecentMessage, Priority: index, Content: providerMessage, SourceRefs: []string{ref}, GroupKey: groupKey})
	}
	return result
}

func currentInputRecentMessageIndex(messages []map[string]any, currentUserText string) int {
	currentUserText = strings.TrimSpace(currentUserText)
	if currentUserText == "" || len(messages) == 0 {
		return -1
	}
	lastUser := -1
	for index := len(messages) - 1; index >= 0; index-- {
		if stringValue(messages[index]["kind"]) == "user" {
			lastUser = index
			break
		}
	}
	if lastUser < 0 || strings.TrimSpace(stringValue(messages[lastUser]["text"])) != currentUserText {
		return -1
	}
	if lastUser == len(messages)-1 {
		return lastUser
	}
	// A conversation.reply Tool may already have committed one or more assistant
	// messages for this turn before the next physical model decision. The user
	// row remains the current input in that case even though it is not the final
	// history row. Require an explicit shared turn ID so an older repeated phrase
	// is never mistaken for the current input.
	turnID := strings.TrimSpace(stringValue(messages[lastUser]["turn_id"]))
	if turnID == "" {
		return -1
	}
	for index := lastUser + 1; index < len(messages); index++ {
		if stringValue(messages[index]["kind"]) != "assistant" || strings.TrimSpace(stringValue(messages[index]["turn_id"])) != turnID {
			return -1
		}
	}
	return lastUser
}

// compactCognitionContext is the Provider-facing projection of a full
// ContextProjection. The full projection remains the durable/replayable
// internal value; this DTO keeps the semantic three-layer context, bounded
// visual identity facts, and non-empty evidence collections needed by the
// current operation.
//
// In particular, capability definitions are intentionally absent here. Calls
// that can execute capabilities already send the authoritative native `tools`
// catalog separately in the Provider request. Sending the same schemas inside
// user content needlessly doubles prompt size and gives the model two copies
// of the contract to reconcile.
func compactCognitionContext(projection ContextProjection) map[string]any {
	activeProfileID := stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"])
	profileRelationships := selectActiveProfileRelationships(projection.Relationships, activeProfileID)
	profileGoals := filterActiveProfileRows(projection.Goals, activeProfileID)
	profileIntentions := filterActiveProfileRows(projection.Intentions, activeProfileID)
	result := map[string]any{
		"core_persona":  compactCorePersona(projection),
		"current_state": compactCurrentState(projection),
	}
	if self := compactActorRef(projection.SelfActor); len(self) > 0 {
		result["self_actor"] = self
	}
	if system := compactPersonalitySystem(projection.PersonalitySystem, projection.PersonalityRuntime); len(system) > 0 {
		result["personality_system"] = system
	}
	if effective := compactEffectivePersonaForProvider(projection.EffectivePersona); len(effective) > 0 {
		result["effective_persona"] = effective
	}
	if speaker := compactActorRef(projection.CurrentSpeaker); len(speaker) > 0 {
		result["current_speaker"] = speaker
	}
	if actors := compactActorRefs(projection.Actors); len(actors) > 0 {
		result["actors"] = actors
	}
	if len(projection.RecentMessages) > 0 {
		if recent := compactRecentMessagesForActors(projection.RecentMessages, projection.CurrentUserText, projection.Actors); len(recent) > 0 {
			result["recent_messages"] = recent
		}
	}
	if len(projection.DevelopingSelf) > 0 {
		result["developing_self"] = compactDevelopingSelf(projection.DevelopingSelf)
	}
	if len(projection.Memories) > 0 {
		result["memories"] = compactMemoriesForProfile(projection.Memories, stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"]))
	}
	if len(profileRelationships) > 0 {
		result["relationships"] = compactRelationships(profileRelationships, projection.Actors)
	}
	if len(projection.Hypotheses) > 0 {
		result["hypotheses"] = projection.Hypotheses
	}
	if len(projection.DriveSlots) > 0 {
		if drives := compactDriveSlotsForProvider(projection.DriveSlots); len(drives) > 0 {
			result["drive_slots"] = drives
		}
	}
	if len(projection.PreferenceSlots) > 0 {
		result["preference_slots"] = projection.PreferenceSlots
	}
	if len(projection.TriggerPreferences) > 0 {
		result["trigger_preferences"] = projection.TriggerPreferences
	}
	if len(projection.VisualIdentity) > 0 {
		if visualIdentity := compactVisualIdentity(projection.VisualIdentity); len(visualIdentity) > 0 {
			result["visual_identity"] = visualIdentity
		}
	}
	if schedule := compactScheduleForProvider(projection.Schedule); len(schedule) > 0 {
		result["schedule"] = schedule
	}
	if len(projection.Presence) > 0 {
		if presence := compactPresenceForProvider(projection.Presence); len(presence) > 0 {
			result["presence"] = presence
		}
	}
	if goals := compactProviderGoalsForActors(profileGoals, projection.Actors); len(goals) > 0 {
		result["goals"] = goals
	}
	if intentions := compactProviderIntentions(profileIntentions); len(intentions) > 0 {
		result["intentions"] = intentions
	}
	// Full Outcome authority remains Core-only. This is a physically separate,
	// field-level allowlist projection: no text, raw expected/observed payload,
	// entity ID, reference index, evidence body, provenance, or runtime identity
	// can cross the Provider boundary.
	if outcomes := compactRecentActionOutcomes(projection.RecentOutcomes); len(outcomes) > 0 {
		result["recent_outcomes"] = outcomes
	}
	cleaned := stripProviderContextMetadata(result).(map[string]any)
	// Current State is already explicitly allowlisted by its compactors. Restore
	// that safe shape after the generic metadata filter so authoritative life
	// source, opaque refs and expected revisions are not mistaken for storage
	// metadata and removed from the Provider decision context.
	cleaned["current_state"] = compactCurrentState(projection)
	if outcomes := compactRecentActionOutcomes(projection.RecentOutcomes); len(outcomes) > 0 {
		cleaned["recent_outcomes"] = outcomes
	}
	// `status` is storage metadata for most projections, but it is semantic
	// input for schedule.replan: the model must be able to carry the current
	// item's planned/completed state into a replacement schedule. Restore only
	// the already-sanitized schedule DTO; it contains no persistence IDs.
	if schedule := compactScheduleForProvider(projection.Schedule); len(schedule) > 0 {
		cleaned["schedule"] = schedule
	}
	return cleaned
}

func surfaceAllowsEntityRef(surface ProviderContextSurface, kind ContextReferenceKind) bool {
	if surface == ProviderContextSurfaceConversationMain || surface == ProviderContextSurfaceTakeoverReply {
		return kind == ContextReferenceGoal || kind == ContextReferenceMemory || kind == ContextReferenceActiveMemory || kind == ContextReferenceLifeContext
	}
	return true
}

func cleanPromptValue(v any) any {
	switch typed := v.(type) {
	case float64:
		return math.Round(typed*100) / 100
	case float32:
		return float32(math.Round(float64(typed)*100) / 100)
	case map[string]any:
		result := make(map[string]any, len(typed))
		for k, val := range typed {
			cleaned := cleanPromptValue(val)
			if cleaned != nil && cleaned != "" {
				result[k] = cleaned
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case []any:
		result := make([]any, 0, len(typed))
		for _, item := range typed {
			cleaned := cleanPromptValue(item)
			if cleaned != nil && cleaned != "" {
				result = append(result, cleaned)
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case []map[string]any:
		result := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if cleaned := cleanPromptValue(item); cleaned != nil {
				if m, ok := cleaned.(map[string]any); ok && len(m) > 0 {
					result = append(result, m)
				}
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	default:
		return v
	}
}

// compactCognitionContextForSurface converts the broad, replay-safe
// compaction into the much smaller object that is allowed to become Runtime
// Facts. Keeping this as a second step is intentional: capability snapshots
// and Core-side validation still need the broad ContextProjection, while an
// ordinary model only needs semantic facts for the current operation.
func compactCognitionContextForSurface(projection ContextProjection, surface ProviderContextSurface) map[string]any {
	compact := compactCognitionContext(projection)
	allowed := map[string]struct{}{
		"current_state": {}, "self_actor": {}, "current_speaker": {}, "developing_self": {},
		"relationships": {}, "schedule": {}, "visual_identity": {}, "goals": {},
		"intentions": {}, "recent_outcomes": {},
	}
	if surface == ProviderContextSurfaceNativeCognition || surface == ProviderContextSurfaceReflection {
		delete(allowed, "current_speaker")
	}
	for key := range compact {
		if _, ok := allowed[key]; !ok {
			delete(compact, key)
		}
	}

	if state := compactCurrentStateForSurface(projection, surface); len(state) > 0 {
		compact["current_state"] = state
	} else {
		delete(compact, "current_state")
	}
	if actor := compactActorForSurface(projection.SelfActor); len(actor) > 0 {
		compact["self_actor"] = actor
	} else {
		delete(compact, "self_actor")
	}
	if actor := compactActorForSurface(projection.CurrentSpeaker); len(actor) > 0 && surface != ProviderContextSurfaceNativeCognition && surface != ProviderContextSurfaceReflection {
		compact["current_speaker"] = actor
	} else {
		delete(compact, "current_speaker")
	}
	if values := compactDevelopingSelfForSurface(projection.DevelopingSelf, projection.ReferenceIndex, surface); len(values) > 0 && developingSelfInContext(surface) {
		compact["developing_self"] = values
	} else {
		delete(compact, "developing_self")
	}
	if values := compactRelationshipsForSurface(projection.Relationships, projection.Actors, projection.ReferenceIndex, surface, false); len(values) > 0 {
		compact["relationships"] = values
	} else {
		delete(compact, "relationships")
	}
	if schedule := compactScheduleForSurface(projection.Schedule, projection.ReferenceIndex, surface); len(schedule) > 0 {
		compact["schedule"] = schedule
	} else {
		delete(compact, "schedule")
	}
	if visual := compactVisualIdentityForSurface(projection.VisualIdentity); len(visual) > 0 {
		compact["visual_identity"] = visual
	} else {
		delete(compact, "visual_identity")
	}
	if len(projection.GoalPolicy) > 0 {
		compact["goal_policy"] = compactStateMap(projection.GoalPolicy, []string{"active_count", "max_active_goals", "auto_planning_enabled", "ordering_mode"})
		compact["goal_policy"].(map[string]any)["execution_rule"] = "planning_requested is not execution; active goal_ref uses eligibility then effective_order; preserve manual order and terminal history."
	}
	activeProfileID := stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"])
	if goals := compactProviderGoalsForSurface(filterActiveProfileRows(projection.Goals, activeProfileID), projection.Actors, projection.ReferenceIndex, surface); len(goals) > 0 {
		compact["goals"] = goals
	} else {
		delete(compact, "goals")
	}
	if intentions := compactProviderIntentionsForSurface(filterActiveProfileRows(projection.Intentions, activeProfileID), projection.ReferenceIndex, surface); len(intentions) > 0 {
		compact["intentions"] = intentions
	} else {
		delete(compact, "intentions")
	}
	if outcomes := compactRecentActionOutcomesForSurface(projection.RecentOutcomes, surface); len(outcomes) > 0 {
		compact["recent_outcomes"] = outcomes
	} else {
		delete(compact, "recent_outcomes")
	}
	if surface == ProviderContextSurfaceGoalEvaluation {
		for _, key := range []string{"intentions", "recent_outcomes", "goal_policy", "visual_identity", "current_speaker"} {
			delete(compact, key)
		}
		if goals, ok := compact["goals"]; ok {
			compact["related_goals"] = goals
			delete(compact, "goals")
		}
	}
	cleaned := cleanPromptValue(compact)
	if m, ok := cleaned.(map[string]any); ok && len(m) > 0 {
		// The Goal view contains original business criteria and values. General
		// runtime cleanup must not round or remove data inside those fields.
		for _, key := range []string{"goals", "related_goals"} {
			if goals, exists := compact[key]; exists {
				m[key] = copyPromptData(goals)
			}
		}
		return m
	}
	return compact
}

func providerSafeContextRef(value any, index ContextReferenceIndex, expectedKind ContextReferenceKind) string {
	ref := strings.TrimSpace(stringValue(value))
	if ref == "" {
		return ""
	}
	if entry, ok := index.ByRef[ref]; ok && entry.Ref == ref && entry.Kind == expectedKind {
		return ref
	}
	return ""
}

func compactActorForSurface(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	result := map[string]any{}
	if display := strings.TrimSpace(stringValue(value["display_name"])); display != "" {
		ref := strings.TrimSpace(stringValue(value["ref"]))
		if ref == "" || display != ref || ref == "actor_user" || ref == "actor_self" {
			result["display_name"] = display
		}
	}
	for _, key := range []string{"type", "role", "label"} {
		if raw, ok := value[key]; ok && raw != nil && raw != "" {
			result[key] = raw
		}
	}
	if stringValue(result["display_name"]) == "" {
		// actor_user/actor_self are semantic aliases used by the capability
		// scope, whereas arbitrary actor refs are storage identifiers.
		if alias := stringValue(value["ref"]); alias == "actor_user" || alias == "actor_self" {
			result["display_name"] = alias
		}
	}
	return result
}

func compactCurrentStateForSurface(projection ContextProjection, surface ProviderContextSurface) map[string]any {
	base := compactCurrentState(projection)
	data := mapValue(base["data"])
	resultData := map[string]any{}
	if inner := compactInnerStateForSurface(mapValue(data["inner_state"])); len(inner) > 0 {
		resultData["inner_state"] = inner
	}
	if life := compactLifeContextForSurface(mapValue(data["life_context"]), projection.ReferenceIndex, surface); len(life) > 0 {
		resultData["life_context"] = life
	}
	if appearance := compactEffectiveAppearanceForSurface(mapValue(data["appearance"])); len(appearance) > 0 {
		if surface == ProviderContextSurfaceReflection {
			// Reflection may retain body facts as context, but the current
			// wardrobe is not evidence from the selected reflection window.
			for _, key := range []string{"ref", "wearing_state", "worn_items", "used_items"} {
				delete(appearance, key)
			}
		}
		if len(appearance) > 0 {
			resultData["appearance"] = appearance
		}
	}
	if surface != ProviderContextSurfaceReflection {
		if activities := compactActiveActivitiesForSurface(data["active_activities"]); len(activities) > 0 {
			resultData["active_activities"] = activities
		}
	}
	if len(resultData) == 0 {
		return nil
	}
	return map[string]any{"subject": "actor_self", "data": resultData}
}

func compactActiveActivitiesForSurface(value any) []map[string]any {
	result := make([]map[string]any, 0)
	for _, raw := range arrayValue(value) {
		activity := mapValue(raw)
		item := map[string]any{}
		for _, key := range []string{"id", "kind", "status", "started_at", "not_before", "ready_for_resolution"} {
			if field, exists := activity[key]; exists {
				item[key] = field
			}
		}
		request := map[string]any{}
		for _, key := range []string{"category", "slot", "description", "desired_hair_length", "desired_hair_color"} {
			if field, exists := mapValue(activity["request"])[key]; exists && field != nil {
				request[key] = field
			}
		}
		if len(request) > 0 {
			item["request"] = request
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactEffectiveAppearanceForSurface(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"ref", "wearing_state"} {
		if item, exists := value[key]; exists {
			result[key] = item
		}
	}
	if fields := compactBodyFieldsForSurface(mapValue(value["body_fields"])); len(fields) > 0 {
		result["body_fields"] = fields
	}
	worn := make([]map[string]any, 0)
	for _, raw := range arrayValue(value["worn_items"]) {
		item := compactStateMap(raw, []string{"id", "slot", "category", "description"})
		if len(item) > 0 {
			worn = append(worn, item)
		}
	}
	if len(worn) > 0 {
		result["worn_items"] = worn
	}
	if used := arrayValue(value["used_items"]); len(used) > 0 {
		result["used_items"] = used
	}
	return result
}

func compactBodyFieldsForSurface(fields map[string]any) map[string]any {
	result := make(map[string]any)
	for key, raw := range fields {
		field := mapValue(raw)
		if len(field) == 0 {
			if raw != nil && raw != "" {
				result[key] = raw
			}
			continue
		}
		switch stringValue(field["status"]) {
		case "unknown":
			continue
		case "cleared":
			result[key] = map[string]any{"status": "cleared"}
		case "known":
			if value, present := field["value"]; present && value != nil {
				result[key] = stripProviderContextMetadata(value)
			}
		default:
			if value, present := field["value"]; present && value != nil {
				result[key] = stripProviderContextMetadata(value)
			}
		}
	}
	return result
}

func compactInnerStateForSurface(inner map[string]any) map[string]any {
	result := map[string]any{}
	if pad := compactStateMap(inner["pad"], []string{"arousal", "pleasure", "dominance"}); len(pad) > 0 {
		result["pad"] = pad
	}
	if mood := compactStateMap(inner["mood"], []string{"label", "source", "intensity"}); len(mood) > 0 {
		result["mood"] = mood
	}
	if momentum := compactStateMap(inner["momentum"], []string{"value", "trend", "arousal_momentum", "dominance_momentum", "pleasure_momentum"}); len(momentum) > 0 {
		result["momentum"] = momentum
	}
	if drives := compactCurrentDrivesForSurface(inner["drives"]); len(drives) > 0 {
		result["drives"] = drives
	}
	if conflicts := compactDriveConflicts(inner["conflicts"]); len(conflicts) > 0 {
		result["conflicts"] = stripProviderContextMetadata(conflicts)
	}
	if regulation := compactStateMap(inner["regulation"], []string{"stress", "stability"}); len(regulation) > 0 {
		result["regulation"] = regulation
	}
	return result
}

func compactCurrentDrivesForSurface(value any) []map[string]any {
	result := make([]map[string]any, 0)
	for _, raw := range arrayValue(value) {
		drive := mapValue(raw)
		if stringValue(drive["authority"]) == "built_in" && numberOrZero(drive["pressure"]) <= 0 && numberOrZero(drive["salience"]) <= 0 {
			continue
		}
		item := map[string]any{}
		for _, key := range []string{"label", "pressure", "salience"} {
			if field, present := drive[key]; present && field != nil && field != "" {
				item[key] = field
			}
		}
		if stringValue(drive["authority"]) == "typed_slot" {
			for _, key := range []string{"key", "description"} {
				if field := drive[key]; field != nil && field != "" {
					item[key] = field
				}
			}
		}
		if direction := stringValue(drive["direction"]); direction != "" && direction != "stable" {
			item["direction"] = direction
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactLifeContextForSurface(value map[string]any, index ContextReferenceIndex, surface ProviderContextSurface) map[string]any {
	result := map[string]any{}
	// Life Context is the authority boundary for scene/schedule decisions. Keep
	// only Core-issued opaque references and the bounded revision token needed by
	// Prepare/CAS validation; raw event/schedule/presence IDs never cross this
	// surface.
	for _, source := range []struct {
		key  string
		kind ContextReferenceKind
	}{
		{"ref", ContextReferenceLifeContext}, {"event_ref", ContextReferenceScene},
		{"schedule_ref", ContextReferenceSchedule}, {"schedule_item_ref", ContextReferenceScheduleItem},
		{"presence_ref", ContextReferencePresence},
	} {
		if surface == ProviderContextSurfaceWakeUp && (source.key == "schedule_ref" || source.key == "schedule_item_ref") {
			continue
		}
		if surfaceAllowsEntityRef(surface, source.kind) {
			if ref := providerSafeContextRef(value[source.key], index, source.kind); ref != "" {
				result[source.key] = ref
			}
		}
	}
	for _, key := range []string{"source", "authority_status", "scene", "activity", "location", "current_time", "timezone", "effective_at", "expires_at", "world_environment"} {
		if raw, ok := value[key]; ok && raw != nil && raw != "" {
			result[key] = raw
		}
	}
	if presence := mapValue(value["presence"]); len(presence) > 0 {
		compact := map[string]any{}
		if surfaceAllowsEntityRef(surface, ContextReferencePresence) {
			if ref := providerSafeContextRef(presence["ref"], index, ContextReferencePresence); ref != "" {
				compact["ref"] = ref
			}
		}
		for _, key := range []string{"current_task", "user_presence", "effective_at", "expires_at"} {
			if raw, ok := presence[key]; ok && raw != nil && raw != "" {
				compact[key] = raw
			}
		}
		if len(compact) > 0 {
			result["presence"] = compact
		}
	}
	return result
}

// developingSelfInContext keeps the developing self out of chat contexts
// (T-420): a 2026-12-09 ablation with the chat model showed no measurable
// effect on replies, so it only took attention there. Reflection, daily review,
// growth and goal evaluation still read it.
func developingSelfInContext(surface ProviderContextSurface) bool {
	switch surface {
	case ProviderContextSurfaceConversationMain, ProviderContextSurfaceFactOnlyCognition, ProviderContextSurfaceFactOnlyReply,
		ProviderContextSurfaceTakeoverReply, ProviderContextSurfaceWakeUp:
		return false
	default:
		return true
	}
}

func compactDevelopingSelfForSurface(values []map[string]any, index ContextReferenceIndex, surface ProviderContextSurface) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		item := map[string]any{}
		for _, key := range []string{"category", "claim", "value", "confidence"} {
			if raw, ok := value[key]; ok && raw != nil && raw != "" {
				if key == "value" {
					raw = stripProviderContextMetadata(raw)
				}
				item[key] = raw
			}
		}
		if surfaceAllowsEntityRef(surface, ContextReferenceDevelopingSelf) {
			if ref := providerSafeContextRef(value["ref"], index, ContextReferenceDevelopingSelf); ref != "" {
				item["ref"] = ref
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactRelationshipsForSurface(values []map[string]any, actors []map[string]any, index ContextReferenceIndex, surface ProviderContextSurface, includeInfluenceRefs bool) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		item := map[string]any{}
		for _, key := range []string{"role", "metrics", "trend", "summary", "emotional_association"} {
			if raw, ok := value[key]; ok && raw != nil && raw != "" {
				item[key] = stripProviderContextMetadata(raw)
			}
		}
		if includeInfluenceRefs || surfaceAllowsEntityRef(surface, ContextReferenceRelationship) {
			if ref := providerSafeContextRef(value["ref"], index, ContextReferenceRelationship); ref != "" {
				item["ref"] = ref
			}
		}
		if actor := compactActorForSurface(actorRefForID(actors, stringValue(value["target_actor_id"]))); len(actor) > 0 {
			item["target_actor"] = actor
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactProviderGoalsForSurface(values []map[string]any, actors []map[string]any, index ContextReferenceIndex, surface ProviderContextSurface) []map[string]any {
	base := compactProviderGoalsForActors(values, actors)
	result := make([]map[string]any, 0, len(base))
	for _, value := range base {
		item := map[string]any{}
		for _, key := range []string{"description", "desired_outcome", "success_criteria", "motivation", "deadline_policy", "execution", "importance", "urgency", "progress", "scope", "deadline", "state"} {
			if raw, ok := value[key]; ok && raw != nil && raw != "" {
				if key == "execution" {
					if surface == ProviderContextSurfaceWakeUp {
						item[key] = compactWakeGoalExecution(raw)
					} else {
						item[key] = goalExecutionPromptView(raw)
					}
				} else {
					item[key] = copyPromptData(raw)
				}
			}
		}
		if surfaceAllowsEntityRef(surface, ContextReferenceGoal) {
			if ref := providerSafeContextRef(value["ref"], index, ContextReferenceGoal); ref != "" {
				item["ref"] = ref
			}
		}
		if actor := compactActorForSurface(mapValue(value["target_actor"])); len(actor) > 0 {
			item["target_actor"] = actor
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

// compactWakeGoalExecution keeps the current execution signal needed for an
// autonomous decision while removing prior model assessment prose. The source
// projection remains untouched and available to its owning Goal services.
func compactWakeGoalExecution(value any) any {
	result := goalExecutionPromptView(value)
	delete(result, "last_evaluation")
	if rawRequest := mapValue(mapValue(value)["evaluation_request"]); len(rawRequest) > 0 {
		request := map[string]any{}
		for _, key := range []string{"status", "attempt_count", "available_at"} {
			if child, ok := rawRequest[key]; ok && child != nil && child != "" {
				request[key] = child
			}
		}
		if len(request) > 0 {
			result["evaluation_request"] = request
		} else {
			delete(result, "evaluation_request")
		}
	}
	return result
}

func compactProviderIntentionsForSurface(values []map[string]any, index ContextReferenceIndex, surface ProviderContextSurface) []map[string]any {
	base := compactProviderIntentions(values)
	result := make([]map[string]any, 0, len(base))
	for _, value := range base {
		item := map[string]any{}
		for _, key := range []string{"goal", "action_intent", "expected_outcome", "capability_constraints", "confidence", "preferred_time", "deadline", "state"} {
			if raw, ok := value[key]; ok && raw != nil && raw != "" {
				if key == "capability_constraints" {
					raw = stripProviderContextMetadata(raw)
				}
				item[key] = raw
			}
		}
		if stringValue(item["action_intent"]) == "" {
			if action := stringValue(value["action"]); action != "" {
				item["action_intent"] = action
			}
		}
		if trigger := compactTriggerForSurface(value["trigger"]); trigger != nil {
			item["trigger"] = trigger
		}
		if surfaceAllowsEntityRef(surface, ContextReferenceIntention) {
			if ref := providerSafeContextRef(value["ref"], index, ContextReferenceIntention); ref != "" {
				item["ref"] = ref
			}
			if goalRef := providerSafeContextRef(value["goal_ref"], index, ContextReferenceGoal); goalRef != "" {
				item["goal_ref"] = goalRef
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactTriggerForSurface(value any) any {
	if value == nil {
		return nil
	}
	if text := strings.TrimSpace(stringValue(value)); text != "" {
		return text
	}
	trigger := mapValue(value)
	if len(trigger) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"kind", "type", "event", "event_type", "condition", "description", "when", "window", "activity", "scene", "location", "user_presence", "time", "timezone"} {
		if child, ok := trigger[key]; ok && child != nil && child != "" {
			result[key] = stripProviderContextMetadata(child)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func compactRecentActionOutcomesForSurface(values []map[string]any, surface ProviderContextSurface) []map[string]any {
	// Values arrive newest-first. A completed reply is already in conversation
	// history, and a completed affect event is already in current_state. Keep
	// unresolved work and only the newest actionable failure of each kind.
	filterRedundant := surface == ProviderContextSurfaceConversationMain || surface == ProviderContextSurfaceWakeUp || surface == ProviderContextSurfaceTakeoverReply
	specificFailureByAction := make(map[string]struct{})
	for _, value := range values {
		status := stringValue(value["status"])
		if (status == "failed" || status == "rejected") && stringValue(value["capability_name"]) != "" {
			if actionID := stringValue(value["action_id"]); actionID != "" {
				specificFailureByAction[actionID] = struct{}{}
			}
		}
	}
	result := make([]map[string]any, 0, len(values))
	seenSuccess := make(map[string]struct{})
	seenFailure := make(map[string]struct{})
	for _, value := range values {
		capability := stringValue(value["capability_name"])
		status := stringValue(value["status"])
		if filterRedundant && status == "completed" && capability != "" {
			seenSuccess[capability] = struct{}{}
		}
		if filterRedundant && status == "completed" && (capability == "" || capability == "affect_event" || capability == conversationReplyCapabilityName) {
			continue
		}
		if filterRedundant && capability == "" {
			if _, covered := specificFailureByAction[stringValue(value["action_id"])]; covered {
				continue
			}
		}
		if filterRedundant && (status == "failed" || status == "rejected") {
			if _, recovered := seenSuccess[capability]; recovered && capability != "" {
				continue
			}
			failureKey := capability + "\x1f" + stringValue(value["error_code"])
			if _, repeated := seenFailure[failureKey]; repeated {
				continue
			}
			seenFailure[failureKey] = struct{}{}
		}
		item := map[string]any{}
		for _, key := range []string{"capability_name", "status", "error_code", "observed"} {
			if raw, ok := value[key]; ok && raw != nil && raw != "" {
				if key == "observed" {
					if observed := providerSafeOutcomeSignal(mapValue(raw), []string{"status", "type", "label", "intensity", "target_kind", "delivery_status", "reason_code"}); len(observed) > 0 {
						if stringValue(observed["status"]) == stringValue(item["status"]) {
							delete(observed, "status")
						}
						if len(observed) > 0 {
							item[key] = observed
						}
					}
					continue
				}
				item[key] = raw
			}
		}
		if filterRedundant && status != "completed" {
			if occurred := stringValue(value["occurred_at"]); occurred != "" {
				item["occurred_at"] = occurred
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactScheduleForSurface(value map[string]any, index ContextReferenceIndex, surface ProviderContextSurface) map[string]any {
	base := compactScheduleForProvider(value)
	if len(base) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"local_date", "timezone", "completed_before", "reschedule_policy", "current_item", "upcoming_items"} {
		if raw, ok := base[key]; ok && raw != nil && raw != "" {
			result[key] = compactScheduleValueForSurface(raw, index, surface)
		}
	}
	if items := arrayValue(base["items"]); len(items) > 0 {
		result["items"] = compactScheduleValueForSurface(items, index, surface)
	}
	if surfaceAllowsEntityRef(surface, ContextReferenceSchedule) {
		if ref := providerSafeContextRef(base["ref"], index, ContextReferenceSchedule); ref != "" {
			result["ref"] = ref
		}
	}
	return result
}

func compactScheduleValueForSurface(value any, index ContextReferenceIndex, surface ProviderContextSurface) any {
	switch typed := value.(type) {
	case map[string]any:
		result := map[string]any{}
		for _, key := range []string{"start_at", "end_at", "activity", "scene", "location", "item_type", "status", "action_status", "priority", "flexibility", "interruption_cost", "current_item", "upcoming_items", "items", "local_start_time", "local_end_time", "local_time_range", "local_start_at", "local_end_at"} {
			if raw, ok := typed[key]; ok && raw != nil && raw != "" {
				result[key] = compactScheduleValueForSurface(raw, index, surface)
			}
		}
		if surfaceAllowsEntityRef(surface, ContextReferenceScheduleItem) {
			if ref := providerSafeContextRef(typed["ref"], index, ContextReferenceScheduleItem); ref != "" {
				result["ref"] = ref
			}
		}
		return result
	case []any:
		result := make([]any, 0, len(typed))
		for _, raw := range typed {
			if compact := compactScheduleValueForSurface(raw, index, surface); len(mapValue(compact)) > 0 {
				result = append(result, compact)
			}
		}
		return result
	case []map[string]any:
		result := make([]any, 0, len(typed))
		for _, raw := range typed {
			if compact := compactScheduleValueForSurface(raw, index, surface); len(mapValue(compact)) > 0 {
				result = append(result, compact)
			}
		}
		return result
	default:
		return typed
	}
}

func compactVisualIdentityForSurface(value map[string]any) map[string]any {
	base := compactVisualIdentity(value)
	if len(base) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"available", "missing"} {
		if raw, ok := base[key]; ok && raw != nil {
			result[key] = raw
		}
	}
	return result
}

func compactSummaryForSurface(value map[string]any, surface ProviderContextSurface) map[string]any {
	result := map[string]any{}
	if summary := strings.TrimSpace(stringValue(value["summary"])); summary != "" {
		result["summary"] = summary
		result["time_semantics"] = "historical_conversation"
		if surface == ProviderContextSurfaceWakeUp {
			result["evidence_semantics"] = "historical_evidence_not_current_authority"
			result["current_authority"] = "unknown_unless_explicit_in_runtime_facts"
		}
		for _, key := range []string{"started_at", "ended_at", "local_date", "timezone", "ending_state", "open_threads"} {
			if field, exists := value[key]; exists {
				result[key] = field
			}
		}
	}
	// Summary refs are projection identifiers, not ContextReference tokens and
	// cannot be used by any capability. Keep the semantic text only.
	return result
}

func compactEffectivePersonaForProvider(value map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"profile_ref", "authority_revision", "personality", "behavioral_policy"} {
		if child, ok := value[key]; ok && child != nil {
			result[key] = child
		}
	}
	return result
}

// compactPersonalitySystem carries only the runtime persona identity. The
// declared profile roster and the Working Persona are rendered once, in the
// System Persona, so cloning the whole profiles group here (and appending the
// active profile object) duplicated every persona field (F01/R09).
func compactPersonalitySystem(system, runtime map[string]any) map[string]any {
	_ = system
	active := stringValue(mapValue(runtime)["active_profile_id"])
	previous := stringValue(mapValue(runtime)["previous_profile_id"])
	revision := intValue(mapValue(runtime)["revision"])
	if active == "" && previous == "" && revision == 0 {
		return nil
	}
	result := map[string]any{}
	if active != "" {
		result["active_profile_id"] = active
	}
	if previous != "" {
		result["previous_profile_id"] = previous
	}
	if revision > 0 {
		result["runtime_revision"] = revision
	}
	return result
}

func compactActorRelationshipContext(projection ContextProjection) map[string]any {
	result := map[string]any{}
	if self := compactActorRef(projection.SelfActor); len(self) > 0 {
		result["self_actor"] = self
	}
	if speaker := compactActorRef(projection.CurrentSpeaker); len(speaker) > 0 {
		result["target_actor"] = speaker
		targetID := stringValue(projection.CurrentSpeaker["actor_id"])
		activeProfileID := stringValue(mapValue(projection.PersonalityRuntime)["active_profile_id"])
		var fallbackRelationship map[string]any
		for _, relationship := range projection.Relationships {
			if stringValue(relationship["target_actor_id"]) == targetID {
				if stringValue(relationship["profile_id"]) == activeProfileID && activeProfileID != "" {
					result["relationship"] = compactRelationship(relationship)
					break
				}
				if stringValue(relationship["profile_id"]) == "" {
					fallbackRelationship = relationship
				}
			}
		}
		if _, ok := result["relationship"]; !ok && len(fallbackRelationship) > 0 {
			result["relationship"] = compactRelationship(fallbackRelationship)
		}
		if _, ok := result["relationship"]; !ok {
			result["relationship"] = map[string]any{"role": map[string]any{"label": "unknown"}, "trend": "stable", "revision": 0, "provenance": map[string]any{"source": "unestablished"}}
		}
		profileGoals := filterActiveProfileRows(projection.Goals, activeProfileID)
		profileIntentions := filterActiveProfileRows(projection.Intentions, activeProfileID)
		if goals := compactProviderGoalsForActors(relationshipGoalsForTarget(profileGoals, targetID), projection.Actors); len(goals) > 0 {
			result["goals"] = goals
		}
		if intentions := compactProviderIntentions(relationshipIntentionsForTarget(profileIntentions, targetID)); len(intentions) > 0 {
			result["intentions"] = intentions
		}
	}
	return result
}

func compactRelationship(value map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"ref", "role", "metrics", "trend", "summary", "emotional_association"} {
		if raw, ok := value[key]; ok && raw != nil {
			result[key] = raw
		}
	}
	if revision, ok := value["revision"]; ok && revision != nil {
		result["expected_revision"] = revision
	}
	return result
}

func compactRelationships(values []map[string]any, actors []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, relationship := range values {
		item := compactRelationship(relationship)
		if actor := actorRefForID(actors, stringValue(relationship["target_actor_id"])); len(actor) > 0 {
			item["target_actor"] = compactActorRef(actor)
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func relationshipGoalsForTarget(goals []map[string]any, targetID string) []map[string]any {
	result := make([]map[string]any, 0)
	for _, goal := range goals {
		if stringValue(goal["scope"]) == "relationship" && stringValue(goal["target_actor_id"]) == targetID {
			result = append(result, goal)
		}
	}
	return result
}

func relationshipIntentionsForTarget(intentions []map[string]any, targetID string) []map[string]any {
	result := make([]map[string]any, 0)
	for _, intention := range intentions {
		if stringValue(intention["target_actor_id"]) == targetID {
			result = append(result, intention)
		}
	}
	return result
}

func withActorRelationshipSystemContext(messages []map[string]any, projection ContextProjection) []map[string]any {
	contextValue := compactActorRelationshipContext(projection)
	if len(contextValue) == 0 {
		return messages
	}
	system := map[string]any{"role": "system", "content": jsonString(map[string]any{"actor_relationship_context": contextValue})}
	return append([]map[string]any{system}, messages...)
}

func compactProviderGoals(goals []map[string]any) []map[string]any {
	return compactProviderGoalsForActors(goals, nil)
}

func compactProviderGoalsForActors(goals []map[string]any, actors []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(goals))
	for _, goal := range goals {
		item := map[string]any{}
		for _, key := range []string{"ref", "description", "desired_outcome", "success_criteria", "motivation", "needs_reflection", "effective_order", "context_review_required", "criteria_version", "criterion_ids", "deadline_policy", "execution", "importance", "urgency", "progress", "scope", "target_actor_id", "deadline"} {
			if value, ok := goal[key]; ok && value != nil {
				if key == "execution" {
					compact := map[string]any{}
					for field, data := range mapValue(value) {
						if field == "intention_id" || field == "dependency_snapshot" {
							continue
						}
						if data == nil {
							continue
						}
						if text, ok := data.(string); ok && text == "" {
							continue
						}
						compact[field] = data
					}
					item[key] = compact
				} else {
					item[key] = value
				}
			}
		}
		if status := stringValue(goal["status"]); status != "" {
			item["state"] = status
		}
		if revision := intValue(goal["revision"]); revision >= 0 {
			item["expected_revision"] = revision
		}
		if target := stringValue(goal["target_actor_id"]); target != "" {
			delete(item, "target_actor_id")
			if actor := actorRefForID(actors, target); len(actor) > 0 {
				item["target_actor"] = compactActorRef(actor)
			} else {
				item["target_actor"] = map[string]any{"ref": "actor_unknown", "type": "unknown"}
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactProviderIntentions(intentions []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(intentions))
	for _, intention := range intentions {
		item := map[string]any{}
		for _, key := range []string{"ref", "goal_ref", "goal", "action", "action_intent", "expected_outcome", "capability_constraints", "confidence", "preferred_time", "expiration", "trigger"} {
			if value, ok := intention[key]; ok && value != nil && value != "" {
				if key == "expiration" {
					item["deadline"] = value
				} else {
					item[key] = value
				}
			}
		}
		if status := stringValue(intention["status"]); status != "" {
			item["state"] = status
		}
		if revision := intValue(intention["revision"]); revision >= 0 {
			item["expected_revision"] = revision
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactCorePersona(projection ContextProjection) map[string]any {
	result := cloneMap(projection.CorePersona)
	if result == nil {
		result = make(map[string]any, 2)
	}
	if stringValue(result["authority"]) == "" {
		result["authority"] = "hard_constraint"
	}
	data := mapValue(result["data"])
	if len(data) == 0 {
		data = make(map[string]any, 4)
	}
	// Older rows may have populated the parallel projection fields without
	// persisting a complete nested Core Persona envelope. Fill only missing
	// children once, rather than emitting those fields as duplicates.
	if _, ok := data["identity"]; !ok && len(projection.Identity) > 0 {
		data["identity"] = projection.Identity
	}
	if _, ok := data["personality"]; !ok && len(projection.Personality) > 0 {
		data["personality"] = projection.Personality
	}
	if _, ok := data["behavioral_policy"]; !ok && len(projection.BehavioralPolicy) > 0 {
		data["behavioral_policy"] = projection.BehavioralPolicy
	}
	if identity := mapValue(data["identity"]); len(identity) > 0 {
		delete(identity, "id")
	}
	delete(result, "id")
	delete(result, "schema_version")
	delete(data, "schema_version")
	result["data"] = data
	return result
}

// compactCurrentState removes the parallel top-level inner_state and
// life_context aliases while preserving the existing authority/data envelope.
// State semantics are not rewritten here; this function only changes the
// Provider input shape.
func compactCurrentState(projection ContextProjection) map[string]any {
	result := mapValue(copyPromptData(projection.CurrentState))
	if result == nil {
		result = make(map[string]any, 2)
	}
	if stringValue(result["authority"]) == "" {
		result["authority"] = "transient_state"
	}
	data := mapValue(result["data"])
	if len(data) == 0 {
		data = make(map[string]any, 2)
	}
	if _, ok := data["inner_state"]; !ok && len(projection.InnerState) > 0 {
		data["inner_state"] = projection.InnerState
	}
	if _, ok := data["life_context"]; !ok && len(projection.LifeContext) > 0 {
		data["life_context"] = projection.LifeContext
	}
	if inner := mapValue(data["inner_state"]); len(inner) > 0 {
		data["inner_state"] = compactInnerState(inner)
	}
	if profile := mapValue(data["affect_profile"]); len(profile) > 0 {
		data["affect_profile"] = compactAffectProfile(profile)
	}
	if lifeContext := mapValue(data["life_context"]); len(lifeContext) > 0 {
		data["life_context"] = compactLifeContext(lifeContext)
	}
	result["data"] = data
	return result
}

func compactRecentMessages(messages []map[string]any, currentUserText string) []map[string]any {
	return compactRecentMessagesForActors(messages, currentUserText, nil)
}

func compactActorRef(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"ref", "type", "role", "label", "display_name"} {
		if raw, ok := value[key]; ok && raw != nil && raw != "" {
			result[key] = raw
		}
	}
	return result
}

func compactActorRefs(values []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if compact := compactActorRef(value); len(compact) > 0 {
			result = append(result, compact)
		}
	}
	return result
}

func compactRecentMessagesForActors(messages []map[string]any, currentUserText string, actors []map[string]any) []map[string]any {
	currentUserText = strings.TrimSpace(currentUserText)
	skipIndex := -1
	if currentUserText != "" {
		// History is ordered oldest-to-newest. Skip only the newest matching
		// user message, so an earlier identical message remains evidence.
		for index := len(messages) - 1; index >= 0; index-- {
			if stringValue(messages[index]["kind"]) == "user" && strings.TrimSpace(stringValue(messages[index]["text"])) == currentUserText {
				skipIndex = index
				break
			}
		}
	}
	result := make([]map[string]any, 0, len(messages))
	for index, message := range messages {
		if index == skipIndex {
			continue
		}
		kind := stringValue(message["kind"])
		text := strings.TrimSpace(stringValue(message["text"]))
		if kind == "" && text == "" {
			continue
		}
		if kind == "" {
			kind = "message"
		}
		tz := canonicalTimezone(stringValue(message["sender_timezone"]))
		if tz == "" {
			tz = "Asia/Shanghai"
		}
		stamp := formatMessageTimeWithTimezone(stringValue(message["created_at"]), tz)
		item := map[string]any{"role": kind, "time": stamp, "content": text}
		if sender := actorRefForID(actors, stringValue(message["author_actor_id"])); len(sender) > 0 {
			if stringValue(sender["type"]) == "human" {
				item["sender"] = "actor_user"
			} else if display := stringValue(compactActorForSurface(sender)["display_name"]); display != "" {
				item["sender"] = display
			} else {
				item["sender"] = "actor_self"
			}
			item["actor_type"] = sender["type"]
		} else if kind == "user" {
			item["sender"] = "actor_user"
		} else if kind == "assistant" {
			item["sender"] = "actor_self"
		}
		result = append(result, item)
	}
	return result
}

func actorRefForID(actors []map[string]any, actorID string) map[string]any {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil
	}
	for _, actor := range actors {
		if stringValue(actor["actor_id"]) == actorID {
			return actor
		}
	}
	return nil
}

func loadLocationOrOffset(tz string) (*time.Location, string) {
	tz = canonicalTimezone(tz)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc, tz
	}
	normalized := strings.TrimPrefix(strings.TrimPrefix(tz, "UTC"), "GMT")
	if len(normalized) >= 2 && (normalized[0] == '+' || normalized[0] == '-') {
		parts := strings.Split(normalized[1:], ":")
		hours, _ := strconv.Atoi(parts[0])
		mins := 0
		if len(parts) > 1 {
			mins, _ = strconv.Atoi(parts[1])
		}
		totalSec := (hours*60 + mins) * 60
		if normalized[0] == '-' {
			totalSec = -totalSec
		}
		return time.FixedZone(tz, totalSec), tz
	}
	return time.UTC, "UTC"
}

func formatMessageTimeWithTimezone(value string, timezone string) string {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "unknown"
	}
	location := time.UTC
	if timezone != "" {
		if configured, loadErr := time.LoadLocation(timezone); loadErr == nil {
			location = configured
		}
	}
	return formatLocalInstant(parsed, location)
}

func compactMessageTime(value string) string {
	return formatMessageTimeWithTimezone(value, "Asia/Shanghai")
}

func compactDevelopingSelf(claims []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(claims))
	for _, claim := range claims {
		compact := make(map[string]any, 6)
		for _, key := range []string{"ref", "category", "claim", "value", "confidence", "evidence_refs"} {
			if value, ok := claim[key]; ok && value != nil && value != "" {
				if key == "evidence_refs" && len(arrayValue(value)) == 0 {
					continue
				}
				compact[key] = value
			}
		}
		if source := stringValue(mapValue(claim["provenance"])["source"]); source != "" {
			compact["provenance_source"] = source
		}
		if len(compact) > 0 {
			result = append(result, compact)
		}
	}
	return result
}

func compactMemories(memories []map[string]any) []map[string]any {
	return compactMemoriesForProfile(memories, "")
}

func compactMemoriesForProfile(memories []map[string]any, activeProfileID string) []map[string]any {
	result := make([]map[string]any, 0, len(memories))
	for _, memory := range memories {
		compact := make(map[string]any, 9)
		for _, key := range []string{"ref", "type", "content", "confidence", "importance", "emotional_significance", "occurred_at", "created_at", "provenance_status", "epistemic_kind"} {
			if value, ok := memory[key]; ok && value != nil && value != "" {
				compact[key] = value
			}
		}
		perspectives := arrayValue(memory["personality_perspectives"])
		if len(perspectives) == 0 {
			perspectives = arrayValue(memory["perspectives"])
		}
		if perspective := memoryPerspectiveForProfile(perspectives, activeProfileID); len(perspective) > 0 {
			compact["current_profile_perspective"] = perspective
		}
		if len(compact) > 0 {
			result = append(result, compact)
		}
	}
	return result
}

func compactActiveMemoriesForSurface(memories []map[string]any, surface ProviderContextSurface, index ContextReferenceIndex) []map[string]any {
	result := make([]map[string]any, 0, len(memories))
	for _, memory := range compactActiveMemories(memories) {
		item := map[string]any{}
		for _, key := range []string{"kind", "content", "confidence", "importance", "source_validity", "original_time_expression", "valid_from", "valid_until", "time_precision", "timezone"} {
			if value, ok := memory[key]; ok && value != nil && value != "" {
				item[key] = value
			}
		}
		if ref := providerSafeContextRef(memory["ref"], index, ContextReferenceActiveMemory); ref != "" {
			item["ref"] = ref
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactMemoriesForProfileForSurface(memories []map[string]any, activeProfileID string, surface ProviderContextSurface, index ContextReferenceIndex) []map[string]any {
	base := compactMemoriesForProfile(memories, activeProfileID)
	result := make([]map[string]any, 0, len(base))
	for _, memory := range base {
		item := map[string]any{}
		for _, key := range []string{"type", "content", "confidence", "importance", "emotional_significance", "occurred_at", "created_at", "provenance_status", "epistemic_kind", "current_profile_perspective"} {
			if value, ok := memory[key]; ok && value != nil && value != "" {
				item[key] = value
			}
		}
		if ref := providerSafeContextRef(memory["ref"], index, ContextReferenceMemory); ref != "" {
			item["ref"] = ref
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func memoryPerspectiveForProfile(values []any, activeProfileID string) map[string]any {
	if strings.TrimSpace(activeProfileID) == "" {
		return nil
	}
	for _, raw := range values {
		perspective := mapValue(raw)
		if stringValue(perspective["profile_id"]) == activeProfileID {
			result := make(map[string]any, 2)
			for _, key := range []string{"interpretation", "emotion"} {
				if value, ok := perspective[key]; ok && value != nil && value != "" {
					result[key] = value
				}
			}
			return result
		}
	}
	return nil
}

func compactInnerState(inner map[string]any) map[string]any {
	result := make(map[string]any, 6)
	if ref := stringValue(inner["ref"]); ref != "" {
		result["ref"] = ref
	}
	if revision := intValue(inner["revision"]); revision >= 0 {
		result["expected_revision"] = revision
	}
	if pad := compactStateMap(inner["pad"], []string{"arousal", "pleasure", "dominance"}); len(pad) > 0 {
		result["pad"] = pad
	}
	if mood := compactStateMap(inner["mood"], []string{"label", "source", "intensity"}); len(mood) > 0 {
		result["mood"] = mood
	}
	if momentum := compactStateMap(inner["momentum"], []string{"value", "trend", "arousal_momentum", "dominance_momentum", "pleasure_momentum"}); len(momentum) > 0 {
		result["momentum"] = momentum
	}
	if drives := compactCurrentDrives(inner["drives"]); len(drives) > 0 {
		result["drives"] = drives
	}
	if conflicts := compactDriveConflicts(inner["conflicts"]); len(conflicts) > 0 {
		result["conflicts"] = conflicts
	}
	if regulation := mapValue(inner["regulation"]); len(regulation) > 0 {
		compactRegulation := make(map[string]any, 2)
		for _, key := range []string{"stress", "stability"} {
			if value, ok := regulation[key]; ok && value != nil {
				compactRegulation[key] = value
			}
		}
		if len(compactRegulation) > 0 {
			result["regulation"] = compactRegulation
		}
	}
	return result
}

func compactDriveSlotsForProvider(rows []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := map[string]any{}
		for _, key := range []string{"ref", "key", "label", "description", "value_schema", "confidence"} {
			if value, present := row[key]; present && value != nil && value != "" {
				item[key] = value
			}
		}
		if value := mapValue(row["value"]); stringValue(row["value_schema"]) == "pressure" && len(value) > 0 {
			item["value"] = compactStateMap(value, []string{"pressure", "salience", "direction"})
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactCurrentDrives(value any) []map[string]any {
	result := make([]map[string]any, 0)
	for _, raw := range arrayValue(value) {
		drive := mapValue(raw)
		item := map[string]any{}
		for _, key := range []string{"ref", "key", "label", "description", "pressure", "salience", "direction", "confidence"} {
			if field, present := drive[key]; present && field != nil && field != "" {
				item[key] = field
			}
		}
		if source := stringValue(drive["source"]); source == "built_in" || source == "typed_slot" {
			item["authority"] = source
		}
		if stringValue(item["ref"]) != "" && stringValue(item["key"]) != "" {
			result = append(result, item)
		}
	}
	return result
}

func compactDriveConflicts(value any) []map[string]any {
	result := make([]map[string]any, 0)
	for _, raw := range arrayValue(value) {
		conflict := mapValue(raw)
		item := compactStateMap(conflict, []string{"key", "pressure", "source"})
		if stringValue(item["key"]) != "" {
			result = append(result, item)
		}
	}
	return result
}

func compactStateMap(value any, keys []string) map[string]any {
	source := mapValue(value)
	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if item, ok := source[key]; ok && item != nil && item != "" {
			result[key] = item
		}
	}
	return result
}

func compactLifeContext(context map[string]any) map[string]any {
	result := make(map[string]any, 7)
	for _, key := range []string{"ref", "source", "authority_status", "context_revision", "event_ref", "schedule_ref", "schedule_item_ref", "presence_ref", "scene", "activity", "location", "current_time", "timezone", "effective_at", "expires_at", "world_environment"} {
		if value, ok := context[key]; ok && value != nil && value != "" {
			result[key] = value
		}
	}
	if presence := compactPresenceForProvider(mapValue(context["presence"])); len(presence) > 0 {
		result["presence"] = presence
	}
	if schedule := compactScheduleForProvider(mapValue(context["schedule"])); len(schedule) > 0 {
		result["schedule"] = schedule
	}
	return result
}

func compactPresenceForProvider(presence map[string]any) map[string]any {
	result := make(map[string]any, 6)
	for _, key := range []string{"ref", "current_task", "user_presence", "effective_at", "expires_at"} {
		if value, ok := presence[key]; ok && value != nil && value != "" {
			result[key] = value
		}
	}
	if revision := intValue(presence["revision"]); revision > 0 {
		result["expected_revision"] = revision
	}
	return result
}

// compactScheduleForProvider keeps the semantic plan needed for an LLM-owned
// replan while removing storage IDs and coordination metadata. The revision is
// intentionally exposed as expected_revision because it is the CAS input of
// schedule.replan, not a provider-facing storage detail.
func compactScheduleForProvider(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	result := map[string]any{}
	for _, key := range []string{"ref", "local_date", "timezone", "completed_before", "reschedule_policy"} {
		if raw, ok := value[key]; ok && raw != nil && raw != "" {
			result[key] = raw
		}
	}
	revision := intValue(value["revision"])
	if revision == 0 {
		revision = intValue(value["expected_revision"])
	}
	if revision >= 0 {
		result["expected_revision"] = revision
	}
	tz := canonicalTimezone(stringValue(value["timezone"]))
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	loc, _ := loadLocationOrOffset(tz)
	items := make([]map[string]any, 0)
	for _, raw := range arrayValue(value["items"]) {
		item := mapValue(raw)
		if len(item) == 0 {
			continue
		}
		compact := map[string]any{}
		for _, key := range []string{"ref", "start_at", "end_at", "activity", "scene", "location", "item_type", "status", "action_status", "priority", "flexibility", "interruption_cost", "intention_id"} {
			if child, ok := item[key]; ok && child != nil && child != "" {
				compact[key] = child
			}
		}
		start, startErr := time.Parse(time.RFC3339Nano, stringValue(item["start_at"]))
		end, endErr := time.Parse(time.RFC3339Nano, stringValue(item["end_at"]))
		if startErr == nil && endErr == nil && loc != nil {
			compact["local_start_time"] = start.In(loc).Format("15:04")
			compact["local_end_time"] = end.In(loc).Format("15:04")
			compact["local_time_range"] = fmt.Sprintf("%s - %s", start.In(loc).Format("15:04"), end.In(loc).Format("15:04"))
			compact["local_start_at"] = formatLocalInstant(start, loc)
			compact["local_end_at"] = formatLocalInstant(end, loc)
		}
		if len(compact) > 0 {
			items = append(items, compact)
		}
	}
	if len(items) > 0 {
		result["items"] = items
	}
	// Make the temporal decision boundary explicit. The full item list remains
	// available for schedule.replan, while these projections tell the model
	// which item is in progress and which future items are candidates for
	// invalidation after a sudden scene/event change. This is semantic context,
	// not a Go-side decision to replan.
	boundary := time.Now().UTC()
	if raw := stringValue(result["completed_before"]); raw != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			boundary = parsed
		}
	}
	upcoming := make([]map[string]any, 0)
	for _, item := range items {
		start, startErr := time.Parse(time.RFC3339Nano, stringValue(item["start_at"]))
		end, endErr := time.Parse(time.RFC3339Nano, stringValue(item["end_at"]))
		if startErr != nil || endErr != nil {
			continue
		}
		if !boundary.Before(start) && boundary.Before(end) {
			result["current_item"] = item
			continue
		}
		if !start.Before(boundary) {
			upcoming = append(upcoming, item)
		}
	}
	if len(upcoming) > 0 {
		result["upcoming_items"] = upcoming
	}
	return result
}

// compactVisualIdentity keeps only the durable visual facts that a cognition
// model can use. Workflow timeline stages, asset references, revision/status
// bookkeeping, and renderer adapter metadata belong to Core/media workers and
// must not be copied into every wake-up or chat prompt.
func compactVisualIdentity(value map[string]any) map[string]any {
	if len(value) == 0 {
		return nil
	}
	result := make(map[string]any, 2)
	status := stringValue(value["status"])
	if missing, ok := value["missing"].(bool); ok {
		result["missing"] = missing
	}
	switch status {
	case "active":
		result["available"] = true
	case "missing":
		result["available"] = false
		result["missing"] = true
	case "renderer_config_pending":
		result["available"] = false
		result["renderer_config_pending"] = true
	case "", "queued", "running", "awaiting_review":
		result["available"] = false
	default:
		result["available"] = false
	}
	if constraints := compactRendererConstraints(mapValue(value["renderer_constraints"])); len(constraints) > 0 {
		result["renderer_constraints"] = constraints
	}
	return result
}

func compactVisualIdentityForMedia(value map[string]any) map[string]any {
	result := compactVisualIdentity(value)
	if result == nil {
		result = make(map[string]any, 2)
	}
	if reference := firstString(stringValue(value["character_sheet_asset_id"]), stringValue(value["canonical_asset_id"])); reference != "" {
		// This is retained in the durable media concept for Core's ComfyUI
		// reference-image lookup. Provider-facing media input strips it again.
		result["reference_asset_id"] = reference
	}
	return result
}

func compactVisualIdentityForMediaProvider(value map[string]any) map[string]any {
	result := compactVisualIdentity(value)
	if result == nil {
		result = make(map[string]any, 2)
	}
	if snapshot := mapValue(value["identity_snapshot"]); len(snapshot) > 0 {
		compactSnapshot := visualIdentityAgentSnapshot(snapshot)
		if len(compactSnapshot) > 0 {
			result["identity_snapshot"] = compactSnapshot
		}
	}
	return result
}

func compactRendererConstraints(value map[string]any) map[string]any {
	result := make(map[string]any, 1)
	for _, key := range []string{"chest_cup"} {
		if item, ok := value[key]; ok && item != nil && item != "" {
			result[key] = item
		}
	}
	return result
}

// compactResponsePlanForProvider is the small semantic hand-off consumed by
// action realization. The full plan remains frozen for replay, but IDs,
// schema/revision fields, capability calls, and internal candidate buckets do
// not help a model write the visible reply.
func compactResponsePlanForProvider(plan map[string]any) map[string]any {
	result := make(map[string]any, 8)
	for _, key := range []string{"answer_mode", "action_type", "response_intent", "tone", "profile_id"} {
		if value, ok := plan[key]; ok && value != nil && value != "" {
			result[key] = value
		}
	}
	if decision := stripProviderMetadata(mapValue(plan["personality_decision"])); len(mapValue(decision)) > 0 {
		result["personality_decision"] = decision
	}
	if decision := stripProviderMetadata(mapValue(plan["output_preference_decision"])); len(mapValue(decision)) > 0 {
		result["output_preference_decision"] = decision
	}
	for _, key := range []string{"approved_claims", "uncertain_claims"} {
		claims := compactResponseClaims(arrayValue(plan[key]))
		if len(claims) > 0 {
			result[key] = claims
		}
	}
	if outline := stripProviderMetadata(plan["response_outline"]); len(arrayValue(outline)) > 0 {
		result["response_outline"] = outline
	}
	if evaluation := compactResponseEvaluation(mapValue(plan["self_evaluation"])); len(evaluation) > 0 {
		result["self_evaluation"] = evaluation
	}
	for _, key := range []string{"core_alignment", "state_expression"} {
		if value := stripProviderMetadata(mapValue(plan[key])); len(mapValue(value)) > 0 {
			result[key] = value
		}
	}
	return result
}

func compactResponseClaims(claims []any) []map[string]any {
	result := make([]map[string]any, 0, len(claims))
	for _, raw := range claims {
		claim := mapValue(raw)
		item := make(map[string]any, 3)
		for _, key := range []string{"kind", "content", "confidence"} {
			if value, ok := claim[key]; ok && value != nil && value != "" {
				item[key] = value
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

func compactResponseEvaluation(value map[string]any) map[string]any {
	result := make(map[string]any, 2)
	for _, key := range []string{"mode", "confidence"} {
		if item, ok := value[key]; ok && item != nil && item != "" {
			result[key] = item
		}
	}
	return result
}

func compactCapabilityResultsForProvider(results []CapabilityResult) []map[string]any {
	result := make([]map[string]any, 0, len(results))
	for _, capability := range results {
		item := make(map[string]any, 4)
		for _, key := range []string{"name", "status", "error_code"} {
			value := map[string]any{"name": capability.CapabilityName, "status": capability.Status, "error_code": capability.ErrorCode}[key]
			if value != nil && value != "" {
				item[key] = value
			}
		}
		if capability.Output != nil {
			item["output"] = stripProviderMetadata(capability.Output)
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

// compactReflectionEvidencePayload keeps the original observation payloads
// available to Reflection while projecting action-result facts exclusively
// through the typed ActionOutcome allowlist. A visible assistant realization
// remains durable for replay, but it is never a learning fact sent back to the
// model.
func compactReflectionEvidencePayload(eventType string, value any) any {
	decoded := decodeProviderJSONValue(value)
	if eventType != "autonomy.result" {
		return stripProviderMetadata(decoded)
	}
	payload := mapValue(decoded)
	result := make(map[string]any, 2)
	outcomeValues := payload["outcomes"]
	if outcomeValues == nil && payload["outcome"] != nil {
		outcomeValues = []any{payload["outcome"]}
	}
	var outcomes []map[string]any
	if encoded := jsonBytes(outcomeValues); len(encoded) > 0 {
		_ = json.Unmarshal(encoded, &outcomes)
	}
	if compact := compactRecentActionOutcomes(outcomes); len(compact) > 0 {
		result["outcomes"] = compact
	}
	if policy := compactReflectionPolicySnapshot(payload["policy_snapshot"]); len(policy) > 0 {
		result["policy_snapshot"] = policy
	}
	if influences := compactReflectionInfluences(payload["influences"]); len(influences) > 0 {
		result["influences"] = influences
	}
	return result
}

func compactReflectionPolicySnapshot(value any) map[string]any {
	snapshot := mapValue(value)
	result := make(map[string]any)
	for _, key := range []string{"mode", "action_type", "allowed_actions", "budget_remaining", "quiet_hours", "cooldown_until", "concurrency_limit", "denied_reason", "budget_reserved", "rejected"} {
		if child, ok := snapshot[key]; ok && child != nil && child != "" {
			result[key] = child
		}
	}
	return result
}

func compactReflectionInfluences(value any) []map[string]any {
	var values []map[string]any
	if encoded := jsonBytes(value); len(encoded) > 0 {
		_ = json.Unmarshal(encoded, &values)
	}
	result := make([]map[string]any, 0, len(values))
	for _, influence := range values {
		item := make(map[string]any, 4)
		for _, key := range []string{"ref", "role", "confidence", "note"} {
			if child, ok := influence[key]; ok && child != nil && child != "" {
				item[key] = child
			}
		}
		if len(item) > 0 {
			result = append(result, item)
		}
	}
	return result
}

// decodeProviderJSONValue normalizes values read from JSONB columns before
// applying provider redaction. pgx may scan JSONB into json.RawMessage (or
// []byte); treating those values as opaque bytes makes mapValue return an
// empty object and silently drops the evidence from Reflection prompts.
func decodeProviderJSONValue(value any) any {
	switch typed := value.(type) {
	case json.RawMessage:
		return decodeJSONValue([]byte(typed))
	case []byte:
		return decodeJSONValue(typed)
	default:
		return value
	}
}

func isEmptyReflectionProviderValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case map[string]any:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case []map[string]any:
		return len(typed) == 0
	case string:
		return strings.TrimSpace(typed) == ""
	default:
		return false
	}
}

func compactProviderFact(raw []byte) any {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return map[string]any{}
	}
	return stripProviderMetadata(value)
}

// compactMediaConceptForProvider separates the durable media concept used by
// Core/ComfyUI from the smaller semantic payload sent to a media prompt or
// quality model. Reference asset IDs stay in the persisted concept so Core
// can upload them, but workflow/timeline and transport metadata are omitted
// from the LLM-facing copy.
func compactMediaConceptForProvider(raw string) string {
	value, ok := compactMediaConceptObjectForProvider(raw)
	if !ok {
		return raw
	}
	return jsonString(value)
}

func compactMediaConceptObjectForProvider(raw string) (map[string]any, bool) {
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil || len(value) == 0 {
		return nil, false
	}
	if isBranchedMedia(value) {
		result, err := mediaNormalizationInput(value)
		return result, err == nil
	}
	result := cloneMap(value)
	if (len(mapValue(value["capture_plan_fallback"])) > 0 || len(mapValue(value["capture_plan"])) > 0) && hasCurrentCapture(value) {
		capture, err := effectiveCurrentCaptureCamera(value)
		if err != nil {
			return nil, false
		}
		result["capture"] = capture
		if _, exists := result["framing"]; exists {
			result["framing"] = capture["framing"]
		}
	}

	hasCurrentAppearance := len(compactMediaAppearance(mapValue(mapValue(result["context_binding"])["appearance"]))) > 0
	if binding := mapValue(result["context_binding"]); len(binding) > 0 {
		compactBinding := make(map[string]any, 4)
		life := mapValue(binding["current_life"])
		if len(life) == 0 {
			life = mapValue(binding["life_context"])
		}
		if lifeContext := compactMediaLifeContext(life); len(lifeContext) > 0 {
			compactBinding["current_life"] = lifeContext
		}
		visualIdentity := compactVisualIdentityForMediaProvider(mapValue(binding["visual_identity"]))
		if hasCurrentAppearance {
			visualIdentity = compactVisualIdentityForCurrentMedia(mapValue(binding["visual_identity"]))
		}
		if len(visualIdentity) > 0 {
			compactBinding["visual_identity"] = visualIdentity
		}
		if appearance := compactMediaAppearance(mapValue(binding["appearance"])); len(appearance) > 0 {
			compactBinding["appearance"] = appearance
		}
		state := mapValue(binding["current_state"])
		if len(state) == 0 {
			state = mapValue(binding["inner_state"])
		}
		if innerState := compactMediaCurrentState(state); len(innerState) > 0 {
			compactBinding["current_state"] = innerState
		}
		result["context_binding"] = compactBinding
	}
	visualIdentity := compactVisualIdentityForMediaProvider(mapValue(result["visual_identity"]))
	if hasCurrentAppearance {
		// A canonical asset is an identity reference, not the current hair or
		// clothing authority. The frozen appearance binding owns those facts.
		visualIdentity = compactVisualIdentityForCurrentMedia(mapValue(result["visual_identity"]))
	}
	if len(visualIdentity) > 0 {
		result["visual_identity"] = visualIdentity
	}
	if constraints := compactRendererConstraints(mapValue(result["renderer_constraints"])); len(constraints) > 0 {
		result["renderer_constraints"] = constraints
	}
	cleaned, ok := stripProviderMetadata(result).(map[string]any)
	if !ok {
		return nil, false
	}
	return filterMediaProviderConcept(cleaned), true
}

func compactMediaLifeContext(value map[string]any) map[string]any {
	result := compactStateMap(value, []string{"scene", "activity", "location", "current_time", "timezone", "effective_at", "expires_at"})
	if presence := compactStateMap(value["presence"], []string{"current_task", "user_presence"}); len(presence) > 0 {
		result["presence"] = presence
	}
	return result
}

// Current body/wardrobe facts override historical mutable snapshot prose. Keep
// only structured identity traits that do not describe a former hairstyle or
// outfit; never try to parse stable features from free-form old appearance text.
func compactVisualIdentityForCurrentMedia(value map[string]any) map[string]any {
	result := compactVisualIdentity(value)
	if result == nil {
		result = make(map[string]any)
	}
	snapshot := mapValue(value["identity_snapshot"])
	stable := map[string]any{}
	if identity := compactStateMap(snapshot["identity"], []string{"name", "gender", "age", "ethnicity", "face_shape", "eye_color", "skin_tone", "body_type"}); len(identity) > 0 {
		if appearance := compactStateMap(mapValue(snapshot["identity"])["appearance"], []string{"face_shape", "facial_features", "eye_color", "skin_tone", "body_type"}); len(appearance) > 0 {
			identity["appearance"] = appearance
		}
		stable["identity"] = identity
	}
	if appearance := compactStateMap(mapValue(snapshot["life_profile"])["appearance"], []string{"face_shape", "facial_features", "eye_color", "skin_tone", "body_type"}); len(appearance) > 0 {
		stable["life_profile"] = map[string]any{"appearance": appearance}
	}
	if len(stable) > 0 {
		result["identity_snapshot"] = stable
	}
	return result
}

func compactMediaAppearance(value map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{"hair", "outfit", "clothing", "description"} {
		if text := strings.TrimSpace(stringValue(value[key])); text != "" {
			result[key] = text
		}
	}
	if wearing := stringValue(value["wearing_state"]); wearing != "" && wearing != "unknown" {
		result["wearing_state"] = wearing
	}
	fields := mapValue(value["body_fields"])
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		field := mapValue(fields[key])
		if stringValue(field["status"]) == "unknown" {
			continue
		}
		value := field["value"]
		if stringValue(field["status"]) == "cleared" {
			value = "cleared"
		}
		if len(field) == 0 {
			value = fields[key]
		}
		if value != nil && value != "" {
			rows = append(rows, map[string]any{"field": key, "value": stripProviderMetadata(value)})
		}
	}
	if len(rows) > 0 {
		result["body_fields"] = rows
	}
	worn := make([]map[string]any, 0)
	for _, raw := range arrayValue(value["worn_items"]) {
		item := compactStateMap(raw, []string{"slot", "category", "description"})
		if len(item) > 0 {
			worn = append(worn, item)
		}
	}
	if len(worn) > 0 {
		result["worn_items"] = worn
	}
	if used := arrayValue(value["used_items"]); len(used) > 0 {
		items := make([]map[string]any, 0, len(used))
		for _, raw := range used {
			items = append(items, compactStateMap(raw, []string{"category", "description", "activity"}))
		}
		result["used_items"] = items
	}
	return result
}

func compactMediaCurrentState(value map[string]any) map[string]any {
	result := map[string]any{}
	if mood := stringValue(mapValue(value["mood"])["label"]); mood != "" {
		result["mood"] = mood
	}
	drives := make([]string, 0)
	for _, raw := range arrayValue(value["drives"]) {
		drive := mapValue(raw)
		if numberOrZero(drive["pressure"]) <= 0 && numberOrZero(drive["salience"]) <= 0 {
			continue
		}
		if label := strings.TrimSpace(stringValue(drive["label"])); label != "" {
			drives = append(drives, label)
		}
	}
	if len(drives) > 0 {
		result["drives"] = sortedUniqueStrings(drives)
	}
	return result
}

var mediaProviderConceptKeys = map[string]struct{}{
	"purpose": {}, "stage": {}, "intent": {}, "render_intent": {},
	"scene": {}, "activity": {}, "location": {}, "mood": {},
	"action": {}, "pose": {}, "expression": {}, "appearance": {}, "wardrobe": {},
	"lighting": {}, "style": {}, "color": {}, "palette": {},
	"camera": {}, "framing": {}, "composition": {}, "angle": {},
	"capture": {}, "capture_intent": {}, "capture_relationship": {},
	"device": {}, "device_visibility": {}, "mirror": {}, "photographer": {},
	"human_subjects": {}, "humanSubjects": {}, "non_human_objects": {}, "nonHumanObjects": {},
	"subjects": {}, "people": {}, "objects": {}, "props": {},
	"exclusions": {}, "negative_prompt": {}, "constraints": {},
	"prompt": {}, "subject_count": {}, "views": {},
	"context_binding": {}, "renderer_constraints": {}, "visual_identity": {},
	"context_override": {},
}

func filterMediaProviderConcept(value map[string]any) map[string]any {
	result := make(map[string]any, len(value))
	for key, child := range value {
		if _, allowed := mediaProviderConceptKeys[key]; !allowed {
			continue
		}
		if key == "context_binding" {
			result[key] = cloneMap(mapValue(child))
			continue
		}
		if key == "context_override" {
			override := mapValue(child)
			if explicit, ok := override["explicit"].(bool); ok && explicit {
				result[key] = map[string]any{"explicit": true}
			}
			continue
		}
		result[key] = child
	}
	return result
}

// stripProviderMetadata removes persistence/coordination fields from the
// provider-facing projection without touching the authoritative Core value.
// IDs and evidence hashes are useful for replay and writes, but they add no
// semantic signal for the model and make prompts much harder to read.
func stripProviderMetadata(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if promptOpaqueDataField(key, child) {
				result[key] = copyPromptData(child)
				continue
			}
			if providerMetadataKey(key) {
				continue
			}
			result[key] = stripProviderMetadata(child)
		}
		return result
	case []map[string]any:
		result := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			cleaned := stripProviderMetadata(item).(map[string]any)
			if len(cleaned) > 0 {
				result = append(result, cleaned)
			}
		}
		return result
	case []any:
		result := make([]any, 0, len(typed))
		for _, child := range typed {
			cleaned := stripProviderMetadata(child)
			if object, ok := cleaned.(map[string]any); ok && len(object) == 0 {
				continue
			}
			result = append(result, cleaned)
		}
		return result
	default:
		return value
	}
}

func providerMetadataKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
	// Personality profile identifiers are semantic protocol values: the model
	// must be able to name the dominant profile and request a valid switch.
	switch normalized {
	case "profileid", "activeprofileid", "fromprofileid", "targetprofileid", "currentprofileid":
		return false
	}
	if providerPersistenceIDKey(normalized) {
		return true
	}
	switch normalized {
	case "provenance", "status", "schema", "schemaversion", "evidencerefs", "source", "sequence", "revision", "createdat", "updatedat", "lastupdatedat", "occurredat", "expiresat", "checkedat", "generatedat", "instant", "conversation", "conversationref", "fluctlight", "fluctlightid", "sourcefact", "idempotencykey", "nativecognitiondepth", "cycleguard":
		return true
	default:
		return false
	}
}

// stripProviderContextMetadata removes storage/coordination metadata while
// preserving semantic evidence references and memory creation time. Unlike
// other source projections, it never rewrites arbitrary natural-language strings
// that merely resemble an internal ID.
func stripProviderContextMetadata(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if promptOpaqueDataField(key, child) {
				result[key] = copyPromptData(child)
				continue
			}
			if providerContextMetadataKey(key) {
				continue
			}
			result[key] = stripProviderContextMetadata(child)
		}
		return result
	case []map[string]any:
		result := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			cleaned, _ := stripProviderContextMetadata(item).(map[string]any)
			if len(cleaned) > 0 {
				result = append(result, cleaned)
			}
		}
		return result
	case []any:
		result := make([]any, 0, len(typed))
		for _, child := range typed {
			cleaned := stripProviderContextMetadata(child)
			if object, ok := cleaned.(map[string]any); ok && len(object) == 0 {
				continue
			}
			result = append(result, cleaned)
		}
		return result
	default:
		return value
	}
}

func providerContextMetadataKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
	switch normalized {
	case "profileid", "activeprofileid", "fromprofileid", "targetprofileid", "currentprofileid":
		return false
	}
	if providerPersistenceIDKey(normalized) {
		return true
	}
	switch normalized {
	case "schema", "schemaversion", "revision", "updatedat", "lastupdatedat", "occurredat", "expiresat", "checkedat", "generatedat", "instant", "conversation", "conversationref", "fluctlight", "fluctlightid", "sourcefact", "visibility", "foreignkey", "persistence", "transport", "status", "source", "provenance", "idempotencykey", "nativecognitiondepth", "cycleguard":
		return true
	default:
		return false
	}
}
