package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
)

const (
	CapabilityInvocationSchemaVersion = "fluctlight.capability-invocation.v2"
	conversationReplyCapabilityName   = "conversation.reply"
	maxToolNameLength                 = 128
	maxToolArgumentsBytes             = 64 << 10
)

var toolNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ProviderCompletion is the normalized provider result used by the
// application boundary. Visible text, structured sidecar data, and native
// tool calls share one result instead of being inferred from prose later.
type ProviderCompletion struct {
	Text               string
	Structured         map[string]any
	ToolCalls          []CapabilityInvocation
	DoneSeen           bool
	StructuredFallback bool
	FinishReason       string
	Usage              map[string]any
}

type CapabilityRegistry struct {
	capabilities map[string]Capability
	definitions  map[string]CapabilityDefinition
}

func NewCapabilityRegistry(entries ...Capability) (*CapabilityRegistry, error) {
	registry := &CapabilityRegistry{capabilities: make(map[string]Capability, len(entries)), definitions: make(map[string]CapabilityDefinition, len(entries))}
	for _, entry := range entries {
		if err := registry.Register(entry); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func NewCapabilityRegistryChecked(entries ...Capability) (*CapabilityRegistry, error) {
	return NewCapabilityRegistry(entries...)
}

// Register adds one canonical Capability. Duplicate names are rejected before
// the definition is made visible to a Provider catalog.
func (registry *CapabilityRegistry) Register(entry Capability) error {
	if registry == nil || entry == nil {
		return errors.New("capability_required")
	}
	value := reflect.ValueOf(entry)
	if (value.Kind() == reflect.Ptr || value.Kind() == reflect.Interface || value.Kind() == reflect.Map || value.Kind() == reflect.Func || value.Kind() == reflect.Slice) && value.IsNil() {
		return errors.New("capability_required")
	}
	if registry.capabilities == nil {
		registry.capabilities = make(map[string]Capability)
	}
	if registry.definitions == nil {
		registry.definitions = make(map[string]CapabilityDefinition)
	}
	definition := entry.Definition()
	if err := definition.Validate(); err != nil {
		return fmt.Errorf("capability_definition_invalid: %w", err)
	}
	declared := entry.RequiredContext()
	if !sameContextSlots(declared, definition.RequiredContext) {
		return fmt.Errorf("capability_definition_context_mismatch: %s", definition.Name)
	}
	if _, exists := registry.capabilities[definition.Name]; exists {
		return fmt.Errorf("capability %q already registered", definition.Name)
	}
	registry.capabilities[definition.Name] = entry
	registry.definitions[definition.Name] = definition
	return nil
}

func sameContextSlots(left, right []ContextSlot) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[ContextSlot]int, len(left))
	for _, slot := range left {
		seen[slot]++
	}
	for _, slot := range right {
		if seen[slot] == 0 {
			return false
		}
		seen[slot]--
	}
	for _, count := range seen {
		if count != 0 {
			return false
		}
	}
	return true
}

func (registry *CapabilityRegistry) Definitions() []CapabilityDefinition {
	if registry == nil {
		return nil
	}
	result := make([]CapabilityDefinition, 0, len(registry.definitions))
	for _, definition := range registry.definitions {
		result = append(result, definition)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (registry *CapabilityRegistry) Lookup(name string) (Capability, bool) {
	if registry == nil {
		return nil, false
	}
	capability, ok := registry.capabilities[name]
	return capability, ok
}

func (registry *CapabilityRegistry) LookupCapability(name string) (Capability, bool) {
	return registry.Lookup(name)
}

func (registry *CapabilityRegistry) RequiredContext(name string) []ContextSlot {
	definition, ok := registry.Definition(name)
	if !ok {
		return nil
	}
	return append([]ContextSlot(nil), definition.RequiredContext...)
}

func (registry *CapabilityRegistry) Definition(name string) (CapabilityDefinition, bool) {
	if registry == nil {
		return CapabilityDefinition{}, false
	}
	definition, ok := registry.definitions[name]
	return definition, ok
}

func (registry *CapabilityRegistry) Catalog(surface CapabilitySurface) []CapabilityDefinition {
	definitions := make([]CapabilityDefinition, 0)
	for _, definition := range registry.Definitions() {
		// Internal policy/maintenance capabilities remain executable through the
		// registry, but are never provider-facing model tools. Their definitions
		// still carry a surface so deterministic Core policy calls can be audited
		// against the same capability contract without widening a model catalog.
		if !definition.InternalOnly && definition.SupportsSurface(surface) {
			definitions = append(definitions, definition)
		}
	}
	return definitions
}

// RenderCapabilityTools is the single provider renderer. It intentionally
// receives definitions, never executors or domain services.
func RenderCapabilityTools(definitions []CapabilityDefinition) []map[string]any {
	return capability.RenderCapabilityTools(definitions)
}

// CapabilityToolSchemaStats reports the provider-visible serialized size. The
// current Provider envelope does not expose tokenizer usage, so callers should
// report bytes/chars rather than inventing token counts.
func CapabilityToolSchemaStats(definitions []CapabilityDefinition) (bytes int, chars int) {
	data, err := json.Marshal(RenderCapabilityTools(definitions))
	if err != nil {
		return 0, 0
	}
	return len(data), len([]rune(string(data)))
}

func conversationReplyCapabilityDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name: conversationReplyCapabilityName, Version: "v1", Type: CapabilityTypeAction,
		Description:     "Send a real private message to contact the recipient; never internal diagnostics, silence or no_op. WakeUp silence uses final action_type=no_op/response_intent. Autonomous topic_key/purpose describe actual communication. Side-effect tools such as memory_event and actor.fact.record must already have run; do not send this in the same batch and promise to record later. A committed reply ends the turn.",
		Surfaces:        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceAutonomy, CapabilitySurfaceNativeCognition},
		FailurePolicy:   FailurePolicyRequiredForVisibleClaim,
		RequiredContext: []ContextSlot{SlotCurrentLife},
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required":   []any{"text"},
			"properties": map[string]any{"text": map[string]any{"type": "string", "minLength": 1, "maxLength": 32000, "description": "Actual natural message delivered to the recipient; never no_op, noop, no-op or an internal cycle diagnostic."}, "topic_key": map[string]any{"type": "string", "minLength": 1, "maxLength": 128}, "purpose": map[string]any{"type": "string", "minLength": 1, "maxLength": 256, "description": "Contact purpose, not silence reason; silence belongs in WakeUp final response_intent."}},
		},
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"text", "target_kind", "target_ref"},
			"properties": map[string]any{
				"text":            map[string]any{"type": "string", "minLength": 1, "maxLength": 32000},
				"target_kind":     map[string]any{"type": "string", "enum": []any{"conversation_message"}},
				"target_ref":      map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"replayed":        map[string]any{"type": "boolean"},
				"delivery_status": map[string]any{"type": "string", "enum": []any{"duplicate_suppressed"}},
			},
		},
		TargetKinds: []string{"conversation_message"}, OutputRole: "conversation_message", SideEffectClass: "external_async", SuccessBoundary: "visible_output_committed", ConcurrencyClass: "exclusive", SupportsCancel: false, SupportsRetry: true,
		ModelResultOmitFields: []string{"text", "target_ref", "replayed"},
	}
}

func momentPublishCapabilityDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name: "moment.publish", Version: "v1", Type: CapabilityTypeAction,
		Description:   "Publish the final text of one Fluctlight Moment to the shared feed.",
		Surfaces:      []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceAutonomy, CapabilitySurfaceNativeCognition},
		FailurePolicy: FailurePolicyRequiredForVisibleClaim,
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"text", "target_kind", "target_ref"},
			"properties": map[string]any{
				"text":        map[string]any{"type": "string", "minLength": 1, "maxLength": 32000},
				"target_kind": map[string]any{"type": "string", "enum": []any{"moment"}},
				"target_ref":  map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"replayed":    map[string]any{"type": "boolean"},
			},
		},
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required":   []any{"text"},
			"properties": map[string]any{"text": map[string]any{"type": "string", "minLength": 1, "maxLength": 32000}},
		},
		TargetKinds: []string{"moment"}, OutputRole: "moment", SideEffectClass: "external_async", SuccessBoundary: "visible_output_committed", ConcurrencyClass: "exclusive", SupportsCancel: false, SupportsRetry: true,
		ModelResultOmitFields: []string{"text", "target_ref", "replayed"},
	}
}

func imageCapabilityDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name:                            "media.image.generate",
		Version:                         "v1",
		Type:                            CapabilityTypeAction,
		Description:                     "Generate one image from the requested subject. Task ownership does not mean self is visible. Declare media_plan when subjects and capture are known; preserve explicit requirements. With no supplied reference image, omit reference_asset or set it to null; it is an object when present, never an array or text.",
		Surfaces:                        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceAutonomy, CapabilitySurfaceNativeCognition},
		FailurePolicy:                   FailurePolicyRequiredForVisibleClaim,
		InputSchema:                     imageCapabilityInputSchema(),
		ModelPreserveOptionalRootFields: true,
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"media_intent_id", "target_kind", "target_ref"},
			"properties": map[string]any{
				"media_intent_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"task_id":         map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"status":          map[string]any{"type": "string", "enum": []any{"pending", "running", "completed", "failed"}},
				"target_kind":     map[string]any{"type": "string", "enum": []any{"conversation", "conversation_message", "moment", "wake_up", "owner_media_request"}},
				"target_ref":      map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"replayed":        map[string]any{"type": "boolean"},
			},
		},
		TargetKinds:           []string{"conversation", "conversation_message", "moment", "wake_up", "owner_media_request"},
		OutputRole:            "media",
		SideEffectClass:       "external_async",
		SuccessBoundary:       "durable_media_intent_created",
		CompletionBoundary:    "final_media_asset_ready",
		OutcomeReferenceField: "media_intent_id",
		ConcurrencyClass:      "exclusive",
		SupportsCancel:        true,
		SupportsRetry:         true,
		RequiresPreflight:     true,
		RequiredContext:       nil, // Media preparation reads only plan-approved slots.
		ModelResultOmitFields: []string{"media_intent_id", "task_id", "target_ref", "replayed"},
	}
}

// chatToolDefinition is what the chat model sees for a few first-round tools.
// First-round tools are resent with every model call of every turn, so their
// chat versions drop guidance meant for WakeUp/autonomy and, for the image
// tool, the ~3KB of planning fields: chat keeps the request, capture style and
// moment attachment (aspect ratio uses its default), and the media pipeline completes the rest of the plan
// (explicitMediaPlan accepts a partial plan). Arguments are still validated
// against the full schema, of which these are subsets. Other surfaces keep the
// full definitions.
func chatToolDefinition(full CapabilityDefinition) CapabilityDefinition {
	switch full.Name {
	case "media.image.generate":
		full.Description = "Send any image (selfie, your place or outfit, your drawing, a screenshot). It arrives after this call; don't claim it was sent."
		full.InputSchema = map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"intent", "capture"},
			"properties": map[string]any{
				"intent":          map[string]any{"type": "string", "minLength": 1, "maxLength": 4000, "description": "Who, where, outfit, action, muscle-action expression (no emotion labels)."},
				"delivery_target": map[string]any{"type": "string", "enum": []any{"current_moment"}, "description": "Only for a Moment posted this turn."},
				"capture": map[string]any{
					"type": "object", "additionalProperties": false, "required": []any{"in_frame"},
					"properties": map[string]any{
						"in_frame": map[string]any{"type": "string", "enum": []any{"me", "me_with_others", "others", "nobody"}},
						"mode":     map[string]any{"type": "string", "enum": []any{"selfie", "mirror_selfie", "external_capture", "first_person", "self_timer"}},
						"framing":  map[string]any{"type": "string", "maxLength": 256, "description": "closeup, upper_body, full_body or scene."},
					},
				},
			},
		}
	case conversationReplyCapabilityName:
		// purpose/topic_key describe WakeUp and autonomous contact, not chat.
		full.Description = "Send your chat message; this ends the turn. Run needed side-effect tools first, never promise them for later."
		if _, structured := mapValue(full.InputSchema["properties"])["parts"]; structured {
			// The direct reply is validated against parts and decision; the
			// wire must offer the same shape the prompt asks for. Only
			// response_intent is offered here; Core fills a missing decision.
			full.InputSchema = map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"parts"},
				"properties": map[string]any{
					"parts":    replyPartsSchema(),
					"decision": objectSchema(map[string]any{"response_intent": map[string]any{"type": "string", "description": "One short sentence on what this reply is for."}}, []string{"response_intent"}, false),
				},
			}
			break
		}
		full.InputSchema = map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"text"},
			"properties": map[string]any{"text": map[string]any{"type": "string", "minLength": 1, "maxLength": 32000, "description": "The message itself."}},
		}
	case capabilityCatalogName:
		full.Description = "Call {\"names\":[]} once for all authorized tools and their parameters. All are callable in the next step."
	case scheduleActivityCapabilityName:
		// stage_id/commitment_id carry Goal Planner stage execution, not chat.
		full.InputSchema = cloneMap(full.InputSchema)
		properties := cloneMap(mapValue(full.InputSchema["properties"]))
		delete(properties, "stage_id")
		delete(properties, "commitment_id")
		full.InputSchema["properties"] = properties
		full.Description = "Go shopping/haircut/dye now (start_now=true) or later (preferred_start_at); it goes on your schedule. Clothes: action_plan {kind:\"virtual_shopping\", items:[{category, slot, description}]} free text, no catalogue needed; bought items enter your wardrobe."
	case "memory_event":
		full.Description = "Keep what's worth remembering: what they told you, a fact about you; or fix a memory. Not promises, small talk or a retelling. Revise via a context/recall ref."
	case wardrobeInspectCapabilityName:
		full.Description = "See your wardrobe: inventory, outfits or what you wear (detail needs item_id, outfit_detail outfit_id). catalogue: optional shop listings."
	}
	return full
}

func imageCapabilityInputSchema() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []any{"intent"},
		"properties": map[string]any{
			"intent":            map[string]any{"type": "string", "minLength": 1, "maxLength": 4000, "description": "Describe the requested image and capture. intent is the only required field; for a new selfie without supplied reference images, omit reference_asset."},
			"delivery_target":   map[string]any{"type": "string", "enum": []any{"current_moment"}, "description": "Attach to the Moment published by an earlier completed moment.publish call in this same task. Omit to use the existing request target. Never use for an unconfirmed or earlier unrelated Moment."},
			"aspect_ratio":      map[string]any{"type": "string", "enum": []any{"1:1", "3:2", "2:3", "16:9", "9:16"}, "description": "Choose the image aspect ratio to suit the requested composition; preserve an explicitly requested ratio. Omit for the portrait default."},
			"resolution":        map[string]any{"type": "string", "enum": []any{"512", "768", "1024", "1280", "1536", "2048"}, "description": "Choose a supported resolution only when explicitly requested; otherwise omit to use 768."},
			"media_plan":        mediaCapturePlanSchema(),
			"visible_subjects":  mediaVisibleSubjectsSchema(),
			"referent_bindings": objectSchema(map[string]any{"first_person": enumStringSchema("task_actor", "actor_user", "unknown")}, []string{"first_person"}, false),
			"human_count":       map[string]any{"type": "integer", "minimum": 0, "maximum": 8, "description": "Explicit in-frame human count, including partial bodies; omit when unspecified."},
			"reference_asset":   objectSchema(map[string]any{"asset_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 128}, "purpose": enumStringSchema("scene", "animal", "object", "subject"), "subject_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 128}}, []string{"asset_id", "purpose"}, false),
			"capture": map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"in_frame":          map[string]any{"type": "string", "enum": []any{"me", "me_with_others", "others", "nobody"}, "description": "Who is visible: me (the task actor), me_with_others, others only, or nobody (scene/object/animal). Declaring it skips subject parsing."},
					"mode":              map[string]any{"type": "string", "enum": []any{"selfie", "mirror_selfie", "external_capture", "operator_pov", "first_person", "self_timer"}},
					"framing":           map[string]any{"type": "string", "maxLength": 256, "description": "Explicit requested framing. Prefer closeup, upper_body, full_body, body_detail or scene; preserve its meaning during normalization."},
					"angle":             map[string]any{"type": "string", "maxLength": 256},
					"camera":            map[string]any{"type": "string", "enum": []any{"front", "rear", "external"}},
					"mirror":            map[string]any{"type": "boolean"},
					"device_visibility": map[string]any{"type": "string", "enum": []any{"visible", "hidden"}},
				},
			},
		},
	}
}

func visualIdentityInitializeCapabilityDefinition() CapabilityDefinition {
	return CapabilityDefinition{
		Name:            "visual_identity.initialize",
		Version:         "v1",
		Type:            CapabilityTypeInternal,
		Description:     "Initialize the Fluctlight's durable Visual Identity workflow during a WakeUp cycle.",
		Surfaces:        []CapabilitySurface{CapabilitySurfaceWakeUp, CapabilitySurfaceNativeCognition},
		FailurePolicy:   FailurePolicyOptionalInternal,
		RequiredContext: []ContextSlot{SlotCorePersona, SlotVisualIdentity},
		InputSchema:     map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		OutputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"session_id", "status"},
			"properties": map[string]any{
				"session_id": map[string]any{"type": "string"},
				"status":     map[string]any{"type": "string"},
			},
		},
		SideEffectClass: "native_projection", SuccessBoundary: "durable_workflow_intent_created", CompletionBoundary: "visual_identity_ready", OutcomeReferenceField: "session_id", ConcurrencyClass: "exclusive", SupportsCancel: false, SupportsRetry: true, RequiresPreflight: false,
		ModelResultOmitFields: []string{"session_id"},
	}
}

// NormalizeProviderToolCalls accepts both OpenAI-compatible native entries and
// the canonical JSON sidecar shape. Native entries use id/name (or the nested
// function object); canonical entries use call_id/capability_name. It
// intentionally rejects prose, missing identifiers, non-object arguments, and
// oversized values at one boundary.
func NormalizeProviderToolCalls(value any, sourceFactID, providerRequestID string) ([]CapabilityInvocation, error) {
	return normalizeProviderToolCalls(value, sourceFactID, providerRequestID)
}

// normalizeProviderToolCallsIndependently keeps valid native calls when one
// sibling entry is malformed. The strict public normalizer remains fail-closed
// for callers that validate a single envelope; the Provider adapter uses this
// event-channel variant so one bad model entry cannot erase unrelated valid
// calls from the same response.
func normalizeProviderToolCallsIndependently(value any, sourceFactID, providerRequestID string) ([]CapabilityInvocation, error) {
	rawCalls := toolCallArrayValue(value)
	if len(rawCalls) == 0 {
		return []CapabilityInvocation{}, nil
	}
	result := make([]CapabilityInvocation, 0, len(rawCalls))
	var firstErr error
	for index, raw := range rawCalls {
		object := mapValue(raw)
		if len(object) == 0 {
			if firstErr == nil {
				firstErr = newProviderToolCallNormalizationError(index, "item_not_object", fmt.Errorf("tool call %d must be an object", index))
			}
			continue
		}
		calls, err := normalizeProviderToolCalls([]any{object}, sourceFactID, providerRequestID)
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

func normalizeProviderToolCalls(value any, sourceFactID, providerRequestID string) ([]CapabilityInvocation, error) {
	rawCalls := toolCallArrayValue(value)
	if len(rawCalls) == 0 {
		return []CapabilityInvocation{}, nil
	}
	result := make([]CapabilityInvocation, 0, len(rawCalls))
	seen := make(map[string]struct{}, len(rawCalls))
	for index, raw := range rawCalls {
		object := mapValue(raw)
		if len(object) == 0 {
			return nil, newProviderToolCallNormalizationError(index, "item_not_object", fmt.Errorf("tool call %d must be an object", index))
		}
		if kind := stringValue(object["type"]); kind != "" && kind != "function" {
			return nil, newProviderToolCallNormalizationError(index, "unsupported_type", fmt.Errorf("tool call %d type is unsupported", index))
		}
		id := stringValue(object["id"])
		canonicalID := stringValue(object["call_id"])
		if id != "" && canonicalID != "" && id != canonicalID {
			return nil, newProviderToolCallNormalizationError(index, "id_conflict", fmt.Errorf("tool call %d id fields disagree", index))
		}
		if id == "" {
			id = canonicalID
		}
		name := stringValue(object["name"])
		canonicalName := stringValue(object["capability_name"])
		if name != "" && canonicalName != "" && name != canonicalName {
			return nil, newProviderToolCallNormalizationError(index, "name_conflict", fmt.Errorf("tool call %d name fields disagree", index))
		}
		if name == "" {
			name = canonicalName
		}
		arguments := object["arguments"]
		if function := mapValue(object["function"]); len(function) > 0 {
			if name == "" {
				name = stringValue(function["name"])
			}
			if arguments == nil {
				arguments = function["arguments"]
			}
		}
		if name == "" || len(name) > maxToolNameLength || !toolNamePattern.MatchString(name) {
			return nil, newProviderToolCallNormalizationError(index, "name_invalid", fmt.Errorf("tool call %d name is invalid", index))
		}
		name = capability.CanonicalCapabilityName(name)
		var rawArguments []byte
		if id == "" {
			return nil, newProviderToolCallNormalizationError(index, "id_required", fmt.Errorf("tool call %d id is required", index))
		}
		if _, exists := seen[id]; exists {
			return nil, newProviderToolCallNormalizationError(index, "duplicate_id", fmt.Errorf("tool call id %q is duplicated", id))
		}
		seen[id] = struct{}{}
		if rawArguments == nil {
			var err error
			rawArguments, err = normalizeToolArguments(arguments)
			if err != nil {
				reason := "arguments_invalid"
				var argumentsErr *providerToolArgumentsNormalizationError
				if errors.As(err, &argumentsErr) {
					reason = argumentsErr.Reason
				}
				return nil, newProviderToolCallNormalizationError(index, reason, fmt.Errorf("tool call %q arguments invalid: %w", id, err))
			}
		}
		result = append(result, CapabilityInvocation{
			CallID: id, CapabilityName: name, SchemaVersion: CapabilityInvocationSchemaVersion,
			Arguments:         rawArguments,
			SourceFactID:      strings.TrimSpace(sourceFactID),
			ProviderRequestID: strings.TrimSpace(providerRequestID),
			Sequence:          index,
			Metadata:          InvocationMetadata{Source: "model_tool"},
		})
	}
	return result, nil
}

// providerToolCallNormalizationError preserves the stable reason and item
// index needed by bounded Provider diagnostics while retaining the existing
// human-readable error for callers. The diagnostic projection deliberately
// excludes its model-controlled cause details.
type providerToolCallNormalizationError struct {
	Index  int
	Reason string
	Cause  error
}

func newProviderToolCallNormalizationError(index int, reason string, cause error) error {
	return &providerToolCallNormalizationError{Index: index, Reason: reason, Cause: cause}
}

// providerToolCallNormalizationReason preserves the specific reason from a
// single-item normalization error when an independent sibling pass wraps it.
// Diagnostics should say arguments_not_object/id_required/etc., not merely
// item_invalid, while the outer index remains the original sibling index.
func providerToolCallNormalizationReasonFromError(err error) string {
	var normalizationErr *providerToolCallNormalizationError
	if errors.As(err, &normalizationErr) && normalizationErr != nil && strings.TrimSpace(normalizationErr.Reason) != "" {
		return normalizationErr.Reason
	}
	return "item_invalid"
}

func (e *providerToolCallNormalizationError) Error() string {
	if e == nil || e.Cause == nil {
		return "provider tool call normalization failed"
	}
	return e.Cause.Error()
}

func (e *providerToolCallNormalizationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

type providerToolArgumentsNormalizationError struct {
	Reason string
}

func (e *providerToolArgumentsNormalizationError) Error() string {
	if e == nil {
		return "arguments must be bounded valid JSON"
	}
	switch e.Reason {
	case "arguments_required":
		return "arguments are required"
	case "arguments_not_object":
		return "arguments must be a JSON object"
	default:
		return "arguments must be bounded valid JSON"
	}
}

func providerToolArgumentsError(reason string) error {
	return &providerToolArgumentsNormalizationError{Reason: reason}
}

func toolCallArrayValue(value any) []any {
	if object, ok := value.(map[string]any); ok {
		return []any{object}
	}
	return arrayValue(value)
}

func normalizeToolArguments(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, providerToolArgumentsError("arguments_required")
	}
	var data []byte
	if text, ok := value.(string); ok {
		data = []byte(strings.TrimSpace(text))
	} else {
		data = jsonBytes(value)
	}
	if len(data) == 0 {
		return nil, providerToolArgumentsError("arguments_empty")
	}
	if len(data) > maxToolArgumentsBytes {
		slog.Warn("tool.arguments.capacity_warning", "argument_bytes", len(data), "advisory_bytes", maxToolArgumentsBytes)
	}
	if !json.Valid(data) {
		return nil, providerToolArgumentsError("arguments_invalid_json")
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, providerToolArgumentsError("arguments_not_object")
	}
	var object map[string]any
	if err := json.Unmarshal(trimmed, &object); err != nil || object == nil {
		return nil, providerToolArgumentsError("arguments_not_object")
	}
	prepared, err := json.Marshal(omitModelNulls(object))
	if err != nil {
		return nil, providerToolArgumentsError("arguments_invalid_json")
	}
	return json.RawMessage(prepared), nil
}

// providerToolCallNormalizationDiagnostic exposes only bounded shape metadata
// for a failed normalization. It is safe to persist in a diagnostic model run:
// no ID/name values, argument values, user text, or provider response bodies are
// copied into the result.
func providerToolCallNormalizationDiagnostic(value any, source string, err error) map[string]any {
	source = strings.TrimSpace(source)
	if source != "native" && source != "structured" {
		source = "unknown"
	}
	rawCalls := toolCallArrayValue(value)
	result := map[string]any{
		"source":               source,
		"value_shape":          providerToolCallValueShape(value),
		"call_count":           len(rawCalls),
		"failed_item_index":    -1,
		"normalization_reason": "normalization_failed",
	}
	var normalizationErr *providerToolCallNormalizationError
	if !errors.As(err, &normalizationErr) || normalizationErr == nil {
		return result
	}
	result["failed_item_index"] = normalizationErr.Index
	if normalizationErr.Reason != "" {
		result["normalization_reason"] = normalizationErr.Reason
	}
	if normalizationErr.Index < 0 || normalizationErr.Index >= len(rawCalls) {
		return result
	}
	return addProviderToolCallItemDiagnostic(result, rawCalls[normalizationErr.Index])
}

func addProviderToolCallItemDiagnostic(result map[string]any, raw any) map[string]any {
	if result == nil {
		result = map[string]any{}
	}
	object, objectOK := raw.(map[string]any)
	if !objectOK {
		result["item_shape"] = providerToolCallValueShape(raw)
		result["id_present"] = false
		result["id_type"] = providerToolCallValueShape(nil)
		result["type_value"] = ""
		result["name_present"] = false
		result["name_length"] = 0
		result["name_valid"] = false
		result["arguments_present"] = false
		result["arguments_shape"] = providerToolCallValueShape(nil)
		result["arguments_length"] = 0
		return result
	}
	result["item_shape"] = "object"
	idValue, idPresent := object["id"]
	if (!idPresent || idValue == nil) && object["call_id"] != nil {
		idValue, idPresent = object["call_id"], true
	}
	result["id_present"] = idPresent && idValue != nil
	result["id_type"] = providerToolCallValueShape(idValue)
	if typeValue, present := object["type"]; present {
		result["type_value"] = boundedProviderToolCallDiagnosticToken(typeValue)
	} else {
		result["type_value"] = ""
	}

	nameValue, namePresent := object["name"]
	if (!namePresent || nameValue == nil) && object["capability_name"] != nil {
		nameValue, namePresent = object["capability_name"], true
	}
	name := stringValue(nameValue)
	namePresentEffective := namePresent && nameValue != nil
	functionValue, functionPresent := object["function"]
	functionObject, functionOK := functionValue.(map[string]any)
	if functionPresent {
		result["function_shape"] = providerToolCallValueShape(functionValue)
	}
	if name == "" && functionOK {
		if functionName, present := functionObject["name"]; present {
			nameValue = functionName
			name = stringValue(functionName)
			namePresentEffective = present && functionName != nil
		}
	}
	result["name_present"] = namePresentEffective
	result["name_length"] = len([]byte(name))
	result["name_valid"] = name != "" && len([]byte(name)) <= maxToolNameLength && toolNamePattern.MatchString(name)

	argumentsValue, argumentsPresent := object["arguments"]
	if argumentsValue == nil && functionOK {
		argumentsValue, argumentsPresent = functionObject["arguments"]
	}
	result["arguments_present"] = argumentsPresent && argumentsValue != nil
	result["arguments_shape"] = providerToolCallValueShape(argumentsValue)
	result["arguments_length"] = providerToolCallValueLength(argumentsValue)
	return result
}

func providerToolCallValueShape(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
		return "number"
	case map[string]any:
		return "object"
	case []any, []map[string]any, []string:
		return "array"
	default:
		return "unsupported"
	}
}

func providerToolCallValueLength(value any) int {
	switch typed := value.(type) {
	case string:
		return len([]byte(strings.TrimSpace(typed)))
	case nil:
		return 0
	default:
		return len(jsonBytes(value))
	}
}

func boundedProviderToolCallDiagnosticToken(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if len([]rune(text)) > 64 {
		return "bounded"
	}
	for _, character := range text {
		if (character < 'A' || character > 'Z') && (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' && character != '.' && character != '-' {
			return "invalid"
		}
	}
	return text
}

func capabilityDefinitionMap(definitions []CapabilityDefinition) map[string]CapabilityDefinition {
	result := make(map[string]CapabilityDefinition, len(definitions))
	for _, definition := range definitions {
		result[definition.Name] = definition
	}
	return result
}
