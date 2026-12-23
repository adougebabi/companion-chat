package core

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// Reply text recovery (T-418).
//
// The chat model often writes its conversation.reply into the message body
// instead of returning a native ToolCall: the Gemma tool dialect
// (conversation_reply{parts:[{text:<|"|>…<|"|>,type:<|"|>speech<|"|>}]}),
// a JSON object, <speech>/<action>/<thought> tags, or role labels at the start
// of lines. The model has already written the reply, so Core reads it as the
// parts of one conversation.reply and runs that capability itself under a
// Core call ID. Only conversation.reply is ever recovered; any other Tool
// written in text is ignored. Plain prose without any reply structure keeps
// the existing one-shot publication correction and failure.

const (
	replyTextFormatGemma  = "gemma_tool_text"
	replyTextFormatJSON   = "json_object"
	replyTextFormatYAML   = "yaml_parts"
	replyTextFormatXML    = "xml_tags"
	replyTextFormatLabels = "line_labels"

	recoveredReplyCallPrefix = "core_text_reply_"
)

var errReplyTextNoVisiblePart = errors.New("recovered reply needs a speech or action part")

type recoveredReplyText struct {
	Parts  []replyPart
	Intent string
	Format string
}

var (
	replyTextGemmaQuote   = regexp.MustCompile(`<\|"\|>`)
	replyTextListMarkup   = regexp.MustCompile(`(?i)</?(?:li|ul|ol)\s*/?>`)
	replyTextBareKey      = regexp.MustCompile(`([{,\[]\s*)([A-Za-z_][A-Za-z0-9_]*)\s*:`)
	replyTextObject       = regexp.MustCompile(`\{[^{}]*\}`)
	replyTextJSONText     = regexp.MustCompile(`"text"\s*:\s*"((?:[^"\\]|\\.)*)`)
	replyTextJSONType     = regexp.MustCompile(`"typ[a-z]*"\s*:\s*"?(speech|action|thought)`)
	replyTextJSONIntent   = regexp.MustCompile(`"?response_intent"?\s*:\s*"((?:[^"\\]|\\.)*)"`)
	replyTextYAMLItem     = regexp.MustCompile(`(?m)^\s*-\s*text:\s*(.+?)\s*\n\s*type:\s*(speech|action|thought)\b`)
	replyTextYAMLIntent   = regexp.MustCompile(`(?m)^\s*response_intent:\s*"?(.+?)"?\s*$`)
	replyTextXMLPair      = regexp.MustCompile(`(?s)<text>(.*?)</text>\s*<type>\s*(speech|action|thought)\s*</type>`)
	replyTextXMLPart      = regexp.MustCompile(`(?s)<(speech|action|thought)>(.*?)</(?:speech|action|thought)>`)
	replyTextXMLIntent    = regexp.MustCompile(`(?s)<response_intent>(.*?)</response_intent>`)
	replyTextAnyTag       = regexp.MustCompile(`</?[A-Za-z_][A-Za-z0-9_]*\s*/?>`)
	replyTextLabel        = regexp.MustCompile(`(?i)^\s*[\[【*]*\s*(speech|action|thought|说|动作|心声|内心)\s*(?:[:：/]\s*|\s+|$)`)
	replyTextLabelClosing = regexp.MustCompile(`[\]】*]+\s*$`)
	replyTextDecisionLine = regexp.MustCompile(`(?i)^\s*(decision|response_intent|conversation_reply|parts)\s*[:：{]`)
)

// recoverReplyText reads one conversation.reply from body text that carries a
// reply structure (tool dialect, JSON/YAML parts, tags or role labels).
func recoverReplyText(content string) (recoveredReplyText, bool) {
	text := strings.TrimSpace(content)
	if text == "" {
		return recoveredReplyText{}, false
	}
	if recovered, ok := recoverStructuredReplyText(text); ok {
		return recovered, true
	}
	if recovered, ok := recoverXMLReplyText(text); ok {
		return recovered, true
	}
	if recovered, ok := recoverLabelledReplyText(text); ok {
		return recovered, true
	}
	return recoveredReplyText{}, false
}

// recoverStructuredReplyText reads the Gemma tool dialect, JSON and YAML part
// lists. Every part object is read on its own so one damaged item or a
// truncated tail does not lose the parts before it.
func recoverStructuredReplyText(text string) (recoveredReplyText, bool) {
	format := ""
	// Only a reply carries parts; another Tool written in text never does.
	if !strings.Contains(text, "parts") {
		return recoveredReplyText{}, false
	}
	switch {
	case strings.Contains(text, `<|"|>`):
		format = replyTextFormatGemma
	case strings.Contains(text, "{"):
		format = replyTextFormatJSON
	case strings.Contains(text, "parts:") && replyTextYAMLItem.MatchString(text):
		format = replyTextFormatYAML
	default:
		return recoveredReplyText{}, false
	}
	if format == replyTextFormatYAML {
		raw := []any{}
		for _, match := range replyTextYAMLItem.FindAllStringSubmatch(text, -1) {
			raw = append(raw, map[string]any{"type": match[2], "text": strings.Trim(match[1], `"'`)})
		}
		intent := ""
		if match := replyTextYAMLIntent.FindStringSubmatch(text); match != nil {
			intent = strings.TrimSpace(match[1])
		}
		return recoveredFromRaw(raw, intent, format)
	}
	normalized := replyTextGemmaQuote.ReplaceAllString(text, `"`)
	normalized = replyTextListMarkup.ReplaceAllString(normalized, "")
	normalized = strings.ReplaceAll(normalized, `"'`, `"`)
	normalized = strings.ReplaceAll(normalized, `'"`, `"`)
	normalized = replyTextBareKey.ReplaceAllString(normalized, `$1"$2":`)
	// Strip a stray quote left before a key separator, such as …',"type".
	normalized = strings.ReplaceAll(normalized, `',`, `",`)

	raw := []any{}
	for _, object := range replyTextObject.FindAllString(normalized, -1) {
		if item, ok := recoveredPartObject(object); ok {
			raw = append(raw, item)
		}
	}
	// A truncated last part has no closing brace; read what is there.
	if last := strings.LastIndex(normalized, "{"); last >= 0 && !strings.Contains(normalized[last:], "}") {
		if item, ok := recoveredPartObject(normalized[last:]); ok {
			raw = append(raw, item)
		}
	}
	intent := ""
	if match := replyTextJSONIntent.FindStringSubmatch(normalized); match != nil {
		intent = unquoteRecoveredJSON(match[1])
	}
	return recoveredFromRaw(raw, intent, format)
}

func recoveredPartObject(object string) (map[string]any, bool) {
	var decoded map[string]any
	if err := json.Unmarshal([]byte(object), &decoded); err == nil {
		kind, text := replyPartRawFields(decoded)
		if text != "" && (kind == replyPartSpeech || kind == replyPartAction || kind == replyPartThought) {
			return map[string]any{"type": kind, "text": text}, true
		}
	}
	textMatch := replyTextJSONText.FindStringSubmatch(object)
	if textMatch == nil {
		return nil, false
	}
	kind := replyPartSpeech
	if typeMatch := replyTextJSONType.FindStringSubmatch(object); typeMatch != nil {
		kind = typeMatch[1]
	}
	return map[string]any{"type": kind, "text": unquoteRecoveredJSON(textMatch[1])}, true
}

func unquoteRecoveredJSON(value string) string {
	var decoded string
	if err := json.Unmarshal([]byte(`"`+value+`"`), &decoded); err == nil {
		return decoded
	}
	return value
}

func recoverXMLReplyText(text string) (recoveredReplyText, bool) {
	raw := []any{}
	if pairs := replyTextXMLPair.FindAllStringSubmatch(text, -1); len(pairs) > 0 {
		for _, match := range pairs {
			raw = append(raw, map[string]any{"type": match[2], "text": match[1]})
		}
	} else {
		matches := replyTextXMLPart.FindAllStringSubmatchIndex(text, -1)
		if len(matches) == 0 {
			return recoveredReplyText{}, false
		}
		cursor := 0
		for _, match := range matches {
			// Untagged text between tags is what the character says.
			if between := strings.TrimSpace(replyTextAnyTag.ReplaceAllString(text[cursor:match[0]], "")); between != "" {
				raw = append(raw, map[string]any{"type": replyPartSpeech, "text": between})
			}
			raw = append(raw, map[string]any{"type": text[match[2]:match[3]], "text": text[match[4]:match[5]]})
			cursor = match[1]
		}
		if tail := strings.TrimSpace(replyTextAnyTag.ReplaceAllString(text[cursor:], "")); tail != "" {
			raw = append(raw, map[string]any{"type": replyPartSpeech, "text": tail})
		}
	}
	intent := ""
	if match := replyTextXMLIntent.FindStringSubmatch(text); match != nil {
		intent = strings.TrimSpace(match[1])
	}
	return recoveredFromRaw(raw, intent, replyTextFormatXML)
}

// recoverLabelledReplyText reads role labels at the start of lines:
// "thought: …", "action 停下笔", "[speech: …]", or a label alone on its line
// that applies to the following lines until a blank line or the next label.
func recoverLabelledReplyText(text string) (recoveredReplyText, bool) {
	raw := []any{}
	labelled := false
	current := replyPartSpeech
	sticky := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			current, sticky = replyPartSpeech, false
			continue
		}
		if replyTextDecisionLine.MatchString(trimmed) {
			continue
		}
		if match := replyTextLabel.FindStringSubmatchIndex(trimmed); match != nil {
			labelled = true
			kind := map[string]string{"speech": replyPartSpeech, "说": replyPartSpeech, "action": replyPartAction, "动作": replyPartAction,
				"thought": replyPartThought, "心声": replyPartThought, "内心": replyPartThought}[strings.ToLower(trimmed[match[2]:match[3]])]
			rest := strings.TrimSpace(replyTextLabelClosing.ReplaceAllString(trimmed[match[1]:], ""))
			if rest == "" {
				current, sticky = kind, true
				continue
			}
			raw = append(raw, map[string]any{"type": kind, "text": rest})
			current, sticky = replyPartSpeech, false
			continue
		}
		kind := replyPartSpeech
		if sticky {
			kind = current
		}
		raw = append(raw, map[string]any{"type": kind, "text": trimmed})
	}
	if !labelled {
		return recoveredReplyText{}, false
	}
	return recoveredFromRaw(raw, "", replyTextFormatLabels)
}

func recoveredFromRaw(raw []any, intent, format string) (recoveredReplyText, bool) {
	cleaned := make([]any, 0, len(raw))
	for _, item := range raw {
		value := mapValue(item)
		text := cleanRecoveredReplyText(stringValue(value["text"]))
		if text == "" {
			continue
		}
		cleaned = append(cleaned, map[string]any{"type": value["type"], "text": text})
	}
	if len(cleaned) == 0 {
		return recoveredReplyText{}, false
	}
	parts, err := normalizeRecoveredParts(cleaned)
	if err != nil {
		return recoveredReplyText{}, false
	}
	return recoveredReplyText{Parts: parts, Intent: cleanRecoveredReplyText(intent), Format: format}, true
}

// normalizeRecoveredParts keeps action tags in speech text: they are read from
// the reply arguments by the formal capability, exactly as for a native call.
func normalizeRecoveredParts(raw []any) ([]replyPart, error) {
	parts := []replyPart{}
	for _, item := range raw {
		value := mapValue(item)
		kind, text := stringValue(value["type"]), stringValue(value["text"])
		if kind == replyPartSpeech && len(replyActionTagPattern.FindAllStringIndex(text, -1)) > 0 {
			parts = append(parts, replyPart{Type: kind, Text: text})
			continue
		}
		normalized, err := normalizeReplyParts([]any{value})
		if err != nil {
			if kind == replyPartThought {
				parts = append(parts, replyPart{Type: kind, Text: text})
				continue
			}
			return nil, err
		}
		parts = append(parts, normalized...)
	}
	visible := false
	for _, part := range parts {
		if part.Type != replyPartThought {
			visible = true
		}
	}
	if !visible {
		return nil, errReplyTextNoVisiblePart
	}
	return parts, nil
}

func cleanRecoveredReplyText(text string) string {
	text = replyTextGemmaQuote.ReplaceAllString(text, "")
	text = replyTextListMarkup.ReplaceAllString(text, "")
	text = replyTextAnyTag.ReplaceAllString(text, "")
	text = replyMarkupTag.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, `\n`, "\n")
	text = strings.Trim(text, " \t\r\n\"'`*,")
	if replyTextDecisionLine.MatchString(text) {
		return ""
	}
	return strings.TrimSpace(text)
}

// recoverConversationReplyMessage turns body text into one native
// conversation.reply ToolCall under a Core call ID. It applies only while a
// conversation publication is still open and the message carries no ToolCall.
func recoverConversationReplyMessage(ctx context.Context, support ProviderRuntimeSupport, message *schema.Message) (*schema.Message, bool) {
	if message == nil || len(message.ToolCalls) != 0 || !conversationPublicationProposal(ctx) {
		return message, false
	}
	recovered, ok := recoverReplyText(message.Content)
	if !ok {
		return message, false
	}
	parts := make([]any, 0, len(recovered.Parts))
	for _, part := range recovered.Parts {
		parts = append(parts, map[string]any{"type": part.Type, "text": part.Text})
	}
	args := map[string]any{"parts": parts, "decision": map[string]any{"response_intent": firstString(recovered.Intent, "reply")}}
	encoded, err := json.Marshal(args)
	if err != nil {
		return message, false
	}
	owned := *message
	owned.Content = ""
	owned.ToolCalls = []schema.ToolCall{{
		ID:   recoveredReplyCallPrefix + stableDigest(message.Content)[:16],
		Type: "function",
		Function: schema.FunctionCall{
			Name:      conversationReplyCapabilityName,
			Arguments: string(encoded),
		},
	}}
	if owned.ResponseMeta != nil {
		meta := *owned.ResponseMeta
		meta.FinishReason = "tool_calls"
		owned.ResponseMeta = &meta
	}
	recordReplyTextRecovered(ctx, support, recovered, message.Content)
	return &owned, true
}

func recordReplyTextRecovered(ctx context.Context, support ProviderRuntimeSupport, recovered recoveredReplyText, content string) {
	if support == nil {
		return
	}
	fid, correlation := "", ""
	if run := replyRunFromContext(ctx); run != nil {
		fid, correlation = run.Scope.FluctlightID, run.Scope.CorrelationID
	}
	excerpt := []rune(strings.TrimSpace(content))
	if len(excerpt) > 300 {
		excerpt = excerpt[:300]
	}
	support.RecordDiagnosticEvent(ctx, "reply.output.recovered", "warning", fid, "", correlation, map[string]any{
		"format": recovered.Format, "parts": len(recovered.Parts), "content_excerpt": string(excerpt),
	})
}
