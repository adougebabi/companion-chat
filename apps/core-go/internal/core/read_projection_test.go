package core

import (
	"errors"
	"net/url"
	"runtime"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/instant"
)

func TestDetailReadProjectsExecutionSnapshotsAndRetainsOwnerAudit(t *testing.T) {
	ctx, repo := isolatedCoreTestRepository(t)
	owner, fid := "read-projection-owner", "read-projection-role"
	seedLifeContextFluctlight(t, ctx, repo, owner, fid)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','rev')`, owner); err != nil {
		t.Fatal(err)
	}
	// The heavy text is synthetic and generated in PostgreSQL, never loaded by
	// the fixture. Ordinary reads must not pay for unrelated execution context.
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.cognition_wakeups(id,fluctlight_id,cycle,attention,thought,desire,agency,action_type,result,status)
		SELECT 'read-projection-wake-'||n,$1,n,'{}','{}','{}','{}','agent.none',jsonb_build_object('status','completed','reason','wait',
		'capability_invocations',jsonb_build_array(jsonb_build_object('capability_name','memory.recall','context_snapshot',jsonb_build_object('source',repeat('SYNTHETIC_EXECUTION_SNAPSHOT ',32768)))),
		'capability_results',jsonb_build_array(jsonb_build_object('capability_name','memory.recall','status','completed','output',jsonb_build_object('found',true))),
		'original_number',9007199254740993::bigint),'completed' FROM generate_series(1,32) n`, fid); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := repo.Pool().QueryRow(ctx, `SELECT md5(result::text) FROM public.cognition_wakeups WHERE id='read-projection-wake-1'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t, repo, nil)
	detail, err := app.FluctlightDetail(ctx, owner, fid)
	if err != nil {
		t.Fatal(err)
	}
	wakes := arrayValue(detail["wake_ups"])
	if len(wakes) != 32 {
		t.Fatalf("history membership changed: %d", len(wakes))
	}
	for _, raw := range wakes {
		row := mapValue(raw)
		result := mapValue(row["result"])
		if _, exists := result["capability_invocations"]; exists {
			t.Fatal("ordinary detail loaded complete execution snapshots")
		}
		if result["reason"] != "wait" || len(arrayValue(result["capability_results"])) != 1 || jsonString(result["original_number"]) != "9007199254740993" {
			t.Fatal("projection changed retained result fields")
		}
	}
	wire, err := instant.Marshal(detail)
	if err != nil || len(wire) > 1<<20 {
		t.Fatalf("ordinary detail grew with unused snapshots: bytes=%d err=%v", len(wire), err)
	}
	t.Run("sidebar", func(t *testing.T) {
		assertProjectionReadAllocations(t, func() {
			sidebar, err := app.BrowserSidebar(ctx, owner, fid)
			if err != nil || sidebar["goal_ids"] == nil || sidebar["memory_ids"] == nil {
				t.Fatalf("sidebar unavailable: %v", err)
			}
		})
		if _, err := app.BrowserSidebar(ctx, "another-owner", fid); !errors.Is(err, ErrNotFound) {
			t.Fatalf("sidebar crossed Owner boundary: %v", err)
		}
	})
	app.DiagnosticDebugReadEnabled = true
	seedLifeContextFluctlight(t, ctx, repo, "foreign-audit-owner", "foreign-audit-role")
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.cognition_wakeups(id,fluctlight_id,cycle,attention,thought,desire,agency,action_type,result,status)
		VALUES('foreign-audit-wake','foreign-audit-role',1,'{}','{}','{}','{}','agent.none','{"private":"FOREIGN_AUDIT"}','completed')`); err != nil {
		t.Fatal(err)
	}
	_, err = app.OwnerDiagnosticRecord(ctx, owner, "wakeups", diagnosticRecordRef("wakeups", "foreign-audit-wake"))
	var unavailable *SurfaceError
	if !errors.As(err, &unavailable) || unavailable.Status != 404 || unavailable.Code != "diagnostic_record_unavailable" {
		t.Fatalf("valid Owner read a foreign instance audit: %v", err)
	}
	if _, err := app.OwnerDiagnosticRecords(ctx, owner, "wakeups", url.Values{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("domain execution audits became a bulk diagnostic dataset: %v", err)
	}
	record, err := app.OwnerDiagnosticRecord(ctx, owner, "wakeups", diagnosticRecordRef("wakeups", "read-projection-wake-1"))
	if err != nil {
		t.Fatal(err)
	}
	original := mapValue(mapValue(record["data"])["result"])
	calls := arrayValue(original["capability_invocations"])
	if len(calls) != 1 || len(stringValue(mapValue(mapValue(calls[0])["context_snapshot"])["source"])) < 800000 {
		t.Fatal("owner audit lost the original execution snapshot")
	}
	if _, err := app.OwnerDiagnosticRecord(ctx, "another-owner", "wakeups", diagnosticRecordRef("wakeups", "read-projection-wake-1")); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("raw audit crossed Owner boundary: %v", err)
	}
	app.DiagnosticDebugReadEnabled = false
	if _, err := app.OwnerDiagnosticRecord(ctx, owner, "wakeups", diagnosticRecordRef("wakeups", "read-projection-wake-1")); err == nil {
		t.Fatal("raw audit bypassed diagnostic debug-read gate")
	}
	var after string
	if err := repo.Pool().QueryRow(ctx, `SELECT md5(result::text) FROM public.cognition_wakeups WHERE id='read-projection-wake-1'`).Scan(&after); err != nil || before != after {
		t.Fatalf("read changed stored audit: %v", err)
	}
	t.Logf("detail bytes=%d wakeups=%d; full Owner audit and stored digest retained", len(wire), len(wakes))
}

func TestHistoryAndTaskReadsDoNotLoadUnrelatedExecutionContext(t *testing.T) {
	ctx, repo, app, owner, fid, conversation := durableReplyFixture(t, "read-projection-history")
	accepted, err := app.AcceptTurn(ctx, owner, conversation, map[string]any{"fluctlight_id": fid, "text": "original message", "turn_id": "read-projection-turn", "idempotency_key": "read-projection-turn"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',error_code='agent_final_contract_invalid',
		payload=payload||jsonb_build_object('unused_context',repeat('x',4194304),'agent_partial',jsonb_build_object('capability_results',jsonb_build_array(jsonb_build_object('capability_name','memory.recall','status','completed','output',repeat('y',4194304))))) WHERE id=$1`, accepted.InboxID); err != nil {
		t.Fatal(err)
	}
	intent := "cognition_intent:" + accepted.InboxID
	if _, err := repo.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='failed',completed_at=now(),payload=payload||jsonb_build_object('unused_context',repeat('z',4194304)) WHERE intent_id=$1`, intent); err != nil {
		t.Fatal(err)
	}
	t.Run("history", func(t *testing.T) {
		assertProjectionReadAllocations(t, func() {
			page, err := repo.History(ctx, conversation, owner, nil, 50)
			if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "original message" || !page.Messages[0].TurnRetryable {
				t.Fatalf("history or retry semantics changed: %v", err)
			}
		})
	})
	t.Run("task", func(t *testing.T) {
		assertProjectionReadAllocations(t, func() {
			task, err := app.OwnerTask(ctx, owner, intent)
			if err != nil || task["status"] != "failed" || task["fluctlight_id"] != fid || task["correlation_id"] != "turn:read-projection-turn" {
				t.Fatalf("task projection changed: %v", err)
			}
		})
	})
	for _, test := range []struct {
		name            string
		result, partial any
		retryable       bool
	}{
		{"result-object", map[string]any{"committed": true}, nil, false},
		{"empty-object", map[string]any{}, nil, true},
		{"legacy-result-array", []any{"legacy"}, map[string]any{"capability_results": "legacy"}, true},
		{"legacy-partial-array", "legacy", []any{}, true},
		{"mixed-partial-results", nil, map[string]any{"capability_results": []any{nil, 3, map[string]any{"capability_name": "unknown_tool", "status": "completed"}}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := repo.Pool().Exec(ctx, `UPDATE public.cognition_inbox SET payload=payload||$2::jsonb WHERE id=$1`, accepted.InboxID, jsonBytes(map[string]any{"agent_result": test.result, "agent_partial": test.partial})); err != nil {
				t.Fatal(err)
			}
			page, err := repo.History(ctx, conversation, owner, nil, 50)
			if err != nil || len(page.Messages) != 1 || page.Messages[0].TurnRetryable != test.retryable {
				t.Fatalf("legacy JSON changed retry eligibility: %v", err)
			}
		})
	}
	// The full diagnostic record remains opt-in and complete.
	app.DiagnosticDebugReadEnabled = true
	page, err := app.OwnerDiagnosticRecords(ctx, owner, "workflow-intents", url.Values{"intentId": {intent}})
	if err != nil || len(arrayValue(page["items"])) != 1 {
		t.Fatal("full workflow diagnostic unavailable", err)
	}
	data := mapValue(mapValue(arrayValue(page["items"])[0])["data"])
	if len(stringValue(mapValue(data["payload"])["unused_context"])) != 4194304 {
		t.Fatal("ordinary read optimization changed full workflow audit")
	}
}

func TestModelRoundDecorationDoesNotLoadArgumentsOrPromptContext(t *testing.T) {
	ctx, repo := isolatedCoreTestRepository(t)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.diagnostic_events(id,event_type,severity,correlation_id,payload)
		VALUES('read-projection-model-input','adk.model.input','info','read-projection-model',jsonb_build_object('model_call_id','projection-call','sequence',2,'prompt_slots',repeat('p',4194304))),
		('read-projection-tool-result','adk.tool.result','info','read-projection-model',jsonb_build_object('model_call_id','projection-call','call_id','projection-tool','capability','memory.recall','status','completed','arguments',repeat('a',4194304)))`); err != nil {
		t.Fatal(err)
	}
	run := map[string]any{"model_call_id": "projection-call", "status": "completed"}
	assertProjectionReadAllocations(t, func() {
		if err := (&App{DB: repo}).decorateModelRunRounds(ctx, []map[string]any{run}); err != nil {
			t.Fatal(err)
		}
	})
	tools := arrayValue(run["tool_summaries"])
	if intValue(run["sequence"]) != 2 || len(tools) != 1 || mapValue(tools[0])["capability"] != "memory.recall" {
		t.Fatal("round decoration lost phase or tool summary")
	}
}

func TestOrdinaryModelRunsReadProjectsMetricsAndRetainsFullAudit(t *testing.T) {
	ctx, repo := isolatedCoreTestRepository(t)
	owner, fid := "read-metrics-owner", "read-metrics-role"
	seedLifeContextFluctlight(t, ctx, repo, owner, fid)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','rev')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.diagnostic_model_runs(id,role,binding_role,scenario,model_id,prompt,response,status,correlation_id,metrics)
		VALUES('read-projection-model','cognitive_assessment','generic_llm','cognitive_assessment','test-model','{"text":"original prompt"}','{"text":"original response"}','completed','read-projection-model',
		jsonb_build_object('run_id','read-logical-run','provider_attempt_id','legacy','tools',jsonb_build_array('memory.recall'),'prompt_trace',repeat('m',4194304)))`); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repo, DiagnosticDebugReadEnabled: true}
	assertProjectionReadAllocations(t, func() {
		runs, err := app.modelRunsFiltered(ctx, owner, 10, "read-projection-model", "")
		if err != nil || len(runs) != 1 || runs[0]["logical_run_id"] != "read-logical-run" || mapValue(runs[0]["prompt"])["text"] != "original prompt" || mapValue(runs[0]["response"])["text"] != "original response" {
			t.Fatalf("ordinary model run projection changed: %v", err)
		}
	})
	full, err := app.OwnerDiagnosticRecord(ctx, owner, "model-runs", diagnosticRecordRef("model-runs", "read-projection-model"))
	if err != nil || len(stringValue(mapValue(mapValue(full["data"])["metrics"])["prompt_trace"])) != 4194304 {
		t.Fatal("full Owner model metrics lost original text", err)
	}
}

func assertProjectionReadAllocations(t *testing.T, read func()) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	read()
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	// Each fixture contains at least 4 MiB of irrelevant data. The query must
	// exclude it, rather than transferring and discarding it in Go.
	if allocated >= 4<<20 {
		t.Fatalf("read allocated %d bytes for a small projection with unrelated multi-MiB context", allocated)
	}
	t.Logf("read allocated %d bytes", allocated)
}
