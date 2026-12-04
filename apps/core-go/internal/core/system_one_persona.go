package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

type systemOnePersonaKey struct{}
type systemOnePersonaExpectedRevisionKey struct{}
type systemOnePersonaDomain interface {
	preparePersonalityDecision(context.Context, string, map[string]any) (*personalityDecisionPlan, error)
	ExecuteTool(context.Context, ToolExecutionRequest) (ToolExecutionReceipt, error)
}
type systemOnePersonaAdmission struct {
	mu           sync.Mutex
	app          *App
	domain       systemOnePersonaDomain
	request      ADKCapabilityRequest
	evaluated    bool
	winnerRecord *decision.Result
	winner       string
	switched     bool
}

func systemOnePersona(ctx context.Context) *systemOnePersonaAdmission {
	g, _ := ctx.Value(systemOnePersonaKey{}).(*systemOnePersonaAdmission)
	return g
}

// inspect runs before the complete native response is released to Eino's tool
// node. A rejected proposal is never installed as an assistant ToolCall batch.
func (g *systemOnePersonaAdmission) inspect(ctx context.Context, message *schema.Message) (*schema.Message, bool, error) {
	if g == nil || message == nil || !g.app.systemOneService().Enabled(ctx, "persona.switch") {
		return message, false, ctx.Err()
	}
	g.mu.Lock()
	if g.evaluated {
		g.mu.Unlock()
		return message, false, nil
	}
	g.evaluated = true
	g.mu.Unlock()
	bridge, ok := adkCapabilityContext(ctx)
	if !ok || bridge.Refresh == nil {
		return message, false, nil
	}
	projection := g.request.Projection
	current := workingProfileForToolExecution(projection, nil)
	normalized := normalizePersonaSwitchRules(corePersonaData(projection.CorePersona), projection.PersonalityRuntime, current)
	rules := []personaSwitchRule{}
	candidates := []decision.Candidate{}
	for _, rule := range normalized.Rules {
		if !rule.Enabled || rule.Kind != switchRulePersistentSemantic || !strings.HasPrefix(rule.Source, "switching") || rule.TargetProfileID == "" || rule.TargetProfileID == current || (rule.SourceProfileID != "" && rule.SourceProfileID != current) {
			continue
		}
		rules = append(rules, rule)
		candidates = append(candidates, decision.Candidate{ID: rule.RuleID, Question: decision.Choice("根据角色这一轮的回复和当前场景，这条人格切换条件现在是否成立：" + rule.Condition)})
	}
	if len(rules) == 0 {
		return message, false, nil
	}
	// System One judges scene and atmosphere conditions only (clock rules are
	// Core's, persona_switch_schedule.go). It gets the situation, not the whole
	// runtime state: the user input, this reply, the scene, and the arguments
	// of scene-changing actions; other actions by name.
	actions := []any{}
	for _, call := range message.ToolCalls {
		if systemOnePersonaSceneActions[call.Function.Name] {
			actions = append(actions, map[string]any{"capability": call.Function.Name, "arguments": json.RawMessage(call.Function.Arguments)})
		} else {
			actions = append(actions, call.Function.Name)
		}
	}
	input := map[string]any{"active_profile": current, "current_input": projection.CurrentUserText, "reply": message.Content, "actions": actions}
	if scene := systemOnePersonaScene(projection.LifeContext); len(scene) > 0 {
		input["scene"] = scene
	}
	results, err := g.app.systemOneService().Decide(ctx, "persona.switch", g.app.systemOneScope(ctx, projection, "persona.switch"), jsonString(input), candidates)
	if err != nil {
		return nil, false, err
	}
	yes := []personaSwitchRule{}
	byRule := map[string]*decision.Result{}
	for i := range results {
		r := &results[i]
		out, err := r.Admit(ctx)
		if err != nil {
			return nil, false, err
		}
		byRule[r.Record.CandidateID] = r
		if out == decision.Yes {
			yes = append(yes, rules[i])
		}
		if out == decision.No {
			_ = r.Finish(ctx, "applied", "profile_kept", "")
		}
		if out == decision.Original {
			_ = r.Finish(ctx, "original_used", "", "")
		}
	}
	if len(yes) == 0 {
		return message, false, nil
	}
	sort.SliceStable(yes, func(i, j int) bool { return yes[i].Priority > yes[j].Priority })
	if len(yes) > 1 && yes[0].Priority == yes[1].Priority {
		for _, rule := range yes {
			_ = byRule[rule.RuleID].Finish(ctx, "original_used", "ambiguous_rules", "")
		}
		return message, false, nil
	}
	winner := yes[0]
	r := byRule[winner.RuleID]
	// Recheck the original persona revision before the independent domain Tool.
	domain := g.domain
	if domain == nil {
		domain = g.app
	}
	plan, err := domain.preparePersonalityDecision(ctx, projection.FluctlightID, map[string]any{"decision": "switch", "from_profile_id": current, "target_profile_id": winner.TargetProfileID, "trigger_id": winner.RuleID})
	if cancelled := ctx.Err(); cancelled != nil {
		_ = r.Finish(ctx, "cancelled", "request_cancelled", "")
		return nil, false, cancelled
	}
	if err != nil || plan == nil || plan.ExpectedRevision != intValue(projection.PersonalityRuntime["revision"]) {
		_ = r.Finish(ctx, "stale", "persona_revision_changed", "")
		bridge.Refresh.markDirty()
		return nil, true, nil
	}
	if out, err := r.Admit(ctx); err != nil {
		return nil, false, err
	} else if out == decision.Original {
		return message, false, nil
	}
	for _, lower := range yes[1:] {
		_ = byRule[lower.RuleID].Finish(ctx, "not_applied", "lower_priority", "")
	}
	g.mu.Lock()
	g.winner = winner.RuleID
	g.winnerRecord = r
	g.mu.Unlock()
	definition, _ := formalAgentDefinitionFromContext(ctx)
	commitCtx := context.WithValue(ctx, systemOnePersonaExpectedRevisionKey{}, plan.ExpectedRevision)
	operationID := "system_one_switch_" + r.Record.ID
	switchArguments := jsonBytes(map[string]any{"decision": "switch", "source_profile_id": current, "target_profile_id": winner.TargetProfileID, "trigger_id": winner.RuleID, "reason": "Declared condition selected by SystemOne"})
	receipt, err := domain.ExecuteTool(commitCtx, ToolExecutionRequest{CapabilityName: personaSwitchCapabilityName, OperationID: operationID, AuthorizationActorID: g.request.AuthorizationActorID, SubjectActorID: g.request.SubjectActorID, FluctlightID: g.request.FluctlightID, ConversationID: g.request.ConversationID, EvidenceID: g.request.SourceFactID, Surface: g.request.Surface, AuthorizationPolicy: g.request.AuthorizationPolicy, AgentID: definition.ID, RunID: g.request.OperationID, Arguments: switchArguments})
	if err != nil {
		return nil, false, err
	}
	if receipt.Result.Status != "completed" {
		_ = r.Finish(ctx, "not_applied", receipt.Result.ErrorCode, receipt.ExecutionCallID)
		return message, false, nil
	}
	g.mu.Lock()
	g.switched = true
	g.mu.Unlock()
	_ = r.Finish(ctx, "applied", "", receipt.ExecutionCallID)
	adkContext, ok := adkCapabilityContext(ctx)
	if !ok || adkContext.Refresh == nil {
		return nil, false, errors.New("system_one_persona_refresh_unavailable")
	}
	// The switch is a committed effect of this turn. Settlement checks the
	// current-facts chain through the turn's receipts, so the switch must be
	// in the trace or every reply after it fails with current_facts_stale.
	if adkContext.Trace != nil {
		result := receipt.Result
		result.CallID = firstNonEmpty(result.CallID, receipt.ExecutionCallID, operationID)
		result.CapabilityName = personaSwitchCapabilityName
		adkContext.Trace.Append(CapabilityInvocation{
			CallID: result.CallID, CapabilityName: personaSwitchCapabilityName, Arguments: switchArguments,
			SourceFactID: g.request.SourceFactID,
			Metadata: InvocationMetadata{Source: "system_one", OperationID: operationID, Surface: g.request.Surface,
				AuthorizationActorID: g.request.AuthorizationActorID, SubjectActorID: g.request.SubjectActorID,
				FluctlightID: g.request.FluctlightID, ConversationID: g.request.ConversationID},
		}, result)
	}
	adkContext.Refresh.markDirty()
	return nil, true, nil
}

func systemOneRejectNativeTool(ctx context.Context, name string, arguments json.RawMessage) string {
	// System One selects recommendations and prompt disclosure, never resource rights.
	// The native invoker already resolved the installed, surface-scoped registry;
	// persona business rules are checked by the persona capability itself.
	// Installed disabled capabilities must reach ExecuteTool: it first replays
	// a durable receipt, then rejects any new work with domain_plugin_disabled.
	if selection := systemOneSelection(ctx); selection != nil && !selection.installed(name) {
		var lookup func(string) (CapabilityDefinition, bool)
		if bridge, ok := adkCapabilityContext(ctx); ok {
			if invoker, ok := bridge.Invoker.(*appADKCapabilityInvoker); ok && invoker.app != nil {
				lookup = invoker.app.capabilityRegistry().Definition
			}
		}
		return unavailableCapability(ctx, name, lookup).ErrorCode
	}
	return ""
}

func (g *systemOnePersonaAdmission) needsCheck(ctx context.Context) bool {
	if g == nil || !g.app.systemOneService().Enabled(ctx, "persona.switch") {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.evaluated
}
func consumeSystemOneCandidateStream(ctx context.Context, stream *schema.StreamReader[*schema.Message]) (*schema.Message, error) {
	defer stream.Close()
	messages := []*schema.Message{}
	bytes := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		message, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if message == nil {
			continue
		}
		bytes += len(message.Content) + len(message.ReasoningContent)
		for _, call := range message.ToolCalls {
			bytes += len(call.Function.Arguments) + len(call.Function.Name)
		}
		if bytes > 2*1024*1024 {
			return nil, errors.New("system_one_persona_proposal_too_large")
		}
		messages = append(messages, message)
	}
	if len(messages) == 0 {
		return nil, errors.New("system_one_persona_proposal_empty")
	}
	return concatEinoObservedMessages(messages...)
}

func (g *systemOnePersonaAdmission) adoptedRevision(ctx context.Context) (int, bool) {
	g.mu.Lock()
	revision := intValue(g.request.Projection.PersonalityRuntime["revision"])
	adopted := g.winner != ""
	g.mu.Unlock()
	return revision, adopted && g.app.systemOneService().Enabled(ctx, "persona.switch")
}

func (g *systemOnePersonaAdmission) nativeResult(ctx context.Context, result CapabilityResult) {
	g.mu.Lock()
	record := g.winnerRecord
	g.mu.Unlock()
	if record == nil {
		return
	}
	status := "not_applied"
	if result.Status == "completed" && stringValue(mapValue(result.Output)["disposition"]) == "applied" {
		status = "applied"
	}
	_ = record.Finish(ctx, status, result.ErrorCode, result.CallID)
}

func systemOnePersonaInstalled(definitions []CapabilityDefinition) bool {
	for _, definition := range definitions {
		if definition.Name == personaSwitchCapabilityName {
			return true
		}
	}
	return false
}

// Actions whose arguments describe a change of scene, kept whole in the
// persona.switch state because scene conditions depend on them.
var systemOnePersonaSceneActions = map[string]bool{"scene_event": true, "presence_event": true, "life.activity.advance": true}

func systemOnePersonaScene(life map[string]any) map[string]any {
	scene := map[string]any{}
	for _, key := range []string{"scene", "activity", "location", "current_time"} {
		if value, ok := life[key]; ok && value != nil && value != "" {
			scene[key] = value
		}
	}
	return scene
}
