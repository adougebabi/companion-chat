package core

import "testing"

// enableConversationDailyMemoryForTest turns the retired daily-episode
// pipeline back on for tests that still cover its legacy behavior.
func enableConversationDailyMemoryForTest(t *testing.T) {
	t.Helper()
	previous := conversationDailyMemoryEnabled
	conversationDailyMemoryEnabled = true
	t.Cleanup(func() { conversationDailyMemoryEnabled = previous })
}

func TestConversationDailyMemoryRetiredByDefault(t *testing.T) {
	if conversationDailyMemoryEnabled {
		t.Fatal("daily conversation episodes must not be generated as Memory by default")
	}
	if got := dailyMemoryReplay(conversationDailyMemoryRetired); got["status"] != "retired" {
		t.Fatalf("retired replay=%#v", got)
	}
}
