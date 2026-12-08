---
paths:
    - apps/core-go/internal/ai/model
    - apps/core-go/internal/core/provider_queue.go
    - apps/core-go/internal/core/provider_redis_queue.go
    - apps/core-go/internal/core/provider_capacity.go
    - apps/core-go/internal/core/logical_agent_run.go
    - apps/core-go/internal/core/diagnostic_model_runs_filter.go
    - apps/core-go/internal/migrations/logical_agent_leases.go
    - apps/core-go/internal/migrations/serial_llm_queue.go
---

# Fluctlight Provider Queue Contract

## Scope

Every Core Provider HTTP request (`ProviderClient.Structured*`, `Text`,
`StreamText`, `Embed`, and each physical ADK `Generate`/`Stream`) creates one
durable `diagnostic_model_runs` row before execution and enters the generated
or embedding queue. The queue is an in-process priority/FIFO executor plus an
optional Redis cross-process coordinator. Redis is an acceleration/lease layer;
domain workflows, PostgreSQL and Temporal still own retries, idempotency and
side effects. Model binding selection is in
[Provider](fluctlight-provider-contract.md#model-roles-and-agent-routing).

## Signatures

- `runProviderQueued(p, ctx, role, scenario, priority, diagnosticID, fn)`
- `runtime_settings["llm.queue"]`:
  `{"generated_concurrency": 1, "embedding_concurrency": 1, "queue_wait_timeout_seconds": 1800}`
- `GET /api/diagnostics/model-runs` items include `bindingRole`, `scenario`,
  `priority`, `queuedAt`, `startedAt`, `completedAt`.
- `ProviderClient.SetRedisClient(client, processID)`,
  `ProviderClient.ReconcileRedisQueue(ctx, role)`,
  `acquireProviderRedisSlot(ctx, role, priority, limit, diagnosticID)` (returns
  an owner-checked release, enabled flag, bounded error).
- Redis keys: `fluctlight:llm:<binding>:pending|processing|sequence` and
  short-lived `fluctlight:llm:job:<id>` hashes.
- `enterLogicalAgentRun(ctx, store, owner, kind)` (table `logical_agent_leases`).

## Settings

| Field | Default | Valid | Invalid |
| --- | --- | --- | --- |
| `generated_concurrency` | 1 | integer 1–8 | reject, keep previous |
| `embedding_concurrency` | 1 | integer 1–8 | reject, keep previous |
| `queue_wait_timeout_seconds` | 1800 | integer 1–86400 | reject, keep previous |

Unknown keys and non-integers are rejected. Missing fields use the default.
Changes apply to subsequent calls without restart.

## Ordering and capacity

- Generated and embedding requests have separate queues and limits.
- Queue class is separate from routing identity: `providerQueueBindingRole`
  maps every non-embedding request (including independent
  `conversation_reply`/`vision_understanding` bindings) to the shared
  `generic_llm` capacity bucket, while `providerBindingRole` keeps the real
  binding for diagnostics. Adding a route must not silently split shared
  capacity.
- Writer-style text paths may add a binding-scoped capacity class
  (`withProviderCapacity`); it reuses the local queue and Redis lease and then
  still acquires shared generated capacity.
- Priority (`providerPriority`): `reply`, `autonomy_reply`,
  `cognitive_assessment`, `takeover_judge`, `fact_only_reply` = 100;
  `native_cognition`, `daily_review`, `schedule_generation` = 90;
  `media_prompt`, `media_quality_acceptance` = 80; `reflection`, `wake_up` =
  70; `initialization` = 60; anything else 50. Interactive chat must outrank
  background lifecycle work.
- Equal priority is FIFO by enqueue sequence. A task that has waited at least
  two minutes is served before higher priorities (oldest first), locally and
  in Redis (aged score), so background work cannot starve forever.
- Scenario is diagnostic metadata, not a model binding.

## Lifecycle and timeouts

- A run moves `queued → running → completed|failed|cancelled|timeout`;
  `queued_at`, `started_at`, `completed_at`, scenario, priority, binding role,
  model and correlation ID stay on one row. `role` stores the semantic caller
  role and `binding_role` the selected binding.
- Waiting has one timeout covering Redis admission and the local queue. Wait
  expiry never calls the Provider, records `timeout/request_timeout` with no
  `started_at`, removes the pending job and releases any acquired Redis slot.
- The physical execution timeout starts only after both permits are acquired
  and covers stream reading through EOF/close. Caller deadlines and explicit
  cancellation bound both phases.
- Cancel while queued removes the task; cancel while running reaches the HTTP
  context and releases the slot.
- `Queue.Submit` can return on cancellation while the worker closure is still
  unwinding; the closure publishes its result only through a buffered channel,
  never a shared variable (run the regression with `-race`).
- Stale queued/running rows from a crashed process are marked failed with
  `provider_process_restarted`; the owning workflow may retry.

## ADK loops: one lease per physical call

- The outer ADK runner never holds a queue lease for the whole loop. Provider
  queue bypass is allowed only around the runner wrapper;
  `queuedToolCallingChatModel` is the re-entry point that acquires a fresh
  local/Redis lease per `Generate`/`Stream`.
- Each physical call gets its own request ID, attempt identity, correlation
  suffix (keeping the logical scenario/correlation), cancellation and
  `diagnostic_model_runs` row. A later call never overwrites the first call's
  identity or usage.
- No lease is held across Tool execution; cancellation between calls makes no
  new claim; Redis unavailability falls back per call.

```go
// Wrong: every ADK iteration runs under one permit.
runProviderQueued(p, ctx, "generic_llm", "conversation", 100, id, func(ctx context.Context) (any, error) {
	return nil, runner.Run(ctx, messages)
})
```

## Redis coordination

- Score: `(100-priority)*1_000_000_000_000 + global_sequence`; lower runs first.
- Claim atomically moves a job from pending to processing with a lease that is
  renewed while the local closure runs; release deletes only the same owner's
  member. Lua claim/release/requeue are atomic.
- Pending members carry a short lease and caller heartbeat; claim and
  reconciliation remove expired/orphan members (and requeue expired processing
  leases only if the job hash still exists), so one orphan cannot block later
  requests until the long hash TTL expires. Check `Expire(...).Err()`, not the
  command object.
- Job hashes hold references and metadata only — never secrets, closures or
  business results.
- Any Redis connection/script error falls back to the local queue and PG
  diagnostics; it never fails a synchronous Provider call. Redis does not
  replace `platform_workflow_intents`, Temporal or diagnostics persistence.

## Logical runs

Physical permits are per call; separately, `logical_agent_leases` serializes
conversation/native cognition, WakeUp, Reflection, Goal Evaluation and Goal
Planner for the same Fluctlight from snapshot/claim to final settlement.
Acquire is atomic in PostgreSQL; leases expire after 3 minutes and renew every
15 seconds; token mismatch or renew failure cancels the owner. A same-owner
nested Agent inherits the context token. Every application `withTransaction`
commit checks the unexpired token with a short `FOR SHARE` fence, so an expired
owner cannot modify a successor's state. Different Fluctlights stay concurrent.
A waiting Goal Evaluation has not claimed its request or consumed attempts.

## Error matrix

| Condition | Result |
| --- | --- |
| Unknown binding role | Reject configuration |
| Same priority | FIFO |
| Waited ≥ 2 min | Served ahead of newer higher-priority work |
| Queue wait expires | `timeout/request_timeout`, Provider not called, slot released |
| Context cancelled (queued or running) | `cancelled`, slot released, later requests unblocked |
| Redis unavailable | Local queue, no failure |
| Lease expired | Requeue if hash exists; else drop orphan member |
| Release by another owner | No-op |
| Process restart with stale rows | `failed/provider_process_restarted` |

## Tests

`provider_queue_test.go`, `provider_queue_timeout_test.go`,
`provider_redis_queue_test.go`, `ai/model/queue_test.go`,
`ai/model/redis_queue_test.go`, `logical_agent_run_test.go`. Cover
priority/FIFO/aging, both limits, wait vs execution deadlines, stream-read
expiry, cancellation with `-race`, Redis claim/renew/requeue/orphan cleanup and
fallback, two-generation ADK loops (two request IDs, no lease across tools),
and lifecycle/image-replacement diagnostics. Redis multi-process tests use a
disposable Redis. Core, browser boundary, browser-client and Web change
together when a model-run field changes.

## Related

- [Provider](fluctlight-provider-contract.md)
- [Diagnostics](fluctlight-diagnostics-contract.md)
- [Persistence](fluctlight-persistence-contract.md)
