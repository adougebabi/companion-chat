package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// T-388: chat sediments memories, and retrieval lets vectors matter.

func TestConversationSegmentSedimentsMemoriesAndQueuesEmbedding(t *testing.T) {
	ctx, repository, ownerID, fluctlightID, conversationID := seedConversationSummaryAuthority(t)
	seedConversationSummaryMessages(t, ctx, repository, ownerID, fluctlightID, conversationID, 1, 4)
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(zone).AddDate(0, 0, -2)
	base := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, zone).UTC()
	for sequence := 1; sequence <= 4; sequence++ {
		if _, err := repository.Pool().Exec(ctx, `UPDATE public.conversation_messages SET created_at=$2 WHERE id=$1`, "summary-message-"+numberString(sequence, 0), base.Add(time.Duration(sequence)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES('sediment-provider','openai_compatible','http://sediment.invalid','sediment-secret','ready',now())`,
		`INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('reflection','sediment-provider','sediment-model','structured_output',4096,10,'{}')`,
		`INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('embedding','sediment-provider','sediment-embedding','embedding',4096,10,'{}')`,
	} {
		if _, err := repository.Pool().Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var prompt string
	providerHTTP := &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(request.Body)
		prompt = string(body)
		value := map[string]any{
			"schema_version": conversationSegmentSchemaVersion, "summary": "用户说起自己在杭州上班，最近在学做汤。", "ending_state": "用户去做饭了",
			"open_threads": []any{}, "core_events": []any{"用户分享近况"},
			"memories": []any{
				map[string]any{"type": "semantic", "content": "用户在杭州上班", "importance": 0.7},
				map[string]any{"type": "episodic", "content": "用户最近在学做汤，第一次做咸了", "importance": 0.5},
			},
		}
		response := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": jsonString(value)}}}}
		return embeddingHTTPResponse(request, http.StatusOK, string(jsonBytes(response))), nil
	})}
	app := &App{DB: repository, Provider: &ProviderClient{DB: repository, HTTP: providerHTTP}}
	if err := withTransaction(ctx, repository.Pool(), func(tx pgx.Tx) error {
		return app.enqueueConversationSegmentTx(ctx, tx, fluctlightID, conversationID, false)
	}); err != nil {
		t.Fatal(err)
	}
	var intentID string
	if err := repository.Pool().QueryRow(ctx, `SELECT intent_id FROM public.platform_workflow_intents WHERE intent_type='conversation.segment' AND status='pending'`).Scan(&intentID); err != nil {
		t.Fatal(err)
	}
	segment, err := app.ProcessConversationSegmentIntent(ctx, intentID)
	if err != nil || segment["status"] != "active" {
		t.Fatalf("segment=%#v err=%v", segment, err)
	}
	if !strings.Contains(prompt, "memories") {
		t.Fatal("segment prompt does not ask for memories")
	}
	ids, _ := segment["memory_ids"].([]string)
	if len(ids) != 2 {
		t.Fatalf("segment settled without sedimenting its memories: %#v", segment)
	}
	var summaryID string
	if err := repository.Pool().QueryRow(ctx, `SELECT id FROM public.conversation_summaries WHERE status='active'`).Scan(&summaryID); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		var content, conversation string
		var evidence []byte
		var embeddingIntents int
		if err := repository.Pool().QueryRow(ctx, `SELECT m.content,COALESCE(m.conversation_id,''),m.evidence_refs,
			(SELECT count(*) FROM public.platform_workflow_intents WHERE intent_type='memory.embedding' AND payload->>'memory_id'=m.id)
			FROM public.memories m WHERE m.id=$1 AND m.owner_fluctlight_id=$2 AND m.status='active'`, id, fluctlightID).Scan(&content, &conversation, &evidence, &embeddingIntents); err != nil {
			t.Fatal(err)
		}
		if conversation != conversationID || !strings.Contains(string(evidence), "conversation_summary:"+summaryID) || embeddingIntents != 1 {
			t.Fatalf("memory %s content=%q conversation=%q evidence=%s embedding intents=%d", id, content, conversation, evidence, embeddingIntents)
		}
	}
	// The sedimented memory is retrievable in a later chat turn.
	plan, err := buildMemoryQueryPlan(MemoryForConversation, []string{ownerID}, MemoryConversationExact, conversationID, nil, "default", []MemoryQueryCue{{Kind: "current_input", Text: "杭州"}}, 6, 0)
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil || len(result.Items) == 0 || stringValue(result.Items[0]["content"]) != "用户在杭州上班" {
		t.Fatalf("sedimented memory not retrievable: %#v err=%v", result.Items, err)
	}
}

type semanticRecallFixture struct {
	ctx          context.Context
	repository   *PostgresRepository
	app          *App
	ownerID      string
	fluctlightID string
	endpointID   string
}

func seedSemanticRecallFixture(t *testing.T, prefix string) semanticRecallFixture {
	t.Helper()
	ctx, repository := isolatedCoreTestRepository(t)
	f := semanticRecallFixture{ctx: ctx, repository: repository, ownerID: prefix + "-owner", fluctlightID: prefix + "-fluctlight", endpointID: prefix + "-endpoint"}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://recall.invalid','recall-secret','ready',now())`, []any{f.endpointID}},
		{`INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('embedding',$1,'recall-model','embedding',4096,5,'{}')`, []any{f.endpointID}},
		{`INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active')`, []any{f.ownerID, f.fluctlightID}},
		{`INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, []any{f.fluctlightID, f.ownerID}},
	} {
		if _, err := repository.Pool().Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	f.app = &App{DB: repository, Provider: &ProviderClient{DB: repository, HTTP: &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		// The query "我的猫" embeds to [1,0].
		return embeddingHTTPResponse(request, http.StatusOK, `{"data":[{"embedding":[1,0]}]}`), nil
	})}}}
	return f
}

func (f semanticRecallFixture) memory(t *testing.T, key, content string, importance float64, vector string) string {
	t.Helper()
	semantic := &MemorySemanticInput{Type: "semantic", Content: content, Confidence: 0.8, Importance: importance, EmotionalSignificance: 0.1}
	command := memoryLifecycleTestCommand(MemoryCreate, key, semantic, nil, nil)
	command.OwnerFluctlightID, command.OwnerActorID, command.ActorID = f.fluctlightID, f.ownerID, f.ownerID
	command.RequestDigest = memoryCommandDigest(command)
	id := applyMemoryLifecycleTestCommand(t, f.ctx, f.app, command).MemoryID
	if _, err := f.repository.Pool().Exec(f.ctx, `INSERT INTO public.memory_embeddings(id,memory_id,memory_revision,provider_endpoint_id,model_id,dimensions,embedding,embedding_vector,status,embedded_at) VALUES($1,$2,0,$3,'recall-model',2,$4::jsonb,$4::text::vector,'ready',now())`, "embedding-"+id, id, f.endpointID, vector); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f semanticRecallFixture) plan(t *testing.T, candidateLimit int) MemoryQueryPlan {
	t.Helper()
	plan, err := buildMemoryQueryPlan(MemoryForConversation, []string{f.ownerID}, MemoryConversationGlobalOnly, "", nil, "default", buildProjectionMemoryCues(MemoryForConversation, nil, "我的猫", nil, nil, nil, nil, nil, nil, nil, nil), 5, 0)
	if err != nil || plan.Mode != "semantic_hybrid" {
		t.Fatalf("plan=%#v err=%v", plan, err)
	}
	if candidateLimit > 0 {
		plan.CandidateLimit = candidateLimit
	}
	return plan
}

func TestMemoryRetrievalRecallsSemanticallyCloseMemoryWithoutWordOverlap(t *testing.T) {
	f := seedSemanticRecallFixture(t, "semantic-recall")
	// Several memories share the query's words but are about something else;
	// they fill the lexical candidate window.
	for _, key := range []string{"a", "b", "c", "d"} {
		f.memory(t, "word-"+key, "我的猫砂盆要换了 "+key, 0.9, "[0,1]")
	}
	near := f.memory(t, "pet", "毛茸茸的宠物在窗台晒太阳", 0.1, "[0.95,0.05]")
	result, err := f.app.retrieveMemoryWithPlan(f.ctx, f.ownerID, f.fluctlightID, f.plan(t, 3))
	if err != nil {
		t.Fatal(err)
	}
	if result.Trace.EmbeddingDisposition != "applied" || result.Trace.VectorRecallCount < 1 {
		t.Fatalf("vector recall did not run: %#v", result.Trace)
	}
	if len(result.Items) == 0 || stringValue(result.Items[0]["id"]) != near {
		t.Fatalf("memory with no literal overlap but close meaning was not recalled first: %#v", result.Trace.Ranking)
	}
	for _, rank := range result.Trace.Ranking {
		if rank.MemoryID == near && (rank.Components["vector_recall"] != 1 || rank.Components["lexical_overlap"] != 0) {
			t.Fatalf("near memory components=%v", rank.Components)
		}
	}
}

func TestMemoryLexicalOverlapIsCappedBelowVectorSimilarity(t *testing.T) {
	if got := memoryLexicalScore(4.5, 12); got != memoryLexicalScoreCap {
		t.Fatalf("lexical score=%v, want capped at %v", got, memoryLexicalScoreCap)
	}
	if got := memoryLexicalScore(0, 1); got <= 0 || got >= memoryLexicalScoreCap {
		t.Fatalf("one matched token score=%v", got)
	}
	if memoryLexicalScoreCap >= memoryVectorWeight*0.9 {
		t.Fatal("a capped literal match must not beat a close vector")
	}
	f := seedSemanticRecallFixture(t, "lexical-cap")
	// Same importance; one repeats every query word, one only means the same.
	wordy := f.memory(t, "wordy", "我的猫 我的猫 我的 猫 猫猫 我的猫咪", 0.5, "[0,1]")
	meaning := f.memory(t, "meaning", "家里那只橘色的小家伙很黏人", 0.5, "[0.98,0.02]")
	result, err := f.app.retrieveMemoryWithPlan(f.ctx, f.ownerID, f.fluctlightID, f.plan(t, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) < 2 || stringValue(result.Items[0]["id"]) != meaning {
		t.Fatalf("literal overlap outranked vector similarity: %#v", result.Trace.Ranking)
	}
	for _, rank := range result.Trace.Ranking {
		if rank.MemoryID == wordy && rank.Components["lexical_score"] > memoryLexicalScoreCap {
			t.Fatalf("lexical score not capped: %v", rank.Components)
		}
	}
}
