package core

import (
	"context"
	"strings"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// A toy embedding: one dimension per keyword, so the test controls ranking.
func keywordEmbedder(keywords ...string) func(context.Context, string) (string, []float64, error) {
	return func(_ context.Context, text string) (string, []float64, error) {
		vector := make([]float64, len(keywords)+1)
		vector[len(keywords)] = 0.01
		for i, keyword := range keywords {
			if strings.Contains(strings.ToLower(text), keyword) {
				vector[i] = 1
			}
		}
		return "toy", vector, nil
	}
}

func TestChatToolPreselectionFallsBackToEmbeddingRanking(t *testing.T) {
	app := &App{chatToolEmbedder: keywordEmbedder("appointment", "moment", "relationship")}
	candidates := []CapabilityDefinition{
		{Name: "moment.inspect", Description: "Read moments."},
		{Name: "promise.propose", Description: "Record an appointment."},
		{Name: "relationship.lookup", Description: "Read a relationship."},
		{Name: "persona.detail", Description: "Read persona."},
	}
	projection := ContextProjection{CurrentUserText: "下周日两点广场见，这是我们的 appointment",
		RecentMessages: []map[string]any{{"text": "周末有空吗"}}}
	selected, trace := app.preselectChatTools(context.Background(), projection, candidates, decision.Scope{})
	if trace["method"] != "embedding" || len(selected) == 0 || selected[0] != "promise.propose" {
		t.Fatalf("appointment talk should bring promise.propose first: %v %v", selected, trace)
	}
	if len(selected) > chatToolPreselectFallback {
		t.Fatalf("fallback brought too many tools: %v", selected)
	}
}

func TestChatToolPreselectionWithoutEmbeddingOrSystemOneSelectsNothing(t *testing.T) {
	selected, trace := (&App{}).preselectChatTools(context.Background(), ContextProjection{CurrentUserText: "你好"}, []CapabilityDefinition{{Name: "promise.propose"}}, decision.Scope{})
	if len(selected) != 0 || trace["method"] != "none" {
		t.Fatalf("no ranking source must leave the catalog as the only route: %v %v", selected, trace)
	}
}

func TestChatPreselectQueryKeepsEarlierTurns(t *testing.T) {
	query := chatPreselectQuery(ContextProjection{CurrentUserText: "那就那天见吧", RecentMessages: []map[string]any{{"text": "下周日两点广场"}, {"text": "那就那天见吧"}}})
	if !strings.Contains(query, "广场") || strings.Count(query, "那就那天见吧") != 1 {
		t.Fatalf("query lost context or duplicated the current message: %q", query)
	}
}

func TestSystemOneToolsFromDistribution(t *testing.T) {
	known := map[string]bool{"memory.recall": true, "moment.inspect": true, "promise.propose": true}
	close := `{"answers":{"q_0001":{"choice":"memory.recall","probabilities":{"memory.recall":0.48,"moment.inspect":0.44,"none":0.06,"promise.propose":0.01}}}}`
	if picks, ok := systemOneToolsFromDistribution(close, known); !ok || len(picks) != 2 || picks[0] != "memory.recall" || picks[1] != "moment.inspect" {
		t.Fatalf("two close tools should both be kept: %v %v", picks, ok)
	}
	chat := `{"answers":{"q_0001":{"choice":"none","probabilities":{"none":0.648,"memory.recall":0.07,"moment.inspect":0.06}}}}`
	if picks, ok := systemOneToolsFromDistribution(chat, known); !ok || len(picks) != 0 {
		t.Fatalf("most likely none means plain chat: %v %v", picks, ok)
	}
	if _, ok := systemOneToolsFromDistribution(`{"answers":{}}`, known); ok {
		t.Fatal("no distribution must fall back")
	}
}

// With System One off, the chat's text model answers the tool question through the
// real provider path, and only offered tools come back.
func TestChatToolPreselectLLMAnswersThroughTheProvider(t *testing.T) {
	asked := 0
	router := newFakeProviderRouter().on(chatToolPreselectSchema, func(payload map[string]any) fakeProviderResult {
		asked++
		return fakeProviderResult{Structured: map[string]any{"tools": []any{"promise.propose"}}}
	})
	ctx, _, app, _, _, _ := setupMixedMediaReplyTurnWithTransport(t, "preselect-llm", router)
	app.skipChatToolPreselectLLM = false
	selected, decided, trace := app.llmSelectChatTools(ctx, "约下周日两点在广场见面", []rankedTool{{Name: "promise.propose", Purpose: "promise.propose：记录约定"}, {Name: "moment.recall", Purpose: "moment.recall：查看动态"}})
	if !decided || asked != 1 || len(selected) != 1 || selected[0] != "promise.propose" {
		t.Fatalf("LLM preselection: decided=%v asked=%d selected=%v trace=%v", decided, asked, selected, trace)
	}
}
