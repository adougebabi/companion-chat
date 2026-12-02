---
paths:
    - apps/core-go
    - packages/core-client
    - packages/browser-client
    - infra
---

# Fluctlight Provider Queue Contract

## 1. Scope / Trigger

Every Core Provider HTTP request creates one durable diagnostic model-run row
before execution and enters the configured generated/embedding queue. The
queue has an in-process priority/FIFO executor plus an optional Redis
cross-process coordinator. The coordinator is an acceleration/lease layer;
domain workflows, PostgreSQL diagnostics, and Temporal still own retries,
idempotency, and side effects.

## 2. Signatures

- `ProviderClient.Structured*`, `Text`, `StreamText`, and `Embed` submit a
  `ProviderQueue` task and return the same normalized result/error as before.
- `runtime_settings["llm.queue"]` accepts
  `{generated_concurrency: integer, embedding_concurrency: integer,
  queue_wait_timeout_seconds: integer}`.
- `GET /api/diagnostics/model-runs` returns `bindingRole`, `scenario`,
  `priority`, `queuedAt`, `startedAt`, and `completedAt` in addition to the
  existing model-run fields.
- Redis keys, when configured: `fluctlight:llm:<binding>:pending`,
  `fluctlight:llm:<binding>:processing`, `fluctlight:llm:<binding>:sequence`,
  and short-lived `fluctlight:llm:job:<id>` hashes.

## 3. Contracts: binding and scenario boundary

2026-11-09 task update: the current MeroMero-first work replaces the old
assumption that every cognitive task must use one generic model. `model_roles`
remains the sole binding authority; supported keys are `agent:<agent_id>` and
`agent:<agent_id>:<variant>`. Resolution tries the variant, then Agent, then
the task's existing default. Conversation cognition, WakeUp and NPC response
currently inherit `conversation_reply` by default; other unverified internal
tasks retain their former generic default. Image-input and embedding bindings
remain independent. An explicitly configured but unusable override fails,
instead of silently falling through to another model. Scenario and generated
queue identity remain distinct from the selected model binding.

An in-process assignment frozen by a task is scoped to that Agent/variant;
nested Agents do not inherit it merely because they share a logical role.
The same task's assembly, retry and explicit correction reuse their snapshot.
Separate Writer, Moment and visual tasks keep their own selected sources;
Moment reuses a shared frozen Writer only when both resolved the same binding
source. Saved reply drafts retain a server-side credential-purpose reference,
never the secret itself. These boundaries do not yet establish durable model
snapshots for every background task. PostgreSQL routing/CAS and real Provider
acceptance remain required and were not verified in the current environment.
Explicit Writer Agent/variant overrides preserve the binding's physical request
timeout. Private, proactive and Moment replies retain their reply-operation
deadline; Diary and Studio retain their own workflow deadlines. Nullable
`temperature` and `top_p` belong to the same `model_roles` binding. A Writer
uses each explicit value and falls back per field to the existing reply setting
when it is null. Omitted fields in a binding update preserve stored values;
explicit null clears that field. This adds no prompt/output token limit. The
additive `0105_agent_model_sampling` migration and SQL/pgx read/write paths
remain unverified until exercised against disposable PostgreSQL.

- Browser settings expose `generic_llm`, `embedding`, the independent `conversation_reply` / `vision_understanding` bindings, and the supported Agent/variant overrides described above. Missing reply settings, and stored objects that omit mode, default to fact_only at read time. An explicit stored mode is kept; runtime_settings rows are not rewritten. Vision defaults to disabled.
- Domain call sites retain explicit scenarios (`reply`,
  `cognitive_assessment`, `native_cognition`, `media_prompt`, `reflection`,
  `wake_up`, `initialization`, `daily_review`, `schedule_generation`, and
  `embedding`). The scenario is diagnostic metadata, not a model binding.
- Existing role-named rows are migrated to `generic_llm` with deterministic
  precedence and remain readable as a compatibility fallback; embedding is
  never used as a generative fallback.
- `diagnostic_model_runs.role` stores the semantic caller role while
  `binding_role` stores the real selected binding; a shared binding must not
  erase the scenario's semantic role.

## 4. Validation & Error Matrix

| Condition | Result |
| --- | --- |
| Binding role is unknown | Reject configuration; existing role-shaped clients are normalized to generic_llm, independent reply/vision roles retain their dedicated identity. |
| Queue concurrency is missing | Use generated=1 and embedding=1. |
| Queue concurrency is non-integer or outside 1–8 | Reject settings; keep previous values. |
| Same-priority requests | FIFO by enqueue sequence. |
| Queue/HTTP context is cancelled | Mark cancelled, release the slot, and never block later requests. |
| `Queue.Submit` returns on cancellation before the worker closure exits | Caller returns a zero result/cancellation error; the closure publishes its eventual value only through a buffered result channel, never a shared return variable. |
| Process restarts with stale queued/running row | Mark failed with `provider_process_restarted`; owning workflow may retry. |

## 5. Contracts: ordering and lifecycle

- Generated requests and embedding requests have separate queues and limits.
  Defaults are generated=1 and embedding=1; each setting is clamped to 1–8.
- Queue waiting has one independent timeout covering Redis admission and the
  local queue together. `queue_wait_timeout_seconds` defaults to 1800, accepts
  integers 1–86400, and applies to subsequent calls without restart. Existing
  settings without the field retain the default. A physical execution timeout
  starts only after both permits are acquired; stop the wait timer at admission.
  Streaming execution includes reader consumption through EOF/close. Caller
  deadlines and explicit cancellation still bound both phases. Wait expiry
  never invokes the Provider and records `timeout/request_timeout` with no
  `started_at`; it removes the pending job and releases any acquired Redis slot.
- Queue class and routing identity are separate. `providerQueueBindingRole` maps all non-embedding physical requests, including independent reply/vision, to the existing generic_llm Redis capacity bucket. `providerBindingRole` retains dedicated model identity. A route addition cannot silently split shared capacity or claim a process-local fallback is a global ceiling.
- Generated priority is interactive `reply` and conversation
  `cognitive_assessment` (100), native/daily-review/plan (90), media prompt
  (80), reflection/wake-up (70), initialization (60). Interactive cognition
  must outrank background schedule generation so a private chat cannot be
  starved by lifecycle work. A priority heap uses enqueue sequence as the tie
  breaker, so equal priorities are FIFO.
- A run transitions `queued → running → completed|failed|cancelled|timeout`.
  `queued_at`, `started_at`, `completed_at`, scenario, priority, binding role,
  model, and correlation ID stay on one row. Owner Prompt/Response retain
  non-image text; image payloads are replaced before storage and export.
- Cancelling while queued removes the task; cancelling while running reaches
  the HTTP request context and releases the slot. A crashed process's stale
  queued/running rows are marked failed with `provider_process_restarted`.
- `Queue.Submit` may return as soon as its context is cancelled while a worker
  closure is still unwinding. `runProviderQueued` must transfer the closure's
  result through a buffered channel before returning to the caller; sharing a
  mutable return variable creates a data race during explicit turn cancellation.
- Redis claim moves a short-lived job from pending to processing atomically,
  renews its lease while the local provider closure runs, and removes it only
  when the same owner releases it. Redis errors fall back to the local queue.
- Pending jobs also carry a short lease and caller heartbeat. Claim and
  reconciliation remove legacy or expired pending members (including hashes
  left by a crashed process) so one orphan cannot block every later request
  until the long job-hash TTL expires. A successful Redis `Expire` command must
  be checked through its `.Err()` result; a command object is not an error.

## 6. Good / Base / Bad Cases

- Good: a reply or interactive cognition (priority 100) starts ahead of an
  older schedule-generation job (90) or reflection (70), while two embedding
  jobs use their own single slot.
- Base: a legacy `action_realization` row is copied to `generic_llm`; the
  diagnostic still says `scenario=reply` and the actual model ID.
- Bad: an embedding row is used as the generative fallback, or a queued row is
  inserted only after the provider has returned.

## 7. Tests Required

`runtime_settings["llm.queue"]` stores:

```json
{"generated_concurrency": 1, "embedding_concurrency": 1, "queue_wait_timeout_seconds": 1800}
```

Unknown keys and non-integers are rejected. Concurrency must be within 1–8;
queue wait seconds must be within 1–86400. Missing values use the corresponding
default. Changes apply to subsequent requests without a process restart.
`provider_queue_timeout_test.go` covers local/Redis waits longer than execution
timeouts, fresh execution deadlines, stream-read expiry, caller deadlines,
persisted wait-timeout settings, timeout diagnostics and subsequent slot reuse.

- Unit tests cover priority/FIFO, both queue limits, cancellation, timeout and
  slot release. Run the running-Provider explicit-turn cancellation regression
  with `go test -race` to detect late result writes.
- Provider/diagnostic tests cover scenario persistence, lifecycle updates,
  generic-role compatibility, original non-image text and image replacement.
- Redis coordinator tests cover score ordering, atomic claim/release, lease
  renewal/requeue, orphan-job cleanup, cancellation, and unavailable-Redis
  fallback. Integration tests use a disposable Redis when local listeners are
  permitted.
- Core, browser boundary, browser-client, and Web contracts must be updated together when a
  model-run field changes.

## Wrong vs Correct

### Wrong

```go
modelRoles.require("action_realization")
```

This makes every business scenario a separate user-facing binding and cannot
explain which scene triggered a shared model.

### Correct

```go
assignment := modelRoles.require("generic_llm")
diagnostic.scenario = "reply"
```

The binding is stable while the diagnostic preserves the actual trigger.

## Scenario: Redis-backed cross-process coordination

### 1. Scope / Trigger

- Trigger: API and Worker processes must share generated-model priority and
  concurrency without moving provider closures or domain facts into Redis.

### 2. Signatures

- `ProviderClient.SetRedisClient(client, processID)` enables optional
  coordination.
- `ProviderClient.ReconcileRedisQueue(ctx, role)` requeues expired leases and
  deletes orphaned job references.
- `acquireProviderRedisSlot(ctx, role, priority, limit, diagnosticID)` returns
  an owner-checked release function, an enabled flag, and a bounded error.

### 3. Contracts

- Lower Redis scores run first: `(100-priority)*1_000_000_000_000 + global_sequence`.
- Pending members are short-lived job IDs; job hashes contain references and
  metadata only, never provider secrets or business result payloads.
- Lua claim/release/requeue operations are atomic. A processing lease is
  renewed periodically and the hash has a TTL; a crashed process cannot leave
  an immortal slot.
- Redis connection/command failure does not fail a synchronous provider call;
  it falls back to the existing local queue and PG lifecycle diagnostics.
- Redis does not replace `platform_workflow_intents`, Temporal queues, or
  diagnostic persistence.

### 4. Validation & Error Matrix

| Condition | Result |
| --- | --- |
| Redis unavailable or script unsupported | Use local queue; do not block the provider call on Redis. |
| Equal priority | Global sequence preserves FIFO. |
| Lease expires | Requeue only when the job hash still exists; orphan members are removed. |
| Owner mismatch on release | No other owner's processing slot is deleted. |
| Context cancelled while pending | Remove pending/processing member and mark the model run cancelled. |

### 5. Good / Base / Bad Cases

- Good: two Worker processes claim disjoint slots, and a reply priority 100
  starts before an older reflection priority 70.
- Base: Redis restarts; the next claim/reconciliation cleans stale members and
  PG stale-run recovery remains authoritative.
- Bad: use `ZPOPMIN` without a processing lease, store a non-recoverable closure
  in Redis, or fail all synchronous requests because Redis is briefly down.

### 6. Tests Required

- Assert score priority/FIFO, separate embedding keys, owner-checked release,
  lease renewal, expired requeue, orphan cleanup, cancellation and fallback.
- Run a disposable multi-client Redis test where available; otherwise retain
  deterministic unit coverage and record the environment limitation.

### 7. Wrong vs Correct

#### Wrong

```go
id := redis.ZPopMin(ctx, pendingKey).Val()
callProvider(loadClosure(id)) // crash here permanently loses the task
```

#### Correct

```go
claimWithLease(ctx, pendingKey, processingKey, jobID)
defer releaseOwnedLease(ctx, processingKey, jobID, owner)
callLocalProviderClosure()
```

## Scenario: Physical Provider Attempts Inside an ADK Loop

### 1. Scope / Trigger

- Trigger: one logical structured task performs more than one bounded ADK
  model generation.

### 2. Contracts

- The outer ADK runner does not hold one queue lease for the whole loop. Each
  physical `Generate`/`Stream` call acquires and releases the normal generated
  queue independently.
- Each physical call receives a fresh Provider attempt identity, request ID
  and correlation suffix while retaining the logical scenario/correlation.
  Cancellation, timeout and Redis lifecycle markers reach the current call and
  release its queue slot.
- Each physical call creates its own `diagnostic_model_runs` lifecycle row
  when PostgreSQL diagnostics are available. A later model generation must not
  overwrite the first attempt's identity or usage.
- Provider queue bypass is permitted only around the ADK runner's outer
  wrapper; the `queuedToolCallingChatModel` is the re-entry point that restores
  the ordinary queue and diagnostics boundary.

### 3. Tests Required

- Assert a two-generation WakeUp/Conversation loop produces two request IDs,
  independent queue lifecycles and no lease held across tool execution.
- Assert cancellation/failure of one physical call releases the slot and does
  not become a successful no-op or block a later request.

## Scenario: Per-call queue leases inside an ADK loop

### 1. Scope / Trigger

- Trigger: one direct conversation uses ADK to perform more than one ChatModel
  generation after a tool call.

### 2. Signatures

```go
runProviderQueued(ctx, role, scenario, priority, diagnosticID, func(ctx) (T, error))
queuedToolCallingChatModel.Generate(ctx, messages, opts...) (*schema.Message, error)
```

### 3. Contracts

- The outer conversation orchestration must not hold a generated-model queue
  lease across the entire Agent loop.
- Each ADK `Generate`/`Stream` call enters `runProviderQueued` independently;
  the next model call waits for a fresh local/Redis lease.
- The request keeps one correlation/turn identity, but each underlying call
  remains cancellation-, timeout- and lifecycle-diagnosable.

### 4. Validation & Error Matrix

| Condition | Result |
| --- | --- |
| ADK makes two model generations | Two queue acquire/release cycles; no long-lived lease |
| Tool callback is slow | The current model-call lease is released only after that call; no second model call is admitted on the same lease |
| Redis unavailable | Each call falls back to the local queue independently |
| Context cancelled between calls | No new queue claim; the Agent returns a cancellation error |

### 5. Good/Base/Bad Cases

- Good: model A → query tool → model B produces two bounded model-run states
  and two queue leases.
- Base: a tool-only turn makes one model claim and settles without a second
  claim.
- Bad: wrap `Runner.Run` in one `runProviderQueued` callback and let all ADK
  generations execute under that single permit.

### 6. Tests Required

- Fake ChatModel test counts queue claims/releases for a tool loop and asserts
  cancellation before the second claim.
- Redis coordinator test asserts each ADK call has an owner-checked lease and
  no orphan processing member remains after a model failure.

### 7. Wrong vs Correct

#### Wrong

```go
runProviderQueued(ctx, "generic_llm", "conversation", 100, id, func(ctx context.Context) error {
	return runner.Run(ctx, messages) // includes all model/tool/model iterations
})
```

#### Correct

```go
// Runner has no queue lease; the Eino ChatModel adapter claims one per call.
queuedModel := &queuedToolCallingChatModel{inner: chatModel, provider: provider}
runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent})
```

## Scenario: Physical Provider Attempts Inside an ADK Loop

### 1. Scope / Trigger

- Trigger: one logical structured task performs more than one bounded ADK
  model generation.

### 2. Contracts

- The outer ADK runner does not hold one queue lease for the whole loop. Each
  physical `Generate`/`Stream` call acquires and releases the normal generated
  queue independently.
- Each physical call receives a fresh Provider attempt identity, request ID
  and correlation suffix while retaining the logical scenario/correlation.
  Cancellation, timeout and Redis lifecycle markers reach the current call and
  release its queue slot.
- Each physical call creates its own `diagnostic_model_runs` lifecycle row
  when PostgreSQL diagnostics are available. A later model generation must not
  overwrite the first attempt's identity or usage.
- Provider queue bypass is permitted only around the ADK runner's outer
  wrapper; the `queuedToolCallingChatModel` is the re-entry point that restores
  the ordinary queue and diagnostics boundary.

### 3. Tests Required

- Assert a two-generation WakeUp/Conversation loop produces two request IDs,
  independent queue lifecycles and no lease held across tool execution.
- Assert cancellation/failure of one physical call releases the slot and does
  not become a successful no-op or block a later request.

## Scenario: Logical runs coordinate mutable Fluctlight facts (0057)

Physical Provider permits remain per-call. Independently, logical_agent_leases
serializes conversation/native cognition, WakeUp, Reflection, Goal Evaluation and
Goal Planner for the same Fluctlight from before snapshot/claim to final settlement.
TryAcquire is atomic in PostgreSQL, leases expire after 3 minutes, renew every 15
seconds, and token mismatch/renew failure cancels the owner. No transaction or
physical model permit spans Tool execution. A same-owner nested Agent inherits the
context token rather than reacquiring. Every application-owned withTransaction
commit checks the unexpired token with a short FOR SHARE fence; expired takeover
and old release cannot modify a successor's ownership. Different Fluctlights retain
concurrency. Existing facts/source/CAS and user lifecycle preemption still apply.

Waiting Goal Evaluation has not claimed its request or consumed attempts. Schema
0057_logical_agent_leases is additive from 0056_kev_decisions; both Core and Worker
must be upgraded together. TestLogicalAgentRun* covers multi-round snapshot ordering,
nesting, cancellation and stale fencing; TestPostgresLogicalAgentRunCoordinatesIndependentApps
is opt-in actual database acceptance. A per-call queue alone does not prevent one
logical run's writes from invalidating another run's snapshot.
