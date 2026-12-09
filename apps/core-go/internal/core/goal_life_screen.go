package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Life-goal screen (T-421). Goals drive the character's life: schedule,
// actions, places, purchases. A "goal" that is really a way of chatting
// ("respond warmly to his outfit ideas", "build rapport by sharing outfits")
// can never be scheduled or reached, and a goal that needs online shopping or
// delivery cannot be reached in this world. System One reads each new goal
// before it is accepted, from the goal planner and from initialization.
// Without a reading (System One off or unsure) the goal is kept.

const (
	goalLifeScreenPoint = "goal.replenish_plan"

	goalLifeQuestion  = "The state holds one goal the character is about to adopt. Is it something she pursues in her own life — finishing, making, getting, going somewhere, learning, saving for or doing something, including doing something together with the other person such as meeting them — rather than a way of chatting with or treating the other person (for example replying warmly, sharing outfits in chat, building rapport, asking about their taste, responding to their ideas)?"
	goalMeansQuestion = "The state holds one goal the character is about to adopt and how this world works. Does reaching this goal require something this world does not have: online shopping, online stores, ordering online, delivery or express parcels?"

	goalLifeWorldNote = "这个世界没有网购、线上店铺和快递；买东西要本人去店里。"
)

type goalScreenCandidate struct {
	ID         string
	Outcome    string
	Criteria   []string
	Motivation string
}

type goalScreenRejection struct {
	ID      string `json:"id"`
	Outcome string `json:"desired_outcome"`
	Reason  string `json:"reason"`
}

// screenLifeGoals returns the goals that are chat strategies or depend on
// means this world does not have.
func (a *App) screenLifeGoals(ctx context.Context, fluctlightID, runID string, goals []goalScreenCandidate) []goalScreenRejection {
	if a == nil || len(goals) == 0 {
		return nil
	}
	rejected := []goalScreenRejection{}
	for index, goal := range goals {
		if strings.TrimSpace(goal.Outcome) == "" {
			continue
		}
		state := jsonString(map[string]any{
			"goal":  map[string]any{"desired_outcome": goal.Outcome, "success_criteria": goal.Criteria, "motivation": goal.Motivation},
			"world": goalLifeWorldNote,
		})
		scope := decision.Scope{ActorSelf: fluctlightID, Agent: "goal_life_screen", RunID: firstString(runID, providerCorrelation(ctx)) + fmt.Sprintf(":%d", index), CorrelationID: providerCorrelation(ctx), StateVersion: stableDigest(state)}
		readings, err := a.systemOneReadings(ctx, goalLifeScreenPoint, scope, state, []decision.Candidate{
			{ID: "goal_life", Question: decision.Choice(goalLifeQuestion)},
			{ID: "goal_means", Question: decision.Choice(goalMeansQuestion)},
		})
		if err != nil {
			a.recordDiagnosticEvent(ctx, "goal.life_screen.unavailable", "warning", fluctlightID, "", providerCorrelation(ctx), map[string]any{"error": err.Error()})
			return rejected
		}
		reason := ""
		switch {
		case readings["goal_life"] == "no":
			reason = "chat_strategy"
		case readings["goal_means"] == "yes":
			reason = "means_not_in_world"
		}
		a.recordDiagnosticEvent(ctx, "goal.life_screen.read", "info", fluctlightID, "", providerCorrelation(ctx), map[string]any{"goal_id": goal.ID, "desired_outcome": goal.Outcome, "readings": readings, "rejected_reason": reason})
		if reason != "" {
			rejected = append(rejected, goalScreenRejection{ID: goal.ID, Outcome: goal.Outcome, Reason: reason})
		}
	}
	return rejected
}

// goalLifeScreenFeedback tells the planner why its new goals were not
// accepted, so it can rewrite or drop them once.
func goalLifeScreenFeedback(rejected []goalScreenRejection) map[string]any {
	return map[string]any{
		"rejected_goals": rejected,
		"guidance": "These new goals were not committed. chat_strategy: a way of chatting with or treating the other person is not a life goal — " +
			"relationship wishes belong to the relationship, not the goal set; keep only goals she pursues in her own life (finish, make, get, go, learn, save, meet). " +
			"means_not_in_world: this world has no online shopping, online stores or delivery; buying means going to a shop. " +
			"Rewrite them as life goals or leave them out, then commit again.",
	}
}

// Prepare screens the new goals of a planner commit before the transaction.
func (c goalPlannerCapability) Prepare(ctx context.Context, inv CapabilityInvocation, _ CapabilityContext) (CapabilityInvocation, error) {
	app, ok := c.service.(*App)
	if c.name != goalPlannerCommit || !ok || app == nil {
		return inv, nil
	}
	var cmd GoalSetCommand
	if err := json.Unmarshal(inv.Arguments, &cmd); err != nil {
		return inv, nil
	}
	creates := []goalScreenCandidate{}
	for _, change := range cmd.Changes {
		if change.Operation == "create" {
			creates = append(creates, goalScreenCandidate{ID: change.ID, Outcome: change.Outcome, Criteria: change.Criteria, Motivation: change.Motivation})
		}
	}
	rejected := app.screenLifeGoals(ctx, inv.Metadata.FluctlightID, capabilityOperationID(inv), creates)
	if len(rejected) == 0 {
		return inv, nil
	}
	return withHandledCapabilityPreparation(inv, "goal_not_life_goal", "needs_input", goalLifeScreenFeedback(rejected))
}

// screenInitialGoals applies the life-goal screen to an initialization
// preview before it is stored. A rejected goal leaves initial_goals with its
// original value kept in extensions.recovered_fields and a preview warning,
// so the Owner sees it and can add it back; intentions under it are kept the
// same way, and the remaining intentions keep pointing at the same goals.
func (a *App) screenInitialGoals(ctx context.Context, correlationID string, prepared map[string]any) {
	goals := arrayValue(prepared["initial_goals"])
	if len(goals) == 0 {
		return
	}
	candidates := make([]goalScreenCandidate, 0, len(goals))
	for index, raw := range goals {
		goal := mapValue(raw)
		candidates = append(candidates, goalScreenCandidate{
			ID:         fmt.Sprint(index),
			Outcome:    firstInitializationString(goal["description"], goal["desired_outcome"], goal["content"], goal["text"], goal["goal"]),
			Criteria:   decisionServiceRefValues(goal["success_criteria"]),
			Motivation: stringValue(goal["motivation"]),
		})
	}
	rejected := a.screenLifeGoals(ctx, "initialization:"+correlationID, correlationID, candidates)
	if len(rejected) == 0 {
		return
	}
	applyInitialGoalRejections(prepared, rejected)
}

func applyInitialGoalRejections(prepared map[string]any, rejected []goalScreenRejection) {
	goals := arrayValue(prepared["initial_goals"])
	extensions := mapValue(prepared["extensions"])
	if extensions == nil {
		extensions = map[string]any{}
	}
	recovered := mapValue(extensions["recovered_fields"])
	if recovered == nil {
		recovered = map[string]any{}
	}
	r := &initializationArrayRecovery{values: recovered}
	reasons := map[int]string{}
	for _, item := range rejected {
		var index int
		if _, err := fmt.Sscan(item.ID, &index); err == nil && index >= 0 && index < len(goals) {
			reasons[index] = item.Reason
		}
	}
	mapping := map[int]int{}
	removedIDs := map[string]bool{}
	kept := make([]any, 0, len(goals))
	for index, raw := range goals {
		if reason, drop := reasons[index]; drop {
			message := "这条更像聊天时的相处方式，不是能在生活里推进的目标，没有作为目标导入；原值已保留，需要的话可以手动加回。"
			if reason == "means_not_in_world" {
				message = "这条目标要靠网购或快递完成，这个世界里没有这些，没有作为目标导入；原值已保留，需要的话可以改写后加回。"
			}
			r.keep(fmt.Sprintf("initial_goals[%d]", index), raw, message)
			if id := strings.TrimSpace(stringValue(mapValue(raw)["id"])); id != "" {
				removedIDs[id] = true
			}
			continue
		}
		mapping[index] = len(kept)
		kept = append(kept, raw)
	}
	prepared["initial_goals"] = kept
	if intentions, ok := prepared["initial_intentions"].([]any); ok {
		remaining := make([]any, 0, len(intentions))
		for index, raw := range intentions {
			intention := mapValue(raw)
			if id := strings.TrimSpace(stringValue(intention["linked_goal_id"])); id != "" && removedIDs[id] {
				r.keep(fmt.Sprintf("initial_intentions[%d]", index), raw, "这条意图属于没有导入的目标，原值已保留，暂不采用。")
				continue
			}
			if rawIndex, explicit := intention["goal_index"]; explicit && rawIndex != nil {
				oldIndex, valid := initializationArrayIndex(rawIndex)
				if !valid {
					remaining = append(remaining, raw)
					continue
				}
				newIndex, found := mapping[oldIndex]
				if !found {
					r.keep(fmt.Sprintf("initial_intentions[%d]", index), raw, "这条意图属于没有导入的目标，原值已保留，暂不采用。")
					continue
				}
				updated := cloneMap(intention)
				updated["goal_index"] = newIndex
				raw = updated
			}
			remaining = append(remaining, raw)
		}
		prepared["initial_intentions"] = remaining
	}
	extensions["recovered_fields"] = r.values
	extensions["initialization_warnings"] = append(arrayValue(extensions["initialization_warnings"]), r.warnings...)
	prepared["extensions"] = extensions
}
