package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ReplyMediaRequest struct {
	Kind   string `json:"kind"`
	Intent string `json:"intent"`
}
type ReplyDraft struct {
	AttachmentRefs        []string                      `json:"attachment_refs,omitempty"`
	Text                  string                        `json:"text"`
	MediaRequests         []ReplyMediaRequest           `json:"media_requests,omitempty"`
	Mode                  string                        `json:"mode"`
	ModelRef              string                        `json:"model_ref"`
	ConfigVersion         int64                         `json:"config_version"`
	LifeRevision          string                        `json:"life_revision,omitempty"`
	FactsRevision         string                        `json:"facts_revision,omitempty"`
	ExpressionVersion     string                        `json:"expression_version,omitempty"`
	Expression            ReplyExpressionContract       `json:"expression_contract,omitempty"`
	Style                 ReplyStyleTrace               `json:"style,omitempty"`
	Candidates            []ReplyStyleTrace             `json:"candidates,omitempty"`
	RawCandidate          string                        `json:"raw_candidate,omitempty"`
	FinishReason          string                        `json:"finish_reason,omitempty"`
	ProviderUsage         map[string]any                `json:"provider_usage,omitempty"`
	CommittedText         string                        `json:"committed_text,omitempty"`
	CommittedMetadata     map[string]any                `json:"committed_metadata,omitempty"`
	ExpressionSuggestions []expressionSuggestionBinding `json:"expression_suggestions,omitempty"`
}

func parseReplyDraft(text string) (ReplyDraft, error) {
	return parseReplyDraftForScene(text, "")
}

func parseReplyDraftForScene(text, scene string) (draft ReplyDraft, err error) {
	defer func() {
		if err != nil {
			draft.Text = ""
		}
	}()
	text = trimReplyText(text)
	// A fenced JSON envelope is still an envelope, never chat prose.
	if lines := strings.Split(text, "\n"); len(lines) > 1 && replyFence(lines[0]) {
		lines = lines[1:]
		if replyFence(lines[len(lines)-1]) {
			lines = lines[:len(lines)-1]
		}
		inner := strings.TrimSpace(strings.Join(lines, "\n"))
		if strings.HasPrefix(inner, "{") && (strings.Contains(inner, `"text"`) || strings.Contains(inner, `"media_requests"`)) {
			text = inner
		}
	}
	draft = ReplyDraft{Text: text}
	if strings.HasPrefix(text, "{") {
		var shape map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &shape) == nil && (shape["text"] != nil || shape["media_requests"] != nil) {
			var envelope struct {
				Text          string              `json:"text"`
				MediaRequests []ReplyMediaRequest `json:"media_requests"`
			}
			// Ignore extraneous envelope fields rather than letting format drift
			// suppress a real reply. Keep strict validation of actual media data.
			fields := map[string]json.RawMessage{}
			for _, key := range []string{"text", "media_requests"} {
				if value, exists := shape[key]; exists {
					fields[key] = value
				}
			}
			known, _ := json.Marshal(fields)
			envelope, err = decodeReplyVisionSetting(known, envelope)
			if err != nil {
				return draft, errors.New("reply_envelope_invalid")
			}
			draft.Text = trimReplyText(envelope.Text)
			draft.MediaRequests = envelope.MediaRequests
		} else {
			draft.Text = replyEnvelopeBody(text)
		}
	}
	if draft.Text == "" || len([]rune(draft.Text)) > 32000 || len(draft.MediaRequests) > 2 {
		return draft, errors.New("reply_draft_invalid")
	}
	draft.Text = extractReplyBody(normalizeReplyText(draft.Text))
	if scene != replySceneMoment {
		draft.Text = stripReplyMarkdownHeadings(draft.Text)
	}
	if strings.TrimSpace(draft.Text) == "" {
		return draft, errors.New("reply_draft_invalid")
	}
	for _, request := range draft.MediaRequests {
		if (request.Kind != "image" && request.Kind != "sticker") || strings.TrimSpace(request.Intent) == "" || len([]rune(request.Intent)) > 2048 {
			return draft, errors.New("reply_media_request_invalid")
		}
	}
	return draft, nil
}

// Normalize prose paragraph spacing, preserving fenced/inline code escapes.
func normalizeReplyText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var lines []string
	var fence replyMarkdownFence
	blank := false
	for _, line := range strings.Split(text, "\n") {
		if fence.consume(line) || replyIndentedCodeLine(line) {
			lines = append(lines, line)
			blank = false
			continue
		}
		segments := strings.Split(line, "`")
		for index := range segments {
			if index%2 == 0 {
				segments[index] = strings.ReplaceAll(segments[index], `\n`, "\n")
			}
		}
		line = strings.Join(segments, "`")
		for _, part := range strings.Split(line, "\n") {
			if strings.TrimSpace(part) == "" {
				if blank {
					continue
				}
				part = ""
				blank = true
			} else {
				blank = false
			}
			lines = append(lines, part)
		}
	}
	return trimReplyText(strings.Join(lines, "\n"))
}

type ConversationReplyTaskInput struct {
	Context               ReplyContextInput
	Assignment            providerAssignment
	ConfigVersion         int64
	CorrelationID         string
	ParentRunID           string
	DraftRef              string
	Concurrency           int
	Mode                  string
	ExpressionSuggestions []expressionSuggestionBinding
	ClaimStyleRepair      func(context.Context, ReplyStyleTrace) error
	RecordStyleTrace      func(context.Context, ReplyStyleTrace)
}

// Clear parent model/tool policy while retaining authorization, logical lease,
// cancellation and the source lifecycle guard. No parent transcript is reused.
func isolatedReplyModelContext(ctx context.Context) context.Context {
	ctx = withoutPhysicalModelRequestPolicy(ctx)
	ctx = withoutAgentModelRoute(ctx)
	ctx = context.WithValue(ctx, systemOneRunSelectionKey{}, (*systemOneRunSelection)(nil))
	ctx = context.WithValue(ctx, systemOnePersonaKey{}, (*systemOnePersonaAdmission)(nil))
	ctx = context.WithValue(ctx, adkConversationContextKey{}, adkConversationContext{})
	ctx = context.WithValue(ctx, runtimeContextRefreshPlanKey{}, (func(context.Context) (modelContextRefreshContent, error))(nil))
	ctx = context.WithValue(ctx, finalRepairContextKey{}, false)
	ctx = withoutProviderQueueBypass(ctx)
	return WithPromptDiagnostics(ctx, map[string]any{})
}

func replyTaskVariant(input ReplyContextInput) string {
	variant := "private_reply"
	if input.Scene == replySceneMoment {
		variant = "moment"
	} else if input.Proactive {
		variant = "proactive"
	}
	if input.StyleRepair {
		return variant + ".style_repair"
	}
	if input.OutputCorrection != "" {
		return variant + ".correction"
	}
	return variant
}

func (a *App) RunConversationReplyTask(ctx context.Context, input ConversationReplyTaskInput) (ReplyDraft, error) {
	ctx = isolatedReplyModelContext(ctx)
	var scopeErr error
	ctx, scopeErr = a.withDomainPluginScope(ctx)
	if scopeErr != nil {
		return ReplyDraft{}, scopeErr
	}
	if !domainCapabilityEnabled(ctx, "media.image.generate") {
		input.Context.CapabilityFacts = cloneMap(input.Context.CapabilityFacts)
		input.Context.CapabilityFacts["image_generation_registered"] = false
	}
	ctx = withFrozenProviderAssignment(ctx, conversationReplyModelRole, input.Assignment)
	ctx = WithProviderCorrelation(ctx, input.CorrelationID)
	ctx = WithProviderAttemptIdentity(ctx, "")
	ctx = withProviderCapacity(ctx, conversationReplyModelRole, max(1, input.Concurrency))
	imageTool := &replyImageRequestTool{expressionVersion: input.Context.ExpressionVersion}
	if a.DB == nil || a.DB.Pool() == nil {
		input.Context.CapabilityFacts = cloneMap(input.Context.CapabilityFacts)
		delete(input.Context.CapabilityFacts, "persona_detail_registered")
	}
	definitions := replyWriterDefinitions(input.Context)
	capabilities := []Capability{imageTool}
	if input.Context.CapabilityFacts["persona_detail_registered"] == true {
		capabilities = append(capabilities, personaDetailCapability{service: newPersonaDetailService(a)})
	}
	registry, err := NewCapabilityRegistry(capabilities...)
	if err != nil {
		return ReplyDraft{}, err
	}
	ctx = withCapabilityRunRegistry(ctx, registry)
	prompt, err := buildFactOnlyReplyContext(input.Context, input.Assignment)
	if err != nil {
		return ReplyDraft{}, err
	}
	if input.Context.Scene != replySceneMoment && len(input.Context.ExpressionSuggestions) > 0 {
		refs := make([]string, 0, len(input.ExpressionSuggestions))
		for _, suggestion := range input.ExpressionSuggestions {
			refs = append(refs, taskOptionalSourceRef("expression_candidate", suggestion.ID)...)
		}
		prompt = appendAssembledSourceSlots(prompt, "scoped_runtime_projection", PromptSlotRuntime, PromptSlotTrace{SlotID: "expression_suggestions", Source: "reviewed_expression_candidates", SourceRefs: refs, Reason: "selected_for_current_reply"})
	}
	diagnostics := cloneMap(prompt.Diagnostics)
	contract, err := replyExpressionContract(input.Context.ExpressionVersion)
	if err != nil {
		return ReplyDraft{}, err
	}
	for key, value := range map[string]any{"fluctlight_id": input.Context.Projection.FluctlightID, "conversation_id": input.Context.Projection.ConversationID, "run_id": input.CorrelationID, "parent_run_id": input.ParentRunID,
		"draft_ref": input.DraftRef, "reply_mode": firstString(input.Mode, "fact_only"), "output_scene": firstString(input.Context.Scene, "private_reply"), "effective_binding_role": input.Assignment.Role, "config_version": input.ConfigVersion, "prompt_version": contract.Version, "style_repair": input.Context.StyleRepair, "prompt_budget": prompt.Trace} {
		diagnostics[key] = value
	}
	ctx = WithPromptDiagnostics(ctx, diagnostics)
	invoker := &replyWriterInvoker{image: replyImageRequestInvoker{tool: imageTool}, app: a, input: input}
	result, err := a.RunFormalAgent(ctx, FormalAgentConversationReply, FormalAgentRunInput{Prompt: prompt, SchemaName: "conversation_reply_text", Variant: replyTaskVariant(input.Context), Definitions: definitions, Invoker: invoker})
	if err != nil {
		return ReplyDraft{}, err
	}
	draft, err := decodeReplyCompletion(result.Completion, input.Context, imageTool.requests, input.Assignment.Secret)
	if err != nil {
		return draft, err
	}
	if unexpectedReplyScriptTail(draft.Text, replyQualitySource(input.Context)) {
		if input.Context.StyleRepair {
			return draft, errReplyQualityRepair
		}
		repair := input
		repair.Context.StyleRepair = true
		repair.Context.OutputCorrection = "只修复正文末尾无来由的乱码残片。保留有语境的姓名、引语、外语和表情；不增加事实、不改变原意、不执行工具。只返回修复后的完整正文。"
		repair.Context.ToolFacts = []map[string]any{}
		for _, fact := range input.Context.ToolFacts {
			if fact["kind"] != "private_candidate_text" {
				repair.Context.ToolFacts = append(repair.Context.ToolFacts, fact)
			}
		}
		repair.Context.ToolFacts = append(repair.Context.ToolFacts, map[string]any{"kind": "private_candidate_text", "value": draft.Text})
		for _, request := range draft.MediaRequests {
			repair.Context.ToolFacts = append(repair.Context.ToolFacts, map[string]any{"kind": "media_action_result", "value": map[string]any{"kind": request.Kind, "intent": request.Intent, "status": "requested_not_generated"}})
		}
		repaired, repairErr := a.RunConversationReplyTask(ctx, repair)
		if repairErr != nil {
			return draft, fmt.Errorf("%w: %w", errReplyQualityRepair, repairErr)
		}
		repaired.MediaRequests = append([]ReplyMediaRequest(nil), draft.MediaRequests...)
		draft = repaired
	}
	draft.ExpressionVersion, draft.Expression = contract.Version, contract
	if !input.Context.StyleRepair && input.Context.Scene != replySceneMoment && replyUsesTextChatProtocol(contract.Version) {
		draft, err = a.validateAndRepairReplyStyle(ctx, input, draft, result.Completion.Text)
		if err != nil {
			return draft, err
		}
	}
	a.recordDiagnosticEvent(withProviderDiagnosticSecrets(ctx, input.Assignment.Secret), "reply.draft.prepared", "info", input.Context.Projection.FluctlightID, input.DraftRef, input.CorrelationID, map[string]any{"parent_run_id": input.ParentRunID, "draft_ref": input.DraftRef, "stage": "private_draft", "visibility": "not_published", "text": draft.Text, "media_requests": draft.MediaRequests, "style": draft.Style, "prompt_version": contract.Version, "reply_mode": firstString(input.Mode, "fact_only"), "config_version": input.ConfigVersion})
	draft.Mode = firstString(input.Mode, "fact_only")
	draft.ModelRef = input.Assignment.ModelID
	draft.ConfigVersion = input.ConfigVersion
	return draft, nil
}

func decodeReplyCompletion(completion ProviderCompletion, input ReplyContextInput, requests []ReplyMediaRequest, secret string) (ReplyDraft, error) {
	if secret != "" && strings.Contains(completion.Text, secret) {
		return ReplyDraft{}, errors.New("reply_secret_leak_rejected")
	}
	draft := ReplyDraft{RawCandidate: completion.Text, FinishReason: completion.FinishReason, ProviderUsage: cloneMap(completion.Usage)}
	if completion.FinishReason != "stop" {
		return draft, errors.New("reply_generation_incomplete")
	}
	parsed, err := parseReplyDraftForScene(completion.Text, input.Scene)
	parsed.RawCandidate, parsed.FinishReason, parsed.ProviderUsage = draft.RawCandidate, draft.FinishReason, draft.ProviderUsage
	if err != nil {
		return parsed, err
	}
	if len(parsed.MediaRequests) > 0 && len(requests) == 0 {
		return parsed, errors.New("reply_media_request_invalid")
	}
	parsed.MediaRequests = append([]ReplyMediaRequest(nil), requests...)
	if err := validateReplyMediaProse(parsed, input); err != nil {
		return parsed, err
	}
	return parsed, nil
}

func validateReplyMediaProse(draft ReplyDraft, input ReplyContextInput) error {
	// Reject the concrete fabricated attachment markers seen in failed Writer
	// output. Never turn such prose into a synthetic image or a Tool receipt.
	if strings.Contains(draft.Text, "[path data for ") {
		return errors.New("reply_media_placeholder_invalid")
	}
	if strings.Contains(draft.Text, "（发送图片）") || strings.Contains(draft.Text, "(发送图片)") {
		for _, fact := range input.ToolFacts {
			if stringValue(fact["kind"]) == "media_action_result" && stringValue(mapValue(fact["value"])["status"]) == "ready" {
				return nil
			}
		}
		return errors.New("reply_media_placeholder_invalid")
	}
	return nil
}
