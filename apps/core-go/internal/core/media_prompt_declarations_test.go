package core

import (
	"context"
	"strings"
	"testing"
)

// The prompt model writes the prose; the capture declarations come from
// Core's plan. A model that copies them back wrong, or leaves them out, no
// longer fails the picture.
func TestMediaPromptDeclarationsComeFromThePlan(t *testing.T) {
	concept := mediaPreparedConcept(t, "对着镜头笑着自拍，展示今天的针织开衫", mediaTestPlan("person", "present", "yes", "full"), mediaTestContext("A"))
	plan := mapValue(concept["media_capture_plan"])
	for name, output := range map[string]map[string]any{
		"wrong copy": {"prompt": "嘴角上扬的自拍，身穿针织开衫，画面中不出现任何文字", "declared_human_presence": "none", "self_in_frame": "unknown", "capture_method": "mirror_selfie", "declared_human_count": 3, "used_subject_ids": []any{"self"}, "used_reference_ids": []any{}},
		"omitted":    {"prompt": "嘴角上扬的自拍，身穿针织开衫，画面中不出现任何文字", "used_subject_ids": []any{"self"}, "used_reference_ids": []any{}},
	} {
		normalized, repairs, err := normalizeMediaPrompt(context.Background(), concept, func(context.Context, map[string]any) (map[string]any, error) { return cloneMap(output), nil })
		if err != nil || repairs != 0 {
			t.Fatalf("%s: repairs=%d err=%v", name, repairs, err)
		}
		if normalized["declared_human_presence"] != plan["human_presence"] || normalized["self_in_frame"] != plan["self_in_frame"] || normalized["capture_method"] != plan["capture_method"] || len(normalized) != 7 {
			t.Fatalf("%s: declarations not from the plan: %v", name, normalized)
		}
		if err := validateMediaNormalization(concept, normalized); err != nil {
			t.Fatalf("%s: stored output does not revalidate: %v", name, err)
		}
	}
	properties := mapValue(mediaNormalizationSchema()["properties"])
	for _, key := range []string{"declared_human_presence", "self_in_frame", "capture_method", "declared_human_count"} {
		if _, asked := properties[key]; asked {
			t.Fatalf("model is still asked to restate %s", key)
		}
	}
}

// The prose checks are unchanged: a selfie phrase in a no-human picture is
// still refused after the one repair.
func TestMediaPromptProseStillCheckedAgainstPlan(t *testing.T) {
	concept := mediaPreparedConcept(t, "无人的街道", mediaTestPlan("landscape", "none", "no", "unknown"), mediaTestContext("FACE"))
	_, repairs, err := normalizeMediaPrompt(context.Background(), concept, func(context.Context, map[string]any) (map[string]any, error) {
		return map[string]any{"prompt": "A handheld phone self-capture; the phone camera defines the viewpoint.", "used_subject_ids": []any{}, "used_reference_ids": []any{}}, nil
	})
	if err == nil || repairs != 1 || !strings.Contains(err.Error(), "media_prompt_validation_failed") {
		t.Fatalf("prose conflict accepted: repairs=%d err=%v", repairs, err)
	}
	_, _, err = normalizeMediaPrompt(context.Background(), concept, func(context.Context, map[string]any) (map[string]any, error) {
		return map[string]any{"prompt": "空无一人的街道", "used_subject_ids": []any{"self"}, "used_reference_ids": []any{}}, nil
	})
	if err == nil {
		t.Fatal("self subject accepted in a no-human picture")
	}
}
