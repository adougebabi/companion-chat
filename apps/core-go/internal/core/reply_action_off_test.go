package core

import (
	"strings"
	"testing"
)

// withReplyActionsOffered turns the action part back on for tests of the
// action machinery that stays in place while actions are not offered.
func withReplyActionsOffered(t *testing.T) {
	t.Helper()
	previous := replyActionOffered
	replyActionOffered = true
	t.Cleanup(func() { replyActionOffered = previous })
}

func TestDirectReplyWithoutActionsDropsAndRejectsActions(t *testing.T) {
	if replyActionOffered {
		t.Fatal("actions are expected to be off (T-351)")
	}
	schema := jsonString(replyPartsSchema())
	if strings.Contains(schema, `"action"`) || !strings.Contains(schema, `"thought"`) {
		t.Fatalf("parts schema still offers action: %s", schema)
	}
	if strings.Contains((directMainReplyCapability{}).Definition().Description, "action and thought") {
		t.Fatal("reply tool description still mentions action parts")
	}
	parts, err := normalizeReplyParts([]any{
		map[string]any{"type": "speech", "text": "等我一下（拿起手机拍了张全身照）"},
		map[string]any{"type": "action", "text": "把照片发了过去"},
		map[string]any{"type": "thought", "text": "希望她喜欢"},
	})
	if err != nil || len(parts) != 2 || parts[0] != (replyPart{Type: replyPartSpeech, Text: "等我一下"}) || parts[1].Type != replyPartThought {
		t.Fatalf("parts = %#v, %v", parts, err)
	}
	if _, err := normalizeReplyParts([]any{map[string]any{"type": "action", "text": "拍了张照片发过去"}}); err == nil || !strings.Contains(err.Error(), "speech") {
		t.Fatalf("action-only reply was accepted: %v", err)
	}
	repaired := repairReplyPartItems([]any{map[string]any{"type": "action", "text": "挥手"}, map[string]any{"type": "speech", "text": "嗨"}})
	if len(repaired) != 1 || mapValue(repaired[0])["type"] != replyPartSpeech {
		t.Fatalf("repair kept the action: %#v", repaired)
	}
	if only := repairReplyPartItems([]any{map[string]any{"type": "action", "text": "挥手"}}); len(only) != 1 {
		t.Fatalf("action-only repair must be left for the schema: %#v", only)
	}
	if got := replyHistoryTextForModel("好呀（拍了张照片发过去）（心声：她会喜欢吧）"); got != "好呀（心声：她会喜欢吧）" {
		t.Fatalf("history = %q", got)
	}
	if got := replyHistoryTextForModel("（摸摸头）"); got != "（摸摸头）" {
		t.Fatalf("action-only history must stay: %q", got)
	}
	if strings.Contains(directChatProtocol, "action") || !strings.Contains(directChatProtocol, "直接调用 media.image.generate") {
		t.Fatal("direct chat protocol still describes action parts")
	}
}
