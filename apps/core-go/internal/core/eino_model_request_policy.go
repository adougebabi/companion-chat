package core

import (
	"context"
	"encoding/json"
	"fmt"

	openaiext "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
)

// physicalModelRequestPolicy is a task-owned, request-scoped decision made
// immediately before one physical Provider request. The common model runtime
// only applies transport options; it does not know which business task owns
// the policy or how that task determines its current state.
type physicalModelRequestPolicy interface {
	DecidePhysicalModelRequest(context.Context) (physicalModelRequestDecision, error)
}

type physicalModelRequestDecision struct {
	ToolChoice         schema.ToolChoice
	OmitResponseFormat bool
	// AllowedToolNames narrows this physical request's installed catalog only.
	// Nil preserves the task's catalog; it never grants a new capability.
	AllowedToolNames []string
	// Overrides apply only to installed tools that remain in the physical catalog.
	ToolInputSchemas map[string]map[string]any
	// Exclusions remove an already fulfilled action while retaining real pending
	// media/context tools. They never expand the physical installed catalog.
	ExcludedToolNames []string
	DisableThinking   bool
	// ToolCallFallback is a task-owned operational final response if a Provider
	// ignores an explicitly empty Tool catalog. It never masks request errors.
	ToolCallFallback *schema.Message
}

func (m *queuedToolCallingChatModel) physicalRequestOptions(ctx context.Context, opts []model.Option) (*queuedToolCallingChatModel, []model.Option, map[string]any, error) {
	if repair, _ := ctx.Value(finalRepairContextKey{}).(bool); repair {
		return m, finalRepairModelOptions(opts), m.responseFormat, nil
	}
	policy, ok := physicalModelRequestPolicyFromContext(ctx)
	decision := physicalModelRequestDecision{}
	if ok {
		var err error
		decision, err = policy.DecidePhysicalModelRequest(ctx)
		if err != nil {
			return m, nil, nil, err
		}
	}
	if decision.ToolCallFallback != nil {
		if decision.ToolChoice != schema.ToolChoiceForbidden || decision.AllowedToolNames == nil || len(decision.AllowedToolNames) != 0 {
			return m, nil, nil, fmt.Errorf("physical_request_tool_fallback_invalid")
		}
		copyModel := *m
		copyModel.toolCallFallback = decision.ToolCallFallback
		m = &copyModel
	}
	if decision.AllowedToolNames != nil || len(decision.ExcludedToolNames) > 0 || len(decision.ToolInputSchemas) > 0 {
		allowed := map[string]bool{}
		excluded := map[string]bool{}
		for _, name := range decision.ExcludedToolNames {
			excluded[name] = true
		}
		for _, name := range decision.AllowedToolNames {
			allowed[name] = true
		}
		definitions := []CapabilityDefinition{}
		for _, d := range m.definitions {
			if !excluded[d.Name] && (decision.AllowedToolNames == nil || allowed[d.Name]) {
				if input, ok := decision.ToolInputSchemas[d.Name]; ok {
					d.InputSchema = input
				}
				definitions = append(definitions, d)
				delete(allowed, d.Name)
			}
		}
		if len(allowed) != 0 || len(definitions) == 0 && decision.ToolChoice != schema.ToolChoiceForbidden {
			return m, nil, nil, fmt.Errorf("physical_request_tool_catalog_invalid")
		}
		infos, err := aiagent.CapabilityToolInfos(definitions)
		if err != nil {
			return m, nil, nil, err
		}
		copyModel := *m
		copyModel.definitions = definitions
		copyModel.toolInfos = infos
		m = &copyModel
		opts = append(opts, model.WithTools(infos))
	}
	// Native Tool selection and final DTO grammar are separate protocols. Keep
	// every installed Tool available for optional continuation, but apply the
	// final schema only to the existing isolated, tool-free repair request.
	// Inspect effective options because disclosure and task policy can replace
	// the bound catalog immediately before this physical request.
	if len(model.GetCommonOptions(&model.Options{Tools: m.toolInfos}, opts...).Tools) > 0 {
		decision.OmitResponseFormat = true
	}
	ctx = withPhysicalModelRequestPolicy(ctx, physicalModelRequestPolicyFunc(func(context.Context) (physicalModelRequestDecision, error) { return decision, nil }))
	opts, format, err := applyPhysicalModelRequestPolicy(ctx, opts, m.responseFormat)
	return m, opts, format, err
}

type physicalModelRequestPolicyFunc func(context.Context) (physicalModelRequestDecision, error)

func (f physicalModelRequestPolicyFunc) DecidePhysicalModelRequest(ctx context.Context) (physicalModelRequestDecision, error) {
	return f(ctx)
}

type physicalModelRequestPolicyContextKey struct{}
type physicalModelRequestPolicyDisabled struct{}

func withPhysicalModelRequestPolicy(ctx context.Context, policy physicalModelRequestPolicy) context.Context {
	if policy == nil {
		return ctx
	}
	return context.WithValue(ctx, physicalModelRequestPolicyContextKey{}, policy)
}

func physicalModelRequestPolicyFromContext(ctx context.Context) (physicalModelRequestPolicy, bool) {
	policy, ok := ctx.Value(physicalModelRequestPolicyContextKey{}).(physicalModelRequestPolicy)
	return policy, ok && policy != nil
}

func withoutPhysicalModelRequestPolicy(ctx context.Context) context.Context {
	return context.WithValue(ctx, physicalModelRequestPolicyContextKey{}, physicalModelRequestPolicyDisabled{})
}

func applyPhysicalModelRequestPolicy(ctx context.Context, opts []model.Option, responseFormat map[string]any) ([]model.Option, map[string]any, error) {
	policy, ok := physicalModelRequestPolicyFromContext(ctx)
	if !ok {
		return opts, responseFormat, nil
	}
	decision, err := policy.DecidePhysicalModelRequest(ctx)
	if err != nil {
		return nil, nil, err
	}
	if decision.ToolChoice != "" {
		opts = append(opts, model.WithToolChoice(decision.ToolChoice))
	}
	{
		opts = append(opts, openaiext.WithRequestPayloadModifier(func(callCtx context.Context, _ []*schema.Message, raw []byte) ([]byte, error) {
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				return nil, err
			}
			// The pinned OpenAI adapter turns forced choice with one Tool into
			// an object. Task-owned policies use the string protocol; the
			// physical catalog already expresses any allowed Tool restriction.
			switch decision.ToolChoice {
			case schema.ToolChoiceForced:
				body["tool_choice"] = "required"
			case schema.ToolChoiceAllowed:
				body["tool_choice"] = "auto"
			case schema.ToolChoiceForbidden:
				body["tool_choice"] = "none"
			}
			if decision.ToolChoice == schema.ToolChoiceForbidden && decision.AllowedToolNames != nil && len(decision.AllowedToolNames) == 0 {
				delete(body, "tools")
				delete(body, "tool_choice")
				delete(body, "parallel_tool_calls")
			}
			if decision.DisableThinking {
				body["enable_thinking"] = false
			}
			if decision.OmitResponseFormat {
				delete(body, "response_format")
			}
			observePhysicalRequest(callCtx, body)
			return json.Marshal(body)
		}))
	}
	if decision.OmitResponseFormat {
		return opts, nil, nil
	}
	return opts, responseFormat, nil
}

// Final correction has no business admission or context refresh. Keep correlation,
// references and cancellation, but mask gates which can reinstall Tools or mutate
// persona state before a physical request.
type finalRepairContextKey struct{}

func finalRepairContext(ctx context.Context) context.Context {
	ctx = withoutPhysicalModelRequestPolicy(ctx)
	ctx = context.WithValue(ctx, systemOneRunSelectionKey{}, (*systemOneRunSelection)(nil))
	ctx = context.WithValue(ctx, systemOnePersonaKey{}, (*systemOnePersonaAdmission)(nil))
	if bridge, ok := adkCapabilityContext(ctx); ok {
		bridge.Refresh = nil
		ctx = context.WithValue(ctx, adkConversationContextKey{}, bridge)
	}
	return context.WithValue(ctx, finalRepairContextKey{}, true)
}

func finalRepairModelOptions(opts []model.Option) []model.Option {
	opts = append(append([]model.Option(nil), opts...), model.WithTools([]*schema.ToolInfo{}))
	return append(opts, openaiext.WithRequestPayloadModifier(func(callCtx context.Context, _ []*schema.Message, raw []byte) ([]byte, error) {
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, err
		}
		delete(body, "tools")
		delete(body, "tool_choice")
		delete(body, "parallel_tool_calls")
		body["enable_thinking"] = false
		observePhysicalRequest(callCtx, body)
		return json.Marshal(body)
	}))
}
