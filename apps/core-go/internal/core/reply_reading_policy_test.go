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
		// Actions: yes must be the most likely answer (observed 12-07).
		{"picture sent 07:03", "reply_image", decision.Original, map[string]float64{"yes": 0.41331, "no": 0.36295, "unclear": 0.22374}, decision.Yes, replyRuleArgmax},
		{"picture refused 05:45", "reply_image", decision.Original, map[string]float64{"yes": 0.37403, "no": 0.41756, "unclear": 0.20841}, decision.Original, replyRuleArgmax},
		{"camera spin 05:46", "reply_image", decision.Original, map[string]float64{"yes": 0.23199, "no": 0.36084, "unclear": 0.40717}, decision.Original, replyRuleArgmax},
		{"picture yes too thin", "reply_image", decision.Original, map[string]float64{"yes": 0.34, "no": 0.33, "unclear": 0.33}, decision.Original, replyRuleArgmax},
		{"outfit guarded yes", "reply_outfit", decision.Yes, map[string]float64{"yes": 0.8, "no": 0.1, "unclear": 0.1}, decision.Yes, replyRuleArgmax},
		{"outfit kept 05:46", "reply_outfit", decision.No, map[string]float64{"yes": 0.12, "no": 0.70, "unclear": 0.18}, decision.No, replyRuleArgmax},
		{"subject me 05:45", "reply_image_subject", decision.Original, map[string]float64{"me": 0.6376, "nobody": 0.1521, "others": 0.1403, "me_with_others": 0.0700}, "me", replyRuleDirection},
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
// the feeling and relationship; a picture that is not the top answer stays.
func TestReplyEffectsReadSpreadAnswersByQuestion(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, nil, nil)
	fake.probabilities = map[string]map[string]float64{
		"move the character's own feelings": {"much_better": 0.39, "better": 0.26, "none": 0.16, "tense": 0.12, "worse": 0.04, "much_worse": 0.03},
		"affect the relationship":           {"closer": 0.56, "none": 0.37, "distant": 0.07},
		"takes a photo, sends a picture":    {"yes": 0.36, "no": 0.42, "unclear": 0.22},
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
	if rules["reply_affect"] != "direction" || rules["reply_image"] != "argmax" || rules["reply_promise"] != "tentative" {
		t.Fatalf("rules = %v", rules)
	}
}

// T-409: one choice says whether and when the plans change.
func TestReplyPlanReadsNowLaterOrNone(t *testing.T) {
	for name, tc := range map[string]struct {
		p    map[string]float64
		want string
	}{
		"leaving now":          {map[string]float64{"now": 0.39, "later": 0.12, "none": 0.49}, "now"},
		"a later change":       {map[string]float64{"now": 0.10, "later": 0.55, "none": 0.35}, "later"},
		"kept as it was":       {map[string]float64{"now": 0.25, "later": 0.15, "none": 0.60}, "none"},
		"too little to change": {map[string]float64{"now": 0.20, "later": 0.10, "none": 0.30, "unclear": 0.40}, ""},
		"tie goes to now":      {map[string]float64{"now": 0.30, "later": 0.30, "none": 0.40}, "now"},
	} {
		if got := replyPlanReading(tc.p); got != tc.want {
			t.Fatalf("%s: got %q, want %q", name, got, tc.want)
		}
	}
	judged := judgeReplyQuestion("reply_plan", decision.Original, &decision.Answer{Probabilities: map[string]float64{"now": 0.39, "later": 0.12, "none": 0.49}})
	if judged.Outcome != replyPlanNow || judged.Rule != replyRuleArgmax {
		t.Fatalf("judged = %#v", judged)
	}
}
