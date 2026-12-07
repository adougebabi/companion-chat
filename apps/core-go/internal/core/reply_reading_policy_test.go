package core

import (
	"context"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

func TestReplyReadingPolicyByQuestion(t *testing.T) {
	answer := func(p map[string]float64) *decision.Answer { return &decision.Answer{Type: "choice", Probabilities: p} }
	cases := []struct {
		name     string
		question string
		guarded  decision.Outcome
		p        map[string]float64
		want     decision.Outcome
		rule     replyRule
	}{
		// Observed 12-07: both "better" options together clearly lead.
		{"feeling spread over better", "reply_affect", decision.Original, map[string]float64{"much_better": 0.39, "better": 0.26, "none": 0.16, "tense": 0.12, "worse": 0.04, "much_worse": 0.03}, "much_better", replyRuleDirection},
		{"feeling better wins inside", "reply_affect", decision.Original, map[string]float64{"much_better": 0.20, "better": 0.40, "none": 0.25, "tense": 0.05, "worse": 0.05, "much_worse": 0.05}, "better", replyRuleDirection},
		{"feeling unclear", "reply_affect", decision.Original, map[string]float64{"much_better": 0.15, "better": 0.15, "none": 0.30, "tense": 0.25, "worse": 0.10, "much_worse": 0.05}, decision.Original, replyRuleDirection},
		{"closer clearly ahead", "reply_relationship", decision.Original, map[string]float64{"closer": 0.56, "none": 0.37, "distant": 0.07}, "closer", replyRuleDirection},
		{"closer too close to none", "reply_relationship", decision.Original, map[string]float64{"closer": 0.45, "none": 0.43, "distant": 0.12}, decision.Original, replyRuleDirection},
		{"goal", "reply_goal", decision.Original, map[string]float64{"goal_1": 0.54, "none": 0.46}, decision.Original, replyRuleDirection},
		{"goal clear", "reply_goal", decision.Original, map[string]float64{"goal_1": 0.60, "none": 0.40}, "goal_1", replyRuleDirection},
		// Actions with side effects keep the global guard.
		{"picture leans yes", "reply_image", decision.Original, map[string]float64{"yes": 0.45, "no": 0.40, "unclear": 0.15}, decision.Original, replyRuleGuarded},
		{"outfit guarded yes", "reply_outfit", decision.Yes, map[string]float64{"yes": 0.8, "no": 0.1, "unclear": 0.1}, decision.Yes, replyRuleGuarded},
		{"promise tentative", "reply_promise", decision.Original, map[string]float64{"yes": 0.44, "no": 0.38, "unclear": 0.18}, decision.Yes, replyRuleTentative},
		{"promise leans no", "reply_promise", decision.Original, map[string]float64{"yes": 0.36, "no": 0.45, "unclear": 0.19}, decision.Original, replyRuleGuarded},
		{"promise guarded yes", "reply_promise", decision.Yes, map[string]float64{"yes": 0.8, "no": 0.1, "unclear": 0.1}, decision.Yes, replyRuleGuarded},
	}
	for _, c := range cases {
		got := judgeReplyQuestion(c.question, c.guarded, answer(c.p))
		if got.Outcome != c.want || got.Rule != c.rule {
			t.Fatalf("%s: got %v/%s want %v/%s", c.name, got.Outcome, got.Rule, c.want, c.rule)
		}
	}
	if got := judgeReplyQuestion("reply_affect", decision.Original, nil); got.Outcome != decision.Original {
		t.Fatalf("no answer must change nothing: %v", got)
	}
}

// Through the real System One request: the spread answers of 12-07 now move
// the feeling and relationship and leave the picture alone.
func TestReplyEffectsReadSpreadAnswersByQuestion(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, nil, nil)
	fake.probabilities = map[string]map[string]float64{
		"move the character's own feelings": {"much_better": 0.39, "better": 0.26, "none": 0.16, "tense": 0.12, "worse": 0.04, "much_worse": 0.03},
		"affect the relationship":           {"closer": 0.56, "none": 0.37, "distant": 0.07},
		"takes a photo, sends a picture":    {"yes": 0.45, "no": 0.40, "unclear": 0.15},
		"make or accept a promise":          {"yes": 0.44, "no": 0.38, "unclear": 0.18},
	}
	plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), replyEffectsWardrobe)
	if plan.Reading.Affect != "much_better" || plan.Reading.Relationship != "closer" || plan.Image {
		t.Fatalf("plan = %#v", plan)
	}
	if !plan.Promise || !plan.PromiseTentative {
		t.Fatalf("leaning promise not tentative: %#v", plan)
	}
	rules := map[string]string{}
	for _, question := range plan.Questions {
		rules[stringValue(question["question"])] = stringValue(question["rule"])
		if question["probabilities"] == nil {
			t.Fatalf("question recorded without probabilities: %v", question)
		}
	}
	if rules["reply_affect"] != "direction" || rules["reply_image"] != "guarded" || rules["reply_promise"] != "tentative" {
		t.Fatalf("rules = %v", rules)
	}
}
