package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseReplyTextSplitsInterleavedActionsAndThoughts(t *testing.T) {
	text := "（低头搅了搅咖啡）嗯……其实我也没生气。（抬眼看了你一下）就是有点在意，\n你明明早就知道了。（心里想：有点委屈）算了（心声：其实还是在意）"
	got := parseReplyText(text)
	want := []replyPart{
		{replyPartAction, "低头搅了搅咖啡"},
		{replyPartSpeech, "嗯……其实我也没生气。"},
		{replyPartAction, "抬眼看了你一下"},
		{replyPartSpeech, "就是有点在意，"},
		{replyPartSpeech, "你明明早就知道了。"},
		{replyPartThought, "有点委屈"},
		{replyPartSpeech, "算了"},
		{replyPartThought, "其实还是在意"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts = %#v", got)
	}
}

func TestParseReplyTextKeepsUnbalancedParenthesesAsSpeech(t *testing.T) {
	got := parseReplyText("我想说（但是没说完")
	if len(got) != 1 || got[0] != (replyPart{replyPartSpeech, "我想说（但是没说完"}) {
		t.Fatalf("parts = %#v", got)
	}
}

func TestCanonicalReplyTextRoundTrips(t *testing.T) {
	parts := []replyPart{
		{replyPartAction, "把杯子放回桌上，停了一会儿。"},
		{replyPartSpeech, "没有。"},
		{replyPartSpeech, "只是觉得，你可以早点告诉我。"},
		{replyPartThought, "其实在意的，是他有没有把我的话放在心上。"},
	}
	text := canonicalReplyText(parts)
	if text != "（把杯子放回桌上，停了一会儿。）没有。\n只是觉得，你可以早点告诉我。（心声：其实在意的，是他有没有把我的话放在心上。）" {
		t.Fatalf("text = %q", text)
	}
	if got := parseReplyText(text); !reflect.DeepEqual(got, parts) {
		t.Fatalf("round trip = %#v", got)
	}
}

func TestNormalizeReplyPartsMovesParenthesesOutOfSpeech(t *testing.T) {
	parts, err := normalizeReplyParts([]any{
		map[string]any{"type": "speech", "text": "（笑）好呀"},
		map[string]any{"type": "action", "text": "（伸了个懒腰）"},
		map[string]any{"type": "action", "text": "心声：终于下班了"},
		map[string]any{"type": "thought", "text": "  "},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []replyPart{{replyPartAction, "笑"}, {replyPartSpeech, "好呀"}, {replyPartAction, "伸了个懒腰"}, {replyPartThought, "终于下班了"}}
	if !reflect.DeepEqual(parts, want) {
		t.Fatalf("parts = %#v", parts)
	}
}

func TestNormalizeReplyPartsRequiresVisiblePart(t *testing.T) {
	if _, err := normalizeReplyParts([]any{map[string]any{"type": "thought", "text": "不想说话"}}); err == nil {
		t.Fatal("thought-only reply accepted")
	}
	if _, err := normalizeReplyParts([]any{map[string]any{"type": "narration", "text": "x"}}); err == nil {
		t.Fatal("unknown part type accepted")
	}
}

func TestAdoptReplyPartsAcceptsPlainText(t *testing.T) {
	args, err := adoptReplyParts(map[string]any{"text": "（点头）好。"})
	if err != nil {
		t.Fatal(err)
	}
	if args["text"] != "（点头）好。" || len(arrayValue(args["parts"])) != 2 {
		t.Fatalf("args = %#v", args)
	}
	if replyArgumentText(map[string]any{"parts": []any{map[string]any{"type": "speech", "text": "嗯"}, map[string]any{"type": "thought", "text": "累"}}}) != "嗯（心声：累）" {
		t.Fatal("replyArgumentText ignored parts")
	}
}

func TestDirectMainReplySchemaUsesParts(t *testing.T) {
	schema := (directMainReplyCapability{}).Definition().InputSchema
	properties := mapValue(schema["properties"])
	if _, ok := properties["text"]; ok {
		t.Fatal("direct reply still offers text")
	}
	if _, ok := properties["parts"]; !ok || !strings.Contains(jsonString(schema["required"]), "parts") {
		t.Fatalf("schema = %s", jsonString(schema))
	}
	normalized, err := normalizeNativeModelArguments([]byte(`{"text":"（笑）好呀","decision":{"response_intent":"答应"}}`), (directMainReplyCapability{}).Definition())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(normalized), `"type":"action"`) || strings.Contains(string(normalized), `"text":"（笑）好呀"`) {
		t.Fatalf("plain text reply was not split: %s", normalized)
	}
}

func TestLabelledPrivateReplyNormalizesWithoutRewritingOrdinaryText(t *testing.T) {
	raw := "speech:好\nspeech：走吧\naction:（戴上帽子）\nthought:快下雨了"
	want := "好\n走吧\n（戴上帽子）\n（心声：快下雨了）"
	for _, args := range []map[string]any{{"text": raw}, {"parts": []any{map[string]any{"type": "speech", "text": raw}}}} {
		for i := 0; i < 2; i++ {
			out, err := adoptReplyParts(args)
			if err != nil || out["text"] != want || len(arrayValue(out["parts"])) != 4 {
				t.Fatalf("pass %d: %#v %v", i, out, err)
			}
			args = out
		}
	}
	if got := canonicalReplyLines("speech:\naction:"); got != "" {
		t.Fatalf("empty labelled reply produced %q", got)
	}
	for _, plain := range []string{"他说 action: 点头", "reaction: 好", "（想起\naction:旧稿）", "```txt\naction:示例\n```"} {
		if got := canonicalReplyLines(plain); got != plain {
			t.Fatalf("altered %q: %q", plain, got)
		}
	}
}

func TestLegacyLabelledPublicationReplayKeepsOriginalIdentity(t *testing.T) {
	stored := "speech:好\naction:点头"
	for _, current := range []string{"好\n（点头）", "好（点头）"} {
		if !matchesPublishedReplyText(stored, current) {
			t.Fatal("old identity should survive normalization", current)
		}
	}
	if matchesPublishedReplyText(stored, "好（摇头）") || matchesPublishedReplyText("好\n（点头）", "好（点头）") {
		t.Fatal("accepted a changed payload")
	}
}

// T-351: a model put the action text under "action" instead of "text" and
// leaked a </span> into speech; the whole reply used to fail schema validation.
func TestDirectReplyRepairsMisnamedPartTextAndStrayMarkup(t *testing.T) {
	raw := `{"decision":{"action_type":"reply","influences":[],"response_intent":"show a piece"},"parts":[` +
		`{"text":"有一张完成度比较高的，你可以看看。","type":"speech"},` +
		`{"action":"手指在屏幕上滑动，点开相册。","type":"action"},` +
		`{"text":"（有些羞涩）</span>\n\n这是我上个月完成的一张。\n\n（心声：呼...希望他喜欢）","type":"speech"},` +
		`{"thought":"别太在意。"},` +
		`{"content":"把手机放下。","type":"action"}]}`
	definition := directMainReplyCapability{}.Definition()
	definition.Name = conversationReplyCapabilityName
	normalized, err := normalizeNativeModelArguments([]byte(raw), definition)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	args, err := adoptReplyParts(decodeObject(normalized))
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	want := "有一张完成度比较高的，你可以看看。（手指在屏幕上滑动，点开相册。）（有些羞涩）这是我上个月完成的一张。（心声：呼...希望他喜欢）（心声：别太在意。）（把手机放下。）"
	if got := stringValue(args["text"]); got != want {
		t.Fatalf("text = %q\nwant  %q", got, want)
	}
	if strings.Contains(string(normalized), "span") {
		t.Fatalf("markup kept: %s", normalized)
	}
}

func TestDirectReplyRepairsDoubleEncodedParts(t *testing.T) {
	raw := `{"decision":{"response_intent":"x"},"parts":"[{\"type\":\"action\",\"action\":\"点点头。\"},{\"type\":\"speech\",\"text\":\"好。\"}]"}`
	definition := directMainReplyCapability{}.Definition()
	definition.Name = conversationReplyCapabilityName
	normalized, err := normalizeNativeModelArguments([]byte(raw), definition)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got := replyArgumentText(decodeObject(normalized)); got != "（点点头。）好。" {
		t.Fatalf("text = %q", got)
	}
}
