---
paths:
    - apps/core-go/internal/httpapi/server.go
    - apps/core-go/internal/httpapi/helpers.go
    - apps/core-go/internal/httpapi/domain.go
    - apps/core-go/internal/httpapi/conversation_commands.go
    - apps/core-go/internal/core/durable_turn.go
    - apps/core-go/internal/core/relationship_edit.go
    - apps/core-go/internal/core/workflow_controls.go
    - apps/core-go/cmd/api
    - packages/core-client
---

# Fluctlight API Contract

Core-side HTTP and application contract. Browser transport (validation, NDJSON
translation, disconnect vs cancel, cookies/CSRF) lives in
[Browser boundary](browser-boundary-contract.md); this spec covers what Core
does behind it.

## Layering

- HTTP handlers call App methods only; they never receive a raw transaction or
  repository. Domain code imports no HTTP request/response types.
- `/internal/*` handlers require the service key and, for Human operations, a
  resolved session ([Auth](fluctlight-auth-contract.md)).
- Request bodies decode as exactly one JSON object from a bounded reader with no
  trailing value (`helpers.go`); empty bodies are allowed only for bodyless
  commands (pause/resume/cancel).
- `packages/core-client/openapi.json` and its generated client are committed with
  the handler change; hand-written duplicate DTOs are not allowed.
- The API process never polls Temporal task queues, never runs Worker
  activities and never polls Redis.
- `/health/live` probes nothing. `/health/ready` pings PostgreSQL and
  requires the migration ledger to equal `migrations.Head` (browser shape
  `{status:"unavailable"}` 503; internal `core_go_not_ready` with
  `details.reason` for a schema mismatch). It never migrates. An optional
  Provider outage never fails readiness.
- CAS conflicts (`expected_revision`, `expectedVersions`, ...) return an
  explicit 409 and mutate nothing.

## Durable private-chat turn

```text
App.AcceptTurn(ctx, actorID, conversationID, payload) -> TurnResult{UserMessage, TurnID, InboxID}
App.StreamDurableTurn(ctx, w, actorID, conversationID, payload)   NDJSON observer
App.CancelTurn(ctx, actorID, conversationID, turnID)
History user message: turnId, idempotencyKey, turnStatus (pending|running|completed|failed|cancelled),
                      turnErrorCode?, turnRetryable?   (failed/cancelled only)
```

- Acceptance writes the user `conversation_messages` row, the
  `cognition_inbox` fact and the `cognition.processing` workflow intent in one
  short transaction. Only the Worker claims the fact and calls the model. The
  observer emits committed user/assistant frames and the terminal state; its
  context never reaches the Worker.
- The inbox payload keeps `actor_id` (speaker) and `authorization_actor_id`
  (Owner). Worker replay uses the Actor path when they differ; rows without
  `authorization_actor_id` recover the Owner from the Fluctlight. A Fluctlight
  sender is never authorized as Owner.
- A retry reuses the original `turn_id`, `idempotency_key` and user message and
  binds to that fact only — it never consumes another pending fact. It reopens
  the failed inbox after the previous workflow is terminal, clears the
  cancellation marker and gives the intent a new workflow ID. Publication
  correlation stays `turn:<turnId>`.
- `CancelTurn` (participant only, else not found) marks the inbox
  `failed/user_cancelled`, moves the workflow intent to `cancelled` or
  `cancel_requested` (claimed/running), requests Provider cancellation, cancels
  the Temporal workflow and fences late reply publication. Cancel after
  `processed`/`failed` is a no-op; a completed reply is never marked cancelled.
  While `cancel_requested`, history shows `turnRetryable=false` and retry
  conflicts.
- A committed assistant reply wins over a later projection failure; only a
  failed/cancelled turn without a committed reply offers retry.

### Sender time

- `senderTimezone` (IANA), `senderUtcOffsetMinutes` ([-840, 840]) and
  `senderSentAt` (RFC3339) are all present or all absent. The browser captures
  them once; retries replay the same values. Core checks that the offset
  matches the zone at that instant; a replay with a changed snapshot is
  `ErrConflict` and the first message stays.
- Assistant and media-reference messages freeze the Fluctlight's effective
  identity timezone/offset at publication, never the user's.
- Old rows keep the three columns NULL and expose that absence. UTC
  `created_at` stays the sort key. Browser display rules:
  [State management (web)](../frontend/state-management.md).

## Workflow controls

- `/internal/workflow-controls/{id}` (status, history, pause, resume, cancel,
  restart, reset, command retry) and `/internal/diagnostics/workflows/{id}/*`
  normalize IDs to the `go:` namespace, so raw and `go:` IDs address one
  execution and one audit row. Unknown IDs return not found without a Temporal
  call.
- Commands carry `source_run_id`, `expected_revision`, `idempotency_key`,
  `reason`; `history_point` is accepted only for reset and must be a
  `WorkflowTaskCompleted` event (`workflow/runtime.go`).

## Relationships

```text
GET  /api/fluctlights/{id}/detail
PUT  /api/fluctlights/{id}/relationships/{targetActorId}
POST /api/fluctlights/{id}/relationships/rollback
relationship.lookup({target_actor_id})   read-only Tool
```

- Humans and Fluctlights are both Actors. `created_by_actor_id` and the Owner
  account are authorization metadata and never create a social relationship.
- Detail rows include target actor ID/type, `is_current_user` (computed from
  the session Actor, never from browser input), role, metrics, trend, summary,
  provenance and revision.
- Edits require `expectedRevision`, evidence refs and a reason; the target
  Actor is path identity and immutable. A successful edit appends
  `relationship_revisions` and a `relationship_governance` row (`edit`).
  Provenance distinguishes initialization, reflection and manual.
- Model context gets a relationship snapshot for self and the current speaker;
  conversation cognition reads it but does not mutate long-lived relationship
  or agency rows. Reflection may create/update relationship-scoped goals.

| Condition | Result |
| --- | --- |
| Missing/negative `expectedRevision`, bad role/trend, metric outside 0..1 | 422, no revision |
| Missing evidence refs or reason | Rejected, no mutation |
| Stale revision | 409 |
| Lookup of a non-participant Actor | Rejected; no data |

## Actor groups

`GET/POST /internal/actor-groups` return group objects with `id`, `name`,
`owner_actor_id`, `created_at` and the authoritative member field
`actor_ids: string[]` (always an array). Browser-side normalization belongs to
[State management (web)](../frontend/state-management.md).

## Tests

Isolated PostgreSQL tests (`internal/core/durable_turn_test.go`,
`relationship_edit_test.go`) cover disconnect-leaves-pending, single Worker
reply, cancel/retry, sender authorization and fenced late publication;
`internal/httpapi/server_test.go` covers strict JSON, service key and
not-found/conflict paths.

## Related

- [Browser boundary](browser-boundary-contract.md), [Auth](fluctlight-auth-contract.md)
- [Workflow](fluctlight-workflow-contract.md), [Persistence](fluctlight-persistence-contract.md)
