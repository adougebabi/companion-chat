package core

import (
	"errors"
	"regexp"
	"strings"
)

// A private reply is an ordered list of parts: what the character says, what
// they visibly do, and their inner voice. The model submits parts through the
// direct reply Tool; Core stores one canonical text so history, memory and
// summaries keep reading a single string, and the browser parses it back:
//
//	speech  -> as is; consecutive speech parts are separated by a newline
//	action  -> （…）
//	thought -> （心声：…）
const (
	replyPartSpeech  = "speech"
	replyPartAction  = "action"
	replyPartThought = "thought"
)

const replyThoughtMarker = "心声："

// replyActionOffered is off for now (T-351): the local roleplay model used the
// action part to narrate sending a picture ("拍了张照片发过去") instead of calling
// media.image.generate, and its own earlier actions in history reinforced it.
// While off, the direct reply offers only speech and thought, an action the
// model still writes is dropped, and earlier actions are left out of the
// conversation history the model reads. Stored text and the browser are
// unchanged, so existing actions still render.
var replyActionOffered = false

// Inner-voice prefixes the model may write inside parentheses when it puts a
// thought in plain text instead of a thought part.
var replyThoughtPrefixes = []string{"心声：", "心声:", "心想：", "心想:", "内心：", "内心:", "心里想：", "心里想:", "OS：", "OS:", "os：", "os:"}

type replyPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func replyPartsSchema() map[string]any {
	description := "Your reply in the order it happens. speech: words you actually send; one item per chat bubble. action: your visible action or expression, without parentheses. thought: your inner voice, which the other person does not hear. Use at least one speech or action item."
	types := enumStringSchema(replyPartSpeech, replyPartAction, replyPartThought)
	if !replyActionOffered {
		description = "Your reply in the order it happens. speech: words you actually send; one item per chat bubble. thought: your inner voice, which the other person does not hear. Use at least one speech item."
		types = enumStringSchema(replyPartSpeech, replyPartThought)
	}
	return map[string]any{
		"type": "array", "minItems": 1, "maxItems": 24,
		"description": description,
		"items": objectSchema(map[string]any{
			"type": types,
			"text": map[string]any{"type": "string", "minLength": 1, "maxLength": 4000},
		}, []string{"type", "text"}, false),
	}
}

// normalizeReplyParts trims every part, moves （…） written inside speech into
// its own action or thought part and merges nothing else, so the order the
// model chose is kept.
func normalizeReplyParts(raw []any) ([]replyPart, error) {
	parts := []replyPart{}
	for _, item := range raw {
		kind, text := replyPartFields(mapValue(item))
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		switch kind {
		case replyPartSpeech:
			parts = append(parts, parseReplyText(text)...)
		case replyPartAction, replyPartThought:
			if tag := replyLineLabel.FindStringSubmatchIndex(text); tag != nil && strings.EqualFold(text[tag[2]:tag[3]], kind) {
				text = text[tag[1]:]
			}
			text = stripReplyMarkerText(text)
			if kind == replyPartAction {
				if thought, ok := replyThoughtText(text); ok {
					kind, text = replyPartThought, thought
				}
			} else if thought, ok := replyThoughtText(text); ok {
				text = thought
			}
			if text != "" {
				parts = append(parts, replyPart{Type: kind, Text: text})
			}
		default:
			return nil, errors.New("reply part type must be speech, action or thought")
		}
	}
	if !replyActionOffered {
		parts = withoutReplyActions(parts)
	}
	visible := false
	for _, part := range parts {
		if part.Type != replyPartThought {
			visible = true
		}
	}
	if !visible {
		if !replyActionOffered {
			return nil, errors.New("reply needs at least one speech part")
		}
		return nil, errors.New("reply needs at least one speech or action part")
	}
	return parts, nil
}

func withoutReplyActions(parts []replyPart) []replyPart {
	kept := make([]replyPart, 0, len(parts))
	for _, part := range parts {
		if part.Type != replyPartAction {
			kept = append(kept, part)
		}
	}
	return kept
}

// replyHistoryTextForModel is a stored reply as the chat model reads it in
// history. While actions are not offered, earlier actions are left out so the
// model does not imitate them; a reply that was only actions is kept as is.
func replyHistoryTextForModel(text string) string {
	if replyActionOffered || !strings.Contains(text, "（") {
		return text
	}
	parts := withoutReplyActions(parseReplyText(text))
	for _, part := range parts {
		if part.Type == replyPartSpeech {
			return canonicalReplyText(parts)
		}
	}
	return text
}

// replyPartFields reads one part. Models sometimes put the text under the part
// type ({"type":"action","action":"…"}), under content, or name only the type
// key ({"action":"…"}); all of these carry the same part.
func replyPartFields(value map[string]any) (string, string) {
	value = looseKeyObject(value)
	kind := strings.ToLower(strings.TrimSpace(stringValue(value["type"])))
	if kind == "" {
		for _, candidate := range []string{replyPartSpeech, replyPartAction, replyPartThought} {
			if stringValue(value[candidate]) != "" {
				kind = candidate
				break
			}
		}
	}
	text := stringValue(value["text"])
	if text == "" && kind != "" {
		text = stringValue(value[kind])
	}
	if text == "" {
		text = stringValue(value["content"])
	}
	return kind, replyMarkupTag.ReplaceAllString(text, "")
}

// looseKey undoes the escaping damage a model sometimes leaves in an object
// key, such as "\"action", ",\"response_intent" or " Type ".
func looseKey(key string) string {
	return strings.ToLower(strings.Trim(key, " \t\r\n\"'`\\,:{}[]"))
}

// looseKeyObject returns the object with cleaned keys. A key that is already
// clean wins over a damaged duplicate.
func looseKeyObject(value map[string]any) map[string]any {
	cleaned := make(map[string]any, len(value))
	for key, item := range value {
		if clean := looseKey(key); clean != "" {
			if _, exists := cleaned[clean]; !exists || key == clean {
				cleaned[clean] = item
			}
		}
	}
	return cleaned
}

// repairReplyPartItems rewrites every part as {type, text} before schema
// validation, so a part that used another key for its text is kept instead
// of failing the whole reply.
func repairReplyPartItems(raw []any) []any {
	repaired := make([]any, 0, len(raw))
	for _, item := range raw {
		value, ok := item.(map[string]any)
		if !ok {
			repaired = append(repaired, item)
			continue
		}
		kind, text := replyPartFields(value)
		repaired = append(repaired, map[string]any{"type": kind, "text": text})
	}
	if !replyActionOffered {
		// Drop actions while another part remains; an action-only reply is
		// left for the schema to reject so the model is told to use speech.
		kept := make([]any, 0, len(repaired))
		for _, item := range repaired {
			if part, ok := item.(map[string]any); !ok || part["type"] != replyPartAction {
				kept = append(kept, item)
			}
		}
		if len(kept) > 0 {
			repaired = kept
		}
	}
	return repaired
}

// Stray HTML tags such as </span> sometimes leak from a model's chat template
// into a reply; they are never part of what the character says.
var replyMarkupTag = regexp.MustCompile(`(?i)</?(?:span|div|p|br|b|i|em|strong|font|small|sup|sub)\b[^<>]*>`)

// Legacy model replies sometimes use a role label at the start of a line.
var replyLineLabel = regexp.MustCompile(`(?i)^[ \t]*(speech|action|thought)[ \t]*[:：][ \t]*`)

func canonicalReplyLines(text string) string {
	if !replyLineLabel.MatchString(text) && !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	depth := 0
	fenced := false
	changed := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if depth == 0 {
			if match := replyLineLabel.FindStringSubmatchIndex(line); match != nil {
				changed = true
				kind := strings.ToLower(line[match[2]:match[3]])
				body := strings.TrimSpace(line[match[1]:])
				if kind != replyPartSpeech {
					body = stripReplyMarkerText(body)
					if body != "" {
						if kind == replyPartThought {
							if thought, ok := replyThoughtText(body); ok {
								body = thought
							}
							body = replyThoughtMarker + body
						}
						body = "（" + body + "）"
					}
				}
				line = body
				lines[i] = line
			}
		}
		for _, ch := range line {
			if ch == '（' {
				depth++
			} else if ch == '）' && depth > 0 {
				depth--
			}
		}
	}
	if !changed {
		return text
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// A replay may refer to a message written before labelled replies were normalized.
// Preserve strict text equality for all other stored messages.
func matchesPublishedReplyText(stored, incoming string) bool {
	if stored == incoming {
		return true
	}
	cleaned := canonicalReplyLines(stored)
	return cleaned != stored && (cleaned == incoming || canonicalReplyText(parseReplyText(cleaned)) == incoming)
}

// parseReplyText splits plain reply text into parts. Full-width parentheses
// mark an action, or an inner voice when it starts with a thought prefix.
// Unbalanced parentheses stay in the speech unchanged.
func parseReplyText(text string) []replyPart {
	parts := []replyPart{}
	runes := []rune(canonicalReplyLines(text))
	speech := strings.Builder{}
	flush := func() {
		for _, line := range strings.Split(speech.String(), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				parts = append(parts, replyPart{Type: replyPartSpeech, Text: line})
			}
		}
		speech.Reset()
	}
	for index := 0; index < len(runes); index++ {
		if runes[index] != '（' {
			speech.WriteRune(runes[index])
			continue
		}
		depth, end := 0, -1
		for cursor := index; cursor < len(runes); cursor++ {
			if runes[cursor] == '（' {
				depth++
			} else if runes[cursor] == '）' {
				depth--
				if depth == 0 {
					end = cursor
					break
				}
			}
		}
		if end < 0 {
			speech.WriteString(string(runes[index:]))
			break
		}
		inner := stripReplyMarkerText(string(runes[index+1 : end]))
		index = end
		if inner == "" {
			continue
		}
		flush()
		if thought, ok := replyThoughtText(inner); ok {
			parts = append(parts, replyPart{Type: replyPartThought, Text: thought})
		} else {
			parts = append(parts, replyPart{Type: replyPartAction, Text: inner})
		}
	}
	flush()
	return parts
}

func replyThoughtText(text string) (string, bool) {
	for _, prefix := range replyThoughtPrefixes {
		if strings.HasPrefix(text, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(text, prefix)), true
		}
	}
	return "", false
}

// Action and thought text is rendered inside one pair of parentheses, so any
// parentheses the model put around or inside it are removed.
func stripReplyMarkerText(text string) string {
	text = strings.TrimSpace(text)
	for strings.HasPrefix(text, "（") && strings.HasSuffix(text, "）") {
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "（"), "）"))
	}
	text = strings.NewReplacer("（", "", "）", "", "\r", "", "\n", " ").Replace(text)
	return strings.TrimSpace(text)
}

func canonicalReplyText(parts []replyPart) string {
	var builder strings.Builder
	previous := ""
	for _, part := range parts {
		switch part.Type {
		case replyPartSpeech:
			if previous == replyPartSpeech {
				builder.WriteString("\n")
			}
			builder.WriteString(part.Text)
		case replyPartAction:
			builder.WriteString("（" + part.Text + "）")
		case replyPartThought:
			builder.WriteString("（" + replyThoughtMarker + part.Text + "）")
		}
		previous = part.Type
	}
	return builder.String()
}

// replyArgumentText returns the visible text of a reply ToolCall whether it
// carries structured parts or a plain text field.
func replyArgumentText(args map[string]any) string {
	if text := strings.TrimSpace(stringValue(args["text"])); text != "" {
		return canonicalReplyLines(text)
	}
	raw := arrayValue(args["parts"])
	if len(raw) == 0 {
		return ""
	}
	parts, err := normalizeReplyParts(raw)
	if err != nil {
		return ""
	}
	return canonicalReplyText(parts)
}

// adoptReplyParts gives a reply ToolCall its canonical text. A call that sent
// plain text in place of parts is split so the reply is kept, not rejected.
func adoptReplyParts(args map[string]any) (map[string]any, error) {
	raw := arrayValue(args["parts"])
	if len(raw) == 0 {
		text := strings.TrimSpace(stringValue(args["text"]))
		if text == "" {
			return args, errors.New("reply parts are required")
		}
		for _, part := range parseReplyText(text) {
			raw = append(raw, map[string]any{"type": part.Type, "text": part.Text})
		}
	}
	parts, err := normalizeReplyParts(raw)
	if err != nil {
		return args, err
	}
	encoded := make([]any, 0, len(parts))
	for _, part := range parts {
		encoded = append(encoded, map[string]any{"type": part.Type, "text": part.Text})
	}
	args["parts"] = encoded
	canonical := canonicalReplyText(parts)
	// Keep explicit line breaks around narration when adopting labelled plain
	// text, including on the second normalization during tool preparation.
	original := strings.TrimSpace(stringValue(args["text"]))
	if original == "" && len(raw) == 1 {
		part := mapValue(raw[0])
		if part["type"] == replyPartSpeech {
			original = stringValue(part["text"])
		}
	}
	formatted := canonicalReplyLines(original)
	if (formatted != original || strings.Contains(formatted, "\n（")) && canonicalReplyText(parseReplyText(formatted)) == canonical {
		canonical = formatted
	}
	args["text"] = canonical
	return args, nil
}
