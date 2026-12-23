package core

import (
	"testing"
	"time"
)

// hydrateAndValidateGoalEvaluation runs the semantic checks that the native
// goal evaluation Tools rely on (wire hydration, then the same completion and
// object validators persistence repeats before any write).
func hydrateAndValidateGoalEvaluation(snapshot goalEvaluationSnapshot, binding *goalEvaluationWireBinding, raw map[string]any) (GoalEvaluationTaskOutput, error) {
	output, err := binding.hydrateOutput(raw)
	if err != nil {
		return output, err
	}
	sources := map[string]GoalSource{}
	for _, source := range admittedGoalEvaluationSources(snapshot) {
		sources[source.Ref] = source
	}
	for _, candidate := range output.Evaluations {
		var entry goalEvaluationGoal
		for _, item := range snapshot.Goals {
			if item.GoalID == candidate.GoalID {
				entry = item
			}
		}
		if _, _, _, err := validateGoalCompletionSemantics(entry.Goal, candidate, sources); err != nil {
			return output, err
		}
		objects := append([]GoalObjectEvaluation(nil), candidate.CommitmentEvaluations...)
		kinds := make([]string, len(objects))
		for i := range kinds {
			kinds[i] = "commitment"
		}
		if candidate.StageEvaluation != nil {
			objects = append([]GoalObjectEvaluation{*candidate.StageEvaluation}, objects...)
			kinds = append([]string{"stage"}, kinds...)
		}
		for i, object := range objects {
			if _, err := validateGoalObjectEvaluation(entry.Goal, object, kinds[i], entry.Stages, entry.Commitments, sources); err != nil {
				return output, err
			}
		}
	}
	return output, nil
}

func goalEvaluationSatisfiedCandidate(snapshot goalEvaluationSnapshot) GoalEvaluationCandidate {
	entry := snapshot.Goals[0]
	proof := snapshot.Sources[0].Ref
	return GoalEvaluationCandidate{
		GoalID: entry.GoalID, ExpectedRevision: entry.Goal.Revision, CriteriaVersion: entry.Goal.CriteriaVersion,
		Impact:    "completed",
		Judgments: []GoalCriterionJudgment{{CriterionID: entry.Goal.CriterionIDs[0], Verdict: "satisfied", Kind: "communication", Subject: "actor_self", Discourse: "assertion", EvidenceRefs: []string{proof}, Reason: "直接作者的真实消息满足原标准"}},
	}
}

func TestGoalObjectCompletionMustMatchSatisfiedCriteria(t *testing.T) {
	snapshot := richGoalEvaluationWireSnapshot()
	snapshot.Sources[0].Data["participants"] = []any{snapshot.Goals[0].Goal.TargetActorID}
	binding, err := newGoalEvaluationWireBinding(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"stage", "commitment"} {
		t.Run(kind, func(t *testing.T) {
			candidate := goalEvaluationSatisfiedCandidate(snapshot)
			if kind == "stage" {
				stage := snapshot.Goals[0].Stages[0]
				candidate.StageEvaluation = &GoalObjectEvaluation{ID: stage.ID, ExpectedRevision: stage.Revision, CriteriaVersion: stage.CriteriaVersion, Completed: false, Judgments: []GoalCriterionJudgment{{CriterionID: stage.Criteria[0].ID, Verdict: "satisfied", Kind: "communication", Subject: "actor_self", Discourse: "assertion", EvidenceRefs: []string{snapshot.Sources[0].Ref}, Reason: "阶段标准已经满足"}}}
			} else {
				commitment := snapshot.Goals[0].Commitments[0]
				candidate.CommitmentEvaluations = []GoalObjectEvaluation{{ID: commitment.ID, ExpectedRevision: commitment.Revision, CriteriaVersion: commitment.CriteriaVersion, Completed: false, Judgments: []GoalCriterionJudgment{{CriterionID: commitment.Criteria[0].ID, Verdict: "satisfied", Kind: "communication", Subject: "actor_self", Discourse: "assertion", EvidenceRefs: []string{snapshot.Sources[0].Ref}, Reason: "承诺标准已经满足"}}}}
			}
			raw := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{candidate}, Plans: []GoalPlanCandidate{}})
			if _, err := hydrateAndValidateGoalEvaluation(snapshot, binding, raw); err == nil || err.Error() != "goal_object_evaluation_completion_mismatch" {
				t.Fatalf("all-satisfied %s with completed=false accepted: %v", kind, err)
			}
			if kind == "stage" {
				candidate.StageEvaluation.Completed = true
			} else {
				candidate.CommitmentEvaluations[0].Completed = true
			}
			raw = goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{candidate}, Plans: []GoalPlanCandidate{}})
			if _, err := hydrateAndValidateGoalEvaluation(snapshot, binding, raw); err != nil {
				t.Fatalf("reciprocal %s completion rejected: %v", kind, err)
			}
		})
	}
}

func TestGoalCompletionMustMatchImpact(t *testing.T) {
	snapshot := richGoalEvaluationWireSnapshot()
	snapshot.Sources[0].Data["participants"] = []any{snapshot.Goals[0].Goal.TargetActorID}
	binding, err := newGoalEvaluationWireBinding(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	invalid := goalEvaluationSatisfiedCandidate(snapshot)
	invalid.Impact = "progressed"
	valid := invalid
	valid.Impact = "completed"
	for _, tc := range []struct {
		candidate GoalEvaluationCandidate
		want      string
	}{{invalid, "goal_evaluation_completion_impact_mismatch"}, {valid, ""}} {
		raw := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{tc.candidate}, Plans: []GoalPlanCandidate{}})
		_, err := hydrateAndValidateGoalEvaluation(snapshot, binding, raw)
		if (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || err.Error() != tc.want)) {
			t.Fatalf("impact=%s err=%v want=%q", tc.candidate.Impact, err, tc.want)
		}
	}
}

func TestGoalEvaluationRejectsInventedUnmetClauseAndAcceptsCompleteRecommendation(t *testing.T) {
	snapshot := richGoalEvaluationWireSnapshot()
	entry := &snapshot.Goals[0]
	entry.Goal.SchemaVersion = goalAuthoritySchemaVersion
	entry.Goal.Ref = "goal:ctx_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	entry.Goal.Scope = "general"
	entry.Goal.TargetActorID = ""
	entry.TargetActorID = ""
	entry.Goal.CriterionIDs = []string{"criterion_recommendation"}
	entry.Goal.SuccessCriteria = []string{"根据对方实际提供的阅读偏好，推荐一本具体小说并给出理由"}
	entry.Goal.CriteriaPolicy = map[string]any{"mode": "all"}
	entry.Goal.CurrentStageID = ""
	entry.Stages = nil
	entry.Commitments = nil
	snapshot.Sources[0].Data["text"] = "推荐《银河系漫游指南》，因为它节奏轻快且富有想象力。"
	preference := snapshot.Sources[0]
	preference.ID += "-preference"
	preference.Ref = "actual-preference"
	preference.SubjectActorID = "reader"
	preference.Data = map[string]any{"message_kind": "user", "text": "我平时也会看看小说"}
	snapshot.Sources = append(snapshot.Sources, preference)
	binding, err := newGoalEvaluationWireBinding(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	unmet := GoalEvaluationCandidate{
		GoalID: entry.GoalID, ExpectedRevision: entry.Goal.Revision, CriteriaVersion: entry.Goal.CriteriaVersion,
		Impact: "needs_evidence", WaitCondition: "等待阅读反馈",
		Judgments: []GoalCriterionJudgment{{CriterionID: "criterion_recommendation", Verdict: "not_satisfied", Kind: "communication", Subject: "actor_self", Discourse: "assertion", EvidenceRefs: []string{snapshot.Sources[0].Ref}, Reason: "增加了原标准没有要求的阅读反馈"}},
	}
	invalid := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{unmet}, Plans: []GoalPlanCandidate{}})
	judgment := mapValue(arrayValue(mapValue(arrayValue(invalid["evaluations"])[0])["judgments"])[0])
	judgment["criterion_quote"] = "阅读后给出反馈"
	judgment["optional_improvement"] = "可以以后聊阅读感受"
	complete := goalEvaluationSatisfiedCandidate(snapshot)
	complete.Judgments[0].CriterionID = "criterion_recommendation"
	complete.Judgments[0].EvidenceRefs = append(complete.Judgments[0].EvidenceRefs, preference.Ref)
	valid := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{complete}, Plans: []GoalPlanCandidate{}})
	if _, err := hydrateAndValidateGoalEvaluation(snapshot, binding, invalid); err == nil || err.Error() != "goal_evaluation_wire_criterion_quote_invalid" {
		t.Fatalf("invented unmet clause accepted: %v", err)
	}
	settled, err := hydrateAndValidateGoalEvaluation(snapshot, binding, valid)
	if err != nil || len(settled.Evaluations) != 1 {
		t.Fatalf("valid complete recommendation rejected: %v", err)
	}
	sources := map[string]GoalSource{}
	for _, source := range snapshot.Sources {
		sources[source.Ref] = source
	}
	next, _, _, err := ApplyGoalEvaluation(entry.Goal, settled.Evaluations[0], sources, time.Now())
	if err != nil || next.Status != GoalCompleted || next.Progress != 1 {
		t.Fatalf("replacement did not settle actual Goal: status=%s progress=%v err=%v", next.Status, next.Progress, err)
	}
	paused := entry.Goal
	paused.Status = GoalPaused
	next, _, _, err = ApplyGoalEvaluation(paused, settled.Evaluations[0], sources, time.Now())
	if err != nil || next.Status != GoalPaused || next.Progress != paused.Progress {
		t.Fatalf("completed assessment changed paused governance: status=%s progress=%v err=%v", next.Status, next.Progress, err)
	}
}

func TestGoalEvaluationDirectUtteranceRejectsQuotationDiscourse(t *testing.T) {
	snapshot := richGoalEvaluationWireSnapshot()
	snapshot.Sources[0].Data["participants"] = []any{snapshot.Goals[0].Goal.TargetActorID}
	binding, _ := newGoalEvaluationWireBinding(snapshot)
	valid := goalEvaluationSatisfiedCandidate(snapshot)
	invalid := goalEvaluationSatisfiedCandidate(snapshot)
	invalid.Judgments[0].Discourse = "quotation"
	for _, tc := range []struct {
		candidate GoalEvaluationCandidate
		want      string
	}{{invalid, "goal_judgment_not_actual_event"}, {valid, ""}} {
		raw := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{tc.candidate}, Plans: []GoalPlanCandidate{}})
		_, err := hydrateAndValidateGoalEvaluation(snapshot, binding, raw)
		if (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || err.Error() != tc.want)) {
			t.Fatalf("discourse=%s err=%v want=%q", tc.candidate.Judgments[0].Discourse, err, tc.want)
		}
	}
}

func TestGoalEvaluationTrueUnmetCriterionStaysUncompleted(t *testing.T) {
	snapshot := richGoalEvaluationWireSnapshot()
	entry := snapshot.Goals[0]
	binding, err := newGoalEvaluationWireBinding(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	candidate := GoalEvaluationCandidate{
		GoalID: entry.GoalID, ExpectedRevision: entry.Goal.Revision, CriteriaVersion: entry.Goal.CriteriaVersion,
		Impact: "needs_evidence", WaitCondition: "等待明确表达",
		Judgments: []GoalCriterionJudgment{{CriterionID: entry.Goal.CriterionIDs[0], Verdict: "not_satisfied", Kind: "communication", Subject: "actor_self", Discourse: "uncertain", EvidenceRefs: []string{}, Reason: "尚未发送明确表达"}},
	}
	raw := goalEvaluationProviderFixture(snapshot, GoalEvaluationTaskOutput{Evaluations: []GoalEvaluationCandidate{candidate}, Plans: []GoalPlanCandidate{}})
	output, err := hydrateAndValidateGoalEvaluation(snapshot, binding, raw)
	if err != nil {
		t.Fatalf("truthful unmet original requirement rejected: %v", err)
	}
	if output.Evaluations[0].Impact == "completed" || output.Evaluations[0].Judgments[0].criterionQuote != entry.Goal.SuccessCriteria[0] {
		t.Fatalf("unmet criterion changed completion semantics: %#v", output.Evaluations[0])
	}
}

func TestGoalEvaluationJudgmentSchemaKeepsGapQuoteFieldsOptional(t *testing.T) {
	schema := goalCriterionJudgmentSchema([]string{"criterion:1.1"}, []string{"e1"})
	properties := mapValue(schema["properties"])
	for _, field := range []string{"criterion_quote", "optional_improvement"} {
		if _, ok := properties[field]; !ok || containsString(decisionServiceRefValues(schema["required"]), field) {
			t.Fatalf("wire schema over-requires optional %s", field)
		}
	}
}
