---
paths:
    - apps/core-go/internal/core/goal_evaluation_diagnostics.go
    - apps/core-go/internal/core/goal_evaluation_model_snapshot.go
    - apps/core-go/internal/core/goal_evaluation_model_snapshot_integration_test.go
    - apps/core-go/internal/core/goal_evaluation_native_fixture_test.go
    - apps/core-go/internal/core/goal_evaluation_persistence.go
    - apps/core-go/internal/core/goal_evaluation_persona.go
    - apps/core-go/internal/core/goal_evaluation_persona_test.go
    - apps/core-go/internal/core/goal_evaluation_runtime.go
    - apps/core-go/internal/core/goal_evaluation_scope_test.go
    - apps/core-go/internal/core/goal_evaluation_source_input.go
    - apps/core-go/internal/core/goal_evaluation_source_input_test.go
    - apps/core-go/internal/core/goal_evaluation_submission_runtime.go
    - apps/core-go/internal/core/goal_evaluation_task.go
    - apps/core-go/internal/core/goal_evaluation_tools.go
    - apps/core-go/internal/core/goal_evaluation_tools_integration_test.go
    - apps/core-go/internal/core/goal_evaluation_tools_test.go
    - apps/core-go/internal/core/goal_evaluation_validation.go
    - apps/core-go/internal/core/goal_evaluation_validation_test.go
    - apps/core-go/internal/core/goal_evaluation_wire.go
    - apps/core-go/internal/core/goal_evaluation_wire_dto.go
    - apps/core-go/internal/core/goal_evaluation_wire_test.go
    - apps/core-go/internal/core/goal_closure.go
    - apps/core-go/internal/core/goal_assessment_memo.go
    - apps/core-go/internal/core/goal_submission_recovery.go
    - apps/core-go/internal/core/goal_sources.go
    - apps/core-go/internal/core/goal_agent_cadence.go
    - apps/core-go/internal/core/goal_review.go
---

# Goal Evaluation Contract

Goal Evaluation is the only path that judges Goal standards and completes a
Goal. `ProcessGoalEvaluationIntent(ctx, requestID)` claims a durable
`goal_evaluation_requests` row, freezes a snapshot, and runs the private formal
Agent `RunGoalEvaluationTask` (role `cognitive_assessment`, transport schema
name `goal_evaluation_v1`, thinking explicitly disabled). Every Goal judgment is
a native Tool submission that commits through the ordinary Tool boundary; the
final assistant JSON is a summary only.

Execution of Intentions/Attempts is in [Autonomy](fluctlight-autonomy-contract.md);
Goal set changes in [Goal Planner](goal-planner-contract.md).

## Cadence and claims

- One evaluation cycle per Fluctlight per 30 minutes (`goal_agent_cadence`,
  shared across profiles and Workers). `admitGoalEvaluationCycleTx` reserves
  DB `now()+30min` under lifecycle/Life/request locks; pending requests, retries
  and frozen snapshots all pass this gate. Too early returns
  `deferred / reason=evaluation_cadence / not_before` without increasing attempt
  count or consuming sources. Never sleep while holding a logical lease.
- `RepairGoalEvaluationCadence` gives active/paused visible Goals a periodic
  opportunity even with no new events. Clocks never create facts.
- DailyReview and Reflection queue the same evaluation authority. Owner
  `owner_reassess` keeps `forced_goal_ids` through pending coalescing; force is
  never lost when an automatic request already exists.
- A claim revision fences Provider completion, failure and empty settlement;
  Life lock precedes the request row lock. A stale claim stops before the next
  physical request (`goal_evaluation_claim_stale`).
- At most six Goals per batch; deferred IDs carry over and source watermarks
  hold until the remainder completes.

## Source admission

- The frozen snapshot holds at most 128 sources. Pending sources are read in
  two 32-row lanes (linked / unlinked) ordered by oldest actual offering, with
  historical processed/rejected sources recovered through the original
  validity/scope fence (`goalHistoricalSourceRecoverySQL`).
- Every admitted source reaches the Provider intact: messages, Actor facts
  (both DB and Tool-receipt shapes), full domain query results, judgments. No
  token threshold applies — see [Prompt composition](prompt-composition-contract.md).
  Exact duplicate bodies may be shown once while each source stays bound.
  Repeated `goal.inspect` snapshots are not proof.
- Message sources carry same-conversation previous/next messages as
  `interpretation_only` context; anchor and context are admitted together.
  Private neighbour identity/version/profile/time stay off the wire but enter
  the source fingerprint, CAS and memo checks.
- Only offered references may be accepted or marked processed. Unoffered
  sources stay pending and queue a source-remainder evaluation. If mandatory
  historical proof leaves no room for any new pending source, fail with
  `goal_evaluation_new_source_budget_blocked` rather than loop or consume unseen
  proof. Derived `goal_revision` events trigger review; they are not proof.
- Every referenced source — including counter-evidence — must match instance,
  profile and Goal binding. A withdrawn source may explain regression but never
  supports success. Assistant speech proves communication only, never a
  self-reported acquisition or business action
  (`goal_judgment_self_report_not_business_fact`).

## Wire protocol

- `goalEvaluationWireInput(snapshot)` builds one immutable typed short-ref
  binding per claim (`goal:N`, `criterion:N.M`, `stage:`, `commitment:`, source
  `eN`, actor refs). Models never see or return entity IDs, revisions or
  `criteria_version`; Core hydrates them from the exact snapshot. Unknown,
  wrong-kind, duplicate or cross-Goal refs fail closed; there is no raw-ID
  fallback. Persisted authority restores IDs only on a private copy.
- Stable definitions go in the `[STABLE TASK CONTEXT]` message; volatile
  state/evidence follows. All structured input is deterministic JSON.
- Full criteria, actual message text, facts and domain results, booleans/zero,
  business times and deadline policy are preserved. `all/any` optional IDs are
  sent as `optional_refs`.

## Native submissions

- Only `RunGoalEvaluationTask` installs the private session and its catalog:
  `goal.evaluation.submit` (root), `goal.object.submit` (Stage/Commitment),
  `goal.plan.submit`. No other Agent catalog exposes them; `goal.decide` is
  Owner governance only; `goal.inspect / evaluate / review` keep their read or
  queue meaning. Catalog visibility is never authorization.
- The capability-owned `toolExecutionAuthorizer` runs before preparation and
  both receipt-replay paths: formal Agent ID, native/provider identity, private
  run incl. claim revision, surface, Owner/Fluctlight/profile/request and the
  active DB claim.
- Each submission commits independently. A domain rejection rolls back its
  savepoint and returns a durable failed receipt as normal feedback; later
  failures never undo accepted roots. A root and its frozen due review /
  relationship confirmation share one transaction.
- Every claimed Goal needs exactly one root evaluation. Plan or object receipts
  and summary prose never cover a root; a run with no root fails with
  `goal_evaluation_native_submission_missing` without consuming shared sources.
- An accepted target replays its original result (`replayed`,
  `ignored_payload_change`, `new_mutation_committed=false`,
  `unresolved_goal_refs`) and never overwrites the original digest/history.
- The submission journal (`goalSubmissionRecords`) must always return a
  writable map, including after `json.Unmarshal` of `null`.
- Evaluation submissions are excluded from business-outcome evidence.

### Physical request policy

`goalEvaluationPhysicalRequestPolicy` reads `(status, claim_revision, result)`
for every physical request:

| State | Request |
| --- | --- |
| Roots uncovered, session progressing | `tool_choice="required"`, no `response_format` |
| All roots accepted | `tool_choice="auto"`, still no final grammar; optional object/plan calls allowed |
| Three consecutive native attempts without a new accepted target | Close Tools (forbidden choice + empty `AllowedToolNames`), summary grammar allowed |
| Frozen source/authority stale | Error summary allowed; missing roots stay unresolved and requeue with a fresh snapshot |
| Final DTO repair | Tool-free; request policy suppressed |

If the Provider still returns ToolCalls after Tools close, the task-owned
`ToolCallFallback` substitutes a procedural waiting summary; the calls never
execute. Provider errors, stream errors and cancellation stay real errors.
Before the closing request Core persists `cycle_disposition=awaiting_evidence`
under claim CAS: the request may succeed with `assessment_complete=false` and
`unresolved_goals`; unresolved sources stay pending, no memo, no completion.

### Deterministic normalization

The trusted native adapter (`normalizeGoalSubmission`) maps all-unknown /
omitted judgments with `no_change` to `needs_evidence` (keeping the unknown
judgments, adding a technical evidence wait if none exists), trims whitespace on
exact criterion refs and merges identical duplicate judgments. Unknown,
cross-Goal/object or contradictory refs return a handled `awaiting_evidence`
receipt (`assessment_accepted=false`, `mutation_committed=false`,
`allowed_criterion_refs`) with no Goal mutation. Core's strict validator is
unchanged; nothing is promoted to `satisfied`.

## Completion semantics

- `ApplyGoalEvaluation(goal, candidate, sources, at)` re-reads actual sources
  and validates all/any/optional policy before checking `impact`. Completion
  needs all mandatory criteria satisfied **and** `impact=completed`; both
  directions are enforced. Stage/Commitment objects follow the same
  reciprocity (`goal_object_evaluation_completion_mismatch`).
- Original criteria are authoritative. A `not_satisfied` judgment carries a
  wire-only `criterion_quote` that must be a literal substring of that frozen
  criterion (<= 500 runes); refinements go in `optional_improvement`
  (<= 1000) and never become gates. Fiction, quotation, hypothesis, plan and
  report are not positive event proof. No prose keyword parsing.
- All-unknown judgments cannot be `no_change` (`goal_evaluation_unknown_requires_evidence`).
- Paused Goals stay paused with `ready_for_settlement=true` when satisfied.
- Relationship confirmation needs a relationship-scoped Goal, satisfied
  relationship judgments, refs owned by those judgments, actual mutual
  same-context participants and the frozen relationship ID/revision checked by
  the shared relationship writer.
- Stage/Commitment refs are limited to the claimed snapshot (at most eight
  objects). Expired Commitments with in-window proof may be judged; subobject
  evidence links persist before sources are consumed and never raise parent
  criterion progress. Standard edits reset progress; progress never gains
  fixed action points. Mixing a standards revision with an evaluation is
  rejected (`goal_standard_revision_and_evaluation_mixed`); stale Goal/criteria
  versions fail with `goal_evaluation_version_conflict`.
- Policy version `goal.evaluation.v5` (`goalEvaluationPolicyVersion`); it stays
  out of prompts and older memos miss.

## Assessment memo

After a complete successful domain transaction, `goalAssessmentMemo` is stored
in `goal_evaluation_requests.result` per target. The signature covers actual
standards/policy, target/profile, deadlines and coarse window phase, admitted
source identity/version/validity, slow relevant persona/permission/Life/
schedule/relationship/Actor constraints, effective working profile and policy
version — never the Goal's own revision/judgment/plan IDs, the clock instant or
mood/drive decay. `goalAssessmentEligible` skips only covered targets; new
proof, withdrawal, criteria change, due review and Owner force stay eligible.
Model-free skips revalidate claim, Goal/source and Foundation/effective-Life
stamps under lifecycle locks. Failed, truncated or partial runs never write a
memo, and a cache hit never fabricates an Evaluation/Attempt/Resolution.

## Error matrix

| Condition | Result |
| --- | --- |
| Raw IDs/revisions in output, unknown/foreign ref | `goal_evaluation_wire_*`; no commit |
| Complete criteria + non-completed impact | `goal_evaluation_completion_impact_mismatch` |
| Incomplete criteria + completed impact | `goal_completion_criteria_incomplete` |
| Negative quote absent from criterion | `goal_evaluation_wire_criterion_quote_invalid` |
| No root submission | `goal_evaluation_native_submission_missing` |
| Same proof after restart | `assessment_memo_match`; zero model calls |
| Source changed after claim | Source/CAS rejection; fresh-snapshot path |
| Policy failure beside successful ACTION | Failed Attempt, policy code kept, Intention paused |

## Owner evidence reads

`GoalEvidence(ctx, actorID, fluctlightID, goalID, limit, cursor)`;
`GET /api/fluctlights/{fluctlightId}/goals/{goalId}/evidence?limit=1..50&cursor=`.
Goal detail includes the first 20 `evidence` plus `evidence_next_cursor`.
Evidence cursors bind Owner instance, Goal and the evidence collection, order
`(source.recorded_at, link.id) DESC`, and are not interchangeable with revision
cursors. Diagnostics enrich model runs with the domain request status
(`decorateGoalEvaluationSettlement`): a completed physical call never implies a
completed Goal.

## Tests

`goal_evaluation_*_test.go`, `goal_submission_recovery_test.go`,
`goal_agent_cadence_test.go`, `goal_evidence_retention_test.go`,
`goal_boundary_regression_test.go`. Real-PostgreSQL cases need
`GO_CORE_TEST_DATABASE_URL`; see [Quality guidelines](quality-guidelines.md).

## Related

- [Autonomy](fluctlight-autonomy-contract.md) · [Goal Planner](goal-planner-contract.md) · [Goal, Life consistency](goal-life-consistency-contract.md)
- [Structured turn](structured-turn-contract.md) (shared physical request policy seam) · [Prompt composition](prompt-composition-contract.md)
