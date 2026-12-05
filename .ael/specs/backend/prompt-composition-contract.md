---
paths:
    - apps/core-go/internal/ai/prompt
    - apps/core-go/internal/core/prompt_composition_contract_test.go
    - apps/core-go/internal/core/prompt_context_assembler.go
    - apps/core-go/internal/core/prompt_context_assembler_test.go
    - apps/core-go/internal/core/prompt_semantic_views.go
    - apps/core-go/internal/core/prompt_slots.go
    - apps/core-go/internal/core/provider_prompt_cache_prefix_test.go
    - apps/core-go/internal/core/provider_prompt_composer.go
    - apps/core-go/internal/core/provider_prompt_composer_test.go
    - apps/core-go/internal/core/provider_prompt_format.go
    - apps/core-go/internal/core/provider_prompt_format_test.go
    - apps/core-go/internal/core/provider_prompts.go
    - apps/core-go/internal/core/provider_prompts_test.go
    - apps/core-go/internal/core/provider_context.go
    - apps/core-go/internal/core/working_memory.go
    - apps/core-go/internal/core/formal_prompt_projection.go
    - apps/core-go/internal/core/physical_prompt_compaction.go
    - apps/core-go/internal/core/chat_prompt_markdown.go
    - apps/core-go/internal/core/wardrobe_preparation_prompt.go
    - docs/llm-prompt-composition.md
---

# LLM Prompt Composition Contract

## Scope

Every formal Agent, its typed sub-tasks, the conversation_reply Agent (Writer),
media/vision tasks, correction requests and System One decision state obey this
contract when constructing model input. This file is the single home for the
no-token-cap rule, model-visible views and composition order; other specs link
here instead of restating them.

## Signatures

```go
prompt.RenderJSON(value any) string
PromptComposer.ComposeAssembly(PromptAssemblyInput) (PromptAssemblyResult, error)
PromptComposer.ComposeTaskMessages(role string, messages []map[string]any) []map[string]any
formalPromptMessages(id FormalAgentID, messages []map[string]any) []map[string]any
compactCognitionContextForSurface(ContextProjection, ProviderContextSurface) map[string]any
workingMemoryInputFromProjectionForSurface(ContextProjection, ProviderContextSurface, active, summaries) WorkingMemoryInput
```

The authoritative entry inventory is [LLM prompt composition](../../../docs/llm-prompt-composition.md).
Update it and `prompt_composition_contract_test.go` when adding an Agent; one
Agent ID may own several explicit task variants.

## No application token limits

**禁止为了优化提示词而新增、恢复、调高、调低或换名设置 prompt/context
输入上限、response/output 输出上限、分段 token 配额、预算拒绝或按 token
估算截断。不得发送 `max_tokens` / `max_completion_tokens`。**

- Policy version is `prompt-unlimited.v1`. Token estimates and usage are
  diagnostics only (the estimator is a rune heuristic and must be labelled an
  estimate). There is no fallback ceiling, reserve, section target or
  "required input over budget" failure.
- Large valid input, complete native Tool results and unsummarized whole turns
  are sent in full.
- Legacy `model_roles` / `conversation.reply` token columns and fields are
  compatibility storage: they decode, are ignored by selection/admission and
  never reject configuration. Do not reuse zero in those columns as a new
  "unlimited" sentinel.
- An upstream length/context failure is a real Provider failure. Query scope,
  pagination, argument validation, timeouts, cancellation and iteration guards
  are separate contracts, never a reason to add a token cap.

## Composition and format

- Physical order: one leading system message (shared authority rules once,
  task rules once, trusted Working Persona only when needed), optional
  `[STABLE TASK CONTEXT]` user JSON, optional `[RUNTIME CONTEXT]` user JSON,
  explicitly enabled history, current input once as the final user message.
  Analysis tasks get no empty persona/roleplay section.
- Chat surfaces (direct main turn, fact-only cognition, Writer) render runtime
  context as readable Markdown (现在 / 关于对方 / 目标与打算 / 你记得的事 /
  之前聊过) and persona as labelled text. Interpretation metadata
  (`*_semantics`, provenance, lineage, source_kind) is not rendered; inference
  is marked "（推测）"; empty/false/unknown render as "无"/"否"/"未知"; opaque
  business values (`promptOpaqueDataField`) stay inline JSON. world_environment
  is rendered as readable lines (world, current place, nearby people by name,
  public role, current activity and whether the character knows them with the
  relationship summary, opportunities, known people, world events); internal
  ids other than an opportunity's id/revision are not rendered. Guarded by
  `chat_prompt_markdown_test.go` and `chat_world_environment_test.go`.
- Other structured model data is deterministic JSON. No second YAML/TOON
  renderer and no syntax chosen by size or table shape. Stable task facts may
  precede volatile runtime facts for prefix caching; a fact has one owner and
  appears once across stable/runtime/current input. Top-level runtime sections
  are joined by one LF.
- Private chat keeps original user/assistant roles, content, order and sender
  time. WakeUp and Moment history is labelled historical data, not physical
  current turns. Default/background surfaces get no chat transcript.
- Only explicitly tagged `promptTaskData` is parsed as trusted task data; a
  string message (e.g. an initialization Owner description) never promotes a
  supplied core_persona into system.
- A user's JSON is still user text; transport never parses or reformats it.
- Images, native ToolCall/ToolResult and response schemas keep native
  transport structures. System One keeps its `{state,questions}` envelope with
  JSON state.
- Renderers do not query databases, judge relevance, infer authority or mutate
  sources.

## Context surfaces

`ContextProjection` is the complete Core read model and stays intact for
capability snapshots, frozen actions, replay and CAS. Each production caller
passes an explicit `ProviderContextSurface`; filtering applies only when
building model-facing fragments.

- Persona data lives once under `core_persona`; current state once under
  `current_state` (mood/PAD/momentum/drive/regulation, scene/activity/location,
  local `current_time` in the Fluctlight's IANA `timezone`; never the raw
  RFC3339 instant).
- Conversation surfaces (`conversation_main`, `takeover_reply`,
  `persistent_switch_assessment`) keep current state, speaker, relationship,
  schedule, agency, outcomes, memory and recent conversation; they omit actor
  rosters, top-level presence, duplicate drive/preference/trigger slots, raw
  hypotheses and renderer constraints.
- `native_cognition` and `reflection` get no interactive history or
  conversation summaries. WakeUp and daily review keep their schedule/memory
  context; WakeUp has its own fixed protocol (`wakeUpProviderFixedProtocol`,
  reviewed copy `docs/wake-up-fixed-prompt.md`) and does not stack the shared
  chat/life fragments.
- Actors render as display/type/role/label; only `actor_user`/`actor_self`
  aliases are exposed. Summaries render semantic `summary` text only.
- Visual identity in cognition is availability only; media prompt uses its own
  projection.
- Native `tools` is the only capability schema; `context.capabilities` is never
  duplicated. The current message is carried once by its operation.

## Model views, metadata and evidence

- Task-owned allowlists. DB row IDs, revisions, digests, request/run/workflow
  identity, leases and scheduling machinery stay in Core/diagnostics. Event
  times, validity windows, deadlines, subject, uncertainty, false, zero and
  unknown have domain meaning and survive.
- Model-visible refs are opaque `kind:ctx_*` tokens resolved through the
  frozen `ContextReferenceIndex`; an unresolved ref is dropped. Explicit
  business selection keys are exceptions with a consumer and tests: persona
  profile/rule selectors, Owner-requested Tool target/asset IDs, Studio allowed
  definition IDs/versions, Planner query/commit CAS and target selectors,
  linked schedule `intention_id`, active activity and worn-item IDs.
- Never recursively strip arbitrary `*_id`, `*_ref`, `version`, or rewrite
  natural-language strings. User documents, Actor value_json, tool schema
  `properties/required/default` and external query results are data.
- Tool results reach the next model call through a per-capability model view
  (`ModelResultOmitFields`, applied to a deep copy); the Core receipt stays
  complete.
- Historical `capability.catalog` evidence carries discovered names and actual
  availability/admission results, not a second copy of tool schemas.
- Exact repeated evidence `data` may share a `payload_ref` in
  `evidence_payloads`; each source keeps its own eN/time/subject/valid/
  can_support_success/goal_refs and hydrates independently. A changed body is a
  different payload. No fuzzy merges.
- Goal Evaluation owns its selected definitions in stable/current input (see
  [Goal evaluation](goal-evaluation-contract.md)); runtime does not re-inject them.
- Schedule items appear once; `current_item_index`/`upcoming_item_indexes` are
  zero-based into `items`; one start/end pair plus timezone.
- Wardrobe preparation sends only the current stage protocol; garment details
  have one owner; saved plans and current wear use exact member references and
  keep invalid/missing membership explicit. Legacy style prose is data, never
  persona instruction.

## Memory and history

Continuity is memory/summary-first, not a fixed message window. Only a
selected, valid summary or memory with proven source coverage replaces fully
covered whole turns; partial coverage keeps the whole turn. The latest
protected interaction groups, current-turn exclusion and triggering-user
backfill remain. Deduplication requires the same complete source set and exact
semantic payload; different claims, subjects, time bounds and certainty
survive. Memory/summary/history never override authoritative current state.

## Validation matrix

| Input | Required behaviour |
| --- | --- |
| Large valid input/Tool result, tiny legacy token settings | Full request, no output cap keys |
| Same evidence body, distinct event refs/times | Shared body, distinct events |
| Same source, two different claims | Keep both |
| Half a turn covered by summary | Keep the whole turn |
| JSON user text, schema `item_ids`, domain `version` | Preserve; no fake entity discovery |
| Unknown/foreign/stale executable ref | Existing authority rejection, no guessed replacement |
| Analysis/NPC/Studio task | Only its declared input |

Wrong: shrink a max-input setting, drop every `_id`, loop over every key of the
compact projection as a runtime fact, or convert JSON-looking user text into a
table. Correct: a typed task projects authorized semantic fields for its
surface, encodes them once with `RenderJSON`, and keeps all needed evidence
regardless of estimated size.

## Tests

`prompt_composition_contract_test.go` (Agent registry, lossless transport incl.
large integers/images/native results, task views, evidence hydration, single
Goal ownership, schedule factoring), `provider_context_test.go` (surface field
paths), `chat_prompt_markdown_test.go`, `wardrobe_preparation_prompt_test.go`.
Physical no-cap tests cover ordinary structured/stream, Writer and multi-round
Tool continuations. Reconstructed user captures are opt-in local inputs, never
checked-in fixtures. See [quality guidelines](quality-guidelines.md) for what
fixture tests do not prove.

## Related

- [Provider](fluctlight-provider-contract.md) — transport, Agents, native tools
- [System One decisions](system-one-decision-contract.md) — optional context selection
- [Tool availability](tool-availability-contract.md)
