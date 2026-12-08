package core

import (
	"context"
	"strings"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// T-413: the 12-08 probe replies, as the direct reply Tool would carry them.
const replyTagsOutfitPhotoFixture = `{"parts":[{"type":"speech","text":"好啦好啦，这就去！真的去啦～"},{"type":"speech","text":"[换装: 黑色吊带裙]\n[拍照: 卧室全身镜前，手抓着裙摆的一角，脸颊红扑扑的]"}],"decision":{"response_intent":"reply"}}`

const replyTagsUnownedFixture = `{"parts":[{"type":"speech","text":"等我一下喔，这件裙子系带有点难弄……\n[换装: 白色蕾丝裙、白色凉鞋]"}]}`

func TestReplyActionTagsAreReadAndRemoved(t *testing.T) {
	text := "好啦，等我一下哈～\n\n[换装: 红色碎花连衣裙]\n【拍照：卧室全身镜前，双手叉腰】\n[出发]"
	tags := extractReplyActionTags(text)
	if len(tags) != 3 || tags[0] != (replyActionTag{replyTagOutfit, "红色碎花连衣裙"}) || tags[1] != (replyActionTag{replyTagPicture, "卧室全身镜前，双手叉腰"}) || tags[2].Kind != replyTagGo {
		t.Fatalf("tags = %#v", tags)
	}
	if got := stripReplyActionTags(text); got != "好啦，等我一下哈～" {
		t.Fatalf("stripped = %q", got)
	}
	// Ordinary brackets stay.
	for _, keep := range []string{"[害羞] 嘿嘿", "看[这个]", "第一段\n\n第二段"} {
		if got := stripReplyActionTags(keep); got != keep {
			t.Fatalf("%q became %q", keep, got)
		}
	}
	if got := replyTagItems("黑色吊带裙、黑色长筒袜，红色高跟鞋+黑色吊带裙"); strings.Join(got, "|") != "黑色吊带裙|黑色长筒袜|红色高跟鞋" {
		t.Fatalf("items = %v", got)
	}
}

func TestReplyActionTagsNeverReachPublishedTextOrPreview(t *testing.T) {
	args, err := adoptReplyParts(decodeObject([]byte(replyTagsOutfitPhotoFixture)))
	if err != nil {
		t.Fatal(err)
	}
	if text := stringValue(args["text"]); text != "好啦好啦，这就去！真的去啦～" || len(arrayValue(args["parts"])) != 1 {
		t.Fatalf("adopted = %#v", args)
	}
	// Plain text instead of parts.
	plain, err := adoptReplyParts(map[string]any{"text": "换好啦～\n[换装: 米色针织开衫]"})
	if err != nil || stringValue(plain["text"]) != "换好啦～" {
		t.Fatalf("plain = %#v, %v", plain, err)
	}
	// A reply that is only a tag has nothing to send.
	if _, err := adoptReplyParts(map[string]any{"parts": []any{map[string]any{"type": "speech", "text": "[拍照: 自拍]"}}}); err == nil {
		t.Fatal("a tag-only reply was accepted")
	}
	for streamed, want := range map[string]string{
		"换好啦～\n[换":         "换好啦～",
		"换好啦～\n【换装：红色":     "换好啦～",
		"换好啦～\n[换装: 红色碎花]": "换好啦～",
		"看[这个":             "看[这个",
	} {
		if got := stripPartialReplyActionTag(streamed); got != want {
			t.Fatalf("preview %q = %q, want %q", streamed, got, want)
		}
	}
}

func TestReplyActionTagsRunWithoutClaimQuestions(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"who is in the picture": "me",
	}, nil)
	plan := invoker.planReplyEffects(context.Background(), []byte(replyTagsOutfitPhotoFixture), func(context.Context) ([]map[string]any, []map[string]any, error) {
		return []map[string]any{
			{"id": "slip-1", "slot": "dress", "description": "黑色吊带裙", "availability": "available"},
			{"id": "top-1", "slot": "top", "description": "白色短袖T恤", "availability": "available"},
		}, nil, nil
	})
	if !plan.Image || plan.ImageInFrame != "me" || plan.PictureScene == "" || strings.Join(plan.WearItemIDs, ",") != "slip-1" || len(plan.TrialItems) != 0 {
		t.Fatalf("plan = %#v", plan)
	}
	// The tagged kinds are not asked; the item matched by name needs no
	// second request.
	asked := jsonString(fake.requests)
	if len(fake.requests) != 1 || strings.Contains(asked, "takes a photo, sends a picture") || strings.Contains(asked, "changes into, puts on") {
		t.Fatalf("requests = %s", asked)
	}
	if intent := replyEffectImageIntent(plan); !strings.Contains(intent, "画面：卧室全身镜前") || strings.Contains(intent, "[拍照") {
		t.Fatalf("intent = %q", intent)
	}

	// With System One off the tags still run.
	invoker, fake = replyEffectsInvoker(t, nil, func(c *decision.Config) { c.Enabled = false })
	plan = invoker.planReplyEffects(context.Background(), []byte(replyTagsOutfitPhotoFixture), func(context.Context) ([]map[string]any, []map[string]any, error) {
		return []map[string]any{{"id": "slip-1", "slot": "dress", "description": "黑色吊带裙", "availability": "available"}}, nil, nil
	})
	if !plan.Image || plan.ImageInFrame != "me" || strings.Join(plan.WearItemIDs, ",") != "slip-1" || len(fake.requests) != 0 {
		t.Fatalf("system one off: plan=%#v requests=%d", plan, len(fake.requests))
	}

	// A tag never repeats what already ran this turn.
	invoker, _ = replyEffectsInvoker(t, nil, nil)
	invoker.trace.AppendInvocation(CapabilityInvocation{CallID: "img", CapabilityName: "media.image.generate"})
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyTagsOutfitPhotoFixture), nil); plan.Image {
		t.Fatalf("picture repeated: %#v", plan)
	}
}

func TestReplyActionTagGarmentsSheDoesNotOwnBecomeTryOns(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"puts on 「白色蕾丝裙」":    replyTagNotOwned,
		"garment is 「白色蕾丝裙」": "full_body",
		"puts on 「白色凉鞋」":     "item_2",
		"garment is 「白色凉鞋」":  "shoes",
	}, nil)
	plan := invoker.planReplyEffects(context.Background(), []byte(replyTagsUnownedFixture), func(context.Context) ([]map[string]any, []map[string]any, error) {
		return []map[string]any{
			{"id": "dress-1", "slot": "dress", "description": "红色碎花连衣裙", "availability": "available"},
			{"id": "sandal-1", "slot": "shoes", "description": "米色凉鞋（白色系带）", "availability": "available"},
			{"id": "sandal-2", "slot": "shoes", "description": "白色凉拖", "availability": "available"},
		}, nil, nil
	})
	if strings.Join(plan.WearItemIDs, ",") != "sandal-1" || len(plan.TrialItems) != 1 {
		t.Fatalf("plan = %#v", plan)
	}
	trial := plan.TrialItems[0]
	if trial["slot"] != "full_body" || trial["description"] != "白色蕾丝裙" || trial["item_kind"] != "wearable" {
		t.Fatalf("trial = %#v", trial)
	}
	if plan.empty() || len(fake.requests) != 2 {
		t.Fatalf("empty=%v requests=%d", plan.empty(), len(fake.requests))
	}
}

func TestMatchWardrobeNameNeedsOneClearItem(t *testing.T) {
	items := []map[string]any{
		{"id": "a", "description": "黑色吊带裙"},
		{"id": "b", "description": "黑色长筒袜"},
		{"id": "c", "description": "红色 高跟鞋"},
	}
	for name, want := range map[string]string{"黑色吊带裙": "a", "吊带裙": "a", "红色高跟鞋": "c", "黑色": "", "裙": "", "白色衬衫": ""} {
		if got := matchWardrobeName(name, items); got != want {
			t.Fatalf("%s → %q, want %q", name, got, want)
		}
	}
	if got := topReplyOption(map[string]float64{"a": 0.3, "b": 0.5, "unclear": 0.9}); got != "b" {
		t.Fatalf("top = %q", got)
	}
}
