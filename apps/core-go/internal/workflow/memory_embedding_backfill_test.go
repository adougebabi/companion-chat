package workflow

import (
	"strings"
	"testing"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
)

func TestFailedMemoryEmbeddingsAreBackfilledWithBoundedBackoff(t *testing.T) {
	if !strings.Contains(reconcileIntentQuery, "intent_type='memory.embedding'") || !strings.Contains(reconcileIntentQuery, memoryEmbeddingProviderAvailableSQL) {
		t.Fatalf("failed embeddings are not reconciled behind the provider gate: %s", reconcileIntentQuery)
	}
	if workflowIntentMaximumAttempts("memory.embedding") != 0 || workflowIntentRetryExhausted("memory.embedding", 1000) {
		t.Fatal("derived embedding backfill must not dead-letter")
	}
	if got := workflowIDReusePolicy("memory.embedding"); got != enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY {
		t.Fatalf("failed embedding workflow cannot be restarted under its stable ID: %v", got)
	}
	want := []time.Duration{5 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 80 * time.Minute, 160 * time.Minute, 320 * time.Minute, 6 * time.Hour, 6 * time.Hour}
	for attempt, expected := range want {
		if got := memoryEmbeddingRetryDelay(attempt); got != expected {
			t.Fatalf("attempt %d delay=%v want %v", attempt, got, expected)
		}
	}
	if got := memoryEmbeddingRetryDelay(1 << 20); got != memoryEmbeddingRetryMaxDelay {
		t.Fatalf("large attempt delay=%v", got)
	}
}

// PostgreSQL integration: without an embedding provider a failed embedding is
// not selected (no churn); once a provider is configured and the backoff is due
// it is selected for retry.
func TestPostgresFailedMemoryEmbeddingReconcileGate(t *testing.T) {
	ctx, app := scheduleRecoveryRepository(t)
	pool := app.DB.Pool()
	if _, err := pool.Exec(ctx, `INSERT INTO public.platform_workflow_intents(intent_id,workflow_id,task_queue,intent_type,payload,status,attempt_count) VALUES
		('memory_embedding_intent:a:0','memory_embedding:a:0','lifecycle','memory.embedding','{"memory_id":"a","revision":0}','failed',1),
		('memory_embedding_intent:b:0','memory_embedding:b:0','lifecycle','memory.embedding','{"memory_id":"b","revision":0,"provider_endpoint_id":"pinned","model_id":"m"}','failed',1)`); err != nil {
		t.Fatal(err)
	}
	selected := func() map[string]bool {
		rows, err := pool.Query(ctx, reconcileIntentQuery, 100, "")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		result := map[string]bool{}
		for rows.Next() {
			var id, workflowID, kind, status string
			var payload []byte
			var attempts int
			if err := rows.Scan(&id, &workflowID, &kind, &payload, &status, &attempts); err != nil {
				t.Fatal(err)
			}
			result[id] = true
		}
		return result
	}
	if got := selected(); got["memory_embedding_intent:a:0"] || got["memory_embedding_intent:b:0"] {
		t.Fatalf("unconfigured embedding provider churned failed intents: %#v", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status) VALUES('current','openai_compatible','http://e.invalid','s','ready'),('pinned','openai_compatible','http://p.invalid','s','failed');
		INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('embedding','current','m','embedding',4096,5,'{}')`); err != nil {
		t.Fatal(err)
	}
	if got := selected(); !got["memory_embedding_intent:a:0"] || got["memory_embedding_intent:b:0"] {
		t.Fatalf("provider gate selection = %#v", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.platform_workflow_intents SET next_attempt_at=now()+interval '1 hour' WHERE intent_id='memory_embedding_intent:a:0'`); err != nil {
		t.Fatal(err)
	}
	if got := selected(); got["memory_embedding_intent:a:0"] {
		t.Fatal("failed embedding retried before its backoff")
	}
}
