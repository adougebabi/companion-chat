package core

import (
	"context"
	"encoding/json"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
	"log/slog"
	"strings"
)

// handledCapabilityResult reports a processed call without asserting an effect.
// Only use before mutations or after a transaction has rolled back. Real effects
// (including committed failed actions) must retain their original receipts.
func handledCapabilityResult(inv CapabilityInvocation, code, disposition string, output map[string]any) CapabilityResult {
	payload := cloneMap(output)
	if payload == nil {
		payload = map[string]any{}
	}
	payload["handled"] = true
	payload["effect_applied"] = false
	payload["mutation_committed"] = false
	payload["disposition"] = disposition
	payload["warning_code"] = code
	return CapabilityResult{CallID: inv.CallID, CapabilityName: inv.CapabilityName, Status: "handled", Output: payload, ProviderRequestID: inv.ProviderRequestID, CorrelationID: firstString(inv.Metadata.CorrelationID, "capability:"+inv.CallID)}
}

// This private key exists only inside Core's frozen preparation envelope.
// Model arguments cannot supply PreparedPayload or select this execution path.
const handledPreparationKey = "core_handled_no_effect"

func withHandledCapabilityPreparation(inv CapabilityInvocation, code, disposition string, output map[string]any) (CapabilityInvocation, error) {
	return capability.WithHandledPreparation(inv, code, disposition, output)
}

func preparedHandledCapabilityResult(inv CapabilityInvocation) (CapabilityResult, bool, error) {
	return capability.PreparedHandledResult(inv)
}

func normalizeNativeModelArguments(arguments json.RawMessage, definition CapabilityDefinition) (json.RawMessage, error) {
	if _, hasDecision := mapValue(definition.InputSchema["properties"])["decision"]; definition.Name == conversationReplyCapabilityName && hasDecision {
		// The chat model sees a text-only reply tool. A plain-text decision is
		// its response intent, not a reason to reject the message.
		// A missing one gets the neutral default the reply settlement already
		// tolerates (Prepare sanitizes decisions and never rejects the text).
		args := decodeObject(arguments)
		_, structured := mapValue(definition.InputSchema["properties"])["parts"]
		// A part that put its text under another key is repaired, not rejected.
		if structured && args != nil {
			raw := arrayValue(args["parts"])
			if encoded, isText := args["parts"].(string); isText {
				_ = json.Unmarshal([]byte(encoded), &raw)
			}
			if len(raw) > 0 {
				args["parts"] = repairReplyPartItems(raw)
				arguments = jsonBytes(args)
			}
		}
		// A plain-text reply is split into parts instead of being rejected.
		if structured && args != nil && args["parts"] == nil && strings.TrimSpace(stringValue(args["text"])) != "" {
			if adopted, err := adoptReplyParts(args); err == nil {
				delete(adopted, "text")
				args = adopted
				arguments = jsonBytes(args)
			}
		}
		if structured && args != nil && (args["text"] != nil || args["parts"] != nil) {
			if decision, isObject := args["decision"].(map[string]any); isObject {
				repaired, dropped := repairReplyDecision(decision, mapValue(mapValue(definition.InputSchema["properties"])["decision"]))
				args["decision"] = repaired
				arguments = jsonBytes(args)
				if len(dropped) > 0 {
					slog.Warn("reply.decision.repaired", "capability", definition.Name, "dropped_fields", dropped)
				}
			}
		}
		if args != nil && (args["text"] != nil || args["parts"] != nil) {
			switch decision := args["decision"].(type) {
			case string:
				args["decision"] = map[string]any{"response_intent": firstString(strings.TrimSpace(decision), "reply")}
				arguments = jsonBytes(args)
			case nil:
				args["decision"] = map[string]any{"response_intent": "reply"}
				arguments = jsonBytes(args)
			}
		}
	}
	normalized, err := capability.NormalizeModelArguments(arguments, definition.InputSchema)
	if err == nil && jsonString(decodeObject(arguments)) != string(normalized) {
		slog.Warn("tool.arguments.normalized", "capability", definition.Name, "original_bytes", len(arguments), "normalized_bytes", len(normalized))
	}
	return normalized, err
}

func normalizeCapabilityInvocation(ctx context.Context, inv CapabilityInvocation, definition CapabilityDefinition) (CapabilityInvocation, error) {
	return capability.NormalizeInvocation(ctx, inv, definition)
}

func withToolDefault(schema map[string]any, value any) map[string]any {
	schema["default"] = value
	return schema
}

func handledStaleReplyRecovery(result CapabilityResult) bool {
	out := mapValue(result.Output)
	return result.Status == "handled" && result.CapabilityName == conversationReplyCapabilityName && out["recovery_anchor"] == "stale_reply" && out["refresh_reply"] == true && out["effect_applied"] == false && out["mutation_committed"] == false
}

// repairReplyDecision keeps the reply when a model damages the optional
// decision object: keys are cleaned, a string field wrapped in an object is
// unwrapped, and any field that still does not fit its schema is dropped (the
// same rule Prepare applies to invalid decision metadata). response_intent
// falls back to "reply".
func repairReplyDecision(decision, schema map[string]any) (map[string]any, []string) {
	properties := mapValue(schema["properties"])
	if len(properties) == 0 {
		return decision, nil
	}
	repaired := map[string]any{}
	dropped := []string{}
	for key, value := range looseKeyObject(decision) {
		if value == nil {
			continue
		}
		property, known := properties[key]
		if !known {
			dropped = append(dropped, key)
			continue
		}
		propertySchema := mapValue(property)
		if nested, isObject := value.(map[string]any); isObject && schemaAcceptsString(propertySchema) {
			nested = looseKeyObject(nested)
			value = nil
			for _, candidate := range []string{key, "type", "value"} {
				if text := stringValue(nested[candidate]); text != "" {
					value = text
					break
				}
			}
		}
		if value == nil || capability.ValidateCapabilitySchemaValue(value, propertySchema) != nil {
			dropped = append(dropped, key)
			continue
		}
		repaired[key] = value
	}
	if stringValue(repaired["response_intent"]) == "" {
		repaired["response_intent"] = "reply"
	}
	return repaired, dropped
}

func schemaAcceptsString(schema map[string]any) bool {
	if schema["type"] == "string" {
		return true
	}
	for _, kind := range arrayValue(schema["type"]) {
		if kind == "string" {
			return true
		}
	}
	return false
}
