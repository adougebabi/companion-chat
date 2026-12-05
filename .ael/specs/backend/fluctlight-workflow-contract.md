---
paths:
    - apps/core-go/internal/workflow/workflow.go
    - apps/core-go/internal/workflow/runtime.go
    - apps/core-go/internal/workflow/activity_heartbeat.go
    - apps/core-go/internal/workflow/schedule_ledger.go
    - apps/core-go/internal/workflow/provider_capacity_retry.go
    - apps/core-go/internal/workflow/wardrobe.go
    - apps/core-go/internal/workflow/persona_preparation.go
    - apps/core-go/cmd/worker
---

# Fluctlight Durable Workflow Contract

Temporal is the only durable execution runtime. Workflow history runs
processes; it never replaces PostgreSQL domain facts, the outbox/inbox, Redis
transport or media metadata. No Celery, custom queues, Redis delayed jobs or a
second engine.

Owned elsewhere: WakeUp cadence and execution →
[Autonomy](fluctlight-autonomy-contract.md); conversation summary, idle segments
and daily memory → [Memory](fluctlight-memory-contract.md); creation/bootstrap
order → [Initialization](initialization-preparation-contract.md); workflow
management HTTP → [API](fluctlight-api-contract.md).

## Committed intents

- A domain transaction writes business state plus a
  `platform_workflow_intents` row with a stable workflow ID; Temporal is started
  only afterwards by the Worker dispatcher
  ([Persistence](fluctlight-persistence-contract.md)). Starting without a
  committed intent is forbidden.
- Every post-cutover execution uses `normalizedWorkflowID` (`go:` prefix).
- Domain status is readable from PostgreSQL without interpreting Temporal
  history. PostgreSQL is authoritative for intent state; the Worker's in-memory
  `Started` map is only an observation cache and never excludes an intent that
  SQL says is pending.
- External Provider/object effects use stable request IDs and idempotent
  lookup; replay alone does not make an effect exactly-once. Stale or
  cancelled executions cannot commit domain results.

## Process topology

- API and Worker share one Go module/image (`cmd/api`, `cmd/worker`). Only the
  Worker polls task queues, dispatches intents, reconciles, publishes the
  outbox and prunes diagnostics.
- Queues and Activity concurrency (`StartWorkers`):

| Queue | Concurrency | New executions |
| --- | --- | --- |
| `interaction` | 2 | private-chat cognition, `autonomy.action`, `capability.action` |
| `lifecycle` | 2 | owner-request cognition, schedules, daily review, wardrobe, studio, diary, intention triggers, activity resolution, embeddings, persona compile/switch, goals, summaries/segments/daily memory, platform control |
| `lifecycle-critical` | 2 | `wake_up.current`, `reflection.run` |
| `media` | 1 | media generation and deletion |
| `visual-identity` | 1 | `visual_identity.initialize` |
| `world-events` | 2 | `world.events.generate` |
| `reply-continuation-v1` | 2 | reply continuation |

- Registrations are queue-specific. A workflow may be registered on an old lane
  and its replacement only while old histories drain (e.g. WakeUp/Reflection
  and Visual Identity still registered on `lifecycle`; cognition on
  `interaction`).
- Worker Deployment Versioning: deployment `fluctlight`, build ID
  `TEMPORAL_WORKER_BUILD_ID` (default `platform-v1`), AutoUpgrade default.
  The Worker starts all pollers, then `EnsureWorkerDeploymentCurrentVersion`
  retries the idempotent set-current call with bounded backoff (never
  `AllowNoPollers` / `IgnoreMissingTaskQueues`), and only then writes
  readiness. Already-current is a no-op; failure keeps the Worker unready and
  leaves intents retryable.
- Worker loops (dispatch/reply/reconcile share one serialized lane; outbox
  delivery, maintenance, repairs and readiness run in independent lanes).
  Shutdown cancels and joins lanes before closing shared clients.

## Dispatch

- Each pass selects at most `limit` (≥ 1) eligible `pending`/`retry` intents
  whose `next_attempt_at` has passed. Fairness first: one candidate per intent
  class per round, then by priority (`dispatcherIntentOrder`):

  `persona.compile`, `cognition.*` (0) → `media.*` (1) → `schedule.*` (2) →
  `wake_up.*` (3) → `daily_review.*` (4) → `autonomy.*` (5) →
  `capability.*` (6) → `reflection.*` (7) → `visual_identity.*` (8) →
  other (9); then `created_at`, `intent_id`.

  A visual-identity or media backlog therefore cannot starve cognition or
  lifecycle work.
- Gates: cognition, WakeUp, reflection, goal, wardrobe, schedule, diary, visual
  identity, intention, activity and action intents wait while the Fluctlight's
  `persona.compile` for its current revision is unfinished. WakeUp and
  reflection wait while the same Fluctlight has active cognition. Creation-stage
  readiness is applied in the same query (`creation_order.go`).
- Before dispatching `cognition.processing` the dispatcher preempts that
  Fluctlight's WakeUp (`CancelLifecycleForCognition`, degraded cancellation
  only logs) and skips facts with a live (< 10 min) synchronous claim. A
  running Reflection is not preempted; it finishes its snapshot window.
- `WorkflowExecutionAlreadyStarted` is a replay guard, not an error. Unknown
  intent types stay pending with a bounded warning. A transient start failure
  leaves the intent eligible.

## Retry budgets and reuse

Outer retry budgets (`workflowIntentMaximumAttempts`), in addition to Activity
attempts; exhaustion settles the domain row where applicable and moves the
intent to `dead_letter` — never an unbounded `retry` loop:

| Intent | Max executions |
| --- | --- |
| `cognition.processing`, `persona.compile`, `persona.owner_switch` | 3 |
| `autonomy.action`, `capability.action`, `wake_up.current`, `reflection.run`, `goal.plan`, `goal.evaluate` | 5 |
| `schedule.current_day`, `wardrobe.initialize` | 3 (code; Owner target for schedule is two — see [Life world](fluctlight-life-world-contract.md)) |
| `studio.generate`, `diary.generate`, `media.delete`, `schedule.owner` | 1 |
| `intention.trigger`, `memory.embedding` | unbounded; domain state decides |

- `memory.embedding` failures back off 5 min doubling to 6 h and are only
  reselected while an embedding provider is configured; they never
  dead-letter.
- Requeued terminal failures reuse the stable ID with
  `ALLOW_DUPLICATE_FAILED_ONLY` (WakeUp uses `ALLOW_DUPLICATE`; the cycle key
  keeps it idempotent). `AlreadyStarted` counts as running only after Describe
  confirms RUNNING; an old Run handle is never logged as a new dispatch.
- Provider-capacity waits do not consume attempts; exhausting the capacity wait
  dead-letters with `provider_capacity_wait_exhausted`.

## Reconciliation

- `ReconcileOnce` keyset-pages eligible intents by `intent_id` with a cursor
  that wraps after the last page, so long-lived healthy executions never pin
  the front of every batch. The DB cursor is closed before any Temporal call.
- Terminal Temporal states map to explicit durable status, keeping a bounded
  terminal reason from history or the Activity. If history is unavailable the
  intent stays eligible; the reason is never replaced with a generic code.
  Observation outages consume no attempts.
- A failed `schedule.current_day` ledger whose stable workflow is actually
  RUNNING (non-empty RunID) is restored to `started` without counting an
  attempt, dispatching, signalling or restarting. Same narrow repair applies to
  wardrobe. Unknown/terminal/Describe-error observations write nothing.

## Execution rules

- Durable waits use `workflow.Sleep` / timers, never `time.After`, Redis TTL or
  in-process timers. Long-polling waits continue-as-new with bounded history.
- Long Activities heartbeat (Visual Identity every 10 s, before work starts),
  honour timeouts and cooperative cancellation, and have bounded shutdown.
- Workflow code changes keep old histories replayable (version markers, e.g.
  the scheduled-action path in `IntentionTriggerWorkflow`), or stay routed to a
  compatible Worker until drained. History is never silently abandoned.
- Owner diagnostics call `WorkflowRuntime.List` on demand only (≤ 200 items,
  5 s deadline → `workflow_runtime_unavailable`).
- Visual Identity initialization is internal: its timeline is shown in
  Diagnostics/Visual Identity, never as a proactive chat message.

### Cognition

- `ProcessCognitionInbox` reuses the inbox/message idempotency keys; a processed
  fact returns its prior result without a Provider call.
- Claims are owner-conditional (`releaseCognitionClaim`): a failed attempt
  returns the inbox to `pending` with the lease cleared before Temporal
  retries; if the assistant message for the turn already exists the inbox is
  settled `processed`. A late cleanup never clears a newer claim. Claim order
  is decided by earlier inbox rows still pending/claimed, not by a lagging
  `last_processed_sequence`.
- Per-character serialization uses a fenced logical lease. A busy lease returns
  `waiting_for_agent` without spending an attempt; the workflow sleeps 5 s
  (honouring pause/cancel) and continues with the same workflow/intent/inbox.
- `life.owner_request.submitted` facts run on an independent ordered inbox lane
  on `lifecycle` and never take the private-chat lease during Provider work.
  Before each mutating Tool transaction and final settlement they lock
  lifecycle → Life and re-validate the unexpired claim owner (`FOR SHARE`).
  Transient assessment failures and wardrobe CAS conflicts reassess the same
  pending record: at most 3 assessments with durable waits of 15 s and 60 s,
  then explicit failed/deferred settlement. Genuine model rejection,
  cancellation or configuration errors are not retried. Operation IDs include
  the automatic attempt ordinal.
- Reflection scans only the processed prefix before the earliest unresolved
  inbox fact; owner-request settlement schedules its own reflection intent.
- Errors log `conversation_id`, `fluctlight_id`, `turn_id`,
  `idempotency_key` — never credentials.

### Persona preparation

`persona.compile` keeps three Activity attempts; exhaustion is an explicit
failed preparation, recovered only through the revision/idempotency-fenced
`persona-preparation/recover` command. Chat acceptance under the
lifecycle/Life lock returns `persona_preparation_pending` (pending/running) or
`persona_preparation_failed` (failed/dead-letter/cancelled) before writing any
message; an accepted pending turn whose preparation later fails settles with
`persona_preparation_failed`. Characters with no preparation row stay ready.

### Intention triggers

`intention.trigger` (lifecycle) IDs include Intention entity and revision.
Pause/cancel/complete/expire marks active trigger intents
`cancel_requested`. Time triggers sleep in workflow; event/semantic triggers
poll every minute with continue-as-new until a newer processed fact exists.
A linked scheduled action starts `life.activity.start` once (item-scoped
operation ID) and advances it after `not_before` (revision-scoped). A stale or
inactive Intention cannot settle a body effect. Failed runs retry every 5 min;
domain closure, not an attempt count, ends them.

### Wardrobe preparation

`WardrobePreparationWorkflow`: one Activity per staged preparation or wear
attempt; `awaiting_wear` waits one minute then continues-as-new. Retries use
1- and 2-minute backoff, max three executions, then `dead_letter`. Automatic
repair (`RepairWardrobePreparations`) retries only active characters, skips
cancelled/paused rows before `LIMIT`, and rotates to an attempt-specific
intent. `POST /api/fluctlights/{id}/wardrobe/recover` (reason +
idempotencyKey) resets only a failed/dead-letter current initializer; it never
reverses cancellation or reopens a completed preparation.

## Error matrix

| Condition | Result |
| --- | --- |
| Duplicate start | Stable ID; no second effect. |
| Worker/DB/Temporal restart mid-timer or Activity | Resume from history and stable IDs. |
| Provider succeeded before result commit | Recover via stable request ID. |
| Activity misses heartbeat/timeout | Retry or cancel by policy; stale run cannot commit. |
| Active history not replayable by new code | Release blocked; keep compatible Worker. |
| Unauthorized management command | Rejected, no runtime mutation. |

## Tests

`internal/workflow/*_test.go` (registry/queue ownership, dispatch order and
fairness, retry exhaustion, schedule ledger repair, wardrobe recovery, busy
cognition wait); `temporal_runtime_integration_test.go` and
`worker_shutdown_test.go` for runtime behaviour. Replay tests are required
before any workflow code change.

## Related

- [Autonomy](fluctlight-autonomy-contract.md), [Memory](fluctlight-memory-contract.md)
- [Persistence](fluctlight-persistence-contract.md), [Event](fluctlight-event-contract.md)
- [Initialization](initialization-preparation-contract.md)
