package core

import (
	"strings"
	"testing"
)

// T-420: the developing self stays out of chat contexts and remains available
// to reflection, daily review and goal evaluation.
func TestDevelopingSelfLeavesChatContexts(t *testing.T) {
	projection := ContextProjection{DevelopingSelf: []map[string]any{{"category": "self_pattern", "claim": "我一忙起来就不回消息", "confidence": 0.7}}}
	for _, surface := range []ProviderContextSurface{ProviderContextSurfaceConversationMain, ProviderContextSurfaceFactOnlyCognition, ProviderContextSurfaceFactOnlyReply, ProviderContextSurfaceTakeoverReply, ProviderContextSurfaceWakeUp} {
		if _, ok := compactCognitionContextForSurface(projection, surface)["developing_self"]; ok {
			t.Errorf("%s still carries developing_self", surface)
		}
	}
	for _, surface := range []ProviderContextSurface{ProviderContextSurfaceReflection, ProviderContextSurfaceDailyReview, ProviderContextSurfaceGoalEvaluation, ProviderContextSurfaceNativeCognition} {
		if _, ok := compactCognitionContextForSurface(projection, surface)["developing_self"]; !ok {
			t.Errorf("%s lost developing_self", surface)
		}
	}
	if rendered := renderChatRuntimeMarkdown(compactCognitionContextForSurface(projection, ProviderContextSurfaceConversationMain)); strings.Contains(rendered, "正在形成的自我认识") || strings.Contains(rendered, "我一忙起来就不回消息") {
		t.Fatalf("chat markdown still shows the developing self:\n%s", rendered)
	}
}
