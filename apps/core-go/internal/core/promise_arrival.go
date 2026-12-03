package core

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// promiseArrivalReason is the person-readable basis recorded with the
// fulfillment evaluation and promise history.
const promiseArrivalReason = "角色在约定时间窗内按日程到达了约定地点"

// recordPromiseArrivalFulfillmentTx turns an actual arrival at a promise's
// schedule item into the same fulfillment authority the promise lifecycle and
// deadline repair read: the evidence-evaluated Commitment becomes completed,
// with a goal evaluation citing the arrival event and a promise history entry.
// Arrivals outside the window, or for cancelled/finished promises, record
// nothing. The caller holds the life-context lock.
func recordPromiseArrivalFulfillmentTx(ctx context.Context, tx pgx.Tx, fid, promiseID, arrivalEventID string, at time.Time) (bool, error) {
	if promiseID == "" || arrivalEventID == "" {
		return false, nil
	}
	var owner, goalID, commitmentID string
	var windowStart, windowEnd time.Time
	err := tx.QueryRow(ctx, `SELECT p.owner_actor_id,p.goal_id,p.commitment_id,p.window_start,p.window_end FROM public.owner_promise_links p JOIN public.fluctlight_goals g ON g.id=p.goal_id AND g.fluctlight_id=p.fluctlight_id WHERE p.request_id=$1 AND p.fluctlight_id=$2 AND p.cancelled_at IS NULL AND p.commitment_id IS NOT NULL AND g.status='active' FOR UPDATE OF p`, promiseID, fid).Scan(&owner, &goalID, &commitmentID, &windowStart, &windowEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !promiseArrivalInWindow(at, windowStart, windowEnd) {
		return false, nil
	}
	_, commitments, err := readGoalObjectsWith(ctx, tx, fid, goalID)
	if err != nil {
		return false, err
	}
	var commitment *GoalCommitment
	for index := range commitments {
		if commitments[index].ID == commitmentID {
			commitment = &commitments[index]
		}
	}
	if commitment == nil || !promiseArrivalCompletes(commitment.Status) {
		return false, nil
	}
	before, err := readPromiseLinkTx(ctx, tx, owner, fid, promiseID, true)
	if err != nil {
		return false, err
	}
	command, err := tx.Exec(ctx, `UPDATE public.goal_commitments SET status='completed',revision=revision+1,updated_at=now() WHERE id=$1 AND fluctlight_id=$2 AND goal_id=$3 AND revision=$4`, commitment.ID, fid, goalID, commitment.Revision)
	if err != nil {
		return false, err
	}
	if command.RowsAffected() != 1 {
		return false, ErrConflict
	}
	ref := "life_event:" + arrivalEventID
	judgments := promiseArrivalJudgments(commitment.Criteria, ref)
	evaluationID := "goal_object_evaluation_" + stableDigest("promise-arrival:"+promiseID+"\x1f"+arrivalEventID+"\x1fcommitment\x1f"+commitment.ID)
	if _, err := tx.Exec(ctx, `INSERT INTO public.goal_evaluations(id,fluctlight_id,goal_id,commitment_id,goal_revision,criteria_version,strategy_version,impact,judgments,evidence_refs,blocker,wait_condition,next_step,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,'completed',$8,$9,'','','',$10) ON CONFLICT(id) DO NOTHING`, evaluationID, fid, goalID, commitment.ID, commitment.Revision, commitment.CriteriaVersion, goalEvaluationPolicyVersion, jsonBytes(judgments), jsonBytes([]string{ref}), at); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE public.owner_promise_links SET revision=revision+1,updated_at=now() WHERE request_id=$1`, promiseID); err != nil {
		return false, err
	}
	if err := appendPromiseHistoryTx(ctx, tx, promiseID, "fulfilled", ref, promiseArrivalReason, before, at); err != nil {
		return false, err
	}
	return true, nil
}

// The arrival is evidence only while the agreed window is open.
func promiseArrivalInWindow(at, start, end time.Time) bool {
	return !at.Before(start) && at.Before(end)
}

// An expired commitment may still be fulfilled by in-window evidence, matching
// the goal evaluator; paused/cancelled/completed ones are left untouched.
func promiseArrivalCompletes(status string) bool {
	return status == "active" || status == "blocked" || status == "expired"
}

func promiseArrivalJudgments(criteria []GoalCriterion, ref string) []GoalCriterionJudgment {
	judgments := make([]GoalCriterionJudgment, 0, len(criteria))
	for _, criterion := range criteria {
		judgments = append(judgments, GoalCriterionJudgment{Kind: "semantic", CriterionID: criterion.ID, Verdict: "satisfied", EvidenceRefs: []string{ref}, Discourse: "domain_fact", Subject: "actor_self", Reason: promiseArrivalReason})
	}
	return judgments
}
