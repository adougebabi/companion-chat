package core

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAutomaticMemoryCuesEmbedOnlyTheCurrentUserText(t *testing.T) {
	recent := make([]map[string]any, 0, 20)
	active := make([]map[string]any, 0, 20)
	for index := 0; index < 20; index++ {
		recent = append(recent, map[string]any{"kind": "user", "text": strings.Repeat(fmt.Sprintf("recent-%d ", index), 200)})
		active = append(active, map[string]any{"content": strings.Repeat(fmt.Sprintf("active-%d ", index), 200)})
	}
	base := []MemoryQueryCue{{Kind: "fact", Text: "private base fact", AllowEmbedding: true}}
	cues := buildProjectionMemoryCues(MemoryForConversation, base, "我还记得你喜欢的猫吗", map[string]any{"scene": "书房"}, map[string]any{"mood": "平静"}, recent, active, nil, nil, nil, nil)
	plan, err := buildMemoryQueryPlan(MemoryForConversation, []string{"owner"}, MemoryConversationExact, "conversation", nil, "default", cues, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "semantic_hybrid" || plan.EmbeddingQuery != "我还记得你喜欢的猫吗" {
		t.Fatalf("current user text did not drive semantic retrieval: tokens=%d plan=%#v", EstimatePromptTokens(plan.Query), plan)
	}
	for _, private := range []string{"private base fact", "recent-", "active-", "书房", "平静"} {
		if strings.Contains(plan.EmbeddingQuery, private) {
			t.Fatalf("private cue %q crossed embedding boundary: %q", private, plan.EmbeddingQuery)
		}
	}
	for _, cue := range plan.Cues {
		if cue.AllowEmbedding && cue.Kind != "current_message" {
			t.Fatalf("non-current cue allowed embedding: %#v", cue)
		}
	}
	empty := buildProjectionMemoryCues(MemoryForConversation, nil, "  ", nil, nil, recent, nil, nil, nil, nil, nil)
	plan, err = buildMemoryQueryPlan(MemoryForConversation, []string{"owner"}, MemoryConversationExact, "conversation", nil, "default", empty, 12, 2400)
	if err != nil || plan.EmbeddingQuery != "" || plan.Mode != "lexical_salience" {
		t.Fatalf("empty current text enabled embedding: %#v err=%v", plan, err)
	}
}

func TestMemorySearchTokensMatchChineseKeywords(t *testing.T) {
	tokens := uniqueMemoryQueryTokens(memorySearchTokens("猫"))
	if len(tokens) != 1 || tokens[0] != "猫" {
		t.Fatalf("single CJK keyword dropped: %#v", tokens)
	}
	content := strings.ToLower("我喜欢猫，也喜欢 Telescope")
	matched := func(query string) int {
		count := 0
		for _, token := range uniqueMemoryQueryTokens(memorySearchTokens(query)) {
			if strings.Contains(content, token) {
				count++
			}
		}
		return count
	}
	if matched("猫") != 1 || matched("你喜欢什么") < 1 || matched("telescope") != 1 {
		t.Fatalf("CJK overlap: 猫=%d 你喜欢什么=%d telescope=%d", matched("猫"), matched("你喜欢什么"), matched("telescope"))
	}
	if matched("狗") != 0 || matched("今天天气") != 0 {
		t.Fatal("unrelated Chinese query matched")
	}
	for _, token := range memorySearchTokens("我的猫") {
		if token == "我" || token == "的" {
			t.Fatalf("common single characters inflate overlap: %#v", memorySearchTokens("我的猫"))
		}
	}
}

func TestMemoryQueryVectorLiteralRejectsUnusableVectors(t *testing.T) {
	if literal, ok := memoryQueryVectorLiteral([]float64{1, 0.25, -3e-7}); !ok || literal != "[1,0.25,-3e-07]" {
		t.Fatalf("literal=%q ok=%v", literal, ok)
	}
	for _, vector := range [][]float64{nil, {0, 0}, {1, math.NaN()}, {math.Inf(1)}} {
		if _, ok := memoryQueryVectorLiteral(vector); ok {
			t.Fatalf("accepted unusable query vector %#v", vector)
		}
	}
}

func TestMemoryRetrievalFallsBackToLexicalWithoutEmbeddingProvider(t *testing.T) {
	trace := MemoryRetrievalTrace{}
	if got := (&App{}).memoryVectorSimilarities(context.Background(), "猫", []string{"memory-1"}, &trace); got != nil || trace.FallbackReason != "embedding_provider_unavailable" {
		t.Fatalf("similarities=%#v trace=%#v", got, trace)
	}
}

// PostgreSQL integration: the semantic path must use embedding_vector of the
// current revision, skip incompatible dimensions, and never call the embedding
// Provider when no candidate has a ready vector.
func TestPostgresSemanticMemoryRetrievalUsesEmbeddingVector(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, endpointID := "semantic-owner", "semantic-fluctlight", "semantic-endpoint"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://semantic.invalid','semantic-secret','ready',now())`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('embedding',$1,'semantic-model','embedding',4096,5,'{}')`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active')`, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, fluctlightID, ownerID); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repository}
	create := func(key, content string) string {
		semantic := &MemorySemanticInput{Type: "semantic", Content: content, Confidence: 0.8, Importance: 0.5, EmotionalSignificance: 0.1}
		command := memoryLifecycleTestCommand(MemoryCreate, key, semantic, nil, nil)
		command.OwnerFluctlightID, command.OwnerActorID, command.ActorID = fluctlightID, ownerID, ownerID
		command.RequestDigest = memoryCommandDigest(command)
		return applyMemoryLifecycleTestCommand(t, ctx, app, command).MemoryID
	}
	near, far, wrongDims := create("semantic-near", "毛茸茸的宠物在窗台晒太阳"), create("semantic-far", "季度财务报表"), create("semantic-dims", "另一条记忆")
	calls := 0
	app.Provider = &ProviderClient{DB: repository, HTTP: &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		return embeddingHTTPResponse(request, http.StatusOK, `{"data":[{"embedding":[1,0]}]}`), nil
	})}}
	plan, err := buildMemoryQueryPlan(MemoryForConversation, []string{ownerID}, MemoryConversationGlobalOnly, "", nil, "default", buildProjectionMemoryCues(MemoryForConversation, nil, "我的猫", nil, nil, nil, nil, nil, nil, nil, nil), 12, 2400)
	if err != nil || plan.Mode != "semantic_hybrid" {
		t.Fatalf("plan=%#v err=%v", plan, err)
	}
	result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || result.Trace.FallbackReason != "vector_missing" || result.Trace.EmbeddingDisposition != "fallback" || len(result.Items) != 3 {
		t.Fatalf("missing vectors must fall back before Provider egress: calls=%d trace=%#v", calls, result.Trace)
	}
	for id, vector := range map[string]string{near: "[0.9,0.1]", far: "[0,1]", wrongDims: "[1,0,0]"} {
		dims := strings.Count(vector, ",") + 1
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.memory_embeddings(id,memory_id,memory_revision,provider_endpoint_id,model_id,dimensions,embedding,embedding_vector,status,embedded_at) VALUES($1,$2,0,$3,'semantic-model',$4,$5::jsonb,$6::text::vector,'ready',now())`, "embedding-"+id, id, endpointID, dims, vector, vector); err != nil {
			t.Fatal(err)
		}
	}
	result, err = app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.Trace.EmbeddingDisposition != "applied" || result.Trace.VectorCandidateCount != 2 || result.Trace.FallbackReason != "partial_vector_incompatible" {
		t.Fatalf("semantic retrieval calls=%d trace=%#v", calls, result.Trace)
	}
	if stringValue(result.Items[0]["id"]) != near {
		t.Fatalf("nearest vector was not ranked first: %#v", result.Trace.Ranking)
	}
	for _, rank := range result.Trace.Ranking {
		similarity, scored := rank.Components["vector_similarity"]
		switch rank.MemoryID {
		case near:
			if !scored || similarity < 0.99 {
				t.Fatalf("near similarity=%v", similarity)
			}
		case far:
			if !scored || similarity > 0.01 {
				t.Fatalf("far similarity=%v", similarity)
			}
		case wrongDims:
			if scored {
				t.Fatal("dimension-mismatched vector was compared")
			}
		}
	}
}

// PostgreSQL integration: Chinese keywords are found inside unspaced sentences.
func TestPostgresMemoryRetrievalMatchesChineseKeywords(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID := "cjk-owner", "cjk-fluctlight"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active')`, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, fluctlightID, ownerID); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repository}
	ids := map[string]string{}
	for key, content := range map[string]string{"cat": "我喜欢猫", "report": "明天要交季度报告", "dog": "邻居家养了一只狗"} {
		semantic := &MemorySemanticInput{Type: "semantic", Content: content, Confidence: 0.8, Importance: 0.5, EmotionalSignificance: 0.1}
		command := memoryLifecycleTestCommand(MemoryCreate, "cjk-"+key, semantic, nil, nil)
		command.OwnerFluctlightID, command.OwnerActorID, command.ActorID = fluctlightID, ownerID, ownerID
		command.RequestDigest = memoryCommandDigest(command)
		ids[key] = applyMemoryLifecycleTestCommand(t, ctx, app, command).MemoryID
	}
	var matches bool
	if err := repository.Pool().QueryRow(ctx, `SELECT search_document @@ to_tsquery('simple','猫') FROM public.memories WHERE id=$1`, ids["cat"]).Scan(&matches); err != nil || !matches {
		t.Fatalf("stored search document does not contain the Chinese keyword: %v", err)
	}
	for query, want := range map[string]string{"猫": "cat", "你还喜欢猫吗": "cat", "报告写完了吗": "report"} {
		plan, err := buildMemoryQueryPlan(MemoryForNativeCognition, []string{ownerID}, MemoryConversationGlobalOnly, "", nil, "default", []MemoryQueryCue{{Kind: "current", Text: query}}, 12, 2400)
		if err != nil {
			t.Fatal(err)
		}
		result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Items) == 0 || stringValue(result.Items[0]["id"]) != ids[want] || result.Trace.Ranking[0].Components["fts_rank"] <= 0 {
			t.Fatalf("query %q ranked %#v", query, result.Trace.Ranking)
		}
	}
}

func TestMemoryQueryScoringDoesNotAmplifyDuplicateTokens(t *testing.T) {
	got := uniqueMemoryQueryTokens([]string{"sleep", "sleep", "睡眠", "sleep", "睡眠"})
	if len(got) != 2 || got[0] != "sleep" || got[1] != "睡眠" {
		t.Fatalf("unique memory query tokens = %#v", got)
	}
}

func TestConversationMemoryCuesFollowTheTurnInsteadOfFoundationMetadata(t *testing.T) {
	cues := buildProjectionMemoryCues(
		MemoryForConversation, nil, "剪假发",
		map[string]any{"scene": "工作室", "activity": "剪假发"},
		map[string]any{"mood": map[string]any{"label": "专注"}, "drives": []any{map[string]any{"key": "rest"}}},
		[]map[string]any{{"kind": "user", "text": "继续刚才的发型"}},
		[]map[string]any{{"content": "明早七点赶飞机"}}, nil, nil, nil, nil,
	)
	encoded := jsonString(cues)
	if !strings.Contains(encoded, "剪假发") || !strings.Contains(encoded, "继续刚才的发型") {
		t.Fatalf("conversation cues lost turn context: %s", encoded)
	}
	for _, forbidden := range []string{"life_scene", "current_state_mood", "current_state_drives", "工作室", "专注"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("conversation cue leaked broad foundation field %q: %s", forbidden, encoded)
		}
	}
}

func TestConversationProjectionUsesSmallMemoryWindow(t *testing.T) {
	if got := projectionMemoryResultLimit(MemoryForConversation); got >= 12 {
		t.Fatalf("conversation memory result limit = %d, want a bounded interactive window", got)
	}
	if got := projectionMemoryResultLimit(MemoryForReflection); got != 12 {
		t.Fatalf("reflection memory result limit = %d, want the evidence window", got)
	}
}

func TestMemoryRetrievalSQLRanksAuthorizedRelevanceBeforeCandidateLimit(t *testing.T) {
	content, err := os.ReadFile("memory_retrieval.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	start := strings.Index(text, "FROM public.memories")
	if start < 0 {
		t.Fatal("memory authority query missing")
	}
	query := text[start:]
	rank := strings.Index(query, "ORDER BY CASE WHEN query_terms.query")
	limit := strings.Index(query, "LIMIT $9")
	if rank < 0 || limit < 0 || rank > limit || !strings.Contains(query[:limit], "status='active'") || !strings.Contains(query[:limit], "visibility") || !strings.Contains(query[:limit], "conversation_id") {
		t.Fatalf("authorization/relevance must precede candidate limit: %s", query[:minIntForTest(len(query), 2400)])
	}
}

// PostgreSQL integration gate: intentionally deferred to S12 by implement.md.
func TestPostgresMemoryRetrievalFindsOldRelevantBeyondRecentCandidateLimit(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, viewerID := "old-relevant-owner", "old-relevant-fluctlight", "old-relevant-viewer"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active'),($3,'human','active')`, ownerID, fluctlightID, viewerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, fluctlightID, ownerID); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repository}
	relevantID := ""
	for index := 0; index <= 250; index++ {
		content := fmt.Sprintf("unrelated recent distractor %d", index)
		if index == 250 {
			content = "archive telescope calibration"
		}
		command := memoryLifecycleTestCommand(MemoryCreate, fmt.Sprintf("retrieval-source-%d", index), &MemorySemanticInput{Type: "semantic", Content: content, Confidence: 0.9, Importance: 0.9, EmotionalSignificance: 0.3}, nil, nil)
		command.OwnerActorID, command.OwnerFluctlightID, command.ActorID = ownerID, fluctlightID, ownerID
		command.ActorRefs, command.Visibility = []string{viewerID}, "participants"
		command.RequestDigest = memoryCommandDigest(command)
		created := applyMemoryLifecycleTestCommand(t, ctx, app, command)
		if index == 250 {
			relevantID = created.MemoryID
			if _, err := repository.Pool().Exec(ctx, `UPDATE public.memories SET created_at=now()-interval '2 years' WHERE id=$1`, relevantID); err != nil {
				t.Fatal(err)
			}
		}
	}
	plan, err := buildMemoryQueryPlan(MemoryForNativeCognition, []string{viewerID}, MemoryConversationGlobalOnly, "", nil, "default", []MemoryQueryCue{{Kind: "current", Text: "telescope calibration"}}, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range result.Items {
		found = found || stringValue(item["id"]) == relevantID
	}
	if !found || result.Trace.AuthorizedCandidateCount != memoryCandidateLimit || len(result.Trace.Ranking) != memoryCandidateLimit {
		t.Fatalf("old relevant memory was crowded out: found=%t items=%#v trace=%#v", found, result.Items, result.Trace)
	}
}

func minIntForTest(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func TestBuildMemoryQueryPlanSeparatesLocalCuesFromEmbeddingEgress(t *testing.T) {
	plan, err := buildMemoryQueryPlan(MemoryForWakeUp, []string{"owner"}, MemoryConversationGlobalOnly, "", nil, "default", nil, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "salience_recent" || plan.Query != "" || plan.EmbeddingQuery != "" {
		t.Fatalf("empty plan=%#v", plan)
	}
	local := buildProjectionMemoryCues(
		MemoryForWakeUp, []MemoryQueryCue{{Kind: "fact", Text: "private fact", AllowEmbedding: true}}, "",
		map[string]any{"scene": "书房"}, map[string]any{"mood": map[string]any{"label": "平静"}},
		[]map[string]any{{"kind": "user", "text": "最近在讨论航班"}}, []map[string]any{{"content": "明早七点赶飞机"}},
		[]map[string]any{{"status": "active", "description": "完成报告"}}, nil, nil, nil,
	)
	plan, err = buildMemoryQueryPlan(MemoryForWakeUp, []string{"owner"}, MemoryConversationGlobalOnly, "", nil, "default", local, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "lexical_salience" || !strings.Contains(plan.Query, "书房") || !strings.Contains(plan.Query, "完成报告") || !strings.Contains(plan.Query, "明早七点赶飞机") || !strings.Contains(plan.Query, "最近在讨论航班") || !strings.Contains(plan.Query, "平静") || plan.EmbeddingQuery != "" {
		t.Fatalf("private local cues crossed embedding boundary: %#v", plan)
	}
	synthetic, err := buildMemoryQueryPlan(MemoryForConversation, []string{"owner"}, MemoryConversationExact, "conv", nil, "default", []MemoryQueryCue{{Kind: "synthetic", Text: "non-sensitive-test", AllowEmbedding: true}}, 12, 2400)
	if err != nil || synthetic.EmbeddingQuery != "non-sensitive-test" {
		t.Fatalf("explicit synthetic embedding cue=%#v err=%v", synthetic, err)
	}
	if _, err := buildMemoryQueryPlan(MemoryForConversation, []string{"owner"}, MemoryConversationExact, "", nil, "default", nil, 12, 2400); err == nil {
		t.Fatal("exact conversation plan accepted an empty conversation")
	}
}

func TestMemoryRetrievalAppliesOnlyAuthorizedCurrentVectorTuple(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID := "memory-vector-owner"
	fluctlightID := "memory-vector-fluctlight"
	endpointID := "memory-vector-endpoint"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://memory-vector.invalid','memory-vector-secret','ready',now())`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('embedding',$1,'memory-vector-model','embedding',4096,5,'{}')`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active')`, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, fluctlightID, ownerID); err != nil {
		t.Fatal(err)
	}
	app := &App{DB: repository}
	semantic := &MemorySemanticInput{Type: "semantic", Content: "authorized vector memory", Confidence: 0.8, Importance: 0.7, EmotionalSignificance: 0.2}
	command := memoryLifecycleTestCommand(MemoryCreate, "vector-retrieval", semantic, nil, nil)
	command.OwnerFluctlightID, command.OwnerActorID, command.ActorID = fluctlightID, ownerID, ownerID
	command.RequestDigest = memoryCommandDigest(command)
	created := applyMemoryLifecycleTestCommand(t, ctx, app, command)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.memory_embeddings(id,memory_id,memory_revision,provider_endpoint_id,model_id,dimensions,embedding,embedding_vector,status,embedded_at) VALUES('memory-vector-ready',$1,0,$2,'memory-vector-model',2,'[1,0]','[1,0]'::vector,'ready',now())`, created.MemoryID, endpointID); err != nil {
		t.Fatal(err)
	}
	app.Provider = &ProviderClient{DB: repository, HTTP: &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return embeddingHTTPResponse(request, http.StatusOK, `{"data":[{"embedding":[1,0]}]}`), nil
	})}}
	plan, err := buildMemoryQueryPlan(MemoryForNativeCognition, []string{ownerID}, MemoryConversationGlobalOnly, "", nil, "default", []MemoryQueryCue{{Kind: "synthetic", Text: "authorized vector", AllowEmbedding: true}}, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || stringValue(result.Items[0]["id"]) != created.MemoryID || result.Trace.EmbeddingDisposition != "applied" || result.Trace.VectorCandidateCount != 1 || result.Trace.FallbackReason != "" {
		t.Fatalf("vector retrieval items=%#v trace=%#v", result.Items, result.Trace)
	}
}

func TestParticipantsVisibilityDoesNotTreatFluctlightSelfAsEveryViewer(t *testing.T) {
	if memoryVisibleToActor("participants", "fl", "owner", "unrelated", []any{"fl"}) {
		t.Fatal("Fluctlight self reference authorized an unrelated viewer")
	}
	if !memoryVisibleToActor("participants", "fl", "owner", "participant", []any{"participant", "fl"}) {
		t.Fatal("explicit participant was denied")
	}
}

func TestMemoryRetrievalFiltersAudienceAndConversationBeforeCandidateLimit(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID := "memory-retrieval-owner"
	fluctlightID := "memory-retrieval-fluctlight"
	viewerID := "memory-retrieval-viewer"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active'),($2,'fluctlight','active'),($3,'fluctlight','active')`, ownerID, fluctlightID, viewerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES($1,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}'),($3,$2,'blank_slate','active','{}','{}','{}','{}','{}','{}')`, fluctlightID, ownerID, viewerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `
		INSERT INTO public.memories(id,owner_fluctlight_id,type,content,actor_refs,conversation_id,event_refs,evidence_refs,personality_perspectives,confidence,importance,emotional_significance,visibility,status,revision,canonical_key,request_digest,created_at)
		SELECT 'private-'||value,$1,'semantic','new private distractor '||value,'[]',NULL,'[]','["fact"]','[]',0.9,1,0.5,'private','active',0,lpad(to_hex(value),32,'0'),lpad(to_hex(value+1000),32,'0'),now()+value*interval '1 second'
		FROM generate_series(1,205) value`, fluctlightID); err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		id, content, actors, conversation, visibility string
	}{
		{"authorized-old", "relevant archive memory", `["` + viewerID + `"]`, "conv-allowed", "participants"},
		{"global-participant", "global shared memory", `["` + viewerID + `"]`, "", "participants"},
		{"wrong-conversation", "relevant but wrong conversation", `["` + viewerID + `"]`, "conv-other", "participants"},
		{"self-only", "Fluctlight self is not viewer authorization", `["` + fluctlightID + `"]`, "conv-allowed", "participants"},
		{"owner-private", "owner only memory", `[]`, "", "private"},
		{"oversized", strings.Repeat("长", 5000), `["` + viewerID + `"]`, "conv-allowed", "participants"},
	}
	for index, fixture := range fixtures {
		var conversation any
		if fixture.conversation != "" {
			conversation = fixture.conversation
		}
		canonicalKey := fmt.Sprintf("%032x", index+10000)
		requestDigest := fmt.Sprintf("%032x", index+20000)
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.memories(id,owner_fluctlight_id,type,content,actor_refs,conversation_id,event_refs,evidence_refs,personality_perspectives,confidence,importance,emotional_significance,visibility,status,revision,canonical_key,request_digest,created_at) VALUES($1,$2,'semantic',$3,$4::jsonb,$5,'[]','["fact"]','[]',0.9,0.8,0.2,$6,'active',0,$7,$8,$9)`, fixture.id, fluctlightID, fixture.content, fixture.actors, conversation, fixture.visibility, canonicalKey, requestDigest, time.Now().UTC().Add(-time.Duration(index+1)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{DB: repository}
	plan, err := buildMemoryQueryPlan(MemoryForConversation, []string{viewerID}, MemoryConversationExact, "conv-allowed", nil, "default", []MemoryQueryCue{{Kind: "current_message", Text: "relevant archive"}}, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, plan)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]struct{}, len(result.Items))
	for _, item := range result.Items {
		ids[stringValue(item["id"])] = struct{}{}
	}
	for _, required := range []string{"authorized-old", "global-participant", "oversized"} {
		if _, exists := ids[required]; !exists {
			t.Fatalf("authorized Memory %q was crowded out: items=%#v trace=%#v", required, ids, result.Trace)
		}
	}
	for _, forbidden := range []string{"wrong-conversation", "self-only", "owner-private", "private-205"} {
		if _, exists := ids[forbidden]; exists {
			t.Fatalf("unauthorized/out-of-budget Memory %q entered ranking result: %#v", forbidden, ids)
		}
	}
	if result.Trace.AuthorizedCandidateCount != 3 || result.Trace.ConversationMode != "exact" || result.Trace.QueryDigest == "" {
		t.Fatalf("retrieval trace=%#v", result.Trace)
	}
	globalPlan, err := buildMemoryQueryPlan(MemoryForNativeCognition, []string{viewerID}, MemoryConversationGlobalOnly, "", nil, "default", nil, 12, 2400)
	if err != nil {
		t.Fatal(err)
	}
	global, err := app.retrieveMemoryWithPlan(ctx, ownerID, fluctlightID, globalPlan)
	if err != nil {
		t.Fatal(err)
	}
	if len(global.Items) != 1 || stringValue(global.Items[0]["id"]) != "global-participant" || global.Trace.Mode != "salience_recent" {
		t.Fatalf("global-only retrieval=%#v trace=%#v", global.Items, global.Trace)
	}
}
