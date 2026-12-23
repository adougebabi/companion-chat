package core

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// A chat turn whose model repeats already failed side-action arguments must
// still answer: the repeat is a no-effect tool result and the next physical
// request is narrowed to the reply Tool instead of failing the whole turn.
func TestChatRepeatedFailedActionReturnsResultAndForcesReply(t *testing.T) {
	app := &App{}
	registry := app.capabilityRegistry()
	app.Capabilities = registry
	publish, ok := registry.Definition("moment.publish")
	if !ok {
		t.Fatal("moment.publish is not installed")
	}
	selection := &systemOneRunSelection{original: []CapabilityDefinition{publish}, loaded: map[string]bool{"moment.publish": true}}
	ctx := withCapabilityRunRegistry(context.Background(), registry)
	ctx = context.WithValue(ctx, systemOneRunSelectionKey{}, selection)
	trace := &ADKCapabilityTrace{}
	args := `{"text":"同一条动态"}`
	trace.Append(CapabilityInvocation{CallID: "first", CapabilityName: "moment.publish", Arguments: []byte(args)},
		CapabilityResult{CallID: "first", CapabilityName: "moment.publish", Status: "failed", Output: map[string]any{"effect_applied": false, "retry_same_arguments": false}})
	trace.RecordModelToolCalls("provider-test", 2, []schema.ToolCall{{ID: "repeat", Function: schema.FunctionCall{Name: "moment.publish", Arguments: args}}})
	invoker := newAppADKCapabilityInvokerForContext(ctx, app, ADKCapabilityRequest{AuthorizationActorID: "owner", FluctlightID: "self", OperationID: "run", Surface: CapabilitySurfaceConversation}, trace).(*appADKCapabilityInvoker)
	ctx = withADKCapabilityContext(ctx, invoker, trace, nil)
	result, err := invoker.ExecuteWithID(ctx, "repeat", "moment.publish", args)
	if err != nil {
		t.Fatalf("stalled chat action failed the turn: %v", err)
	}
	receipt, found := trace.FindResult("repeat")
	if !found || receipt.Status != "handled" || stringValue(mapValue(receipt.Output)["warning_code"]) != chatToolProgressStalledCode || !strings.Contains(result, conversationReplyCapabilityName) {
		t.Fatalf("stalled result=%s receipt=%#v", result, receipt)
	}
	decision, err := (conversationPublicationPhysicalRequestPolicy{}).DecidePhysicalModelRequest(ctx)
	if err != nil || decision.ToolChoice != schema.ToolChoiceForced || len(decision.AllowedToolNames) != 1 || decision.AllowedToolNames[0] != conversationReplyCapabilityName {
		t.Fatalf("next request was not forced to reply: %#v %v", decision, err)
	}
	trace.Append(CapabilityInvocation{CallID: "reply", CapabilityName: conversationReplyCapabilityName}, CapabilityResult{CallID: "reply", CapabilityName: conversationReplyCapabilityName, Status: "handled", Output: map[string]any{"warning_code": "invalid_arguments"}})
	if conversationReplyAfterStall(trace) {
		t.Fatal("reply attempt did not clear the stalled-action narrowing")
	}
}
