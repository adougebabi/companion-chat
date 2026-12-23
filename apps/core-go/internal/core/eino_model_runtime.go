package core

// This file owns the Eino boundary used by the Core model tasks.  Domain code
// continues to receive the bounded ProviderCompletion contract; Eino messages,
// tool schemas and stream readers never cross into persistence or browser DTOs.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cloudwego/eino/callbacks"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	openaiext "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	jsonschema "github.com/eino-contrib/jsonschema"
	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	aimodel "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/model"
	capabilitycontract "github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
)

var errADKFinalContractInvalid = errors.New("adk_final_contract_invalid")

// EinoModelConfig is the transport-neutral configuration needed to construct
// an official Eino model component.
type EinoModelConfig = aimodel.EinoModelConfig

// EinoModelFactory constructs official Eino components.
type EinoModelFactory = aimodel.EinoModelFactory

func NewEinoModelFactory(client *http.Client) EinoModelFactory {
	return aimodel.NewEinoModelFactory(client)
}

// EinoModelCall captures one bounded Generate/Stream call. It is intentionally
// request-scoped; an ADK agent never retains queue permits or mutable persona
// state across calls.
type EinoModelCall struct {
	Assignment        providerAssignment
	Role              string
	Scenario          string
	Priority          int
	DiagnosticID      string
	CorrelationID     string
	Messages          []map[string]any
	Definitions       []CapabilityDefinition
	JSONMode          bool
	SchemaName        string
	ResponseSchema    map[string]any
	EnableThinking    bool
	EnableStreaming   bool
	ProviderRequestID string
	Agent             FormalAgentDefinition
}

type queuedToolCallingChatModel struct {
	inner                     model.ToolCallingChatModel
	provider                  *ProviderClient
	agentName                 string
	role                      string
	scenario                  string
	priority                  int
	diagnosticID              string
	assignment                providerAssignment
	correlationID             string
	sequence                  *atomic.Uint64
	cumulativeInput           *atomic.Int64
	lastInputEstimate         *atomic.Int64
	lastPhysicalResponse      *atomic.Pointer[schema.Message]
	publicationCorrectionUsed *atomic.Bool
	definitions               []CapabilityDefinition
	toolInfos                 []*schema.ToolInfo
	responseFormat            map[string]any
	toolCallFallback          *schema.Message
}

// Retries share a Provider idempotency key, but each actual request records
// its effective model configuration separately. Diagnostics remain best effort.
func (m *queuedToolCallingChatModel) recordPhysicalAttempt(ctx context.Context, requestID string, sequence uint64, attempt int, transport, successStatus string, elapsed time.Duration, attemptErr error) {
	if m.provider == nil || m.provider.DB == nil {
		return
	}
	diagnostics := providerPromptDiagnostics(ctx)
	payload := map[string]any{
		"run_id": firstString(stringValue(diagnostics["run_id"]), m.correlationID), "model_call_id": requestID,
		"physical_attempt_id": randomID("physical_attempt_"), "sequence": sequence, "attempt": attempt, "transport": transport,
		"model_configuration": providerAssignmentDiagnostics(m.assignment),
		"prompt_slots":        diagnostics["prompt_slots"], "source_map": mapValue(diagnostics["context_projection"])["source_map"],
	}
	severity := "info"
	if attemptErr != nil {
		payload["status"] = providerRunStatusForError(attemptErr)
		payload["error_code"] = providerRunErrorCode(attemptErr)
		var response *providerHTTPResponseError
		if errors.As(attemptErr, &response) && response.StatusCode >= 400 && response.StatusCode <= 599 {
			payload["http_status"] = response.StatusCode
		}
		severity = "warning"
	} else {
		payload["status"] = successStatus
	}
	payload["duration_ms"] = elapsed.Milliseconds()
	support, diagnosticCtx := m.provider.runtimeSupport(), context.WithoutCancel(ctx)
	fluctlightID, correlationID := stringValue(diagnostics["fluctlight_id"]), m.correlationID
	go support.RecordDiagnosticEvent(diagnosticCtx, "provider.physical_attempt", severity, fluctlightID, requestID, correlationID, payload)
}

func (m *queuedToolCallingChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if terminal, ok := visibleReplyEndsTurn(ctx, input); ok {
		return terminal, nil
	}
	ctx = withPhysicalRequestObservation(withProviderDiagnosticSecrets(ctx, m.assignment.Secret), m.provider, m.role)
	var err error
	originalInput := input
	originalOpts := opts
	m, opts, err = m.systemOneModelOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	m, opts, err = m.nativeModelOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	m, opts, effectiveResponseFormat, err := m.physicalRequestOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	input, err = m.preparePhysicalInput(ctx, input)
	if err != nil {
		return nil, err
	}
	budgetModel := *m
	budgetModel.responseFormat = effectiveResponseFormat
	if err := budgetModel.recordPhysicalInputDiagnostics(ctx, input); err != nil {
		return nil, err
	}
	sequence := uint64(1)
	if m.sequence != nil {
		sequence = m.sequence.Add(1)
	}
	callCorrelation := fmt.Sprintf("%s:adk:%d", m.correlationID, sequence)
	callRequestID := providerDiagnosticRequestID(m.role, callCorrelation)
	callCtx := withEinoRequestID(withoutProviderQueueBypass(ctx), callRequestID)
	callCtx = withPhysicalModelCallDiagnostics(callCtx, m.correlationID, callRequestID)
	callCtx = budgetModel.withPhysicalPromptBudgetDiagnostics(callCtx, input)
	recordEinoModelInputDiagnostic(callCtx, m.provider, m.role, m.correlationID, sequence, input)
	// The parent turn attempt is intentionally not reused as the physical
	// model-call attempt. Diagnostics and cancellation state must distinguish
	// Generate #1 from Generate #2 while both share one turn correlation.
	callCtx = WithProviderAttemptIdentity(callCtx, randomID("provider_attempt_"))
	callCtx = withProviderTimeout(callCtx, m.assignment.Timeout)
	if tools := m.renderedTools(); len(tools) > 0 {
		diag := providerPromptDiagnostics(callCtx)
		diag["tools"] = tools
		callCtx = WithPromptDiagnostics(callCtx, diag)
	}
	callDiagnosticID := ""
	if m.provider != nil && m.provider.DB != nil {
		callDiagnosticID = m.provider.runtimeSupport().RecordQueuedModelRun(callCtx, m.role, m.assignment.EndpointID, m.assignment.ModelID, m.correlationID, m.scenario, m.priority, einoDiagnosticMessages(input))
	}
	started := time.Now()
	result, err := runProviderQueued(m.provider, callCtx, m.role, m.scenario, m.priority, callDiagnosticID, func(runCtx context.Context) (*schema.Message, error) {
		attempt := 0
		generate := func() (*schema.Message, error) {
			attemptCtx := runCtx
			if gate := systemOnePersona(ctx); conversationPublicationProposal(ctx) || (gate != nil && gate.needsCheck(ctx)) {
				// The inner component's raw proposal must not be published as an
				// Agent event. The outer node will emit only the admitted response;
				// physical input/output diagnostics remain owned by this adapter.
				attemptCtx = callbacks.InitCallbacks(attemptCtx, &callbacks.RunInfo{Name: "system-one-proposal"})
			}
			if err := m.provider.guardVisionInput(attemptCtx, m.assignment, input); err != nil {
				return nil, err
			}
			attempt++
			started := time.Now()
			result, err := m.inner.Generate(attemptCtx, input, opts...)
			status := "completed"
			if err == nil && result == nil {
				status = "empty"
			}
			m.recordPhysicalAttempt(attemptCtx, callRequestID, sequence, attempt, "generate", status, time.Since(started), err)
			return result, err
		}
		if !upstreamModelRetryEnabled(runCtx, m.scenario) {
			return generate()
		}
		return retryUpstreamModelCall(runCtx, m.scenario, generate)
	})
	err = wrapPhysicalProviderRequestError(err)
	if m.lastPhysicalResponse != nil {
		m.lastPhysicalResponse.Store(result)
	}
	if callDiagnosticID != "" && result != nil {
		m.provider.runtimeSupport().UpdateModelRunResponse(callCtx, callDiagnosticID, redactProviderDiagnostic(callCtx, einoMessageRaw(result)))
	}
	recordEinoModelOutputDiagnostic(callCtx, m.provider, m.role, m.correlationID, sequence, result, err)
	m.recordUsageComparison(callCtx, result)
	if callDiagnosticID != "" {
		m.provider.runtimeSupport().UpdateModelRunPromptMetrics(callCtx, callDiagnosticID, einoUsage(result), time.Since(started))
	}
	if err == nil && result != nil {
		if recovered, ok := recoverConversationReplyMessage(ctx, m.provider.runtimeSupport(), result); ok {
			result = recovered
		}
		if correctionErr := validateConversationPublicationCorrection(ctx, result); correctionErr != nil {
			return nil, correctionErr
		}
		if gate := systemOnePersona(ctx); gate != nil {
			candidate, regenerate, gateErr := gate.inspect(ctx, result)
			if gateErr != nil {
				return nil, gateErr
			}
			if regenerate {
				if correctionErr := validateConversationPublicationCorrection(ctx, nil); correctionErr != nil {
					return nil, correctionErr
				}
				return m.Generate(ctx, originalInput, originalOpts...)
			}
			result = candidate
		}
	}
	if err == nil && conversationPublicationProposal(ctx) {
		if correctionErr := validateConversationPublicationCorrection(ctx, result); correctionErr != nil {
			return nil, correctionErr
		}
		if conversationPublicationOmission(ctx, result) && m.publicationCorrectionUsed != nil && m.publicationCorrectionUsed.CompareAndSwap(false, true) {
			correctionCtx := context.WithValue(ctx, conversationPublicationCorrectionKey{}, true)
			corrected := conversationPublicationCorrectionInput(ctx, originalInput)
			correctionCtx = withContinuationPromptSlots(correctionCtx, PromptSlotTrace{SlotID: "publication_correction_feedback", Position: PromptSlotCurrentInput, MessageIndex: len(corrected) - 1, Source: "core_publication_check", Reason: "missing_publication_correction"})
			return m.Generate(correctionCtx, corrected, originalOpts...)
		}
	}

	if err == nil && m.toolCallFallback != nil && result != nil && len(result.ToolCalls) > 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		result = m.toolCallFallback
	}
	result = canonicalizeModelToolNames(result)
	if result != nil {
		recordEinoNativeToolCalls(ctx, callRequestID, sequence, result.ToolCalls)
	}

	return result, err
}

func (m *queuedToolCallingChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if terminal, ok := visibleReplyEndsTurn(ctx, input); ok {
		return assistantMessageStream(terminal), nil
	}
	ctx = withPhysicalRequestObservation(withProviderDiagnosticSecrets(ctx, m.assignment.Secret), m.provider, m.role)
	var err error
	originalInput := input
	originalOpts := opts
	m, opts, err = m.systemOneModelOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	m, opts, err = m.nativeModelOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	m, opts, effectiveResponseFormat, err := m.physicalRequestOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	input, err = m.preparePhysicalInput(ctx, input)
	if err != nil {
		return nil, err
	}
	budgetModel := *m
	budgetModel.responseFormat = effectiveResponseFormat
	if err := budgetModel.recordPhysicalInputDiagnostics(ctx, input); err != nil {
		return nil, err
	}
	sequence := uint64(1)
	if m.sequence != nil {
		sequence = m.sequence.Add(1)
	}
	callCorrelation := fmt.Sprintf("%s:adk:%d", m.correlationID, sequence)
	callRequestID := providerDiagnosticRequestID(m.role, callCorrelation)
	callCtx := withEinoRequestID(withoutProviderQueueBypass(ctx), callRequestID)
	callCtx = WithProviderAttemptIdentity(callCtx, randomID("provider_attempt_"))
	callCtx = withProviderTimeout(callCtx, m.assignment.Timeout)
	callCtx = withPhysicalModelCallDiagnostics(callCtx, m.correlationID, callRequestID)
	callCtx = budgetModel.withPhysicalPromptBudgetDiagnostics(callCtx, input)
	if tools := m.renderedTools(); len(tools) > 0 {
		diag := providerPromptDiagnostics(callCtx)
		diag["tools"] = tools
		callCtx = WithPromptDiagnostics(callCtx, diag)
	}
	recordEinoModelInputDiagnostic(callCtx, m.provider, m.role, m.correlationID, sequence, input)
	callDiagnosticID := ""
	if m.provider != nil && m.provider.DB != nil {
		callDiagnosticID = m.provider.runtimeSupport().RecordQueuedModelRun(callCtx, m.role, m.assignment.EndpointID, m.assignment.ModelID, m.correlationID, m.scenario, m.priority, einoDiagnosticMessages(input))
	}
	started := time.Now()
	observer := newEinoStreamObservation(func(full *schema.Message, streamErr error) {
		if m.lastPhysicalResponse != nil {
			m.lastPhysicalResponse.Store(full)
		}
		if callDiagnosticID != "" && full != nil {
			m.provider.runtimeSupport().UpdateModelRunResponse(callCtx, callDiagnosticID, redactProviderDiagnostic(callCtx, einoMessageRaw(full)))
			m.provider.runtimeSupport().UpdateModelRunPromptMetrics(callCtx, callDiagnosticID, einoUsage(full), time.Since(started))
		}
		recordEinoModelOutputDiagnostic(callCtx, m.provider, m.role, m.correlationID, sequence, full, streamErr)
		m.recordUsageComparison(callCtx, full)
	})
	stream, err := runProviderQueuedStream(m.provider, callCtx, m.role, m.scenario, m.priority, callDiagnosticID, func(runCtx context.Context) (*schema.StreamReader[*schema.Message], error) {
		attempt := 0
		open := func() (*schema.StreamReader[*schema.Message], error) {
			attemptCtx := runCtx
			if gate := systemOnePersona(ctx); conversationPublicationProposal(ctx) || (gate != nil && gate.needsCheck(ctx)) {
				attemptCtx = callbacks.InitCallbacks(attemptCtx, &callbacks.RunInfo{Name: "system-one-proposal"})
			}
			if err := m.provider.guardVisionInput(attemptCtx, m.assignment, input); err != nil {
				return nil, err
			}
			attempt++
			started := time.Now()
			stream, err := m.inner.Stream(attemptCtx, input, opts...)
			status := "opened"
			if err == nil && stream == nil {
				status = "empty"
			}
			m.recordPhysicalAttempt(attemptCtx, callRequestID, sequence, attempt, "stream", status, time.Since(started), err)
			return stream, err
		}
		if !upstreamModelRetryEnabled(runCtx, m.scenario) {
			return open()
		}
		return retryUpstreamModelCall(runCtx, m.scenario, open)
	}, observer.observe, newConversationCandidateObserver(callCtx))
	if err != nil || stream == nil {
		return stream, err
	}
	if m.toolCallFallback != nil {
		// Buffer this final response so no unsolicited ToolCall reaches ADK
		// before the task can enforce its terminal, tool-free decision.
		full, err := consumeSystemOneCandidateStream(ctx, stream)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if full != nil && len(full.ToolCalls) > 0 {
			full = m.toolCallFallback
		}
		full = canonicalizeModelToolNames(full)
		reader, writer := schema.Pipe[*schema.Message](1)
		writer.Send(full, nil)
		writer.Close()
		return reader, nil
	}
	if gate := systemOnePersona(ctx); conversationPublicationProposal(ctx) || (gate != nil && gate.needsCheck(ctx)) {
		full, err := consumeSystemOneCandidateStream(ctx, stream)
		if err != nil {
			return nil, err
		}
		if recovered, ok := recoverConversationReplyMessage(ctx, m.provider.runtimeSupport(), full); ok {
			full = recovered
		}
		if err := validateConversationPublicationCorrection(ctx, full); err != nil {
			return nil, err
		}
		candidate := full
		if gate != nil {
			var regenerate bool
			candidate, regenerate, err = gate.inspect(ctx, full)
			if err != nil {
				return nil, err
			}
			if regenerate {
				if correctionErr := validateConversationPublicationCorrection(ctx, nil); correctionErr != nil {
					return nil, correctionErr
				}
				return m.Stream(ctx, originalInput, originalOpts...)
			}
		}
		if conversationPublicationProposal(ctx) {
			if err := validateConversationPublicationCorrection(ctx, candidate); err != nil {
				return nil, err
			}
			if conversationPublicationOmission(ctx, candidate) && m.publicationCorrectionUsed != nil && m.publicationCorrectionUsed.CompareAndSwap(false, true) {
				correctionCtx := context.WithValue(ctx, conversationPublicationCorrectionKey{}, true)
				corrected := conversationPublicationCorrectionInput(ctx, originalInput)
				correctionCtx = withContinuationPromptSlots(correctionCtx, PromptSlotTrace{SlotID: "publication_correction_feedback", Position: PromptSlotCurrentInput, MessageIndex: len(corrected) - 1, Source: "core_publication_check", Reason: "missing_publication_correction"})
				return m.Stream(correctionCtx, corrected, originalOpts...)
			}
		}
		candidate = canonicalizeModelToolNames(candidate)
		if candidate != nil {
			recordEinoNativeToolCalls(ctx, callRequestID, sequence, candidate.ToolCalls)
		}
		reader, writer := schema.Pipe[*schema.Message](1)
		writer.Send(candidate, nil)
		writer.Close()
		return reader, nil
	}
	adkContext, traceEnabled := adkCapabilityContext(ctx)
	if !traceEnabled || adkContext.Trace == nil {
		return canonicalizeToolStream(stream), nil
	}
	// Keep the native stream intact while recording the formal ToolCall ID as
	// soon as Eino exposes it. Later chunks may repeat/complete the same call;
	// the trace map is an idempotent overwrite for the same physical request.
	return schema.StreamReaderWithConvert(stream, func(message *schema.Message) (*schema.Message, error) {
		message = canonicalizeModelToolNames(message)
		if message != nil {
			adkContext.Refresh.noteModelToolCalls(sequence, message.ToolCalls)
			adkContext.Trace.RecordModelToolCalls(callRequestID, sequence, message.ToolCalls)
		}
		return message, nil
	}), nil
}

func recordEinoNativeToolCalls(ctx context.Context, requestID string, sequence uint64, calls []schema.ToolCall) {
	bridge, ok := adkCapabilityContext(ctx)
	if !ok || len(calls) == 0 {
		return
	}
	bridge.Refresh.noteModelToolCalls(sequence, calls)
	// The tool callback runs in the parent Runner context. Keep the validated
	// physical correction phase with its native call until execution.
	if correcting, _ := ctx.Value(conversationPublicationCorrectionKey{}).(bool); correcting {
		bridge.Trace.RecordPublicationCorrectionToolCalls(requestID, sequence, calls)
		return
	}
	bridge.Trace.RecordModelToolCalls(requestID, sequence, calls)
}

func (m *queuedToolCallingChatModel) preparePhysicalInput(ctx context.Context, input []*schema.Message) ([]*schema.Message, error) {
	if adkContext, ok := adkCapabilityContext(ctx); ok && adkContext.Refresh != nil {
		if bridge, ok := adkContext.Invoker.(*appADKCapabilityInvoker); ok && adkContext.Refresh.base.SystemOneContextSelected {
			_, version, _, err := bridge.app.systemOneService().Settings.Read(ctx)
			adkContext.Refresh.mu.Lock()
			if err == nil && version != adkContext.Refresh.systemOneVersion {
				adkContext.Refresh.dirty = true
				adkContext.Refresh.systemOneVersion = version
			}
			adkContext.Refresh.mu.Unlock()
		}
		refreshed, err := adkContext.Refresh.prepare(ctx, input)
		if err != nil {
			return nil, err
		}
		return m.finishPhysicalInput(ctx, refreshed)
	}
	return m.finishPhysicalInput(ctx, normalizeEinoToolMessageNames(input))
}

func (m *queuedToolCallingChatModel) finishPhysicalInput(ctx context.Context, input []*schema.Message) ([]*schema.Message, error) {
	input = cloneWireToolNames(directImageReplyPhaseInput(ctx, factOnlyPhaseInput(ctx, input)))
	if bridge, ok := adkCapabilityContext(ctx); ok && bridge.Refs != nil {
		bridge.Refs.noteOfferedInfluenceRefs(input)
	}
	return input, nil
}

func (m *queuedToolCallingChatModel) recordPhysicalInputDiagnostics(ctx context.Context, input []*schema.Message) error {
	messages := make([]map[string]any, 0, len(input))
	for _, message := range input {
		if message != nil {
			messages = append(messages, einoBudgetMessage(message))
		}
	}
	tools := RenderCapabilityTools(m.definitions)
	estimated := estimatePromptWireInput(messages, tools, m.responseFormat)
	if m.lastInputEstimate != nil {
		m.lastInputEstimate.Store(int64(estimated))
	}
	toolResultTokens := 0
	for _, message := range messages {
		if stringValue(message["role"]) == "tool" {
			toolResultTokens += estimateProviderMessageTokens(message)
		}
	}
	diagnostics := providerPromptDiagnostics(ctx)
	encoded, err := json.Marshal(map[string]any{"messages": messages, "tools": tools, "response_format": m.responseFormat})
	if err != nil {
		return err
	}
	cumulative := int64(estimated)
	if m.cumulativeInput != nil {
		cumulative = m.cumulativeInput.Add(int64(estimated))
	}
	iteration := uint64(1)
	if m.sequence != nil {
		iteration = m.sequence.Load() + 1
	}
	if m.provider != nil && m.provider.DB != nil {
		m.provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.model.input_budget", "info", "", "", m.correlationID, map[string]any{
			"status": "measured", "policy_version": "prompt-unlimited.v1", "count_mode": "estimated", "estimated_input_tokens": estimated, "cumulative_estimated_input_tokens": cumulative,
			"model": m.assignment.ModelID, "agent": m.agentName, "run_id": firstString(stringValue(diagnostics["run_id"]), m.correlationID),
			"conversation_id": stringValue(diagnostics["conversation_id"]), "iteration": iteration,
			"wire_bytes": len(encoded), "wire_chars": len([]rune(string(encoded))),
			"message_count": len(messages), "tool_count": len(tools), "tool_schema_tokens": EstimatePromptTokens(tools),
			"tool_result_tokens": toolResultTokens, "schema_tokens": EstimatePromptTokens(m.responseFormat),
		})
	}
	return nil
}

func (m *queuedToolCallingChatModel) recordUsageComparison(ctx context.Context, message *schema.Message) {
	if m == nil || m.lastInputEstimate == nil || m.provider == nil || m.provider.DB == nil || message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return
	}
	usage := message.ResponseMeta.Usage
	m.provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.model.usage_comparison", "info", "", "", m.correlationID, map[string]any{
		"count_mode": "estimated", "estimated_input_tokens": m.lastInputEstimate.Load(),
		"provider_prompt_usage": usage.PromptTokens, "provider_completion_usage": usage.CompletionTokens,
		"model": m.assignment.ModelID,
	})
}

func einoBudgetMessage(message *schema.Message) map[string]any {
	value := einoMessageRaw(message)
	delete(value, "finish_reason")
	delete(value, "usage")
	delete(value, "diagnostic_output_truncated")
	if message == nil {
		return value
	}
	if message.ToolCallID != "" {
		value["tool_call_id"] = message.ToolCallID
	}
	return value
}

func withPhysicalModelCallDiagnostics(ctx context.Context, runID, modelCallID string) context.Context {
	diagnostics := providerPromptDiagnostics(ctx)
	if strings.TrimSpace(runID) != "" {
		diagnostics["run_id"] = strings.TrimSpace(runID)
	}
	if strings.TrimSpace(modelCallID) != "" {
		diagnostics["model_call_id"] = strings.TrimSpace(modelCallID)
	}
	return WithPromptDiagnostics(ctx, diagnostics)
}

// ModelRun metrics describe this exact native/repair request. The parent
// Composer's final schema may not be transmitted during native Tool rounds.
// Keep its logical trace separately instead of reporting it as physical input.
func (m *queuedToolCallingChatModel) withPhysicalPromptBudgetDiagnostics(ctx context.Context, input []*schema.Message) context.Context {
	messages := make([]map[string]any, 0, len(input))
	for _, message := range input {
		if message != nil {
			messages = append(messages, einoBudgetMessage(message))
		}
	}
	tools := RenderCapabilityTools(m.definitions)
	diagnostics := providerPromptDiagnostics(ctx)
	projection := cloneMap(mapValue(diagnostics["context_projection"]))
	mapping := physicalModelSourceMap(input, arrayValue(projection["source_map"]))
	var refreshed *modelContextRefreshContent
	if len(projection) > 0 {
		if bridge, ok := adkCapabilityContext(ctx); ok && bridge.Refresh != nil {
			if refreshed = bridge.Refresh.latestPromptOrigins(); refreshed != nil {
				applyRefreshedPromptOrigins(mapping, *refreshed)
				// The original fragment decisions also contain historical turns,
				// which are not replaced by a runtime refresh. Do not present
				// that initial list as the refreshed selection.
				projection["selection_status"] = "initial_assembly_only_after_refresh"
			}
		}
		projection["source_map"] = mapping
		projection["source_map_stage"] = "physical"
		diagnostics["context_projection"] = projection
	}
	diagnostics["prompt_slots"] = physicalPromptSlots(arrayValue(projection["slots"]), mapping, refreshed, tools, m.responseFormat)
	if logical := mapValue(diagnostics["prompt_budget"]); len(logical) > 0 {
		diagnostics["logical_prompt_budget"] = cloneMap(logical)
	}
	estimate := estimatePromptWireInput(messages, tools, m.responseFormat)
	diagnostics["prompt_budget"] = mergeProviderPromptBudgetDiagnostics(nil, messages, tools, m.responseFormat, m.assignment, estimate, arrayValue(mapValue(diagnostics["context_projection"])["source_map"]))
	mapValue(diagnostics["prompt_budget"])["request_stage"] = "physical"
	return WithPromptDiagnostics(ctx, diagnostics)
}

func physicalPromptSlots(logical []any, mapping []map[string]any, refreshed *modelContextRefreshContent, tools []map[string]any, responseFormat map[string]any) []map[string]any {
	slots := make([]map[string]any, 0, len(logical)+len(mapping)+2)
	for _, raw := range logical {
		slot := cloneMap(mapValue(raw))
		position := stringValue(slot["position"])
		if position == string(PromptSlotTools) || position == string(PromptSlotResponseSchema) || refreshed != nil && (position == string(PromptSlotSystem) || position == string(PromptSlotRuntime)) {
			continue
		}
		slots = append(slots, slot)
	}
	messageIndex := func(source string) int {
		for _, item := range mapping {
			if stringValue(item["source"]) == source {
				return intValue(item["index"])
			}
		}
		return -1
	}
	if refreshed != nil {
		found := map[PromptSlotPosition]bool{}
		for _, slot := range refreshed.BudgetTrace.Slots {
			if slot.Position != PromptSlotSystem && slot.Position != PromptSlotRuntime {
				continue
			}
			if slot.Position == PromptSlotSystem {
				slot.MessageIndex = messageIndex("trusted_task_configuration")
			} else {
				slot.MessageIndex = messageIndex("scoped_runtime_projection")
			}
			found[slot.Position] = true
			slots = append(slots, promptSlotTraceMap(slot))
		}
		for _, entry := range []struct {
			position PromptSlotPosition
			source   string
		}{{PromptSlotSystem, "trusted_task_configuration"}, {PromptSlotRuntime, "scoped_runtime_projection"}} {
			if index := messageIndex(entry.source); index >= 0 && !found[entry.position] {
				slots = append(slots, map[string]any{"slot_id": "unknown", "position": entry.position, "message_index": index, "source": "unknown", "reason": "refresh_slot_trace_unavailable"})
			}
		}
	}
	covered := make(map[int]bool)
	for _, slot := range slots {
		if index := intValue(slot["message_index"]); index >= 0 {
			covered[index] = true
		}
	}
	for _, item := range mapping {
		source := stringValue(item["source"])
		if source == "agent_tool_call" || source == "tool_result" || covered[intValue(item["index"])] {
			continue
		}
		reason := "physical_message_not_declared"
		if len(logical) == 0 {
			reason = "caller_did_not_declare_slot"
		}
		slots = append(slots, map[string]any{"slot_id": "unknown", "position": "message", "message_index": item["index"], "source": "unknown", "reason": reason})
	}
	for _, item := range mapping {
		source := stringValue(item["source"])
		if source == "agent_tool_call" || source == "tool_result" {
			slot := map[string]any{"slot_id": source, "position": PromptSlotRecent, "message_index": item["index"], "source": source, "reason": "native_tool_transcript"}
			if callID := stringValue(item["tool_call_id"]); callID != "" {
				slot["tool_call_id"] = callID
			}
			slots = append(slots, slot)
		}
	}
	if len(tools) > 0 {
		names := make([]string, 0, len(tools))
		for _, tool := range tools {
			if name := stringValue(mapValue(tool["function"])["name"]); name != "" {
				names = append(names, name)
			}
		}
		slots = append(slots, map[string]any{"slot_id": PromptSlotToolCatalog, "position": PromptSlotTools, "message_index": -1, "source": "effective_tool_catalog", "reason": "physical_request_policy", "tool_names": names})
	}
	if len(responseFormat) > 0 {
		slots = append(slots, map[string]any{"slot_id": PromptSlotSchema, "position": PromptSlotResponseSchema, "message_index": -1, "source": "task_output_contract", "reason": "effective_physical_response_format"})
	}
	return slots
}

func promptSlotTraceMap(slot PromptSlotTrace) map[string]any {
	result := map[string]any{"slot_id": slot.SlotID, "position": slot.Position, "message_index": slot.MessageIndex, "source": slot.Source, "reason": slot.Reason}
	if len(slot.SourceRefs) > 0 {
		result["source_refs"] = append([]string(nil), slot.SourceRefs...)
	}
	if slot.FragmentKind != "" {
		result["fragment_kind"] = slot.FragmentKind
	}
	return result
}

// Only the system and runtime messages are replaced by the refresh path;
// historical and current-message origins still describe the original input.
func applyRefreshedPromptOrigins(mapping []map[string]any, refreshed modelContextRefreshContent) {
	for _, item := range mapping {
		var origin promptMessageOrigin
		switch stringValue(item["source"]) {
		case "trusted_task_configuration":
			origin = refreshed.SystemOrigin
		case "scoped_runtime_projection":
			origin = refreshed.RuntimeOrigin
		default:
			continue
		}
		delete(item, "source_refs")
		delete(item, "reason")
		delete(item, "source_refs_status")
		if origin.Source == "" {
			item["source_refs_status"] = "unavailable_after_refresh"
			item["source_status"] = "unavailable_after_refresh"
			continue
		}
		item["source_status"] = "declared_by_assembler"
		if len(origin.SourceRefs) > 0 {
			item["source_refs"] = append([]string(nil), origin.SourceRefs...)
		}
		if origin.Reason != "" {
			item["reason"] = origin.Reason
		}
	}
}

func recordEinoModelInputDiagnostic(ctx context.Context, provider *ProviderClient, role, correlationID string, sequence uint64, input []*schema.Message) {
	if provider == nil || provider.DB == nil || provider.DB.Pool() == nil {
		return
	}
	assistantCalls := make(map[string]struct{})
	toolResults := make([]string, 0, 8)
	messageCount := 0
	for _, message := range input {
		if message == nil {
			continue
		}
		messageCount++
		if message.Role == schema.Assistant {
			for _, call := range message.ToolCalls {
				if id := strings.TrimSpace(call.ID); id != "" {
					assistantCalls[id] = struct{}{}
				}
			}
		}
		if message.Role == schema.Tool {
			if id := strings.TrimSpace(message.ToolCallID); id != "" {
				toolResults = append(toolResults, id)
			}
		}
	}
	matched := 0
	for _, id := range toolResults {
		if _, ok := assistantCalls[id]; ok {
			matched++
		}
	}
	diagnostics := providerPromptDiagnostics(ctx)
	fluctlightID := stringValue(diagnostics["fluctlight_id"])
	runID := stringValue(diagnostics["run_id"])
	if runID == "" {
		runID = correlationID
	}
	modelCallID := stringValue(diagnostics["model_call_id"])
	sourceMap := physicalModelSourceMap(input, arrayValue(mapValue(diagnostics["context_projection"])["source_map"]))
	versions := mapValue(mapValue(diagnostics["context_projection"])["versions"])
	sectionTokens := mapValue(mapValue(diagnostics["prompt_budget"])["section_tokens"])
	if adkContext, ok := adkCapabilityContext(ctx); ok && adkContext.Refresh != nil {
		if fresh := adkContext.Refresh.latestProjection(); fresh != nil {
			versions = map[string]any{
				"foundation": fresh.ContextRevision, "current_state": fresh.CurrentStateRevision,
				"current_facts": fresh.CurrentFactsRevision, "life_context": fresh.LifeContextRevision,
				"active_profile": stringValue(mapValue(fresh.PersonalityRuntime)["active_profile_id"]),
			}
		}
		if trace := adkContext.Refresh.latestBudgetTrace(); trace != nil {
			sectionTokens = map[string]any{}
			for section, tokens := range trace.SectionTokens {
				sectionTokens[section] = tokens
			}
		}
	}
	provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.model.input", "info", fluctlightID, "", correlationID, map[string]any{
		"run_id": runID, "model_call_id": modelCallID, "stage": "model_input", "role": role, "sequence": sequence,
		"message_count": messageCount, "tool_result_ids": boundedDiagnosticStrings(toolResults, 32),
		"tool_result_pair_count": matched, "tool_result_pair_status": map[bool]string{true: "present", false: "absent"}[matched > 0],
		"source_map": sourceMap, "context_versions": versions, "section_tokens": sectionTokens,
		"prompt_slots": diagnostics["prompt_slots"],
	})
}

func physicalModelSourceMap(input []*schema.Message, logical []any) []map[string]any {
	lastUser := -1
	for index, message := range input {
		if message != nil && message.Role == schema.User {
			lastUser = index
		}
	}
	mapping := make([]map[string]any, 0, len(input))
	for index, message := range input {
		if message == nil {
			continue
		}
		source := "historical_message"
		origin := map[string]any{}
		if index < len(logical) && stringValue(mapValue(logical[index])["role"]) == string(message.Role) {
			origin = mapValue(logical[index])
		}
		switch {
		case message.Role == schema.System:
			source = "trusted_task_configuration"
		case message.Role == schema.Tool:
			source = "tool_result"
		case message.Role == schema.Assistant && len(message.ToolCalls) > 0:
			source = "agent_tool_call"
		case stringValue(origin["source"]) != "":
			source = stringValue(origin["source"])
		case index == lastUser:
			source = "current_task_input"
		}
		item := map[string]any{"index": index, "role": string(message.Role), "source": source, "estimated_tokens": estimateProviderMessageTokens(einoMessageRaw(message))}
		if status := stringValue(origin["source_status"]); status != "" {
			item["source_status"] = status
		} else if source == "tool_result" || source == "agent_tool_call" {
			item["source_status"] = "native_tool_protocol"
		} else {
			item["source_status"] = "inferred_from_message_shape"
		}
		if refs := origin["source_refs"]; refs != nil {
			item["source_refs"] = refs
		}
		if reason := stringValue(origin["reason"]); reason != "" {
			item["reason"] = reason
		}
		if status := stringValue(origin["source_refs_status"]); status != "" {
			item["source_refs_status"] = status
		}
		if message.Role == schema.Tool && strings.TrimSpace(message.ToolCallID) != "" {
			item["tool_call_id"] = message.ToolCallID
		}
		mapping = append(mapping, item)
	}
	return mapping
}

func recordEinoModelOutputDiagnostic(ctx context.Context, provider *ProviderClient, role, correlationID string, sequence uint64, message *schema.Message, runErr error) {
	if provider == nil || provider.DB == nil || provider.DB.Pool() == nil {
		return
	}
	diagnostics := providerPromptDiagnostics(ctx)
	fluctlightID := stringValue(diagnostics["fluctlight_id"])
	runID := stringValue(diagnostics["run_id"])
	if runID == "" {
		runID = correlationID
	}
	modelCallID := stringValue(diagnostics["model_call_id"])
	callIDs := make([]string, 0, 8)
	if message != nil {
		for _, call := range message.ToolCalls {
			if id := strings.TrimSpace(call.ID); id != "" {
				callIDs = append(callIDs, id)
			}
		}
	}
	status := "completed"
	if runErr != nil {
		status = "failed"
	}
	provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.model.output", "info", fluctlightID, "", correlationID, map[string]any{
		"run_id": runID, "model_call_id": modelCallID, "stage": "model_output", "role": role, "sequence": sequence,
		"status": status, "tool_call_ids": boundedDiagnosticStrings(callIDs, 32),
		"error_code":        providerRunErrorCode(runErr),
		"response_metadata": einoResponseMetadata(message),
	})
}

func boundedDiagnosticStrings(values []string, limit int) []string {
	if limit < 1 {
		return []string{}
	}
	if len(values) > limit {
		values = values[:limit]
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// runProviderQueuedStream keeps the physical queue lease and cancellation
// watcher alive until the returned StreamReader reaches EOF or is closed. A
// plain runProviderQueued call cannot be used here: it would release its
// defer-cancel immediately after receiving the reader, before the provider has
// emitted any bytes.
func runProviderQueuedStream(p *ProviderClient, ctx context.Context, role, scenario string, priority int, diagnosticID string, fn func(context.Context) (*schema.StreamReader[*schema.Message], error), observers ...func(*schema.Message, error)) (*schema.StreamReader[*schema.Message], error) {
	if p == nil {
		return nil, errors.New("provider_unavailable")
	}
	if providerQueueBypassed(ctx) {
		return fn(ctx)
	}
	call := newProviderQueueCallContext(ctx, p.refreshQueueLimits(ctx))
	reader, writer := schema.Pipe[*schema.Message](1)
	runCtx := call.ctx
	stopWatch := p.watchProviderCancellation(runCtx, func() { call.cancel(context.Canceled) })
	go func() {
		defer stopWatch()
		defer call.close()
		releaseRedis, redisEnabled, redisErr := p.acquireProviderRedisSlot(runCtx, role, priority, p.queueFor(role).currentLimit(), diagnosticID)
		if redisErr != nil {
			redisErr = call.resultError(redisErr)
			if diagnosticID != "" {
				p.runtimeSupport().UpdateModelRunState(ctx, diagnosticID, providerRunStatusForError(redisErr), redisErr)
			}
			writer.Send(nil, wrapPhysicalProviderRequestError(redisErr))
			writer.Close()
			return
		}
		if redisEnabled {
			defer releaseRedis()
		}
		err := p.queueFor(role).submit(runCtx, priority, func(taskCtx context.Context) error {
			taskCtx, finish, err := call.startExecution(providerTimeoutFromContext(ctx))
			if err != nil {
				return err
			}
			defer finish()
			if guard := providerExecutionGuard(taskCtx); guard != nil {
				if guardErr := guard(taskCtx); guardErr != nil {
					return guardErr
				}
			}
			inner, streamErr := fn(taskCtx)
			if streamErr != nil {
				return streamErr
			}
			if inner == nil {
				return errors.New("provider_stream_reader_missing")
			}
			var closeOnce sync.Once
			closeInner := func() {
				closeOnce.Do(func() {
					inner.Close()
				})
			}
			defer closeInner()
			innerDone := make(chan struct{})
			defer close(innerDone)
			go func() {
				select {
				case <-taskCtx.Done():
					closeInner()
				case <-innerDone:
				}
			}()
			for {
				message, recvErr := inner.Recv()
				if errors.Is(recvErr, io.EOF) && taskCtx.Err() != nil {
					recvErr = taskCtx.Err()
				}
				for _, observe := range observers {
					observe(message, recvErr)
				}
				if errors.Is(recvErr, io.EOF) {
					return nil
				}
				if recvErr != nil {
					return recvErr
				}
				if writer.Send(message, nil) {
					closeInner()
					return context.Canceled
				}
			}
		}, func(status string, runErr error) {
			if p.DB == nil || diagnosticID == "" {
				return
			}
			if runErr == context.Canceled {
				runErr = call.resultError(runErr)
				status = providerRunStatusForError(runErr)
			}
			p.runtimeSupport().UpdateModelRunState(ctx, diagnosticID, status, runErr)
		})
		err = call.resultError(err)
		for _, observe := range observers {
			terminalErr := err
			if terminalErr == nil {
				terminalErr = io.EOF
			}
			observe(nil, terminalErr)
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			writer.Send(nil, wrapPhysicalProviderRequestError(err))
		}
		writer.Close()
	}()
	return reader, nil
}

func (m *queuedToolCallingChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	wired := cloneWireToolInfos(tools)
	bound, err := m.inner.WithTools(wired)
	if err != nil {
		return nil, err
	}
	sequence := m.sequence
	if sequence == nil {
		sequence = &atomic.Uint64{}
	}
	return &queuedToolCallingChatModel{inner: bound, provider: m.provider, agentName: m.agentName, role: m.role, scenario: m.scenario, priority: m.priority, diagnosticID: m.diagnosticID, assignment: m.assignment, correlationID: m.correlationID, sequence: sequence, cumulativeInput: m.cumulativeInput, lastInputEstimate: m.lastInputEstimate, lastPhysicalResponse: m.lastPhysicalResponse, publicationCorrectionUsed: m.publicationCorrectionUsed, definitions: m.definitions, toolInfos: wired, responseFormat: m.responseFormat}, nil
}

func cloneWireToolInfos(tools []*schema.ToolInfo) []*schema.ToolInfo {
	if len(tools) == 0 {
		return tools
	}
	cloned := make([]*schema.ToolInfo, len(tools))
	for index, info := range tools {
		if info == nil {
			continue
		}
		copyInfo := *info
		canonical := strings.TrimSpace(info.Name)
		wire := capabilitycontract.CapabilityWireName(canonical)
		if wire != canonical {
			capabilitycontract.RememberCapabilityAlias(canonical)
		}
		copyInfo.Name = wire
		cloned[index] = &copyInfo
	}
	return cloned
}

func canonicalizeModelToolNames(message *schema.Message) *schema.Message {
	if message == nil || len(message.ToolCalls) == 0 {
		return message
	}
	// Native model callbacks can publish the original message before Generate
	// returns. Canonicalization must not mutate that concurrently observed value.
	owned := *message
	owned.ToolCalls = append([]schema.ToolCall(nil), message.ToolCalls...)
	for index := range owned.ToolCalls {
		owned.ToolCalls[index].Function.Name = capabilitycontract.CanonicalCapabilityName(owned.ToolCalls[index].Function.Name)
	}
	return &owned
}

func canonicalizeToolStream(stream *schema.StreamReader[*schema.Message]) *schema.StreamReader[*schema.Message] {
	if stream == nil {
		return nil
	}
	return schema.StreamReaderWithConvert(stream, func(message *schema.Message) (*schema.Message, error) {
		message = canonicalizeModelToolNames(message)
		return message, nil
	})
}

func cloneWireToolNames(messages []*schema.Message) []*schema.Message {
	if len(messages) == 0 {
		return messages
	}
	result := make([]*schema.Message, len(messages))
	for index, message := range messages {
		if message == nil {
			continue
		}
		copyMessage := *message
		if len(message.ToolCalls) > 0 {
			copyMessage.ToolCalls = append([]schema.ToolCall(nil), message.ToolCalls...)
			for callIndex := range copyMessage.ToolCalls {
				copyMessage.ToolCalls[callIndex].Function.Name = capabilitycontract.CapabilityWireName(copyMessage.ToolCalls[callIndex].Function.Name)
			}
		}
		if copyMessage.Role == schema.Tool {
			copyMessage.Name = capabilitycontract.CapabilityWireName(copyMessage.Name)
			copyMessage.ToolName = capabilitycontract.CapabilityWireName(copyMessage.ToolName)
		}
		result[index] = &copyMessage
	}
	return result
}

func (m *queuedToolCallingChatModel) renderedTools() []map[string]any {
	if len(m.definitions) > 0 {
		return RenderCapabilityTools(m.definitions)
	}
	if len(m.toolInfos) > 0 {
		result := make([]map[string]any, 0, len(m.toolInfos))
		for _, info := range m.toolInfos {
			if info == nil {
				continue
			}
			result = append(result, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        info.Name,
					"description": info.Desc,
					"parameters":  info.ParamsOneOf,
				},
			})
		}
		return result
	}
	return nil
}

type einoModelResponse struct {
	Message           *schema.Message
	ExecutedToolCalls []schema.ToolCall
	Usage             map[string]any
	FinishReason      string
}

func einoDiagnosticMessages(messages []*schema.Message) []map[string]any {
	result := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		if message == nil {
			continue
		}
		result = append(result, einoMessageRaw(message))
	}
	return result
}

type einoHeaderRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

type einoRequestIDContextKey struct{}

func withEinoRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, einoRequestIDContextKey{}, requestID)
}

func (t einoHeaderRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	for key, value := range t.headers {
		if strings.TrimSpace(value) != "" {
			clone.Header.Set(key, value)
		}
	}
	if requestID, _ := clone.Context().Value(einoRequestIDContextKey{}).(string); strings.TrimSpace(requestID) != "" {
		clone.Header.Set("Idempotency-Key", requestID)
		clone.Header.Set("X-Fluctlight-Provider-Request-Id", requestID)
	}
	response, err := t.base.RoundTrip(clone)
	if err != nil || response == nil || response.StatusCode < 400 {
		return response, err
	}
	return nil, preserveProviderHTTPError(clone, response)
}

func einoHTTPClientWithHeaders(base *http.Client, headers map[string]string) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	clone := *base
	transport := base.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	clone.Transport = einoHeaderRoundTripper{base: transport, headers: headers}
	return &clone
}

func (p *ProviderClient) generateWithEino(ctx context.Context, call EinoModelCall) (einoModelResponse, error) {
	inputGuard, guardErr := providerMessagesToEino(call.Messages)
	if guardErr != nil {
		return einoModelResponse{}, guardErr
	}
	if err := p.guardVisionInput(ctx, call.Assignment, inputGuard); err != nil {
		return einoModelResponse{}, err
	}

	if p == nil {
		return einoModelResponse{}, errors.New("eino_provider_unavailable")
	}
	if adkContext, ok := adkCapabilityContext(ctx); ok {
		return p.generateWithADK(ctx, call, adkContext)
	}
	input, err := providerMessagesToEino(call.Messages)
	if err != nil {
		return einoModelResponse{}, fmt.Errorf("eino_message_encode: %w", err)
	}
	responseFormat, err := einoResponseFormatForRole(call.Role, call.JSONMode, call.SchemaName, call.ResponseSchema)
	if err != nil {
		return einoModelResponse{}, err
	}
	budgetFormat := map[string]any{}
	if call.JSONMode {
		budgetFormat = providerResponseFormatForSchema(call.Role, call.SchemaName, call.ResponseSchema)
	}
	if err := (&queuedToolCallingChatModel{assignment: call.Assignment, definitions: call.Definitions, responseFormat: budgetFormat}).recordPhysicalInputDiagnostics(ctx, input); err != nil {
		return einoModelResponse{}, err
	}
	extra := providerSamplingFields(call.Assignment)
	extra["enable_thinking"] = call.EnableThinking
	if len(call.Definitions) > 1 {
		extra["parallel_tool_calls"] = true
	}
	factory := NewEinoModelFactory(p.HTTP)
	chat, err := factory.NewChatModel(ctx, EinoModelConfig{
		APIKey: call.Assignment.Secret, BaseURL: call.Assignment.BaseURL,
		Model: call.Assignment.ModelID, Timeout: call.Assignment.Timeout,
		HTTPClient:     p.HTTP,
		ResponseFormat: responseFormat, ExtraFields: extra,
	})
	if err != nil {
		return einoModelResponse{}, err
	}
	if len(call.Definitions) > 0 {
		infos, infoErr := capabilityToolInfos(call.Definitions)
		if infoErr != nil {
			return einoModelResponse{}, infoErr
		}
		chat, err = chat.WithTools(infos)
		if err != nil {
			return einoModelResponse{}, fmt.Errorf("eino_tools_bind: %w", err)
		}
	}
	options := []model.Option{
		openaiext.WithExtraHeader(map[string]string{
			"Idempotency-Key":                  call.ProviderRequestID,
			"X-Fluctlight-Provider-Request-Id": call.ProviderRequestID,
		}),
	}
	if len(extra) > 0 {
		options = append(options, openaiext.WithExtraFields(extra))
	}
	message, err := chat.Generate(ctx, input, options...)
	if err != nil {
		return einoModelResponse{}, err
	}
	if message == nil {
		return einoModelResponse{}, errors.New("eino_empty_message")
	}
	result := einoModelResponse{Message: message, Usage: einoUsage(message), FinishReason: "stop"}
	if message.ResponseMeta != nil && strings.TrimSpace(message.ResponseMeta.FinishReason) != "" {
		result.FinishReason = strings.TrimSpace(message.ResponseMeta.FinishReason)
	}
	return result, nil
}

func (p *ProviderClient) generateWithADK(ctx context.Context, call EinoModelCall, adkContext adkConversationContext) (response einoModelResponse, runErr error) {
	var loopResult ADKLoopResult
	defer func() {
		// Record every ADK termination, including setup/binding failures that happen
		// before RunADKLoop can issue a physical model request. Event persistence
		// detaches from caller cancellation in RecordDiagnosticEvent.
		recordADKTerminationDiagnostic(ctx, p, call, loopResult, adkContext.Trace, runErr)
	}()
	if strings.TrimSpace(call.Agent.Name) == "" {
		id, ok := formalAgentForSchema(call.SchemaName)
		if !ok {
			return einoModelResponse{}, fmt.Errorf("formal_agent_not_registered_for_schema: %s", call.SchemaName)
		}
		call.Agent, _ = FormalAgentDefinitionByID(id)
	}
	input, err := providerMessagesToEino(call.Messages)
	if err != nil {
		return einoModelResponse{}, fmt.Errorf("eino_message_encode: %w", err)
	}
	factory := NewEinoModelFactory(p.HTTP)
	responseFormat, formatErr := einoResponseFormatForRole(call.Role, call.JSONMode, call.SchemaName, call.ResponseSchema)
	if formatErr != nil {
		return einoModelResponse{}, formatErr
	}
	extra := providerSamplingFields(call.Assignment)
	extra["enable_thinking"] = call.EnableThinking
	if len(call.Definitions) > 1 {
		extra["parallel_tool_calls"] = true
	}
	requestHTTP := einoHTTPClientWithHeaders(p.HTTP, map[string]string{
		"Idempotency-Key": call.ProviderRequestID, "X-Fluctlight-Provider-Request-Id": call.ProviderRequestID,
	})
	chat, err := factory.NewChatModel(ctx, EinoModelConfig{
		APIKey: call.Assignment.Secret, BaseURL: call.Assignment.BaseURL,
		Model: call.Assignment.ModelID, Timeout: call.Assignment.Timeout,
		HTTPClient:     requestHTTP,
		ResponseFormat: responseFormat, ExtraFields: extra,
	})
	if err != nil {
		return einoModelResponse{}, err
	}
	budgetResponseFormat := map[string]any{}
	if call.JSONMode {
		budgetResponseFormat = providerResponseFormatForSchema(call.Role, call.SchemaName, call.ResponseSchema)
	}
	chat = &queuedToolCallingChatModel{
		inner: chat, provider: p, agentName: call.Agent.Name, role: call.Role, scenario: call.Scenario, priority: call.Priority,
		diagnosticID: call.DiagnosticID, assignment: call.Assignment, correlationID: call.CorrelationID,
		sequence: &atomic.Uint64{}, definitions: call.Definitions, responseFormat: budgetResponseFormat,
		cumulativeInput: &atomic.Int64{}, lastInputEstimate: &atomic.Int64{}, lastPhysicalResponse: &atomic.Pointer[schema.Message]{}, publicationCorrectionUsed: &atomic.Bool{},
	}
	unboundChat := chat
	tools, err := NewADKCapabilityTools(call.Definitions, adkContext.Invoker)
	if err != nil {
		return einoModelResponse{}, err
	}
	infos := make([]*schema.ToolInfo, 0, len(tools))
	for _, candidate := range tools {
		info, infoErr := candidate.Info(ctx)
		if infoErr != nil {
			return einoModelResponse{}, infoErr
		}
		infos = append(infos, info)
	}
	if len(infos) > 0 {
		chat, err = chat.WithTools(infos)
		if err != nil {
			return einoModelResponse{}, fmt.Errorf("eino_tools_bind: %w", err)
		}
	}
	// ADK itself owns the model/tool/result loop. Upstream transport retries
	// stay inside each physical Generate/Stream and reuse that call's request
	// identity, so a retry cannot execute tools again.
	const ownerLifeSchema = "owner_life_request_decision"
	kind, _ := ctx.Value(ownerLifeRequestKindKey{}).(string)
	var ownerRecoveryAction string
	loopCtx := ctx
	if call.SchemaName == ownerLifeSchema {
		ownerRecoveryAction = ownerLifeRequiredRecoveryAction(kind)
		if ownerRecoveryAction != "" {
			loopCtx = withPhysicalModelRequestPolicy(ctx, ownerLifePhysicalRequestPolicy(adkContext.Trace, ""))
		}
	}
	loopResult, runErr = RunADKLoop(loopCtx, ADKLoopConfig{
		Name: call.Agent.Name, Description: call.Agent.Description,
		Model: chat, Tools: tools, MaxIterations: call.Agent.MaxIterations,
		EnableStreaming: call.EnableStreaming,
	}, input)
	preservePhysicalResponseMetadata(loopResult.FinalMessage, unboundChat)
	if runErr != nil {
		return einoModelResponse{}, runErr
	}
	if loopResult.FinalMessage == nil {
		return einoModelResponse{}, errors.New("adk_final_message_missing")
	}
	final := loopResult.FinalMessage
	var initialOwnerDecision string
	if ownerRecoveryAction != "" {
		initialOwnerDecision = ownerLifeExplicitDecision(final.Content)
	}
	ownerExecutionContinued := false
	continueOwnerExecution := func() error {
		ownerExecutionContinued = true
		continuationCtx := ctx
		instruction := "No authoritative execution receipt fulfills this Owner request yet. If you accept, use capability.catalog to load the required capability if needed, then invoke it for the exact requested target and consume its receipt before returning accepted. Catalog and inspection alone do not fulfill the request. Do not repeat committed actions. You may instead reject or defer with an honest public reason. Return the supplied final JSON contract; never describe an uncommitted action as completed."
		if ownerRecoveryAction != "" {
			var err error
			continuationCtx, err = ownerLifeRequiredExecutionContext(ctx, adkContext.Trace, ownerRecoveryAction)
			if err != nil {
				return err
			}
			instruction = "You accepted this Owner request. Invoke the supplied function through the native tool-call channel, using its schema and the exact target above. Do not write tool syntax in the reply. Read the real receipt before reporting the result. Do not repeat a committed action. Finish with decision and a short public reason."
		}
		continuationInput := append([]*schema.Message(nil), input...)
		maxAttempts := 1
		for _, message := range loopResult.Messages {
			// The decision is already known. Copy native exchanges, not an
			// unfulfilled assistant draft that can teach the model to emit
			// the same textual pseudo-call in the action-only request.
			if ownerRecoveryAction == "" || message.Role != schema.Assistant || len(message.ToolCalls) > 0 {
				continuationInput = append(continuationInput, message)
			}
		}
		if ownerRecoveryAction != "" {
			maxAttempts = 2
		}
		feedback := PromptSlotTrace{SlotID: "owner_life_execution_feedback", Position: PromptSlotCurrentInput, MessageIndex: len(continuationInput), Source: "core_owner_life_execution_validation", Reason: "required_execution_receipt_missing"}
		continuationCtx = withContinuationPromptSlots(continuationCtx, feedback)
		for attempt := 0; attempt < maxAttempts; attempt++ {
			if attempt > 0 {
				instruction = "The previous attempt did not produce an execution receipt. You already accepted this request. Use the provided function through the native tool-call channel for the exact Owner target. Do not write a call, XML or tool syntax in assistant text. Read the receipt, then return decision and reason."
			}
			messages := append(continuationInput, schema.UserMessage(renderProviderJSON(map[string]any{
				"required_capabilities": ownerLifeActionNames(kind),
				"instruction":           instruction,
			})))
			continuation, continuationErr := RunADKLoop(continuationCtx, ADKLoopConfig{
				Name: call.Agent.Name + "-owner-execution", Description: "Complete an Owner request using authoritative tools",
				Model: chat, Tools: tools, MaxIterations: call.Agent.MaxIterations, EnableStreaming: call.EnableStreaming,
			}, messages)
			loopResult.Messages = append(loopResult.Messages, continuation.Messages...)
			loopResult.ToolCalls = append(loopResult.ToolCalls, continuation.ToolCalls...)
			loopResult.ToolResults = append(loopResult.ToolResults, continuation.ToolResults...)
			loopResult.FinalMessage = continuation.FinalMessage
			preservePhysicalResponseMetadata(continuation.FinalMessage, unboundChat)
			if continuationErr != nil {
				return continuationErr
			}
			if continuation.FinalMessage != nil && !ownerLifeExecutionMissing(ctx, adkContext.Trace, continuation.FinalMessage.Content) {
				final = continuation.FinalMessage
				return nil
			}
		}
		return errOwnerLifeExecutionMissing
	}
	if call.SchemaName == ownerLifeSchema && ownerLifeExecutionMissing(ctx, adkContext.Trace, final.Content) &&
		(ownerRecoveryAction == "" || initialOwnerDecision == "accepted") {
		if err := continueOwnerExecution(); err != nil {
			return einoModelResponse{}, err
		}
	}
	if conversationPublicationPolicyEnabled(ctx) && !conversationHasAuthoritativeOutput(adkContext.Trace) {
		// A Provider may ignore tool_choice=required and return a final answer.
		// Final text is never converted into a private message, and the tool-free
		// DTO repair path cannot manufacture a publication ToolCall.
		return einoModelResponse{}, fmt.Errorf("%w: conversation_native_output_missing", errADKFinalContractInvalid)
	}
	if call.JSONMode {
		validationSchema := call.ResponseSchema
		validationErr := validateADKFinalContractForSchema(final, call.Role, call.SchemaName, validationSchema, adkContext.Refs)
		if validationErr != nil && visibleReplyCommitted(ctx) {
			// The visible reply already committed. Do not spend another model call repairing cognition JSON.
			final = visibleReplyTerminalMessage(nil)
			loopResult.FinalMessage = final
			validationErr = nil
		}
		if validationErr != nil {
			var truncated *structuredResponseTruncatedError
			if errors.As(validationErr, &truncated) || call.SchemaName == "initialization_response" {
				return einoModelResponse{}, validationErr
			}
			// A second, tool-free model call can correct a malformed final DTO.
			// Missing Owner execution was handled separately above. Keep this
			// format-only repair tool-free so it cannot repeat committed effects.
			correctionInput := append([]*schema.Message(nil), input...)
			repairSlots := make([]PromptSlotTrace, 0)
			for _, message := range loopResult.Messages {
				if message == nil {
					continue
				}
				if message.Role == schema.Assistant && len(message.ToolCalls) == 0 {
					repairSlots = append(repairSlots, PromptSlotTrace{SlotID: "final_repair_candidate", Position: PromptSlotRecent, MessageIndex: len(correctionInput), Source: "previous_model_output", Reason: "final_contract_validation_failed"})
				}
				correctionInput = append(correctionInput, message)
			}
			correctionInput = append(correctionInput, schema.UserMessage(renderProviderJSON(map[string]any{"validation_feedback": validationErr.Error(), "instruction": "Correct the final response contract. Return one complete JSON object matching the supplied response schema, with every required field and no undeclared fields. Preserve valid values from the previous output; use only context references shown in this run. Do not call tools or describe an uncommitted action as completed."})))
			repairSlots = append(repairSlots, PromptSlotTrace{SlotID: "final_validation_feedback", Position: PromptSlotCurrentInput, MessageIndex: len(correctionInput) - 1, Source: "core_final_contract_validation", Reason: "final_contract_validation_failed"})
			repairModel := unboundChat
			if queued, ok := unboundChat.(*queuedToolCallingChatModel); ok {
				copyModel := *queued
				copyModel.definitions = nil // The unbound inner model sends no Tools.
				repairModel = &copyModel
			}
			// Final repair is deliberately tool-free. A task-owned request policy
			// governs the native business loop only; carrying it into this unbound
			// model could emit tool_choice without a Tool catalog.
			repairCtx := withContinuationPromptSlots(finalRepairContext(ctx), repairSlots...)
			correction, correctionErr := RunADKLoop(repairCtx, ADKLoopConfig{Name: call.Agent.Name + "-final-repair", Description: "Correct a final response without tools", Model: repairModel, MaxIterations: 1, EnableStreaming: call.EnableStreaming}, correctionInput)
			preservePhysicalResponseMetadata(correction.FinalMessage, repairModel)
			if correctionErr == nil && correction.FinalMessage != nil && len(correction.ToolCalls) == 0 {
				if err := validateADKFinalContractForSchema(correction.FinalMessage, call.Role, call.SchemaName, validationSchema, adkContext.Refs); err == nil {
					final = correction.FinalMessage
					loopResult.FinalMessage = final
				} else {
					runErr = fmt.Errorf("adk_final_repair_invalid: %w", err)
				}
			} else if correctionErr != nil {
				runErr = fmt.Errorf("adk_final_repair_failed: %w", correctionErr)
			} else {
				runErr = errors.New("adk_final_repair_tool_call_invalid")
			}
			if runErr != nil {
				return einoModelResponse{}, fmt.Errorf("%w: %w: %w", errADKFinalContractInvalid, validationErr, runErr)
			}
		}
	}
	if call.SchemaName == ownerLifeSchema && ownerLifeExecutionMissing(ctx, adkContext.Trace, final.Content) {
		if ownerRecoveryAction == "" || ownerExecutionContinued || initialOwnerDecision == "rejected" || initialOwnerDecision == "deferred" || ownerLifeExplicitDecision(final.Content) != "accepted" {
			return einoModelResponse{}, errOwnerLifeExecutionMissing
		}
		if err := continueOwnerExecution(); err != nil {
			return einoModelResponse{}, err
		}
		if err := validateADKFinalContractForSchema(final, call.Role, call.SchemaName, call.ResponseSchema, adkContext.Refs); err != nil {
			return einoModelResponse{}, err
		}
	}
	// Final output and executed calls are separate contracts. Intermediate
	// calls remain in the execution trace and must never be copied onto the
	// final assistant message, where they could bypass the final output schema.
	finishReason := "stop"
	if final.ResponseMeta != nil && strings.TrimSpace(final.ResponseMeta.FinishReason) != "" {
		finishReason = strings.TrimSpace(final.ResponseMeta.FinishReason)
	}
	var executedTools []schema.ToolCall
	for _, toolCall := range loopResult.ToolCalls {
		// When an Owner action already completed, a tool-free terminal
		// response can discard a raw model callback call before execution.
		if _, invoked := adkContext.Trace.FindResult(toolCall.ID); ownerRecoveryAction == "" || invoked {
			executedTools = append(executedTools, toolCall)
		}
	}
	return einoModelResponse{
		Message: final, ExecutedToolCalls: executedTools,
		Usage: einoUsage(final), FinishReason: finishReason,
	}, nil
}

func validateADKFinalContract(message *schema.Message, role string, outputSchema map[string]any, refs *providerContextRefCodec) error {
	return validateADKFinalContractForSchema(message, role, "", outputSchema, refs)
}

func validateADKFinalContractForSchema(message *schema.Message, role, schemaName string, outputSchema map[string]any, refs *providerContextRefCodec) error {
	if err := validateADKStructuredResponse(message, role); err != nil {
		return err
	}
	parsed, ok, err := parseStructuredCandidatesForRole(role, providerStructuredCandidates(einoMessageRaw(message)))
	if err != nil || !ok {
		return errors.New("adk_final_output_missing")
	}
	if prepared, ok := prepareModelValue(parsed, outputSchema).(map[string]any); ok {
		parsed = prepared
	}
	parsed, _ = dropInvalidCandidateItems(parsed, outputSchema, refs, role, schemaName)
	if refs != nil {
		decoded, decodeErr := refs.decode(parsed)
		if decodeErr != nil {
			return decodeErr
		}
		parsed = decoded.(map[string]any)
	}
	normalizeAbsentAppraisalEvidence(parsed, outputSchema)
	if !usesInitializationObjectFormat(role, schemaName) {
		if err := capabilitycontract.ValidateCapabilitySchemaValue(parsed, outputSchema); err != nil {
			return fmt.Errorf("adk_final_output_invalid: %w", err)
		}
	}
	if err := validateGoalEventCandidates(parsed, refs.currentIndex()); err != nil {
		return err
	}
	for position, raw := range arrayValue(parsed["influences"]) {
		ref := strings.TrimSpace(stringValue(mapValue(raw)["ref"]))
		if ref == "" || len([]rune(ref)) > maxContextReferenceRunes || !contextReferencePattern.MatchString(ref) {
			return fmt.Errorf("decision_influence_%d_ref_invalid", position)
		}
		if refs != nil && !refs.contains(ref) {
			return fmt.Errorf("decision_influence_%d_ref_unknown", position)
		}
	}
	return nil
}

func recordADKTerminationDiagnostic(ctx context.Context, provider *ProviderClient, call EinoModelCall, result ADKLoopResult, trace *ADKCapabilityTrace, runErr error) {
	if provider == nil || provider.DB == nil || provider.DB.Pool() == nil {
		return
	}
	status := "completed"
	reason := "final_message"
	if runErr != nil {
		status = "failed"
		reason = adkTerminationReason(runErr)
	}
	diagnostics := providerPromptDiagnostics(ctx)
	runID := stringValue(diagnostics["run_id"])
	if runID == "" {
		runID = call.CorrelationID
	}
	payload := map[string]any{
		"run_id": runID, "stage": "termination", "status": status, "reason": reason,
		"iterations": result.Iterations, "tool_call_count": len(result.ToolCalls), "tool_result_count": len(result.ToolResults),
	}
	if runErr != nil {
		// Name the step, attempt and recorded cause of the Tool results that
		// did not complete; a no-progress stop otherwise shows only its code.
		if failed := adkFailedToolAttempts(trace); len(failed) > 0 {
			payload["failed_tool_results"] = failed
		}
	}
	var empty *aiagent.EmptyFinalMessageError
	if errors.As(runErr, &empty) {
		payload["response_metadata"] = einoResponseMetadata(empty.Message)
	}
	var truncated *structuredResponseTruncatedError
	if errors.As(runErr, &truncated) {
		metadata := map[string]any{"finish_reason": "length", "structured_content_complete": truncated.contentComplete}
		if truncated.completionTokens > 0 {
			metadata["completion_tokens"] = truncated.completionTokens
		}
		payload["response_metadata"] = metadata
	}
	provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.run.termination", statusSeverity(status), stringValue(diagnostics["fluctlight_id"]), "", call.CorrelationID, payload)
}

func adkTerminationReason(err error) string {
	if err == nil {
		return "final_message"
	}
	var capabilityFailure *CapabilityError
	if errors.As(err, &capabilityFailure) {
		if code := safeStreamTurnErrorCode(capabilityFailure.Code); code != "" {
			return code
		}
	}
	if errors.Is(err, errProviderRequestFailed) {
		return providerRunErrorCode(err)
	}
	if providerToolCallInvalidError(err) {
		return "tool_call_invalid"
	}
	if errors.Is(err, context.Canceled) {
		return "request_cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "request_timeout"
	}
	if errors.Is(err, errReplyMediaNoProgress) {
		return "reply_media_no_progress"
	}
	var truncated *structuredResponseTruncatedError
	if errors.As(err, &truncated) {
		return truncated.Error()
	}
	if code := embeddedToolExecutionErrorCode(err); code != "" {
		return code
	}
	var empty *aiagent.EmptyFinalMessageError
	if errors.As(err, &empty) {
		return "adk_final_message_empty"
	}
	errText := strings.TrimSpace(err.Error())
	if colon := strings.Index(errText, ":"); colon > 0 {
		if code := safeStreamTurnErrorCode(strings.TrimSpace(errText[:colon])); code != "" {
			return code
		}
	}
	if code := safeStreamTurnErrorCode(errText); code != "" {
		return code
	}
	return "adk_run_failed"
}

func wrapPhysicalProviderRequestError(err error) error {
	if err == nil || errors.Is(err, errProviderRequestFailed) || errors.Is(err, errProviderPaused) || errors.Is(err, errProviderInactive) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %w", errProviderRequestFailed, err)
}

// recordADKBoundaryFailureDiagnostic records failures after the native ADK
// loop has returned (for example final contract validation). Those failures
// belong to the Agent boundary and must not create a synthetic Provider model
// run that masks the physical response-bearing call.
func recordADKBoundaryFailureDiagnostic(ctx context.Context, provider *ProviderClient, role, correlationID, code string, diagnostic ...any) {
	if provider == nil || provider.DB == nil || provider.DB.Pool() == nil {
		return
	}
	diagnostics := providerPromptDiagnostics(ctx)
	runID := stringValue(diagnostics["run_id"])
	if runID == "" {
		runID = correlationID
	}
	payload := map[string]any{
		"run_id": runID, "stage": "provider_boundary", "status": "failed", "reason": strings.TrimSpace(code),
		"role": strings.TrimSpace(role), "model_call_id": stringValue(diagnostics["model_call_id"]),
	}
	if len(diagnostic) > 0 {
		if detail := mapValue(diagnostic[0]); len(detail) > 0 {
			payload["parse_diagnostic"] = detail
		}
	}
	provider.runtimeSupport().RecordDiagnosticEvent(ctx, "adk.run.termination", "error", stringValue(diagnostics["fluctlight_id"]), "", correlationID, payload)
}

// mergeADKTraceInvocations joins calls retained by the final assistant event
// with request-scoped native calls from every intermediate ADK round. The
// completion's call order remains authoritative; trace-only calls are appended
// once by their formal call ID.
func mergeADKTraceInvocations(completion []CapabilityInvocation, trace *ADKCapabilityTrace) []CapabilityInvocation {
	invocations, _ := trace.Snapshot()
	if len(invocations) == 0 {
		return completion
	}
	result := append([]CapabilityInvocation(nil), completion...)
	seen := make(map[string]struct{}, len(result)+len(invocations))
	for _, invocation := range result {
		if id := strings.TrimSpace(invocation.CallID); id != "" {
			seen[id] = struct{}{}
		}
	}
	for _, invocation := range invocations {
		id := strings.TrimSpace(invocation.CallID)
		if id != "" {
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
		}
		result = append(result, invocation)
	}
	return result
}

func (p *ProviderClient) streamWithEino(ctx context.Context, assignment providerAssignment, messages []map[string]any, requestID string, onChunk func(string) error) (string, error) {
	input, err := providerMessagesToEino(messages)
	if err != nil {
		return "", fmt.Errorf("eino_message_encode: %w", err)
	}
	if err := p.guardVisionInput(ctx, assignment, input); err != nil {
		return "", err
	}
	if err := (&queuedToolCallingChatModel{assignment: assignment}).recordPhysicalInputDiagnostics(ctx, input); err != nil {
		return "", err
	}
	factory := NewEinoModelFactory(p.HTTP)
	chat, err := factory.NewChatModel(ctx, EinoModelConfig{
		APIKey: assignment.Secret, BaseURL: assignment.BaseURL, Model: assignment.ModelID,
		Timeout: assignment.Timeout, HTTPClient: p.HTTP,
	})
	if err != nil {
		return "", err
	}
	stream, err := chat.Stream(ctx, input, openaiext.WithExtraHeader(map[string]string{
		"Idempotency-Key": requestID, "X-Fluctlight-Provider-Request-Id": requestID,
	}))
	if err != nil {
		return "", err
	}
	defer stream.Close()
	var builder strings.Builder
	for {
		message, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			return "", recvErr
		}
		if message == nil || message.Content == "" {
			continue
		}
		builder.WriteString(message.Content)
		if onChunk != nil {
			if err := onChunk(message.Content); err != nil {
				return "", err
			}
		}
	}
	return builder.String(), nil
}

func einoUsage(message *schema.Message) map[string]any {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return map[string]any{}
	}
	usage := message.ResponseMeta.Usage
	result := map[string]any{"prompt_tokens": usage.PromptTokens, "completion_tokens": usage.CompletionTokens, "total_tokens": usage.TotalTokens}
	// Zero-valued SDK detail structs cannot distinguish omitted breakdowns.
	if usage.PromptTokenDetails.CachedTokens > 0 {
		result["prompt_tokens_details"] = map[string]any{"cached_tokens": usage.PromptTokenDetails.CachedTokens}
	}
	if usage.CompletionTokensDetails.ReasoningTokens > 0 {
		result["completion_tokens_details"] = map[string]any{"reasoning_tokens": usage.CompletionTokensDetails.ReasoningTokens}
	}
	return result
}

func einoMessageRaw(message *schema.Message) map[string]any {
	if message == nil {
		return map[string]any{}
	}
	toolCalls := make([]any, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		toolCalls = append(toolCalls, map[string]any{
			"id": call.ID, "type": firstString(call.Type, "function"),
			"function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments},
		})
	}
	result := map[string]any{
		"role":              string(message.Role),
		"content":           message.Content,
		"tool_calls":        toolCalls,
		"reasoning_content": message.ReasoningContent,
	}
	if message.ToolCallID != "" {
		result["tool_call_id"] = message.ToolCallID
	}
	if name := firstString(message.ToolName, message.Name); name != "" {
		result["name"] = name
	}
	if message.ResponseMeta != nil {
		result["finish_reason"] = message.ResponseMeta.FinishReason
		if message.ResponseMeta.Usage != nil {
			result["usage"] = einoUsage(message)
		}
	}
	if message.Extra["diagnostic_output_truncated"] == true {
		result["diagnostic_output_truncated"] = true
	}
	if len(message.UserInputMultiContent) > 0 {
		parts := make([]any, 0, len(message.UserInputMultiContent))
		for _, part := range message.UserInputMultiContent {
			switch part.Type {
			case schema.ChatMessagePartTypeText:
				parts = append(parts, map[string]any{"type": "text", "text": part.Text})
			case schema.ChatMessagePartTypeImageURL:
				image := map[string]any{}
				if part.Image != nil {
					if part.Image.URL != nil {
						image["url"] = *part.Image.URL
					}
					if part.Image.Detail != "" {
						image["detail"] = string(part.Image.Detail)
					}
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": image})
			}
		}
		result["content"] = parts
	}
	return result
}

// validateADKStructuredResponse is the post-Runner semantic boundary for an
// ADK response. The Runner owns model/tool orchestration; the Provider owns
// the structured output contract. Keeping this check separate lets a tool
// fact remain in the request-scoped trace when the final model response is
// malformed.
func validateADKStructuredResponse(message *schema.Message, role string) error {
	if err := structuredTerminationError(message, role); err != nil {
		return err
	}
	candidates := providerStructuredCandidates(einoMessageRaw(message))
	if len(candidates) == 0 {
		return nil
	}
	_, ok, parseErr := parseStructuredCandidatesForRole(role, candidates)
	if parseErr != nil {
		return fmt.Errorf("adk_structured_response_invalid: %w", parseErr)
	}
	if !ok {
		return errors.New("adk_structured_response_invalid")
	}
	return nil
}

// normalizeEinoNativeToolCalls is the ADK-only bridge from Eino's typed
// schema.Message to the Core invocation contract. It deliberately does not
// inspect Content or ReasoningContent and never derives an ID: Eino's formal
// ToolCall identity is the only execution authority for an ADK round.
func normalizeEinoNativeToolCalls(message *schema.Message, providerRequestID string) ([]CapabilityInvocation, error) {
	if message == nil || len(message.ToolCalls) == 0 {
		return []CapabilityInvocation{}, nil
	}
	raw := make([]any, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		raw = append(raw, map[string]any{
			"id":       call.ID,
			"type":     firstString(call.Type, "function"),
			"function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments},
		})
	}
	return normalizeProviderToolCalls(raw, "", providerRequestID)
}

// normalizeEinoNativeToolCallsIndependently keeps valid typed siblings while
// retaining a bounded error for malformed siblings. It still requires every
// accepted sibling to carry Eino's real ID; no per-position or request-derived
// identity is ever manufactured.
func normalizeEinoNativeToolCallsIndependently(message *schema.Message, providerRequestID string) ([]CapabilityInvocation, error) {
	if message == nil || len(message.ToolCalls) == 0 {
		return []CapabilityInvocation{}, nil
	}
	result := make([]CapabilityInvocation, 0, len(message.ToolCalls))
	var firstErr error
	for index, call := range message.ToolCalls {
		raw := []any{map[string]any{
			"id":       call.ID,
			"type":     firstString(call.Type, "function"),
			"function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments},
		}}
		calls, err := normalizeProviderToolCalls(raw, "", providerRequestID)
		if err != nil {
			if firstErr == nil {
				firstErr = newProviderToolCallNormalizationError(index, providerToolCallNormalizationReasonFromError(err), err)
			}
			continue
		}
		for callIndex := range calls {
			calls[callIndex].Sequence = index
		}
		result = append(result, calls...)
	}
	return result, firstErr
}

// normalizeEinoToolMessageNames bridges Eino's ToolName field to the OpenAI
// wire adapter's Name field. Eino's ToolMessage constructor stores the formal
// capability name in ToolName, while the OpenAI chat envelope serializes Name;
// copying it at the model boundary preserves the call/result name alongside
// the formal tool_call_id without changing the request-scoped ADK messages.
func normalizeEinoToolMessageNames(messages []*schema.Message) []*schema.Message {
	if len(messages) == 0 {
		return messages
	}
	result := make([]*schema.Message, len(messages))
	for index, message := range messages {
		if message == nil {
			continue
		}
		copyMessage := *message
		if copyMessage.Role == schema.Tool && strings.TrimSpace(copyMessage.Name) == "" {
			copyMessage.Name = strings.TrimSpace(copyMessage.ToolName)
		}
		result[index] = &copyMessage
	}
	return result
}

func einoResponseFormat(jsonMode bool, schemaName string, raw map[string]any) (*openaiext.ChatCompletionResponseFormat, error) {
	if !jsonMode {
		return nil, nil
	}
	if strings.TrimSpace(schemaName) == "" || len(raw) == 0 {
		return &openaiext.ChatCompletionResponseFormat{Type: openaiext.ChatCompletionResponseFormatTypeJSONObject}, nil
	}
	encoded, err := json.Marshal(capabilitycontract.StrictModelSchema(raw))
	if err != nil {
		return nil, fmt.Errorf("eino_response_schema_encode: %w", err)
	}
	var parsed jsonschema.Schema
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, fmt.Errorf("eino_response_schema_invalid: %w", err)
	}
	return &openaiext.ChatCompletionResponseFormat{
		Type: openaiext.ChatCompletionResponseFormatTypeJSONSchema,
		JSONSchema: &openaiext.ChatCompletionResponseFormatJSONSchema{
			Name: schemaName, JSONSchema: &parsed, Strict: true,
		},
	}, nil
}

func einoResponseFormatForRole(role string, jsonMode bool, schemaName string, raw map[string]any) (*openaiext.ChatCompletionResponseFormat, error) {
	if usesInitializationObjectFormat(role, schemaName) {
		if !jsonMode {
			return nil, nil
		}
		return &openaiext.ChatCompletionResponseFormat{Type: openaiext.ChatCompletionResponseFormatTypeJSONObject}, nil
	}
	return einoResponseFormat(jsonMode, schemaName, raw)
}

func capabilityToolInfos(definitions []CapabilityDefinition) ([]*schema.ToolInfo, error) {
	capabilitycontract.RememberCapabilityWireNames(definitions)
	tools := make([]*schema.ToolInfo, 0, len(definitions))
	for _, definition := range definitions {
		if strings.TrimSpace(definition.Name) == "" {
			return nil, errors.New("eino_tool_name_required")
		}
		var params *schema.ParamsOneOf
		if len(definition.InputSchema) > 0 {
			encoded, err := json.Marshal(capabilitycontract.ModelToolSchema(definition))
			if err != nil {
				return nil, fmt.Errorf("eino_tool_schema_encode: %w", err)
			}
			var js jsonschema.Schema
			if err := json.Unmarshal(encoded, &js); err != nil {
				return nil, fmt.Errorf("eino_tool_schema_invalid: %w", err)
			}
			params = schema.NewParamsOneOfByJSONSchema(&js)
		}
		tools = append(tools, &schema.ToolInfo{Name: capabilitycontract.CapabilityWireName(definition.Name), Desc: definition.Description, ParamsOneOf: params})
	}
	return tools, nil
}

func providerMessagesToEino(messages []map[string]any) ([]*schema.Message, error) {
	result := make([]*schema.Message, 0, len(messages))
	for index, raw := range messages {
		role := strings.ToLower(strings.TrimSpace(stringValue(raw["role"])))
		if role == "" {
			return nil, fmt.Errorf("message_%d_role_required", index)
		}
		message := &schema.Message{Role: schema.RoleType(role)}
		if calls := raw["tool_calls"]; calls != nil {
			toolCalls, toolErr := einoToolCalls(calls)
			if toolErr != nil {
				return nil, fmt.Errorf("message_%d_tool_calls_invalid: %w", index, toolErr)
			}
			message.ToolCalls = toolCalls
		}
		message.ToolCallID = strings.TrimSpace(stringValue(raw["tool_call_id"]))
		message.ToolName = strings.TrimSpace(stringValue(raw["name"]))
		if role == "tool" {
			message.Name = message.ToolName
		}
		content := raw["content"]
		if parts, ok := content.([]any); ok {
			multi, text, partErr := einoInputParts(parts)
			if partErr != nil {
				return nil, fmt.Errorf("message_%d_parts_invalid: %w", index, partErr)
			}
			message.UserInputMultiContent = multi
			// Eino's OpenAI adapter maps UserInputMultiContent to the wire
			// MultiContent field. Content and MultiContent are mutually exclusive
			// in openai.ChatCompletionMessage; keeping the flattened text here
			// makes multimodal requests fail during JSON marshaling before they
			// reach the Provider. Text-only messages still use Content below.
			if len(multi) == 0 {
				message.Content = text
			}
		} else if parts, ok := content.([]map[string]any); ok {
			asAny := make([]any, len(parts))
			for i := range parts {
				asAny[i] = parts[i]
			}
			multi, text, partErr := einoInputParts(asAny)
			if partErr != nil {
				return nil, fmt.Errorf("message_%d_parts_invalid: %w", index, partErr)
			}
			message.UserInputMultiContent = multi
			if len(multi) == 0 {
				message.Content = text
			}
		} else {
			message.Content, _ = content.(string)
		}
		if role == "assistant" && len(message.UserInputMultiContent) > 0 {
			message.AssistantGenMultiContent = nil
		}
		result = append(result, message)
	}
	return result, nil
}

// einoToolCalls decodes the already-canonical assistant/tool envelope used to
// seed a subsequent Eino request. It intentionally accepts only the formal
// id/name/arguments fields; a missing ID is not repaired from the capability
// name or request position because doing so would create a second execution
// identity outside Eino's native ToolCall channel.
func einoToolCalls(raw any) ([]schema.ToolCall, error) {
	items := toolCallArrayValue(raw)
	result := make([]schema.ToolCall, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for index, item := range items {
		value := mapValue(item)
		if len(value) == 0 {
			return nil, fmt.Errorf("tool call %d must be an object", index)
		}
		function := mapValue(value["function"])
		if kind := strings.TrimSpace(stringValue(value["type"])); kind != "" && kind != "function" {
			return nil, fmt.Errorf("tool call %d type is unsupported", index)
		}
		id := strings.TrimSpace(stringValue(value["id"]))
		canonicalID := strings.TrimSpace(stringValue(value["call_id"]))
		if id != "" && canonicalID != "" && id != canonicalID {
			return nil, fmt.Errorf("tool call %d id fields disagree", index)
		}
		if id == "" {
			id = canonicalID
		}
		if id == "" {
			return nil, fmt.Errorf("tool call %d id is required", index)
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("tool call id %q is duplicated", id)
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(stringValue(function["name"]))
		outerName := strings.TrimSpace(stringValue(value["name"]))
		canonicalName := strings.TrimSpace(stringValue(value["capability_name"]))
		if name != "" && outerName != "" && name != outerName {
			return nil, fmt.Errorf("tool call %q name fields disagree", id)
		}
		if outerName != "" && canonicalName != "" && outerName != canonicalName {
			return nil, fmt.Errorf("tool call %q name fields disagree", id)
		}
		if name == "" {
			name = outerName
		}
		if name == "" {
			name = canonicalName
		}
		if name == "" || len(name) > maxToolNameLength || !toolNamePattern.MatchString(name) {
			return nil, fmt.Errorf("tool call %q name is invalid", id)
		}
		arguments := function["arguments"]
		if arguments == nil {
			arguments = value["arguments"]
		}
		if arguments == nil {
			return nil, fmt.Errorf("tool call %q arguments are required", id)
		}
		normalizedArguments, argumentsErr := normalizeToolArguments(arguments)
		if argumentsErr != nil {
			return nil, fmt.Errorf("tool call %q arguments invalid: %w", id, argumentsErr)
		}
		result = append(result, schema.ToolCall{ID: id, Type: firstString(value["type"], "function"), Function: schema.FunctionCall{Name: name, Arguments: string(normalizedArguments)}})
	}
	return result, nil
}

func einoInputParts(parts []any) ([]schema.MessageInputPart, string, error) {
	result := make([]schema.MessageInputPart, 0, len(parts))
	var text strings.Builder
	for _, raw := range parts {
		part := mapValue(raw)
		switch stringValue(part["type"]) {
		case "text":
			value, _ := part["text"].(string)
			result = append(result, schema.MessageInputPart{Type: schema.ChatMessagePartTypeText, Text: value})
			text.WriteString(value)
		case "image_url":
			image := mapValue(part["image_url"])
			url := stringValue(image["url"])
			detail := schema.ImageURLDetail(strings.ToLower(stringValue(image["detail"])))
			result = append(result, schema.MessageInputPart{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{URL: &url}, Detail: detail}})
		case "image":
			url := stringValue(part["url"])
			mime := stringValue(part["mime_type"])
			result = append(result, schema.MessageInputPart{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{URL: &url, MIMEType: mime}}})
		default:
			return nil, "", fmt.Errorf("unsupported_part_type:%s", stringValue(part["type"]))
		}
	}
	return result, text.String(), nil
}

func conversationPublicationCorrectionInput(ctx context.Context, input []*schema.Message) []*schema.Message {
	corrected := append([]*schema.Message(nil), input...)
	instruction := "The previous response ended without publishing a private reply. Publish the reply now through the native conversation_reply Tool using the authorized conversation context and real Tool results. Generate its arguments yourself. Do not return final prose or cognition JSON in this request."
	if run := replyRunFromContext(ctx); run != nil && run.Settings.Mode == "direct" {
		instruction += ` Put the character's natural reply in text. Use tool receipts internally and keep processing language out of the reply. Report delivery only with real delivery evidence. Supply decision with action_type="reply", a short response_intent and influences=[]. Omit extra fields.`
	}
	return append(corrected, schema.UserMessage(renderProviderJSON(map[string]any{"validation_feedback": "private_reply_not_published", "instruction": instruction})))
}
