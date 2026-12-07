package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	capabilitycontract "github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
)

type adkConversationContextKey struct{}

// ADKCapabilityTrace is request-scoped state used to carry the canonical
// invocation/result pair from an ADK tool callback into Core's existing frozen
// settlement path.
type ADKCapabilityTrace = aiagent.ADKCapabilityTrace

type adkConversationContext struct {
	Invoker ADKCapabilityInvoker
	Trace   *ADKCapabilityTrace
	Refresh *runtimeContextRefresh
	Refs    *providerContextRefCodec
}

func WithADKCapabilityInvoker(ctx context.Context, invoker ADKCapabilityInvoker, trace *ADKCapabilityTrace) context.Context {
	return withADKCapabilityContext(ctx, invoker, trace, nil)
}

func withADKCapabilityContext(ctx context.Context, invoker ADKCapabilityInvoker, trace *ADKCapabilityTrace, refresh *runtimeContextRefresh) context.Context {
	return withADKCapabilityContextRefs(ctx, invoker, trace, refresh, nil)
}

func withADKCapabilityContextRefs(ctx context.Context, invoker ADKCapabilityInvoker, trace *ADKCapabilityTrace, refresh *runtimeContextRefresh, refs *providerContextRefCodec) context.Context {
	return context.WithValue(ctx, adkConversationContextKey{}, adkConversationContext{Invoker: invoker, Trace: trace, Refresh: refresh, Refs: refs})
}

func adkCapabilityContext(ctx context.Context) (adkConversationContext, bool) {
	value, ok := ctx.Value(adkConversationContextKey{}).(adkConversationContext)
	if !ok || value.Invoker == nil {
		return adkConversationContext{}, false
	}
	return value, true
}

type appADKCapabilityInvoker struct {
	app             *App
	request         ADKCapabilityRequest
	trace           *ADKCapabilityTrace
	scopeRegistry   *CapabilityRegistry
	runTools        map[string]bool
	nativeMu        sync.Mutex
	nativeArguments map[string]nativeCallArguments
	// deferredReplyEffects holds, per direct reply call, the change of plans
	// run once that reply is committed (reply_effects.go).
	deferredReplyEffects map[string]deferredReplyEffect
}

type nativeCallArguments struct {
	name, arguments, profile string
}

// ADKCapabilityRequest is the request-scoped identity and projection supplied
// to a surface-specific ADK capability bridge. It contains no App, database
// handle or transaction; the bridge resolves/executes through CapabilityRuntime.
type ADKCapabilityRequest struct {
	AuthorizationPolicy  string
	TargetKind           string
	TargetRef            string
	AuthorizationActorID string
	SubjectActorID       string
	FluctlightID         string
	ConversationID       string
	SourceFactID         string
	ActionID             string
	OperationID          string
	CorrelationID        string
	Surface              CapabilitySurface
	Projection           ContextProjection
}

func newAppADKCapabilityInvoker(app *App, request ADKCapabilityRequest, trace *ADKCapabilityTrace) ADKCapabilityInvoker {
	return newAppADKCapabilityInvokerForContext(context.Background(), app, request, trace)
}

func newAppADKCapabilityInvokerForContext(ctx context.Context, app *App, request ADKCapabilityRequest, trace *ADKCapabilityTrace) ADKCapabilityInvoker {
	if request.Surface == "" {
		request.Surface = CapabilitySurfaceConversation
	}
	if request.TargetKind == "" && request.TargetRef == "" && request.ConversationID != "" {
		request.TargetKind, request.TargetRef = "conversation", request.ConversationID
	}
	return &appADKCapabilityInvoker{app: app, request: request, trace: trace, scopeRegistry: app.capabilityRegistryForContext(ctx)}
}

func (i *appADKCapabilityInvoker) Execute(ctx context.Context, capabilityName string, argumentsJSON string) (string, error) {
	return i.ExecuteWithID(ctx, "", capabilityName, argumentsJSON)
}

func (i *appADKCapabilityInvoker) ExecuteWithID(ctx context.Context, callID, capabilityName string, argumentsJSON string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if i == nil || i.app == nil || i.trace == nil {
		return "", errors.New("adk_capability_invoker_unavailable")
	}
	projection := i.request.Projection
	if adkContext, ok := adkCapabilityContext(ctx); ok {
		if fresh := adkContext.Refresh.latestProjection(); fresh != nil {
			projection = *fresh
		}
	}
	capabilityName = capabilitycontract.CanonicalCapabilityName(capabilityName)
	i.recordADKToolDiagnostic(ctx, "adk.tool.requested", callID, capabilityName, "requested", "", argumentsJSON)
	definition, ok := i.scopeRegistry.Definition(capabilityName)
	knownCapability := ok
	surfaceDenied := knownCapability && i.request.Surface != "" && !definition.SupportsSurface(i.request.Surface)
	callID = strings.TrimSpace(callID)
	if callID == "" {
		i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, "rejected", "adk_tool_call_id_required", argumentsJSON)
		return "", errors.New("adk_tool_call_id_required")
	}
	modelIdentity, ok := i.trace.ModelIdentity(callID)
	if !ok || strings.TrimSpace(modelIdentity.ProviderRequestID) == "" {
		i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, "rejected", "adk_tool_provider_request_identity_missing", argumentsJSON)
		return "", errors.New("adk_tool_provider_request_identity_missing")
	}
	arguments := json.RawMessage(strings.TrimSpace(argumentsJSON))
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	modelArguments := string(arguments)
	if normalized, err := normalizeToolArguments(arguments); err == nil {
		modelArguments = string(normalized)
	}
	original := nativeCallArguments{capabilityName, modelArguments, workingProfileForToolExecution(projection, i.trace)}
	i.nativeMu.Lock()
	previousNative, seen := i.nativeArguments[callID]
	if !seen {
		if i.nativeArguments == nil {
			i.nativeArguments = make(map[string]nativeCallArguments)
		}
		i.nativeArguments[callID] = original
	}
	i.nativeMu.Unlock()
	if seen {
		if previousNative != original {
			i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, "rejected", "adk_tool_call_id_reused", argumentsJSON)
			return "", errors.New("adk_tool_call_id_reused")
		}
	}
	authorizationActorID := strings.TrimSpace(i.request.AuthorizationActorID)
	if authorizationActorID == "" {
		authorizationActorID = strings.TrimSpace(projection.OwnerActorID)
	}
	subjectActorID := firstString(i.request.SubjectActorID, firstString(projection.ReferenceIndex.SpeakerActorID, authorizationActorID))
	operationRoot := firstString(i.request.OperationID, firstString(i.request.ActionID, i.request.SourceFactID))
	if operationRoot == "" {
		return "", errors.New("adk_tool_operation_root_required")
	}
	operationID := "agent_tool_" + stableDigest(fmt.Sprintf("%s\x1f%d\x1f%d\x1f%s", operationRoot, modelIdentity.ModelCallSequence, modelIdentity.ToolIndex, capabilityName))
	if capabilityName == "moment.publish" {
		operationID = conversationMomentOperationID(i.request, operationID)
	}
	workingProfileID := workingProfileForToolExecution(projection, i.trace)
	var expectedPersonaRevision *int
	var expectedOverlayRevision *int
	if capabilityName == personaDetailCapabilityName {
		revision, overlayRevision := personaDetailExpectedRevisions(projection, i.trace, workingProfileID)
		expectedPersonaRevision = &revision
		expectedOverlayRevision = &overlayRevision
	}
	invocations, _ := i.trace.Snapshot()
	invocation := normalizeCapabilityInvocationMetadata(CapabilityInvocation{
		CallID: callID, CapabilityName: capabilityName, Arguments: arguments,
		SourceFactID: firstString(i.request.SourceFactID, projection.SourceFactID), ActionID: i.request.ActionID,
		ProviderRequestID: modelIdentity.ProviderRequestID, Sequence: len(invocations),
		Metadata: InvocationMetadata{WorkingProfileID: workingProfileID, AuthorizationActorID: authorizationActorID, SubjectActorID: subjectActorID, CorrelationID: firstString(providerCorrelation(ctx), firstString(i.request.CorrelationID, "turn:"+i.request.SourceFactID)), OperationID: operationID, FluctlightID: i.request.FluctlightID, ConversationID: i.request.ConversationID, Surface: i.request.Surface, Source: "model_tool"},
	}, i.request.FluctlightID, i.request.ConversationID, i.request.SourceFactID, i.request.SourceFactID, len(invocations))
	invocation.ActionID = i.request.ActionID
	publicationPolicy := conversationPublicationPolicyEnabled(ctx)
	needsReply := publicationPolicy && (modelIdentity.PublicationCorrection ||
		conversationLoopNeedsReplyBeforeModelSequence(ctx, modelIdentity.ModelCallSequence))
	if publicationPolicy && !needsReply {
		if queries := conversationLoadedQueryPhase(ctx); len(queries) > 0 && !containsString(queries, capabilityName) {
			if previous, found := i.trace.FindResult(callID); found {
				return jsonString(map[string]any{"status": previous.Status, "output": previous.Output}), i.trace.ResultFailure(callID)
			}
			result := handledCapabilityResult(invocation, "turn_action_window_closed", "needs_query", map[string]any{"allowed_query_tools": queries, "recovery": "The read-only schemas are loaded. Call one listed query with your own schema-valid arguments. Repeating discovery does not read the facts; no action executed."})
			i.trace.Append(invocation, result)
			return jsonString(map[string]any{"status": result.Status, "output": result.Output}), nil
		}
	}
	if publicationPolicy && capabilityName != conversationReplyCapabilityName && needsReply {
		if previous, found := i.trace.FindResult(callID); found {
			return jsonString(map[string]any{"status": previous.Status, "output": previous.Output}), i.trace.ResultFailure(callID)
		}
		result := handledCapabilityResult(invocation, "turn_action_window_closed", "awaiting_reply", map[string]any{"recovery": "The same query/rejection has repeated without new facts. No further action executed. Call conversation_reply using the existing actual results; do not invent completion or another action."})
		i.trace.Append(invocation, result)
		return jsonString(map[string]any{"status": result.Status, "output": result.Output}), nil
	}
	selection := systemOneSelection(ctx)
	runDenied := i.runTools != nil && !i.runTools[capabilityName] || selection != nil && !selection.installed(capabilityName)
	if !knownCapability || surfaceDenied || runDenied {
		if previous, found := i.trace.FindResult(callID); found {
			return jsonString(map[string]any{"status": previous.Status, "output": previous.Output}), i.trace.ResultFailure(callID)
		}
		if !json.Valid(invocation.Arguments) {
			invocation.Arguments = json.RawMessage(`{}`)
		}
		availability := unavailableCapability(ctx, capabilityName, i.app.capabilityRegistry().Definition)
		if knownCapability {
			availability.ErrorCode = "capability_not_authorized"
		}
		recovery := "No action executed. Discover exact installed names with capability_catalog; reuse the names and schemas returned. Preserve earlier actual results and finish through conversation_reply."
		if availability.ErrorCode == "capability_not_authorized" {
			recovery = "No action executed. This capability is not authorized for the current run or surface; do not request installation or repeat it. Preserve earlier actual results and continue only with permitted capabilities."
		}
		result := handledCapabilityResult(invocation, availability.ErrorCode, "needs_input", map[string]any{"capability_name": capabilityName, "recovery": recovery})
		i.trace.Append(invocation, result)
		i.recordADKToolDiagnostic(ctx, "adk.tool.completed", callID, capabilityName, "handled", availability.ErrorCode, argumentsJSON)
		return jsonString(map[string]any{"status": result.Status, "output": result.Output}), nil
	}
	// Context snapshots are required for contextful capabilities. A
	// contextless capability must not receive a partial identity-only snapshot
	// assembled from an optional/empty Projection: candidate validation would
	// (correctly) reject that incomplete snapshot even though the capability
	// does not need any context slot. The later freeze/bind boundary still
	// attaches the full Core-owned snapshot to every persisted invocation.
	if len(definition.RequiredContext) > 0 {
		invocation.ContextSnapshot = capabilitySnapshotForProjection(projection, definition.RequiredContext, i.request.ActionID)
	}
	capability, _ := i.scopeRegistry.Lookup(capabilityName)
	contract, nativeContract := capability.(nativeToolContract)
	rejectArguments := func(err error) (string, error) {
		warning, disposition, detail := "invalid_arguments", "needs_input", safeToolArgumentFeedback(err)
		if !domainCapabilityEnabled(ctx, capabilityName) {
			warning, disposition, detail = "domain_plugin_disabled", "unavailable", "The capability is disabled; no action was executed."
		}
		if seen {
			if result, found := i.trace.FindResult(callID); found && result.Status == "handled" && stringValue(mapValue(result.Output)["warning_code"]) == warning {
				return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
			}
			return "", errors.New("adk_tool_call_id_reused")
		}
		// Preserve a valid trace envelope even when the model emitted malformed
		// JSON. The original argument bytes remain only in the existing diagnostic.
		if !json.Valid(invocation.Arguments) {
			invocation.Arguments = json.RawMessage(`{}`)
		}
		i.trace.AppendInvocation(invocation)
		result := handledCapabilityResult(invocation, warning, disposition, map[string]any{"detail": detail})
		i.trace.AppendResult(result)
		i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, result.Status, warning, argumentsJSON)
		i.recordADKToolDiagnostic(ctx, "adk.tool.result", callID, capabilityName, result.Status, warning, argumentsJSON)
		return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
	}
	modelDefinition := definition
	if nativeContract {
		modelDefinition = contract.NativeDefinition()
	}
	// The request-bound action uses an empty object as explicit permission
	// to apply the frozen target. Do not normalize away a proposed target
	// and turn that different action into consent for this one.
	if _, bound := capability.(ownerWardrobeCapability); bound && len(decodeObject(arguments)) != 0 {
		return rejectArguments(errors.New("invalid_arguments: call the request-bound wardrobe tool with an empty object"))
	}
	normalizedArguments, normalizeErr := normalizeNativeModelArguments(arguments, modelDefinition)
	if _, direct := capability.(directMainReplyCapability); direct && normalizeErr != nil && directMainInvalidReplyAttempts(i.trace) >= 2 {
		if repaired, changed := recoverDirectReplyOptionalFields(arguments, modelDefinition.InputSchema); changed {
			normalizedArguments, normalizeErr = normalizeNativeModelArguments(repaired, modelDefinition)
		}
	}
	if normalizeErr != nil {
		return rejectArguments(normalizeErr)
	}
	arguments = normalizedArguments
	invocation.Arguments = arguments
	if nativeContract {
		if err := validateNativeArguments(arguments, contract.NativeDefinition()); err != nil {
			return rejectArguments(err)
		}
	}
	if adkContext, ok := adkCapabilityContext(ctx); ok {
		decode := adkContext.Refs.decodeArguments
		switch capability.(type) {
		case directMainReplyCapability:
			// Unresolved influence refs are metadata errors: drop them on the
			// first attempt instead of sending the reply back to the model.
			decode = func(raw json.RawMessage) (json.RawMessage, error) {
				return adkContext.Refs.decodeDirectReplyArguments(raw, projection.ReferenceIndex, true)
			}
		case factOnlyReplyCapability:
			decode = adkContext.Refs.decodePrivateReplyArguments
		case factOnlyMomentCapability:
			decode = adkContext.Refs.decodeReplyArguments
		}
		decoded, err := decode(arguments)
		if err != nil {
			return rejectArguments(err)
		}
		arguments = decoded
	}
	if nativeContract {
		bound, err := contract.BindNativeArguments(arguments, projection)
		if err != nil {
			return rejectArguments(err)
		}
		arguments = bound
	}
	if _, factOnly := capability.(factOnlyMomentCapability); factOnly {
		arguments = canonicalMomentEvidenceArguments(arguments)
	}
	invocation.Arguments = arguments
	// Native call identity is diagnostic correlation only. The stable business
	// operation below is derived from run coordinates and remains unchanged when
	// a retried model emits another native call ID for the same operation.
	if normalizedArguments, normalizeErr := normalizeToolArguments(arguments); normalizeErr == nil {
		if previous, found := i.trace.FindInvocation(callID); found {
			previousArguments, previousErr := normalizeToolArguments(previous.Arguments)
			if previous.Metadata.WorkingProfileID != workingProfileForToolExecution(projection, i.trace) || previous.CapabilityName != capabilityName || previousErr != nil || string(previousArguments) != string(normalizedArguments) {
				i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, "rejected", "adk_tool_call_id_reused", argumentsJSON)
				return "", errors.New("adk_tool_call_id_reused")
			}
			if previousResult, resultFound := i.trace.FindResult(callID); resultFound {
				serialized, err := modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: previousResult}, definition)
				if err != nil {
					return "", err
				}
				return serialized, i.trace.ResultFailure(callID)
			}
			return "", errors.New("adk_tool_result_missing")
		}
	}
	if i.request.Surface == CapabilitySurfaceWakeUp && wakeUpRepeatedRejectedArguments(i.trace, capabilityName, arguments) {
		return "", newCapabilityError("tool_progress_stalled", false, errors.New("tool_progress_stalled: identical arguments were rejected with retry_same_arguments=false"))
	}
	if i.request.Surface == CapabilitySurfaceConversation && chatRepeatedFailedArguments(i.trace, capabilityName, arguments) {
		// A chat turn must still answer. The repeated failed side action is
		// returned to the model as a no-effect result, and the next physical
		// request is narrowed to the reply Tool (conversationReplyAfterStall).
		i.trace.AppendInvocation(invocation)
		result := handledCapabilityResult(invocation, chatToolProgressStalledCode, "stop", map[string]any{
			"retry_same_arguments": false,
			"detail":               "This action already failed with these exact arguments and changed nothing. Stop calling this tool; reply to the user now with " + conversationReplyCapabilityName + " and do not claim the action happened.",
		})
		i.trace.AppendResult(result)
		i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, result.Status, chatToolProgressStalledCode, argumentsJSON)
		i.recordADKToolDiagnostic(ctx, "adk.tool.result", callID, capabilityName, result.Status, chatToolProgressStalledCode, argumentsJSON)
		return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
	}
	if selection := systemOneSelection(ctx); selection != nil && selection.permits(ctx, capabilityName) {
		selection.mu.Lock()
		loaded := selection.loaded[capabilityName]
		selection.mu.Unlock()
		if !loaded && !selection.baselineTool(capabilityName) {
			i.recordADKToolDiagnostic(ctx, "adk.tool.recommendation_warning", callID, capabilityName, "warning", "tool_not_disclosed", argumentsJSON)
		}
	}
	if capabilityName == conversationReplyCapabilityName {
		// What the reply says happened (a picture sent, clothes changed) is run
		// by Core before the reply enters the trace (reply_effects.go), so the
		// settlement chains their receipts ahead of the reply's own. A reply
		// that will be sent back for a same-batch refresh runs nothing yet.
		sentBack := false
		if adkContext, ok := adkCapabilityContext(ctx); ok {
			_, _, sentBack = replyBlockedBySameBatchSideEffect(adkContext.Refresh, modelIdentity.ModelCallSequence, callID, i.app)
		}
		if !sentBack {
			i.applyReplyEffects(ctx, capability, callID, modelIdentity, arguments)
		}
	}
	i.trace.AppendInvocation(invocation)
	if rejection := systemOneRejectNativeTool(ctx, capabilityName, arguments); rejection != "" {
		result := failedCapabilityResultDetail(invocation, rejection, false, "The capability was not admitted for this request")
		i.trace.AppendResult(result)
		return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
	}
	if capabilityName == conversationReplyCapabilityName {
		if adkContext, ok := adkCapabilityContext(ctx); ok {
			if code, detail, blocked := replyBlockedBySameBatchSideEffect(adkContext.Refresh, modelIdentity.ModelCallSequence, callID, i.app); blocked {
				result := CapabilityResult{CallID: callID, CapabilityName: capabilityName, Status: "rejected",
					ErrorCode: code, Output: map[string]any{"detail": detail},
					ProviderRequestID: modelIdentity.ProviderRequestID, CorrelationID: "capability:" + callID}
				i.trace.AppendResult(result)
				i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, result.Status, result.ErrorCode, argumentsJSON)
				return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
			}
		}
	}
	if gate := systemOnePersona(ctx); gate != nil && capabilityName == personaSwitchCapabilityName {
		if revision, adopted := gate.adoptedRevision(ctx); adopted {
			ctx = context.WithValue(ctx, systemOnePersonaExpectedRevisionKey{}, revision)
		}
	}

	targetKind, targetRef := i.request.TargetKind, i.request.TargetRef
	if capabilityName == "media.image.generate" && stringValue(decodeObject(arguments)["delivery_target"]) == "current_moment" && domainCapabilityEnabled(ctx, capabilityName) {
		moment, found := committedMomentResult(i.trace)
		identity, identified := i.trace.ModelIdentity(moment.CallID)
		// A result in the same model response is not evidence the model has
		// consumed it. Bind only a committed result from an earlier response.
		if !found || !identified || identity.ModelCallSequence == 0 || identity.ModelCallSequence >= modelIdentity.ModelCallSequence {
			result := handledCapabilityResult(invocation, "moment_media_target_unavailable", "needs_input", map[string]any{"detail": "No earlier completed Moment in this task is available. Publish the Moment first and use its actual result before requesting its image."})
			i.trace.AppendResult(result)
			i.recordADKToolDiagnostic(ctx, "adk.tool.rejected", callID, capabilityName, result.Status, "moment_media_target_unavailable", argumentsJSON)
			return modelFacingToolResultForContext(ctx, ToolExecutionReceipt{Result: result}, definition)
		}
		targetKind, targetRef = "moment", stringValue(mapValue(moment.Output)["target_ref"])
	}

	i.recordADKToolDiagnostic(ctx, "adk.tool.dispatched", callID, capabilityName, "dispatched", "", argumentsJSON)
	agentDefinition, _ := formalAgentDefinitionFromContext(ctx)
	receipt, execErr := i.app.ExecuteTool(ctx, ToolExecutionRequest{
		AgentID: agentDefinition.ID, RunID: operationRoot,
		CorrelationID:       i.request.CorrelationID,
		AuthorizationPolicy: i.request.AuthorizationPolicy,
		WorkingProfileID:    workingProfileID,
		CapabilityName:      capabilityName, OperationID: operationID,
		NativeToolCallID: callID, ProviderRequestID: modelIdentity.ProviderRequestID,
		AuthorizationActorID: authorizationActorID, FluctlightID: i.request.FluctlightID,
		SubjectActorID: subjectActorID,
		ConversationID: i.request.ConversationID, EvidenceID: firstString(i.request.SourceFactID, projection.SourceFactID),
		Surface: i.request.Surface, Arguments: arguments,
		FrozenContextSnapshot:       invocation.ContextSnapshot,
		ExpectedCorePersonaRevision: expectedPersonaRevision,
		ExpectedOverlayRevision:     expectedOverlayRevision,
		TargetKind:                  targetKind, TargetRef: targetRef,
	})
	result := receipt.Result
	if result.CallID == "" {
		result = CapabilityResult{
			CallID: callID, CapabilityName: capabilityName, Status: "failed", Retryable: true,
			ErrorCode: "tool_execution_failed", ProviderRequestID: modelIdentity.ProviderRequestID,
			CorrelationID: "capability:" + callID, RequiredContext: append([]ContextSlot(nil), definition.RequiredContext...),
		}
		if execErr != nil {
			result.Output = map[string]any{"detail": execErr.Error()}
		}
		receipt = ToolExecutionReceipt{OperationID: operationID, NativeToolCallID: callID, ExecutionCallID: callID, Result: result}
	}
	var runFailure error
	if execErr != nil && result.Retryable {
		runFailure = &agentRunFailure{stage: "tool", code: result.ErrorCode, cause: fmt.Errorf("tool execution %s: %w", result.ErrorCode, execErr)}
		// Persona takeover/switch failures stay fatal: they decide who answers.
		if i.request.Surface == CapabilitySurfaceConversation && capabilityName != conversationReplyCapabilityName && capabilityName != personaTakeoverCapabilityName && capabilityName != personaSwitchCapabilityName {
			// In a chat turn a failed side action (planner, catalogue, image
			// setup) is reported to the model, which can still answer honestly;
			// aborting would lose the whole reply. Its transaction already
			// rolled back, and only the reply itself can end the turn.
			runFailure = nil
			output := cloneMap(mapValue(result.Output))
			if output == nil {
				output = map[string]any{}
			}
			if cause := stringValue(output["detail"]); cause != "" {
				output["cause"] = cause
			} else if execErr != nil {
				output["cause"] = execErr.Error()
			}
			output["retry_same_arguments"], output["effect_applied"] = false, false
			output["detail"] = "This action failed and changed nothing. Do not claim it happened; you may tell the user it did not work this time."
			result.Output = output
			receipt.Result = result
		}
	}
	i.trace.AppendResultWithFailure(result, runFailure)
	if gate := systemOnePersona(ctx); gate != nil && capabilityName == personaSwitchCapabilityName {
		gate.nativeResult(ctx, result)
	}
	if gate := systemOnePersona(ctx); gate != nil && capabilityName == personaSwitchCapabilityName && result.Status == "completed" && stringValue(mapValue(result.Output)["disposition"]) == "applied" {
		gate.mu.Lock()
		gate.switched = true
		gate.mu.Unlock()
	}
	recoveredStale := result.Status == "handled" && mapValue(result.Output)["refresh_context"] == true
	// Going somewhere now starts the activity after the schedule commit, which
	// changes the current life; the reply must see the new context.
	startedNow := capabilityName == scheduleActivityCapabilityName && stringValue(mapValue(mapValue(result.Output)["activity"])["status"]) == "activity_started"
	if errors.Is(execErr, ErrLifeContextStale) || recoveredStale || startedNow || (execErr == nil && receipt.AuthorityRevisions.Before != nil && (result.Status == "completed" || result.Status == "accepted")) {
		if adkContext, ok := adkCapabilityContext(ctx); ok {
			if capabilityName == conversationReplyCapabilityName && (errors.Is(execErr, ErrLifeContextStale) || mapValue(result.Output)["refresh_reply"] == true) {
				adkContext.Refresh.markStaleReply(callID)
			} else {
				adkContext.Refresh.markDirty()
			}
		}
	}
	i.recordADKToolDiagnostic(ctx, "adk.tool.result", callID, capabilityName, result.Status, result.ErrorCode, argumentsJSON)
	if capabilityName == conversationReplyCapabilityName {
		i.runDeferredReplyEffects(ctx, callID, result)
	}
	if capabilityName == conversationReplyCapabilityName && execErr == nil {
		// The Writer, WakeUp and resumed drafts only have their text once
		// published; what the message says happened is run now (T-397).
		i.applyPublishedReplyEffects(ctx, capability, modelIdentity, result)
	}
	if run := replyRunFromContext(ctx); run != nil && capabilityName == conversationReplyCapabilityName {
		run.mu.Lock()
		draftRef := run.DraftRef
		run.mu.Unlock()
		i.app.recordDiagnosticEvent(withProviderDiagnosticSecrets(ctx, run.Assignment.Secret), "reply.tool.result", "info", i.request.FluctlightID, i.request.SourceFactID, i.request.CorrelationID, map[string]any{"run_id": i.request.OperationID, "draft_ref": draftRef, "stage": "reply_result", "status": result.Status, "result": result.Output, "committed": result.Status == "completed"})
	}
	serialized, encodeErr := modelFacingToolResultForContext(ctx, receipt, definition)
	if encodeErr != nil {
		return "", encodeErr
	}
	if runFailure != nil {
		// Runtime/dependency failures terminate this run while the trace retains
		// the invocation and receipt. A non-retryable business rejection is a
		// normal tool result and is returned to the model for another decision.
		return serialized, runFailure
	}
	return serialized, nil
}

func modelFacingToolResultForContext(ctx context.Context, receipt ToolExecutionReceipt, definition CapabilityDefinition) (string, error) {
	visible := modelFacingToolResult(receipt, definition)
	if state, ok := adkCapabilityContext(ctx); ok {
		if invoker, yes := state.Invoker.(*appADKCapabilityInvoker); yes {
			capability, _ := invoker.scopeRegistry.Lookup(definition.Name)
			if contract, native := capability.(nativeToolContract); native && receipt.Result.Status != "handled" && visible["output"] != nil {
				projection := invoker.request.Projection
				if fresh := state.Refresh.latestProjection(); fresh != nil {
					projection = *fresh
				}
				visible["output"] = contract.NativeOutput(visible["output"], projection)
			}
		}
	}

	if adkContext, ok := adkCapabilityContext(ctx); ok && adkContext.Refs != nil {
		encoded, err := adkContext.Refs.encodeResult(visible)
		if err != nil {
			return "", err
		}
		visible = encoded.(map[string]any)
	}
	return jsonString(visible), nil
}

// The native ToolCall ID and the Core receipt remain in the execution trace.
// The model only needs the business result to decide what to do next.
func modelFacingToolResult(receipt ToolExecutionReceipt, definition CapabilityDefinition) map[string]any {
	result := receipt.Result
	visible := map[string]any{"status": result.Status}
	if result.ErrorCode != "" {
		visible["error_code"] = result.ErrorCode
	}
	if result.Retryable {
		visible["retryable"] = true
	}
	if result.Output != nil {
		if outputMap, ok := result.Output.(map[string]any); ok {
			output := cloneMap(outputMap)
			for _, field := range definition.ModelResultOmitFields {
				omitModelResultPath(output, strings.Split(field, "."))
			}
			if definition.Name == wardrobeInspectCapabilityName && stringValue(output["operation"]) == "list" {
				boundModelWardrobeList(output)
			}
			if len(output) > 0 {
				visible["output"] = output
			}
		} else {
			visible["output"] = result.Output
		}
	}
	return visible
}

// The canonical receipt remains complete. A list can be continued with the
// same authorized Tool and the real ID of the final item exposed here.
func boundModelWardrobeList(output map[string]any) {
	const maxItems = 12
	const maxDescriptionRunes = 160
	items := arrayValue(output["items"])
	if len(items) > maxItems {
		items = items[:maxItems]
		output["items"] = items
		output["has_more"] = true
		output["next_cursor"] = stringValue(mapValue(items[len(items)-1])["id"])
		output["can_conclude_absent"] = false
	}
	for _, raw := range items {
		item := mapValue(raw)
		description := []rune(stringValue(item["description"]))
		if len(description) > maxDescriptionRunes {
			item["description"] = string(description[:maxDescriptionRunes])
			item["description_truncated"] = true
		}
	}
}

func omitModelResultPath(value any, path []string) {
	if len(path) == 0 {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		if len(path) == 1 {
			delete(typed, path[0])
			return
		}
		omitModelResultPath(typed[path[0]], path[1:])
	case []any:
		for _, item := range typed {
			omitModelResultPath(item, path)
		}
	}
}

func (i *appADKCapabilityInvoker) recordADKToolDiagnostic(ctx context.Context, eventType, callID, capabilityName, status, errorCode, arguments string) {
	if i == nil || i.app == nil || i.app.DB == nil || i.app.DB.Pool() == nil {
		return
	}
	correlationID := firstString(providerCorrelation(ctx), firstString(i.request.CorrelationID, "turn:"+i.request.SourceFactID))
	diagnostics := providerPromptDiagnostics(ctx)
	runID := stringValue(diagnostics["run_id"])
	if runID == "" {
		runID = correlationID
	}
	modelCallID := stringValue(diagnostics["model_call_id"])
	if i.trace != nil && strings.TrimSpace(callID) != "" {
		if identity, found := i.trace.ModelIdentity(strings.TrimSpace(callID)); found && strings.TrimSpace(identity.ProviderRequestID) != "" {
			modelCallID = identity.ProviderRequestID
		}
	}
	data := map[string]any{
		"run_id": runID, "stage": "tool", "surface": i.request.Surface,
		"model_call_id": modelCallID,
		"call_id":       strings.TrimSpace(callID), "capability": strings.TrimSpace(capabilityName),
		"status": strings.TrimSpace(status), "error_code": strings.TrimSpace(errorCode),
		"arguments": arguments, "arguments_digest": stableDigest(strings.TrimSpace(arguments)),
	}
	if i.trace != nil {
		if result, found := i.trace.FindResult(callID); found && result.Status == status {
			out := mapValue(result.Output)
			if result.Status == "handled" {
				data["warning_code"], data["disposition"] = out["warning_code"], out["disposition"]
				data["effect_applied"], data["mutation_committed"] = false, false
			}
			if adkToolResultProblem(result.Status, result.ErrorCode, out) != "" {
				if detail := adkToolResultDetail(out); detail != "" {
					data["detail"] = detail
				}
			}
			if result.CapabilityName == goalPlannerCommit && out["warnings"] != nil {
				data["warnings"] = out["warnings"]
			}
		}
	}
	newProviderRuntimeSupport(i.app.DB).RecordDiagnosticEvent(ctx, eventType, statusSeverity(status), i.request.FluctlightID, i.request.SourceFactID, correlationID, data)
}

func statusSeverity(status string) string {
	switch strings.TrimSpace(status) {
	case "failed", "rejected", "cancelled", "timeout":
		return "error"
	case "deferred", "accepted_pending", "handled":
		return "notice"
	default:
		return "info"
	}
}

// ADKCapabilityInvoker is the only dependency an ADK tool adapter receives.
// The caller binds a request-scoped CapabilityRuntime closure that owns
// authorization, context snapshots, idempotency and settlement; the adapter
// never receives *App, a repository or a transaction.
type ADKCapabilityInvoker = aiagent.ADKCapabilityInvoker
type ADKCapabilityInvokerWithID = aiagent.ADKCapabilityInvokerWithID
type ADKLoopConfig = aiagent.ADKLoopConfig
type ADKLoopResult = aiagent.ADKLoopResult
type adkCapabilityTool = aiagent.ADKCapabilityTool

// NewADKCapabilityTools exposes only the installed capability schemas and a
// request-scoped executor.
func NewADKCapabilityTools(definitions []CapabilityDefinition, invoker ADKCapabilityInvoker) ([]tool.BaseTool, error) {
	return aiagent.NewADKCapabilityTools(definitions, invoker)
}

// RunADKLoop is the only Eino ADK model/tool event iterator used by Core.
func RunADKLoop(ctx context.Context, config ADKLoopConfig, messages []*schema.Message) (ADKLoopResult, error) {
	return aiagent.RunADKLoop(ctx, config, messages)
}

// ADKStructuredTaskInput is the shared Provider-facing background/conversation
// boundary. Domain callers keep their own result and settlement contracts.
type ADKStructuredTaskInput struct {
	AgentID         FormalAgentID
	Role            string
	Scenario        string
	Prompt          PromptAssemblyResult
	Definitions     []CapabilityDefinition
	SchemaName      string
	TaskVariant     string
	EnableThinking  bool
	EnableStreaming bool
	TextOutput      bool
	Capability      *ADKCapabilityRequest
	Invoker         ADKCapabilityInvoker
}

type ADKStructuredTaskResult struct {
	Completion ProviderCompletion
	Trace      *ADKCapabilityTrace
	Projection *ContextProjection `json:"projection,omitempty"`
}

// RunADKStructuredTask uses the shared surface-aware ADK bridge. It does not
// freeze, settle, publish or open a transaction; the caller owns those rules.
func (a *App) RunADKStructuredTask(ctx context.Context, input ADKStructuredTaskInput) (ADKStructuredTaskResult, error) {
	if a == nil || a.Provider == nil {
		return ADKStructuredTaskResult{}, errors.New("adk_structured_task_provider_unavailable")
	}
	definition, ok := formalAgentDefinitionFromContext(ctx)
	if !ok {
		agentID := input.AgentID
		if agentID == "" {
			agentID, ok = formalAgentForSchema(input.SchemaName)
		}
		if agentID == "" {
			return ADKStructuredTaskResult{}, fmt.Errorf("formal_agent_not_registered_for_schema: %s", strings.TrimSpace(input.SchemaName))
		}
		definition, ok = FormalAgentDefinitionByID(agentID)
		if !ok {
			return ADKStructuredTaskResult{}, fmt.Errorf("formal_agent_not_registered: %s", agentID)
		}
	}
	definition.EnableStreaming = input.EnableStreaming || definition.EnableStreaming
	ctx = withFormalAgentDefinition(ctx, definition)
	if input.AgentID != "" && definition.ID != input.AgentID {
		return ADKStructuredTaskResult{}, errors.New("formal_agent_identity_mismatch")
	}
	input.AgentID = definition.ID
	if strings.TrimSpace(input.Role) == "" {
		input.Role = definition.Role
	}
	if input.Role != definition.Role {
		return ADKStructuredTaskResult{}, errors.New("formal_agent_role_mismatch")
	}
	if input.TextOutput != (definition.OutputKind == FormalAgentOutputText) {
		return ADKStructuredTaskResult{}, errors.New("formal_agent_output_contract_mismatch")
	}
	ctx = withAgentModelRoute(ctx, definition.ID, firstString(input.TaskVariant, input.SchemaName))
	if binding := input.Prompt.providerBinding; binding != nil {
		if binding.role != input.Role {
			return ADKStructuredTaskResult{}, errors.New("formal_agent_prompt_binding_role_mismatch")
		}
		if existing, ok := providerAssignmentSnapshot(ctx, input.Role); ok {
			if !reflect.DeepEqual(existing, binding.assignment) {
				return ADKStructuredTaskResult{}, errors.New("formal_agent_prompt_binding_conflict")
			}
		} else {
			ctx = withFrozenProviderAssignment(ctx, input.Role, binding.assignment)
		}
	}
	if len(input.Definitions) > 0 && input.Capability == nil && input.Invoker == nil {
		return ADKStructuredTaskResult{}, errors.New("adk_structured_task_capability_context_required")
	}
	if err := validateADKCapabilityDefinitionsForContext(ctx, a, input.Definitions, firstCapabilitySurface(input.Capability)); err != nil {
		return ADKStructuredTaskResult{}, err
	}
	var selectionErr error
	ctx, input.Definitions, selectionErr = a.prepareSystemOneTools(ctx, input)
	if selectionErr != nil {
		return ADKStructuredTaskResult{}, selectionErr
	}
	trace := &ADKCapabilityTrace{}
	request := ADKCapabilityRequest{Surface: definition.DefaultSurface}
	if input.Capability != nil {
		request = *input.Capability
	}
	var invoker ADKCapabilityInvoker = input.Invoker
	if invoker == nil {
		invoker = newAppADKCapabilityInvokerForContext(ctx, a, request, trace)
	}
	if scoped, ok := invoker.(*appADKCapabilityInvoker); ok {
		scoped.runTools = make(map[string]bool, len(input.Definitions))
		for _, definition := range input.Definitions {
			scoped.runTools[definition.Name] = true
		}
	}
	var refs *providerContextRefCodec
	if input.Capability != nil {
		var refErr error
		refs, refErr = newProviderContextRefCodec(request.Projection.ReferenceIndex)
		if refErr != nil {
			return ADKStructuredTaskResult{Trace: trace}, refErr
		}
	}
	var refresh *runtimeContextRefresh
	if plan := runtimeContextRefreshPlan(ctx); plan != nil {
		refresh = &runtimeContextRefresh{refresh: plan, base: request.Projection, systemOneVersion: request.Projection.SystemOneContextVersion,
			systemOriginIndex:  promptMessageOriginIndex(input.Prompt, "trusted_task_configuration"),
			runtimeOriginIndex: promptMessageOriginIndex(input.Prompt, "scoped_runtime_projection")}
	}
	ctx = withADKCapabilityContextRefs(ctx, invoker, trace, refresh, refs)
	// Clock rules switch in Core before the first model call; the refreshed
	// context carries the new persona. One switch per run: a scheduled switch
	// skips this run's System One gate.
	scheduledSwitch := false
	if input.Capability != nil && refresh != nil && systemOnePersonaInstalled(input.Definitions) {
		if scheduledSwitch = a.applyScheduledPersonaSwitch(ctx, request, definition.ID); scheduledSwitch {
			refresh.markDirty()
		}
	}
	if !scheduledSwitch && input.Capability != nil && refresh != nil && systemOnePersonaInstalled(input.Definitions) && a.systemOneService().Enabled(ctx, "persona.switch") {
		ctx = context.WithValue(ctx, systemOnePersonaKey{}, &systemOnePersonaAdmission{app: a, request: request})
	}
	if strings.TrimSpace(input.Scenario) != "" {
		ctx = WithProviderScenario(ctx, input.Scenario)
	}
	if !validAssembledProviderMessages(input.Prompt.Messages) {
		return ADKStructuredTaskResult{Trace: trace}, errors.New("adk_structured_task_prompt_invalid")
	}
	ctx, err := projectFormalPromptBoundary(ctx, input)
	if err != nil {
		return ADKStructuredTaskResult{Trace: trace}, err
	}
	record, prior, admissionErr := a.admitFormalRun(ctx, definition, input)
	if admissionErr != nil || prior != nil {
		if prior != nil {
			return *prior, admissionErr
		}
		return ADKStructuredTaskResult{Trace: trace}, admissionErr
	}
	completion, err := a.Provider.AgentAssembledCompletion(ctx, input.Role, input.Prompt.Messages, input.Definitions, input.SchemaName, input.Prompt.ResponseFormat, !input.TextOutput, input.EnableThinking)
	result := ADKStructuredTaskResult{Completion: completion, Trace: trace, Projection: refresh.latestProjection()}
	if persistErr := a.finishFormalRun(ctx, record, result, err); persistErr != nil {
		return result, errors.Join(err, persistErr)
	}
	return result, err
}

func firstCapabilitySurface(request *ADKCapabilityRequest) CapabilitySurface {
	if request == nil || request.Surface == "" {
		return CapabilitySurfaceConversation
	}
	return request.Surface
}

func validateADKCapabilityDefinitions(app *App, definitions []CapabilityDefinition, surface CapabilitySurface) error {
	return validateADKCapabilityDefinitionsForContext(context.Background(), app, definitions, surface)
}

func validateADKCapabilityDefinitionsForContext(ctx context.Context, app *App, definitions []CapabilityDefinition, surface CapabilitySurface) error {
	if len(definitions) == 0 {
		return nil
	}
	if app == nil {
		return errors.New("adk_capability_registry_unavailable")
	}
	registry := app.capabilityRegistryForContext(ctx)
	if registry == nil {
		return errors.New("adk_capability_registry_unavailable")
	}
	seen := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		if _, duplicate := seen[definition.Name]; duplicate {
			return fmt.Errorf("adk_capability_definition_duplicate: %s", definition.Name)
		}
		seen[definition.Name] = struct{}{}
		canonical, ok := registry.Definition(definition.Name)
		if !ok {
			return fmt.Errorf("adk_capability_definition_unknown: %s", definition.Name)
		}
		if canonical.InternalOnly {
			return fmt.Errorf("adk_capability_definition_internal: %s", definition.Name)
		}
		if !reflect.DeepEqual(canonical, definition) {
			return fmt.Errorf("adk_capability_definition_mismatch: %s", definition.Name)
		}
	}
	return nil
}
