package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// context.select only asks about recalled material, one readable passage per
// question, and keeps runtime facts without asking.
func TestSystemOneContextSelectAsksOnlyAboutRecalledMaterial(t *testing.T) {
	var requests []decision.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request decision.Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		requests = append(requests, request)
		answers := map[string]any{}
		for id, question := range request.Questions {
			choice := "yes"
			if strings.Contains(question.Instructions, "上周去海边") {
				choice = "no"
			}
			probabilities := map[string]float64{"yes": 0.05, "no": 0.05, "unclear": 0.05}
			probabilities[choice] = 0.9
			answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": 0.9, "probabilities": probabilities}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}

	input := WorkingMemoryInput{
		RuntimeFacts: []PromptFragment{{Kind: PromptFragmentRuntimeFact, Content: map[string]any{"kind": "wardrobe", "value": []any{"雾霾蓝格纹百褶裙"}}, SourceRefs: []string{"runtime:wardrobe"}}},
		RetrievedMemories: []PromptFragment{
			{Kind: PromptFragmentRetrievedMemory, Content: map[string]any{"content": "上周去海边看日落", "importance": 0.4}, SourceRefs: []string{"memory-sea"}},
			{Kind: PromptFragmentRetrievedMemory, Content: map[string]any{"content": "答应周六一起去漫展出 cos", "importance": 0.8}, SourceRefs: []string{"memory-cos"}},
		},
		Summaries: []PromptFragment{{Kind: PromptFragmentSummary, Content: map[string]any{"summary": "聊了最近的插画委托", "open_threads": []any{"还没回复委托的报价"}}, SourceRefs: []string{"summary-1"}}},
	}
	selected, err := app.selectSystemOneContext(context.Background(), ContextProjection{FluctlightID: "actor"}, ProviderContextSurfaceConversationMain, "你今天没画画哦？或者出cos?", input)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || len(requests[0].Questions) != 3 {
		t.Fatalf("want one request with three questions, got %d requests", len(requests))
	}
	if requests[0].State != "当前输入：你今天没画画哦？或者出cos?" {
		t.Fatalf("state must be the current input only: %q", requests[0].State)
	}
	texts := []string{}
	for _, question := range requests[0].Questions {
		if strings.Contains(question.Instructions, "雾霾蓝") || strings.Contains(question.Instructions, "{") {
			t.Fatalf("runtime facts or JSON leaked into a question: %s", question.Instructions)
		}
		if question.Criteria["yes"] != "有帮助，应该保留" {
			t.Fatalf("criteria not in Chinese: %+v", question.Criteria)
		}
		texts = append(texts, question.Instructions)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"回想起的记忆：答应周六一起去漫展出 cos", "以前的对话摘要：聊了最近的插画委托\n未完成：还没回复委托的报价"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in questions:\n%s", want, joined)
		}
	}
	if len(selected.RuntimeFacts) != 1 || len(selected.Summaries) != 1 || len(selected.RetrievedMemories) != 1 || stringValue(mapValue(selected.RetrievedMemories[0].Content)["content"]) != "答应周六一起去漫展出 cos" {
		t.Fatalf("unexpected selection: %+v", selected)
	}
}
