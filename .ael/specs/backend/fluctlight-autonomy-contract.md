---
paths:
    - apps/core-go/internal/core/autonomy.go
    - apps/core-go/internal/core/autonomy_policy.go
    - apps/core-go/internal/core/owner_autonomy_policy.go
    - apps/core-go/internal/core/paused_autonomy.go
    - apps/core-go/internal/core/proactive_delivery.go
    - apps/core-go/internal/core/proactive_topics.go
    - apps/core-go/internal/core/wakeup.go
    - apps/core-go/internal/core/wakeup_backoff.go
    - apps/core-go/internal/core/wakeup_event_context_integration_test.go
    - apps/core-go/internal/core/wakeup_cadence_integration_test.go
    - apps/core-go/internal/core/wakeup_intents_test.go
    - apps/core-go/internal/core/wakeup_outreach_protocol_test.go
    - apps/core-go/internal/core/wakeup_progress.go
    - apps/core-go/internal/core/wakeup_test.go
    - apps/core-go/internal/core/redis_triggers.go
    - apps/core-go/internal/core/intention_runtime.go
    - apps/core-go/internal/core/intention_capabilities.go
    - apps/core-go/internal/core/scheduled_intention_runtime.go
    - apps/core-go/internal/core/goal_intention.go
    - apps/core-go/internal/core/goal_execution.go
    - apps/core-go/internal/core/goal_execution_admission.go
    - apps/core-go/internal/core/goal_execution_correctness_test.go
    - apps/core-go/internal/core/goal_execution_handoff.go
    - apps/core-go/internal/core/goal_execution_handoff_integration_test.go
    - apps/core-go/internal/core/goal_execution_handoff_test.go
    - apps/core-go/internal/core/goal_attempt_recovery.go
    - apps/core-go/internal/core/typed_slots.go
    - apps/core-go/internal/core/capability_requests.go
    - apps/core-go/internal/core/moment_inspect_capability.go
---

# Fluctlight Autonomy Contract

Autonomy covers pre-authorized Goals/Intentions, the periodic WakeUp loop,
daily review, autonomous actions (proactive message, Moment, life activity) and
their governance. The LLM owns semantic proposals and Tool choice; Go Core owns
lifecycle, permissions, budgets, timing facts, transactions, audit and
workflow. The Owner grants policy in advance; allowed actions need no
per-action confirmation.

Go Core never derives an action from idle time, Schedule text, keywords or
occupation. `now - lastMessage > 10m -> send("I miss you")` is forbidden;
time and engagement facts are model inputs only.

Goal assessment lives in [Goal Evaluation](goal-evaluation-contract.md); the
Goal set in [Goal Planner](goal-planner-contract.md); durable dispatch and the
Intention trigger workflow in [Workflow](fluctlight-workflow-contract.md);
the System One gate in [System One](system-one-decision-contract.md).

## Goals and Intentions

- Goal source is `drive | event | human | self`; a Human request is evidence,
  not forced execution. Status: `candidate | active | paused | completed |
  abandoned | cancelled`. A Goal has no side effect.
- An Intention carries Goal/one-shot Event reference, action, preferred time,
  typed trigger (time / event / semantic), confidence, expiration, evidence,
  permission/budget snapshot, status and revision. Free-form code or keyword
  triggers are rejected. Semantic triggers react only to a newer processed fact.
- Goal and Intention rows are owned by one Fluctlight; an Intention may
  reference a Goal only when `(fluctlight_id, goal_id)` matches. Qualification,
  pause/resume, completion, expiration and cancellation append immutable
  governance rows (actor, old/new status, reason, revision); history is never
  deleted or rewritten. A paused Intention past expiration transitions to
  `expired`, never resumes.
- A qualified Intention creates one revision-scoped `intention.trigger` intent.
  Maturity writes one stable `agency.intention_due` fact and attempt identity;
  that fact re-enters ordinary native cognition. The timer never executes an
  action directly.
- A decision serving a due Intention must cite both Goal and Intention opaque
  refs, or it fails before any Tool effect. The primary completed / failed /
  cancelled / suppressed ActionOutcome settles exactly one attempt; replay
  reuses the stored settlement. An accepted virtual activity stays pending until
  its confirmed result; start alone never completes an Intention.
- `intention.schedule` is the controlled path from a future virtual action to
  an accepted Schedule item: it commits or reuses Goal and Intention in the
  same transaction as the versioned item and time trigger. A typed action link,
  not Schedule prose, grants execution; at due time Core rechecks accepted
  version, action plan, time and Intention status. Completion of the linked
  activity can settle the Intention and a sole-criterion Goal; failure pauses
  the Intention for reassessment; cancelling the accepted Schedule cancels open
  linked Intentions (and a Goal with no other open Intention). A stale link or
  cancelled run is never replayed into a new activity.

### Linked execution admission and Attempts

- A due cognition is claimed (durable Attempt row) before projection or
  Provider I/O. Failure records the Attempt and failed inbox together; a retry
  is a new Agent run and Attempt that keeps earlier committed receipts. Never
  replay a failed native Agent wholesale.
- New effects require: active Goal, matching instance/profile, live revisions,
  permission, window, mature time trigger and elapsed `next_attempt_at`. Admission
  and governance share Life -> inbox/domain-row lock order; Provider work stays
  outside transactions.
- Only completed ACTION receipts settle synchronous success. QUERY / no_op never
  prove business success; async acceptance binds the actual operation. Goal
  standards are judged by Goal Evaluation, not by action success. Duplicate
  suppression does not complete an Attempt. Child failure codes propagate into
  the primary outcome; policy/permission failures stop retries regardless of
  sibling order.
- Callback reconciliation reads actual activity / media / visual-identity
  state (media success needs a ready owned asset). Unknown operations are
  never resubmitted; after six unresolved checks the Intention is held as
  `needs_reconciliation`, while a real late callback may still settle.
- `product.goal_retry`: `max_attempts` 1..20, `base_seconds` 30..3600,
  `max_seconds` >= base and <= 86400; defaults 5 / 60 / 3600 with stable <=25%
  jitter. Explicit denial/refusal does not auto-retry; suppression is not a
  failed effort. `next_attempt_at` is also the durable workflow due time.
- Queued Intentions pause/cancel with their Goal; a standards change pauses
  them for reassessment. Resume checks expiration and refuses while an
  operation is unresolved.

| Condition | Result |
| --- | --- |
| Inactive Goal, stale due, foreign scope | Suppress/reject before any Tool effect (`goal_not_active`, `intention_due_stale`) |
| Future time trigger | `intention_trigger_not_due` |
| Backoff not elapsed | `intention_retry_not_due`; queued evidence kept |
| Hard deadline passed | Expire the unstarted Intention; no permanent due/retry |
| Resume while operation unresolved | `intention_operation_reconciliation_required` |
| Intention expires before trigger apply | Append `expired`; no due fact |
| Same trigger revision replayed | Same due fact, inbox and attempt IDs |

### Accepted-plan handoff

An accepted native Goal plan stores `execution_hint.execution_handoff`
(plan_id / status / attempts / not_before / last_wake_id) in the same
transaction. WakeUp presents at most five eligible obligations (bound to the
actual admitted reference index) to System One and its own model. The model
decides native Tool execution or an honest wait; Core never turns `next_step`
text into an action. A plan gets at most three successful reconsiderations with
ten-minute backoff; failed / cancelled / sleeping / deferred cycles and replays
do not consume budget. Context review, prerequisite review, pause, hard
deadline or an Intention already qualified/due/running/paused hold execution.
Hidden Goals are neither offered nor consumed. No synthetic user message.

## Autonomous action policy

- Background Agents pass `AuthorizationPolicy="autonomy"` explicitly. Each Tool
  checks the actual permission, quiet hours, cooldown and budget in its own
  short transaction; `tool_policy_reservations` reserves budget once per run.
  Internal cognition continues when external actions are denied. Direct Owner
  commands use Owner authorization, not Agent names.
- Tool preparation and Provider work run outside the transaction; domain
  effect, receipt and outbox commit together. A later sibling/model/final
  failure preserves earlier committed effects; retries never rerun the whole
  Agent. Policy revocation blocks new operations, never erases receipts.
- Allowed: any installed, preflighted capability plus internal Memory /
  Relationship / Goal / Intention candidates; product code does not restrict
  the semantic action type.
- Forbidden regardless of model confidence: identity-anchor / safety / Owner
  permission change, Provider or infrastructure settings, destructive action on
  another Actor's data, budget bypass, external irreversible action.
- The Owner may inspect / pause / resume / cancel pending Goals, Intentions and
  workflows and set `autonomy_mode` plus per-action policy. Governance appends
  history and audit, cancels cooperative workflow, and never erases facts.
- Paused mode blocks new autonomous external actions; time, context, Schedule,
  affect/drive decay, inbox facts and explicit Human interaction continue.
  Screen/mute blocks proactive visibility without punishing Relationship.
- Quiet hours: `{start:"HH:mm", end:"HH:mm", timezone: IANA, days?: int[]}`
  (Owner write `quietHours`, stored `quiet_hours`). `days` omitted = daily;
  otherwise 1–7 unique integers 0 (Sunday)..6. Evaluate in the policy timezone;
  the after-midnight part of an overnight window belongs to the start day
  (`AddDate(0,0,-1)`, not -24h); end is exclusive. Empty / duplicate /
  fractional / out-of-range days reject the policy. Changes never rewrite
  accepted requests.
- Proactive delivery suppresses an exact duplicate assistant text sent by the
  same Fluctlight in the same Conversation within 12 hours: the action
  completes with `delivery_status=duplicate_suppressed` and no new message.
  Repeated autonomous topic+purpose with no new inbound message is suppressed
  for `product.autonomy.topic_suppression_seconds` (300..604800, default 43200).
- A Moment defaults to shared-feed visibility (`participants`); today only the
  Owner's authorized instances read it.

### Missing direct Conversation

WakeUp calls `EnsureDirectConversation` before building its projection, so a
valid `conversation.reply` is never downgraded because the chat page was never
opened; only a creation failure is a workflow error. Every other autonomous
path (autonomy actions, native/Intention cognition, daily review) refuses
without a direct Conversation and never creates one. Gap: `ProcessDailyReview`
currently returns the `directTarget` not-found error instead of a bounded
refusal (task T-283).

## Periodic WakeUp

`WakeUpWorkflow -> ProcessWakeUpActivity -> App.ProcessWakeUp` runs the formal
WakeUp Agent for one cycle and completes.

- Durable clock: one stable `wake_up.current` intent per Fluctlight, workflow
  ID `wake_up:<fluctlight_id>`, correlation `wake_up:<fid>:cycle:<n>`.
  `platform_workflow_intents.next_attempt_at`, status and payload cycle are the
  authority; each outcome writes the next due time in the same transaction as
  its cognition fact. Redis `fluctlight:wakeup:due:<fid>` is only a hint.
- Cadence (Owner design, T-289; constants in `wakeup.go`, the Worker owns no
  interval): an accepted user message starts a new idle epoch (`idle_epoch`,
  `idle_since`) and the first wake comes 10 minutes later (`first_10m`); a
  newer message restarts that timer and clears any pending requested time;
  a message the WakeUp itself publishes starts a new epoch the same way.
  Each settled cycle may return an optional `next_wake` declaration:
  `need=every_10_minutes` wakes again after 10 minutes (`short_term_10m`);
  `need=at` with an RFC3339 `at` wakes at that time (`short_term_at`), bounded
  to [now+5m, now+24h] (out-of-range values are clamped, a malformed time falls
  back to 10 minutes, unknown needs are ignored); `need=none` or no declaration
  runs the routine check after 30 minutes (`routine_30m`). A requested time
  later than the next routine check stays pending in `wake_requested_at`
  until reached, replaced or cleared by `none`; an undeclared cycle (failed
  run, sleep, disabled, inactive) keeps it. The next due is never later than
  the next Schedule item boundary, active activity `not_before` /
  `active_until` (`life_boundary`) or a pending Goal handoff review time.
  The clock payload records `idle_phase` and `wake_next_due`; the persisted
  wake result records the `next_wake` declaration and any adjustment. A new
  inbox fact during a routine wait brings the next wake within 10 minutes.
  `product.wakeup.enabled=false` pauses the timer; `product.wakeup` has no
  interval (a stored or submitted `interval_seconds` is ignored/dropped).
  Rows written by the retired cadence (`idle_slot`, `idle_noop_streak`,
  `idle_backoff_until`) keep their due until their next settlement.
- Each released cycle carries its frozen idle epoch and cycle; at start, before
  any Tool mutation and at settlement Core rechecks both under the lifecycle
  lock. A newer user message cancels stale work without a wake fact, child
  intent or new clock. Due release is a status/due/cycle CAS so Redis expiry,
  multiple Workers, startup repair and the sweep converge on one cycle.
- First release requires an accepted (or superseded) Schedule record for the
  Fluctlight; afterwards a pending/failed current-day Schedule does not block
  WakeUp, which runs with explicit schedule status and no invented activity.
- A sleeping Fluctlight settles due state and persists `no_op/sleeping` without
  a model call. The System One automatic gate (`runtime.wakeup`) may defer the
  cycle (`system_one_deferred`, `not_before`).
- New WakeUp/Reflection Runs use the `lifecycle-critical` queue; legacy
  histories stay registered on `lifecycle`. Paused/disabled suppresses Provider
  work; resume releases an overdue cycle after jitter. Retired is terminal.
- The Agent selects native Tools; each runs through `ExecuteTool` and its
  receipt feeds the next decision. `conversation.reply` and `moment.publish`
  commit through the publication service; the handler consumes committed
  results and never executes calls a second time. No synthetic user message.
- Final output: `action_type` plus private `response_intent`. A legal final
  `no_op` completes silently and persists its reason; `response_intent` is never
  published. Narrative or raw Provider text never becomes chat.
- `conversation.reply` rejects trimmed, case-insensitive exact `no_op`, `noop`,
  `no-op`, `none` with non-retryable `reply_control_value_invalid` (natural prose
  containing them is fine). Failed/rejected Tool attempts stay in audit but do
  not turn a final no_op into `completed/agent_tools_committed`.
- Every cycle commits one sequenced, processed `internal.wake_up` fact, a
  `cognition_wakeups` row and one stable `reflection.run` intent. Reflection
  consumes it through its evidence window; WakeUp never writes self-model or
  personality values. A duplicate cycle returns the existing row and IDs
  without consuming another sequence.

| Condition | Result |
| --- | --- |
| Missing/negative cycle or Fluctlight ID | `wake_up_*_required/invalid`; no fact or action |
| Assessment with neither decision nor Tool call, unsupported action | Reject; no synthetic state or fallback action |
| Autonomy paused, capability not installed/authorized, malformed arguments | Persist the cycle `blocked`/`deferred`; no external action |
| Provider failure / invalid final after commits | Failed run, committed effects retained; requeue after bounded backoff |
| Duplicate cycle | Existing `cognition_wakeups` row; no new Provider call or publication |
| Redis SET/expiry/listener lost | PostgreSQL sweep releases the same cycle |
| Cancelled workflow / retired Fluctlight | Not restarted automatically |

### Redis hints

- Keys: `fluctlight:reflection:due:<intent_id>`, `fluctlight:wakeup:due:<fid>`.
  `RedisTriggerListener` subscribes to `__keyevent@*__:expired` (requires
  `notify-keyspace-events Ex`); `HandleRedisExpiredTrigger` only advances the
  matching PostgreSQL due state — it never calls a Provider or starts a second
  workflow.
- A completed user turn creates one delayed `reflection.run` intent with a
  30-minute quiet period; its action-result fact joins that same evidence window.
- Startup repair and periodic due scans cover lost notifications. Redis
  unavailable never fails a user turn. Inactive/paused Fluctlights get no new key.

## Daily review

A ready current-local-day Schedule lets the Worker enqueue a stable
`life_world.daily_review` fact (accepted Schedule, active Goals/Intentions,
direct-conversation target, frozen Foundation). The model chooses `no_op`,
`proactive_message` or `moment`. Retry reuses the local-date fact ID; no
duplicate Moment or message. `schedule_pending` waits a bounded interval and
continues as new with an empty `local_date` so the next run recomputes the
current local day.

## Drive / Preference slots and capability requests

- `DriveSlot` / `PreferenceSlot` keys are instance-scoped, semantically open;
  values validate against the declared `value_schema`. Revisions are immutable
  and supersede. Reflection applies slots inside its evidence-window
  transaction with state-revision CAS; active slots appear in the next
  projection. No fixed Drive enum, no arbitrary JSON into inner state.
- `capability.request` is always visible; it records a missing capability
  (aggregated globally by `capability_key`, sources kept per Fluctlight) and
  never executes anything. A native call to an unknown/uninstalled capability
  records an idempotent request and returns `capability_not_found`; it never
  claims the action happened.
- Owner review moves requests through `proposed | reviewing | accepted |
  rejected | fulfilled | cancelled`; `fulfilled` requires a registered,
  preflighted direct Capability with a valid `CapabilityDefinition`.

## Moment recall

`moment.inspect({local_date?, cursor?, limit?})` reads the Fluctlight's own
committed visible posts: Owner + Fluctlight authorized, stored owner and author
are self, hidden posts and drafts excluded. Limit default 10, max 30; cursor
binds Owner/self/date and pages by `(created_at, id)`. Read-only: never mutates
feed positions or publishes. Writer receives actual results as
`published_moments`; only a completed `moment.publish` receipt supplies
`published_text`. Foreign Owner or cursor: reject without leak.

## Tests

Policy/governance/quiet-hours: `autonomy_policy_test.go`. Goal execution and
handoff: `goal_execution*_test.go`, `goal_execution_handoff_test.go`. WakeUp
cadence, idle epoch, backoff and silence: `wakeup*_test.go`. Real PostgreSQL
cases need `GO_CORE_TEST_DATABASE_URL`; see
[Quality guidelines](quality-guidelines.md) for what scripted tests prove.

## Related

- [Workflow](fluctlight-workflow-contract.md) · [Goal Evaluation](goal-evaluation-contract.md) · [Goal Planner](goal-planner-contract.md)
- [Goal, Life consistency](goal-life-consistency-contract.md) · [Life World](fluctlight-life-world-contract.md)
- [System One](system-one-decision-contract.md) · [Persistence](fluctlight-persistence-contract.md) · [Prompt composition](prompt-composition-contract.md)
