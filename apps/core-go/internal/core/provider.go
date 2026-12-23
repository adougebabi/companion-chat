package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	einoschema "github.com/cloudwego/eino/schema"
	capabilitycontract "github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// ProviderDatabase is the minimal database access contract needed by ProviderClient.
type ProviderDatabase interface {
	Pool() *pgxpool.Pool
}

type ProviderClient struct {
	DB          ProviderDatabase
	SettingsKey []byte
	HTTP        *http.Client
	runtime     ProviderRuntimeSupport
	queueMu     sync.Mutex
	generated   *providerQueue
	embedding   *providerQueue
	capacities  map[string]*providerQueue
	redis       redis.UniversalClient
	redisID     string
}

// SetRuntimeSupport wires the narrow persistence/diagnostics support used by
// each physical model call. It must not receive *App or a domain repository.
func (p *ProviderClient) SetRuntimeSupport(support ProviderRuntimeSupport) {
	if p != nil {
		p.runtime = support
	}
}

func (p *ProviderClient) runtimeSupport() ProviderRuntimeSupport {
	if p != nil && p.runtime != nil {
		return p.runtime
	}
	if p == nil {
		return providerRuntimeSupport{}
	}
	return newProviderRuntimeSupport(p.DB)
}

// SetRedisClient enables the optional cross-process queue coordinator. Redis
// failures intentionally fall back to the existing local queue so synchronous
// provider calls remain available during a Redis outage.
func (p *ProviderClient) SetRedisClient(client redis.UniversalClient, processID string) {
	if p == nil {
		return
	}
	p.redis = client
	p.redisID = strings.TrimSpace(processID)
}

type providerAssignment struct {
	Role                      string
	SourceBindingRole         string
	BindingRevision           int64
	EndpointRevision          int64
	CredentialRevision        int64
	EndpointID                string
	SecretPurpose             string
	BaseURL                   string
	ModelID                   string
	Secret                    string
	Timeout                   time.Duration
	TokenBudget               int
	ContextWindowTokens       int
	MaxInputTokens            int
	PromptBudgetPolicyVersion string
	Temperature               *float64
	TopP                      *float64
}

const (
	initializationMinimumOutputReserveTokens = 8192
	initializationMinimumRequestTimeout      = 10 * time.Minute
)

// providerAssignmentForScenario grants initialization its operation-owned
// deadline without changing the configured output reserve or input/context
// limits. The physical request budget guard remains authoritative; a dense
// response that exhausts the configured output must fail explicitly.
func providerAssignmentForScenario(assignment providerAssignment, scenario string) (providerAssignment, error) {
	if strings.TrimSpace(scenario) != "initialization" {
		return assignment, nil
	}
	if assignment.Timeout < initializationMinimumRequestTimeout {
		assignment.Timeout = initializationMinimumRequestTimeout
	}
	return assignment, nil
}

// providerRoleUnassignedError identifies a missing binding at the role lookup,
// rather than interpreting an arbitrary downstream database no-rows error.
type providerRoleUnassignedError struct {
	role  string
	cause error
}

func (e *providerRoleUnassignedError) Error() string {
	return fmt.Sprintf("provider role %s unavailable: %v", e.role, e.cause)
}

func (e *providerRoleUnassignedError) Unwrap() error { return e.cause }

type providerRoleLookupReadError struct {
	role  string
	cause error
}

func (e *providerRoleLookupReadError) Error() string {
	return fmt.Sprintf("provider role %s unavailable: %v", e.role, e.cause)
}
func (e *providerRoleLookupReadError) Unwrap() error { return e.cause }

func providerAssignmentLookupError(role string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &providerRoleUnassignedError{role: role, cause: err}
	}
	return &providerRoleLookupReadError{role: role, cause: err}
}

func (p *ProviderClient) assignment(ctx context.Context, role string) (providerAssignment, error) {
	if !validProviderRole(role) {
		return providerAssignment{}, fmt.Errorf("provider role %s invalid", role)
	}
	if value, ok := providerAssignmentSnapshot(ctx, role); ok {
		return value, nil
	}
	var endpointID, baseURL, modelID, purpose, capabilityStatus, sourceBindingRole string
	var bindingRevision, endpointRevision, credentialRevision int64
	var temperature, topP *float64
	var ciphertext, nonce []byte
	var timeoutSeconds, tokenBudget, contextWindowTokens, maxInputTokens int
	var promptBudgetPolicyVersion string
	bindingRole := providerBindingRole(role)
	candidates := agentModelBindingCandidates(ctx, bindingRole)
	defaultBindingRole := candidates[len(candidates)-1]
	err := p.DB.Pool().QueryRow(ctx, `
		WITH selected AS (
		 SELECT * FROM public.model_roles
		 WHERE role=ANY($1::text[]) OR ($2='generic_llm' AND role IN ('action_realization','cognitive_assessment','interaction','reflection','initialization','media_prompt'))
		 ORDER BY COALESCE(array_position($1::text[],role),100+CASE WHEN role='action_realization' THEN 1 WHEN role='cognitive_assessment' THEN 2 WHEN role='interaction' THEN 3 WHEN role='reflection' THEN 4 WHEN role='initialization' THEN 5 ELSE 6 END)
		 LIMIT 1
		)
		SELECT COALESCE(e.id,''),COALESCE(e.base_url,''),r.model_id,COALESCE(e.secret_purpose,''),r.timeout_seconds,r.token_budget,COALESCE(e.capability_status,''),
		       r.context_window_tokens,r.max_input_tokens,r.prompt_budget_policy_version,r.role,
		       COALESCE((SELECT revision FROM public.configuration_revisions WHERE resource_key='binding:'||r.role),0),
		       COALESCE((SELECT revision FROM public.configuration_revisions WHERE resource_key='endpoint:'||e.id),0),
		       COALESCE((SELECT revision FROM public.configuration_revisions WHERE resource_key='secret:'||e.secret_purpose),0),
		       s.ciphertext,s.nonce,r.temperature,r.top_p
		FROM selected r
		LEFT JOIN public.provider_endpoints e ON e.id = r.provider_endpoint_id
		LEFT JOIN public.setting_secrets s ON s.purpose=e.secret_purpose
	`, candidates, defaultBindingRole).Scan(&endpointID, &baseURL, &modelID, &purpose, &timeoutSeconds, &tokenBudget, &capabilityStatus, &contextWindowTokens, &maxInputTokens, &promptBudgetPolicyVersion, &sourceBindingRole, &bindingRevision, &endpointRevision, &credentialRevision, &ciphertext, &nonce, &temperature, &topP)
	if err != nil {
		return providerAssignment{}, providerAssignmentLookupError(defaultBindingRole, err)
	}
	if endpointID == "" || modelID == "" {
		return providerAssignment{}, fmt.Errorf("provider role %s unavailable: configured endpoint or model missing", sourceBindingRole)
	}
	if strings.EqualFold(capabilityStatus, "failed") {
		return providerAssignment{}, fmt.Errorf("provider role %s preflight failed", sourceBindingRole)
	}
	secret := ""
	if ciphertext != nil {
		secret, err = decryptSecret(p.SettingsKey, purpose, nonce, ciphertext)
		if err != nil {
			return providerAssignment{}, err
		}
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 120
	}
	return providerAssignment{
		Role: defaultBindingRole, SourceBindingRole: sourceBindingRole, BindingRevision: bindingRevision, EndpointRevision: endpointRevision, CredentialRevision: credentialRevision,
		EndpointID: endpointID, SecretPurpose: purpose, BaseURL: strings.TrimRight(baseURL, "/"), ModelID: modelID,
		Secret: secret, Timeout: time.Duration(timeoutSeconds) * time.Second, TokenBudget: tokenBudget,
		ContextWindowTokens: contextWindowTokens, MaxInputTokens: maxInputTokens, PromptBudgetPolicyVersion: promptBudgetPolicyVersion,
		Temperature: temperature, TopP: topP,
	}, nil
}

func validProviderRole(role string) bool {
	if validAgentModelBindingRole(role) {
		return true
	}
	switch role {
	case "generic_llm", "initialization", "cognitive_assessment", "action_realization", "interaction", "reflection", "embedding", "media_prompt", "visual_identity_vision", "visual_identity_patch", takeoverJudgeRole, conversationReplyModelRole, visionUnderstandingModelRole:
		return true
	default:
		return false
	}
}

func (p *ProviderClient) secret(ctx context.Context, purpose string) (string, error) {
	secret, _, err := p.secretWithRevision(ctx, purpose)
	return secret, err
}

func (p *ProviderClient) secretWithRevision(ctx context.Context, purpose string) (string, int64, error) {
	var ciphertext, nonce []byte
	var revision int64
	err := p.DB.Pool().QueryRow(ctx, `SELECT s.ciphertext,s.nonce,COALESCE(v.revision,0) FROM (SELECT $1::text AS purpose) p LEFT JOIN public.setting_secrets s ON s.purpose=p.purpose LEFT JOIN public.configuration_revisions v ON v.resource_key='secret:'||p.purpose`, purpose).Scan(&ciphertext, &nonce, &revision)
	if err != nil {
		return "", 0, fmt.Errorf("read provider secret: %w", err)
	}
	// Providers configured without authentication are explicitly supported.
	if ciphertext == nil {
		return "", revision, nil
	}
	secret, err := decryptSecret(p.SettingsKey, purpose, nonce, ciphertext)
	return secret, revision, err
}

// Read the destination and the encrypted credential from one database
// snapshot, so a concurrent configuration update cannot mix two versions.
type providerEndpointCredentialSnapshot struct {
	BaseURL, Purpose, CapabilityStatus   string
	EndpointRevision, CredentialRevision int64
	Ciphertext, Nonce                    []byte
}

func (p *ProviderClient) endpointCredentialSnapshot(ctx context.Context, endpointID string) (providerEndpointCredentialSnapshot, error) {
	var result providerEndpointCredentialSnapshot
	err := p.DB.Pool().QueryRow(ctx, `SELECT e.base_url,COALESCE(e.secret_purpose,''),COALESCE(e.capability_status,''),s.ciphertext,s.nonce,COALESCE((SELECT revision FROM public.configuration_revisions WHERE resource_key='endpoint:'||e.id),0),COALESCE((SELECT revision FROM public.configuration_revisions WHERE resource_key='secret:'||e.secret_purpose),0) FROM public.provider_endpoints e LEFT JOIN public.setting_secrets s ON s.purpose=e.secret_purpose WHERE e.id=$1`, endpointID).Scan(&result.BaseURL, &result.Purpose, &result.CapabilityStatus, &result.Ciphertext, &result.Nonce, &result.EndpointRevision, &result.CredentialRevision)
	return result, err
}

func (p *ProviderClient) decryptEndpointCredential(snapshot providerEndpointCredentialSnapshot) (string, error) {
	if snapshot.Ciphertext == nil {
		return "", nil
	}
	return decryptSecret(p.SettingsKey, snapshot.Purpose, snapshot.Nonce, snapshot.Ciphertext)
}

func (p *ProviderClient) complete(ctx context.Context, role string, messages []map[string]any, jsonMode bool) (map[string]any, error) {
	completion, err := p.completeWithToolsSchema(ctx, role, messages, jsonMode, nil, "", nil, role == "cognitive_assessment")
	if err != nil {
		return nil, err
	}
	if len(completion.ToolCalls) > 0 {
		return nil, errors.New("provider_tool_call_unhandled: no capability catalog is attached to this call")
	}
	if jsonMode {
		return structuredResultForRole(role, completion)
	}
	return map[string]any{"text": completion.Text}, nil
}

func structuredResultForRole(role string, completion ProviderCompletion) (map[string]any, error) {
	if completion.Structured == nil {
		return nil, errors.New("provider structured response is empty")
	}
	return completion.Structured, nil
}

// StructuredWithTools requests a structured model assessment with the
// external capability catalog. Native provider calls and JSON sidecars are
// normalized into ProviderCompletion before the application sees them. The
// request always asks for the operation's strict JSON Schema; this helper keeps
// the cognitive-assessment thinking default for callers that use
// it directly. Assembled production paths pass the flag explicitly per
// operation so bounded judgement tasks remain no-thinking.
func (p *ProviderClient) StructuredWithTools(ctx context.Context, role string, messages []map[string]any, definitions []CapabilityDefinition) (ProviderCompletion, error) {
	return p.completeWithTools(ctx, role, messages, true, definitions)
}

func (p *ProviderClient) completeWithTools(ctx context.Context, role string, messages []map[string]any, jsonMode bool, definitions []CapabilityDefinition) (ProviderCompletion, error) {
	return p.completeWithToolsSchema(ctx, role, messages, jsonMode, definitions, "", nil, role == "cognitive_assessment")
}

func (p *ProviderClient) StructuredWithSchema(ctx context.Context, role string, messages []map[string]any, schemaName string, schema map[string]any, enableThinking bool) (map[string]any, error) {
	completion, err := p.completeWithToolsSchema(ctx, role, messages, true, nil, schemaName, schema, enableThinking)
	if err != nil {
		return nil, err
	}
	if len(completion.ToolCalls) > 0 {
		return nil, errors.New("provider_tool_call_unhandled: no capability catalog is attached to this call")
	}
	if completion.Structured == nil {
		return nil, errors.New("provider structured response is empty")
	}
	return completion.Structured, nil
}

func (p *ProviderClient) StructuredWithToolsSchema(ctx context.Context, role string, messages []map[string]any, definitions []CapabilityDefinition, schemaName string, schema map[string]any, enableThinking bool) (ProviderCompletion, error) {
	return p.completeWithToolsSchema(ctx, role, messages, true, definitions, schemaName, schema, enableThinking)
}

func (p *ProviderClient) StructuredAssembledWithToolsSchema(ctx context.Context, role string, messages []map[string]any, definitions []CapabilityDefinition, schemaName string, schema map[string]any, enableThinking bool) (ProviderCompletion, error) {
	return p.completeWithToolsSchemaMode(ctx, role, messages, true, definitions, schemaName, schema, enableThinking, true)
}

// AgentAssembledCompletion is the single Provider entry used by formal
// Agents. Structured and text tasks differ only in their declared final output
// contract; both enter the same Eino Runner and physical-call queue path.
func (p *ProviderClient) AgentAssembledCompletion(ctx context.Context, role string, messages []map[string]any, definitions []CapabilityDefinition, schemaName string, schema map[string]any, structured, enableThinking bool) (ProviderCompletion, error) {
	return p.completeWithToolsSchemaMode(ctx, role, messages, structured, definitions, schemaName, schema, enableThinking, true)
}

// structuredThinkingEnabledForSchema keeps the Provider thinking policy at the
// protocol boundary. Semantic cognition and native event appraisal may use the
// model's reasoning channel; the takeover Judge keeps its output in the
// visible, strictly bounded channel.
func structuredThinkingEnabledForSchema(schemaName string) bool {
	switch strings.TrimSpace(schemaName) {
	case "conversation_turn_response", "takeover_reply_response", "persistent_switch_assessment",
		"wake_up_response", "daily_review_response", "native_cognition_response", "reflection_proposal_v2":
		return true
	default:
		return false
	}
}

// StructuredAssembledJudgement calls a dedicated judge role on the assembled
// message path. It sends no tools and explicitly disables thinking so the bounded
// verdict stays in the normal content channel. The main/native cognition
// surfaces explicitly enable thinking.
func (p *ProviderClient) StructuredAssembledJudgement(ctx context.Context, role string, messages []map[string]any, schemaName string, schema map[string]any) (ProviderCompletion, error) {
	return p.completeWithToolsSchemaMode(ctx, role, messages, true, nil, schemaName, schema, false, true)
}

func (p *ProviderClient) completeWithToolsSchema(ctx context.Context, role string, messages []map[string]any, jsonMode bool, definitions []CapabilityDefinition, schemaName string, schema map[string]any, enableThinking bool) (ProviderCompletion, error) {
	return p.completeWithToolsSchemaMode(ctx, role, messages, jsonMode, definitions, schemaName, schema, enableThinking, false)
}

func (p *ProviderClient) completeWithToolsSchemaMode(ctx context.Context, role string, messages []map[string]any, jsonMode bool, definitions []CapabilityDefinition, schemaName string, schema map[string]any, enableThinking bool, assembled bool) (ProviderCompletion, error) {
	correlationID := providerCorrelation(ctx)
	if correlationID == "" {
		correlationID = diagnosticCorrelation(messages, "")
	}
	scenario := providerScenario(ctx, role, schemaName)
	ctx = WithProviderScenario(ctx, scenario)
	ctx = ensureProviderAttemptIdentity(ctx)
	if err := p.guardVisionBeforeAssignment(ctx, role, messages); err != nil {
		return ProviderCompletion{}, err
	}
	assignment, err := p.assignment(ctx, role)
	if err != nil {
		p.recordProviderPreflightFailure(ctx, providerAssignment{}, role, correlationID, "assignment", messages, err)
		return ProviderCompletion{}, err
	}
	ctx = withProviderDiagnosticSecrets(ctx, assignment.Secret)
	assignment, err = providerAssignmentForScenario(assignment, scenario)
	if err != nil {
		p.recordProviderPreflightFailure(ctx, assignment, role, correlationID, "scenario_budget", messages, err)
		return ProviderCompletion{}, err
	}
	if assembled {
		if !validAssembledProviderMessages(messages) {
			err := errors.New("provider_assembled_messages_invalid")
			p.recordProviderPreflightFailure(ctx, assignment, role, correlationID, "message_validation", messages, err)
			return ProviderCompletion{}, err
		}
	} else {
		messages = addVisualIdentityMediaPromptInstruction(role, messages)
		if role == "media_prompt" {
			messages = withChineseOutputInstruction(role, messages)
		}
		messages = (&PromptComposer{}).ComposeTaskMessages(role, messages)
	}
	providerRequestID := providerDiagnosticRequestID(role, correlationID)
	disclosed := definitions
	if selection := systemOneSelection(ctx); selection != nil {
		disclosed, err = selection.definitions(ctx)
		if err != nil {
			return ProviderCompletion{}, err
		}
	}
	payload := providerChatPayloadWithSchema(assignment.ModelID, messages, assignment.TokenBudget, jsonMode, disclosed, role, schemaName, schema, enableThinking)
	responseFormat := map[string]any{}
	if jsonMode {
		responseFormat = providerResponseFormatForSchema(role, schemaName, schema)
	}
	renderedTools := RenderCapabilityTools(disclosed)
	wireEstimate := estimatePromptWireInput(messages, renderedTools, responseFormat)
	diagnostics := providerPromptDiagnostics(ctx)
	diagnostics["model_configuration"] = providerAssignmentDiagnostics(assignment)
	if strings.TrimSpace(stringValue(diagnostics["run_id"])) == "" {
		// The business correlation is the parent run identity. Physical ADK
		// generations receive separate model_call_id values below.
		diagnostics["run_id"] = correlationID
	}
	diagnostics["prompt_budget"] = mergeProviderPromptBudgetDiagnostics(mapValue(diagnostics["prompt_budget"]), messages, renderedTools, responseFormat, assignment, wireEstimate, arrayValue(mapValue(diagnostics["context_projection"])["source_map"]))
	if len(renderedTools) > 0 {
		diagnostics["tools"] = renderedTools
	}
	ctx = WithPromptDiagnostics(ctx, diagnostics)
	adkEnabled := false
	agentDefinition, formalAgent := formalAgentDefinitionFromContext(ctx)
	if _, enabled := adkCapabilityContext(ctx); enabled {
		if !formalAgent {
			err := errors.New("formal_agent_definition_required")
			p.recordProviderPreflightFailure(ctx, assignment, role, correlationID, "formal_agent", messages, err)
			return ProviderCompletion{}, err
		}
		adkEnabled = true
		// The ADK agent performs multiple model calls. Queue each call through
		// queuedToolCallingChatModel instead of holding one lease for the full
		// Agent loop.
		ctx = withProviderQueueBypass(ctx)
	}
	structuredSchema := schema
	if structuredSchema == nil {
		structuredSchema = providerSchemaForRole(role)
	}
	normalizationSchemaName := schemaName
	if normalizationSchemaName == "" {
		normalizationSchemaName = providerSchemaName(role)
	}
	_, err = json.Marshal(payload)
	if err != nil {
		p.recordProviderPreflightFailure(ctx, assignment, role, correlationID, "payload_encode", messages, err)
		return ProviderCompletion{}, err
	}
	priority := providerPriority(scenario)
	diagnosticID := ""
	if !adkEnabled {
		diagnosticID = p.runtimeSupport().RecordQueuedModelRun(ctx, role, assignment.EndpointID, assignment.ModelID, correlationID, scenario, priority, providerDiagnosticMessages(role, messages))
	}
	return runProviderQueued(p, ctx, assignment.Role, scenario, priority, diagnosticID, func(runCtx context.Context) (ProviderCompletion, error) {
		requestStarted := time.Now()
		usage := map[string]any{}
		defer func() {
			if diagnosticID != "" {
				p.runtimeSupport().UpdateModelRunPromptMetrics(ctx, diagnosticID, usage, time.Since(requestStarted))
			}
		}()
		requestCtx, cancel := providerCompletionContext(runCtx, assignment.Timeout, adkEnabled)
		defer cancel()
		response, err := p.generateWithEino(requestCtx, EinoModelCall{
			Assignment: assignment, Role: role, Scenario: scenario, Priority: priority, DiagnosticID: diagnosticID, CorrelationID: correlationID,
			Messages: messages, Definitions: definitions,
			JSONMode: jsonMode, SchemaName: normalizationSchemaName, ResponseSchema: structuredSchema,
			EnableThinking: enableThinking, EnableStreaming: agentDefinition.EnableStreaming,
			ProviderRequestID: providerRequestID, Agent: agentDefinition,
		})
		if err != nil {
			if adkEnabled {
				return ProviderCompletion{}, err
			}
			p.recordProviderFailureBoundary(ctx, assignment, role, correlationID, messages, providerRunErrorCode(err))
			return ProviderCompletion{}, wrapPhysicalProviderRequestError(err)
		}
		usage = response.Usage
		message := einoMessageRaw(response.Message)
		finishReason := response.FinishReason
		// ADK physical calls persist their own request and response in
		// queuedToolCallingChatModel. An outer summary here would look like an
		// extra model round despite no additional Provider request.
		if !adkEnabled {
			p.runtimeSupport().RecordModelRun(ctx, role, assignment.EndpointID, assignment.ModelID, correlationID, providerDiagnosticMessages(role, messages), providerDiagnosticResponse(role, map[string]any{"message": message, "finish_reason": finishReason, "usage": response.Usage}), providerRunRunning, "")
		}
		if adkEnabled && jsonMode {
			if responseErr := validateADKStructuredResponse(response.Message, role); responseErr != nil {
				diagnostic := providerResponseDiagnostic(message, providerStructuredCandidates(message), 0)
				addStructuredParseFailureDiagnostic(diagnostic, providerStructuredCandidates(message), finishReason)
				p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "adk_structured_response_invalid", diagnostic)
				return ProviderCompletion{}, responseErr
			}
		}
		// The Eino message is already the typed native boundary for both ADK
		// and fixed-task calls. Do not recover calls from content or sidecars;
		// valid typed siblings may survive a malformed sibling, but each accepted
		// call must retain its real Eino ID.
		callMessage := response.Message
		if adkEnabled {
			callMessage = &einoschema.Message{ToolCalls: append([]einoschema.ToolCall(nil), response.ExecutedToolCalls...)}
		}
		calls, err := normalizeEinoNativeToolCallsIndependently(callMessage, providerRequestID)
		if adkEnabled {
			if adkCtx, ok := adkCapabilityContext(ctx); ok && adkCtx.Trace != nil {
				for index := range calls {
					if identity, found := adkCtx.Trace.ModelIdentity(calls[index].CallID); found {
						calls[index].ProviderRequestID = identity.ProviderRequestID
					}
					decoded, decodeErr := adkCtx.Refs.decodeArguments(calls[index].Arguments)
					if decodeErr != nil {
						return ProviderCompletion{}, decodeErr
					}
					calls[index].Arguments = decoded
				}
			}
		}
		if err != nil {
			diagnostic := providerToolCallNormalizationDiagnostic(message["tool_calls"], "native", err)
			if len(calls) == 0 {
				p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "tool_call_invalid", diagnostic)
				return ProviderCompletion{}, err
			}
			// Keep valid sibling calls; the malformed entry is retained only as a
			// bounded diagnostic and never becomes a second execution authority.
			logToolCallShapeNormalization(role, schemaName, "native_partial", diagnostic)
		}
		if len(calls) > 0 && len(definitions) == 0 {
			err := errors.New("provider_tool_call_unhandled: no capability catalog is attached to this call")
			p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "tool_call_unhandled")
			return ProviderCompletion{}, err
		}
		logToolCallShapeNormalization(role, schemaName, "native", message["tool_calls"])
		content, _ := message["content"].(string)
		content = strings.TrimSpace(content)
		// Structured output is accepted only from the formal Content channel;
		// reasoning_content is diagnostics-only and can never become a DTO or
		// execution request.
		structuredCandidates := providerStructuredCandidates(message)
		var parsedStructured map[string]any
		var parsedStructuredOK bool
		var structuredParseErr error
		if jsonMode {
			parsedStructured, parsedStructuredOK, structuredParseErr = parseStructuredCandidatesForRole(role, structuredCandidates)
		}
		var structuredParseDiagnostic map[string]any
		if structuredParseErr != nil {
			diagnostic := providerResponseDiagnostic(message, structuredCandidates, len(calls))
			addStructuredParseFailureDiagnostic(diagnostic, structuredCandidates, finishReason)
			logStructuredParseFailure(role, normalizationSchemaName, diagnostic)
			errorCode := structuredParseErr.Error()
			if adkEnabled {
				errorCode = "adk_structured_response_invalid"
			}
			p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, errorCode, diagnostic)
			return ProviderCompletion{}, structuredParseErr
		}
		if adkEnabled && jsonMode && len(structuredCandidates) > 0 && !parsedStructuredOK {
			diagnostic := providerResponseDiagnostic(message, structuredCandidates, len(calls))
			addStructuredParseFailureDiagnostic(diagnostic, structuredCandidates, finishReason)
			p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "adk_structured_response_invalid", diagnostic)
			return ProviderCompletion{}, errors.New("adk_structured_response_invalid")
		}
		if adkEnabled && parsedStructuredOK {
			if prepared, ok := prepareModelValue(parsedStructured, structuredSchema).(map[string]any); ok {
				parsedStructured = prepared
			}
			// Independent candidates (Reflection) are judged one by one: a bad
			// item is dropped here instead of failing the whole final output.
			var candidateRefs *providerContextRefCodec
			if adkCtx, ok := adkCapabilityContext(ctx); ok {
				candidateRefs = adkCtx.Refs
			}
			if filtered, dropped := dropInvalidCandidateItems(parsedStructured, structuredSchema, candidateRefs, role, schemaName); len(dropped) > 0 {
				parsedStructured = filtered
				slog.Default().Warn("Provider structured output dropped invalid candidate items", "role", role, "schema", schemaName, "correlation_id", correlationID, "dropped", jsonString(dropped))
			}
			if adkCtx, ok := adkCapabilityContext(ctx); ok && adkCtx.Refs != nil {
				decoded, decodeErr := adkCtx.Refs.decode(parsedStructured)
				if decodeErr != nil {
					return ProviderCompletion{}, decodeErr
				}
				parsedStructured = decoded.(map[string]any)
			}
			// An omitted evidence list asserts no evidence. The domain normalizer
			// already gives it this meaning; make the shape explicit before the
			// Provider schema gate, without inventing a reference.
			normalizeAbsentAppraisalEvidence(parsedStructured, structuredSchema)
			content = jsonString(parsedStructured)
		}
		if !adkEnabled && parsedStructuredOK && len(toolCallArrayValue(parsedStructured["tool_calls"])) > 0 {
			err := errors.New("provider_tool_call_unhandled: structured Content tool_calls are not an execution channel")
			p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "tool_call_unhandled")
			return ProviderCompletion{}, err
		}
		completion := ProviderCompletion{Text: content, ToolCalls: calls, DoneSeen: true, FinishReason: finishReason, Usage: response.Usage}
		if adkEnabled {
			// The Runner's last assistant message is the sole final-output
			// authority. Intermediate ToolCalls/results live in completion.ToolCalls
			// and the request trace; they never supply or repair this contract.
			if jsonMode {
				if !parsedStructuredOK {
					err := errors.New("adk_final_output_missing")
					p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "adk_final_output_missing")
					return ProviderCompletion{}, err
				}
				if !usesInitializationObjectFormat(role, schemaName) {
					if err := capabilitycontract.ValidateCapabilitySchemaValue(parsedStructured, structuredSchema); err != nil {
						p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "adk_final_output_invalid")
						return ProviderCompletion{}, fmt.Errorf("adk_final_output_invalid: %w", err)
					}
				}
				completion.Structured = parsedStructured
			} else if content == "" {
				err := errors.New("adk_final_text_missing")
				p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "adk_final_text_missing")
				return ProviderCompletion{}, err
			}
			p.recordProviderSuccessBoundary(ctx, assignment, role, correlationID, messages, map[string]any{
				"text": content, "structured": completion.Structured, "executed_tool_calls": completion.ToolCalls,
			})
			return completion, nil
		}
		var normalizedFields []string
		if len(calls) > 0 {
			for index := range completion.ToolCalls {
				completion.ToolCalls[index].SourceFactID = ""
			}
			if parsedStructuredOK {
				completion.Structured, normalizedFields = normalizeProviderStructured(parsedStructured, normalizationSchemaName, structuredSchema)
				// Structured Content is a DTO channel, never a second ToolCall
				// authority. Native Eino calls remain in completion.ToolCalls.
				delete(completion.Structured, "tool_calls")
				logStructuredNormalization(role, normalizationSchemaName, normalizedFields, len(calls), len(structuredCandidates), false, message)
			} else if jsonMode {
				completion.Structured, normalizedFields = emptyProviderStructured(normalizationSchemaName, structuredSchema)
				completion.StructuredFallback = true
				logStructuredNormalization(role, normalizationSchemaName, normalizedFields, len(calls), len(structuredCandidates), true, message)
			}
			providerResponse := map[string]any{"tool_calls": completion.ToolCalls, "text": content, "structured": completion.Structured}
			if len(normalizedFields) > 0 {
				providerResponse["normalized_fields"] = normalizedFields
			}
			if structuredParseDiagnostic != nil {
				providerResponse["structured_diagnostic"] = structuredParseDiagnostic
			}
			p.recordProviderSuccessBoundary(ctx, assignment, role, correlationID, messages, providerResponse)
			return completion, nil
		}
		if len(structuredCandidates) == 0 {
			if jsonMode {
				completion.Structured, normalizedFields = emptyProviderStructured(normalizationSchemaName, structuredSchema)
				completion.StructuredFallback = true
				logStructuredNormalization(role, normalizationSchemaName, normalizedFields, 0, 0, true, message)
				p.recordProviderSuccessBoundary(ctx, assignment, role, correlationID, messages, map[string]any{"text": content, "structured": completion.Structured, "normalization": "empty"})
				return completion, nil
			}
			p.recordBoundaryFailure(ctx, adkEnabled, assignment, role, correlationID, messages, "response_content_empty")
			return ProviderCompletion{}, fmt.Errorf("provider response content is empty")
		}
		if jsonMode || len(definitions) > 0 {
			if parsedStructuredOK {
				completion.Structured, normalizedFields = normalizeProviderStructured(parsedStructured, normalizationSchemaName, structuredSchema)
				if adkEnabled {
					delete(completion.Structured, "tool_calls")
				}
				logStructuredNormalization(role, normalizationSchemaName, normalizedFields, 0, len(structuredCandidates), false, message)
			} else if jsonMode {
				completion.Structured, normalizedFields = emptyProviderStructured(normalizationSchemaName, structuredSchema)
				completion.StructuredFallback = true
				logStructuredNormalization(role, normalizationSchemaName, normalizedFields, 0, len(structuredCandidates), true, message)
			}
		}
		providerResponse := map[string]any{"text": content, "structured": completion.Structured}
		if len(normalizedFields) > 0 {
			providerResponse["normalized_fields"] = normalizedFields
		}
		p.recordProviderSuccessBoundary(ctx, assignment, role, correlationID, messages, providerResponse)
		return completion, nil
	})
}

func addVisualIdentityMediaPromptInstruction(role string, messages []map[string]any) []map[string]any {
	if role != "media_prompt" {
		return messages
	}
	for _, message := range messages {
		if stringValue(message["role"]) != "user" {
			continue
		}
		content := stringValue(message["content"])
		var concept map[string]any
		if json.Unmarshal([]byte(content), &concept) != nil || stringValue(concept["purpose"]) != "visual_identity" {
			continue
		}
		stage := stringValue(concept["stage"])
		if stage == "character_sheet" {
			return prependSystemMessage(messages, map[string]any{"role": "system", "content": "This is a Visual Identity CHARACTER PROFILE card render. Follow the supplied prompt exactly: white minimalist background, premium fashion-editorial layout, vertical composition in the supplied aspect ratio, front/side/back model views, six expressions, outfit breakdown, accessories matching actual wear, detail close-ups and color palette. Keep one consistent real human face across all views. Do not render any text, letters, numbers, titles, labels, signatures or pseudo-text; use layout, figures, diagrams, swatches and whitespace instead. Do not add information panels, character introductions, personality keywords or signature areas. Do not make it anime, chibi, an unrelated collage or a scene. Return only the final English image prompt."})
		}
		return prependSystemMessage(messages, map[string]any{"role": "system", "content": "This is the first Visual Identity CHARACTER PROFILE card render. Follow the supplied prompt exactly: white minimalist background, premium fashion-editorial layout, vertical composition in the supplied aspect ratio, front/side/back model views, six expressions, outfit breakdown, accessories matching actual wear, detail close-ups and color palette. Keep one consistent real human face across all views. Do not render any text, letters, numbers, titles, labels, signatures or pseudo-text; use layout, figures, diagrams, swatches and whitespace instead. Do not add information panels, character introductions, personality keywords or signature areas. Do not make it anime, chibi, an unrelated collage or a scene, and do not omit the requested sections. Return only the final English image prompt."})
	}
	return messages
}

func providerStructuredContent(message map[string]any) string {
	candidates := providerStructuredCandidates(message)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
}

func providerStructuredCandidates(message map[string]any) []string {
	if message == nil {
		return nil
	}
	content, ok := message["content"].(string)
	if !ok || strings.TrimSpace(content) == "" {
		return nil
	}
	return []string{strings.TrimSpace(content)}
}

func parseStructuredCandidates(candidates []string) (map[string]any, bool) {
	for _, candidate := range candidates {
		if structured, ok := parseStructuredCandidate(candidate, 0); ok {
			return structured, true
		}
	}
	return nil, false
}

func parseStructuredCandidatesForRole(role string, candidates []string) (map[string]any, bool, error) {
	structured, ok := parseStructuredCandidates(candidates)
	if ok {
		return structured, true, nil
	}
	if len(candidates) > 0 {
		if role == "initialization" {
			return nil, false, errors.New("initialization_response_invalid_json")
		}
		return nil, false, errors.New("structured_response_invalid_json")
	}
	return nil, false, nil
}

// Accept a complete formal-channel object, optionally enclosed by one exact
// Markdown JSON fence. Never search prose/reasoning for JSON or repair its bytes.
func parseStructuredCandidate(candidate string, _ int) (map[string]any, bool) {
	candidate = strings.TrimSpace(candidate)
	if strings.HasPrefix(candidate, "```") {
		line, body, found := strings.Cut(candidate, "\n")
		if !found || (strings.TrimSuffix(line, "\r") != "```json" && strings.TrimSuffix(line, "\r") != "```") || !strings.HasSuffix(body, "\n```") {
			return nil, false
		}
		candidate = strings.TrimSpace(strings.TrimSuffix(body, "\n```"))
	}
	if candidate == "" {
		return nil, false
	}

	var structured map[string]any
	if json.Unmarshal([]byte(candidate), &structured) == nil && structured != nil {
		return structured, true
	}
	return nil, false
}

func normalizeAbsentAppraisalEvidence(structured, outputSchema map[string]any) {
	// Missing/null evidence means no cited evidence, never a fabricated influence.
	// Keep non-array values intact so the contract gate requests a real repair.
	if _, declared := mapValue(outputSchema["properties"])["influences"]; declared && structured["influences"] == nil {
		structured["influences"] = []any{}
	}
	appraisal, ok := structured["appraisal"].(map[string]any)
	if !ok || appraisal == nil {
		return
	}
	if appraisal["evidence_refs"] == nil {
		appraisal["evidence_refs"] = []any{}
	}
}

func providerCompletionContext(ctx context.Context, timeout time.Duration, adk bool) (context.Context, context.CancelFunc) {
	if adk {
		// Each physical model call owns separate queue-wait and execution timeouts.
		// Tools and later rounds share only the caller's business deadline.
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}

func providerResponseDiagnostic(message map[string]any, candidates []string, toolCallCount int) map[string]any {
	result := map[string]any{
		"content_present":           false,
		"content_length":            0,
		"reasoning_content_present": false,
		"reasoning_content_length":  0,
		"candidate_count":           len(candidates),
		"candidate_lengths":         make([]any, len(candidates)),
		"tool_call_count":           toolCallCount,
		"parse_error":               "structured_response_invalid",
	}
	if message == nil {
		return result
	}
	if content, ok := message["content"].(string); ok {
		result["content_present"] = strings.TrimSpace(content) != ""
		result["content_length"] = len([]rune(content))
	}
	if reasoning, ok := message["reasoning_content"].(string); ok {
		result["reasoning_content_present"] = strings.TrimSpace(reasoning) != ""
		result["reasoning_content_length"] = len([]rune(reasoning))
	}
	lengths := result["candidate_lengths"].([]any)
	for index, candidate := range candidates {
		lengths[index] = len([]rune(candidate))
	}
	return result
}

func addStructuredParseFailureDiagnostic(diagnostic map[string]any, candidates []string, finishReason string) {
	if diagnostic == nil {
		return
	}
	finishReason = strings.TrimSpace(finishReason)
	if finishReason == "" || !validLifecycleToken(finishReason, 64, false) {
		finishReason = "unknown"
	}
	diagnostic["finish_reason"] = finishReason
	if len(candidates) == 0 {
		diagnostic["parse_error"] = "structured_response_empty"
		return
	}
	candidate := strings.TrimSpace(candidates[0])
	framing := "plain"
	if strings.Contains(candidate, "```") {
		framing = "markdown_fence"
	} else if strings.Contains(candidate, "<think>") || strings.Contains(candidate, "</think>") {
		framing = "thinking_wrapper"
	} else if strings.HasPrefix(candidate, `"`) {
		framing = "encoded_string"
	}
	diagnostic["framing"] = framing
	balanced := structuredDelimitersBalanced(candidate)
	diagnostic["delimiters_balanced"] = balanced
	if finishReason == "length" || !balanced || (framing == "markdown_fence" && strings.Count(candidate, "```")%2 != 0) {
		diagnostic["parse_error"] = "structured_response_truncated"
		return
	}
	var decoded any
	err := json.Unmarshal([]byte(candidate), &decoded)
	if err == nil {
		diagnostic["parse_error"] = "structured_root_not_object"
		return
	}
	var syntaxError *json.SyntaxError
	if errors.As(err, &syntaxError) {
		diagnostic["syntax_offset"] = int(syntaxError.Offset)
	}
	diagnostic["parse_error"] = "structured_response_invalid_json"
}

func structuredDelimitersBalanced(value string) bool {
	stack := make([]byte, 0, 8)
	inString := false
	escaped := false
	for index := 0; index < len(value); index++ {
		character := value[index]
		if inString {
			if escaped {
				escaped = false
			} else if character == '\\' {
				escaped = true
			} else if character == '"' {
				inString = false
			}
			continue
		}
		if character == '"' {
			inString = true
			continue
		}
		switch character {
		case '{', '[':
			stack = append(stack, character)
		case '}', ']':
			if len(stack) == 0 {
				return false
			}
			expected := byte('{')
			if character == ']' {
				expected = '['
			}
			if stack[len(stack)-1] != expected {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	return !inString && len(stack) == 0
}

func logStructuredParseFailure(role, schemaName string, diagnostic map[string]any) {
	slog.Default().Warn("Go Core Provider structured response rejected",
		"role", role,
		"schema", schemaName,
		"parse_error", diagnostic["parse_error"],
		"finish_reason", diagnostic["finish_reason"],
		"framing", diagnostic["framing"],
		"candidate_count", diagnostic["candidate_count"],
		"candidate_lengths", diagnostic["candidate_lengths"],
		"delimiters_balanced", diagnostic["delimiters_balanced"],
		"syntax_offset", diagnostic["syntax_offset"],
		"content_present", diagnostic["content_present"],
		"content_length", diagnostic["content_length"],
		"reasoning_content_present", diagnostic["reasoning_content_present"],
		"reasoning_content_length", diagnostic["reasoning_content_length"],
	)
}

func providerChatPayload(model string, messages []map[string]any, tokenBudget int, jsonMode bool, definitions []CapabilityDefinition) map[string]any {
	return providerChatPayloadForRole(model, messages, tokenBudget, jsonMode, definitions, "")
}

func providerStreamingPayload(model string, messages []map[string]any, outputReserve int) map[string]any {
	payload := map[string]any{"model": model, "messages": messages, "temperature": 0.7, "stream": true}
	return payload
}

func mergeProviderPromptBudgetDiagnostics(existing map[string]any, messages, tools []map[string]any, responseFormat map[string]any, assignment providerAssignment, wireEstimate int, sourceMaps ...[]any) map[string]any {
	result := cloneMap(existing)
	if result == nil {
		result = map[string]any{}
	}
	result["policy_version"] = "prompt-unlimited.v1"
	for _, key := range []string{"context_window_tokens", "max_input_tokens", "output_reserve_tokens", "safety_margin_tokens", "optional_input_target_tokens"} {
		delete(result, key)
	}
	result["count_mode"] = "estimated"
	result["estimated_input_tokens"] = wireEstimate
	sectionTokens := map[string]any{"system": 0, "runtime": 0, "recent": 0, "current_input": 0, "tools": EstimatePromptTokens(tools), "response_schema": EstimatePromptTokens(responseFormat)}
	sectionCounts := map[string]any{"system": 0, "runtime": 0, "recent": 0, "current_input": 0, "tools": len(tools), "response_schema": 0}
	if len(responseFormat) > 0 {
		sectionCounts["response_schema"] = 1
	}
	for index, message := range messages {
		section, tokens := "recent", estimateProviderMessageTokens(message)
		origin := map[string]any{}
		if len(sourceMaps) > 0 && index < len(sourceMaps[0]) && stringValue(mapValue(sourceMaps[0][index])["role"]) == stringValue(message["role"]) {
			origin = mapValue(sourceMaps[0][index])
		}
		if index == 0 && stringValue(message["role"]) == "system" {
			section = "system"
		} else if stringValue(origin["source"]) == "scoped_runtime_projection" {
			section = "runtime"
		} else if stringValue(origin["source"]) == "current_task_input" || (len(origin) == 0 && index == len(messages)-1 && stringValue(message["role"]) == "user") {
			section = "current_input"
		}
		sectionTokens[section] = intValue(sectionTokens[section]) + tokens
		sectionCounts[section] = intValue(sectionCounts[section]) + 1
	}
	result["section_tokens"] = sectionTokens
	result["section_counts"] = sectionCounts
	return result
}

func providerChatPayloadForRole(model string, messages []map[string]any, tokenBudget int, jsonMode bool, definitions []CapabilityDefinition, role string) map[string]any {
	// Structured cognition keeps its control object in message.content. Thinking
	// adapters may otherwise consume the output reserve in reasoning_content and
	// leave the structured decision incomplete; callers that explicitly need a
	// thinking-enabled protocol can still pass true to providerChatPayloadWithSchema.
	return providerChatPayloadWithSchema(model, messages, tokenBudget, jsonMode, definitions, role, "", nil, false)
}

func providerChatPayloadWithSchema(model string, messages []map[string]any, tokenBudget int, jsonMode bool, definitions []CapabilityDefinition, role, schemaName string, schema map[string]any, enableThinking bool) map[string]any {
	definitionList := definitions
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0.7,
		"stream":      false,
	}
	if len(definitionList) > 0 {
		payload["tools"] = RenderCapabilityTools(definitionList)
		payload["tool_choice"] = "auto"
		// A direct conversation may need to emit an output capability (for
		// example conversation.reply) alongside an action capability such as
		// media.image.generate in the same Main cognition. OpenAI-compatible
		// Providers otherwise commonly stop after the first native call, which
		// leaves the turn without its required visible output. Ask explicitly
		// for parallel tool calls when there is more than one registered choice;
		// a single-tool request has no parallelism to enable.
		if len(definitionList) > 1 {
			payload["parallel_tool_calls"] = true
		}
		if jsonMode {
			payload["response_format"] = providerResponseFormatForSchema(role, schemaName, schema)
		}
	} else if jsonMode {
		payload["response_format"] = providerResponseFormatForSchema(role, schemaName, schema)
	}
	payload["enable_thinking"] = enableThinking
	return payload
}

func providerResponseFormat(role string) map[string]any {
	return providerResponseFormatForSchema(role, "", nil)
}

func providerResponseFormatForSchema(role, schemaName string, schema map[string]any) map[string]any {
	if usesInitializationObjectFormat(role, schemaName) {
		return map[string]any{"type": "json_object"}
	}
	if schema == nil {
		schema = providerSchemaForRole(role)
	}
	if schemaName == "" {
		schemaName = providerSchemaName(role)
	}
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   schemaName,
			"strict": true,
			"schema": capabilitycontract.StrictModelSchema(schema),
		},
	}
}

// The complete initialization DTO owns its flexible object contract. Other
// tasks may share the model role without inheriting that schema exemption.
func usesInitializationObjectFormat(role, schemaName string) bool {
	return strings.TrimSpace(role) == "initialization" && (schemaName == "" || schemaName == "initialization_response")
}

func providerSchemaName(role string) string {
	if strings.TrimSpace(role) == "" {
		return "structured_response"
	}
	return strings.ReplaceAll(role, "-", "_") + "_response"
}

func providerSchemaForRole(role string) map[string]any {
	switch role {
	case "cognitive_assessment":
		return cognitiveTurnResponseSchema()
	case "initialization":
		return initializationResponseSchema()
	case "reflection":
		return reflectionProposalV2ProviderSchema()
	case takeoverJudgeRole:
		return takeoverJudgementSchema()
	case "visual_identity_vision":
		return visualIdentityVisionResponseSchema()
	case "visual_identity_patch":
		return visualIdentityPatchResponseSchema()
	default:
		return objectSchema(map[string]any{"result": openObjectSchema()}, nil, true)
	}
}

func (p *ProviderClient) recordProviderSuccess(ctx context.Context, assignment providerAssignment, role, correlationID string, messages []map[string]any, response any) {
	p.runtimeSupport().RecordModelRun(ctx, role, assignment.EndpointID, assignment.ModelID, correlationID, redactProviderDiagnostic(withProviderDiagnosticSecrets(ctx, assignment.Secret), providerDiagnosticMessages(role, messages)), redactProviderDiagnostic(withProviderDiagnosticSecrets(ctx, assignment.Secret), providerDiagnosticResponse(role, response)), "completed", "")
}

func (p *ProviderClient) recordProviderFailure(ctx context.Context, assignment providerAssignment, role, correlationID string, messages []map[string]any, code string, diagnostic ...any) {
	var response any
	if len(diagnostic) > 0 {
		response = diagnostic[0]
	}
	status := providerRunFailed
	if code == "request_timeout" {
		status = providerRunTimeout
	} else if code == "request_cancelled" {
		status = providerRunCancelled
	}
	diagnosticCtx, cancel := boundedDiagnosticWriteContext(ctx)
	defer cancel()
	p.runtimeSupport().RecordModelRun(diagnosticCtx, role, assignment.EndpointID, assignment.ModelID, correlationID, providerDiagnosticMessages(role, messages), providerDiagnosticResponse(role, response), status, code)
}

func (p *ProviderClient) recordProviderSuccessBoundary(ctx context.Context, assignment providerAssignment, role, correlationID string, messages []map[string]any, response any) {
	// Each ADK physical call has already persisted its own request and response.
	// Do not add a parent summary that appears as an extra physical round.
	if _, adk := adkCapabilityContext(ctx); adk {
		return
	}
	p.recordProviderSuccess(ctx, assignment, role, correlationID, messages, response)
}

func (p *ProviderClient) recordProviderFailureBoundary(ctx context.Context, assignment providerAssignment, role, correlationID string, messages []map[string]any, code string, diagnostic ...any) {
	p.recordProviderFailure(ctx, assignment, role, correlationID, messages, code, diagnostic...)
}

func (p *ProviderClient) recordBoundaryFailure(ctx context.Context, adkEnabled bool, assignment providerAssignment, role, correlationID string, messages []map[string]any, code string, diagnostic ...any) {
	if adkEnabled {
		recordADKBoundaryFailureDiagnostic(ctx, p, role, correlationID, code, diagnostic...)
		return
	}
	p.recordProviderFailureBoundary(ctx, assignment, role, correlationID, messages, code, diagnostic...)
}

func providerDiagnosticMessages(role string, messages []map[string]any) []map[string]any {
	return messages
}

func providerDiagnosticResponse(role string, response any) any {
	return response
}

func (p *ProviderClient) recordProviderPreflightFailure(ctx context.Context, assignment providerAssignment, role, correlationID, stage string, messages []map[string]any, preflightErr error) {
	if p == nil || p.DB == nil || preflightErr == nil {
		return
	}
	stage = strings.TrimSpace(stage)
	category, code, retryable := classifyProviderPreflightError(stage, preflightErr)
	support := p.runtimeSupport()
	scenario := providerScenario(ctx, role, "")
	support.RecordDiagnosticEvent(ctx, "provider.preflight.failed", "error", strings.TrimSpace(stringValue(providerPromptDiagnostics(ctx)["fluctlight_id"])), "", correlationID, map[string]any{
		"role": role, "scenario": scenario, "stage": stage,
		"error_category": category, "error_code": code, "error_type": fmt.Sprintf("%T", preflightErr), "retryable": retryable,
		"provider_attempt_id": providerAttemptIdentity(ctx),
	})
	if strings.TrimSpace(assignment.EndpointID) != "" && strings.TrimSpace(assignment.ModelID) != "" {
		support.RecordModelRun(ctx, role, assignment.EndpointID, assignment.ModelID, correlationID, providerPreflightDiagnosticPrompt(messages), map[string]any{
			"stage": stage, "error_type": fmt.Sprintf("%T", preflightErr), "retryable": retryable,
		}, providerRunFailed, code)
	}
	if scenario == "wake_up" || scenario == "reflection" {
		support.RecordLifecycleDiagnosticBestEffort(ctx, LifecycleDiagnostic{
			Surface: scenario, Transition: LifecycleTransitionFailed, Severity: "error",
			FluctlightID:  strings.TrimSpace(stringValue(providerPromptDiagnostics(ctx)["fluctlight_id"])),
			CorrelationID: correlationID, ProviderRequestID: providerDiagnosticRequestID(role, correlationID),
			ProviderAttemptID: providerAttemptIdentity(ctx),
			Stage:             "provider_preflight", Status: "failed", ReasonCode: code,
			ErrorCategory: category, ErrorCode: code, Retryable: retryable,
			SafeCause: preflightErr.Error(),
		})
	}
}

func classifyProviderPreflightError(stage string, preflightErr error) (category, code string, retryable bool) {
	message := strings.ToLower(strings.TrimSpace(preflightErr.Error()))
	switch {
	case errors.Is(preflightErr, context.Canceled):
		return "request", "provider_request_cancelled", false
	case errors.Is(preflightErr, context.DeadlineExceeded):
		return "infrastructure", "provider_store_timeout", true
	case errors.Is(preflightErr, pgx.ErrNoRows):
		return "configuration", "provider_role_unassigned", false
	case strings.Contains(message, "provider role") && strings.Contains(message, " invalid"):
		return "configuration", "provider_role_invalid", false
	case strings.Contains(message, "preflight failed"):
		return "configuration", "provider_role_preflight_failed", false
	case strings.Contains(message, "secret") || strings.Contains(message, "decrypt"):
		return "configuration", "provider_secret_unavailable", false
	case stage == "message_validation":
		return "validation", "provider_assembled_messages_invalid", false
	case stage == "payload_encode":
		return "encoding", "provider_payload_encode_failed", false
	case stage == "assignment":
		return "infrastructure", "provider_store_unavailable", true
	default:
		return "provider", "provider_preflight_failed", false
	}
}

func providerPreflightDiagnosticPrompt(messages []map[string]any) map[string]any {
	return map[string]any{"messages": messages}
}

func (p *ProviderClient) Structured(ctx context.Context, role string, messages []map[string]any) (map[string]any, error) {
	return p.complete(ctx, role, messages, true)
}

func (p *ProviderClient) Text(ctx context.Context, role string, messages []map[string]any) (string, error) {
	value, err := p.complete(ctx, role, messages, false)
	if err != nil {
		return "", err
	}
	text, _ := value["text"].(string)
	return strings.TrimSpace(text), nil
}

// StreamText preserves the action-realization streaming contract for callers
// that need incremental visible output. The callback is invoked for each
// provider delta and the accumulated text is returned only after [DONE].
func (p *ProviderClient) StreamText(ctx context.Context, role string, messages []map[string]any, onChunk func(string) error) (string, error) {
	if role != "action_realization" {
		return "", errors.New("provider streaming is only available for action_realization")
	}
	correlationID := providerCorrelation(ctx)
	if correlationID == "" {
		correlationID = diagnosticCorrelation(messages, "")
	}
	ctx = ensureProviderAttemptIdentity(ctx)
	if err := p.guardVisionBeforeAssignment(ctx, role, messages); err != nil {
		return "", err
	}
	assignment, err := p.assignment(ctx, role)
	if err != nil {
		p.recordProviderPreflightFailure(ctx, providerAssignment{}, role, correlationID, "assignment", messages, err)
		return "", err
	}
	ctx = withProviderDiagnosticSecrets(ctx, assignment.Secret)
	messages = (&PromptComposer{}).ComposeTaskMessages(role, messages)
	providerRequestID := providerDiagnosticRequestID(role, correlationID)
	payload := providerStreamingPayload(assignment.ModelID, messages, assignment.TokenBudget)
	wireEstimate := estimatePromptWireInput(messages, nil, nil)
	ctx = WithPromptDiagnostics(ctx, map[string]any{"prompt_budget": mergeProviderPromptBudgetDiagnostics(nil, messages, nil, nil, assignment, wireEstimate)})
	_, err = json.Marshal(payload)
	if err != nil {
		p.recordProviderPreflightFailure(ctx, assignment, role, correlationID, "payload_encode", messages, err)
		return "", err
	}
	scenario := providerScenario(ctx, role, "")
	priority := providerPriority(scenario)
	ctx = WithProviderScenario(ctx, scenario)
	diagnosticID := p.runtimeSupport().RecordQueuedModelRun(ctx, role, assignment.EndpointID, assignment.ModelID, correlationID, scenario, priority, messages)
	return runProviderQueued(p, ctx, assignment.Role, scenario, priority, diagnosticID, func(runCtx context.Context) (string, error) {
		requestStarted := time.Now()
		defer func() {
			p.runtimeSupport().UpdateModelRunPromptMetrics(ctx, diagnosticID, map[string]any{}, time.Since(requestStarted))
		}()
		requestCtx, cancel := context.WithTimeout(runCtx, assignment.Timeout)
		defer cancel()
		result, err := p.streamWithEino(requestCtx, assignment, messages, providerRequestID, onChunk)
		if err != nil {
			return "", err
		}
		p.recordProviderSuccess(ctx, assignment, role, correlationID, messages, map[string]any{"text": result, "streamed": true})
		return result, nil
	})
}

func (p *ProviderClient) Embed(ctx context.Context, text string) (string, []float64, error) {
	correlationID := "embedding:" + stableDigest(text)
	ctx = ensureProviderAttemptIdentity(ctx)
	assignment, err := p.assignment(ctx, "embedding")
	if err != nil {
		p.recordProviderPreflightFailure(ctx, providerAssignment{}, "embedding", correlationID, "assignment", nil, err)
		return "", nil, err
	}
	return p.embedWithAssignment(ctx, text, assignment)
}

func (p *ProviderClient) embedWithAssignment(ctx context.Context, text string, assignment providerAssignment) (string, []float64, error) {
	if assignment.Role != "embedding" || strings.TrimSpace(assignment.EndpointID) == "" || strings.TrimSpace(assignment.ModelID) == "" || strings.TrimSpace(assignment.BaseURL) == "" {
		return "", nil, errors.New("embedding_assignment_invalid")
	}
	correlationID := "embedding:" + stableDigest(assignment.ModelID+":"+text)
	ctx = ensureProviderAttemptIdentity(ctx)
	diagnostics := providerPromptDiagnostics(ctx)
	diagnostics["model_configuration"] = providerAssignmentDiagnostics(assignment)
	ctx = WithPromptDiagnostics(ctx, diagnostics)
	providerRequestID := providerDiagnosticRequestID("embedding", correlationID)
	prompt := []map[string]any{{"role": "user", "content": text}}
	scenario := providerScenario(ctx, "embedding", "")
	diagnosticID := p.runtimeSupport().RecordQueuedModelRun(ctx, "embedding", assignment.EndpointID, assignment.ModelID, correlationID, scenario, 0, prompt)
	queuedResult, queuedErr := runProviderQueued(p, ctx, assignment.Role, scenario, 0, diagnosticID, func(runCtx context.Context) (struct {
		model  string
		vector []float64
	}, error) {
		requestCtx, cancel := context.WithTimeout(runCtx, assignment.Timeout)
		defer cancel()
		factory := NewEinoModelFactory(p.HTTP)
		embedHTTP := einoHTTPClientWithHeaders(p.HTTP, map[string]string{
			"Idempotency-Key": providerRequestID, "X-Fluctlight-Provider-Request-Id": providerRequestID,
		})
		embedder, err := factory.NewEmbedder(requestCtx, EinoModelConfig{
			APIKey: assignment.Secret, BaseURL: assignment.BaseURL, Model: assignment.ModelID,
			Timeout: assignment.Timeout, HTTPClient: embedHTTP,
		})
		if err != nil {
			p.recordProviderFailure(runCtx, assignment, "embedding", correlationID, prompt, providerRunErrorCode(err))
			return struct {
				model  string
				vector []float64
			}{}, err
		}
		vectors, err := embedder.EmbedStrings(requestCtx, []string{text})
		if err != nil {
			p.recordProviderFailure(runCtx, assignment, "embedding", correlationID, prompt, providerRunErrorCode(err))
			return struct {
				model  string
				vector []float64
			}{}, err
		}
		if len(vectors) == 0 || len(vectors[0]) == 0 {
			p.recordProviderFailure(runCtx, assignment, "embedding", correlationID, prompt, "embedding_response_empty")
			return struct {
				model  string
				vector []float64
			}{}, fmt.Errorf("embedding response is empty")
		}
		p.recordProviderSuccess(runCtx, assignment, "embedding", correlationID, prompt, map[string]any{"dimensions": len(vectors[0])})
		return struct {
			model  string
			vector []float64
		}{model: assignment.ModelID, vector: vectors[0]}, nil
	})
	return queuedResult.model, queuedResult.vector, queuedErr
}

func (p *ProviderClient) embeddingAssignmentByID(ctx context.Context, endpointID, modelID string) (providerAssignment, error) {
	endpointID = strings.TrimSpace(endpointID)
	modelID = strings.TrimSpace(modelID)
	if endpointID == "" || modelID == "" {
		return providerAssignment{}, errors.New("embedding_assignment_identity_invalid")
	}
	endpoint, err := p.endpointCredentialSnapshot(ctx, endpointID)
	if err != nil {
		return providerAssignment{}, err
	}
	if strings.EqualFold(endpoint.CapabilityStatus, "failed") {
		return providerAssignment{}, errors.New("embedding_assignment_preflight_failed")
	}
	secret, err := p.decryptEndpointCredential(endpoint)
	if err != nil {
		return providerAssignment{}, err
	}
	return providerAssignment{Role: "embedding", EndpointID: endpointID, SecretPurpose: endpoint.Purpose, EndpointRevision: endpoint.EndpointRevision, CredentialRevision: endpoint.CredentialRevision, BaseURL: strings.TrimRight(endpoint.BaseURL, "/"), ModelID: modelID, Secret: secret, Timeout: 120 * time.Second}, nil
}
