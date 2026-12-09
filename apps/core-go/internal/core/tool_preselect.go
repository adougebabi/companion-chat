package core

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Chat tool preselection puts the second-tier tools this turn needs into the
// first model call, so the model never has to discover them through
// capability_catalog first (it rarely does). The first-round core stays fixed;
// new features join the second tier and are found here by their purpose.
//
//  1. Embeddings rank every second-tier tool against the recent dialogue.
//  2. With System One (System One) on, System One answers one multiple-choice question over
//     the top candidates (which tool, or none).
//  3. System One off, slow or undecided: the chat's text model answers the same
//     question.
//  4. Neither decided: the top embedding matches are used.
//  5. No embeddings either: nothing is preselected; the catalog remains.
//
// All stages share chatToolPreselectTotalBudget; each stage waits at most
// min(its own budget, what remains). Once it is spent, the remaining model
// stages are skipped and steps 4/5 decide without another call.
const (
	chatToolPreselectCandidates  = 8
	chatToolPreselectFallback    = 3
	chatToolPreselectEmbedWait   = 4 * time.Second
	chatToolPreselectTotalBudget = 10 * time.Second
	chatToolPreselectNone        = "none"
)

type chatToolPreselectDeadlineKey struct{}

// chatToolPreselectBudget is how long one preselection stage may wait: its own
// budget, capped by what remains of the turn's overall preselection deadline.
// Zero or less means the overall budget is spent.
func chatToolPreselectBudget(ctx context.Context, stage time.Duration) time.Duration {
	deadline, ok := ctx.Value(chatToolPreselectDeadlineKey{}).(time.Time)
	if !ok {
		return stage
	}
	return chatToolPreselectRemaining(stage, deadline, time.Now())
}

func chatToolPreselectRemaining(stage time.Duration, deadline, now time.Time) time.Duration {
	if remaining := deadline.Sub(now); remaining < stage {
		return remaining
	}
	return stage
}

// System One is a remote System One and can be slow; the chat must not wait for its
// general 60s stage budget. Past this, the embedding ranking decides.
var chatToolPreselectSystemOneBudget = 20 * time.Second

type toolPurposeVectorCache struct {
	mu      sync.Mutex
	vectors map[string][]float64
}

var chatToolPurposeVectors = &toolPurposeVectorCache{vectors: map[string][]float64{}}

func (c *toolPurposeVectorCache) get(key string) ([]float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.vectors[key]
	return v, ok
}

func (c *toolPurposeVectorCache) put(key string, v []float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vectors[key] = v
}

// chatToolPurposesZH describe second-tier chat tools in the words a chat
// would use, for embedding matching and for SystemOne. A new feature adds one line
// here instead of joining the first round.
var chatToolPurposesZH = map[string]string{
	"promise.propose":       "记录和对方约定的见面、约会或一起做的事（时间、地点）",
	"moment.inspect":        "查看自己以前发过的动态和原文",
	"memory.recall":         "回忆以前发生过的事或说过的话",
	"actor.inspect":         "查看对方或某人的已记录信息",
	"relationship.lookup":   "查看和某人的关系",
	"persona.detail":        "查看自己的人设、习惯和外貌",
	"persona.switch":        "切换到另一个人格",
	"persona.takeover":      "临时让另一个人格接管",
	"scene_event":           "改变自己当前在做的事、所在场景或地点",
	"presence_event":        "记录对方此刻在旁边或在做什么",
	"affect_event":          "记录一次情绪变化",
	"active_memory_event":   "记录或结束一件暂时的事（比如今天出差、这周生病）",
	"appearance.style":      "换一个临时发型",
	"wardrobe.borrow":       "借别人的衣服或试穿",
	"wardrobe.return":       "归还借来的衣服",
	"wardrobe.buy":          "在店里买下试穿的衣服或货架上的东西",
	"wardrobe.outfit.save":  "把一套穿搭保存下来",
	"item.use":              "开始或停止使用一件自己的物品",
	"habit.inspect":         "查看自己的生活习惯",
	"habit.decide":          "改变自己的日常习惯",
	"intention.inspect":     "查看自己的打算和意向",
	"intention.decide":      "新增或改变自己的打算",
	"schedule.replan":       "重新安排今天剩下的日程",
	"life.activity.advance": "推进或结束正在进行的购物、理发等活动",
	"goal.inspect":          "查看自己的目标和进展",
	"goal.decide":           "设立或调整自己的目标",
	"goal.evaluate":         "评估目标有没有新进展",
	"goal.review":           "回顾今天的目标进展",
	"capability.request":    "申请一个目前没有的新能力",
}

// chatToolPurpose is the one-line purpose used for matching and for SystemOne.
func chatToolPurpose(definition CapabilityDefinition) string {
	if zh := chatToolPurposesZH[definition.Name]; zh != "" {
		return definition.Name + "：" + zh
	}
	purpose := strings.TrimSpace(capabilityDirectoryPurposes[definition.Name])
	if purpose == "" {
		purpose = definition.Description
		if cut := strings.IndexAny(purpose, ".。"); cut > 0 {
			purpose = purpose[:cut]
		}
	}
	return definition.Name + ": " + strings.TrimSpace(purpose)
}

// chatPreselectQuery is the latest message plus a few turns before it, so an
// indirect "那就那天见吧" still carries the time and place said earlier.
func chatPreselectQuery(projection ContextProjection) string {
	parts := []string{}
	recent := projection.RecentMessages
	if len(recent) > 4 {
		recent = recent[len(recent)-4:]
	}
	for _, message := range recent {
		if text := strings.TrimSpace(stringValue(message["text"])); text != "" {
			parts = append(parts, text)
		}
	}
	if current := strings.TrimSpace(projection.CurrentUserText); current != "" && (len(parts) == 0 || parts[len(parts)-1] != current) {
		parts = append(parts, current)
	}
	query := strings.Join(parts, "\n")
	if runes := []rune(query); len(runes) > 1200 {
		query = string(runes[len(runes)-1200:])
	}
	return query
}

type rankedTool struct {
	Name    string  `json:"name"`
	Purpose string  `json:"-"`
	Score   float64 `json:"score"`
}

// rankChatToolsByEmbedding returns candidates ordered by similarity, or false
// when no embedding is available. Purpose vectors are cached per process.
func (a *App) rankChatToolsByEmbedding(ctx context.Context, query string, candidates []CapabilityDefinition) ([]rankedTool, bool) {
	if a == nil || strings.TrimSpace(query) == "" || len(candidates) == 0 {
		return nil, false
	}
	embed := a.chatToolEmbedder
	if embed == nil {
		if a.Provider == nil {
			return nil, false
		}
		embed = a.RunEmbeddingTask
	}
	wait := chatToolPreselectBudget(ctx, chatToolPreselectEmbedWait)
	if wait <= 0 {
		return nil, false
	}
	embedCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	model, queryVector, err := embed(embedCtx, query)
	if err != nil || len(queryVector) == 0 {
		return nil, false
	}
	ranked := make([]rankedTool, len(candidates))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for i, definition := range candidates {
		purpose := chatToolPurpose(definition)
		ranked[i] = rankedTool{Name: definition.Name, Purpose: purpose, Score: -1}
		key := model + "\x1f" + purpose
		if vector, ok := chatToolPurposeVectors.get(key); ok {
			ranked[i].Score = cosineSimilarity(queryVector, vector)
			continue
		}
		wg.Add(1)
		go func(i int, key, purpose string) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			if _, vector, err := embed(embedCtx, purpose); err == nil && len(vector) > 0 {
				chatToolPurposeVectors.put(key, vector)
				ranked[i].Score = cosineSimilarity(queryVector, vector)
			}
		}(i, key, purpose)
	}
	wg.Wait()
	out := ranked[:0]
	for _, item := range ranked {
		if item.Score >= 0 {
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, len(out) > 0
}

// preselectChatTools chooses second-tier tools for this chat turn. It never
// fails the turn: every unavailable step falls back to the next one.
func (a *App) preselectChatTools(ctx context.Context, projection ContextProjection, candidates []CapabilityDefinition, scope decision.Scope) ([]string, map[string]any) {
	query := chatPreselectQuery(projection)
	trace := map[string]any{"candidate_count": len(candidates), "method": "none"}
	if len(candidates) == 0 || query == "" {
		return nil, trace
	}
	if _, bounded := ctx.Value(chatToolPreselectDeadlineKey{}).(time.Time); !bounded {
		ctx = context.WithValue(ctx, chatToolPreselectDeadlineKey{}, time.Now().Add(chatToolPreselectTotalBudget))
	}
	purposes := map[string]string{}
	for _, definition := range candidates {
		purposes[definition.Name] = chatToolPurpose(definition)
	}
	ranked, embedded := a.rankChatToolsByEmbedding(ctx, query, candidates)
	trace["embedding"] = embedded
	pool := []rankedTool{}
	if embedded {
		pool = ranked
		if len(pool) > chatToolPreselectCandidates {
			pool = pool[:chatToolPreselectCandidates]
		}
		trace["ranked"] = pool
	} else {
		for _, definition := range candidates {
			pool = append(pool, rankedTool{Name: definition.Name, Purpose: purposes[definition.Name]})
		}
	}

	service := a.systemOneService()
	if service != nil && chatToolPreselectBudget(ctx, chatToolPreselectSystemOneBudget) <= 0 {
		trace["budget_exhausted"] = "system_one"
	} else if service != nil && service.Enabled(ctx, "tools.select") {
		started := time.Now()
		selected, decided, systemOneTrace := systemOneSelectChatTools(ctx, service, scope, query, pool)
		systemOneTrace["elapsed_ms"] = time.Since(started).Milliseconds()
		trace["system_one"] = systemOneTrace
		if decided {
			trace["method"] = "system_one"
			trace["selected"] = selected
			return selected, trace
		}
	}
	// System One off, slow or without a usable answer: the chat's text model answers
	// the same multiple-choice question.
	if a.Provider != nil && a.DB != nil && !a.skipChatToolPreselectLLM && chatToolPreselectBudget(ctx, chatToolPreselectLLMBudget) <= 0 {
		trace["budget_exhausted"] = "llm"
	} else if a.Provider != nil && a.DB != nil && !a.skipChatToolPreselectLLM {
		started := time.Now()
		selected, decided, llmTrace := a.llmSelectChatTools(ctx, query, pool)
		llmTrace["elapsed_ms"] = time.Since(started).Milliseconds()
		trace["llm"] = llmTrace
		if decided {
			trace["method"], trace["selected"] = "llm", selected
			return selected, trace
		}
	}
	if !embedded {
		return nil, trace
	}
	selected := []string{}
	for _, item := range pool {
		if len(selected) == chatToolPreselectFallback {
			break
		}
		selected = append(selected, item.Name)
	}
	trace["method"], trace["selected"] = "embedding", selected
	return selected, trace
}

// systemOneSelectChatTools asks System One one short multiple-choice question: which of
// these tools does the character need for the latest message, or none. One
// request, one classification (measured ~8-9s on the remote System One with
// clear answers, versus timeouts for one yes/no question per tool). It reports
// decided=false when System One gave no usable answer, so the embedding ranking is used.
func systemOneSelectChatTools(ctx context.Context, service *decision.Service, scope decision.Scope, query string, pool []rankedTool) ([]string, bool, map[string]any) {
	criteria := map[string]string{chatToolPreselectNone: "只需要正常聊天回复，不需要以上任何工具"}
	known := map[string]bool{}
	tools := map[string]string{}
	for _, item := range pool {
		purpose := strings.TrimPrefix(item.Purpose, item.Name+"：")
		criteria[item.Name], tools[item.Name], known[item.Name] = purpose, purpose, true
	}
	question := decision.Question{Type: "choice", Instructions: "根据最近的对话，角色这一轮最需要用哪个工具来行动？只是聊天就选 none。", Criteria: criteria}
	systemOneCtx := decision.WithFreshStageBudget(ctx, chatToolPreselectBudget(ctx, chatToolPreselectSystemOneBudget))
	results, err := service.Decide(systemOneCtx, "tools.select", scope, jsonString(map[string]any{"recent_dialogue": query}), []decision.Candidate{{ID: "chat_tool", Question: question}})
	trace := map[string]any{"options": len(pool)}
	if err != nil {
		trace["error"] = err.Error()
		return nil, false, trace
	}
	selected := []string{}
	decided := false
	for i := range results {
		result := &results[i]
		outcome, admitErr := result.Admit(ctx)
		if admitErr != nil {
			outcome = decision.Original
		}
		choice := string(outcome)
		trace["choice"], trace["reason"] = choice, result.Record.Reason
		if result.Record.SelectedProbability != nil {
			trace["probability"] = *result.Record.SelectedProbability
		}
		status := "original_used"
		if outcome != decision.Original && (choice == chatToolPreselectNone || known[choice]) {
			decided, status = true, "applied"
			if known[choice] {
				selected = append(selected, choice)
			}
		} else if admitErr == nil && result.Record.Reason == "abstained_or_guarded" {
			// Below the single-answer guard SystemOne's distribution still says a lot:
			// two close tools ("动态" → recall 0.48 / moments 0.44) are both
			// useful; "none" being most likely means plain chat.
			if picks, ok := systemOneToolsFromDistribution(result.Record.RawResponse, known); ok {
				selected, decided, status = picks, true, "applied"
				trace["from_distribution"] = true
			}
		}
		_ = result.Finish(ctx, status, result.Record.Reason, scope.RunID)
	}
	return selected, decided, trace
}

const chatToolPreselectDistributionFloor = 0.25

// systemOneToolsFromDistribution reads the probabilities of SystemOne's one answer and
// keeps the tools at or above the floor (most likely first, at most the
// fallback count). ok=false when the response has no usable distribution.
func systemOneToolsFromDistribution(raw string, known map[string]bool) ([]string, bool) {
	answers := mapValue(decodeObject([]byte(raw))["answers"])
	if len(answers) != 1 {
		return nil, false
	}
	var probabilities map[string]any
	for _, answer := range answers {
		probabilities = mapValue(mapValue(answer)["probabilities"])
	}
	if len(probabilities) == 0 {
		return nil, false
	}
	type option struct {
		name string
		p    float64
	}
	options := []option{}
	best := option{p: -1}
	for name, value := range probabilities {
		p, numeric := numberFloat(value)
		if !numeric {
			continue
		}
		if p > best.p {
			best = option{name, p}
		}
		if known[name] && p >= chatToolPreselectDistributionFloor {
			options = append(options, option{name, p})
		}
	}
	if best.name == chatToolPreselectNone {
		return []string{}, true
	}
	sort.SliceStable(options, func(i, j int) bool { return options[i].p > options[j].p })
	picks := []string{}
	for _, item := range options {
		if len(picks) == chatToolPreselectFallback {
			break
		}
		picks = append(picks, item.name)
	}
	return picks, len(picks) > 0
}

const chatToolPreselectSchema = "chat_tool_preselect_v1"

const chatToolPreselectLLMBudget = 15 * time.Second

// llmSelectChatTools asks the configured text model the same question SystemOne
// gets: which listed tools the character needs for the latest message.
func (a *App) llmSelectChatTools(ctx context.Context, query string, pool []rankedTool) ([]string, bool, map[string]any) {
	options := map[string]string{}
	names := []any{}
	for _, item := range pool {
		options[item.Name] = strings.TrimPrefix(item.Purpose, item.Name+"：")
		names = append(names, item.Name)
	}
	trace := map[string]any{"options": len(pool)}
	if len(names) == 0 {
		return nil, false, trace
	}
	schema := objectSchema(map[string]any{"tools": map[string]any{"type": "array", "maxItems": chatToolPreselectFallback, "items": map[string]any{"type": "string", "enum": names}}}, []string{"tools"}, false)
	messages := []map[string]any{
		{"role": "system", "content": "你为聊天中的角色挑选这一轮需要用到的工具。根据最近的对话，从 options 里选出角色为了回应最后一条消息而需要行动的工具（例如记录约定、查看以前的动态、改变所在地点）；只是聊天就返回空数组。最多选 3 个，只返回 JSON。"},
		{"role": "user", "content": jsonString(map[string]any{"recent_dialogue": query, "options": options})},
	}
	llmCtx, cancel := context.WithTimeout(withAgentModelRoute(ctx, FormalAgentReplyActionCheck, chatToolPreselectSchema), chatToolPreselectBudget(ctx, chatToolPreselectLLMBudget))
	defer cancel()
	result, err := a.runFormalStructuredTask(llmCtx, FormalAgentReplyActionCheck, messages, nil, chatToolPreselectSchema, schema, false, nil)
	if err != nil {
		trace["error"] = err.Error()
		return nil, false, trace
	}
	known := map[string]bool{}
	for _, item := range pool {
		known[item.Name] = true
	}
	selected := []string{}
	for _, raw := range arrayValue(result.Completion.Structured["tools"]) {
		if name := stringValue(raw); known[name] && len(selected) < chatToolPreselectFallback {
			selected = append(selected, name)
		}
	}
	trace["selected"] = selected
	return selected, true, trace
}
