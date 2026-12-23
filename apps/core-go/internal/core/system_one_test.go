package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	capabilitycontract "github.com/fluctlight/local-ai-companion/apps/core-go/internal/capability"
)

type systemOneFixedSettings struct {
	config decision.Config
	secret string
}

func (s *systemOneFixedSettings) Read(context.Context) (decision.Config, int64, string, error) {
	return s.config, 1, s.secret, nil
}

type systemOneMemoryStore struct{ records []decision.Record }

func (s *systemOneMemoryStore) Save(_ context.Context, r decision.Record) error {
	s.records = append(s.records, r)
	return nil
}

func TestSystemOneContextFiltersOnlyOptionalAndRetainsSource(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request decision.Request
		_ = json.NewDecoder(r.Body).Decode(&request)
		answers := map[string]any{}
		for id := range request.Questions {
			answers[id] = map[string]any{"type": "choice", "choice": "no", "confidence": 0.5, "probabilities": map[string]float64{"yes": 0.1, "no": 0.8, "unclear": 0.1}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	store := &systemOneMemoryStore{}
	settings := &systemOneFixedSettings{config: config}
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: settings, Store: store, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
	input := WorkingMemoryInput{RuntimeFacts: []PromptFragment{{Kind: PromptFragmentRuntimeFact, Required: true, Content: "current facts", SourceRefs: []string{"facts"}}}, RetrievedMemories: []PromptFragment{{Kind: PromptFragmentRetrievedMemory, Content: "unrelated optional memory", SourceRefs: []string{"memory-1"}}}, RecentMessages: []PromptFragment{{Kind: PromptFragmentRecentMessage, Content: "native history"}}}
	selected, err := app.selectSystemOneContext(context.Background(), ContextProjection{FluctlightID: "actor"}, ProviderContextSurfaceConversationMain, "input", input)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected.RetrievedMemories) != 0 || len(selected.RuntimeFacts) != 1 || len(selected.RecentMessages) != 1 || len(input.RetrievedMemories) != 1 {
		t.Fatalf("required or source changed: %+v", selected)
	}
	settings.config.Enabled = false
	restored, err := app.selectSystemOneContext(context.Background(), ContextProjection{}, ProviderContextSurfaceConversationMain, "input", input)
	if err != nil || len(restored.RetrievedMemories) != 1 || len(store.records) != 2 {
		t.Fatal("disabled did not restore original source", err)
	}
}

func TestSystemOneContextAndToolBatchesSendOnlyTheirCandidateState(t *testing.T) {
	requests := []decision.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request decision.Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		requests = append(requests, request)
		answers := map[string]any{}
		for id := range request.Questions {
			answers[id] = map[string]any{"type": "choice", "choice": "yes", "confidence": 0.5, "probabilities": map[string]float64{"yes": 0.8, "no": 0.1, "unclear": 0.1}}
			if _, tools := request.Questions[id].Criteria["none"]; tools {
				probabilities := map[string]float64{}
				for option := range request.Questions[id].Criteria {
					probabilities[option] = 0.01
				}
				probabilities["test.capability.03"] = 0.89
				answers[id] = map[string]any{"type": "choice", "choice": "test.capability.03", "confidence": 0.9, "probabilities": probabilities}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	store := &systemOneMemoryStore{}
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: store, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}

	input := WorkingMemoryInput{}
	for index := 0; index < 11; index++ {
		input.RetrievedMemories = append(input.RetrievedMemories, PromptFragment{Kind: PromptFragmentRetrievedMemory, Content: fmt.Sprintf("memory-%02d", index), SourceRefs: []string{fmt.Sprintf("source-%02d", index)}})
	}
	selected, err := app.selectSystemOneContext(context.Background(), ContextProjection{FluctlightID: "actor"}, ProviderContextSurfaceConversationMain, "current task", input)
	if err != nil || len(selected.RetrievedMemories) != 11 || len(input.RetrievedMemories) != 11 {
		t.Fatal("context selection changed caller state", err)
	}
	// Context questions carry their own memory as text; the shared state is
	// only the current input, so batches never repeat each other's material.
	seen := map[string]bool{}
	for batch, want := range []int{8, 3} {
		request := requests[batch]
		if request.State != "当前输入：current task" || len(request.Questions) != want {
			t.Fatalf("context batch %d mismatch: state=%q questions=%d", batch, request.State, len(request.Questions))
		}
		for _, question := range request.Questions {
			memory := question.Instructions[strings.LastIndex(question.Instructions, "memory-"):]
			if seen[memory] || question.Criteria["no"] == "" || strings.Contains(question.Instructions, "runtime") {
				t.Fatalf("context question repeated or malformed: %+v", question)
			}
			seen[memory] = true
		}
	}
	if len(seen) != 11 {
		t.Fatalf("context questions lost memories: %d", len(seen))
	}

	definitions := make([]CapabilityDefinition, 11)
	for index := range definitions {
		definitions[index] = CapabilityDefinition{Name: fmt.Sprintf("test.capability.%02d", index), Version: "v1", Type: CapabilityTypeQuery, Description: fmt.Sprintf("capability-%02d", index), Surfaces: []CapabilitySurface{CapabilitySurfaceConversation}}
	}
	originalNames := make([]string, len(definitions))
	for index := range definitions {
		originalNames[index] = definitions[index].Name
	}
	// System One picks second-tier tools up front with one multiple-choice question
	// (no embeddings here, so all 11 candidates are options).
	toolCtx, prepared, err := app.prepareSystemOneTools(context.WithValue(context.Background(), systemOneAssemblySelectionKey{}, true), ADKStructuredTaskInput{AgentID: FormalAgentConversationCognition, Definitions: definitions, Prompt: PromptAssemblyResult{Messages: []map[string]any{{"role": "user", "content": "current task"}}}, Capability: &ADKCapabilityRequest{Projection: ContextProjection{FluctlightID: "actor", CurrentUserText: "下周日两点广场见"}, Surface: CapabilitySurfaceConversation}})
	if err != nil || len(prepared) != 12 {
		t.Fatal("tool selection failed", err)
	}
	for index := range definitions {
		if definitions[index].Name != originalNames[index] {
			t.Fatal("tool caller definitions mutated")
		}
	}
	options := 0
	if len(requests) == 3 {
		for _, question := range requests[2].Questions {
			options = len(question.Criteria)
		}
	}
	if len(requests) != 3 || options != 12 {
		t.Fatalf("expected context 8+3 and one preselection question with 11 tools + none, got %d", len(requests))
	}
	if selected := systemOneSelection(toolCtx).preselected; len(selected) != 1 || !selected["test.capability.03"] {
		t.Fatalf("SystemOne's choice should be preselected, got %v trace=%v", selected, systemOneSelection(toolCtx).preselectTrace)
	}
	// A tool the model names itself is loaded without asking System One again.
	if _, _, err := systemOneSelection(toolCtx).load(toolCtx, originalNames[8:]); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatal("an explicit catalog request was sent to System One for approval")
	}
}

func TestSystemOneToolSelectionAlwaysDisclosesOnlyMandatoryToolsAndOffersEveryOptionalTool(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request decision.Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		answers := map[string]any{}
		for id := range request.Questions {
			answers[id] = map[string]any{"type": "choice", "choice": "no", "confidence": 0.8, "probabilities": map[string]float64{"yes": 0.1, "no": 0.8, "unclear": 0.1}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	store := &systemOneMemoryStore{}
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: store, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
	definitions := []CapabilityDefinition{
		{Name: conversationReplyCapabilityName, Description: "reply", OutputRole: "conversation_message"},
		{Name: "moment.publish", Description: "moment", OutputRole: "moment"},
		{Name: "media.image.generate", Description: "image", OutputRole: "media"},
		{Name: "visual_identity.initialize", Description: "initialize visual identity"},
		{Name: "reply.like.optional", Description: "another message output", OutputRole: "conversation_message"},
		{Name: "memory.recall", Description: "recall"},
		{Name: actorFactCapabilityName, Description: "remember a fact about the other person"},
		{Name: "memory_event", Description: "remember something that happened"},
		{Name: scheduleActivityCapabilityName, Description: "schedule a life activity"},
		{Name: scheduleInspectCapabilityName, Description: "read the schedule"},
		{Name: scheduleEditCapabilityName, Description: "move, revise or cancel a schedule item"},
		{Name: "schedule.replan", Description: "replan the rest of the day"},
		{Name: wardrobeInspectCapabilityName, Description: "inspect wardrobe"},
		{Name: wardrobeWearCapabilityName, Description: "wear items"},
	}
	definitions = appendCapabilityUtilities(app.capabilityRegistry(), CapabilitySurfaceConversation, definitions)
	ctx, prepared, err := app.prepareSystemOneTools(context.WithValue(context.Background(), systemOneAssemblySelectionKey{}, true), ADKStructuredTaskInput{
		AgentID: FormalAgentConversationCognition, Definitions: definitions,
		Prompt:     PromptAssemblyResult{Messages: []map[string]any{{"role": "user", "content": "current task"}}},
		Capability: &ADKCapabilityRequest{Projection: ContextProjection{FluctlightID: "actor"}, Surface: CapabilitySurfaceConversation},
	})
	if err != nil || len(prepared) != len(definitions) {
		t.Fatalf("prepare tools: count=%d err=%v", len(prepared), err)
	}
	selection := systemOneSelection(ctx)
	visible, err := selection.definitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	visibleNames := map[string]bool{}
	for _, definition := range visible {
		visibleNames[definition.Name] = true
	}
	mandatory := formalAgentMandatoryTools(FormalAgentConversationCognition)
	for name := range mandatory {
		if !visibleNames[name] {
			t.Fatalf("mandatory Tool %q was hidden: %#v", name, visibleNames)
		}
	}
	for _, name := range []string{"visual_identity.initialize", "reply.like.optional", "memory.recall"} {
		if visibleNames[name] {
			t.Fatalf("System One no did not hide optional Tool %q: %#v records=%#v", name, visibleNames, store.records)
		}
	}
	if len(store.records) != 0 {
		t.Fatal("preemptively selected every optional tool")
	}
	// Tools the model names itself are loaded directly; System One chooses only up
	// front (preselection), never as an after-the-fact gate.
	loaded, _, err := selection.load(ctx, []string{"media.image.generate", "visual_identity.initialize", "reply.like.optional", "memory.recall"})
	if err != nil {
		t.Fatal(err)
	}
	candidates := map[string]bool{}
	for _, record := range store.records {
		candidates[record.CandidateID] = true
	}
	if len(candidates) != 0 || len(loaded) != 4 {
		t.Fatalf("explicit load consulted System One or lost tools: candidates=%#v loaded=%v", candidates, loaded)
	}
	for _, name := range []string{capabilityCatalogName} {
		if !visibleNames[name] {
			t.Fatalf("catalog utility %q was hidden: %#v", name, visibleNames)
		}
	}
	for name := range mandatory {
		if candidates[name] {
			t.Fatalf("mandatory Tool %q became a System One candidate", name)
		}
	}
	for _, name := range []string{capabilityCatalogName} {
		if candidates[name] {
			t.Fatalf("recovery utility %q became a System One candidate", name)
		}
	}
}

type systemOneReadSequenceSettings struct {
	config decision.Config
	reads  int
}

func (s *systemOneReadSequenceSettings) Read(context.Context) (decision.Config, int64, string, error) {
	s.reads++
	if s.reads > 1 {
		return decision.Config{}, 0, "", errors.New("settings temporarily unavailable")
	}
	return s.config, 1, "", nil
}

func TestSystemOneToolSelectionFallbackKeepsRecoveryUtilitiesAndToolFreeAgentsStayEmpty(t *testing.T) {
	config := decision.DefaultConfig()
	config.Enabled = true
	settings := &systemOneReadSequenceSettings{config: config}
	app := &App{SystemOne: &decision.Service{Settings: settings, Store: &systemOneMemoryStore{}}}
	input := ADKStructuredTaskInput{
		AgentID:     FormalAgentConversationCognition,
		Definitions: []CapabilityDefinition{{Name: "memory.recall", Description: "recall"}},
		Capability:  &ADKCapabilityRequest{Surface: CapabilitySurfaceConversation},
	}
	_, prepared, err := app.prepareSystemOneTools(context.WithValue(context.Background(), systemOneAssemblySelectionKey{}, true), input)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, definition := range prepared {
		names[definition.Name] = true
	}
	for _, name := range []string{"memory.recall", capabilityCatalogName} {
		if !names[name] {
			t.Fatalf("fallback removed %q: %#v", name, names)
		}
	}

	_, prepared, err = app.prepareSystemOneTools(context.WithValue(context.Background(), systemOneAssemblySelectionKey{}, true), ADKStructuredTaskInput{AgentID: FormalAgentInitialization})
	if err != nil || len(prepared) != 0 {
		t.Fatalf("tool-free Agent received recovery utilities: prepared=%#v err=%v", prepared, err)
	}
}

func TestSystemOnePhysicalRequestFallbackKeepsRecoveryUtilities(t *testing.T) {
	for _, cause := range []string{"disabled", "version_changed", "settings_error"} {
		t.Run(cause, func(t *testing.T) {
			config := decision.DefaultConfig()
			config.Enabled = cause != "disabled"
			service := &decision.Service{Settings: &systemOneFixedSettings{config: config}}
			version := int64(1)
			if cause == "version_changed" {
				version = 2
			}
			if cause == "settings_error" {
				service.Settings = &systemOneReadSequenceSettings{config: config, reads: 1}
			}
			selection := &systemOneRunSelection{service: service, original: []CapabilityDefinition{{Name: "memory.recall"}, {Name: conversationReplyCapabilityName}, {Name: "moment.publish"}, (capabilityCatalogCapability{}).Definition()}, loaded: map[string]bool{"memory.recall": true}, version: version, configKnown: true, selectionEnabled: true}
			definitions, err := selection.definitions(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(definitions) != 3 || !selection.permits(context.Background(), "memory.recall") || selection.permits(context.Background(), "capability.discover") {
				t.Fatalf("fallback leaked installation: %v", toolNamesForTest(definitions))
			}
			for _, name := range []string{conversationReplyCapabilityName, "moment.publish", capabilityCatalogName} {
				if !selection.permits(context.Background(), name) {
					t.Fatal("baseline lost", name)
				}
			}
		})
	}
}

func TestCapabilityCatalogListsAndLoadsOnlyRunScopedSchemas(t *testing.T) {
	definition := CapabilityDefinition{Name: "allowed", Description: "Read the allowed fact.", InputSchema: objectSchema(map[string]any{"id": stringSchema()}, []string{"id"}, false)}
	state := &systemOneRunSelection{original: []CapabilityDefinition{definition}, loaded: map[string]bool{}}
	ctx := context.WithValue(context.Background(), systemOneRunSelectionKey{}, state)
	capability := capabilityCatalogCapability{catalog: func(CapabilitySurface) []CapabilityDefinition {
		t.Fatal("run-scoped catalog read ambient surface catalog")
		return nil
	}}
	result, err := capability.Execute(ctx, CapabilityInvocation{CallID: "catalog", CapabilityName: capabilityCatalogName}, CapabilityContext{})
	items := arrayValue(mapValue(result.Output)["items"])
	if err != nil || len(items) != 1 || stringValue(mapValue(items[0])["name"]) != "allowed" || stringValue(mapValue(items[0])["purpose"]) != definition.Description || mapValue(items[0])["parameters"] == nil {
		t.Fatalf("catalog result=%#v err=%v", result, err)
	}
	if !state.catalogTools["allowed"] || len(state.catalogTools) != 1 {
		t.Fatalf("catalog query omitted allowed schema: %#v", state.loaded)
	}
}

func TestSystemOneDedicatedAgentCatalogsBypassSelection(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: server.Client()}}
	definitions := []CapabilityDefinition{{Name: "dedicated.tool", Description: "dedicated"}}
	for _, agentID := range []FormalAgentID{FormalAgentGoalPlanner, FormalAgentGoalEvaluation, FormalAgentVisualIdentity, FormalAgentVisualIdentityVision, FormalAgentVisualIdentityPatch} {
		ctx, prepared, err := app.prepareSystemOneTools(context.WithValue(context.Background(), systemOneAssemblySelectionKey{}, true), ADKStructuredTaskInput{AgentID: agentID, Definitions: definitions})
		if err != nil || systemOneSelection(ctx) != nil || len(prepared) != 1 || prepared[0].Name != "dedicated.tool" {
			t.Fatalf("agent %s catalog passed through System One: prepared=%#v err=%v", agentID, prepared, err)
		}
	}
	if requests != 0 {
		t.Fatalf("dedicated catalogs made %d System One requests", requests)
	}
}

func TestSystemOneSpoolIsDurableBoundedAndContainsRaw(t *testing.T) {
	store := &systemOneStore{directory: t.TempDir()}
	at := time.Now().UTC()
	record := decision.Record{ID: "record", RequestID: "request", QuestionID: "q_0001", Point: "tools.select", RawResponse: `{"answers":{"q_0001":{"choice":"yes"}}}`, StartedAt: at, CompletedAt: at, RecordedAt: at, Outcome: decision.Yes}
	if err := store.Save(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(store.directory, "decisions.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var restored decision.Record
	if err := json.Unmarshal(raw, &restored); err != nil || restored.RawResponse != record.RawResponse {
		t.Fatal(restored, err)
	}
	f, err := os.OpenFile(filepath.Join(store.directory, "decisions.jsonl"), os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat(string(raw), systemOneSpoolLimit/len(raw))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := store.Save(context.Background(), record); err == nil {
		t.Fatal("full journal accepted an unrecorded result")
	}
}

func TestSystemOneSpoolRepairsOnlyIncompleteTerminalAppend(t *testing.T) {
	store := &systemOneStore{directory: t.TempDir()}
	ctx := context.Background()
	record := decision.Record{ID: "one", RawResponse: "complete original output"}
	if err := store.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.directory, "decisions.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"id":"incomplete`)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	record.ID = "two"
	if err := store.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("valid rows lost: %s", data)
	}
	for _, line := range lines {
		var decoded decision.Record
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatal(err)
		}
	}
	quarantine, err := os.ReadFile(filepath.Join(store.directory, "incomplete-tail.json"))
	if err != nil || !strings.Contains(string(quarantine), "incomplete") {
		t.Fatal("terminal fragment was not retained", err)
	}
}

// Named loading through capability.catalog (the retired capability.discover did
// the same) never widens the installed set or loads only part of a request.
func TestSystemOneDiscoveryNeverWidensInstalledSetOrPartiallyLoads(t *testing.T) {
	state := &systemOneRunSelection{service: controlledSystemOneToolService(t, "yes"), original: []CapabilityDefinition{{Name: "allowed", Description: "authorized"}}, loaded: map[string]bool{}}
	ctx := context.WithValue(context.Background(), systemOneRunSelectionKey{}, state)
	capability := capabilityCatalogCapability{catalog: func(CapabilitySurface) []CapabilityDefinition {
		t.Fatal("run-scoped discovery read ambient surface catalog")
		return nil
	}}
	result, err := capability.Execute(ctx, CapabilityInvocation{CallID: "call", CapabilityName: capabilityCatalogName, Arguments: json.RawMessage(`{"names":[]}`)}, CapabilityContext{})
	if err != nil || len(arrayValue(mapValue(result.Output)["items"])) != 1 {
		t.Fatal(result, err)
	}
	result, err = capability.Execute(ctx, CapabilityInvocation{CallID: "call", CapabilityName: capabilityCatalogName, Arguments: json.RawMessage(`{"names":["allowed","foreign"]}`)}, CapabilityContext{})
	if err != nil || result.Status != "completed" || len(state.catalogTools) != 1 || len(arrayValue(decodeObject(jsonBytes(result.Output))["unavailable"])) != 1 {
		t.Fatal("discovery widened/partially loaded", result, err)
	}
}

type systemOneDiscoveryInvoker struct {
	state      *systemOneRunSelection
	executions int
}

type systemOneControlledPersonaDomain struct {
	commits int
	request ToolExecutionRequest
}

func (d *systemOneControlledPersonaDomain) preparePersonalityDecision(_ context.Context, owner string, _ map[string]any) (*personalityDecisionPlan, error) {
	return &personalityDecisionPlan{ExpectedRevision: 0, FluctlightID: owner}, nil
}
func (d *systemOneControlledPersonaDomain) ExecuteTool(_ context.Context, r ToolExecutionRequest) (ToolExecutionReceipt, error) {
	d.commits++
	d.request = r
	return ToolExecutionReceipt{ExecutionCallID: "direct-receipt", Result: CapabilityResult{Status: "completed", Output: map[string]any{"disposition": "applied"}}}, nil
}
func TestSystemOnePersonaAdmissionDropsEntireBatchOrBlocksSwitch(t *testing.T) {
	for _, choice := range []string{"yes", "no", "unclear"} {
		t.Run(choice, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request decision.Request
				_ = json.NewDecoder(r.Body).Decode(&request)
				answers := map[string]any{}
				for id := range request.Questions {
					p := map[string]float64{"yes": 0.1, "no": 0.1, "unclear": 0.1}
					p[choice] = 0.8
					answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": 0.4, "probabilities": p}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
			}))
			defer server.Close()
			config := decision.DefaultConfig()
			config.Enabled = true
			config.Endpoint = server.URL
			ids := 0
			store := &systemOneMemoryStore{}
			app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: store, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
			persona := multiProfileTestPersona()
			mapValue(persona["personality_system"])["switching"] = map[string]any{"rules": []any{map[string]any{"id": "test-rule", "condition": "The user explicitly asks for Spark", "source_profile_id": "twilight", "target_profile_id": "spark", "priority": 5}}}
			domain := &systemOneControlledPersonaDomain{}
			gate := &systemOnePersonaAdmission{app: app, domain: domain, request: ADKCapabilityRequest{AuthorizationActorID: "owner", FluctlightID: "actor", SourceFactID: "event", Surface: CapabilitySurfaceConversation, Projection: ContextProjection{FluctlightID: "actor", CorePersona: persona, PersonalityRuntime: map[string]any{"active_profile_id": "twilight", "revision": 0}, CurrentUserText: "Please let Spark respond"}}}
			refresh := &runtimeContextRefresh{}
			trace := &ADKCapabilityTrace{}
			ctx := withADKCapabilityContext(context.Background(), &adkFakeInvoker{}, trace, refresh)
			ctx = context.WithValue(ctx, systemOnePersonaKey{}, gate)
			batch := schema.AssistantMessage("A proposal", []schema.ToolCall{{ID: "reply", Function: schema.FunctionCall{Name: conversationReplyCapabilityName, Arguments: `{"text":"A reply"}`}}, {ID: "switch", Function: schema.FunctionCall{Name: personaSwitchCapabilityName, Arguments: `{"trigger_id":"switch:test-rule","target_profile_id":"spark"}`}}})
			candidate, regenerate, err := gate.inspect(ctx, batch)
			if err != nil {
				t.Fatal(err)
			}
			if choice == "yes" {
				if !regenerate || candidate != nil || domain.commits != 1 || domain.request.NativeToolCallID != "" || domain.request.ProviderRequestID != "" || !refresh.dirty {
					t.Fatalf("old A batch escaped or native identity fabricated: candidate=%+v regenerate=%t commits=%d", candidate, regenerate, domain.commits)
				}
				if rejection := systemOneRejectNativeTool(ctx, personaSwitchCapabilityName, json.RawMessage(`{"trigger_id":"switch:test-rule"}`)); rejection != "" {
					t.Fatal(rejection)
				}
				// T-351: settlement walks the trace for the current-facts chain.
				invocations, results := trace.Snapshot()
				if len(invocations) != 1 || len(results) != 1 || invocations[0].CapabilityName != personaSwitchCapabilityName ||
					invocations[0].Metadata.OperationID != domain.request.OperationID || invocations[0].CallID != "direct-receipt" ||
					results[0].CallID != invocations[0].CallID || results[0].Status != "completed" {
					t.Fatalf("switch receipt missing from trace: %+v %+v", invocations, results)
				}
			} else {
				if invocations, _ := trace.Snapshot(); len(invocations) != 0 {
					t.Fatalf("no switch but trace changed: %+v", invocations)
				}
				if regenerate || candidate != batch || domain.commits != 0 {
					t.Fatal("no/abstention committed a switch")
				}
				rejection := systemOneRejectNativeTool(ctx, personaSwitchCapabilityName, json.RawMessage(`{"trigger_id":"switch:test-rule"}`))
				if choice == "no" && rejection != "" {
					t.Fatal("no was overridden", rejection)
				}
				if choice == "unclear" && rejection != "" {
					t.Fatal("abstention blocked original switch", rejection)
				}
			}
			if len(batch.ToolCalls) != 2 || batch.Content != "A proposal" {
				t.Fatal("original diagnostic proposal was mutated")
			}
		})
	}
}
func TestSystemOnePersonaRequiresInstalledToolAndRefresh(t *testing.T) {
	if systemOnePersonaInstalled([]CapabilityDefinition{{Name: "memory.recall"}}) || !systemOnePersonaInstalled([]CapabilityDefinition{{Name: personaSwitchCapabilityName}}) {
		t.Fatal("Agent tool installation authority lost")
	}
	c := decision.DefaultConfig()
	c.Enabled = true
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: c}}}
	domain := &systemOneControlledPersonaDomain{}
	gate := &systemOnePersonaAdmission{app: app, domain: domain}
	message := schema.AssistantMessage("proposal", nil)
	result, regen, err := gate.inspect(context.Background(), message)
	if err != nil || regen || result != message || domain.commits != 0 {
		t.Fatal("missing refresh committed business state", err)
	}
}

func (i *systemOneDiscoveryInvoker) Execute(ctx context.Context, name, args string) (string, error) {
	return i.ExecuteWithID(ctx, "call", name, args)
}
func (i *systemOneDiscoveryInvoker) ExecuteWithID(ctx context.Context, id, name, args string) (string, error) {
	if name == capabilityCatalogName {
		capability := capabilityCatalogCapability{catalog: func(CapabilitySurface) []CapabilityDefinition { return i.state.original }}
		result, err := capability.Execute(ctx, CapabilityInvocation{CallID: id, CapabilityName: name, Arguments: json.RawMessage(args), Metadata: InvocationMetadata{Surface: CapabilitySurfaceConversation}}, CapabilityContext{})
		return jsonString(result), err
	}
	i.executions++
	return `{"status":"completed","output":{"actual":"hidden-service-result"}}`, nil
}
func TestSystemOneNativeLoopDiscoversAndExecutesHiddenTool(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, streaming := range []bool{false, true} {
			t.Run(fmt.Sprintf("system_one=%t/stream=%t", enabled, streaming), func(t *testing.T) {
				var mu sync.Mutex
				requests := [][]string{}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					names := []string{}
					for _, raw := range arrayValue(body["tools"]) {
						names = append(names, stringValue(mapValue(mapValue(raw)["function"])["name"]))
					}
					mu.Lock()
					requests = append(requests, names)
					n := len(requests)
					mu.Unlock()
					message := map[string]any{"role": "assistant", "content": "done"}
					finish := "stop"
					if n < 3 {
						name := capabilityCatalogName
						args := `{"names":["hidden"]}`
						if n == 2 {
							name = "hidden"
							args = "{}"
						}
						message = map[string]any{"role": "assistant", "tool_calls": []map[string]any{{"index": 0, "id": fmt.Sprint("call_", n), "type": "function", "function": map[string]any{"name": name, "arguments": args}}}}
						finish = "tool_calls"
					}
					if body["stream"] == true {
						w.Header().Set("Content-Type", "text/event-stream")
						encoded := jsonString(map[string]any{"id": "response", "model": "test", "choices": []map[string]any{{"index": 0, "delta": message, "finish_reason": finish}}})
						fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", encoded)
					} else {
						w.Header().Set("Content-Type", "application/json")
						_ = json.NewEncoder(w).Encode(map[string]any{"id": "response", "model": "test", "choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}}})
					}
				}))
				defer server.Close()
				service := controlledSystemOneToolService(t, "yes")
				service.Settings.(*systemOneFixedSettings).config.Enabled = enabled
				state := &systemOneRunSelection{service: service, original: []CapabilityDefinition{(capabilityCatalogCapability{}).Definition(), {Name: "hidden", Version: "v1", Type: CapabilityTypeQuery, Description: "Read hidden service", Surfaces: []CapabilitySurface{CapabilitySurfaceConversation}}}, loaded: map[string]bool{}, version: 1}
				ctx := context.WithValue(context.Background(), systemOneRunSelectionKey{}, state)
				chat, err := NewEinoModelFactory(server.Client()).NewChatModel(ctx, EinoModelConfig{APIKey: "test", BaseURL: server.URL + "/v1", Model: "test", HTTPClient: server.Client(), Timeout: time.Second})
				if err != nil {
					t.Fatal(err)
				}
				invoker := &systemOneDiscoveryInvoker{state: state}
				defs := append([]CapabilityDefinition(nil), state.original...)
				tools, err := NewADKCapabilityTools(defs, invoker)
				if err != nil {
					t.Fatal(err)
				}
				model := &queuedToolCallingChatModel{inner: chat, provider: &ProviderClient{HTTP: server.Client()}, role: "cognitive_assessment", assignment: providerAssignment{TokenBudget: 4096, ContextWindowTokens: 131072, MaxInputTokens: 98304, PromptBudgetPolicyVersion: "prompt-budget.v1"}}
				result, err := RunADKLoop(ctx, ADKLoopConfig{Name: "system-one-test", Description: "test actual feedback", Model: model, Tools: tools, MaxIterations: 4, EnableStreaming: streaming}, []*schema.Message{schema.UserMessage("Load hidden and call it")})
				if err != nil {
					t.Fatal(err)
				}
				if invoker.executions != 1 || len(result.ToolResults) != 2 || len(requests) != 3 || !phase8EqualStrings(requests[0], []string{capabilitycontract.CapabilityWireName(capabilityCatalogName)}) || !phase8EqualStrings(requests[1], []string{capabilitycontract.CapabilityWireName(capabilityCatalogName), "hidden"}) {
					t.Fatalf("no actual growth/feedback: wire=%v executions=%d results=%d", requests, invoker.executions, len(result.ToolResults))
				}
			})
		}

	}
}

func TestSystemOneDiscoveryUsesIndependentPureQueryBoundary(t *testing.T) {
	for _, implementation := range []Capability{capabilityCatalogCapability{}} {
		class, err := classifyCapabilityExecution(implementation, implementation.Definition())
		if err != nil || class != CapabilityExecutionPureQuery {
			t.Fatal("catalog utility cannot execute through actual Tool boundary", implementation.Definition().Name, class, err)
		}
	}
}

type systemOneReplyTestInvoker struct{ arguments []string }

func (i *systemOneReplyTestInvoker) Execute(ctx context.Context, name, args string) (string, error) {
	return i.ExecuteWithID(ctx, "", name, args)
}
func (i *systemOneReplyTestInvoker) ExecuteWithID(_ context.Context, _, _, args string) (string, error) {
	i.arguments = append(i.arguments, args)
	return `{"status":"completed"}`, nil
}

func TestSystemOneNativePersonaLoopExecutesOnlyRegeneratedB(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(fmt.Sprint(streaming), func(t *testing.T) {
			systemOneServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request decision.Request
				_ = json.NewDecoder(r.Body).Decode(&request)
				answers := map[string]any{}
				for id := range request.Questions {
					answers[id] = map[string]any{"type": "choice", "choice": "yes", "confidence": 0.4, "probabilities": map[string]float64{"yes": 0.8, "no": 0.1, "unclear": 0.1}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
			}))
			defer systemOneServer.Close()
			calls := 0
			modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				calls++
				message := map[string]any{"role": "assistant", "content": "done"}
				finish := "stop"
				if calls < 3 {
					owner := "A"
					if calls == 2 {
						owner = "B"
					}
					message = map[string]any{"role": "assistant", "tool_calls": []map[string]any{{"index": 0, "id": "reply-" + owner, "type": "function", "function": map[string]any{"name": conversationReplyCapabilityName, "arguments": jsonString(map[string]any{"text": owner + " reply"})}}}}
					finish = "tool_calls"
				}
				if body["stream"] == true {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", jsonString(map[string]any{"id": "response", "model": "test", "choices": []map[string]any{{"index": 0, "delta": message, "finish_reason": finish}}}))
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"id": "response", "model": "test", "choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}}})
				}
			}))
			defer modelServer.Close()
			config := decision.DefaultConfig()
			config.Enabled = true
			config.Endpoint = systemOneServer.URL
			ids := 0
			application := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: systemOneServer.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
			persona := multiProfileTestPersona()
			mapValue(persona["personality_system"])["switching"] = map[string]any{"rules": []any{map[string]any{"id": "test-rule", "condition": "The user requests Spark", "source_profile_id": "twilight", "target_profile_id": "spark"}}}
			domain := &systemOneControlledPersonaDomain{}
			gate := &systemOnePersonaAdmission{app: application, domain: domain, request: ADKCapabilityRequest{AuthorizationActorID: "owner", FluctlightID: "actor", SourceFactID: "event", Projection: ContextProjection{FluctlightID: "actor", CorePersona: persona, PersonalityRuntime: map[string]any{"active_profile_id": "twilight", "revision": 0}, CurrentUserText: "Spark please"}}}
			invoker := &systemOneReplyTestInvoker{}
			trace := &ADKCapabilityTrace{}
			refresh := &runtimeContextRefresh{runtimeOriginIndex: 1, refresh: func(context.Context) (modelContextRefreshContent, error) {
				return modelContextRefreshContent{System: "B persona", Runtime: "[RUNTIME CONTEXT]\n{}\n[/RUNTIME CONTEXT]"}, nil
			}}
			ctx := withADKCapabilityContext(context.Background(), invoker, trace, refresh)
			ctx = context.WithValue(ctx, systemOnePersonaKey{}, gate)
			chat, err := NewEinoModelFactory(modelServer.Client()).NewChatModel(ctx, EinoModelConfig{APIKey: "test", BaseURL: modelServer.URL + "/v1", Model: "test", HTTPClient: modelServer.Client(), Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			definitions := []CapabilityDefinition{{Name: conversationReplyCapabilityName, Version: "v1", Description: "publish actual reply", InputSchema: objectSchema(map[string]any{"text": stringSchema()}, []string{"text"}, false)}}
			tools, err := NewADKCapabilityTools(definitions, invoker)
			if err != nil {
				t.Fatal(err)
			}
			model := &queuedToolCallingChatModel{inner: chat, provider: &ProviderClient{HTTP: modelServer.Client()}, role: "cognitive_assessment", assignment: providerAssignment{TokenBudget: 4096, ContextWindowTokens: 131072, MaxInputTokens: 98304, PromptBudgetPolicyVersion: "prompt-budget.v1"}}
			result, err := RunADKLoop(ctx, ADKLoopConfig{Name: "persona-test", Description: "before side effects", Model: model, Tools: tools, MaxIterations: 4, EnableStreaming: streaming}, []*schema.Message{schema.SystemMessage("A persona"), schema.UserMessage("[RUNTIME CONTEXT]\n{}\n[/RUNTIME CONTEXT]"), schema.UserMessage("Spark please")})
			if err != nil {
				t.Fatal(err)
			}
			if domain.commits != 1 || len(invoker.arguments) != 1 || !strings.Contains(invoker.arguments[0], "B reply") || len(result.ToolCalls) != 1 || result.ToolCalls[0].ID != "reply-B" || calls != 3 {
				t.Fatalf("A batch reached loop/publication: commits=%d args=%v calls=%d trace=%v", domain.commits, invoker.arguments, calls, result.ToolCalls)
			}
		})
	}
}
