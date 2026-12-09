---
paths:
    - apps/core-go/internal/ai/agent
    - apps/core-go/internal/capability
    - apps/core-go/internal/core/adk_conversation_runtime.go
    - apps/core-go/internal/core/agent_model_routing.go
    - apps/core-go/internal/core/agent_model_routing_test.go
    - apps/core-go/internal/core/agent_output_regression_test.go
    - apps/core-go/internal/core/agent_result_adapter.go
    - apps/core-go/internal/core/agent_result_dedup_test.go
    - apps/core-go/internal/core/agent_run_diagnostics.go
    - apps/core-go/internal/core/agent_run_record.go
    - apps/core-go/internal/core/agent_run_record_test.go
    - apps/core-go/internal/core/agent_run_recovery.go
    - apps/core-go/internal/core/agent_run_recovery_test.go
    - apps/core-go/internal/core/eino_adk_runtime_test.go
    - apps/core-go/internal/core/eino_model_request_policy.go
    - apps/core-go/internal/core/eino_model_runtime.go
    - apps/core-go/internal/core/eino_provider_http_error.go
    - apps/core-go/internal/core/eino_provider_http_error_test.go
    - apps/core-go/internal/core/eino_stream_observation.go
    - apps/core-go/internal/core/eino_stream_observation_test.go
    - apps/core-go/internal/core/tool_authorization.go
    - apps/core-go/internal/core/tool_authorization_test.go
    - apps/core-go/internal/core/tool_availability_common_test.go
    - apps/core-go/internal/core/tool_availability_domains_test.go
    - apps/core-go/internal/core/tool_availability_integration_test.go
    - apps/core-go/internal/core/tool_business_recovery.go
    - apps/core-go/internal/core/tool_contract.go
    - apps/core-go/internal/core/tool_contract_test.go
    - apps/core-go/internal/core/tool_execution.go
    - apps/core-go/internal/core/tool_execution_ledger.go
    - apps/core-go/internal/core/tool_execution_test.go
    - apps/core-go/internal/core/tool_final_schema_separation_test.go
    - apps/core-go/internal/core/tool_preselect.go
    - apps/core-go/internal/core/tool_preselect_budget_test.go
    - apps/core-go/internal/core/tool_preselect_test.go
    - apps/core-go/internal/core/tool_profile_scope.go
    - apps/core-go/internal/core/tool_publication.go
    - apps/core-go/internal/core/tool_publication_test.go
    - apps/core-go/internal/core/tool_recovery.go
    - apps/core-go/internal/core/tool_semantic_recovery.go
    - apps/core-go/internal/core/native_tool_contract.go
    - apps/core-go/internal/core/native_capabilities.go
    - apps/core-go/internal/core/logical_agent_run.go
    - apps/core-go/internal/core/conversation_deadline.go
    - apps/core-go/internal/core/conversation_publication_policy.go
    - apps/core-go/internal/core/conversation_loop_progress.go
    - apps/core-go/internal/core/context_reference.go
    - apps/core-go/internal/core/context_reference_capacity.go
    - apps/core-go/internal/core/context_reference_capacity_test.go
    - apps/core-go/internal/core/context_reference_test.go
    - apps/core-go/internal/core/provider_ref_codec.go
    - apps/core-go/internal/core/physical_prompt_compaction.go
    - apps/core-go/internal/core/physical_prompt_metrics_test.go
    - apps/core-go/internal/core/physical_request_diagnostics.go
---

# Structured Turn And Independent Agent / Tool Contract

How every complete model task runs: one native Eino loop, native ToolCalls as
the only execution protocol, independently committed Tool effects, physical
request policies, final-output validation and the conversation turn deadline.
What the model is allowed to *mean* (semantics, appraisal, reflection) lives in
[Cognitive runtime](fluctlight-cognitive-runtime.md); what a reply *says* and how
it is published lives in [Reply publication](reply-publication-contract.md).

## 1. One native loop for every formal task

```go
RunFormalAgent(ctx, FormalAgentID, FormalAgentRunInput) (ADKStructuredTaskResult, error)
RunFormalAgentStream(ctx, FormalAgentID, FormalAgentRunInput) (ADKStructuredTaskResult, error)
RunConversationCognitionAgent(ctx, ConversationCognitionAgentInput) (ConversationCognitionAgentResult, error)
RunVisualIdentityAgent(ctx, VisualIdentityAgentInput) (VisualIdentityAgentResult, error)
RunADKLoop(ctx, ADKLoopConfig, []*schema.Message) (ADKLoopResult, error)   // internal/ai/agent
App.ExecuteTool(ctx, ToolExecutionRequest) (ToolExecutionReceipt, error)
```

- `FormalAgentDefinitions()` (`formal_agents.go`) registers every complete task;
  the list is owned by [Cognitive runtime](fluctlight-cognitive-runtime.md).
  Shared prompt fragments, context slots, serializers and embeddings are not
  Agents. Each typed task entry owns its prompt, context assembly, model role,
  Tool selection and final decoder, and all of them run through the same Eino
  `ChatModelAgent`/`Runner` — including naturally tool-free tasks.
- Only Eino native ToolCalls request execution. Body text, reasoning and final
  JSON fields (`tool_calls`, `actions`, `visible_text`, response plans) never
  form a second Tool protocol. Results return under the matching native ID and
  are consumed by the next model decision. The one reading of reply text is the
  reply effects ([Act before speech](turn-actions-contract.md)): Core reads
  what the published reply says the character did — including its closed set
  of action tags `[拍照]`/`[换装]`/`[出发]` — and runs the matching Tools
  itself under Core call IDs and receipts. The model never names a Tool,
  arguments or IDs there, and nothing is returned to it.
- **Reply text recovery** (T-418): while a conversation publication is open, a
  model message with no ToolCall whose body carries a reply structure — the
  Gemma tool dialect (`conversation_reply{…parts:[{text:<|"|>…}]}`), a JSON or
  YAML `parts` list, `<speech>`/`<action>`/`<thought>` (or `<text>`/`<type>`)
  tags, or role labels at line starts — is read by Core as the parts of one
  `conversation.reply` and run through the formal capability under a Core call
  ID (`core_text_reply_<digest>`), with the usual admission, idempotency,
  action tags and reply effects. Markup never reaches the published text.
  Diagnostic `reply.output.recovered` (format, part count, excerpt). Only
  `conversation.reply` is recovered: text without `parts` and any other Tool
  written in text are ignored, and plain prose without reply structure keeps
  the omission correction below. Code: `reply_text_recovery.go`.
- Production Agents impose no fixed round or Tool-call count. Cancellation,
  request lifetime and the task-owned no-progress fences below are the
  protections. Never stop because of a QUERY/ACTION classification, a count of
  prior queries, a `deferred` result or a write-tool list.
- Each physical model request has its own queue lease, request identity,
  diagnostic record and usage metrics. There is no hidden retry/failover around
  a whole Agent run. Model input has no application token cap — see
  [Prompt composition](prompt-composition-contract.md).
- Different runs never share mutable prompt, trace, result or task state.
- Conversation/API/background callers provide input and consume the final
  output plus committed receipts. They never prepare or execute an action list,
  assemble Tool results, choose continuation, or publish something a Tool
  already published. Temporal activities may recover already-persisted business
  commands through the same `ExecuteTool` boundary and receipt ledger; they must
  not revive a second dispatcher or treat unexecuted final JSON as ToolCalls.

## 2. Tool execution boundary

`ToolExecutionRequest` separates authorized resource/subject, operation ID,
arguments and optional output target from model/run correlation.
`NativeToolCallID` and `ProviderRequestID` are set only when a model call really
happened; direct commands use an explicit local execution identity.

- Registry schemas are the sole argument contract. Model arguments cannot carry
  prepared state, ownership, database revision, idempotency fields or an
  authority envelope (`prepared_payload`, `context_snapshot`,
  `authorization_actor_id`, `authorization_policy`, `metadata`).
- Catalog surfaces are default assembly groups, not execution permission. Each
  Tool validates resource ownership and business conditions itself. Capabilities
  that need extra guards implement `toolExecutionAuthorizer`, which runs before
  any receipt replay; business-name dispatch in the generic boundary is
  forbidden.
- Pure queries execute fresh reads and are not stored in the mutation ledger.
  Writes prepare outside the transaction, then own one short transaction that
  holds the domain state, required outbox rows and the `tool_executions`
  receipt. Target-owning Tools use `DirectToolCapability`; ordinary mutations use
  `TransactionalCapability`. Transaction and outbox rules:
  [Persistence](fluctlight-persistence-contract.md).
- Result status: `completed` = the declared synchronous effect committed;
  `accepted` = a real durable async task exists and its ID is returned;
  `waiting`, queued media or a prepared candidate never claim completion.
  Business rejection is a normal explicit result. Code, dependency and
  cancellation failures keep their cause and are never normalised to success.
- Stable operation identity is independent of the model ToolCall ID. Same
  scoped operation + same payload replays the committed receipt; changed
  payload, evidence, subject or target conflicts. A reused native ID with a
  different name/arguments is a protocol error; a repeat native ID never
  overwrites the original call's physical model provenance.
- A committed Tool survives later model failure, invalid final output,
  cancellation or a sibling's rejection. No global transaction spans model,
  database and external services. Never rewrite a committed sibling as rolled
  back because a later projection failed.
- `agent_runs` admits a business run before model work. Completed runs replay;
  failed/interrupted runs keep committed Tool evidence and cannot silently
  restart the whole decision loop. A durable checkpoint (e.g. visual identity)
  uses a stable state/attempt identity so an unchanged waiting checkpoint does
  not resubmit external work.

### Model-facing results and argument recovery

```go
classifyToolPrepareError(error) (code string, retryable bool, detail string)
modelFacingToolResult(ToolExecutionReceipt, CapabilityDefinition) map[string]any
capability.NormalizeModelArguments(raw, schema) (json.RawMessage, error)
```

- The next model decision receives only `{status, error_code?, retryable?,
  output?}`. Operation ID, execution call ID, Provider request ID, authority
  revisions and the full receipt stay Core-side. `ModelResultOmitFields` (must
  name declared output properties) removes further fields from the model view
  only — e.g. `memory_event` returns an opaque `target_ref` while `memory_id`
  and `revision` stay in the receipt. First execution, same-native-ID replay and
  same-batch early rejection use the same projection.
- `NormalizeModelArguments` repairs representation only, before strict schema
  validation: a JSON string is decoded only where the schema declares the same
  container (array↔array, object↔object), recursively; the strict-wire
  `{"json": "<object text>"}` wrapper is unwrapped for free-form object fields.
  A different container, malformed JSON or a JSON-looking value in a string
  field is left as-is (and then fails or is preserved). An authority envelope
  is rejected before normalisation. It never manufactures required values.
  Direct Owner/governance commands keep strict validation without it.
- `ErrInvalidArguments` (Core or `internal/capability`) becomes
  `invalid_arguments`, `retryable=false`, with a bounded field/type hint that
  never echoes unknown property names. Typed business target errors keep their
  domain code. Database, resolver, dependency, authorization and cancellation
  failures are never turned into a correctable schema error.
- A unique current target (e.g. the single active intention/activity in scope)
  may be bound by Core when the model omits its ID; several candidates return
  `*_selection_required` — never pick by row order.
- Unknown native tool names still pass CallID/provenance/replay validation and
  return handled `capability_not_installed` with no effect. Never guess a
  replacement or execute the nearest name; `capability.request` is the governed
  demand path.
- SQLSTATE class 42 (SQL/schema/type/access) cannot be repaired by different
  arguments: return failed, non-retryable feedback stating nothing committed.
  Transient connection/serialization errors keep recovery behaviour. Never
  fabricate acquired IDs or effects after a failure.

### Native Tool contracts and refs

- A capability may own a `nativeToolContract` distinct from its canonical
  direct-command schema. It applies after System One tool selection on every
  physical request and in run-scoped catalog/discovery. The native bridge
  validates model parameters, resolves offered refs, then executes or replays
  the canonical command; direct Owner APIs keep their own contract.
- Native refs bind only to refs actually offered on that run, of the expected
  kind, with a real entity and frozen revision. Never resolve arbitrary raw
  model IDs or swap the offered revision for the latest one.
- Rejected native parameters are recorded as an invocation plus a
  non-retryable failed result with physical request identity. Native-ID reuse
  compares original normalised arguments, tool name and working profile before
  canonical binding: changed payload conflicts, identical rejected payload
  replays its failure. Rejected calls never execute domain writes.
- The native Tool adapter passes the Core-owned snapshot of the same projection
  that was exposed on the preceding physical request; `ExecuteTool` accepts that
  path only for a native call with a Provider request ID.

## 3. Physical request policy

```go
withPhysicalModelRequestPolicy(ctx, physicalModelRequestPolicy)
DecidePhysicalModelRequest(ctx) (physicalModelRequestDecision, error)
// decision: ToolChoice, AllowedToolNames, ExcludedToolNames, ToolInputSchemas,
//           OmitResponseFormat, DisableThinking
```

- A task may install one policy that the queued Generate/Stream adapter
  evaluates per physical request. `AllowedToolNames` may only narrow the
  installed catalog; unknown/empty requested catalogs fail with
  `physical_request_tool_catalog_invalid`; nil keeps the catalog. Narrowing
  never grants a capability. Input metrics/diagnostics use the effective
  catalog and format of that request.
- Tool choice is sent as a wire **string**: Forced→`"required"`,
  Allowed→`"auto"`, Forbidden→`"none"`. Never send an object/named-function
  choice (some OpenAI-compatible servers reject it). Apply via
  `model.WithToolChoice` and the existing payload modifier; do not replace
  `ExtraFields` wholesale.
- Any physical request whose effective Tool catalog is non-empty omits
  `response_format` (required or auto alike, with or without a task policy).
  Structured final grammar is used only on tool-free requests.
- `enable_thinking=false` is sent explicitly whenever thinking is disabled;
  omission is not equivalent on reasoning-enabled gateways.

## 4. Final output and the single repair

- Only the actual final assistant message is decoded against the task contract;
  intermediate ToolCalls/results are not final DTOs. A valid stopping candidate
  is accepted without another call. Text-output Agents are not JSON-validated.
- An invalid final DTO may get **one** tool-free repair: same schema, refs,
  identity, Generate/Stream mode and cancellation; zero tools, no
  `tool_choice`/parallel hints, `enable_thinking=false`. `finalRepairContext`
  masks System One selection/persona gates, task physical policies and
  projection refresh without mutating the original context. The repair cannot
  replay committed effects, create Tool success, publish text, synthesize a
  no-op or send reasoning. A failed repair stays a failure.
- Unknown refs (after alias decoding) in final `influences` or
  `goal_event_candidates` are checked against the current permitted projection
  index (updated on refresh) before settlement and may be fixed only by that
  same repair with explicit allowed-ref feedback. Never drop, invent or replay.
- Empty final content with no ToolCall fails as
  `model_output`/`adk_final_message_empty` (`aiagent.EmptyFinalMessageError`
  keeps the native message). `finish_reason=length` is a typed truncation
  failure, never a default object and never repaired. stop/length/
  content_filter/unknown are reported as received; never invent a budget cause.
- Stream handling: one reader/producer per queued stream with a bounded
  diagnostic observer; preserve available finish/usage across `WithTools` and
  graph aggregation; on error/cancel keep partial diagnostics and the real
  error and release the queue lease.
- Cancellation/timeout classification precedes wrapped Tool-stage
  classification: `request_cancelled`, no replacement run.

## 5. Conversation publication phase

Applies to the private conversation main turn and other surfaces that install
`conversationPublicationPhysicalRequestPolicy`.

- Until a real `conversation.reply` receipt commits (or an accepted waiting
  media reply exists — see [Reply publication](reply-publication-contract.md)),
  every physical request uses required Tool choice with no final grammar.
  Prose, reasoning, other Tool results and accepted media do not release the
  boundary. A final JSON field never creates a message.
- A committed private reply **ends the turn**: Core answers the next physical
  request locally so Eino stops without another Provider call. Final cognition
  is settled from the committed reply (and, in direct mode, its `decision`).
- A committed Schedule mutation refreshes the run's outbound context before the
  next physical request. A reply in the same model response as
  `intention.schedule`/`schedule.replan` is rejected as a Tool result so the
  next decision composes text after reading the accepted Schedule.
- **Omission correction**: reply text recovery runs first; a recovered reply is
  not an omission. If the model returns non-empty prose with no
  ToolCall (finish stop/unknown/empty) before a reply commits, at most one extra
  physical request inside the same Runner offers only `conversation.reply` with
  `"required"` and thinking off; exactly one reply call is accepted. Wrong tool,
  multiple calls or prose again fails `conversation_native_output_missing`. The
  one-shot budget is shared across model copies and cannot reset. In direct
  mode an empty `stop` after a rejected reply attempt or an accepted image also
  triggers this correction. Length/filter stops and reasoning-only empty finals
  do not.
- **No-progress fences** (task-owned, not round limits):
  - two consecutive `needs_action` reply receipts for the same draft and media
    requests stop with `reply_media_no_progress`; changed media state is
    admissible;
  - repeated identical fact queries/no-effect receipts close the action phase
    and leave only the reply; repeated closed-action attempts or ignored
    fences fail `tool_progress_stalled`, keeping committed siblings;
  - catalog discovery cool-down and `tool_discovery_no_progress` are owned by
    [Tool availability](tool-availability-contract.md);
  - three consecutive invalid direct-reply attempts fail
    `direct_reply_arguments_unresolved`.
  Actual completed/accepted actions reset stagnation. Never manufacture a reply
  or claim completion to escape a fence.
- A private publication that fails Life Context CAS returns non-retryable
  `life_context_stale` as ordinary Tool feedback and marks projection refresh
  dirty; the next decision reads the new context and may compose a new reply.
  Old prose is not resent and earlier Tools are not re-executed. Settlement may
  re-anchor to the new decision only through server-owned `AfterRecoveryCallID`
  plus a `StaleReplyCallID` that names a real failed `life_context_stale` reply
  before that boundary; forged/missing markers are rejected and ordinary refresh
  never rebases.
- Browser streaming stays POST/NDJSON with committed resources and one terminal
  event — [Browser boundary](browser-boundary-contract.md). Provider streaming is
  proven only by real `stream=true` SSE consumption. Raw model deltas, ToolCall
  arguments (except the direct-mode `candidate_preview` described in
  [Reply publication](reply-publication-contract.md)), structured JSON,
  prompts, reasoning and credentials are never flushed to the browser.

## 6. Conversation turn deadline

```text
conversationTurnBudget / requireConversationBudgetTx / ExpireDueConversationTurns
cognition payload.reply_budget = {admitted_at, deadline_at, timeout_seconds, config_version, attempt}
```

- Admission freezes `conversation.reply.timeout_seconds` as the total budget
  covering queueing, cognition, Writer and media continuation. Worker
  supervision sweeps due rows. Old facts use `occurred_at` + configured timeout.
- Budget identity is checked under the source row lock before mutations,
  publication and failure settlement; publication reads the DB clock after the
  lock. Standalone Tools keep their own authority; conversation publication
  always enforces the fence. Replaying an existing committed receipt is allowed.
- Expiry closes the inbox and unpublished drafts and keeps committed outputs.
  Uncommitted turn → `request_timeout`, retry-eligible. A settled agent result,
  committed partial mutation or Tool ledger effect → `agent_partial_committed`,
  no cognition rerun. A safe explicit retry keeps turn identity, increments
  `retry_count`/budget attempt and resets execution `attempt_count`; the RunID
  includes `retry_count`. Old attempts cannot alter a newer retry. Waiting
  replies never reclaim cognition. Temporal `waiting_reply` observation is
  versioned (`cognition-reply-deadline-v1`).
- Browser disconnect does not cancel durable work; it continues under the
  original deadline.

## 7. Context capacity and background ownership

- Projection is an authorized bounded *snapshot*, not a promise that later Tool
  writes never happen: committed results and fresh queries are newer facts the
  model must consume.
- `ContextReferenceIndex` size thresholds (128 refs, 32 KiB snapshot, 128 KiB
  index) are advisory warnings (`recordContextReferenceCapacity`), not limits.
  Never reject, clip selection, drop entries or shorten snapshots because of
  size; identical re-adds stay idempotent, incompatible collisions reject.
  Frozen snapshots and prepared envelopes keep complete data. Core's merged
  resulting-state ref map has no influence-count cap; the Provider-owned
  influence list keeps its own schema limit, and external Tool `Arguments`
  keep their independent 64 KiB bound. Ownership, scope, revision, hash and
  JSON validity checks stay mandatory.
- Background entries (conversation summary/segment, daily memory) run inside
  `runBackgroundLogicalWork` and hold the same durable per-Fluctlight logical
  lease that chat, WakeUp and Goal work use, across snapshot → model → commit. Same-owner
  reentry keeps the parent lease; other Fluctlights are independent. Identity
  reads may precede the lease but no authority snapshot escapes it. New chat
  input admission/supersession stays outside the waiting lease so it can cancel
  an older turn. Never hold a SQL transaction or a model queue slot across a
  whole Agent.
- The facts generation counter advances only on semantic changes; cursor-only
  intention updates and identical summary consolidations do not. Generation
  bumps journal bounded source provenance
  (`bump_fluctlight_context_generation_with_source`,
  `fluctlight_context_generation_journal`, latest 512 per Fluctlight) in the
  same transaction. A `current_facts_stale` diagnostic may report the bounded
  source interval (complete=false when truncated); a journal query failure
  never replaces the original CAS error.

## 8. Error matrix

| Condition | Required outcome |
| --- | --- |
| Missing/unknown Tool, invalid schema, foreign target | Explicit rejection/`capability_not_installed`; no write |
| Direct command without model ToolCall ID | Valid with business identity; no fabricated Provider request |
| Native call without a real physical model identity | Reject execution; accurate diagnostics |
| Same operation, changed payload/target/subject | Conflict; original receipt unchanged |
| Business rejection | Actual reason reaches the next model input |
| Dependency failure, cancellation, timeout | Error; committed effects preserved |
| Mutation OK but receipt/outbox write fails | Roll back that local transaction |
| Model fails after a Tool commit | Failed run + committed receipt; no whole-run replay |
| Malformed final DTO | One isolated tool-free repair; then error |
| Final contains no visible text | Never publish serialized control JSON |
| Newer accepted conversation supersedes the run | Fence later settlement; committed facts stay |
| Media queued, no asset yet | `accepted` with real task ID, never completed |

## 9. Tests

Fixed product inventories (`formalToolAdapterInventory`, formal Agent list) —
expected sets never derive from the current registry alone. Per Tool: direct
success, real rejection, independent DB/task/message assertion, dependency
fault, replay/conflict and actual Eino adapter execution. Per Agent: its real
prompt, context, adapter, tools and output contract, plus multi-round,
commit-before-model-failure and cancellation cases. Physical-request tests use
real HTTP/SSE through the SDK (`eino_*_test.go`, `tool_*_test.go`,
`runtime_recovery_test.go`, `context_reference_capacity_test.go`). Live Provider
suites run serially (`infra/acceptance/run-go-live-provider-smoke.sh`); see
[Quality guidelines](quality-guidelines.md) for what controlled tests do and do
not prove.

```go
// Wrong
calls := parseActionsFromFinalJSON(completion); freeze(calls); settleInMainTransaction(calls)
// Correct: inside the native adapter, with a real call ID and physical request
receipt, err := app.ExecuteTool(ctx, request) // Eino consumes this receipt next
```

## Related

- [Cognitive runtime](fluctlight-cognitive-runtime.md) — Agent list, semantic ownership, reflection
- [Reply publication](reply-publication-contract.md) — direct/Writer reply, drafts, media continuation
- [Tool availability](tool-availability-contract.md) — catalog, discovery, System One selection
- [System One decision](system-one-decision-contract.md)
- [Goal evaluation](goal-evaluation-contract.md) — Goal Evaluation request policy and root coverage
- [Persistence](fluctlight-persistence-contract.md), [Diagnostics](fluctlight-diagnostics-contract.md)
