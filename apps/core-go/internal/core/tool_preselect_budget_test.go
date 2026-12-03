package core

import (
	"context"
	"testing"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// All preselection stages share one overall budget: each waits at most
// min(its own budget, what remains), and nothing once it is spent.
func TestChatToolPreselectBudgetArithmetic(t *testing.T) {
	now := time.Now()
	deadline := now.Add(chatToolPreselectTotalBudget)
	if got := chatToolPreselectRemaining(chatToolPreselectEmbedWait, deadline, now); got != chatToolPreselectEmbedWait {
		t.Fatalf("a short stage keeps its own budget: %v", got)
	}
	if got := chatToolPreselectRemaining(chatToolPreselectSystemOneBudget, deadline, now.Add(3*time.Second)); got != chatToolPreselectTotalBudget-3*time.Second {
		t.Fatalf("a long stage is capped by the remaining total: %v", got)
	}
	if got := chatToolPreselectRemaining(chatToolPreselectLLMBudget, deadline, now.Add(chatToolPreselectTotalBudget+time.Second)); got > 0 {
		t.Fatalf("a spent total leaves no stage budget: %v", got)
	}
	if chatToolPreselectTotalBudget >= chatToolPreselectEmbedWait+chatToolPreselectSystemOneBudget+chatToolPreselectLLMBudget {
		t.Fatal("the overall budget must bound the serial stage budgets")
	}
	if got := chatToolPreselectBudget(context.Background(), chatToolPreselectLLMBudget); got != chatToolPreselectLLMBudget {
		t.Fatalf("outside preselection a stage keeps its own budget: %v", got)
	}
}

func TestChatToolPreselectionSpentBudgetSkipsEveryStage(t *testing.T) {
	calls := 0
	embed := keywordEmbedder("appointment")
	app := &App{chatToolEmbedder: func(ctx context.Context, text string) (string, []float64, error) {
		calls++
		return embed(ctx, text)
	}}
	ctx := context.WithValue(context.Background(), chatToolPreselectDeadlineKey{}, time.Now().Add(-time.Second))
	selected, trace := app.preselectChatTools(ctx, ContextProjection{CurrentUserText: "appointment"}, []CapabilityDefinition{{Name: "promise.propose"}}, decision.Scope{})
	if calls != 0 || len(selected) != 0 || trace["method"] != "none" {
		t.Fatalf("a spent budget must fall back to no preselection: calls=%d %v %v", calls, selected, trace)
	}
}
