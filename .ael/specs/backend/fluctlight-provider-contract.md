---
paths:
    - apps/core-go/internal/ai/agent
    - apps/core-go/internal/ai/task
    - apps/core-go/internal/core/provider.go
    - apps/core-go/internal/core/provider_shape.go
    - apps/core-go/internal/core/provider_schemas.go
    - apps/core-go/internal/core/provider_language.go
    - apps/core-go/internal/core/provider_upstream_retry.go
    - apps/core-go/internal/core/provider_diagnostic_privacy.go
    - apps/core-go/internal/core/provider_ref_codec.go
    - apps/core-go/internal/core/provider_runtime_support.go
    - apps/core-go/internal/core/eino_adk_runtime_test.go
    - apps/core-go/internal/core/eino_model_request_policy.go
    - apps/core-go/internal/core/eino_model_runtime.go
    - apps/core-go/internal/core/eino_provider_http_error.go
    - apps/core-go/internal/core/eino_provider_http_error_test.go
    - apps/core-go/internal/core/eino_stream_observation.go
    - apps/core-go/internal/core/eino_stream_observation_test.go
    - apps/core-go/internal/core/agent_model_routing.go
    - apps/core-go/internal/core/formal_agents.go
    - apps/core-go/internal/core/model_tasks.go
    - apps/core-go/internal/core/adk_conversation_runtime.go
    - apps/core-go/internal/core/structured_termination.go
    - apps/core-go/internal/migrations/agent_model_sampling.go
---

# Fluctlight Provider Contract

## Scope

The Provider layer turns typed formal-Agent tasks into physical
OpenAI-compatible model requests and normalizes the results. It owns model
binding resolution, preflight, the shared native Agent loop, native ToolCall
authority, structured-output parsing/correction, transport retries and
per-call deadlines. It does not own Fluctlight semantics, numeric state,
policy or side effects; domain code owns authorization, semantic validation,
freeze/prepare, transactions and settlement.

Shared rules that live elsewhere:
- No token caps, model-visible views, context surfaces and prompt order →
  [Prompt composition](prompt-composition-contract.md).
- Queue, priorities, leases, per-call queue permits →
  [Provider queue](fluctlight-provider-queue-contract.md).
- Tool disclosure, `capability.catalog`, handled receipts →
  [Tool availability](tool-availability-contract.md); System One gates →
  [System One decisions](system-one-decision-contract.md).
- Goal Evaluation wire protocol → [Goal evaluation](goal-evaluation-contract.md).

## Model roles and Agent routing

- `model_roles` is the only binding authority. Base bindings: `generic_llm`,
  `embedding`, and the independent `conversation_reply` and
  `vision_understanding`. Legacy role-named rows (`action_realization`,
  `cognitive_assessment`, `reflection`, `initialization`, `media_prompt`, …)
  remain readable as a compatibility fallback after `generic_llm`; embedding is
  never a generative fallback.
- Agent overrides use keys `agent:<agent_id>` and `agent:<agent_id>:<variant>`;
  variants are the task-owned schema identities in `agentModelVariants`.
  Resolution tries the variant, then the Agent, then the task's default.
  `ConversationCognition`, `WakeUp`, `NPCResponse`, `ExpressionLearning` and the
  direct-only `ReplyActionCheck` variants (media delivery check, tool
  preselection) default to `conversation_reply`; other text tasks default to
  `generic_llm`. Image-input Agents keep the independent visual binding.
- An explicitly configured but unusable override fails; it never falls through
  to another model. No implicit model fallback chain exists anywhere.
- Nullable `temperature` and `top_p` belong to the same binding. A task uses
  each explicit value and falls back per field to the existing reply setting
  when null. Omitted fields in an update preserve stored values; explicit null
  clears. Sampling is not a token limit.
- A frozen in-process assignment is scoped to its Agent/variant; nested Agents
  do not inherit it just because they share a role. The same task's assembly,
  retry and correction reuse their snapshot. Saved reply drafts keep a
  server-side credential-purpose reference, never the secret. Explicit Writer
  overrides keep the binding's physical request timeout; private, proactive and
  Moment replies keep their reply-operation deadline; Diary and Studio keep
  their workflow deadlines.
- Browser settings expose `generic_llm`, `embedding`, `conversation_reply`,
  `vision_understanding` and the supported Agent/variant overrides. Missing
  reply settings (or stored objects without `mode`) read as `fact_only`;
  stored rows are not rewritten. Vision defaults to disabled. Browser role
  writes require role/endpointId/modelId/timeoutSeconds/expectedVersions/
  idempotencyKey; legacy token fields are optional and ignored.
- A durable embedding retry uses its frozen endpoint/model tuple
  (`RunFrozenEmbeddingTask`) and never re-resolves the role.

### Preflight

- `ConfigureProviderRole` persists only after the endpoint's model list
  contains the selected model. `ProviderModels` normalizes OpenAI `data[]` and
  Ollama `models[]` envelopes (string entries or object `id`/`name`/`model`),
  deduplicates and sorts. Unknown envelopes are empty.
- Errors: `provider_endpoint_not_found`, `provider_models_unavailable`,
  `provider_model_not_available`; no role row is written.
- Endpoint reconfiguration invalidates bound roles until the next preflight.
  Later degradation reports role health without making Core readiness false.
- API keys are resolved only in Go Core through the configuration secret
  contract; decryption failure is a configuration error with no env/old-key
  fallback.

## Formal Agents and the native loop

```go
App.RunConversationCognitionAgent(ctx, ConversationCognitionAgentInput)
App.ExecuteTool(ctx, ToolExecutionRequest) (ToolExecutionReceipt, error)
RunADKLoop(ctx, ADKLoopConfig, []*schema.Message)
```

- Every non-embedding task runs through a registered formal Agent
  (`formal_agents.go`) on the Eino ChatModelAgent/Runner. The Agent definition
  owns task prompt, typed context, model role, `MandatoryTools` and final
  decoder. Embedding keeps its own queue/API.
- Typed Task methods (`RunMediaPromptTask`, `RunReflectionProposalTask`,
  `RunNativeCognitionTask`, `RunScheduleGenerationTask`, …) take typed
  operation facts and return normalized results. No generic forwarding API
  accepts caller-supplied system prompt, messages, schema or tool catalog. The
  ADK bridge accepts one `PromptAssemblyResult` and rejects an invalid one
  before Provider I/O. `ProjectionTaskResult` returns the exact assembled
  projection for domain validation.
- The loop consumes actual Tool receipts and continues after reads, writes and
  business rejection. `MaxIterations`, timeout and cancellation are failure
  guards, never success. `RunADKLoop` propagates `ErrExceedMaxIterations`,
  cancellation and model/tool errors.
- Tools call the same `ExecuteTool` boundary as independent callers; mutations
  commit effect, receipt and outbox in a short local transaction. `accepted`
  means a durable async task exists, not that media is ready.
- `agent_runs` fences whole-run replay. A later model error or cancellation
  keeps committed Tool effects; no caller re-executes trace calls.
- Production streaming uses the native streaming Runner; publication goes
  through the existing message/outbox service and a committed reply is never
  published twice.
- Final output is validated only after the loop completes. JSON-looking text is
  valid for a text-output Agent. An invalid final DTO fails without falling
  back to an earlier message; an empty visible field never publishes the raw DTO.
- Native cognition may finish a tool-only task with a legal final DTO and
  committed receipts; it never fabricates semantic state from calls.

### Request projection boundary

- Every formal task passes a read-only source map and physical-input
  measurement immediately before egress. Main, WakeUp, Native and Daily
  surfaces reproject authorized system/runtime context after a successful
  mutating Tool: only the outbound copy changes; original Eino messages,
  multimodal parts, ToolCall IDs and ToolResults stay intact.
- The native Tool adapter passes the Core snapshot from the same projection to
  `ExecuteTool`; a Tool resolving an opaque ref sees exactly the map exposed on
  the preceding physical request. Independent direct Tools need no snapshot.
- Model `evidence_refs` use only opaque refs from Runtime Context. Core resolves
  each through its frozen `ContextReferenceIndex` and attaches a private proof;
  unknown tokens, raw entity IDs or a model-imitated proof are invalid.
  `appearance:ctx_...` covers current body/wearing; wardrobe item IDs are Tool
  arguments, never context refs.

### Task-specific model input

General view rules are in prompt composition; task specifics:
- Visual Identity input keeps the actual image, current action, bounded attempt
  status, visual traits and review feedback, but no session/Fluctlight/media/
  asset IDs or narrative background. ComfyUI renderer weights stay outside the
  LLM message.
- Schedule generation drops `foundation:*`, initial goal/intention IDs,
  revisions and same-value aliases. Schedule replan sees one item list plus
  current life/agency meaning and keeps linked `intention_id`; Core binds
  `expected_revision`, local date/timezone and completion boundary before CAS
  validation.
- WakeUp hides its Core-bound wake ID and nested `life_context.schedule_ref`.
- Persona compilation gets one copy of the selected traits and target rune
  budget; profile ID, rules version and source hash stay in Core.
- `wardrobe.inspect` lists ≤ 12 entries per page with the real last item ID as
  `next_cursor`, `has_more`, and `description_truncated` (full text via
  `detail`); `intention.inspect` lists 10 per page with an integer cursor. The
  canonical receipts stay complete.
- `media_prompt` may serve text prompt generation and structured multimodal
  acceptance on the same binding; transport, vision-capability, timeout or
  schema failures reach the media flow as infrastructure conditions, never as
  a content pass/reject.
- A malformed frozen media concept fails before Provider I/O.
- Diagnostics inspect actual `messages[].content`/multimodal text parts, not
  the HTTP envelope.

## Native ToolCall authority

- Only `schema.Message.ToolCalls` authorizes execution. Body, reasoning,
  Markdown, prose and a structured sidecar `tool_calls` field never create
  calls; an ADK completion is never normalized twice. Core's reply text
  recovery ([Structured turn](structured-turn-contract.md)) runs above this
  adapter and only for `conversation.reply`; it is not a Provider call.
- Accepted calls keep the model's ID, name and object arguments. Missing,
  conflicting or duplicate IDs fail as `tool_call_invalid` (never derive
  `call_derived_*`); non-object arguments fail as
  `arguments_not_object`/`arguments_invalid_json`; unknown tools fail closed.
- A malformed sibling is diagnosed and never executed; valid siblings in the
  same response proceed; earlier committed calls remain facts.
- A direct conversation may return any mix of calls, including action-only;
  each valid call settles independently. Visible private text is delivered
  only via a committed `conversation.reply`; ACTION arguments or reasoning are
  never used as visible text. Reply publication policy (forced reply tool until
  authoritative output) is in [Reply publication](reply-publication-contract.md).
- Native IDs are preserved through assistant ToolCall, invoker trace, tool
  result and next model input. Direct operations use their own business
  operation IDs and never invent native or Provider request facts.
- No-argument closed tool schemas serialize `type=object, properties={},
  additionalProperties=false` on the wire (`objectSchema` normalizes nil
  properties to an empty map before Eino conversion); never drop a tool or
  relax `additionalProperties` to satisfy a Provider.

## Physical request rules

- At most one `system` message, first; operation, context-authority and
  language instructions are concatenated in caller order. History keeps its
  order after it.
- When more than one tool definition is sent, the payload sets
  `parallel_tool_calls=true`; a single-tool payload omits it. This transport
  hint changes no validation, execution order or delivery path.
- `enable_thinking` is sent explicitly per call (task-owned). Thinking never
  becomes visible output or Tool authority.
- Each physical Generate/Stream gets its own execution timeout starting after
  queue admission (`providerCompletionContext`), plus the independent queue
  wait budget; the ADK loop keeps the caller's cancellation/deadline. Two
  individually timely calls may exceed one call timeout in aggregate.
- Callbacks may observe a returned message; canonical tool-name conversion
  clones the message and ToolCalls slice (including stream chunks) before
  writing.
- No `max_tokens`/`max_completion_tokens` (see prompt composition).

## Structured output

- Accept one complete object in the content channel, bare or wrapped by exactly
  one whole Markdown `json`/unlabelled fence. Prelude/trailing prose,
  `<think>`, reasoning-only content, encoded JSON strings, multiple objects and
  unclosed fences are invalid.
- Transport normalization may fill missing fields with typed empties and repair
  object↔array containers; the owning domain validator decides usability.
  Arbitrary prose is never parsed.
- `finish_reason=length` or unbalanced delimiters →
  `structured_response_truncated` with framing/offset metadata; never repair or
  activate a partial object.
- Malformed or schema/influence-invalid final output gets one bounded,
  tool-free correction call carrying the prior output and actual tool
  transcript as data; it cannot execute tools. Complete initialization is
  exempt (one physical generation per user attempt).
- Absent/null `appraisal.evidence_refs` (or influences declared optional by the
  schema) normalize to `[]`; malformed non-empty evidence still fails and
  enters correction.
- Initialization uses `response_format.type=json_object` plus a canonical
  skeleton, never the full schema through constrained decoding; it has a
  ten-minute operation floor. Timeout → `initialization_provider_timeout` with
  one `timeout/request_timeout` run; unparseable non-empty content →
  `initialization_response_invalid_json` (no empty fallback object). Other
  structured roles use strict JSON Schema.

## Upstream retry

`fact_only_reply`, `cognitive_assessment`, `initialization`,
`persona_compilation`, `studio_assistant`, `studio_text_preview` and calls
marked `withUpstreamModelRetry` (Owner life requests) retry one physical call
at most twice on HTTP 500/502/503/504 or `get_channel_failed`, with
exponential jittered backoff (200 ms base, 2 s max) and the same idempotency
key. 4xx, quota errors, cancellation and deadlines are terminal. Tool
execution is outside this retry. WakeUp, reflection, autonomy and media
workflows keep their own retry policies.

## Diagnostics and secrets

- Every result records role/binding, endpoint/model, prompt/schema version,
  timing, usage and correlation IDs, plus physical request identity.
- Owner-only diagnostics keep available non-image prompt/response text,
  reasoning, arguments and credential-bearing values; image data is replaced
  with `REDACTED_IMAGE_DATA` before storage/export. Ordinary product DTOs and
  operational stdout never expose them.
- Cancellation/timeout terminal writes keep scenario/attempt via bounded
  `context.WithoutCancel`; first terminal state wins.
- Request/wardrobe failure reasons shown to users are fixed categories;
  Provider payloads, SQL errors and secrets stay in diagnostics.
- See [Diagnostics](fluctlight-diagnostics-contract.md).

## Error matrix

| Condition | Result |
| --- | --- |
| Role has no endpoint/model, or capability unsupported | Fail before model I/O; no fallback |
| Explicit Agent override unusable | Fail; do not fall through |
| Missing/duplicate native ID, malformed args, unknown tool | Fail closed for that call; siblings proceed |
| Tool business rejection | Receipt returned to next model decision |
| Model fails after Tool commit | Failed run; effects kept; no whole-loop replay |
| Iteration exhaustion / cancellation | Typed failure, never success |
| Same operation, changed payload/target/profile | Conflict, no new effect |
| `finish_reason=length` | `structured_response_truncated` |
| Malformed final DTO | One tool-free correction, then terminal |
| Upstream 5xx on retry-enabled scenario | ≤ 2 retries, same idempotency key |
| Embedding dimensions change | Reject vectors; new embedding version required |
| Configured media model absent | Bounded failure; media intent `failed`; no substitute model |

## Tests

`provider_test.go`, `provider_schemas_test.go`,
`provider_upstream_retry_test.go`, `provider_tool_call_diagnostics_test.go`,
`native_tool_contract_test.go`, `no_arg_tool_schema_test.go`,
`agent_model_routing_test.go`, `eino_adk_runtime_test.go`,
`phase8_contract_matrix_test.go` (Agent inventory), `formal_tool_adapter_e2e_test.go`
(`formalToolAdapterInventory`), `ux_request_recovery_test.go`,
`provider_runtime_boundary_test.go` (adapters import no domain policy). Assert
captured HTTP payloads: single leading system message, no output cap keys,
`parallel_tool_calls` hint, native IDs through tool feedback, per-call
deadlines, and image replacement in diagnostics. Opt-in live tests are
separate; see [quality guidelines](quality-guidelines.md).

## Related

- [Prompt composition](prompt-composition-contract.md)
- [Provider queue](fluctlight-provider-queue-contract.md)
- [Tool availability](tool-availability-contract.md)
- [System One decisions](system-one-decision-contract.md)
- [Structured turn](structured-turn-contract.md)
- [Fluctlight autonomy](fluctlight-autonomy-contract.md) — WakeUp actions and receipts
- [Goal evaluation](goal-evaluation-contract.md)
