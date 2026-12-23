package core

import (
	"errors"
	"testing"
)

func twoGoalWireSnapshot() goalEvaluationSnapshot {
	s := richGoalEvaluationWireSnapshot()
	second := s.Goals[0]
	second.GoalID = "goal-two"
	second.Goal.EntityID = "goal-two"
	second.Goal.Scope = "general"
	second.Goal.TargetActorID = ""
	second.Goal.CriterionIDs = []string{"criterion-two"}
	second.Goal.SuccessCriteria = []string{"second condition"}
	second.Goal.CriteriaPolicy = map[string]any{"mode": "all"}
	second.Goal.CurrentStageID = ""
	second.Stages = nil
	second.Commitments = nil
	s.Goals = append(s.Goals, second)
	return s
}

func TestGoalEvaluationCrossGoalReviewStageRefRejected(t *testing.T) {
	input := twoGoalWireSnapshot()
	binding, _ := newGoalEvaluationWireBinding(input)
	evaluations := []GoalEvaluationCandidate{}
	for _, entry := range input.Goals {
		evaluations = append(evaluations, GoalEvaluationCandidate{GoalID: entry.GoalID, ExpectedRevision: entry.Goal.Revision, CriteriaVersion: entry.Goal.CriteriaVersion, Impact: "needs_evidence", WaitCondition: "wait", Judgments: []GoalCriterionJudgment{}})
	}
	valid := goalEvaluationProviderFixture(input, GoalEvaluationTaskOutput{Evaluations: evaluations, Plans: []GoalPlanCandidate{}})
	invalid := decodeObject(jsonBytes(valid))
	mapValue(arrayValue(invalid["evaluations"])[1])["review"] = map[string]any{"reason_category": "no_opportunity", "decision": "wait", "explanation": "wait", "evidence_refs": []string{}, "stage_ref": "stage:1.1", "feasible_alternative": ""}
	if _, err := binding.hydrateOutput(invalid); err == nil || err.Error() != "goal_evaluation_wire_review_stage_ref_invalid" {
		t.Fatal("sample no longer exercises cross-goal ownership", err)
	}
}
func TestGoalEvaluationOutputFailuresAreTerminalAfterCorrection(t *testing.T) {
	for _, code := range []string{"goal_evaluation_wire_review_stage_ref_invalid", "goal_evaluation_wire_stage_ref_invalid", "goal_evaluation_wire_dependency_ref_invalid", "goal_evaluation_wire_commitment_ref_invalid", "goal_evaluation_wire_stage_operation_invalid"} {
		if !terminalGoalEvaluationContractError(errors.New(code)) {
			t.Fatal(code)
		}
	}
}

func TestGoalEvaluationModelSuccessDoesNotHideSettlementFailure(t *testing.T) {
	runs := []map[string]any{{"id": "model", "scenario": "goal_evaluation", "logical_run_id": "request", "status": "completed", "response": map[string]any{"impact": "completed"}}}
	applyGoalEvaluationSettlement(runs, map[string]map[string]any{"request": {"status": "failed", "error_code": "goal_evaluation_wire_review_stage_ref_invalid"}})
	if runs[0]["status"] != "completed" {
		t.Fatal("physical model terminal state was overwritten")
	}
	outcome := mapValue(runs[0]["goal_evaluation"])
	if outcome["status"] != "failed" || outcome["error_code"] != "goal_evaluation_wire_review_stage_ref_invalid" {
		t.Fatal("semantic failure missing from model details", outcome)
	}
}
