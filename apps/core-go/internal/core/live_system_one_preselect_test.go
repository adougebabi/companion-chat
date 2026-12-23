package core

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Opt-in: FLUCTLIGHT_LIVE_SYSTEM_ONE_ENDPOINT=https://.../v1/systemone (optional
// FLUCTLIGHT_LIVE_SYSTEM_ONE_TOKEN for a Bearer-protected gateway). Measures the
// real System One on chat tool preselection; logs answers and latency.
func TestLiveSystemOneChatToolPreselection(t *testing.T) {
	endpoint := strings.TrimSpace(os.Getenv("FLUCTLIGHT_LIVE_SYSTEM_ONE_ENDPOINT"))
	if endpoint == "" {
		t.Skip("set FLUCTLIGHT_LIVE_SYSTEM_ONE_ENDPOINT to call the real SystemOne")
	}
	if raw := os.Getenv("FLUCTLIGHT_LIVE_SYSTEM_ONE_BUDGET"); raw != "" {
		if budget, err := time.ParseDuration(raw); err == nil {
			chatToolPreselectSystemOneBudget = budget
		}
	}
	config := decision.DefaultConfig()
	config.Enabled, config.Endpoint = true, endpoint
	ids := 0
	store := &systemOneMemoryStore{}
	service := &decision.Service{Settings: &systemOneFixedSettings{config: config, secret: strings.TrimSpace(os.Getenv("FLUCTLIGHT_LIVE_SYSTEM_ONE_TOKEN"))}, Store: store, HTTP: &http.Client{Timeout: 70 * time.Second}, ID: func() string { ids++; return fmt.Sprint(ids) }}
	names := []string{"promise.propose", "moment.inspect", "relationship.lookup", "memory.recall", "schedule.replan", "scene_event", "persona.detail", "capability.request"}
	pool := []rankedTool{}
	for _, name := range names {
		pool = append(pool, rankedTool{Name: name, Purpose: chatToolPurpose(CapabilityDefinition{Name: name})})
	}
	for _, dialogue := range []string{
		"周末有空吗？\n那我们约下周日下午两点在广场见面吧",
		"你上次发的那条动态是什么来着？",
		"今天好累啊，随便聊聊吧",
		"你还记得我上周说我养了只猫吗？它叫什么来着",
		"说真的，我们俩现在算什么关系啊",
		"那就这么定了，周六早上十点咖啡馆，别迟到哦",
		"哈哈哈你好可爱",
	} {
		started := time.Now()
		selected, decided, trace := systemOneSelectChatTools(context.Background(), service, decision.Scope{ActorSelf: "live-system-one", RunID: fmt.Sprint(time.Now().UnixNano())}, dialogue, pool)
		for _, record := range store.records {
			t.Logf("  record %s outcome=%s reason=%s raw=%.500s", record.CandidateID, record.Outcome, record.Reason, record.RawResponse)
		}
		store.records = nil
		t.Logf("dialogue=%q decided=%v selected=%v elapsed=%s answers=%v err=%v", dialogue, decided, selected, time.Since(started).Round(time.Millisecond), trace["answers"], trace["error"])
	}
}
