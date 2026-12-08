---
paths:
    - apps/core-go/internal/core/diagnostic_debug_access.go
    - apps/core-go/internal/core/diagnostic_debug_access_integration_test.go
    - apps/core-go/internal/core/diagnostic_error_privacy_integration_test.go
    - apps/core-go/internal/core/diagnostic_error_privacy_test.go
    - apps/core-go/internal/core/diagnostic_export.go
    - apps/core-go/internal/core/diagnostic_export_privacy.go
    - apps/core-go/internal/core/diagnostic_export_privacy_integration_test.go
    - apps/core-go/internal/core/diagnostic_export_privacy_test.go
    - apps/core-go/internal/core/diagnostic_media_recovery.go
    - apps/core-go/internal/core/diagnostic_model_runs_filter.go
    - apps/core-go/internal/core/diagnostic_page.go
    - apps/core-go/internal/core/diagnostic_page_test.go
    - apps/core-go/internal/core/diagnostic_parent_test.go
    - apps/core-go/internal/core/diagnostic_records.go
    - apps/core-go/internal/core/diagnostic_retention_integration_test.go
    - apps/core-go/internal/core/diagnostics.go
    - apps/core-go/internal/core/diagnostics_test.go
    - apps/core-go/internal/core/agent_run_diagnostics.go
    - apps/core-go/internal/core/lifecycle_diagnostics.go
    - apps/core-go/internal/core/physical_request_diagnostics.go
    - apps/core-go/internal/core/provider_diagnostic_privacy.go
    - apps/core-go/internal/core/eino_stream_observation.go
    - apps/core-go/internal/core/eino_provider_http_error.go
    - apps/core-go/internal/core/context_reference_capacity.go
    - apps/core-go/internal/httpapi/browser/diagnostic_export.go
---

# Fluctlight Diagnostics Contract

Built-in, Owner-only debugging data in PostgreSQL. No external telemetry stack
(OpenTelemetry, Prometheus, Loki, ...) is required. Diagnostics are operational
data and are separate from domain audit, revisions and evidence.

## Storage

- Tables: `diagnostic_events`, `diagnostic_model_runs` (role, endpoint/model,
  correlation, prompt, response, status, error_code, optional `fluctlight_id`,
  `metrics` object, estimated/actual tokens, latency), `diagnostic_turns`,
  `diagnostic_workflow_links`; plus `provider_provenance`.
- Domain audit tables are **not** diagnostics: `agent_runs`, WakeUp records,
  relationship/foundation revisions and governance rows are never cleared or
  pruned by diagnostics operations. `world-event-generations` is a read-only
  business audit view, not a clearable dataset.

## Write rules (single home for "best-effort")

- Diagnostic writes are best-effort and **never part of a business
  transaction**. They run in a detached bounded context
  (`boundedDiagnosticWriteContext`: `WithoutCancel` + 2 s), so a cancelled
  caller can still record its terminal state.
- A sink failure never changes the business result. It increments a bounded
  health signal and emits a rate-limited structured operational warning with
  component, stage, correlation, error type and a bounded, credential-redacted
  `safe_cause`. It never recurses into the same sink and is never silently
  dropped.
- A diagnostic write cannot authorize a Capability, settle an effect or
  publish an intermediate message.
- Correlation fields: source, level/code, Fluctlight/Actor/Conversation/turn/
  workflow/event/outbox/inbox/media IDs, correlation/causation IDs, timestamps,
  outcome.

## Content and privacy

- Prompt, Response, Tool arguments, available reasoning and error text are
  kept as their original non-image text.
- `redactDiagnostic` replaces secret-named fields (API keys, Authorization,
  passwords, tokens, cookies) with `[REDACTED_SECRET]` and image data URLs /
  binary image payloads with `[REDACTED_IMAGE_DATA]`, before persistence.
  Exact echoes of the call's known credential are scrubbed from prompts,
  responses and events, on success as well as failure. Scrubbing works on a
  copy and never changes the Provider result used for domain parsing.
- Failed/rejected Tool outputs are redacted in a copied projection; the
  canonical Tool receipt is untouched.
- Prompt diagnostic arrays are capped at 64 entries (source refs keep their
  values). `metrics.prompt_budget` carries measurements only (estimated input,
  per-section counts for system/runtime/recent/current_input/tools/
  response_schema); nothing in it is an active limit. Provider usage is
  normalized to `prompt_tokens`/`completion_tokens`/`total_tokens` (unknown
  usage fields dropped); estimator delta = actual prompt − estimated input.
  No app-level token cap exists — see
  [Prompt composition](prompt-composition-contract.md).
- Context selection traces (Working/Active/Long-term/Summary) stay Core-only.

## Access

- Every read, export and clear is Owner-authorized before any content is read.
- Raw bodies (model runs, record detail, System One decisions, lifecycle
  pages) additionally require the operator switch
  `FLUCTLIGHT_DIAGNOSTIC_DEBUG_READ` (`requireDiagnosticDebugRead`; else 403
  `diagnostic_debug_read_disabled`). Full-text filters `q` / `qAny` need the
  same switch, also on exports and clear receipts, because counts reveal text.
- `qAny` is a bounded JSON string array of literal OR terms; it is part of the
  cursor/filter identity. `q` keeps literal semantics.
- Export (`GET /api/diagnostic-export`, streamed) is a narrow metadata
  projection: an allowlist of identity/status fields, identities replaced by
  per-export HMAC aliases (`anon_…`), never recursive copies of unknown
  fields or raw text.
- The ordinary ModelRuns projection is small; prompt metrics, raw scope,
  tokens and latency are not exposed through product APIs.
- `GET /api/diagnostic-records/{kind}/{recordRef}` reads one stored record,
  e.g. a complete WakeUp joined to its owning Fluctlight. Ordinary instance
  reads exclude heavy fields (such as `result.capability_invocations`) at the
  SQL projection and link to the record by `diagnostic_kind` +
  `diagnostic_ref`.

## Retention

The Worker calls `PruneDiagnostics(30 days, 10000 rows)` per table for
`diagnostic_events`, `diagnostic_model_runs`, `diagnostic_turns`,
`diagnostic_workflow_links`. `DELETE /internal/diagnostics` clears those tables
and returns `{cleared:n}`. The `diagnostic_retention` table is not a runtime
override.

## Model runs

- Every physical Provider request (each Eino Generate/Stream inside an ADK run,
  each System One HTTP batch) gets its own queued → running → terminal
  `diagnostic_model_runs` row with its own attempt/request identity and
  `model_call_id`, sharing the parent correlation. Calls that did not happen
  (System One disabled/not called) are never fabricated as requests. The outer
  Agent completion writes no second summary row.
- The first terminal state wins. A later different terminal callback is an
  idempotent no-op; a missing row or terminal → running regression emits a
  bounded `state_not_written` warning.
- `error_code` holds bounded tokens (`request_timeout`, `request_cancelled`,
  `provider_request_failed`, `provider_gateway_timeout`,
  `reply_gateway_timeout`, ...), never URLs, bodies or `err.Error()`. A
  received HTTP gateway status (504/524) wins over a body cancellation.
- Provider HTTP errors (status ≥ 400) are captured in the transport round
  tripper before SDK conversion: real status plus a sanitized excerpt
  (≤ 4096 bytes, truncation flagged, credentials and image data redacted). No
  request body/header capture, no retry, no inferred cause; 2xx/3xx pass
  through unchanged.
- Stream observation keeps at most 2 MiB per call (`diagnostic_output_truncated`
  on overflow), merges terminal `finish_reason`/usage with earlier content and
  never alters native chunks. Missing finish reason or usage details stay
  unknown — never inferred zero, `stop` or `length`.
- `adk.model.effective_request` records an allowlist of the physical request
  config (model, sampling, max-token fields, thinking/stream flags, string
  tool_choice, response-format type, tool count/schema digest) observed inside
  the existing payload modifier; never messages, schema text, headers,
  credentials or reasoning. Do not add a competing payload modifier — the
  setter replaces rather than composes.
- Stored `metrics.parent_run_id` is exposed as optional `parent_run_id`; legacy
  rows stay empty, never filled from the current correlation. Correlation
  filters also match `parent_run_id`.

## Logical Agent runs

- `agent_runs` (logical authority) and `diagnostic_model_runs` (physical
  calls) are read side by side via
  `GET /api/diagnostics/agent-runs?limit=&correlationId=` (correlation ≤ 128
  chars, else `diagnostics_filter_invalid`). Fields: fluctlight/agent/run IDs,
  correlation, `association_status`, status, start/finish, and for failures
  `failure_stage`, `failure_code`, optional bounded `safe_cause`. No raw
  `error_detail`, digests, result JSON or Tool arguments.
- Rows without correlation report `association_status=unknown`; never join by
  timestamp. Failures before formal admission show the bounded
  `agent.run.termination` event as `source=termination_event`; only a matching
  failed formal row (DB-wide) suppresses that duplicate.
- Typed errors carry stage/code; unknown failures stay `stage=agent`,
  `code=agent_run_failed`. Never parse `err.Error()` into a stage. Post-run
  failures keep their business boundary (`agent_output_publication_failed` /
  `output_publication`, `agent_cognition_settlement_failed` / `settlement`)
  with the inner safe cause; current-facts conflicts add expected/actual
  revision and `authority_boundary`. A non-retryable `invalid_arguments` Tool
  result is a business rejection returned to the model, not an Agent failure.
- A physical row keeps its own status even when the logical Agent failed later.

### ADK events and rounds

- Events: `adk.model.input`, `adk.model.output`, `adk.tool.requested|rejected|
  dispatched|result`, `adk.run.termination`, all sharing the parent
  correlation and a bounded `run_id`. Tool events keep call ID, capability,
  surface, status, error code, original non-image arguments and their digest.
  An unsuccessful result (failed/rejected/cancelled/timeout, or handled with a
  `warning_code`) also keeps the bounded Core feedback it returned to the model
  as `detail` (`boundedOperationalCause`), never model text.
- A failed `adk.run.termination` carries `failed_tool_results`: the last ≤ 8
  unsuccessful Tool results of the run's trace, each with capability, call ID,
  status, `code` (error or warning code), 1-based `attempt` within that
  capability, optional `detail` and the emitting `model_call_id` /
  `model_sequence`. No arguments, prompts or responses.
- `OwnerTask` adds `failure_diagnosis` for a failed/dead-letter task: the
  latest failed `adk.run.termination` of the task correlation (or of a model
  run whose `parent_run_id` is that correlation), projected to stage, reason,
  iterations, Tool counts, `failed_tool_results`, role, model call ID, finish
  reason and `at`. Absent when no such event exists.
- A Tool event's `model_call_id` comes from the trace recorded at the physical
  Generate/Stream boundary, never from "the latest model row".
- "Model received the Tool result" is true only when the next actual
  `adk.model.input` contains the matched assistant/tool pair; direct return
  is `n/a`.
- The Core reader derives `sequence`, `round_count` and stage
  (`tool_request | final_response | failed | cancelled | timeout | pending |
  unknown`): output with ToolCall IDs is a `tool_request`; only completed
  output with zero ToolCalls is `final_response`. Old rows without markers stay
  `unknown`. Tool summaries are capped at 32. The browser only groups and
  sorts; diagnostics timestamps use the viewer's zone and name it. Tool
  summaries carry `warning_code` and `detail` when recorded.
- Public chat NDJSON never shows physical intermediate responses.

## Turns, lifecycle and other projections

- `diagnostic_turns` is inserted in the same transaction as the turn fact
  (inbox ID = trace ID). Its status is read from the same inbox as chat
  (claimed/waiting_reply → running, processed → completed, only real
  `user_cancelled` → cancelled). Model-run metadata cleanup never settles a live
  durable intent by age; Temporal reconciliation owns terminal status.
- The Lifecycle timeline reads transition events plus PostgreSQL workflow-intent
  snapshots and filters by Fluctlight, correlation, intent, workflow, run,
  surface and status even when Temporal is down. An active WakeUp past due +
  grace without progress emits one deduplicated `overdue` transition.
- Events, model runs and workflow status load independently: a Temporal failure
  shows a workflow-only warning and never hides loaded rows or masquerades as
  an authorization error. The UI must actually invoke its loader; an empty
  local store is not evidence of an empty database.
- Initialization analysis responses carry both the diagnostic correlation and
  the initialization `analysis_id`; foundation validation failures expose
  bounded `details.validation_error` and a safe error type, which clients keep.

## Context capacity advisories

`recordContextReferenceCapacity` emits `context.reference.capacity_warning`
(level warning, `decision=continue_complete_context`) when reference count
> 128, encoded bytes > 131072 or a single snapshot > 32768, at
`context_projection`, `prompt_assembly` and `reflection_context`. It logs a
structured `slog` warning first (so it is visible without a DB), then tries the
Owner sink. Payload: measurements, per-kind totals, up to five largest
ref/kind/entity/bytes descriptors — never snapshot bodies. It never truncates
data or returns a business error; invalid identity/hash/JSON still fails
validation.

## Error matrix

| Condition | Result |
| --- | --- |
| Non-Owner read/export/clear | Rejected before content is read. |
| Raw read or `q`/`qAny` without debug switch | 403 `diagnostic_debug_read_disabled`. |
| Diagnostic DB write fails | Business result unchanged; bounded warning + health signal. |
| Metric JSON not an object / negative token or latency | PostgreSQL rejects the diagnostic row only. |
| Late different terminal callback | No-op; first terminal kept. |
| Retention fails | Worker warning; retried next cycle; domain audit untouched. |

## Tests

Owner isolation, image/secret redaction, clear counts and retention against
PostgreSQL (`internal/core/diagnostic_*_test.go`); per-call model runs and
stream observation (`eino_stream_observation_test.go`); Provider HTTP error
capture; agent-run grouping; capacity warning without a DB.

## Related

- [Persistence](fluctlight-persistence-contract.md), [API](fluctlight-api-contract.md)
- [Configuration](fluctlight-configuration-contract.md) — `FLUCTLIGHT_DIAGNOSTIC_DEBUG_READ`.
- [Provider](fluctlight-provider-contract.md), [System One decisions](system-one-decision-contract.md)
