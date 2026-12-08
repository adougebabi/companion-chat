---
paths:
    - apps/core-go/internal/core/memory_corrected_derived_test.go
    - apps/core-go/internal/core/memory_correction_conversation_integration_test.go
    - apps/core-go/internal/core/memory_correction_inflight_reply_test.go
    - apps/core-go/internal/core/memory_correction_lock_order_integration_test.go
    - apps/core-go/internal/core/memory_correction_summary_fence.go
    - apps/core-go/internal/core/memory_correction_summary_fence_test.go
    - apps/core-go/internal/core/memory_embedding.go
    - apps/core-go/internal/core/memory_embedding_model_snapshot.go
    - apps/core-go/internal/core/memory_embedding_model_snapshot_integration_test.go
    - apps/core-go/internal/core/memory_episode_invalidation.go
    - apps/core-go/internal/core/memory_intelligence.go
    - apps/core-go/internal/core/memory_intelligence_test.go
    - apps/core-go/internal/core/memory_legacy_quarantine_integration_test.go
    - apps/core-go/internal/core/memory_lifecycle.go
    - apps/core-go/internal/core/memory_lifecycle_test.go
    - apps/core-go/internal/core/memory_management.go
    - apps/core-go/internal/core/memory_management_test.go
    - apps/core-go/internal/core/memory_overlay_source_integration_test.go
    - apps/core-go/internal/core/memory_profile_correction_integration_test.go
    - apps/core-go/internal/core/memory_provenance.go
    - apps/core-go/internal/core/memory_provenance_test.go
    - apps/core-go/internal/core/memory_recall_capability.go
    - apps/core-go/internal/core/memory_recall_capability_test.go
    - apps/core-go/internal/core/memory_recall_speaker_integration_test.go
    - apps/core-go/internal/core/memory_retrieval.go
    - apps/core-go/internal/core/memory_retrieval_test.go
    - apps/core-go/internal/core/memory_sediment_retrieval_test.go
    - apps/core-go/internal/core/memory_service.go
    - apps/core-go/internal/core/memory_service_test.go
    - apps/core-go/internal/core/memory_target_resolution.go
    - apps/core-go/internal/core/memory_ticket_correction_integration_test.go
    - apps/core-go/internal/core/active_memory.go
    - apps/core-go/internal/core/active_memory_lifecycle.go
    - apps/core-go/internal/core/active_memory_test.go
    - apps/core-go/internal/core/active_memory_tool_test.go
    - apps/core-go/internal/core/reflection_memory.go
    - apps/core-go/internal/core/reflection_memory_dependencies.go
    - apps/core-go/internal/core/reflection_memory_test.go
    - apps/core-go/internal/core/resident_memory.go
    - apps/core-go/internal/core/working_memory.go
    - apps/core-go/internal/core/raw_history.go
    - apps/core-go/internal/core/conversation_summary.go
    - apps/core-go/internal/core/conversation_segment.go
    - apps/core-go/internal/core/conversation_segment_generation_integration_test.go
    - apps/core-go/internal/core/conversation_segment_model_snapshot.go
    - apps/core-go/internal/core/conversation_segment_model_snapshot_integration_test.go
    - apps/core-go/internal/core/conversation_segment_test.go
    - apps/core-go/internal/core/conversation_daily_memory.go
    - apps/core-go/internal/core/shared_experiences.go
    - apps/core-go/internal/conversation
---

# Fluctlight Memory Contract

PostgreSQL rows are the only authority. pgvector and full-text indexes are
retrieval mechanisms, summaries are rebuildable projections, and Working Memory
and the prompt are read models. Prompt assembly and the no-token-cap rule:
[Prompt composition](prompt-composition-contract.md).

## Layers

| Layer | Storage | Writer |
| --- | --- | --- |
| Raw History | `conversation_messages`, `cognition_inbox`, `cognition_action_outcomes` (no copied table) | owning domain paths |
| Durable Memory | `memories`, revisions, governance, `memory_source_links`, `memory_embeddings` | `applyMemoryCommandTx` only |
| Active Memory | `active_memories`, `active_memory_revisions`, `active_memory_commands` | `applyActiveMemoryCommandTx` only |
| Summary / segments | `conversation_summaries` | `conversation_summary.go` / segment settlement only |
| Daily episode link | `conversation_daily_memories` | legacy daily-memory settlement (retired) |
| Resident snapshot | `resident_memory_snapshots` | source transactions |
| Working Memory | in-memory | `ResolveWorkingMemory` (no SQL, no LLM) |

## Durable Memory

- Types: `episodic | semantic | relationship | autobiographical`. Fields:
  owner, content, actor/conversation/event/evidence refs, confidence,
  importance, emotional significance, visibility scope, status, revision, times.
- Operations: `create | confirm | revise | merge | supersede | deprecate |
  forget | rollback`. Reflection may propose the first six through the closed
  `MemoryCandidateV2` (op-specific `target_ref`/`merge_refs`, semantic fields,
  `evidence_refs`, `semantic_reason`); Owner APIs compile `forget` and
  lineage `rollback` inside Core.
- Parent row, immutable full-snapshot revision, governance, embedding intent,
  Tool receipt and outbox share one short transaction
  ([Persistence](fluctlight-persistence-contract.md)). Interactive Tools go
  through `App.ExecuteTool`.
- `memory_event` records what should be remembered later: what someone said
  that matters later, promises, facts about the character itself, or a
  correction. Small talk and retellings of the conversation are not Memory;
  a reply never requires a memory write — segment settlement sediments lasting
  memories from the conversation anyway (see Conversation segments).
- `memory_event` Provider arguments are only `type`, `content`, `confidence`,
  `importance`, optional `emotional_significance` (missing → 0). Owner,
  profile, conversation, evidence, visibility, time and idempotency are frozen
  by Core into `memory_plan`; replay never rebuilds them from arguments.
- Exact duplicate create → `no_change`. Canonical key = type, trimmed content,
  conversation, visibility, sorted Actor refs, sorted Event refs. Similarity
  never triggers an inferred merge.
- Targets are opaque, scoped, revision-bound refs from the exact
  Provider-visible projection or a scoped `memory.recall` result. Native
  Tools pass the frozen context snapshot into `ExecuteTool`; never rebuild a
  snapshot-only ref from a fresh resolver or guess a target from text.
  Mutation re-checks owner, conversation, status and revision.
- Owner rollback appends compensation revisions; a related row that evolved
  after the compensated operation causes a conflict, never a lost update.
- Reflection derives conversation scope from every cited ref; conflicting or
  unknown scope fails instead of becoming global. `autonomy.result` evidence
  drops visible assistant prose, raw expected/observed payloads and runtime IDs
  before the model call.
- One canonical fact row per shared Memory; optional
  `personality_perspectives` holds at most one validated interpretation per
  declared profile, and retrieval shows only the active profile's.

### Provenance

- Each revision binds accepted source refs to kind, ID, revision or
  fingerprint and time in `memory_source_links`, validated in the write
  transaction. Memory/Outcome refs must reach live original evidence without
  cycles. Lost support → `partial`; no live support → excluded from
  retrieval, embedding and Resident. Unrecoverable historical refs stay
  `legacy_unknown`.
- Reflection and Active commands freeze source fingerprints before the model
  call and reject stale candidates at settlement.
- An explicit correction replaces the current revision's evidence; history
  keeps the old evidence. Correcting a derived Memory invalidates the dependent
  episode without re-summarizing unchanged raw text.

### Embeddings

- Tuple `(memory_id, memory_revision, model_id)`; revision 0 is exact. The
  frozen endpoint/model binding must match the intent
  (`memory_embedding_assignment_conflict` otherwise). `pending|failed → ready`
  updates the same row; ready is never downgraded.
- The Memory must be active at read and settlement; a revision/status change
  during Provider I/O makes the tuple stale. Content changes create a new
  revision and stale old embeddings; re-embedding touches only the index row.
- Embedding failure never invalidates Memory; it stays retrievable through
  metadata/FTS. Retry policy: [Workflow](fluctlight-workflow-contract.md).
- Embedding cache changes never bump context generation.

## Retrieval

- `retrieveMemoryWithPlan(ctx, authorizationActorID, fluctlightID,
  MemoryQueryPlan)`: plan has operation, authorization actor, viewer set,
  conversation scope `exact | allowed_set | global_only`, active profile,
  types, bounded typed cues, limits and mode `salience_recent |
  lexical_salience | semantic_hybrid`.
- Owner, status, type, visibility, viewer Actor and conversation filters run in
  SQL **before** candidate limits, FTS or vector lookup; vector similarity is
  computed only for authorized IDs and re-checks revision. Empty conversation
  scope is never a wildcard.
- `semantic_hybrid` has two candidate paths merged by ID: the lexical/salience
  query, and vector recall — the owner's nearest current ready vectors (same
  model and dimensions, up to 20, IDs only) read back through the same
  authorized query before any content is used (`vector_recall` in the trace).
  A memory that shares no words with the query can therefore be found.
- Score = importance + 0.5·emotional + 0.25·confidence + recency
  − partial-source penalty + lexical + vector. Lexical (FTS rank plus matched
  query tokens, full at 3 tokens) is capped at 1.0; vector is
  2.0 × max(0, cosine similarity). Repeating the query's words cannot outrank a
  memory that means the same thing.
- FTS is lexical candidate retrieval only. Vectors compare only the same model
  and dimensions. Exact vector search is the default; HNSW needs a recorded
  benchmark (dataset size, latency, recall, filter behaviour, NAS cost).
- Internal cues (scene, goal, outcome, reflection, capability) are local-only
  unless a field-level egress policy sets `AllowEmbedding`; then the trace says
  `lexical_salience`, never a false hybrid claim.
- Automatic retrieval: at most 32 typed cues per operation; duplicate lexical
  tokens count once; no token-based exclusion.
- `memory.recall/v1` (`{intent: string[1..1000]}`, explicit authorized
  `memory_scope`) runs a fresh query over Active, Long-term, authorized older
  messages and Summary; returns at most 12 whole, deduplicated items with
  opaque refs and semantic fields only. No writes, no workflow intent.
- Model context gets opaque `ref`, bounded semantic fields, creation time and
  the active profile's interpretation. Raw IDs, revisions, evidence IDs,
  profile ID, provenance, visibility and embedding metadata stay in Core.

## Active Memory

- Kinds `future_event | commitment | temporary_context`; operations `create |
  confirm | revise | complete | expire | supersede`; statuses `active |
  completed | expired | superseded`. Distinct from `memories.status='active'`.
- Reads require owner, conversation scope, `active`, reached `valid_from` and
  future `valid_until`, so expiry hides an item before cleanup appends
  `expire`.
- Every create supplies `original_time_expression` and `time_precision`;
  `future_event` also needs non-unknown precision and `valid_until`. `unknown`
  precision has no invented bounds; zone and offset must agree; ranges must not
  be reversed. `valid_from` is relevance start, not event start.
- Explicit business evidence IDs are accepted without an inbox row. Mutations
  replay committed receipts; queries re-run.
- Completion/expiry never auto-promotes to durable Memory; Reflection decides.

## Conversation segments

- Accepted user messages and assistant publication maintain one
  `conversation.segment` intent due 10 minutes after the latest accepted user
  message. Payload binds conversation, source range/refs/digest, user idle
  epoch, frozen timezone and local date. A newer window supersedes an older
  pending/started intent.
- A window ends at a complete assistant turn, targets ~6000 estimated tokens,
  holds at most 40 messages, and never spans two user-start local dates (a turn
  belongs to its user message's date even if the reply crosses midnight).
- A new local-day user message immediately seals the previous day's completed
  window as `day_rollover`, anchored to its own source/date.
- Generation takes the per-owner `conversation_summary` logical lease, then
  re-reads status and idle epoch before model I/O, and again under the
  conversation lock at settlement (contiguous raw, ordered `message:<id>`
  refs, digest). Concurrent duplicates produce one generation; completed
  settlement replays without a second revision. Superseded Activities write
  nothing.
- Core stores source `started_at`/`ended_at`, timezone and local date; the model
  supplies only summary, ending state, open threads, core events and
  `memories` (`conversation-segment.v2`).
- Segment memories: up to 6 lasting things the segment is worth remembering
  (what the user shared about themselves, the character's own experience,
  meaningful changes between them; not small talk, jokes, hypotheticals or
  promises, which have their own record). Settlement writes each as a
  `create` through `applyMemoryCommandTx` in the same transaction, sourced
  from `conversation_summary:<summary id>` (frozen revision and fingerprint, so
  raw correction invalidates them with the segment), conversation-scoped,
  `private`, confidence 0.8, embedding enqueued by the lifecycle. An invalid
  item is skipped in its own savepoint and never blocks the segment. Context
  uses source times, never `completed_at`. Old summaries are never segment
  input. Settlement enqueues the next uncovered window if quiet backlog remains.
- Daily episodic Memory is retired. Segment settlement no longer enqueues
  `conversation.daily_memory`; an intent queued earlier completes with
  `last_error=conversation_daily_memory_retired` and writes no Memory.
  Existing daily episodic Memories stay readable and retrievable. The legacy
  pipeline (one `episodic` Memory per conversation/local date via
  `applyMemoryCommandTx`, segments marked `consolidated`) remains only behind
  test enablement; do not build new behaviour on it.
- Raw correction invalidates dependent summaries (and any legacy daily
  provenance); the segment regenerates.
- Failed segment/daily intents requeue after 5 minutes, 30 minutes after five
  failures, keeping `last_error`. Reopened intents are not closed or postponed
  because an older run with the same workflow ID finished.
- Legacy `conversation.summary` intents (24-message reserve, 20-turn/6000-token
  chunks) exist only for replay of old histories; a late legacy Activity
  cannot replace a segment for the same window.
- No memory is generated just to raise a UI count.

## Shared experiences

- Conversations reach the chat and the Owner as shared experiences, not as
  Memory. One shared experience = one `active` or `consolidated` segment of a
  conversation with both the character and the Owner, whose raw window still
  matches its refs/digest and has no corrected Memory source.
- The direct chat main turn and fact-only chat surfaces put the newest ones in
  the runtime fact `shared_experiences`, rendered as 「共同经历」 (time,
  summary, ending state, open threads), oldest first. Segments of the current
  conversation that reach the verbatim recent window are skipped. The rolling
  runtime summary is rendered as 「这个对话的概要」. Communication never proves
  physical co-presence. The current fixed count/rune budget on this section is
  app-level-cap residue tracked by T-282, not a rule.
- Owner reads (list/detail endpoints):
  [Owner schedule and story](owner-schedule-story-contract.md).

## Runtime cumulative summary

- One cumulative summary per conversation replaces covered runtime history in
  the prompt (`runtime_summary.go`): the newest 4 messages stay verbatim, a
  batch holds at most 40 messages / ~6000 estimated tokens and ends at a closed
  assistant boundary. Input = previous summary + frozen source range + Actor
  corrections; the cursor and revision commit atomically after source/fact
  CAS, and a failure advances neither. Raw history is never changed.
- Setting `product.summary`: `interval_seconds` 300..600 (default 300),
  `max_runes` 512..4096 (default 2048). The rune bound is an output-length
  setting for the summary text, not a model-input cap. No-thinking is
  requested; whether the Provider honours it is unverified.
- Historic episodes remain reachable by explicit recall, not by cumulative
  injection.

## Working Memory and Resident snapshot

- Prompt assembly reads up to 200 recent raw messages as candidates. Selected
  summaries keep source refs as internal provenance only. The final selector
  drops a raw turn only when a **selected** summary (or a selected daily
  episodic Memory via its live links) fully covers it; partial coverage keeps
  the whole turn; unselected/invalidated summaries leave raw available.
- Working Memory preserves whole fragments/turns and chronology; it may dedupe
  exact duplicates with identical source sets only. Current input is excluded
  by persisted identity, never by text match. Raw reader: default 50, max 200,
  source re-read max 64.
- `resident_memory_snapshots` publishes a whole generation from live long-term
  relationship/autobiographical Memory and unfinished global Active
  commitments in the source transaction; an unchanged digest does not advance
  it. Prompts filter it by speaker/scope; other items stay reachable through
  `memory.recall`.

## Error matrix

| Condition | Result |
| --- | --- |
| Invalid owner/evidence/Actor scope | Reject; no embedding intent. |
| Provider supplies IDs/revision/visibility/provenance/idempotency | Closed-schema rejection; watermark unchanged. |
| Foreign/stale/overlapping/cross-conversation target ref | Reject, no mutation. |
| Query without authorized scope | Reject; no FTS/vector. |
| Forgotten/superseded Memory still indexed | Filtered by status; never in prompt. |
| Segment source gap / changed digest / wrong author | Reject settlement; raw kept, intent retryable. |

## Tests

`internal/core/*memory*_test.go`, `conversation_segment_test.go`,
`conversation_daily_*_test.go`, `working_memory` tests and
`internal/workflow/conversation_daily_recovery_test.go`; PostgreSQL-backed
cases need a disposable database.

## Related

- [Prompt composition](prompt-composition-contract.md), [Persistence](fluctlight-persistence-contract.md)
- [Workflow](fluctlight-workflow-contract.md), [Structured turn](structured-turn-contract.md)
