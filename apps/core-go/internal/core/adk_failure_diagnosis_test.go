package core

import (
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestADKFailedToolAttemptsNamesStepAttemptAndCause(t *testing.T) {
	trace := &ADKCapabilityTrace{}
	reply := func(id string) CapabilityInvocation {
		return CapabilityInvocation{CallID: id, CapabilityName: conversationReplyCapabilityName}
	}
	trace.RecordModelToolCalls("model-call-2", 2, []schema.ToolCall{{ID: "reply-2"}})
	trace.Append(CapabilityInvocation{CallID: "memory-1", CapabilityName: "memory.search"}, CapabilityResult{CallID: "memory-1", CapabilityName: "memory.search", Status: "completed"})
	trace.Append(reply("reply-1"), handledCapabilityResult(reply("reply-1"), "invalid_arguments", "needs_input", map[string]any{"detail": `required field "decision" is missing`}))
	trace.Append(reply("reply-2"), failedCapabilityResultDetail(reply("reply-2"), "direct_reply_decision_invalid", false, "decision.reason must not be empty"))

	failed := adkFailedToolAttempts(trace)
	if len(failed) != 2 {
		t.Fatalf("failed attempts = %#v", failed)
	}
	first, second := failed[0], failed[1]
	if first["capability"] != conversationReplyCapabilityName || first["attempt"] != 1 || first["code"] != "invalid_arguments" || first["detail"] != `required field "decision" is missing` {
		t.Fatalf("first = %#v", first)
	}
	if second["attempt"] != 2 || second["code"] != "direct_reply_decision_invalid" || second["status"] != "failed" || second["model_call_id"] != "model-call-2" || second["model_sequence"] != uint64(2) {
		t.Fatalf("second = %#v", second)
	}
	for _, item := range failed {
		if _, ok := item["arguments"]; ok {
			t.Fatalf("summary must not carry Tool arguments: %#v", item)
		}
	}
}

func TestADKFailedToolAttemptsKeepsLatestBoundedWindow(t *testing.T) {
	trace := &ADKCapabilityTrace{}
	for index := 0; index < maxADKFailedToolAttempts+3; index++ {
		inv := CapabilityInvocation{CallID: "reply-" + string(rune('a'+index)), CapabilityName: conversationReplyCapabilityName}
		trace.Append(inv, handledCapabilityResult(inv, "invalid_arguments", "needs_input", nil))
	}
	failed := adkFailedToolAttempts(trace)
	if len(failed) != maxADKFailedToolAttempts || failed[len(failed)-1]["attempt"] != maxADKFailedToolAttempts+3 {
		t.Fatalf("window = %#v", failed)
	}
}

func TestOwnerTaskFailureDiagnosisReadsLatestFailedTerminationAndToolDetail(t *testing.T) {
	ctx, repo := isolatedCoreTestRepository(t)
	app := &App{DB: repo}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.diagnostic_events(id,event_type,severity,correlation_id,payload,created_at) VALUES
		('diag-term-old','adk.run.termination','error','turn:diag',jsonb_build_object('status','failed','stage','termination','reason','tool_progress_stalled'),now()-interval '1 minute'),
		('diag-term-ok','adk.run.termination','info','turn:diag',jsonb_build_object('status','completed','stage','termination','reason','final_message'),now()+interval '1 minute'),
		('diag-term-new','adk.run.termination','error','turn:diag',jsonb_build_object('status','failed','stage','termination','reason','direct_reply_arguments_unresolved','iterations',3,
			'failed_tool_results',jsonb_build_array(jsonb_build_object('capability','conversation.reply','attempt',3,'code','invalid_arguments','detail','required field "decision" is missing'))),now()),
		('diag-tool','adk.tool.result','warning','turn:diag',jsonb_build_object('model_call_id','diag-call','call_id','reply-3','capability','conversation.reply','status','handled','error_code','invalid_arguments','warning_code','invalid_arguments','detail','required field "decision" is missing'),now())`); err != nil {
		t.Fatal(err)
	}
	diagnosis, err := app.ownerTaskFailureDiagnosis(ctx, "turn:diag")
	if err != nil {
		t.Fatal(err)
	}
	attempts := arrayValue(diagnosis["failed_tool_results"])
	if diagnosis["reason"] != "direct_reply_arguments_unresolved" || len(attempts) != 1 || mapValue(attempts[0])["detail"] != `required field "decision" is missing` || diagnosis["at"] == "" {
		t.Fatalf("diagnosis = %#v", diagnosis)
	}
	if none, err := app.ownerTaskFailureDiagnosis(ctx, "turn:other"); err != nil || none != nil {
		t.Fatalf("unrelated correlation = %#v, %v", none, err)
	}
	run := map[string]any{"model_call_id": "diag-call", "status": "completed"}
	if err := app.decorateModelRunRounds(ctx, []map[string]any{run}); err != nil {
		t.Fatal(err)
	}
	tools := arrayValue(run["tool_summaries"])
	if len(tools) != 1 || mapValue(tools[0])["warning_code"] != "invalid_arguments" || mapValue(tools[0])["detail"] != `required field "decision" is missing` {
		t.Fatalf("tool summaries = %#v", tools)
	}
}
