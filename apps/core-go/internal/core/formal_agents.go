package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// FormalAgentID is the stable product identity of one complete model task.
// Shared prompt fragments, context slots and embedding operations are not
// Agents; each entry below owns one task prompt/context/model/tool/output
// contract and is run through the common Eino Runner.
type FormalAgentID string

const FormalAgentWorldEventGeneration FormalAgentID = "world_event_generation"

const (
	FormalAgentConversationCognition FormalAgentID = "conversation_cognition"
	FormalAgentConversationReply     FormalAgentID = "conversation_reply"
	FormalAgentReplyActionCheck      FormalAgentID = "reply_action_check"
	FormalAgentExpressionLearning    FormalAgentID = "expression_learning"
	FormalAgentWakeUp                FormalAgentID = "wake_up"
	FormalAgentTakeoverJudge         FormalAgentID = "takeover_judge"
	FormalAgentTakeoverReply         FormalAgentID = "takeover_reply"
	FormalAgentWardrobePreparation   FormalAgentID = "wardrobe_preparation"
	FormalAgentInitialization        FormalAgentID = "initialization"
	FormalAgentPersonaCompilation    FormalAgentID = "persona_compilation"
	FormalAgentMediaPrompt           FormalAgentID = "media_prompt"
	FormalAgentMediaQuality          FormalAgentID = "media_quality"
	FormalAgentVisualIdentityVision  FormalAgentID = "visual_identity_vision"
	FormalAgentVisualIdentityPatch   FormalAgentID = "visual_identity_patch"
	FormalAgentVisualIdentity        FormalAgentID = "visual_identity"
	FormalAgentConversationSummary   FormalAgentID = "conversation_summary"
	FormalAgentScheduleGeneration    FormalAgentID = "schedule_generation"
	FormalAgentNativeCognition       FormalAgentID = "native_cognition"
	FormalAgentStudioAssistant       FormalAgentID = "studio_assistant"
	FormalAgentStudioTextPreview     FormalAgentID = "studio_text_preview"
	FormalAgentNPCResponse           FormalAgentID = "npc_response"
	FormalAgentDailyReview           FormalAgentID = "daily_review"
	FormalAgentDiaryMaterial         FormalAgentID = "diary_material"
	FormalAgentDiaryExpression       FormalAgentID = "diary_expression"
	FormalAgentPersistentSwitch      FormalAgentID = "persistent_switch"
	FormalAgentReflection            FormalAgentID = "reflection"
	FormalAgentScheduleReplan        FormalAgentID = "schedule_replan"
	FormalAgentGoalPlanner           FormalAgentID = "goal_planner"
	FormalAgentGoalEvaluation        FormalAgentID = "goal_evaluation"
	FormalAgentVirtualActivityResult FormalAgentID = "virtual_activity_result"
)

type FormalAgentOutputKind string

const (
	FormalAgentOutputStructured FormalAgentOutputKind = "structured"
	FormalAgentOutputText       FormalAgentOutputKind = "text"
)

// FormalAgentDefinition is deliberately declarative. Business prompt and
// context assembly stay in the task's typed Run entry; the generic Runner does
// not switch on Agent names to implement business behavior.
type FormalAgentDefinition struct {
	ID              FormalAgentID
	Name            string
	Description     string
	Role            string
	Scenario        string
	OutputKind      FormalAgentOutputKind
	MaxIterations   int
	EnableStreaming bool
	DefaultSurface  CapabilitySurface
	// MandatoryTools are the installed Tools that remain visible when SystemOne
	// narrows this Agent's catalog. The list is Agent-owned and is intersected
	// with the typed task's actual installation; it never grants a Tool.
	MandatoryTools []string
}

var formalAgentRegistry = map[FormalAgentID]FormalAgentDefinition{
	FormalAgentWorldEventGeneration:  {ID: FormalAgentWorldEventGeneration, Name: "world-event-generation", Description: "Propose an hourly world event from real places and participants; System One admission and Core execution are separate.", Role: "cognitive_assessment", Scenario: "world_event_generation", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentWardrobePreparation:   {ID: FormalAgentWardrobePreparation, Name: "fluctlight-wardrobe-preparation", Description: "Prepare persona-appropriate sourced starter clothing and select a tagged outfit for the current situation; actual wear remains a separate Tool effect.", Role: "cognitive_assessment", Scenario: "wardrobe_preparation", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentStudioAssistant:       {ID: FormalAgentStudioAssistant, Name: "fluctlight-studio-assistant", Description: "Suggest a complete definition from an isolated Owner draft without life access or tools.", Role: "cognitive_assessment", Scenario: "studio_assistant", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentStudioTextPreview:     {ID: FormalAgentStudioTextPreview, Name: "fluctlight-studio-text-preview", Description: "Express an explicitly fictional isolated resource preview without life access or tools.", Role: conversationReplyModelRole, Scenario: "studio_text_preview", OutputKind: FormalAgentOutputText, MandatoryTools: []string{}},
	FormalAgentNPCResponse:           {ID: FormalAgentNPCResponse, Name: "fluctlight-npc-response", Description: "Resolve one virtual NPC response from its own private definition without changing life state or exposing biography to the character.", Role: "cognitive_assessment", Scenario: "npc_response", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentDiaryMaterial:         {ID: FormalAgentDiaryMaterial, Name: "fluctlight-diary-material", Description: "Select actual local-day evidence without writing a diary draft or changing life facts.", Role: "cognitive_assessment", Scenario: "diary_material", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentDiaryExpression:       {ID: FormalAgentDiaryExpression, Name: "fluctlight-diary-expression", Description: "Independently express a subjective diary from actual selected sources and effective persona, without life or publication tools.", Role: conversationReplyModelRole, Scenario: "diary_expression", OutputKind: FormalAgentOutputText, MandatoryTools: []string{}},
	FormalAgentConversationReply:     {ID: FormalAgentConversationReply, Name: "fluctlight-conversation-reply", Description: "Independently express the persona and request draft-owned images through the private tool, using authoritative facts.", Role: conversationReplyModelRole, Scenario: "fact_only_reply", OutputKind: FormalAgentOutputText, MaxIterations: 3, MandatoryTools: []string{replyImageRequestName, personaDetailCapabilityName}},
	FormalAgentReplyActionCheck:      {ID: FormalAgentReplyActionCheck, Name: "fluctlight-reply-action-check", Description: "Inspect an unpublished reply against task-specific action or media evidence without persona roleplay or tools.", Role: "cognitive_assessment", Scenario: "reply_action_consistency", OutputKind: FormalAgentOutputStructured, MaxIterations: 1, MandatoryTools: []string{}},
	FormalAgentExpressionLearning:    {ID: FormalAgentExpressionLearning, Name: "fluctlight-expression-learning", Description: "Propose reviewable expression excerpts from explicitly supplied human messages, without life access or tools.", Role: "cognitive_assessment", Scenario: "expression_learning", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentGoalPlanner:           {ID: FormalAgentGoalPlanner, Name: "fluctlight-goal-planner", Description: "Maintain the independent authoritative Goal set through query and atomic commit tools.", Role: "cognitive_assessment", Scenario: "goal_planner", OutputKind: FormalAgentOutputStructured, MaxIterations: 12, DefaultSurface: CapabilitySurfaceGoalPlanner, MandatoryTools: []string{"goal_planner.query", "goal_planner.commit"}},
	FormalAgentGoalEvaluation:        {ID: FormalAgentGoalEvaluation, Name: "fluctlight-goal-evaluation", Description: "Submit authoritative Goal evidence through private evaluation, object and plan tools.", Role: "cognitive_assessment", Scenario: "goal_evaluation", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceGoalEvaluation, MandatoryTools: []string{goalEvaluationSubmit, goalObjectSubmit, goalPlanSubmit}},
	FormalAgentConversationCognition: {ID: FormalAgentConversationCognition, Name: "fluctlight-conversation-cognition", Description: "Assess one conversation turn and use authorized capabilities before returning the final turn contract.", Role: "cognitive_assessment", Scenario: "cognitive_assessment", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceConversation, MandatoryTools: []string{conversationReplyCapabilityName, capabilityCatalogName, "moment.publish", actorFactCapabilityName, "memory_event", "media.image.generate", scheduleActivityCapabilityName, scheduleInspectCapabilityName, scheduleEditCapabilityName, wardrobeInspectCapabilityName, wardrobeWearCapabilityName}},
	FormalAgentWakeUp:                {ID: FormalAgentWakeUp, Name: "fluctlight-wake-up", Description: "Assess one durable wake-up fact and use authorized background capabilities before returning the final wake-up contract.", Role: "cognitive_assessment", Scenario: "wake_up", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceWakeUp, MandatoryTools: []string{conversationReplyCapabilityName, capabilityCatalogName, "moment.publish"}},
	FormalAgentTakeoverJudge:         {ID: FormalAgentTakeoverJudge, Name: "fluctlight-takeover-judge", Description: "Judge the bounded takeover rule without tools and return the verdict contract.", Role: takeoverJudgeRole, Scenario: "takeover_judge", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceConversation, MandatoryTools: []string{}},
	FormalAgentTakeoverReply:         {ID: FormalAgentTakeoverReply, Name: "fluctlight-takeover-reply", Description: "Produce the selected takeover persona response and use authorized conversation capabilities before returning the final turn contract.", Role: "cognitive_assessment", Scenario: "takeover_reply", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceConversation, MandatoryTools: []string{conversationReplyCapabilityName, capabilityCatalogName, "moment.publish"}},
	FormalAgentInitialization:        {ID: FormalAgentInitialization, Name: "fluctlight-initialization", Description: "Create the complete initial identity and persona projection from the Owner description.", Role: "initialization", Scenario: "initialization", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentPersonaCompilation:    {ID: FormalAgentPersonaCompilation, Name: "fluctlight-persona-compilation", Description: "Compile one validated complete persona profile into a concise, source-linked Working Persona without tools.", Role: "initialization", Scenario: "persona_compilation", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentMediaPrompt:           {ID: FormalAgentMediaPrompt, Name: "fluctlight-media-prompt", Description: "Convert a frozen media intent into the final renderer prompt.", Role: "media_prompt", Scenario: "media_prompt", OutputKind: FormalAgentOutputText, MandatoryTools: []string{}},
	FormalAgentMediaQuality:          {ID: FormalAgentMediaQuality, Name: "fluctlight-media-quality", Description: "Inspect the generated media bytes and return the bounded quality decision.", Role: visionUnderstandingModelRole, Scenario: "media_quality_acceptance", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentVisualIdentityVision:  {ID: FormalAgentVisualIdentityVision, Name: "fluctlight-visual-identity-vision", Description: "Inspect the real candidate image and return bounded identity observations.", Role: visionUnderstandingModelRole, Scenario: "visual_identity_vision", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentVisualIdentityPatch:   {ID: FormalAgentVisualIdentityPatch, Name: "fluctlight-visual-identity-patch", Description: "Review visual observations and return the accepted or regenerate patch contract.", Role: "visual_identity_patch", Scenario: "visual_identity_patch", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentVisualIdentity:        {ID: FormalAgentVisualIdentity, Name: "fluctlight-visual-identity", Description: "Own the durable candidate generation, real-image review, canonical promotion, and character-sheet completion task.", Role: "cognitive_assessment", Scenario: "visual_identity_agent", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceVisualIdentity, MandatoryTools: []string{"visual_identity.generate_candidate", "visual_identity.commit_review", "visual_identity.finalize"}},
	FormalAgentConversationSummary:   {ID: FormalAgentConversationSummary, Name: "fluctlight-conversation-summary", Description: "Summarize an explicit conversation source range into the final summary projection.", Role: "reflection", Scenario: "conversation_summary", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentScheduleGeneration:    {ID: FormalAgentScheduleGeneration, Name: "fluctlight-schedule-generation", Description: "Generate the complete local-day schedule contract from authorized identity and life facts.", Role: "cognitive_assessment", Scenario: "schedule_generation", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentNativeCognition:       {ID: FormalAgentNativeCognition, Name: "fluctlight-native-cognition", Description: "Assess one native life fact and use authorized native capabilities before returning the final cognition contract.", Role: "cognitive_assessment", Scenario: "native_cognition", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceNativeCognition, MandatoryTools: []string{conversationReplyCapabilityName, capabilityCatalogName, "moment.publish"}},
	FormalAgentDailyReview:           {ID: FormalAgentDailyReview, Name: "fluctlight-daily-review", Description: "Review one local day and use authorized autonomy capabilities before returning the final review contract.", Role: "cognitive_assessment", Scenario: "daily_review", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceAutonomy, MandatoryTools: []string{conversationReplyCapabilityName, capabilityCatalogName, "moment.publish"}},
	FormalAgentPersistentSwitch:      {ID: FormalAgentPersistentSwitch, Name: "fluctlight-persistent-switch", Description: "Assess the declared persistent persona switch rules without tools.", Role: "cognitive_assessment", Scenario: "persistent_switch", OutputKind: FormalAgentOutputStructured, DefaultSurface: CapabilitySurfaceConversation, MandatoryTools: []string{}},
	FormalAgentReflection:            {ID: FormalAgentReflection, Name: "fluctlight-reflection", Description: "Review a bounded evidence window and return the final reflection proposal without tools.", Role: "reflection", Scenario: "reflection", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentScheduleReplan:        {ID: FormalAgentScheduleReplan, Name: "fluctlight-schedule-replan", Description: "Create a complete replacement schedule from the frozen replan intent and current life facts.", Role: "cognitive_assessment", Scenario: "schedule_replan_planner", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
	FormalAgentVirtualActivityResult: {ID: FormalAgentVirtualActivityResult, Name: "fluctlight-virtual-activity-result", Description: "Resolve one elapsed virtual shopping or haircut activity into a bounded result without writing state.", Role: "cognitive_assessment", Scenario: "virtual_activity_result", OutputKind: FormalAgentOutputStructured, MandatoryTools: []string{}},
}

func FormalAgentDefinitions() []FormalAgentDefinition {
	result := make([]FormalAgentDefinition, 0, len(formalAgentRegistry))
	for _, definition := range formalAgentRegistry {
		result = append(result, definition)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func FormalAgentDefinitionByID(id FormalAgentID) (FormalAgentDefinition, bool) {
	definition, ok := formalAgentRegistry[id]
	return definition, ok
}

func formalAgentForSchema(schemaName string) (FormalAgentID, bool) {
	switch strings.TrimSpace(schemaName) {
	case "wardrobe_preparation_v1":
		return FormalAgentWardrobePreparation, true
	case "studio_assistant_v1":
		return FormalAgentStudioAssistant, true
	case "studio_preview_text":
		return FormalAgentStudioTextPreview, true
	case "npc_response_v1":
		return FormalAgentNPCResponse, true
	case "npc_opportunity_decision":
		return FormalAgentNativeCognition, true
	case "diary_material_v1":
		return FormalAgentDiaryMaterial, true
	case "diary_expression_text":
		return FormalAgentDiaryExpression, true
	case "conversation_reply_text":
		return FormalAgentConversationReply, true
	case expressionLearningSchema:
		return FormalAgentExpressionLearning, true
	case directMediaDeliveryCheckSchema, chatToolPreselectSchema, replyEffectPromiseSchema, replyEffectGoNowSchema, routineActionsSchema:
		return FormalAgentReplyActionCheck, true
	case "conversation_turn_response":
		return FormalAgentConversationCognition, true
	case "wake_up_response":
		return FormalAgentWakeUp, true
	case takeoverJudgeSchemaName:
		return FormalAgentTakeoverJudge, true
	case takeoverReplySchemaName:
		return FormalAgentTakeoverReply, true
	case "initialization_response":
		return FormalAgentInitialization, true
	case "persona_compilation_response":
		return FormalAgentPersonaCompilation, true
	case "media_prompt_text":
		return FormalAgentMediaPrompt, true
	case "media_quality_acceptance_response":
		return FormalAgentMediaQuality, true
	case "visual_identity_vision_response":
		return FormalAgentVisualIdentityVision, true
	case "visual_identity_patch_response":
		return FormalAgentVisualIdentityPatch, true
	case "visual_identity_agent_response":
		return FormalAgentVisualIdentity, true
	case "conversation_summary_v1":
		return FormalAgentConversationSummary, true
	case "schedule_response":
		return FormalAgentScheduleGeneration, true
	case "native_cognition_response":
		return FormalAgentNativeCognition, true
	case "daily_review_response":
		return FormalAgentDailyReview, true
	case persistentSwitchAssessmentSchemaName:
		return FormalAgentPersistentSwitch, true
	case "reflection_proposal_v2":
		return FormalAgentReflection, true
	case "schedule_replan_plan":
		return FormalAgentScheduleReplan, true
	case "goal_planner_v1":
		return FormalAgentGoalPlanner, true
	case "goal_evaluation_v1":
		return FormalAgentGoalEvaluation, true
	case "virtual_activity_result":
		return FormalAgentVirtualActivityResult, true
	default:
		return "", false
	}
}

type formalAgentContextKey struct{}

func withFormalAgentDefinition(ctx context.Context, definition FormalAgentDefinition) context.Context {
	return context.WithValue(ctx, formalAgentContextKey{}, definition)
}

func formalAgentDefinitionFromContext(ctx context.Context) (FormalAgentDefinition, bool) {
	definition, ok := ctx.Value(formalAgentContextKey{}).(FormalAgentDefinition)
	return definition, ok
}

// FormalAgentRunInput is the already-assembled typed task input accepted by
// the common Runner. Typed Run* methods remain responsible for assembling it.
type FormalAgentRunInput struct {
	Prompt      PromptAssemblyResult
	Definitions []CapabilityDefinition
	SchemaName  string
	// Variant distinguishes task-owned usages that share an Agent/schema.
	// Empty uses SchemaName for the existing typed-task identity.
	Variant string
	// OutputKind selects an explicit typed-task variant when a shared Agent ID
	// supports both text and structured contracts. Empty keeps the Agent default.
	OutputKind      FormalAgentOutputKind
	EnableThinking  bool
	EnableStreaming bool
	Capability      *ADKCapabilityRequest
	// Invoker binds private task-local tools after canonical registry validation.
	Invoker ADKCapabilityInvoker
}

func (a *App) RunFormalAgent(ctx context.Context, id FormalAgentID, input FormalAgentRunInput) (ADKStructuredTaskResult, error) {
	var scopeErr error
	ctx, scopeErr = a.withDomainPluginScope(ctx)
	if scopeErr != nil {
		return ADKStructuredTaskResult{}, scopeErr
	}
	definition, ok := FormalAgentDefinitionByID(id)
	if !ok {
		return ADKStructuredTaskResult{}, fmt.Errorf("formal_agent_not_registered: %s", id)
	}
	if strings.TrimSpace(input.SchemaName) == "" {
		return ADKStructuredTaskResult{}, errors.New("formal_agent_output_contract_required")
	}
	if input.OutputKind != "" {
		if input.OutputKind != FormalAgentOutputStructured && input.OutputKind != FormalAgentOutputText {
			return ADKStructuredTaskResult{}, errors.New("formal_agent_output_kind_invalid")
		}
		definition.OutputKind = input.OutputKind
	}
	// Normalize only trusted system fragments. Already composed history, current
	// input, images and native transcript content remain byte-for-byte intact.
	input.Prompt = formalPromptAssembly(id, input.Prompt)
	definition.EnableStreaming = input.EnableStreaming
	if id == FormalAgentConversationSummary {
		switch input.SchemaName {
		case "conversation_segment_v1":
			definition.Scenario = "conversation_segment"
		case "conversation_daily_memory_v1":
			definition.Scenario = "conversation_daily_memory"
		}
	}
	variant := firstString(input.Variant, input.SchemaName)
	ctx = withAgentModelRoute(ctx, id, variant)
	return a.RunADKStructuredTask(withFormalAgentDefinition(ctx, definition), ADKStructuredTaskInput{
		AgentID: id, Role: definition.Role, Scenario: definition.Scenario,
		Prompt: input.Prompt, Definitions: input.Definitions, SchemaName: input.SchemaName, TaskVariant: variant,
		EnableThinking: input.EnableThinking, EnableStreaming: input.EnableStreaming,
		TextOutput: definition.OutputKind == FormalAgentOutputText, Capability: input.Capability, Invoker: input.Invoker,
	})
}

// Keep assembler-owned origins aligned when the formal boundary combines
// system messages and retains the non-system messages in their original order.
func formalPromptAssembly(id FormalAgentID, assembly PromptAssemblyResult) PromptAssemblyResult {
	if len(assembly.messageOrigins) == len(assembly.Messages) && len(assembly.messageOrigins) > 0 {
		origins := []promptMessageOrigin{{Source: "trusted_task_configuration", Reason: "task protocol and authorized persona"}}
		for index, message := range assembly.Messages {
			if stringValue(message["role"]) != "system" {
				origins = append(origins, assembly.messageOrigins[index])
			}
		}
		assembly.messageOrigins = origins
	} else {
		assembly.messageOrigins = nil
	}
	assembly.Messages = formalPromptMessages(id, assembly.Messages)
	return assembly
}

// RunFormalAgentStream is the production streaming entry. It uses the same
// registry, Eino Agent and Runner; only RunnerConfig.EnableStreaming changes,
// so tool execution and final decoding cannot drift into a second path.
func (a *App) RunFormalAgentStream(ctx context.Context, id FormalAgentID, input FormalAgentRunInput) (ADKStructuredTaskResult, error) {
	input.EnableStreaming = true
	return a.RunFormalAgent(ctx, id, input)
}

// All registered tasks share one leading protocol boundary, including tasks
// whose input is a multimodal packet rather than a ContextProjection.
func formalPromptMessages(id FormalAgentID, messages []map[string]any) []map[string]any {
	rules := []string{}
	data := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		if stringValue(message["role"]) == "system" {
			rule := systemMessageContent(message)
			if rule != "" && !slices.Contains(rules, rule) {
				rules = append(rules, rule)
			}
		} else {
			data = append(data, formatProviderMessages([]map[string]any{message})[0])
		}
	}
	protocol := strings.Join(rules, "\n\n")
	if !strings.HasPrefix(protocol, "# 运行协议") {
		protocol = "# 运行协议\n\n" + protocol
	}
	return append([]map[string]any{{"role": "system", "content": protocol}}, data...)
}
