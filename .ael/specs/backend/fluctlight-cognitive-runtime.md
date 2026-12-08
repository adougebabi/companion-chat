---
paths:
    - apps/core-go/internal/core/formal_agents.go
    - apps/core-go/internal/core/model_tasks.go
    - apps/core-go/internal/core/cognition.go
    - apps/core-go/internal/core/cognition_agent.go
    - apps/core-go/internal/core/cognition_claim_test.go
    - apps/core-go/internal/core/cognition_growth.go
    - apps/core-go/internal/core/cognition_growth_test.go
    - apps/core-go/internal/core/cognition_lanes_test.go
    - apps/core-go/internal/core/cognition_service.go
    - apps/core-go/internal/core/cognition_service_test.go
    - apps/core-go/internal/core/cognition_task_outcome.go
    - apps/core-go/internal/core/cognition_task_outcome_test.go
    - apps/core-go/internal/core/reflection_aux_domains_v2.go
    - apps/core-go/internal/core/reflection_aux_domains_v2_test.go
    - apps/core-go/internal/core/reflection_closure_v2_test.go
    - apps/core-go/internal/core/reflection_context_isolation_test.go
    - apps/core-go/internal/core/reflection_domains_v2.go
    - apps/core-go/internal/core/reflection_goal_progress_v2_test.go
    - apps/core-go/internal/core/reflection_management.go
    - apps/core-go/internal/core/reflection_management_test.go
    - apps/core-go/internal/core/reflection_memory.go
    - apps/core-go/internal/core/reflection_memory_dependencies.go
    - apps/core-go/internal/core/reflection_memory_test.go
    - apps/core-go/internal/core/reflection_provider_boundary_v2_test.go
    - apps/core-go/internal/core/reflection_runtime_v2.go
    - apps/core-go/internal/core/reflection_self_reply_test.go
    - apps/core-go/internal/core/reflection_service.go
    - apps/core-go/internal/core/reflection_service_test.go
    - apps/core-go/internal/core/reflection_sources.go
    - apps/core-go/internal/core/reflection_v2.go
    - apps/core-go/internal/core/reflection_v2_test.go
    - apps/core-go/internal/core/reflection_window_v2.go
    - apps/core-go/internal/core/reflection_isolation.go
    - apps/core-go/internal/core/reflection_continuous_chat_test.go
    - apps/core-go/internal/core/affect_capability.go
    - apps/core-go/internal/core/affect_capability_test.go
    - apps/core-go/internal/core/affect_profile.go
    - apps/core-go/internal/core/affect_reducer.go
    - apps/core-go/internal/core/affect_reducer_test.go
    - apps/core-go/internal/core/turn_reading.go
    - apps/core-go/internal/core/provider_context.go
    - apps/core-go/internal/personality
---

# Fluctlight Cognitive Runtime Contract

Which complete model tasks exist, what the LLM owns versus what Core owns, how
actor-owned life context is projected, and how Reflection turns evidence into
durable learning. The execution loop itself (native ToolCalls, receipts, final
repair, physical request policy) is in [Structured turn](structured-turn-contract.md).

## 1. Formal Agents

`FormalAgentDefinitions()` in `formal_agents.go` is the single registry. Every
entry runs through the shared Eino Runner (`RunFormalAgent`/`RunADKLoop`),
including tool-free tasks. Embedding is model infrastructure, not an Agent.
Adding or removing a task means changing that file and the fixed product
inventory in `formal_agent_e2e_test.go` together.

| Area | Agent IDs | Tools |
| --- | --- | --- |
| Conversation | `conversation_cognition`, `conversation_reply` (Writer, text), `reply_action_check`, `expression_learning` | cognition: conversation surface; Writer: `reply.image.request`, `persona.detail`; others none |
| Persona | `initialization`, `persona_compilation`, `persistent_switch`, `takeover_judge`, `takeover_reply` | `takeover_reply` conversation surface; others none |
| Autonomy | `wake_up`, `native_cognition`, `daily_review`, `reflection`, `conversation_summary` | first three: their surfaces; reflection/summary none |
| Life & world | `schedule_generation`, `schedule_replan`, `wardrobe_preparation`, `virtual_activity_result`, `world_event_generation`, `npc_response`, `diary_material`, `diary_expression` (text) | none |
| Goals | `goal_planner`, `goal_evaluation` | private planner / evaluation tools |
| Media & visual | `media_prompt` (text), `media_quality`, `visual_identity_vision`, `visual_identity_patch`, `visual_identity` | `visual_identity` only |
| Studio | `studio_assistant`, `studio_text_preview` (text) | none |

- `takeover_judge`/`takeover_reply` are registered but currently have no
  production caller (planned pre-publication takeover check, T-291 — see
  [Persona layer](persona-layer-contract.md)). `persistent_switch` runs only for
  Owner-requested switches.
- `reply_action_check` also serves the direct-media delivery check and chat tool
  preselection schemas (`formalAgentForSchema`).
- Each typed task owns its prompt, context assembly, model role, Tool
  selection and final decoder. Different runs never share mutable prompt,
  trace, result or task state; persisted context is read through owning
  business interfaces.

## 2. Ownership of meaning

| Concern | Owner | Rule |
| --- | --- | --- |
| Actor, resource, event and time facts | Core | Read authoritative data; the model never invents identifiers |
| Intent, social meaning, appraisal, task decisions | LLM | Bounded semantic output with valid evidence refs |
| Tool execution | Native ToolCalls | No prose/reasoning/final-JSON execution protocol |
| PAD, momentum, drives, relationship numbers | Core policy | Validate semantics, compute bounded deltas, record revision and provenance |
| Authorization, schema, CAS, transactions | Core services | Never delegated to the model |
| Durable scheduling, external media | Workflows | Stable task IDs, bounded retry/cancel, real task/asset state |

- Forbidden semantic implementations: regex/keyword/sentiment dictionaries,
  emoji tables, prose-derived memories or personality, synthetic neutral
  appraisals, or fixed phrase thresholds replacing model decisions. Schema
  checks, time expiry/decay, ownership and CAS remain server work.
- No appraisal → no fabricated state revision. A present but malformed
  appraisal is an error. A Tool-only run performs no invented transition.
- Direct private replies (T-386): the appraisal comes from System One's turn
  reading of the reply (feeling direction and strength, relationship impact,
  related active Goal — [System One](system-one-decision-contract.md)
  `reply.*`), mapped by a fixed Core table; the model is not asked for the
  nine numbers. A judged `closer` / `distant` exchange revises the
  relationship with the speaker in the reply transaction: fixed step 0.03 on
  familiarity/trust/affection (`distant`: trust/affection down), trend
  `improving` / `declining`, a `relationship_revisions` row with the turn's
  source fact as evidence. A missing row is created; missing metric keys are
  filled first from the baseline.
- Relationship baseline (`relationshipBaselineMetrics`): Human/Fluctlight
  familiarity 0.3, trust 0.5, affection 0.5; NPC 0.1 / 0.4 / 0.4. New NPC rows
  from world encounters and initialization rows without numbers start from
  it, and an idempotent migration fills rows stored with empty metrics as an
  audited revision. Reflection and Owner edits keep their own rules.
- Numeric transitions: PAD, numeric momentum/trend and momentum components are
  in `-1..1`; mood, regulation, drive and conflict pressure in `0..1`. Lazy
  decay plus one validated assessment form one audited revision with
  requested/applied deltas and policy identity. Non-finite values, stale
  State/AffectProfile revision, foreign evidence or unsupported policy fail
  closed. Model drive signals carry refs, direction and bounded
  strength/confidence; Core computes the numbers.
- Claims use bounded kind/content/confidence/evidence refs. Unsupported or
  repeated self-claims never become durable Memory or raise confidence.
- Actor identity is explicit: transport `role=user` is not an authorization
  actor. Owner, speaking/subject Actor and Fluctlight are distinct;
  profile-scoped effects stay attributed to the actual acting profile.
- Authority order for life facts: confirmed Event > inferred Event > accepted
  Schedule > pending; Presence overlays only subject presence/current task.
  Core Persona identity is a hard constraint; Developing Self is
  evidence-backed soft context ([Persona layer](persona-layer-contract.md)).
- Semantic summaries stay bounded; hidden reasoning, credentials and raw
  Provider details never enter public DTOs.

## 3. Provider-facing context

- Provider-facing opaque refs are filtered by surface and frozen
  `ContextReferenceKind`. Ordinary Conversation/Takeover context keeps Memory /
  Active Memory targets and one Life Context causal anchor; nested Scene /
  Schedule / Schedule Item / Presence refs stay Core-side unless the surface
  admits those kinds. A valid ref of the wrong kind is invalid for another field.
- Conversation, Takeover, WakeUp, Daily Review and Native Cognition render
  Memory, Active Memory, Life Context and Appearance refs as deterministic short
  aliases. One run restores aliases in Tool arguments and the final output
  before validation; refs exposed by Tool results/refresh extend that run's
  mapping. Unknown aliases fail closed. Projections, receipts and persisted
  decisions keep full refs.
- `current_state.data.life_context` (scene/activity/location) belongs only to
  `actor_self`. `current_speaker` and `[sender=actor_user]` label the Human's
  statements and never relocate the Fluctlight. A Human saying "我回家了" does
  not authorize `scene_event`; only a committed Tool result changes
  `actor_self` Life Context. The Human's location comes only from attributed
  message or authorized memory evidence, never keyword guessing or Presence.
- `compactRecentActionOutcomesForSurface`: on Conversation/WakeUp/Takeover,
  drop completed `affect_event` once inner state reflects it, completed
  `conversation.reply` once published history contains it, and empty
  aggregates; a newer success suppresses older failures of the same capability;
  repeated failed `(capability, error_code)` keeps the newest; pending/accepted
  external work stays, with occurrence time. Other surfaces keep their own
  evidence policy.
- Model-facing `conversation.reply` receipts omit already-visible text, target
  storage ref and replay marker; `affect_event` receipts omit event ID/revision
  and refreshed label/intensity. Full native ToolCall/ToolResult and Core
  receipts stay intact. During one continuation, a published reply is excluded
  from the outbound Recent view only when the in-memory trace holds its
  completed reply result with that exact message ID; a fresh retry has an empty
  trace and must see the committed reply.
- Appearance keeps the safe ref, current wearing state, known body values,
  explicit `cleared` and bounded worn-item description; it omits `unknown`
  fields, revision/capture metadata and transport IDs. Zero-pressure built-in
  drives are omitted; non-zero built-ins use short label/pressure; custom
  drives may keep their description.
- Core Persona serialization: see [Persona layer](persona-layer-contract.md).
  No input token caps: see [Prompt composition](prompt-composition-contract.md).

## 4. Reflection and final semantic projection

```go
ProcessReflection(ctx, fluctlightID, correlationID)
CompileReflectionPlan(proposal, evolutionContext, policy, now)
ApplyReflectionPlan(state, plan, appliers)
```

`ReflectionProposalV2` carries summary, memory candidates, relationship
observations, goals/intentions, emotional summary/recalibration, drives,
preferences/triggers, Developing Self and personality/behaviour-policy
candidates. Reflection's tool set is empty; it still uses the formal runtime.

- The proposal stays closed: an unknown top-level key, a wrong container or a
  bad header fails the run. Candidates are judged one by one
  (`reflection_isolation.go`): an item that fails its item schema or whose
  refs do not decode is dropped at the final-output gate
  (`dropInvalidCandidateItems`, Reflection only — other contracts stay
  all-or-nothing); a malformed, foreign-ref, foreign-evidence or overlapping
  candidate is `rejected` with its own reason code. If every candidate item is
  invalid the run fails; it never becomes a successful no-change. Core owns the
  protocol header: it overwrites `schema_version` with
  `fluctlight.reflection-proposal.v2` and fills a blank `summary` with
  `no_change` before strict decoding.
- Evidence may be original observations, authoritative appraisal, allowlisted
  ActionOutcome facts and authorized Memory refs. Assistant prose, rejected
  candidate text and raw runtime payloads are not learning evidence. Fact IDs
  and `sequence:N` aliases for the same fact count once.
- Resolve target/merge/relationship refs through the authorized context index;
  Core owns IDs, expected revisions, profile/conversation scope, numeric
  changes, provenance, idempotency and embedding intents. Unknown or
  conflicting conversation evidence never becomes global Memory; slow fields
  need corroboration and stay auditable/rollbackable.
- Domain appliers and the claimed watermark share one transaction; the
  watermark is updated by CAS exactly once. Zero affected rows rolls back the
  whole reflection including candidate mutations; never insert a fallback
  watermark.
- Inside that transaction each accepted candidate applies in its own
  savepoint. A target that moved on (stale revision, closed goal) rejects that
  candidate only; the affect profile applies as one group, persona overlays
  and their compiled working persona as another. Only a broken
  transaction/savepoint or cancellation fails the whole reflection.
- The evidence window is a snapshot of processed facts. Turns settled while
  the model thinks (new facts, inner-state revisions) belong to the next window
  and do not invalidate this one; facts the snapshot used must still be live
  (facts added since are ignored). A relationship observation is a bounded
  relative step and rebases onto the live relationship row.
- A rejected unexecuted candidate creates no fact. A committed Tool result is a
  fact even if the Agent later rejects a different proposal.
- Final conversation projection keeps speaker/reply attribution, claims,
  relationship observations and follow-up scheduling; it never replays Tools
  or re-publishes text a reply Tool delivered.

### Reflection scheduling

- Reflection is one pending task per instance, due 30 minutes
  (`reflectionQuietPeriod`) after the latest actual chat publication, or at
  once when `reflectionTurnThreshold` (12) `conversation.turn` facts sit past
  the watermark and no Reflection is running (`trigger:
  conversation_turn_count`), so continuous chat still reflects. Distinct
  chat epochs get distinct intent/workflow/cancellation IDs; replaying a
  completed epoch never reopens it. The due time is the persisted last-chat
  time + 30 min, not model completion time; genuine external results may
  coalesce into the pending task but cannot make it due earlier.
- Reflection scans past periodic/no-op/inspection facts to find real
  unreflected evidence (bounded at 20 real items). Noise-only windows advance
  the claimed watermark by CAS without a model call (cancellation still guards
  it). A silent WakeUp creates no Reflection task.
- New cognition enqueue atomically supersedes queued/running WakeUp of the
  same instance (`supersedeLifecycleForCognitionTx`); Provider markers and
  Temporal cancellation stop execution and final settlement rejects superseded
  identities. Reflection is not preempted by cognition: it does not start
  while cognition is active (dispatcher gate), and once running it finishes
  its window. An explicit Reflection cancellation marker still stops it.
  Lifecycle-before-Life is the shared lock order for
  mutating Tools, native enqueue, user publication and background settlement.
- WakeUp clocks, Redis due hints and intervals are owned by
  [Autonomy](fluctlight-autonomy-contract.md). Goal evidence judgment is owned by
  [Goal evaluation](goal-evaluation-contract.md); Reflection owns
  memory/relationship/self learning only.

## 5. Error matrix

| Condition | Result |
| --- | --- |
| Required model unavailable / invalid final schema | Failed run; no synthesized reply or appraisal |
| Tool committed before that failure | Receipt/resource preserved; no whole-run re-execution |
| Raw numeric delta or foreign evidence | Reject proposal before applying numbers |
| User reports their own location | Attributed to `actor_user`; no Fluctlight `scene_event` |
| Completed affect/reply outcome already reflected | Omitted from model view; Core audit row kept |
| Body field `unknown` / `cleared` | Omit / keep explicit cleared marker |
| Malformed proposal header/container, all candidates invalid, watermark CAS miss | Reflection rolled back; watermark unchanged |
| One malformed / foreign / stale candidate | That candidate `rejected` with a reason code; the rest and the watermark commit |
| Only periodic/inspection history | No model call; watermark advanced |
| New cognition during a Reflection Provider request | Reflection continues and commits its snapshot window; the new fact is next window's |
| 12 unreflected turns without a 30-minute pause | Reflection due now |
| Later reflection/projection failure | Never rewrites an earlier independent Tool receipt |

Wrong: `if strings.Contains(text, "抱歉") { trust += 0.1 }`, a default appraisal on
Provider error, or learning a Memory from assistant prose. Correct: validate
model semantics and evidence, compute the bounded policy transition, commit
through the owning service.

## Related

- [Structured turn](structured-turn-contract.md) · [Persona layer](persona-layer-contract.md)
- [Autonomy](fluctlight-autonomy-contract.md) · [Goal evaluation](goal-evaluation-contract.md)
- [Memory](fluctlight-memory-contract.md) · [Prompt composition](prompt-composition-contract.md)
