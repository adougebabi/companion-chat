---
paths:
    - apps/core-go/internal/migrations
    - apps/core-go/cmd/migrate
    - apps/core-go/internal/core/lifecycle_preemption.go
    - apps/core-go/internal/core/tool_execution_ledger.go
    - apps/core-go/internal/core/repository.go
---

# Fluctlight Persistence Contract

Single home for transaction, outbox, idempotency and migration invariants.
Other specs link here instead of restating them.

## Storage model

- One PostgreSQL database, all application tables in `public`, accessed only by
  Go Core through pgx/v5. `apps/core-go` is the only writer; transaction handles
  and rows never leave Core (no rows in HTTP DTOs).
- Each domain area owns its tables, constraints and row mapping. Runtime DML
  for an authority goes through its owning code path (for example Active Memory
  only through `applyActiveMemoryCommandTx`, summaries only through
  `conversation_summary.go` settlement).

## Transactions

- One transaction has one commit owner (`withTransaction` or an explicit
  `Begin` + `defer Rollback`). Helpers that receive a `pgx.Tx` never commit or
  roll it back. A transaction is never shared across concurrent Tool
  executions.
- A composite business command (several areas, one invariant) writes domain
  state, idempotency/receipt rows and outbox/workflow-intent rows in **one
  short transaction**: all or nothing becomes visible.
- **No external I/O inside a transaction**: no LLM/Provider, Redis, Temporal,
  object storage, ComfyUI or HTTP calls while a business transaction or row
  lock is open. Work that needs them is committed as an intent and executed
  later by the Worker with a stable ID.
- No distributed transaction between PostgreSQL and Redis/S3/Provider.
- Long cognitive work runs in short phases: claim / capture revisions →
  external model call → CAS apply → external realization → result commit.
  A stale expected revision applies nothing; the caller re-assesses or ends.
- Diagnostics are best-effort and are never written inside a business
  transaction ([Diagnostics](fluctlight-diagnostics-contract.md)).

### Lock order

Per-Fluctlight lifecycle advisory lock
(`pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || id))`, taken first
by `lockLifeContextTx`) → Life context → operation/row locks. Mutating Tool
receipts, cognition enqueue (user and native), background final settlement and
startup WakeUp release follow this order. WakeUp release under that lock
refuses to enqueue while the same Fluctlight has pending/running cognition.

## Outbox, inbox, idempotency

- Outbox rows (`platform_outbox_events`) are inserted in the business
  transaction; publication is at-least-once
  ([Event](fluctlight-event-contract.md)). Consumers apply effects once per
  `(group, event_id)` through the inbox.
- Workflow intents (`platform_workflow_intents`) are committed with the
  business change and executed by the Worker
  ([Workflow](fluctlight-workflow-contract.md)).
- Replays return the stored result. Reusing an idempotency key with a different
  payload is a conflict, never a second effect.
- Tool mutations (`App.ExecuteTool`, tables `tool_executions`, `agent_runs`,
  `tool_policy_reservations`): identity is
  `(fluctlight_id, capability_name, operation_id)` bound to canonical arguments,
  actor/subject, target, evidence and working profile. Effect, receipt and
  outbox share one transaction. Repeated identical operation → committed
  receipt; changed payload → conflict. Queries are always fresh. `accepted`
  (async) keeps a real task identity and is distinct from completed output.
- A later model failure never erases committed Tool effects and never restarts
  the whole run; recovery loads committed receipts and durable task state.
  Native model/ToolCall IDs are diagnostic facts and are never fabricated for
  direct operations. Cancellation terminal recording uses a bounded context
  independent of the cancelled one.
- Context generation (`context_generation_bump` triggers) tracks semantic
  authorities (memories, source links, facts, summaries, Working Persona when
  its semantic tuple changes). Derived caches such as `memory_embeddings` never
  bump it; an identical Working Persona recompilation writes nothing.

## Migrations

- `cmd/migrate` → `migrations.New(pool).Apply(ctx)` is the only schema entry.
  It runs in one transaction under the `fluctlight-go-migrations` advisory lock,
  applies idempotent installers and advances the single ledger row
  (`public.alembic_version`) in that same transaction. A failure rolls back
  schema and ledger together.
- API and Worker never auto-migrate. The migration must be applied explicitly
  before a new Core/Worker version starts. At startup both call the read-only
  `migrations.VerifyHead` (via `PostgresRepository.VerifySchemaHead`) and
  refuse to start unless the ledger holds exactly one canonical row equal to
  `migrations.Head`; the error names the reason (`schema_not_migrated`,
  `schema_multiple_heads`, `schema_head_not_canonical`,
  `schema_head_mismatch`) and the database/expected heads. `/health/ready`
  repeats the check, so a later ledger change fails readiness.
- Exactly one canonical ledger head. Multiple heads, surrounding whitespace or
  an unknown head abort; nothing is guessed and no parallel path is created.
- Released migration identifiers and SQL are immutable. Corrections are new
  installers that run after historical ones on every `Apply`, so a head rerun
  ends in the corrected state.
- Migrations never rewrite, renumber, merge or delete business history, and
  never fabricate Memory from chat. Preflight failures (for example duplicate
  conversation/inbox sequences) abort instead of repairing heuristically.
  Clean-start cutovers that find existing business authority refuse and require
  an explicit rebuild.
- Persisted values that encode a policy keep that meaning: closed enums,
  non-empty evidence, bounded numeric ranges and FKs are enforced in PostgreSQL
  as well as in code; a `CHECK` that passes on NULL is not validation.

## Error matrix

| Condition | Result |
| --- | --- |
| Outbox/receipt insert fails | Whole transaction rolls back. |
| Crash after commit, before publish/execute | Publisher/Worker resumes the committed intent. |
| Provider succeeded, result commit crashed | Retry with the same idempotency key; recover the stored result. |
| External call attempted inside a transaction | Review/test failure; move behind a committed intent. |
| Stale CAS | No change; explicit conflict. |
| Ledger has 0 valid / >1 / non-canonical head | Migration aborts. |
| API/Worker start with ledger missing / ≠ `migrations.Head` | Process refuses to start; nothing is migrated. |
| Ledger ≠ `migrations.Head` while running | `/health/ready` 503; reason logged. |

## Tests

Migration tests live in `internal/migrations/*_test.go` and run against an
isolated disposable PostgreSQL (empty → head, previous head → head, head rerun,
rollback on failure). Mutation tests create and drop their own database; they
never write to a shared one. A skipped DB test is not evidence.

## Related

- [Event](fluctlight-event-contract.md), [Workflow](fluctlight-workflow-contract.md)
- [Diagnostics](fluctlight-diagnostics-contract.md), [Memory](fluctlight-memory-contract.md)
- [Quality guidelines](quality-guidelines.md)
