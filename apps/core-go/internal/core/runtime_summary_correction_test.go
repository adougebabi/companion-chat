package core

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRuntimeSummaryCheckpointStaysInsideCurrentLineage(t *testing.T) {
	revisions := map[int]runtimeSummaryCheckpoint{
		1: {Revision: 1, PreviousRevision: 0, ToSequence: 4, Summary: "旧谱系到4"},
		// Revision 2 was an invalidation/restore with no row: the lineage breaks.
		3: {Revision: 3, PreviousRevision: 2, ToSequence: 6, Summary: "到6"},
		4: {Revision: 4, PreviousRevision: 3, ToSequence: 10, Summary: "到10"},
	}
	if got, ok := selectRuntimeSummaryCheckpoint(revisions, 4, 8); !ok || got.Revision != 3 {
		t.Fatalf("checkpoint before 8 = %#v ok=%v", got, ok)
	}
	if got, ok := selectRuntimeSummaryCheckpoint(revisions, 4, 5); ok {
		t.Fatalf("checkpoint crossed a lineage break: %#v", got)
	}
	if _, ok := selectRuntimeSummaryCheckpoint(revisions, 5, 100); ok {
		t.Fatal("restored state without a revision row reused an older lineage")
	}
	loop := map[int]runtimeSummaryCheckpoint{2: {Revision: 2, PreviousRevision: 2, ToSequence: 9, Summary: "x"}}
	if _, ok := selectRuntimeSummaryCheckpoint(loop, 2, 3); ok {
		t.Fatal("self-referencing lineage did not terminate")
	}
}

func TestRuntimeSummaryExcludesOnlyFreshCorrectedSources(t *testing.T) {
	excluded := map[string]struct{}{"message:m2": {}}
	fresh := runtimeSummaryFreshCorrections([]correctedSummaryMessage{{ID: "m2", Sequence: 2}, {ID: "m5", Sequence: 5}}, excluded)
	if len(fresh) != 1 || fresh[0].ID != "m5" {
		t.Fatalf("fresh corrections = %#v", fresh)
	}
	messages := []ConversationSummarySourceMessage{{ID: "m1", Sequence: 1}, {ID: "m2", Sequence: 2}, {ID: "m3", Sequence: 3}}
	kept := excludeRuntimeSummaryMessages(messages, excluded)
	if len(kept) != 2 || kept[0].ID != "m1" || kept[1].ID != "m3" {
		t.Fatalf("kept = %#v", kept)
	}
	if got := excludeRuntimeSummaryMessages(messages, nil); len(got) != 3 {
		t.Fatalf("empty exclusion changed the window: %#v", got)
	}
}

// PostgreSQL integration: one Memory correction must not permanently remove
// long-range context. The next assistant publication rewinds to the last valid
// checkpoint, excludes the corrected raw source and enqueues regeneration; the
// rebuilt summary then passes the correction fence.
func TestPostgresRuntimeSummaryRebuildsAfterMemoryCorrection(t *testing.T) {
	ctx, repo, owner, fid, conversation := seedConversationSummaryAuthority(t)
	seedConversationSummaryMessages(t, ctx, repo, owner, fid, conversation, 1, 12)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.conversation_runtime_summaries(owner_fluctlight_id,conversation_id,revision,covered_through,summary,source_digest,status) VALUES($1,$2,3,8,'累计到8','digest-3','active')`, fid, conversation); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		revision, previous, from, to int
		summary                      string
	}{{1, 0, 1, 4, "累计到4"}, {2, 1, 5, 6, "累计到6"}, {3, 2, 7, 8, "累计到8"}} {
		if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.conversation_runtime_summary_revisions(owner_fluctlight_id,conversation_id,revision,from_sequence,to_sequence,previous_revision,summary,source_digest,message_refs,model_id,provider_endpoint_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,'digest','[]','fixture-model','fixture-endpoint',now())`, fid, conversation, row.revision, row.from, row.to, row.previous, row.summary); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status) VALUES('rebuild-source-fact',$1,1,'conversation.turn','{"text":"我养了一只猫"}','rebuild-cause','rebuild-correlation','rebuild-key',now(),'processed')`, fid); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repo}
	command := PreparedMemoryMutation{SchemaVersion: memoryLifecycleSchemaVersion, Operation: MemoryCreate, OwnerFluctlightID: fid, OwnerActorID: owner, ActorID: fid, ConversationID: conversation, ActorRefs: []string{}, EventRefs: []string{}, EvidenceRefs: []string{"message:summary-message-5"}, Visibility: "private", OccurredAt: time.Now().UTC(), SourceFactID: "rebuild-source-fact", SemanticReason: "第5条消息的判断", IdempotencyKey: "runtime-rebuild-create", Semantic: &MemorySemanticInput{Type: "semantic", Content: "主人养了一只猫", Confidence: 0.8, Importance: 0.8}}
	command.RequestDigest = memoryCommandDigest(command)
	created := applyMemoryLifecycleTestCommand(t, ctx, app, command)
	query := ConversationSummaryQuery{AuthorizationActorID: owner, FluctlightID: fid, ConversationID: conversation, Limit: 4, MaxRunes: conversationSummaryDefaultBudget}
	if before, err := app.retrieveRuntimeSummary(ctx, query, nil); err != nil || len(before.Items) != 1 {
		t.Fatalf("baseline summary unavailable: %#v %v", before, err)
	}
	revision := created.Revision
	if _, err := app.ReviseMemory(ctx, owner, created.MemoryID, "主人养的是一只狗", &revision, []any{"owner-correction"}); err != nil {
		t.Fatal(err)
	}
	if fenced, err := app.retrieveRuntimeSummary(ctx, query, nil); err != nil || len(fenced.Items) != 0 {
		t.Fatalf("corrected summary still served: %#v %v", fenced, err)
	}
	if err := withTransaction(ctx, repo.Pool(), func(tx pgx.Tx) error {
		return app.enqueueRuntimeSummaryTx(ctx, tx, fid, conversation, "summary-message-12")
	}); err != nil {
		t.Fatal(err)
	}
	state, err := readRuntimeSummaryState(ctx, repo.Pool(), fid, conversation)
	if err != nil {
		t.Fatal(err)
	}
	if _, excluded := state.Excluded["message:summary-message-5"]; !excluded || state.Revision != 4 || state.Covered != 4 || state.Summary != "累计到4" || state.Status != "active" {
		t.Fatalf("summary was not rewound to the last valid checkpoint: %#v", state)
	}
	restored, err := app.retrieveRuntimeSummary(ctx, query, nil)
	if err != nil || len(restored.Items) != 1 || stringValue(restored.Items[0]["summary"]) != "累计到4" {
		t.Fatalf("restored checkpoint unavailable: %#v %v", restored, err)
	}
	var payload []byte
	if err := repo.Pool().QueryRow(ctx, `SELECT payload FROM public.platform_workflow_intents WHERE intent_type='conversation.summary' AND payload->>'conversation_id'=$1 AND status='pending'`, conversation).Scan(&payload); err != nil {
		t.Fatalf("regeneration was not enqueued: %v", err)
	}
	value := decodeObject(payload)
	refs := strings.Join(conversationSummarySourceRefValues(value["source_message_refs"]), ",")
	if intValue(value["from_sequence"]) != 6 || intValue(value["to_sequence"]) != 8 || intValue(value["runtime_revision"]) != 4 || intValue(value["runtime_covered"]) != 4 || strings.Contains(refs, "summary-message-5") {
		t.Fatalf("regeneration window kept the corrected source: %s", payload)
	}
	// The regenerated cumulative summary covers 8 without message 5 and is
	// no longer fenced by that correction.
	if _, err := repo.Pool().Exec(ctx, `UPDATE public.conversation_runtime_summaries SET revision=5,covered_through=8,summary='重建到8' WHERE owner_fluctlight_id=$1 AND conversation_id=$2`, fid, conversation); err != nil {
		t.Fatal(err)
	}
	rebuilt, err := app.retrieveRuntimeSummary(ctx, query, []map[string]any{{"id": "summary-message-5", "sequence": 5}, {"id": "summary-message-6", "sequence": 6}})
	if err != nil || len(rebuilt.Items) != 1 || stringValue(rebuilt.Items[0]["summary"]) != "重建到8" {
		t.Fatalf("rebuilt summary still dropped: %#v %v", rebuilt, err)
	}
	if refs := jsonString(rebuilt.Items[0]["source_message_refs"]); strings.Contains(refs, "summary-message-5") || !strings.Contains(refs, "summary-message-6") {
		t.Fatalf("summary claims to cover the excluded source: %s", refs)
	}
}
