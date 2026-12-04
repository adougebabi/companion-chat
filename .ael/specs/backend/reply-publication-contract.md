---
paths:
    - apps/core-go/internal/core/private_reply_run.go
    - apps/core-go/internal/core/direct_expression_use_test.go
    - apps/core-go/internal/core/direct_image_reply.go
    - apps/core-go/internal/core/direct_influence_recovery.go
    - apps/core-go/internal/core/direct_influence_recovery_test.go
    - apps/core-go/internal/core/direct_main_reply.go
    - apps/core-go/internal/core/direct_main_reply_test.go
    - apps/core-go/internal/core/direct_media_claim_rejection.go
    - apps/core-go/internal/core/direct_media_delivery_check.go
    - apps/core-go/internal/core/direct_media_delivery_claim_test.go
    - apps/core-go/internal/core/direct_media_delivery_evidence.go
    - apps/core-go/internal/core/direct_media_delivery_evidence_test.go
    - apps/core-go/internal/core/direct_media_delivery_live_test.go
    - apps/core-go/internal/core/direct_photo_reply_test.go
    - apps/core-go/internal/core/direct_reply_decision_sanitize.go
    - apps/core-go/internal/core/direct_reply_decision_sanitize_test.go
    - apps/core-go/internal/core/direct_reply_retry.go
    - apps/core-go/internal/core/direct_reply_retry_test.go
    - apps/core-go/internal/core/direct_turn_model_snapshot.go
    - apps/core-go/internal/core/direct_turn_model_snapshot_integration_test.go
    - apps/core-go/internal/core/fact_only_reply_capability.go
    - apps/core-go/internal/core/fact_only_moment_capability.go
    - apps/core-go/internal/core/fact_only_request_phase.go
    - apps/core-go/internal/core/reply_continuation.go
    - apps/core-go/internal/core/reply_media.go
    - apps/core-go/internal/core/reply_body.go
    - apps/core-go/internal/core/reply_parts.go
    - apps/core-go/internal/core/reply_markdown.go
    - apps/core-go/internal/core/reply_provider.go
    - apps/core-go/internal/core/reply_failure_policy.go
    - apps/core-go/internal/core/reply_action_consistency.go
    - apps/core-go/internal/core/reply_vision_settings.go
    - apps/core-go/internal/core/reply_projection.go
    - apps/core-go/internal/core/tool_publication.go
    - apps/core-go/internal/core/conversation_candidate_preview.go
    - apps/core-go/internal/migrations/fact_only_reply.go
---

# Reply Publication Contract

How a private conversation reply (and a fact-only Moment) becomes exactly one
committed message: reply modes, the independent Writer run, durable reply
drafts, media continuation, failure policy, action-consistency review and body
cleaning. What the Writer is told and how its style is repaired is in
[Reply expression](reply-expression-contract.md). The native loop and the
"reply ends the turn" phase rules are in [Structured turn](structured-turn-contract.md).

## 1. Settings and modes

`runtime_settings['conversation.reply']` (`ConversationReplySettings`), decoded
strictly (unknown fields rejected):

| Field | Default | Rule |
| --- | --- | --- |
| `mode` | `direct` | `direct` \| `fact_only` \| `legacy` |
| `expression_version` | `fact-only-reply.v8` | see [Reply expression](reply-expression-contract.md); blank/null rejects the patch |
| `timeout_seconds` | 300 | 1..3600; also the total turn budget ([Structured turn](structured-turn-contract.md) §6) |
| `retry_limit` | 1 | 0..2 physical transient retries |
| `max_action_handoffs` | 2 | 1..2 image handoffs per Writer run |
| `concurrency` | 1 | 1..8 |
| `temperature` / `top_p` | 0.8 / 0.9 | finite, `0..2` / `(0,1]` |

Token fields (`max_tokens`, `max_input_tokens`) are zeroed on decode — no
application token caps ([Prompt composition](prompt-composition-contract.md)).
The Writer uses the `conversation_reply` model role; there is no fixed
cognition-model/Writer-model split and no cross-model fallback topology.

- **direct** (default): the durable main conversation turn installs
  `directMainReplyCapability` (`conversation.reply`, version `direct-main.v1`).
  The conversation model sends the visible message as ordered `parts` and
  this turn's `decision` (`response_intent` required; other cognition fields
  optional) in one native call. Each part is `speech` (words actually sent; one
  chat bubble each), `action` (visible action/expression, no parentheses) or
  `thought` (inner voice the other person does not hear); at least one speech
  or action part. **Action is paused** (`replyActionOffered = false`, T-351):
  the schema offers only `speech` and `thought`, an action part (or （…）
  inside speech) is dropped, an action-only reply is rejected by the schema,
  and the direct main turn reads earlier assistant messages without their
  （…） actions (an action-only message is kept). Stored text and the browser
  are unchanged; fact-only and proactive replies are unaffected. The chat wire schema (`chatToolDefinition`) offers `parts` and a
  `decision` with only `response_intent`, matching the prompt and validation.
  Before validation, part and decision keys are cleaned of stray quotes,
  backslashes and punctuation; a part's text under its type key or `content`
  is moved to `text`; a decision string field wrapped in an object is
  unwrapped and decision fields that still do not fit are dropped.
  Core normalizes the parts, splits any （…） left inside
  speech, and stores **one canonical text** so history, memory and summaries
  keep reading a single string: speech as is (consecutive speech separated by
  a newline), action → （…）, thought → （心声：…）. A plain-text call is split
  by the same rules instead of being sent back to the model; malformed parts
  fail with `direct_reply_parts_invalid`. Line-leading model labels `speech:`,
  `action:` and `thought:` are normalized in private assistant publication.
  Replaying an equivalent labelled historical message reuses its original ID;
  the historical row remains untouched. User text is outside this conversion. The browser parses the canonical text
  back ([Chat page](../frontend/page-chat-contract.md)). Invalid optional decision fields are dropped and recorded
  (`reply.decision.sanitized`) rather than sending the model back; only Core
  projection scope/version faults fail (`direct_reply_decision_invalid`). The
  message, Tool receipt and complete turn settlement commit in **one**
  transaction (`SettleToolTx`). WakeUp, independent Tool calls and runs that
  resume an existing draft use the fact-only Writer path.
- **fact_only**: cognition decides; `conversation.reply` is replaced run-locally
  by the fact-only capability, which runs the independent Writer
  (`conversation_reply` Agent) and publishes its text.
- **legacy**: no Writer; `conversation.reply` keeps its plain text schema.

Direct-mode extras: optional expression-learning suggestions are frozen before
the first request and revalidated in the publication transaction (stale ones
are dropped, never block the reply). While a direct turn is claimed and nothing
is committed, streamed native `conversation.reply.text` may be cached for 3
minutes and shown to the browser as `candidate_preview` frames with
`status: unverified`; only that argument (scrubbed of secrets, complete UTF-8)
is eligible — never content, reasoning, final cognition or other Tool
arguments. A committed message always supersedes the preview; the preview never
counts as publication.

## 2. Writer run and logical identity

```text
withPrivateReplyRun(ctx, scope, input)      // freezes settings, assignment, immutable registry view
RunConversationReplyTask(ctx, ConversationReplyTaskInput)
factOnlyReplyCapability.Prepare             // generation outside the mutation transaction
ExecuteDirectTx                             // publication + receipt settlement
public.conversation_reply_drafts, conversation_messages.reply_metadata
```

- The native fact-only `conversation.reply` takes only closed optional fields
  (`evidence_refs`, `draft_ref`, `action_result_refs`, `topic_key`); empty
  arguments are valid. It never takes parent text, direction, tone, purpose or
  constraints. Publication purpose is Core-owned (`independent_persona_reply`).
- Registry definitions and implementations are cloned together into an
  immutable per-run view; never mutate `App.Capabilities` or change only a wire
  schema.
- Logical reply identity is `privateReplyLogicalKey` (inbound source or fixed
  run root, Fluctlight, conversation, authorization Actor) — never physical
  Tool position or a model hint. Durable generation leases fence concurrent and
  late candidate writes.
- Published replay comes first: a published draft replays the stored message
  without calling an (unavailable) model; prepared/cached recovery does not call
  the Writer again. Actual committed text returns to the parent; `completed`
  means visible output committed, not network delivery or Goal acceptance.
- The Writer child context isolates parent publication, System One, refresh and
  diagnostic state while keeping cancellation and source guards. Writer physical
  requests share the generated-model capacity through the existing queue.
- Optional `draft_ref`/evidence hints never revoke the current reply: a
  mismatching hint is ignored (`reconcileReplyDraftHint`, warning
  `reply_draft_hint_ignored`, `disposition=continue_canonical_draft`) and only
  Core's canonical draft is used; no raw pointer/body appears in the warning.
  Unreconcilable optional evidence hints are excluded with safe counts.
  `reply.evidence.reconciled` is logged before the generation lease. Action and
  target aliases and actual action ownership stay strictly checked.
- Evidence refs must match the exact offered scope/entity/revision/snapshot and
  live authority before a generation lease. A correctable input rejection never
  marks a candidate failed.

## 3. Media in a reply

- First Writer requests may offer only the private native
  `reply.image.request(intent)` (≤ `max_action_handoffs`). Its receipt is
  `requested_not_generated` (`generated:false`, `sent:false`). Handoffs enter
  the draft-owned capture/System One/attachment pipeline
  ([Media capture plan](media-capture-plan-contract.md)); the component's
  external operation identity and durable media intent bind in the same
  transaction. Fabricated path data or "send image" markers without real media
  get one bounded correction.
- Pending media has no visible prose. Terminal media results get one cached,
  result-aware Writer adjustment with the image tool removed; ready bytes never
  imply the model saw the image. Text and real attachment refs commit together.
  Draft-owned media has no legacy conversation/message/Moment target.
- Final cognition settles once into `waiting_reply`, releases its inbox lease
  and creates a continuation on the dedicated `reply-continuation-v1` queue
  (stable-ID start/reconcile, expiry, bounded retries). Resume uses the
  original source, turn correlation, frozen config/model, restricted reply Tool
  and a publication-time authority check; WakeUp resumes also recheck autonomy,
  awake state, topic and no newer inbound message. A newer turn or cancellation
  closes it; invalid original final cognition fails unpublished drafts. Message
  publication and continuation/inbox settlement share one transaction.
- Two unchanged `needs_action` receipts for the same draft and media requests
  stop with `reply_media_no_progress`; an accepted waiting media reply ends
  local observation into the durable continuation without inventing a message.
- Direct mode: a photo is delivered as its own message when generation finishes;
  after `media.image.generate` is accepted the next request publishes the reply
  (reply-only schema). How the reply talks about a photo does not hold it back,
  with one exception: when System One (`reply.media_claim`) confirms the reply
  claims a picture was already taken or sent while the turn has no
  `media.image.generate` call, the reply is returned to the model once
  (`reply_media_claim_without_image`); the next reply is published as it is. `RetryDirectReply` reschedules only the reply of the
  original turn, keeping user message, media job, operation identities and
  receipts; capacity waits defer within the original deadline.
- Frozen assignments persist without secrets. A resumed draft re-reads the
  frozen credential-purpose reference; an old snapshot without one may reuse the
  endpoint's current reference only if the URL is unchanged, otherwise
  `reply_snapshot_credential_source_unknown` before Provider I/O.

## 4. Failure policy

- Default failure is explicit. Upstream 500/502/503/504 and gateway
  `get_channel_failed` (5xx) retry the same physical call up to `retry_limit`
  with backoff, jitter and the same idempotency key; the reply task is not
  repeated, so Tools do not rerun. 4xx, quota, truncation
  (`reply_generation_incomplete`), input-too-large and OOM are terminal.
- A refusal, authorization/business failure, Tool failure, invalid candidate or
  failed correction never asks another model to decide again. Unknown errors
  stay errors. Cancelled source or lost lease → no publication; context changed
  after generation → stale candidate rejected.
- Final cognition failure never erases a committed Tool message; a published
  reply plus malformed final JSON gets only the tool-free DTO repair.

## 5. Action-consistency review

When the current run has an actual failed/rejected/unapplied `wardrobe.wear`
receipt (no keyword classification), `reply_action_check` (tool-free,
`{consistent, reason}`) reviews the unpublished candidate against actual
receipts and current state. Inconsistent → at most one tool-free Writer
correction and one recheck, reusing the frozen assignment, media and consumed
style-repair count. Still inconsistent or review error → failed draft
(`reply_action_outcome_conflict` / `reply_action_check_failed`), zero messages,
and no further parent model request. Successful wear and unrelated domains skip
the review. A probabilistic reviewer is not a universal guarantee.

Current native action receipts are mandatory Writer facts regardless of
`evidence_refs` (`currentActionFacts`): matched by Actor, Fluctlight,
conversation and source fact, keeping status/error, disposition,
`warning_code`, `effect_applied` and `mutation_committed` (including false).
Same-turn receipts come from the run trace, not settled DB outcomes. Reply
publication itself, model arguments, reasoning and raw error detail are
excluded. A same-batch reply waits for the wear receipt and refreshed state.

## 6. Body cleaning and publication

- `parseReplyDraft` (Writer) and `PublishConversationReplyTx` (shared publisher)
  both clean the body before any INSERT: keep reply prose; recognise
  Chinese/English/decorated section labels, fenced envelopes, repeated replies
  (exact duplicates collapse, distinct ones become paragraphs); timestamp/tool
  fields start a private tail. Ordinary Markdown, code and English are kept.
  Malformed JSON or extra envelope fields fall back to the cleaned top-level
  text; nested/private fields never leak and malformed media envelopes never
  authorize media. No public body → no publication. Receipts and
  `committed_text` use the cleaned text; `RawCandidate` stays private.
- Paragraph normalisation outside code fences collapses excess real or literal
  escaped blank lines.
- Proactive topic suppression (`FactOnlyTopicSuppression`) bridges purposes
  only when the prior message's `reply_metadata.reply_mode` is fact-only; it
  returns the stored message text, never the new candidate.
- PostgreSQL dynamic settlement must cast reused status parameters consistently
  (42P08 risk); tests assert processed inbox + empty `error_code`, not just a
  returned message.

## 7. Fact-only Moments

In fact-only Writer paths (including when the private chat is `direct`),
`moment.publish` uses the same frozen Writer model/settings/failure policy with
a feed-Moment scene. Native arguments are optional offered `evidence_refs`.
Prepare outside transactions, publish through the stable Moment operation,
receipt ledger and outbox, rechecking facts and life revision at commit.
Committed receipt replay precedes Writer I/O. The run-local candidate cache
(keyed by subject, source fact, conversation, working profile and canonical
args) is not durable; a crash before commit may regenerate. The Moment Writer
produces text only; private image handoffs are not Moment media authority. A
completed Moment never becomes a conversation message receipt and does not
force a private acknowledgement; attempts to republish after commit fail before
execution. Query results reach the Writer as `published_moments`; only a
completed `moment.publish` supplies `published_text`.

## 8. Error matrix

| Condition | Outcome |
| --- | --- |
| Foreign run scope / action/resource ownership | Reject |
| Mismatching optional draft hint | Warning; continue canonical draft |
| Published draft, Writer unavailable | Stored message replay |
| Same scoped operation + payload / changed payload | Replay / conflict |
| Model length stop | `reply_generation_incomplete`, raw/finish kept |
| Same draft media unchanged twice | `reply_media_no_progress` |
| Cognition/ledger-only output | Empty draft text; no INSERT |
| Persistent action inconsistency | Failed draft; zero messages |

## Tests

`reply_body_integration_test.go` with shared `testdata/reply_output_drift.json`
(Go + JS), `TestReplyDraft*`, `r5_moment_loop_test.go`, direct-reply and
publication-policy suites use real HTTP/SSE and disposable PostgreSQL where
effects matter; see [Quality guidelines](quality-guidelines.md).

## Related

- [Reply expression](reply-expression-contract.md) · [Structured turn](structured-turn-contract.md)
- [Media capture plan](media-capture-plan-contract.md) · [Browser boundary](browser-boundary-contract.md)
- [Wardrobe failure feedback](wardrobe-failure-feedback-contract.md)
