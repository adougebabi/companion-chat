---
paths:
    - apps/core-go/internal/core/goal_planner.go
    - apps/core-go/internal/core/goal_planner_commit_recovery.go
    - apps/core-go/internal/core/goal_planner_commit_recovery_test.go
    - apps/core-go/internal/core/goal_planner_migration.go
    - apps/core-go/internal/core/goal_planner_recovery.go
    - apps/core-go/internal/core/goal_planner_recovery_test.go
    - apps/core-go/internal/core/goal_planner_request_policy.go
    - apps/core-go/internal/core/goal_planner_request_policy_test.go
    - apps/core-go/internal/core/goal_planner_test.go
    - apps/core-go/internal/core/goal_set.go
    - apps/core-go/internal/core/goal_agent_cadence.go
    - apps/core-go/internal/httpapi/goal_planner.go
    - apps/core-go/cmd/goal-planner-migrate
---

# Goal Planner Contract

The independent Goal Planner maintains one authoritative Goal set per
Fluctlight instance. It never executes actions and never judges completion
(that is [Goal Evaluation](goal-evaluation-contract.md)).

## Signatures

- `RunGoalPlannerAgent(ctx, owner, actor, profile, runRef, mode)` — formal
  Agent `goal_planner`, schema `goal_planner_v1`, `MaxIterations` 12, private
  surface `goal_planner` with native Tools `goal_planner.query` and
  `goal_planner.commit` only.
- `ProcessGoalPlanningIntent(ctx, runID)`, `RepairGoalPlanning(ctx, limit)`,
  final admission `admitGoalPlannerModel(ctx, owner, actor, profile, runRef, mode)`.
- `ApplyGoalSetCommand(ctx, actor, owner, GoalSetCommand)` and
  `ApplyOwnerGoalCommand(ctx, actor, owner, goalID, GoalOwnerCommand)`.
- `GoalSetCommand`: `expected_version`, `expected_facts_revision`,
  `idempotency_key`, `reason`, `changes`, `order`, `dependencies`,
  `reviewed_goal_ids`, `source_reviews`, plus Owner-only `recovery_policy` and
  automatic-planning settings.
- Resources: `goal-set`, `goal-planning`, `actor-context/:actorId`
  (internal and browser).

## Capacity

- All profiles of an instance share at most five active Goals, counting
  blocked/waiting execution; Stage/Commitment/Intention never count. Policies
  may only tighten the maximum. Candidate storage default and maximum 20.
- Every Goal write takes `lockLifeContextTx` and is guarded by a PostgreSQL
  trigger; count-then-unlocked-insert is forbidden. Model calls happen only
  after the claim transaction commits.
- **Every model invocation requires real free capacity**, including Owner
  requests, reviews, retries and old queued work. At capacity the run returns
  `capacity_full` / `model_admission=false` without a model call and keeps its
  events. Pre-existing over-capacity stock is preserved and shown as a
  violation; growth is blocked until the Owner governs it.

## Planning episodes (cadence)

- An automatic model call needs an unspent episode recorded in
  `goal_planner_admissions(fluctlight_id, episode_key, run_ref, admitted_at)`:
  - `event:<seq>` for a formal completion of an actually completed owned Goal,
    or an authenticated Owner event;
  - `daily:YYYY-MM-DD` only when a visible unprocessed captured event for the
    current local day exists (`schedule_accepted_daily`, `daily_cadence_due`,
    `initialization_completed`, `auto_planning_enabled`, `startup_recovery`).
    Local day uses DB time and the instance IANA zone.
- A date alone, ordinary wish, Actor/profile/relationship change,
  pause/cancel/abandon or context repair never manufactures a budget; those
  stay hints (`request_goal_planning` keeps them).
- One run may admit several visible episode keys. A failed run keeps them
  spent; more model work needs a new completion, local day or explicit Owner
  event. Same-day retries never reset budget. Private-profile events keep
  individual eligibility (never a global max watermark).
- The final Agent boundary rechecks processing row, claim revision, lease,
  Owner actor, profile/mode and capacity before writing admission. Spent
  budgets return `awaiting_trigger` without consuming events. A recovered
  durable commit returns before any new admission or model call. Owner
  requests with free capacity keep their explicit behaviour, including
  suggestions when automatic planning is disabled.
- Repair creates one stable `daily_cadence_due` event (with `local_date`) when
  the day is unspent and capacity is free; it never resets failed or committed
  history.

## Set semantics

1. A final set is applied atomically. `dependencies` maps real Goal IDs to
   real prerequisite IDs (same-instance AND); self-edges, cycles and
   private-to-shared edges are rejected. `derived_from` is provenance only.
2. Manual relative order is preserved. Scoped automatic reorder reuses visible
   rank positions and never moves hidden Goals; new/resumed Goals append.
3. Owner protection/pause/cancel cannot be undone by the Planner. Legal
   unprotected system pauses may resume; new actions still recheck lifecycle,
   dependencies and current facts.
4. Source imports link existing terminal/paused/cancelled IDs. Legacy
   desires/goals leave current persona projections only through semantic
   review, explicit source association or a non-active candidate — never regex
   deletion.
5. Life lock is taken before reading the idempotency ledger; same-key
   concurrent replay returns the same stored IDs and result; input maps are
   not mutated.
6. Scheduled wishes without an active `goal_ref` return `planning_requested`
   and do not call Schedule generation. Ordinary cognition reads only a compact
   `goal_policy` capacity summary.

## Native Tools

- `goal_planner.query` has no mutation seam. `goal_planner.commit` uses the
  trusted run target and current mode / Owner / profile / policy / facts /
  claim / lease; model parameters cannot grant authorization, change
  progress/evidence/terminal state or widen policy. One accepted commit per run;
  a committed run repeating another command is rejected, its original key
  replays.
- **Life-goal screen** (T-421, `goal_life_screen.go`): before the commit
  transaction, `goal_planner.commit` Prepare asks System One (point
  `goal.replenish_plan`) about each `create` change: is it something the
  character pursues in her own life (finish, make, get, go, learn, save, meet)
  rather than a way of chatting with or treating the other person, and does it
  need means this world lacks (online shopping/stores, delivery)? A chat
  strategy or missing means returns a handled `goal_not_life_goal` receipt
  (`rejected_goals` + guidance) with no effect; the planner may rewrite once.
  No reading (System One off/unsure) keeps the goal. Existing goals, pauses,
  resumes and review-only commits are not screened.
- `commit_succeeded` recovers even pure sort/dependency/review commits with
  empty `applied[]`; persistence is never inferred from model text.
- Query coverage (`goalPlannerQueryCoverage`) counts distinct completed native
  query receipts; failed/duplicate queries and a query in the same batch as the
  commit do not count as a consumed snapshot or post-commit reread. Coverage
  and reread are advisories — no forced creation or commit, no fake receipts.
  `no_change` / `awaiting_facts` are legal outcomes.
- Event consumption stores `processed_run_id`; only current/shared-profile
  events captured before the claim watermark are consumed. Private events stay
  pending until activation.

### Context review holds

- Goals flagged `context_review_required` stay held until a legitimate commit
  lists them in `reviewed_goal_ids` (reason + reviewed IDs with consumed
  snapshot fences; no changes, source or criteria needed). Empty initial
  criteria with `needs_reflection=true` remain valid after review; the Planner
  must not invent criteria.
- The literal token `context_review_required` inside `dependencies` is state
  metadata: it is dropped with warning `planner_context_review_flag_ignored`.
  An all-metadata entry leaves stored prerequisites intact; an explicitly
  empty list still clears them. This never infers a review.
- Omitted technical fences are bound from a real earlier physical snapshot
  query, else from the immutable fence in this run's initial prompt — never
  from the latest DB, never from a same-batch query, never overwriting an
  explicit stale value (which yields `awaiting_state`). CAS still decides.
- Recovery (`RepairGoalPlanning`, native_query_v2) creates one stable trigger
  per held semantic Goal/context signature (genuine Actor/profile event
  sequence; not evaluation revision, not its own event), subject to current
  auto-planning, permissions, backoff and `max_attempts`. Committed runs and
  failed history are immutable.
- A last handled/no-effect commit summarized as failed/`blocked_by_policy` is
  reconciled to `awaiting_facts`; real refusals and committed results keep
  their status. Handled feedback carries `warning_code`, disposition and both
  no-effect fields; order errors use `goal_set_order_incomplete` /
  `goal_set_order_duplicate`.

## Recovery policy

Owner-only `recovery_policy` on `goal_set_policies` (CAS-protected):
`merge_window_seconds` 1..60 (default 2), `retry_backoff_seconds` 5..3600
(default 60), `max_attempts` 1..10 (default 5), `lease_seconds` 60..600
(default 300), `candidate_limit` 1..20 (default 20). The model cannot change
it. Request availability and lease expiry use database time. Policy-blocked
work stays durable; retries cannot grant fresh automatic budget. Failed Tool
decisions are retries, never "no viable candidate"; a no-viable result does
not justify an extra same-day call. Queued deadlines keep their original merge
window.

## Error matrix

| Condition | Result |
|---|---|
| Sixth activation / full candidate storage | Domain conflict; no hidden fallback |
| Capacity full (any entry) | `capacity_full`, no model call, hints kept |
| Stale collection/facts/claim, inactive instance | Reject mutation; bounded reread/retry |
| Auto planning or suggestions closed | Commit denied; existing execution unchanged |
| Invalid dependency/order/source decision | Whole transaction rolls back |
| Missing no-candidate reason/review condition | Invalid Agent contract |
| Foreign/profile/private-claim violation | Authority refusal, no domain change |
| Dependency SQL failure | Real database error propagated |
| Owner Actor-context stale version | HTTP 409; browser keeps draft |

## Tests

`goal_planner*_test.go`, `goal_planner_request_policy_test.go`,
`goal_planner_commit_recovery_test.go`, `goal_agent_cadence_test.go`
(real PostgreSQL; skips without `GO_CORE_TEST_DATABASE_URL`). Tool descriptions
must satisfy the registry's 512-rune limit. OpenAPI artifacts and generated
clients change together with the boundary.

## Related

- [Goal Evaluation](goal-evaluation-contract.md) · [Goal, Life consistency](goal-life-consistency-contract.md) · [Autonomy](fluctlight-autonomy-contract.md)
- [Structured turn](structured-turn-contract.md) (physical request policy, `AllowedToolNames`) · [Persistence](fluctlight-persistence-contract.md)
