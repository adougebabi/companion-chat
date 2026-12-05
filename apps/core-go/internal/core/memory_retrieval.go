package core

import (
	"context"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	memoryRetrievalPlanVersion = "fluctlight.memory-retrieval.v1"
	memoryCandidateLimit       = 200
	maxMemoryQueryCues         = 32
	maxMemoryQueryCueRunes     = 1000
)

type MemoryRetrievalOperation string

const (
	MemoryForConversation      MemoryRetrievalOperation = "conversation"
	MemoryForWakeUp            MemoryRetrievalOperation = "wake_up"
	MemoryForDailyReview       MemoryRetrievalOperation = "daily_review"
	MemoryForNativeCognition   MemoryRetrievalOperation = "native_cognition"
	MemoryForReflection        MemoryRetrievalOperation = "reflection"
	MemoryForCapabilityPlanner MemoryRetrievalOperation = "capability_planner"
)

type MemoryConversationScopeMode string

const (
	MemoryConversationExact      MemoryConversationScopeMode = "exact"
	MemoryConversationAllowedSet MemoryConversationScopeMode = "allowed_set"
	MemoryConversationGlobalOnly MemoryConversationScopeMode = "global_only"
)

type MemoryQueryCue struct {
	Kind           string `json:"kind"`
	Text           string `json:"text"`
	Ref            string `json:"ref,omitempty"`
	AllowEmbedding bool   `json:"allow_embedding,omitempty"`
}

type MemoryQueryPlan struct {
	SchemaVersion          string                      `json:"schema_version"`
	Operation              MemoryRetrievalOperation    `json:"operation"`
	Mode                   string                      `json:"mode"`
	ViewerActorIDs         []string                    `json:"viewer_actor_ids"`
	ConversationMode       MemoryConversationScopeMode `json:"conversation_mode"`
	ConversationID         string                      `json:"conversation_id,omitempty"`
	AllowedConversationIDs []string                    `json:"allowed_conversation_ids,omitempty"`
	ActiveProfileID        string                      `json:"active_profile_id,omitempty"`
	AllowedTypes           []string                    `json:"allowed_types"`
	Cues                   []MemoryQueryCue            `json:"cues"`
	Query                  string                      `json:"query,omitempty"`
	EmbeddingQuery         string                      `json:"embedding_query,omitempty"`
	ResultLimit            int                         `json:"result_limit"`
	Budget                 int                         `json:"budget"`
	CandidateLimit         int                         `json:"candidate_limit"`
}

type MemoryRetrievalTrace struct {
	PlanVersion              string            `json:"plan_version"`
	PlanID                   string            `json:"plan_id"`
	Operation                string            `json:"operation"`
	Mode                     string            `json:"mode"`
	QueryDigest              string            `json:"query_digest,omitempty"`
	CueKinds                 []string          `json:"cue_kinds"`
	ConversationMode         string            `json:"conversation_mode"`
	AuthorizedViewerCount    int               `json:"authorized_viewer_count"`
	AuthorizedCandidateCount int               `json:"authorized_candidate_count"`
	VectorCandidateCount     int               `json:"vector_candidate_count"`
	VectorRecallCount        int               `json:"vector_recall_count"`
	EmbeddingDisposition     string            `json:"embedding_disposition"`
	FallbackReason           string            `json:"fallback_reason,omitempty"`
	ResultLimit              int               `json:"result_limit"`
	ResultCount              int               `json:"result_count"`
	Budget                   int               `json:"budget"`
	BudgetUsed               int               `json:"budget_used"`
	TruncatedReason          string            `json:"truncated_reason,omitempty"`
	Ranking                  []MemoryRankTrace `json:"ranking"`
}

type MemoryRankTrace struct {
	MemoryID    string             `json:"memory_id"`
	Components  map[string]float64 `json:"components"`
	Score       float64            `json:"score"`
	Disposition string             `json:"disposition"`
	Reason      string             `json:"reason"`
}

type MemoryRetrievalResult struct {
	Items []map[string]any
	Trace MemoryRetrievalTrace
}

type ContextProjectionRequest struct {
	TriggerSource          string
	TargetActorID          string
	AuthorizationActorID   string
	SpeakerActorID         string
	FluctlightID           string
	WorkingProfileID       string
	ConversationID         string
	SourceFactID           string
	CurrentUserText        string
	MemoryOperation        MemoryRetrievalOperation
	MemoryConversationMode MemoryConversationScopeMode
	AllowedConversationIDs []string
	MemoryCues             []MemoryQueryCue
}

func projectionMemoryResultLimit(operation MemoryRetrievalOperation) int {
	switch operation {
	case MemoryForConversation:
		// Interactive conversation should receive a few relevant memories, not
		// the full retrieval window. Background/reflection surfaces keep their
		// larger limits because they explicitly ask for broader evidence.
		return 6
	case MemoryForWakeUp, MemoryForDailyReview:
		return 8
	default:
		return 12
	}
}

// buildProjectionMemoryCues constructs local FTS/lexical cues. Only the
// current user-visible conversation text may set AllowEmbedding: it is already
// sent to model providers as the turn input, so embedding it adds no new data
// class. Caller-supplied base cues and private state values (life, mood/drives,
// goals, intentions, outcomes, hypotheses, active memories, recent history)
// never set AllowEmbedding and therefore cannot enter the external embedding
// request boundary.
func buildProjectionMemoryCues(operation MemoryRetrievalOperation, base []MemoryQueryCue, currentText string, life, state map[string]any, recent, active, goals, intentions, outcomes, hypotheses []map[string]any) []MemoryQueryCue {
	result := append([]MemoryQueryCue(nil), base...)
	for index := range result {
		result[index].AllowEmbedding = false
	}
	addLocal := func(kind string, value any) {
		text := strings.TrimSpace(stringValue(value))
		if text != "" {
			result = append(result, MemoryQueryCue{Kind: kind, Text: text})
		}
	}
	if operation == MemoryForConversation {
		if text := strings.TrimSpace(currentText); text != "" {
			result = append(result, MemoryQueryCue{Kind: "current_message", Text: text, AllowEmbedding: true})
		}
		// Interactive retrieval is driven by the turn and its immediate
		// conversation topic. Foundation/state cues remain visible in the
		// prompt, but using them as long-term search terms makes an unrelated
		// high-salience episode (for example, an old sleep record) look relevant
		// to every turn. Background and reflection surfaces still use the wider
		// cue set below.
		start := 0
		if len(recent) > 6 {
			start = len(recent) - 6
		}
		for _, message := range recent[start:] {
			addLocal("recent_"+firstString(message["kind"], "message"), message["text"])
		}
		for _, item := range active {
			addLocal("active_memory", item["content"])
		}
		return result
	}
	for _, field := range []string{"scene", "activity", "location"} {
		addLocal("life_"+field, life[field])
	}
	for _, field := range []string{"mood", "pad", "drives", "conflicts"} {
		if value := state[field]; value != nil {
			addLocal("current_state_"+field, jsonString(value))
		}
	}
	start := 0
	if len(recent) > 6 {
		start = len(recent) - 6
	}
	for _, message := range recent[start:] {
		addLocal("recent_"+firstString(message["kind"], "message"), message["text"])
	}
	for _, item := range active {
		addLocal("active_memory", item["content"])
	}
	for _, goal := range goals {
		if status := stringValue(goal["status"]); status == "active" || status == "candidate" || status == "paused" {
			addLocal("goal", goal["description"])
		}
	}
	for _, intention := range intentions {
		if status := stringValue(intention["status"]); status == "pending" || status == "qualified" || status == "active" || status == "paused" {
			addLocal("intention", intention["action"])
		}
	}
	for _, outcome := range outcomes {
		safe := compactRecentActionOutcomes([]map[string]any{outcome})
		if len(safe) > 0 {
			addLocal("recent_outcome", jsonString(safe[0]))
		}
	}
	for _, hypothesis := range hypotheses {
		if status := stringValue(hypothesis["status"]); status == "active" || status == "uncertain" {
			addLocal("unresolved", hypothesis["content"])
		}
	}
	return result
}

func buildMemoryQueryPlan(operation MemoryRetrievalOperation, viewers []string, mode MemoryConversationScopeMode, conversationID string, allowedConversationIDs []string, activeProfileID string, cues []MemoryQueryCue, limit, budget int) (MemoryQueryPlan, error) {
	switch operation {
	case MemoryForConversation, MemoryForWakeUp, MemoryForDailyReview, MemoryForNativeCognition, MemoryForReflection, MemoryForCapabilityPlanner:
	default:
		return MemoryQueryPlan{}, errors.New("memory_retrieval_operation_invalid")
	}
	viewerSet := make(map[string]struct{}, len(viewers))
	for _, viewer := range viewers {
		if viewer = strings.TrimSpace(viewer); viewer != "" {
			viewerSet[viewer] = struct{}{}
		}
	}
	if len(viewerSet) == 0 {
		return MemoryQueryPlan{}, errors.New("memory_retrieval_viewer_required")
	}
	viewerIDs := make([]string, 0, len(viewerSet))
	for viewer := range viewerSet {
		viewerIDs = append(viewerIDs, viewer)
	}
	sort.Strings(viewerIDs)
	allowedSet := make(map[string]struct{}, len(allowedConversationIDs))
	for _, allowed := range allowedConversationIDs {
		if allowed = strings.TrimSpace(allowed); allowed != "" {
			allowedSet[allowed] = struct{}{}
		}
	}
	allowedIDs := make([]string, 0, len(allowedSet))
	for allowed := range allowedSet {
		allowedIDs = append(allowedIDs, allowed)
	}
	sort.Strings(allowedIDs)
	conversationID = strings.TrimSpace(conversationID)
	switch mode {
	case MemoryConversationExact:
		if conversationID == "" {
			return MemoryQueryPlan{}, errors.New("memory_conversation_exact_required")
		}
	case MemoryConversationAllowedSet:
		if len(allowedIDs) == 0 {
			return MemoryQueryPlan{}, errors.New("memory_conversation_set_required")
		}
	case MemoryConversationGlobalOnly:
		conversationID = ""
		allowedIDs = nil
	default:
		return MemoryQueryPlan{}, errors.New("memory_conversation_scope_invalid")
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 50 {
		limit = 50
	}
	budget = 0 // Retained diagnostic field; result selection has no size budget.
	if len(cues) > maxMemoryQueryCues {
		cues = cues[:maxMemoryQueryCues]
	}
	cleanCues := make([]MemoryQueryCue, 0, len(cues))
	queryParts := make([]string, 0, len(cues))
	embeddingParts := make([]string, 0, 1)
	cueSeen := make(map[string]struct{}, len(cues))
	for _, cue := range cues {
		cue.Kind = strings.TrimSpace(cue.Kind)
		cue.Text = strings.TrimSpace(cue.Text)
		cue.Ref = strings.TrimSpace(cue.Ref)
		if cue.Kind == "" || cue.Text == "" {
			continue
		}
		runes := []rune(cue.Text)
		if len(runes) > maxMemoryQueryCueRunes {
			cue.Text = string(runes[:maxMemoryQueryCueRunes])
		}
		identity := cue.Kind + "\x1f" + cue.Text + "\x1f" + cue.Ref
		if _, duplicate := cueSeen[identity]; duplicate {
			continue
		}
		cueSeen[identity] = struct{}{}
		cleanCues = append(cleanCues, cue)
		queryParts = append(queryParts, cue.Text)
		if cue.AllowEmbedding {
			embeddingParts = append(embeddingParts, cue.Text)
		}
	}
	query := strings.Join(queryParts, "\n")
	retrievalMode := "lexical_salience"
	if query == "" {
		retrievalMode = "salience_recent"
	} else if len(embeddingParts) > 0 {
		retrievalMode = "semantic_hybrid"
	}
	return MemoryQueryPlan{
		SchemaVersion: memoryRetrievalPlanVersion, Operation: operation, Mode: retrievalMode,
		ViewerActorIDs: viewerIDs, ConversationMode: mode, ConversationID: conversationID,
		AllowedConversationIDs: allowedIDs, ActiveProfileID: strings.TrimSpace(activeProfileID),
		AllowedTypes: []string{"episodic", "semantic", "relationship", "autobiographical"},
		Cues:         cleanCues, Query: query, EmbeddingQuery: strings.Join(embeddingParts, "\n"),
		ResultLimit: limit, Budget: budget, CandidateLimit: memoryCandidateLimit,
	}, nil
}

func (a *App) retrieveMemoryWithPlan(ctx context.Context, authorizationActorID, fluctlightID string, plan MemoryQueryPlan) (MemoryRetrievalResult, error) {
	if plan.SchemaVersion != memoryRetrievalPlanVersion || strings.TrimSpace(authorizationActorID) == "" || strings.TrimSpace(fluctlightID) == "" {
		return MemoryRetrievalResult{}, errors.New("memory_retrieval_plan_invalid")
	}
	fluctlight, err := a.DB.GetFluctlight(ctx, fluctlightID, authorizationActorID)
	if err != nil {
		return MemoryRetrievalResult{}, err
	}
	ownerActorID := authorizationActorID
	ownerVisible := false
	for _, viewer := range plan.ViewerActorIDs {
		if viewer == ownerActorID {
			ownerVisible = true
			break
		}
	}
	trace := MemoryRetrievalTrace{
		PlanVersion: plan.SchemaVersion, PlanID: "memory-plan:" + stableDigest(string(jsonBytes(plan))),
		Operation: string(plan.Operation), Mode: plan.Mode, ConversationMode: string(plan.ConversationMode),
		AuthorizedViewerCount: len(plan.ViewerActorIDs), EmbeddingDisposition: "not_requested",
		ResultLimit: plan.ResultLimit, Budget: plan.Budget, Ranking: []MemoryRankTrace{},
	}
	if plan.Query != "" {
		trace.QueryDigest = stableDigest(plan.Query)
	}
	for _, cue := range plan.Cues {
		trace.CueKinds = append(trace.CueKinds, cue.Kind)
	}
	queryTokens := uniqueMemoryQueryTokens(memorySearchTokens(plan.Query))
	// Two candidate paths share one authorized query: the lexical/salience
	// path, and the nearest stored vectors (memories that say the same thing in
	// other words). Both pass the same visibility/conversation filters.
	var vectorQuery *memoryQueryVector
	if plan.Mode == "semantic_hybrid" && strings.TrimSpace(plan.EmbeddingQuery) != "" {
		trace.EmbeddingDisposition = "fallback"
		vectorQuery = a.memoryQueryVectorFor(ctx, fluctlight.ID, plan.EmbeddingQuery, &trace)
	}
	scored, err := a.queryAuthorizedMemoryCandidates(ctx, fluctlight.ID, plan, ownerVisible, queryTokens, nil)
	if err != nil {
		return MemoryRetrievalResult{}, err
	}
	if vectorQuery != nil {
		seen := make(map[string]struct{}, len(scored))
		for _, candidate := range scored {
			seen[stringValue(candidate.value["id"])] = struct{}{}
		}
		missing := make([]string, 0)
		for _, id := range a.memoryNearestVectorIDs(ctx, fluctlight.ID, vectorQuery, memoryVectorRecallLimit, &trace) {
			if _, ok := seen[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			recalled, err := a.queryAuthorizedMemoryCandidates(ctx, fluctlight.ID, plan, ownerVisible, queryTokens, missing)
			if err != nil {
				return MemoryRetrievalResult{}, err
			}
			for index := range recalled {
				recalled[index].components["vector_recall"] = 1
			}
			trace.VectorRecallCount = len(recalled)
			scored = append(scored, recalled...)
		}
	}
	trace.AuthorizedCandidateCount = len(scored)
	if vectorQuery != nil {
		candidateIDs := make([]string, 0, len(scored))
		for _, candidate := range scored {
			candidateIDs = append(candidateIDs, stringValue(candidate.value["id"]))
		}
		similarities := a.memoryVectorSimilaritiesFor(ctx, vectorQuery, candidateIDs, &trace)
		trace.VectorCandidateCount = len(similarities)
		if len(similarities) > 0 {
			trace.EmbeddingDisposition = "applied"
			for index := range scored {
				if similarity, exists := similarities[stringValue(scored[index].value["id"])]; exists {
					scored[index].components["vector_similarity"] = similarity
					weighted := math.Max(0, similarity) * memoryVectorWeight
					scored[index].components["vector_score"] = weighted
					scored[index].score += weighted
				}
			}
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].created.After(scored[j].created)
	})
	items := make([]map[string]any, 0, plan.ResultLimit)
	used := 0
	for _, item := range scored {
		disposition, reason := "selected", "ranked"
		if len(items) >= plan.ResultLimit {
			trace.TruncatedReason = "result_limit"
			disposition, reason = "dropped", "result_limit"
			trace.Ranking = append(trace.Ranking, MemoryRankTrace{MemoryID: stringValue(item.value["id"]), Components: item.components, Score: item.score, Disposition: disposition, Reason: reason})
			continue
		}
		cost := len([]rune(string(jsonBytes(map[string]any{
			"type": item.value["type"], "content": item.value["content"], "confidence": item.value["confidence"],
			"importance": item.value["importance"], "emotional_significance": item.value["emotional_significance"],
			"created_at": item.value["created_at"], "personality_perspectives": item.value["personality_perspectives"],
		}))))
		used += cost
		items = append(items, item.value)
		trace.Ranking = append(trace.Ranking, MemoryRankTrace{MemoryID: stringValue(item.value["id"]), Components: item.components, Score: item.score, Disposition: disposition, Reason: reason})
	}
	trace.ResultCount = len(items)
	trace.BudgetUsed = used
	return MemoryRetrievalResult{Items: items, Trace: trace}, nil
}

// memoryQueryVector is the embedded retrieval query, comparable only with
// stored vectors of the same model and dimensions.
type memoryQueryVector struct {
	ModelID    string
	Dimensions int
	Literal    string
}

// memoryQueryVectorFor embeds the user-visible embedding query. Every failure
// leaves the lexical/FTS ranking in place and records why. The external
// embedding call is skipped when the character has no ready vector at all, so
// an unconfigured or not-yet-backfilled embedding pipeline adds no per-turn
// cost.
func (a *App) memoryQueryVectorFor(ctx context.Context, fluctlightID, embeddingQuery string, trace *MemoryRetrievalTrace) *memoryQueryVector {
	if a.Provider == nil {
		trace.FallbackReason = "embedding_provider_unavailable"
		return nil
	}
	readyModels := map[string]struct{}{}
	modelRows, err := a.DB.Pool().Query(ctx, `SELECT DISTINCT e.model_id FROM public.memory_embeddings e JOIN public.memories m ON m.id=e.memory_id AND e.memory_revision=m.revision WHERE m.owner_fluctlight_id=$1 AND e.status='ready' AND e.embedding_vector IS NOT NULL AND m.status='active'`, fluctlightID)
	if err != nil {
		trace.FallbackReason = "vector_query_failed"
		return nil
	}
	for modelRows.Next() {
		var model string
		if modelRows.Scan(&model) == nil {
			readyModels[model] = struct{}{}
		}
	}
	modelErr := modelRows.Err()
	modelRows.Close()
	if modelErr != nil {
		trace.FallbackReason = "vector_rows_failed"
		return nil
	}
	if len(readyModels) == 0 {
		trace.FallbackReason = "vector_missing"
		return nil
	}
	modelID, queryVector, embedErr := a.RunEmbeddingTask(ctx, embeddingQuery)
	if embedErr != nil {
		trace.FallbackReason = "embedding_unavailable"
		return nil
	}
	literal, ok := memoryQueryVectorLiteral(queryVector)
	if !ok {
		trace.FallbackReason = "embedding_vector_invalid"
		return nil
	}
	if _, exists := readyModels[modelID]; !exists {
		trace.FallbackReason = "vector_model_mismatch"
		return nil
	}
	return &memoryQueryVector{ModelID: modelID, Dimensions: len(queryVector), Literal: literal}
}

// memoryNearestVectorIDs returns the character's memories whose current
// ready vector is nearest the query. They are only candidates: the caller
// reads them through the authorized memory query.
func (a *App) memoryNearestVectorIDs(ctx context.Context, fluctlightID string, query *memoryQueryVector, limit int, trace *MemoryRetrievalTrace) []string {
	rows, err := a.DB.Pool().Query(ctx, `
		SELECT e.memory_id
		FROM public.memory_embeddings e
		JOIN public.memories m ON m.id=e.memory_id AND e.memory_revision=m.revision
		WHERE m.owner_fluctlight_id=$1 AND m.status='active' AND e.status='ready' AND e.model_id=$2
		  AND e.embedding_vector IS NOT NULL AND vector_dims(e.embedding_vector)=$3
		ORDER BY e.embedding_vector <=> $4::vector, e.memory_id
		LIMIT $5`, fluctlightID, query.ModelID, query.Dimensions, query.Literal, limit)
	if err != nil {
		trace.FallbackReason = "vector_recall_failed"
		return nil
	}
	defer rows.Close()
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if rows.Err() != nil {
		trace.FallbackReason = "vector_recall_failed"
		return nil
	}
	return ids
}

// memoryVectorSimilaritiesFor scores candidates against the query vector
// using the persisted pgvector column.
func (a *App) memoryVectorSimilaritiesFor(ctx context.Context, query *memoryQueryVector, candidateIDs []string, trace *MemoryRetrievalTrace) map[string]float64 {
	if len(candidateIDs) == 0 {
		trace.FallbackReason = "no_authorized_candidates"
		return nil
	}
	// Only the current revision's ready vector from the same model and with the
	// query's dimensions is comparable; <=> is pgvector cosine distance.
	vectorRows, err := a.DB.Pool().Query(ctx, `
		SELECT DISTINCT ON (e.memory_id) e.memory_id,
		       CASE WHEN vector_dims(e.embedding_vector)=$3 THEN 1-(e.embedding_vector <=> $4::vector) END
		FROM public.memory_embeddings e
		JOIN public.memories m ON m.id=e.memory_id AND e.memory_revision=m.revision
		WHERE e.memory_id=ANY($1::text[]) AND e.status='ready' AND e.model_id=$2 AND m.status='active' AND e.embedding_vector IS NOT NULL
		ORDER BY e.memory_id,e.created_at DESC`, candidateIDs, query.ModelID, query.Dimensions, query.Literal)
	if err != nil {
		trace.FallbackReason = "vector_query_failed"
		return nil
	}
	defer vectorRows.Close()
	similarities := make(map[string]float64)
	invalid := 0
	for vectorRows.Next() {
		var memoryID string
		var similarity *float64
		if err := vectorRows.Scan(&memoryID, &similarity); err != nil {
			trace.FallbackReason = "vector_scan_failed"
			return nil
		}
		if similarity == nil || math.IsNaN(*similarity) || math.IsInf(*similarity, 0) {
			invalid++
			continue
		}
		similarities[memoryID] = *similarity
	}
	if err := vectorRows.Err(); err != nil {
		trace.FallbackReason = "vector_rows_failed"
		return nil
	}
	if len(similarities) == 0 {
		trace.FallbackReason = "vector_incompatible_or_missing"
	} else if invalid > 0 {
		trace.FallbackReason = "partial_vector_incompatible"
	}
	return similarities
}

func memoryQueryVectorLiteral(vector []float64) (string, bool) {
	if len(vector) == 0 {
		return "", false
	}
	parts := make([]string, len(vector))
	nonZero := false
	for index, value := range vector {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return "", false
		}
		nonZero = nonZero || value != 0
		parts[index] = strconv.FormatFloat(value, 'g', -1, 64)
	}
	if !nonZero {
		return "", false
	}
	return "[" + strings.Join(parts, ",") + "]", true
}

// memorySearchTokens adds CJK-aware terms to the whitespace/punctuation tokens
// used for in-process lexical overlap. An unspaced Chinese sentence is one
// whitespace token, so it also yields its CJK bigrams; a single CJK character
// run (for example "猫") is kept as its own term. Single characters inside
// longer runs are not added here because common characters (我/的/了) would
// otherwise inflate every score. The stored FTS document uses the matching
// database function public.cjk_search_text.
func memorySearchTokens(value string) []string {
	result := tokenize(value)
	for _, run := range cjkRuns(strings.ToLower(value)) {
		if len(run) == 1 {
			result = append(result, string(run))
			continue
		}
		for index := 0; index+1 < len(run); index++ {
			result = append(result, string(run[index:index+2]))
		}
	}
	return result
}

func cjkRuns(value string) [][]rune {
	runs := make([][]rune, 0)
	current := make([]rune, 0)
	for _, r := range value {
		if isCJKSearchRune(r) {
			current = append(current, r)
			continue
		}
		if len(current) > 0 {
			runs = append(runs, current)
			current = make([]rune, 0)
		}
	}
	if len(current) > 0 {
		runs = append(runs, current)
	}
	return runs
}

// isCJKSearchRune mirrors the ranges in public.cjk_search_text.
func isCJKSearchRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30ff) || (r >= 0x3400 && r <= 0x4dbf) || (r >= 0x4e00 && r <= 0x9fff) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xac00 && r <= 0xd7af)
}

func uniqueMemoryQueryTokens(tokens []string) []string {
	result := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		token = strings.TrimSpace(strings.ToLower(token))
		if token == "" {
			continue
		}
		if _, exists := seen[token]; exists {
			continue
		}
		seen[token] = struct{}{}
		result = append(result, token)
	}
	return result
}

// Retrieval weights. Literal overlap (FTS rank plus matched query tokens) is a
// bounded signal: however many words a memory shares with the query, it adds
// at most memoryLexicalScoreCap, so a memory that means the same thing in
// other words (vector similarity, weighted by memoryVectorWeight) can outrank
// one that merely repeats the words.
const (
	memoryLexicalScoreCap          = 1.0
	memoryLexicalOverlapFullTokens = 3
	memoryVectorWeight             = 2.0
	memoryVectorRecallLimit        = 20
)

type memoryRetrievalCandidate struct {
	value      map[string]any
	score      float64
	components map[string]float64
	created    time.Time
}

func memoryLexicalScore(searchRank float64, matchedTokens int) float64 {
	tokens := math.Min(float64(matchedTokens), memoryLexicalOverlapFullTokens) / memoryLexicalOverlapFullTokens
	return math.Min(memoryLexicalScoreCap, math.Max(0, searchRank)+tokens*memoryLexicalScoreCap)
}

// queryAuthorizedMemoryCandidates runs the authorized memory query. onlyIDs
// nil selects by lexical relevance; otherwise only those memories are read,
// still through every authorization filter.
func (a *App) queryAuthorizedMemoryCandidates(ctx context.Context, fluctlightID string, plan MemoryQueryPlan, ownerVisible bool, queryTokens []string, onlyIDs []string) ([]memoryRetrievalCandidate, error) {
	rows, err := a.DB.Pool().Query(ctx, `
		SELECT id,type,content,actor_refs,conversation_id,event_refs,evidence_refs,personality_perspectives,
		       confidence,importance,emotional_significance,visibility,status,revision,
		       CASE WHEN source_support.live_count=source_support.total_count THEN 'verified'
		            ELSE 'partial' END,epistemic_kind,request_digest,source_support.live_refs,occurred_at,created_at,
		       CASE WHEN query_terms.query IS NULL THEN 0 ELSE COALESCE(ts_rank_cd(search_document,query_terms.query),0) END
		FROM public.memories
		CROSS JOIN LATERAL (
		  SELECT CASE WHEN cardinality(tsvector_to_array(to_tsvector('simple',public.cjk_search_text($2::text))))=0 THEN NULL::tsquery
		              ELSE to_tsquery('simple',array_to_string(tsvector_to_array(to_tsvector('simple',public.cjk_search_text($2::text))),' | ')) END AS query
		) query_terms
		CROSS JOIN LATERAL (
		  SELECT count(*) FILTER (WHERE link.live) AS live_count,
		         count(*) AS total_count,
		         COALESCE(jsonb_agg(link.source_ref ORDER BY link.source_ref) FILTER (WHERE link.live),'[]'::jsonb) AS live_refs
		  FROM (
		    SELECT source_ref,status='valid' AND public.memory_source_is_live(source_kind,source_id,source_revision,source_fingerprint) AS live
		    FROM public.memory_source_links WHERE memory_id=memories.id AND memory_revision=memories.revision
		  ) link
		) source_support
		WHERE owner_fluctlight_id=$1
		  AND status='active'
		  AND provenance_status NOT IN ('pending','invalid')
		  AND NOT public.memory_has_corrected_summary_source(owner_fluctlight_id,id,revision)
		  AND source_support.live_count>0
		  AND (NOT EXISTS (SELECT 1 FROM public.conversation_daily_memories d WHERE d.memory_id=memories.id)
		       OR source_support.live_count=source_support.total_count)
		  AND type=ANY($3::text[])
		  AND (
		    (visibility IN ('private','owner') AND $4)
		    OR (visibility='participants' AND actor_refs ?| $5::text[])
		  )
		  AND (
		    ($6='global_only' AND conversation_id IS NULL)
		    OR ($6='exact' AND (conversation_id IS NULL OR conversation_id=$7))
		    OR ($6='allowed_set' AND (conversation_id IS NULL OR conversation_id=ANY($8::text[])))
		  )
		  AND ($10::text[] IS NULL OR id=ANY($10::text[]))
		ORDER BY CASE WHEN query_terms.query IS NOT NULL AND search_document @@ query_terms.query THEN 1 ELSE 0 END DESC,
		         CASE WHEN query_terms.query IS NULL THEN 0 ELSE COALESCE(ts_rank_cd(search_document,query_terms.query),0) END DESC,
		         importance DESC,created_at DESC,id DESC
		LIMIT $9`, fluctlightID, plan.Query, plan.AllowedTypes, ownerVisible, plan.ViewerActorIDs, string(plan.ConversationMode), nullableString(plan.ConversationID), plan.AllowedConversationIDs, plan.CandidateLimit, onlyIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scored := make([]memoryRetrievalCandidate, 0)
	for rows.Next() {
		var id, typ, content, visibility, status, provenanceStatus, epistemicKind, requestDigest string
		var actorRefs, eventRefs, evidenceRefs, perspectives, liveSourceRefs []byte
		var conversationRef *string
		var confidence, importance, emotional float64
		var revision int
		var created time.Time
		var occurred *time.Time
		var searchRank float64
		if err := rows.Scan(&id, &typ, &content, &actorRefs, &conversationRef, &eventRefs, &evidenceRefs, &perspectives, &confidence, &importance, &emotional, &visibility, &status, &revision, &provenanceStatus, &epistemicKind, &requestDigest, &liveSourceRefs, &occurred, &created, &searchRank); err != nil {
			return nil, err
		}
		components := map[string]float64{"importance": importance, "emotional_significance": emotional * 0.5, "confidence": confidence * 0.25, "fts_rank": searchRank}
		score := importance + emotional*0.5 + confidence*0.25
		ageHours := math.Max(0, time.Since(created).Hours())
		components["recency"] = 0.25 / (1 + ageHours/(7*24))
		score += components["recency"]
		if provenanceStatus == "partial" {
			components["partial_source_penalty"] = -0.25
			score -= 0.25
		}
		lowerContent := strings.ToLower(content)
		matched := 0
		for _, token := range queryTokens {
			if strings.Contains(lowerContent, token) {
				matched++
			}
		}
		components["lexical_overlap"] = float64(matched)
		components["lexical_score"] = memoryLexicalScore(searchRank, matched)
		score += components["lexical_score"]
		value := map[string]any{
			"id": id, "type": typ, "content": content, "confidence": confidence,
			"importance": importance, "emotional_significance": emotional,
			"visibility": visibility, "status": status, "revision": revision,
			"provenance_status": provenanceStatus,
			"epistemic_kind":    epistemicKind,
			"request_digest":    requestDigest,
			"conversation_id":   conversationRef, "event_refs": decodeArray(eventRefs),
			"evidence_refs": decodeArray(evidenceRefs), "source": "memory:" + id,
			"created_at": created.Format(time.RFC3339Nano), "actor_refs": decodeArray(actorRefs),
		}
		value["effective_source_refs"] = decodeArray(liveSourceRefs)
		if occurred != nil {
			value["occurred_at"] = occurred.UTC().Format(time.RFC3339Nano)
		}
		if values := decodeArray(perspectives); len(values) > 0 {
			value["personality_perspectives"] = values
		}
		scored = append(scored, memoryRetrievalCandidate{value: value, score: score, components: components, created: created})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return scored, nil
}
