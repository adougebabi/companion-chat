---
paths:
    - apps/core-go/internal/core/promise_arrival.go
    - apps/core-go/internal/core/promise_commands.go
    - apps/core-go/internal/core/promise_deadline.go
    - apps/core-go/internal/core/promise_lifecycle.go
    - apps/core-go/internal/core/promise_lifecycle_test.go
    - apps/core-go/internal/core/chat_promise_capability.go
    - apps/core-go/internal/httpapi/browser/promise_validation.go
---

# Owner Promise Lifecycle

An agreement between the Owner and the character. Two entries create one:
the Owner proposes through the API (the character later accepts, declines or
defers), or the character agrees in chat through `promise.propose`. Either way
fulfillment is only ever judged from Commitment evidence.

## Signatures

- `GET/POST /api/fluctlights/{fid}/promises`; `GET .../{requestId}` and
  `.../{requestId}/history`; `POST .../{requestId}/{reschedule|cancel|retry}`.
- Owner proposal: `title`, `dueAt`, optional `startsAt`, `reason`,
  `idempotencyKey`; changes also need `expectedRevision`. Time strings carry an
  explicit offset.
- `owner_promise_links` link the original request to the actual Goal,
  `goal_commitments` row and `fluctlight_intentions` row;
  `owner_promise_history` records changes. No stored fulfilled flag.
- Planner `promise_bindings[{request_id, goal_id, expected_revision}]` binds a
  pending promise to an existing or newly created local Goal through the
  GoalSet command ([Goal Planner](goal-planner-contract.md)).

## Owner-proposed promises

- API acceptance does no Provider work; the existing Owner request /
  NativeCognition / Tool path decides. The Tool binds the exact requested
  action/title and window; it is accepted only with a real Commitment plus
  Intention. With no suitable Goal the request emits a durable Owner Planner
  event and stays `awaiting_goal` (neither accepted nor failed). Planner
  binding, original-request result, execution links and the receipt commit
  together.
- A Goal keeps its single active tactical `step` Commitment; independently
  scoped `promise` Commitments may coexist on the same Goal and do not belong
  to a temporary Stage. Admission respects the limit of eight unfinished
  Commitments per Goal (`goal_commitment_capacity_full`). The trusted
  `OwnerPromiseID` is never serialized; generic model plans cannot claim it or
  adjust/abandon a promise.
- Rescheduling is a new character-assessed request: it updates the window,
  Intention deadline/preferred time and, when needed, the typed trigger, and
  emits a schedule-review fact. Withdrawal stops only the associated objects,
  keeping the shared Goal, actual effects and history. Clock repair emits
  elapsed-window facts.
- The Owner-request wrapper advertises `CapabilityPreparer`; when the inner
  Tool has no preparation stage it freezes an explicit non-empty
  `not_required` payload (an empty invocation fails before the transaction).

## Chat promises (`promise.propose`)

- Conversation-surface Tool only. Arguments: `reason`, optional `title`
  (<= 120 chars), optional `starts_at` + `due_at` (explicit future RFC3339
  with offset, both or neither), optional `activity` and `place` (<= 80 chars
  each). Calling it **is** the character's acceptance. In the direct chat it is
  normally run by Core as a reply effect (T-385, System One
  `reply.promise_claim` plus the `reply_effect_promise_v1` extraction); see
  [System One](system-one-decision-contract.md).
- The title is the given `title`, else the actual current Owner user message
  bound to the source fact (the author must be an active participant); that
  message is always linked as `originating_message_id`. No caller supplies an
  accepted/scheduled/fulfilled state. A source message over 2000 runes is a
  handled `promise_source_too_long`.
- **Promise without a time** ("下次给你做饭"): with neither `starts_at` nor
  `due_at`, the link is stored with `window_start` and `window_end` both NULL
  (`ck_owner_promise_links_open_window`; migration is idempotent on every
  start). Only the chat Tool can create it (`withOpenPromiseWindow`); Owner API
  proposals still need a future `dueAt`. Its Commitment has no window, its
  Intention has no preferred time and expires after `openPromiseWindowDays`
  (30) days, it is never scheduled automatically, and its lifecycle is never
  `missed` by time. The browser shows the window as `未定时间`.
- A promise is recorded only here: chat rules no longer send promises to
  `memory_event`, whose description excludes them.
- In one transaction Core ensures the standing relationship Goal
  (`守住和对方的约定`) for the active profile, inserts the Owner-surface promise
  request, records `originating_message_id`, activity and place, and accepts it
  with a Commitment and Intention. A full Goal set returns handled
  `promise_goal_capacity_full` and records nothing. The receipt is idempotent per
  source message, title and window.
- `EnsureAcceptedChatPromiseSchedules` turns accepted, genuinely linked chat
  promises into Owner schedule requests for their current window (see
  [Owner schedules](owner-schedule-story-contract.md)): once per window, with up
  to three failed/conflicting attempts per window and a 20-minute cooldown; a
  reschedule starts a fresh round. An already open window is scheduled from
  now + 5 minutes when at least 10 minutes remain; otherwise it is recorded but
  not scheduled. A stale individual promise never blocks the others; missed
  starts are not shifted or retroactively fulfilled. Candidate/qualified
  registration does not wait for `window_start`; actual due/start execution
  does.

## Fulfillment

Fulfillment is projected from the Commitment's evidence evaluation
([Goal Evaluation](goal-evaluation-contract.md)); Intention completion or a
schedule association alone never proves it. Evidence that actually occurred
inside the window stays eligible even when ingested late.

## Error matrix

| Condition | Behaviour |
| --- | --- |
| Missing/ambiguous offset, non-future or invalid window | 400; no request or links |
| Old link/Commitment/Intention version or changed profile | 409; draft kept |
| Owner attempts a Planner binding directly | Denied |
| Commitment capacity exhausted | `goal_commitment_capacity_full`; no partial accept |
| Reschedule of fulfilled/cancelled/in-progress execution | Rejected; facts kept |
| Cancel races an old cognition/Planner response | Life lock; terminal root wins; old inbox settled |
| Chat promise without a bound Owner source message | Handled `promise_source_required` |
| Chat promise with only one of `starts_at`/`due_at` or an invalid time | Handled `invalid_arguments` |
| Owner API proposal without `dueAt` | 400 (an open window is chat-only) |
| Response outcome unknown | Replay the original input/key; no new proposal |

## Tests

`promise_lifecycle_test.go`, `r9_chat_promise_test.go`, `reply_effects_test.go` (timed and untimed promises from a reply; no memory written). Browser command
recovery follows [Command receipts](../frontend/command-receipt-draft-recovery.md).

## Related

- [Owner schedules and story](owner-schedule-story-contract.md) · [Goal Planner](goal-planner-contract.md) · [Goal, Life consistency](goal-life-consistency-contract.md)
