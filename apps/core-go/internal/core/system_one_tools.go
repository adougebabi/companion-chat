package core

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"

	"github.com/cloudwego/eino/components/model"
	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

const capabilityCatalogName = "capability.catalog"

type systemOneRunSelectionKey struct{}
type systemOneRunSelection struct {
	mu               sync.Mutex
	service          *decision.Service
	original         []CapabilityDefinition
	loaded           map[string]bool
	catalogTools     map[string]bool
	revoked          bool
	configKnown      bool
	selectionEnabled bool
	version          int64
	input            string
	scope            decision.Scope
	loadMu           sync.Mutex
	availability     map[string]toolDisclosureAvailability
	// mandatory lists the Agent's MandatoryTools: shown from the first round
	// without a directory call, like the public baseline.
	mandatory map[string]bool
	// preselected are second-tier tools chosen for this turn's content
	// (tool_preselect.go); they are offered from the first round too.
	preselected    map[string]bool
	preselectTrace map[string]any
}

// baselineTool reports a tool visible without catalog discovery for this run.
func (s *systemOneRunSelection) baselineTool(name string) bool {
	if publicBaselineTool(name) {
		return true
	}
	return s != nil && (s.mandatory[name] || s.preselected[name])
}

func systemOneSelection(ctx context.Context) *systemOneRunSelection {
	value, _ := ctx.Value(systemOneRunSelectionKey{}).(*systemOneRunSelection)
	return value
}

// capabilityCatalogCapability exposes the complete authorized installation on
// demand. Its own small schema is always visible on SystemOne-selected Agents; the
// remaining business schemas are disclosed together on the first catalog query.
type capabilityCatalogCapability struct {
	catalog func(CapabilitySurface) []CapabilityDefinition
	lookup  func(string) (CapabilityDefinition, bool)
}

// A surface- or run-scoped catalog is not an installation inventory. Only an
// authoritative registry lookup can distinguish a missing tool from one this
// Agent cannot use. Never disclose its schema through the denied result.
func unavailableCapability(ctx context.Context, name string, fallback func(string) (CapabilityDefinition, bool)) toolDisclosureAvailability {
	if registry, ok := scopedCapabilityRegistry(ctx); ok {
		if _, installed := registry.Definition(name); installed {
			return toolDisclosureAvailability{Name: name, Status: "denied", ErrorCode: "capability_not_authorized"}
		}
	}
	if fallback == nil {
		return toolDisclosureAvailability{Name: name, Status: "unknown", ErrorCode: "capability_installation_unknown"}
	}
	if _, installed := fallback(name); installed {
		return toolDisclosureAvailability{Name: name, Status: "denied", ErrorCode: "capability_not_authorized"}
	}
	return toolDisclosureAvailability{Name: name, Status: "unavailable", ErrorCode: "capability_not_installed"}
}

// Standalone discovery may describe explicitly named utility Tools that are
// actually in its current registry, although ordinary listings omit them.
func includeNamedStandaloneUtilities(ctx context.Context, definitions []CapabilityDefinition, own CapabilityDefinition, names []string, surface CapabilitySurface, fallback func(string) (CapabilityDefinition, bool)) []CapabilityDefinition {
	if systemOneSelection(ctx) != nil {
		return definitions
	}
	lookup := fallback
	if registry, ok := scopedCapabilityRegistry(ctx); ok {
		lookup = registry.Definition
	}
	for _, name := range []string{capabilityCatalogName} {
		if !requestedToolName(names, name) {
			continue
		}
		definition, found := CapabilityDefinition{}, false
		if name == own.Name {
			definition, found = own, true
		} else if lookup != nil {
			definition, found = lookup(name)
		}
		if !found || definition.InternalOnly || !definition.SupportsSurface(surface) {
			continue
		}
		present := false
		for _, existing := range definitions {
			present = present || existing.Name == name
		}
		if !present {
			definitions = append(append([]CapabilityDefinition(nil), definitions...), definition)
		}
	}
	return definitions
}

func capabilityUtilitySurfaces() []CapabilitySurface {
	return []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceAutonomy, CapabilitySurfaceNativeCognition}
}

func (c capabilityCatalogCapability) Definition() CapabilityDefinition {
	return CapabilityDefinition{Name: capabilityCatalogName, Version: "v1", Type: CapabilityTypeQuery, Description: "Return every tool authorized for this run with its parameters, and make them available in the next native request. Call once with {\"names\":[]}. Discovery executes no action. Disabled or unauthorized tools cannot be loaded.", InputSchema: objectSchema(map[string]any{"names": map[string]any{"type": "array", "uniqueItems": true, "items": stringSchema()}}, nil, false), OutputSchema: openObjectSchema(), Surfaces: capabilityUtilitySurfaces(), SupportsCancel: true, FailurePolicy: FailurePolicyOptionalInternal, SideEffectClass: "read_only", ConcurrencyClass: "parallel", SuccessBoundary: "catalog_read"}
}
func (c capabilityCatalogCapability) RequiredContext() []ContextSlot { return nil }
func (c capabilityCatalogCapability) Execute(ctx context.Context, inv CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	if err := ctx.Err(); err != nil {
		return CapabilityResult{}, err
	}
	if c.catalog == nil {
		return CapabilityResult{}, errors.New("capability_catalog_unavailable")
	}
	catalog := c.catalog
	if registry, ok := scopedCapabilityRegistry(ctx); ok {
		catalog = registry.Catalog
	}
	definitions := nativeDefinitionsForContext(ctx, authorizedDiscoveryDefinitions(ctx, inv.Metadata.Surface, catalog))
	var args struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(inv.Arguments, &args); err != nil && len(inv.Arguments) > 0 {
		return CapabilityResult{}, err
	}
	definitions = includeNamedStandaloneUtilities(ctx, definitions, c.Definition(), args.Names, inv.Metadata.Surface, c.lookup)
	selection := systemOneSelection(ctx)
	available := make(map[string]bool, len(definitions))
	items := make([]map[string]any, 0, len(definitions))
	var disclosed []string
	registry, scoped := scopedCapabilityRegistry(ctx)
	for _, definition := range definitions {
		if scoped {
			if _, installed := registry.Definition(definition.Name); !installed {
				continue
			}
		}
		if definition.InternalOnly || (inv.Metadata.Surface != "" && len(definition.Surfaces) > 0 && !definition.SupportsSurface(inv.Metadata.Surface)) {
			continue
		}
		enabled := domainCapabilityEnabled(ctx, definition.Name)
		available[definition.Name] = enabled
		item := map[string]any{"name": definition.Name, "purpose": capabilityDirectoryPurpose(definition)}
		if enabled {
			parameters := definition.InputSchema
			if parameters == nil {
				parameters = objectSchema(nil, nil, false)
			}
			item["parameters"] = parameters
			disclosed = append(disclosed, definition.Name)
		} else {
			item["status"] = "disabled"
		}
		items = append(items, item)
	}
	requested := sortedUniqueStrings(args.Names)
	unavailable := []toolDisclosureAvailability{}
	for _, name := range requested {
		enabled, installed := available[name]
		switch {
		case !installed:
			unavailable = append(unavailable, unavailableCapability(ctx, name, c.lookup))
		case !enabled:
			unavailable = append(unavailable, toolDisclosureAvailability{Name: name, Status: "disabled", ErrorCode: "domain_plugin_disabled"})
		case selection == nil:
			unavailable = append(unavailable, toolDisclosureAvailability{Name: name, Status: "unavailable", ErrorCode: "tool_run_context_required"})
		}
	}
	loaded := []string{}
	if selection != nil {
		selection.mu.Lock()
		selection.catalogTools = available
		selection.mu.Unlock()
		loaded = sortedUniqueStrings(disclosed)
	}
	output := map[string]any{"items": items, "count": len(items), "run_scoped": selection != nil, "loaded": loaded, "requested": requested, "unavailable": unavailable}
	if selection != nil {
		output["loaded_state"] = "known"
		output["loaded_scope"] = "run_disclosure_window_before_physical_policy"
		output["next_step"] = "All authorized tools are available in the next native request. Call the tool itself with its parameters; discovery executes no action."
		if main, _ := ctx.Value(directMainConversationKey{}).(bool); main && requestedToolName(requested, "media.image.generate") && available["media.image.generate"] {
			output["next_step"] = "If you choose to take the photo, call media_image_generate now with the requested intent. Wait for its receipt before replying."
		}
	}
	return CapabilityResult{CallID: inv.CallID, CapabilityName: inv.CapabilityName, Status: "completed", Output: output}, nil
}

func authorizedDiscoveryDefinitions(ctx context.Context, surface CapabilitySurface, catalog func(CapabilitySurface) []CapabilityDefinition) []CapabilityDefinition {
	selection := systemOneSelection(ctx)
	if selection != nil {
		selection.mu.Lock()
		defer selection.mu.Unlock()
		return append([]CapabilityDefinition(nil), selection.original...)
	}
	return catalog(surface)
}

func (a *App) prepareSystemOneTools(ctx context.Context, input ADKStructuredTaskInput) (context.Context, []CapabilityDefinition, error) {
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	if systemOneToolSelectionBypassed(input.AgentID) || len(input.Definitions) == 0 {
		return context.WithValue(ctx, systemOneRunSelectionKey{}, (*systemOneRunSelection)(nil)), filterDomainPluginDefinitions(ctx, input.Definitions), nil
	}
	registry := a.capabilityRegistryForContext(ctx)
	full := appendCapabilityUtilities(registry, firstCapabilitySurface(input.Capability), input.Definitions)
	if catalog, ok := registry.Lookup(capabilityCatalogName); ok && input.AgentID == FormalAgentConversationCognition {
		if _, direct := catalog.(directMainCatalogCapability); direct {
			for index, definition := range full {
				if definition.Name == capabilityCatalogName {
					// Keep the baseline membership unchanged. Only present the
					// directory before the final reply for this direct run.
					if index > 0 {
						ordered := append([]CapabilityDefinition(nil), full...)
						copy(ordered[1:index+1], ordered[:index])
						ordered[0] = definition
						full = ordered
					}
					break
				}
			}
		}
	}
	if input.Capability != nil && input.Capability.Projection.SystemOneTools != nil && reflect.DeepEqual(input.Capability.Projection.SystemOneTools.original, full) {
		return context.WithValue(ctx, systemOneRunSelectionKey{}, input.Capability.Projection.SystemOneTools), full, nil
	}
	if prior := systemOneSelection(ctx); prior != nil && reflect.DeepEqual(prior.original, full) {
		return ctx, full, nil
	}
	service := a.systemOneService()
	_, version, _, _ := service.Settings.Read(ctx)
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	state := &systemOneRunSelection{service: service, original: full, loaded: map[string]bool{}, availability: map[string]toolDisclosureAvailability{}, version: version, mandatory: formalAgentMandatoryTools(input.AgentID)}
	for _, message := range input.Prompt.Messages {
		if stringValue(message["role"]) == "user" {
			state.input = stringValue(message["content"])
		}
	}
	if input.Capability != nil {
		state.scope = a.systemOneScope(ctx, input.Capability.Projection, string(input.AgentID))
	}
	if input.AgentID == FormalAgentConversationCognition && input.Capability != nil {
		candidates := []CapabilityDefinition{}
		for _, definition := range full {
			if state.baselineTool(definition.Name) || definition.Name == capabilityCatalogName || strings.HasPrefix(definition.Name, "reply.") || !domainCapabilityEnabled(ctx, definition.Name) {
				continue
			}
			candidates = append(candidates, definition)
		}
		selected, trace := a.preselectChatTools(ctx, input.Capability.Projection, candidates, state.scope)
		state.preselected = map[string]bool{}
		state.preselectTrace = trace
		for _, name := range selected {
			state.preselected[name] = true
		}
		if a.DB != nil {
			a.recordDiagnosticEvent(ctx, "chat.tools.preselected", "info", input.Capability.FluctlightID, input.Capability.SourceFactID, providerCorrelation(ctx), trace)
		}
	}
	// The executor remains complete. Disclosure is projected separately into
	// prompt assembly, budgets, diagnostics and each actual model request.
	return context.WithValue(ctx, systemOneRunSelectionKey{}, state), full, nil
}

func publicBaselineTool(name string) bool {
	return name == conversationReplyCapabilityName || name == capabilityCatalogName || name == "moment.publish"
}

type toolDisclosureAvailability struct {
	WarningCode    string `json:"warning_code,omitempty"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	ErrorCode      string `json:"error_code,omitempty"`
	Admission      string `json:"admission,omitempty"`
	FallbackReason string `json:"fallback_reason,omitempty"`
}

func (s *systemOneRunSelection) load(ctx context.Context, names []string) ([]string, []toolDisclosureAvailability, error) {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(names) == 0 {
		return []string{}, []toolDisclosureAvailability{}, nil
	}

	s.mu.Lock()
	allowed := map[string]CapabilityDefinition{}
	for _, d := range s.original {
		allowed[d.Name] = d
	}
	s.mu.Unlock()
	validNames := []string{}
	unavailable := []toolDisclosureAvailability{}
	for _, name := range sortedUniqueStrings(names) {
		if _, ok := allowed[name]; ok && !domainCapabilityEnabled(ctx, name) {
			unavailable = append(unavailable, toolDisclosureAvailability{Name: name, Status: "disabled", ErrorCode: "domain_plugin_disabled"})
		} else if ok {
			validNames = append(validNames, name)
		} else {
			unavailable = append(unavailable, unavailableCapability(ctx, name, nil))
		}
	}
	names = validNames
	loaded := []string{}
	if len(names) == 0 {
		return loaded, unavailable, nil
	}
	if s.service == nil || s.service.Settings == nil {
		return nil, unavailable, errors.New("system_one_selection_service_unavailable")
	}
	config, version, _, readErr := s.service.Settings.Read(ctx)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	status := map[string]toolDisclosureAvailability{}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if s.baselineTool(name) {
			loaded = append(loaded, name)
			continue
		}
		// The model named this tool itself; System One chooses tools up front
		// (preselection), it does not veto an explicit request afterwards.
		status[name] = toolDisclosureAvailability{Name: name, Status: "available", Admission: "catalog_fallback", FallbackReason: "explicit_request"}
	}
	latest, latestVersion, _, latestErr := s.service.Settings.Read(ctx)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if latestErr == nil && readErr == nil && (latestVersion != version || latest.Allows("tools.select") != config.Allows("tools.select")) {
		for name, item := range status {
			if item.Status == "denied" {
				continue
			}
			item.WarningCode = "tool_selection_changed"
			status[name] = item
		}
	} else if latestErr != nil {
		for name, item := range status {
			if item.Status == "available" {
				item.Admission = "catalog_fallback"
				item.FallbackReason = "settings_unavailable"
				status[name] = item
			}
		}
	}
	// A stage-specific internal preload replaces the preceding preload.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version = version
	s.configKnown = readErr == nil
	s.selectionEnabled = config.Allows("tools.select")
	if readErr != nil && latestErr == nil {
		s.version = latestVersion
		s.configKnown = true
		s.selectionEnabled = latest.Allows("tools.select")
	}
	s.revoked = false
	for _, item := range status {
		if item.WarningCode == "tool_selection_changed" {
			s.revoked = true
		}
	}
	s.loaded = map[string]bool{}
	if s.availability == nil {
		s.availability = map[string]toolDisclosureAvailability{}
	}
	for name, item := range s.availability {
		if !seen[name] && item.Status == "available" {
			item.WarningCode = "tool_selection_window_replaced"
			s.availability[name] = item
		}
	}
	for _, name := range sortedUniqueStrings(names) {
		if s.baselineTool(name) {
			continue
		}
		item := status[name]
		s.availability[name] = item
		if item.Status == "available" {
			s.loaded[name] = true
			loaded = append(loaded, name)
		} else {
			unavailable = append(unavailable, item)
		}
	}
	return loaded, unavailable, nil
}

func (s *systemOneRunSelection) availabilityFor(ctx context.Context, name string) (toolDisclosureAvailability, bool) {
	s.mu.Lock()
	if s.catalogTools != nil {
		enabled, installed := s.catalogTools[name]
		s.mu.Unlock()
		if !installed {
			return toolDisclosureAvailability{}, false
		}
		if !enabled {
			return toolDisclosureAvailability{Name: name, Status: "disabled", ErrorCode: "domain_plugin_disabled"}, true
		}
		return toolDisclosureAvailability{Name: name, Status: "available", Admission: "catalog"}, true
	}
	s.mu.Unlock()
	config, version, _, err := s.service.Settings.Read(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revalidateWindowLocked(config, version, err)
	item, ok := s.availability[name]
	if ok && item.Status == "available" {
		if s.revoked {
			item.WarningCode = "tool_selection_changed"
		} else if err != nil {
			item.Admission = "catalog_fallback"
			item.FallbackReason = "settings_unavailable"
		}
	}
	return item, ok
}

// Caller holds mu. Observed revocation is sticky for this named window.
// A restored first readable snapshot anchors an explicitly requested fallback;
// an unknown zero revision from a failed read is not a configuration change.
func (s *systemOneRunSelection) revalidateWindowLocked(config decision.Config, version int64, err error) {
	if err != nil || s.revoked {
		return
	}
	if !s.configKnown {
		s.version = version
		s.configKnown = true
		s.selectionEnabled = config.Allows("tools.select")
		return
	}
	if version == s.version && config.Allows("tools.select") == s.selectionEnabled {
		return
	}
	s.revoked = true
	s.loaded = map[string]bool{}
	for name, item := range s.availability {
		if item.Status == "available" {
			item.WarningCode = "tool_selection_changed"
			s.availability[name] = item
		}
	}
}

func formalAgentMandatoryTools(agentID FormalAgentID) map[string]bool {
	definition, ok := FormalAgentDefinitionByID(agentID)
	if !ok {
		return map[string]bool{}
	}
	result := make(map[string]bool, len(definition.MandatoryTools))
	for _, name := range definition.MandatoryTools {
		result[name] = true
	}
	return result
}

func capabilityUtilitiesInstalled(registry *CapabilityRegistry, surface CapabilitySurface) bool {
	for _, name := range []string{capabilityCatalogName} {
		definition, ok := registry.Definition(name)
		if !ok || !definition.SupportsSurface(surface) {
			return false
		}
	}
	return true
}

func appendCapabilityUtilities(registry *CapabilityRegistry, surface CapabilitySurface, definitions []CapabilityDefinition) []CapabilityDefinition {
	result := []CapabilityDefinition{}
	result = append(result, definitions...)
	seen := make(map[string]bool, len(result))
	for _, definition := range result {
		seen[definition.Name] = true
	}
	for _, name := range []string{capabilityCatalogName} {
		definition, ok := registry.Definition(name)
		if ok && definition.SupportsSurface(surface) && !seen[name] {
			result = append(result, definition)
		}
	}
	return result
}

func systemOneToolSelectionBypassed(agentID FormalAgentID) bool {
	switch agentID {
	case FormalAgentConversationReply, FormalAgentGoalPlanner, FormalAgentGoalEvaluation,
		FormalAgentVisualIdentity, FormalAgentVisualIdentityVision, FormalAgentVisualIdentityPatch:
		return true
	default:
		return false
	}
}

func capabilitySurfaceForProviderSurface(surface ProviderContextSurface) CapabilitySurface {
	switch surface {
	case ProviderContextSurfaceWakeUp:
		return CapabilitySurfaceWakeUp
	case ProviderContextSurfaceNativeCognition, ProviderContextSurfaceDailyReview:
		return CapabilitySurfaceNativeCognition
	case ProviderContextSurfaceGoalEvaluation:
		return CapabilitySurfaceGoalEvaluation
	case ProviderContextSurfaceReflection:
		return CapabilitySurfaceReflection
	default:
		return CapabilitySurfaceConversation
	}
}
func (s *systemOneRunSelection) definitions(ctx context.Context) ([]CapabilityDefinition, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.catalogTools != nil {
		out := make([]CapabilityDefinition, 0, len(s.catalogTools))
		for _, d := range s.original {
			if s.catalogTools[d.Name] && domainCapabilityEnabled(ctx, d.Name) {
				out = append(out, d)
			}
		}
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	config, version, _, err := s.service.Settings.Read(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revalidateWindowLocked(config, version, err)
	out := []CapabilityDefinition{}
	for _, d := range s.original {
		if !domainCapabilityEnabled(ctx, d.Name) {
			continue
		}
		item := s.availability[d.Name]
		active := !s.revoked && (item.Admission == "catalog_fallback" || err != nil && item.Admission != "" || err == nil && config.Allows("tools.select"))
		if s.baselineTool(d.Name) || active && s.loaded[d.Name] {
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *systemOneRunSelection) permits(ctx context.Context, name string) bool {
	if ctx.Err() != nil {
		return false
	}
	if !domainCapabilityEnabled(ctx, name) {
		return false
	}
	return s.installed(name)
}

func (s *systemOneRunSelection) installed(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, definition := range s.original {
		if definition.Name == name {
			return true
		}
	}
	return false
}

func (m *queuedToolCallingChatModel) systemOneModelOptions(ctx context.Context, opts []model.Option) (*queuedToolCallingChatModel, []model.Option, error) {
	selection := systemOneSelection(ctx)
	if selection == nil {
		return m, opts, nil
	}
	definitions, err := selection.definitions(ctx)
	if err != nil {
		return m, nil, err
	}
	infos, err := aiagent.CapabilityToolInfos(definitions)
	if err != nil {
		return m, nil, err
	}
	copyModel := *m
	copyModel.definitions = definitions
	copyModel.toolInfos = infos
	return &copyModel, append(append([]model.Option(nil), opts...), model.WithTools(infos)), nil
}

// Kept separately from the Registry catalog so disabled assembly has precisely
// its pre-integration definitions, including ordering and serialized schemas.
func withoutSystemOneDiscovery(definitions []CapabilityDefinition) []CapabilityDefinition {
	out := make([]CapabilityDefinition, 0, len(definitions))
	for _, d := range definitions {
		name := strings.TrimSpace(d.Name)
		if name != capabilityCatalogName {
			out = append(out, d)
		}
	}
	return out
}

type systemOneAssemblySelectionKey struct{}

func systemOneAssemblySelection(ctx context.Context) bool {
	value, _ := ctx.Value(systemOneAssemblySelectionKey{}).(bool)
	return value
}

func requestedToolName(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}
