package browser

import "testing"

func TestBrowserPageMapsPendingMediaWithoutInternalIDs(t *testing.T) {
	page := browserPage(map[string]any{
		"conversation": map[string]any{"id": "conv-1", "created_by_actor_id": "human-1", "revision": 1},
		"participants": []any{},
		"messages":     []any{},
		"pending_media": []any{
			map[string]any{
				"id":            "pending_media_abc123",
				"fluctlight_id": "fl-1",
				"status":        "generating",
				"created_at":    "2026-12-04T06:00:00Z",
			},
			map[string]any{
				"id":            "pending_media_def456",
				"fluctlight_id": "fl-1",
				"status":        "failed",
				"created_at":    "2026-12-04T06:01:00Z",
			},
		},
	})
	items, ok := page["pendingMedia"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("expected 2 pendingMedia items, got %#v", page["pendingMedia"])
	}
	first := items[0].(map[string]any)
	if first["id"] != "pending_media_abc123" || first["fluctlightId"] != "fl-1" || first["status"] != "generating" || first["createdAt"] != "2026-12-04T06:00:00Z" {
		t.Fatalf("unexpected first pendingMedia item: %#v", first)
	}
	second := items[1].(map[string]any)
	if second["status"] != "failed" {
		t.Fatalf("expected second status=failed, got %#v", second["status"])
	}
}
