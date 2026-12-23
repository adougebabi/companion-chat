package core

import (
	"sort"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Reply questions are not all equal (T-396). The small System One model
// spreads probability over neighbouring options ("much_better" 0.39, "better"
// 0.26), and the global guard (one option >= 0.65 and >= 0.15 ahead) dropped
// nearly every reading, so mood, relationships and promises never moved.
// Core now judges each question by what acting on it costs:
//
//   - readings (feeling, relationship, goal) sum the options of one direction
//     and take the leading direction when it is clearly ahead. A wrong reading
//     costs one bounded step (a relationship moves 0.03).
//   - actions (picture, clothes, plan change) are taken when "yes" is the
//     most likely answer and holds at least 0.35. Observed 12-07: a reply
//     saying "这张可以了吗？" scored yes 0.41 / no 0.36 / unclear 0.22 and
//     sent nothing under the global guard, while a refusal ("不太方便单独
//     拍照", yes 0.37 / no 0.42) and a camera spin (unclear 0.41 / no 0.36 /
//     yes 0.23) stay no. The person asked for what the reply says to happen;
//     a wrong yes produces one picture or outfit that the receipt records.
//   - a promise that leans yes without passing the guard is "tentative": the
//     promise extraction must then confirm that the reply really makes one.
const (
	replyReadingMinShare = 0.45
	replyReadingMinLead  = 0.10
	replyPromiseLeanMin  = 0.35
	replyActionMinYes    = 0.35
)

type replyRule string

const (
	replyRuleGuarded   replyRule = "guarded"
	replyRuleDirection replyRule = "direction"
	replyRuleTentative replyRule = "tentative"
	replyRuleArgmax    replyRule = "argmax"
)

// replyActionYes: "yes" is the single most likely answer with a real share.
func replyActionYes(probabilities map[string]float64) bool {
	yes := probabilities["yes"]
	if yes < replyActionMinYes {
		return false
	}
	for option, value := range probabilities {
		if option != "yes" && value >= yes {
			return false
		}
	}
	return true
}

// replyPlanReading (T-409): the plans change when now+later is the most
// likely group with a real share, like an action's yes; then the more likely
// of now and later says when (now on a tie: the reply is about this moment).
func replyPlanReading(probabilities map[string]float64) string {
	change := probabilities[replyPlanNow] + probabilities[replyPlanLater]
	if change < replyActionMinYes {
		return ""
	}
	for option, value := range probabilities {
		if option != replyPlanNow && option != replyPlanLater && value >= change {
			return replyPlanNone
		}
	}
	if probabilities[replyPlanNow] >= probabilities[replyPlanLater] {
		return replyPlanNow
	}
	return replyPlanLater
}

// replyAffectDirections groups the feeling options by direction.
var replyAffectDirections = map[string][]string{
	"better": {"much_better", "better"},
	"worse":  {"worse", "much_worse"},
	"tense":  {"tense"},
	"none":   {"none"},
}

// replyDirection returns the leading direction of probabilities grouped into
// directions, or "" when no direction holds a clear share and lead.
func replyDirection(probabilities map[string]float64, directions map[string][]string) string {
	type share struct {
		name  string
		value float64
	}
	shares := make([]share, 0, len(directions))
	for name, options := range directions {
		total := 0.0
		for _, option := range options {
			total += probabilities[option]
		}
		shares = append(shares, share{name, total})
	}
	sort.Slice(shares, func(i, j int) bool {
		if shares[i].value != shares[j].value {
			return shares[i].value > shares[j].value
		}
		return shares[i].name < shares[j].name
	})
	if len(shares) == 0 || shares[0].value < replyReadingMinShare {
		return ""
	}
	if len(shares) > 1 && shares[0].value-shares[1].value < replyReadingMinLead {
		return ""
	}
	return shares[0].name
}

// replyAffectReading picks the feeling: the leading direction, and within
// "better"/"worse" the stronger option when it is at least as likely.
func replyAffectReading(probabilities map[string]float64) string {
	switch replyDirection(probabilities, replyAffectDirections) {
	case "better":
		if probabilities["much_better"] >= probabilities["better"] {
			return "much_better"
		}
		return "better"
	case "worse":
		if probabilities["much_worse"] >= probabilities["worse"] {
			return "much_worse"
		}
		return "worse"
	case "tense":
		return "tense"
	case "none":
		return turnReadingNone
	}
	return ""
}

// replyOptionReading treats every option as its own direction (relationship,
// goal): the leading option when it is clearly ahead.
func replyOptionReading(probabilities map[string]float64) string {
	directions := make(map[string][]string, len(probabilities))
	for option := range probabilities {
		if option == "unclear" || option == "unknown" {
			continue
		}
		directions[option] = []string{option}
	}
	return replyDirection(probabilities, directions)
}

// replyPromiseLeansYes is a promise answer that did not pass the guard but
// still favours yes over no.
func replyPromiseLeansYes(probabilities map[string]float64) bool {
	return probabilities["yes"] >= replyPromiseLeanMin && probabilities["yes"] > probabilities["no"]
}

// replyQuestionOutcome is Core's reading of one answered question.
type replyQuestionOutcome struct {
	Outcome decision.Outcome
	Rule    replyRule
}

// judgeReplyQuestion applies the per-question policy. guarded is the global
// admitted outcome; answer is the audited answer still in force (nil when
// none).
func judgeReplyQuestion(candidateID string, guarded decision.Outcome, answer *decision.Answer) replyQuestionOutcome {
	var probabilities map[string]float64
	if answer != nil {
		probabilities = answer.Probabilities
	}
	switch candidateID {
	case "reply_affect":
		if reading := replyAffectReading(probabilities); reading != "" {
			return replyQuestionOutcome{decision.Outcome(reading), replyRuleDirection}
		}
		return replyQuestionOutcome{decision.Original, replyRuleDirection}
	case "reply_plan":
		if guarded == replyPlanNow || guarded == replyPlanLater || guarded == replyPlanNone {
			return replyQuestionOutcome{guarded, replyRuleArgmax}
		}
		if reading := replyPlanReading(probabilities); reading != "" {
			return replyQuestionOutcome{decision.Outcome(reading), replyRuleArgmax}
		}
		return replyQuestionOutcome{decision.Original, replyRuleArgmax}
	case "reply_image", "reply_outfit":
		if guarded == decision.Yes || (guarded == decision.Original && replyActionYes(probabilities)) {
			return replyQuestionOutcome{decision.Yes, replyRuleArgmax}
		}
		if guarded == decision.Original {
			return replyQuestionOutcome{decision.Original, replyRuleArgmax}
		}
		return replyQuestionOutcome{guarded, replyRuleArgmax}
	case "reply_image_subject":
		if reading := replyOptionReading(probabilities); reading != "" {
			return replyQuestionOutcome{decision.Outcome(reading), replyRuleDirection}
		}
		return replyQuestionOutcome{guarded, replyRuleDirection}
	case "reply_relationship", "reply_goal":
		if reading := replyOptionReading(probabilities); reading != "" {
			return replyQuestionOutcome{decision.Outcome(reading), replyRuleDirection}
		}
		return replyQuestionOutcome{decision.Original, replyRuleDirection}
	case "reply_promise":
		if guarded == decision.Yes {
			return replyQuestionOutcome{decision.Yes, replyRuleGuarded}
		}
		if guarded == decision.Original && replyPromiseLeansYes(probabilities) {
			return replyQuestionOutcome{decision.Yes, replyRuleTentative}
		}
		return replyQuestionOutcome{guarded, replyRuleGuarded}
	}
	return replyQuestionOutcome{guarded, replyRuleGuarded}
}
