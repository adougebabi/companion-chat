---
paths:
    - apps/core-go/internal/core/reply_expression.go
    - apps/core-go/internal/core/reply_context.go
    - apps/core-go/internal/core/reply_style.go
    - apps/core-go/internal/core/reply_output_quality.go
    - apps/core-go/internal/core/reply_image_request.go
    - apps/core-go/internal/core/reply_detail_query.go
    - apps/core-go/internal/core/fact_only_context_views.go
    - apps/core-go/internal/core/fact_only_history.go
    - apps/core-go/internal/core/fact_only_facts.go
    - apps/core-go/internal/core/fact_only_reply_facts.go
    - apps/core-go/internal/core/fact_only_actor_wire.go
    - apps/core-go/internal/core/fact_only_cognition_protocol.go
---

# Reply Expression Contract

What the independent Writer (`conversation_reply` Agent) sees and is told:
frozen expression protocol versions, the private fact views it reads, and the
single pre-publication style/quality repair. Publication, drafts, media
continuation and failure policy are in [Reply publication](reply-publication-contract.md).

## 1. Expression versions

```text
conversation.reply.expression_version: fact-only-reply.v8 (default) | v7 | v6 | v5 | v4
binding_snapshot.reply_contract = {version, protocol_hash, view_version, medium_version}
```

- New runs default to `fact-only-reply.v8` (`factOnlyReplyPromptVersion`,
  `reply_context.go`). v5–v8 are text-chat protocols
  (`view_version=private-reply-view.v1`, `medium_version=text-chat.v1`); v4 is
  the pre-text-chat protocol (`private-reply-view.legacy`/`unspecified.legacy`).
  Unknown/blank/null versions reject the settings patch.
- Every version's protocol bytes and hash are **frozen**. Never edit an existing
  version's text; add a new version and change the default. A durable draft
  stores its `reply_contract`; restore uses that contract, and a recomputed
  hash that differs fails `reply_expression_snapshot_mismatch` — never silently
  substitute the current version. A draft without `reply_contract` restores as
  v4.
- Native tool definitions and the private registry use the same frozen
  version (e.g. the `reply.image.request` description differs per version).
- What each current version says, in short:
  - **v8** (default): speak as the character in a chat app — not a narrator;
    optional full-width （） action notes; no third-person scenes; chatting does
    not mean co-presence; facts and operation results come from trusted state
    and real Tool results; keep Goals and their completion conditions; use the
    native image tool for photos/selfies, never fake attachments; use
    `persona.detail` for appearance details.
  - **v7**: v6 plus the image paragraph that also allows the character to share
    an image on its own initiative (calls `reply.image.request` with `intent`).
  - **v6**: v5 plus the identity rule (never claim to be an AI/assistant, also
    for blank-slate characters).
  - **v5**: first text-chat protocol; images only when explicitly requested.
- The composer supplies the single `# 运行协议` heading. Task-specific rules
  (e.g. the proactive rule below) are separate operation rules and never alter
  frozen protocol bytes or hashes.

## 2. What the Writer sees

- Writer uses `ResolveWorkingMemory` → `AssemblePromptContext` like cognition,
  without input/output caps ([Prompt composition](prompt-composition-contract.md)).
  Persisted runtime summaries are reused without another model call; selected
  source coverage removes only whole covered optional turns. Required Goal and
  current input and the two newest whole history groups are always kept; older
  turns are optional candidates.
- Persona: the compiled `portrait_text` verbatim with an interpretation
  boundary ([Persona layer](persona-layer-contract.md)); selection/provenance
  envelope fields are stripped. Hashes stay in Owner diagnostics.
- Private fact views (`factOnlyContextFacts`, `factOnlyHistory`,
  `factOnlyMemoryCandidates`) are call-local read models from ContextProjection:
  - Actor maps use `actor_id`; self, effective profile and recipient stay
    separate; profile/recipient visibility applies before Goals and
    relationships are projected.
  - Goals keep original intent, motivation, criteria, status and real deadline.
    `next_step`/strategy/wait/blocker prose and `dependency_snapshot` advice
    never reach the Writer.
  - Now comes from `as_of`/Clock; history keeps original role/text/order and
    sender timestamps with frozen zone/offset, with metadata marking
    `past_message_verbatim` as not current-event proof and past style as not a
    format rule. Unproven Markdown time headings stay text.
  - Consecutive replies are grouped with their triggering user input; a window
    starting with an assistant message may backfill only the real
    same-conversation, same-`source_fact_id` user message
    (`backfillFactOnlyHistory`), marking possible gaps — never a fabricated user.
  - `verified`/source validity prove liveness, not entailment; epistemic kind,
    actors, time/scope and uncertainty are kept; same source with distinct
    claims stays unresolved. No fuzzy merges or regex deletion.
  - Only typed statement/outcome additions plus draft-owned media/candidate and
    current action facts are admitted; parent reasoning, final text and
    arbitrary fact kinds stay out.
- Medium: private entry projects `text_chat`. Only current `co_located` facts
  may state same/different place (with source/time); online contact, meeting
  plans and relationship background never imply co-presence.
- Appearance: when the scoped `persona.detail` query is installed, unrelated
  appearance is omitted and fetched on demand; authoritative current
  `wearing_state`/`worn_items` are always kept. In tool-free adjustment/repair
  phases the necessary appearance stays inline.
- Proactive (authorized WakeUp) replies: there is no new user message. A
  task-specific system rule identifies the proactive message, and the current
  input is structured JSON (`kind=proactive_private_message`,
  `has_new_user_message=false`), not a fake user turn. A past user message equal
  to that JSON stays eligible history.
- Any added metadata must be asserted in the final physical request, not only
  in builder output.

## 3. Single style / quality repair

- `diagnoseReplyStyle` flags `high_confidence_narration` only from multiple
  signals (self-named narrator opening, repeated third-person narration
  interleaved with quoted speech across paragraphs); proactive replies also flag
  an internal-state appendix, a first-person AI identity claim, the character's
  own short third-person scene, or unquoted statements about following the
  reply protocol/persona. A name, pronoun, quote, action word, long answer or
  refusal alone never triggers; ambiguous shapes are `observe_only`; requested
  creative writing, quoted speech and ordinary discussion of AI/stories are not
  rewritten. This is a style detector, not a truth or personality judge.
- A flagged candidate gets **at most one** repair before publication: same
  frozen Writer model and facts, zero Tools, the candidate passed as private
  data (never history), frozen media requests kept as `requested_not_generated`.
  The repair quota is claimed by one conditional SQL update on the draft
  (owner, active lease, status, unclaimed flag) —
  `binding_snapshot.style_repair_claimed`, never an in-memory flag or
  `resume_attempts`.
- Failures: claim unavailable/lease lost/DB error →
  `reply_style_repair_unavailable`; repair 503/OOM/timeout, media requests in
  the repair, or narration remaining → `reply_style_repair_failed`. No second
  repair, no regenerated first draft, no whole-Writer retry; style/OOM
  classification runs before transient-retry handling. The faulty candidate is
  never published.
- An isolated unexpected-script suffix (e.g. a short foreign-script tail on
  Chinese prose) gets one same-model tool-free correction; names/quotes from
  authoritative input, explicit language requests, emoji and genuine
  multilingual text are untouched. Repeated failure →
  `reply_quality_repair_failed`, returned before format correction.
- `ReplyDraft.style`/`candidates` keep first, repair and final text plus raw
  text, finish reason and error codes for diagnostics; candidates never become
  sent history or state evidence. Production and replay share
  `decodeReplyCompletion` (finish, native media, secret checks).
- Restored drafts keep their stored configuration, assignment, contract and
  quota; binding updates merge only effective assignment fields.

## 4. Error matrix

| Condition | Outcome |
| --- | --- |
| Stored protocol hash differs from version | `reply_expression_snapshot_mismatch` |
| Unknown/blank expression version in settings | Patch rejected |
| Quota claimed / lease lost / claim error | `reply_style_repair_unavailable` |
| Repair fails or narration remains | `reply_style_repair_failed`; nothing published |
| `finish_reason` not stop | `reply_generation_incomplete`, raw kept |
| JSON media request without native receipt | `reply_media_request_invalid` |
| Native args contain purpose/text/tone/unknown fields | Closed-schema rejection, no Writer I/O |
| Goal ref carries execution advice | Ref validated; advice not forwarded |

## Tests

`TestPrivateChat*`, `TestFactOnly*` view tests and `reply_output_quality_test.go`
compare the final serialized Writer request (protocol bytes, persona/history
hashes, installed tools) through real HTTP/SSE; durable quota and committed
repair settlement need disposable PostgreSQL. Controlled replays do not prove
real-model style — see [Quality guidelines](quality-guidelines.md).

## Related

- [Reply publication](reply-publication-contract.md) · [Persona layer](persona-layer-contract.md)
- [Prompt composition](prompt-composition-contract.md) · [Media capture plan](media-capture-plan-contract.md)
