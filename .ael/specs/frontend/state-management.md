---
paths:
    - apps/web/src/state
    - apps/web/src/react-app/page.tsx
    - apps/web/src/react-app/pages/ChatPage.tsx
    - apps/web/src/components/chat/delivery.ts
    - apps/web/src/lib/actor-groups.ts
    - apps/web/src/lib/message-time.ts
    - apps/web/src/v3/providers/real.ts
    - packages/browser-client/src
---

# Client state and synchronization

## Owners

`state/workspace.mjs` (shell, directory, optional modules, commands),
`state/conversation.ts` (private chat) and `state/creation-controller.mjs`
(creation) own domain state as Valtio vanilla proxies; React reads cached
immutable snapshots via `useSyncExternalStore` (see
[React shadcn contract](react-shadcn-contract.md)). UI-only state uses React
hooks. The generated `@fluctlight/browser-client` is the only wire layer; it
throws `BrowserApiError` (status, code, details) on non-2xx.

Server snapshots are authoritative. The browser never infers state the server
did not project (e.g. "in class" from a role, an end time from an unknown time
fact, a regeneration decision from image text). `localStorage` holds only UI
preferences (selected Fluctlight `fluctlight.selected-instance-id`) and the
recovery records below, never server truth.

## Startup and reads

- The shell needs only the Owner session and the character directory; optional
  modules load afterwards with their own loading/failed/forbidden/unconfigured
  states.
- GET deadlines cover headers and body: session 8 s, other JSON reads 15 s
  (`BrowserClient` `readTimeoutMs`). Writes and NDJSON have no default deadline;
  an explicit write may opt in. Only a real 401 means logged out; a timeout
  keeps credentials and offers a fresh read.
- `refreshProduct` publishes only the newest epoch. A confirmed write merges
  its projection into the same snapshot and starts a background refresh; it
  never swaps optional data for an initial-only snapshot. Post-activation
  optional reads must not delay receipt checkpointing.
- Every async result is checked against its epoch/scope **before** assignment:
  await into a local, check, then assign. Watch every identity a read depends
  on (e.g. instance and target Actor together).
- Group payloads pass `normalizeActorGroups` before entering state: accepts
  `actor_ids` or legacy `members`, keeps only string IDs, always yields an
  array, drops groups without string `id`/`name`. Views never call `includes`
  on raw payloads.

## Selection loading epoch

`selectFluctlight(id, {loading?, current?})` records `selectionLoadingEpoch`
only when it owns the indicator. `invalidateRequest()` synchronously releases
that indicator; a selection's `finally` clears loading only if its epoch still
owns it. Bootstrap passes `{loading:false}` so directory loading stays
independent. Never paper over a stuck indicator with timers or view-side
suppression. Covered by `test/r23-ui.test.mjs`.

## Turn identity

A new turn creates `turnId`, `idempotencyKey` and a local message ID once
(via `random-id.mjs`). The identity is persisted before the observer opens and
reused for retry, queue, optimistic bubble and reconciliation. Matching is by
`turnId`/message ID/idempotency key, never by equal text or a guessed sequence.

Recovery records live in `localStorage` (`fluctlight.retry-turns.v3`,
`fluctlight.queued-turns.v2`) scoped by `[fluctlightId, conversationId]`.
Logout and password change clear them. Unreadable storage is an explicit
error that blocks a new send (see [Feedback UX](feedback-ux-contract.md)).

### Frozen sender clock

`senderTimezone`, `senderUtcOffsetMinutes` (local minus UTC) and `senderSentAt`
are captured once when the identity is created and copied unchanged through
queue, retry (including `RetryTurn` rebuilt by `syncServerTurnState` after
reload), optimistic bubble and reconciliation. The three are all present or
all absent; zero offset is sent, legacy null is omitted, the device clock is
never recaptured. Core rejects a replay with a changed snapshot (409), so a
new timestamp must never be minted to bypass a conflict. Display formatting
uses `messageTimeLabel` (the instant `senderSentAt`, else `createdAt`) under
the product reading-time rule; the stored fields remain provenance.

### Status and retry

- `turnStatus` from history is authoritative after refresh; local retry/queued
  state is provisional.
- `pending`/`running` are server processing: show "已接收，处理中", poll the
  selected conversation, no model retry. A transport error after acceptance is
  not a model failure.
- Retry is offered only for `failed`/`cancelled` with `turnRetryable !== false`,
  while no other user turn is pending/running and nothing is sending.
  It reuses the original message, turn, key, author, attachments and clock.
  While retrying, the button stays visible, disabled, with progress.
- `turnRetryable=false` means cancellation is settling (keep polling), except
  `turnErrorCode=agent_partial_committed`: terminal, blocked, no retry, no
  settlement polling.
- If acceptance cannot be confirmed, keep the identity and offer a resend with
  the same identity. A 409 on retry keeps identity and draft and shows the real
  rejection plus the original failure.
- Explicit pre-admission rejections (400/401/403/404,
  `persona_preparation_failed`, `persona_preparation_pending`,
  `conversation_turn_conflict`) remove the optimistic bubble and create no
  retry record.
- The cancel button calls `cancelTurn`. Navigation, refresh and local stream
  abort only close the observer; an `AbortError` is never a cancelled run.

### Queued drafts and reconciliation

- A follow-up typed while a turn is pending becomes a persisted `QueuedTurn`
  bound to its original conversation; it is sent after the predecessor is
  admitted and settled, under that original binding.
- An authoritative assistant replaces only the draft of its own turn; an older
  retry's assistant never consumes a newer queued user bubble.
- On bootstrap, identities whose Fluctlight is gone are pruned; a retry from
  another conversation is reconciled against that conversation's history (by
  `turnId`/message ID, paging back as needed) before it can block a new send.
  A retry whose turn already completed is cleared; one bound to a recreated
  conversation is dropped.
- Post-stream and paged history merge monotonically by message ID under the
  request epoch: server pages are authoritative for matching IDs, local-only
  optimistic entries are kept, a stale response never erases stream-confirmed
  or queued messages or overwrites a newer selection.

## NDJSON stream handling

The browser posts the turn with `accept: application/x-ndjson` and parses
incrementally (wire rules: [Browser boundary](../backend/browser-boundary-contract.md)).

- Decode with a streaming `TextDecoder`, split on newlines, keep the partial
  tail, flush the decoder at EOF and parse any final line.
- Reject a frame whose `turnId` differs or whose `sequence` is not the next
  expected value. Ignore frames once the request epoch changed.
- `token` grows one transient assistant draft by replacing the array entry
  (`splice` with a new object), never by mutating the pushed object.
- `message`/`media` read `payload.messages` first, else `[payload.message]`;
  they replace the transient draft in order or merge by ID, so a queued media
  placeholder never overwrites a later ready projection. The user frame that
  matches the exact admitted identity marks the turn accepted; HTTP 200 alone
  does not.
- `candidate_preview` (unverified) is shown only until a formal assistant or
  terminal frame arrives.
- Exactly one terminal is required: `completed`, then reread the newest page and
  reconcile; `error` or EOF without `completed` (`turn_stream_incomplete`)
  removes the partial assistant draft and keeps the retry identity.
- The accepted composer draft is cleared before awaiting the network; other
  drafts typed meanwhile are untouched.

## Background refresh and composer safety

ChatPage polls only while mounted for the current scope, visible
(`!document.hidden`) and not already polling: pending/settling turns refresh
every tick; idle refresh runs only when not sending, not composing and the
draft is empty. Each secondary reader owns its own error and never locks the
composer. Only an accepted send clears the draft; polling, bootstrap and
detail refresh never clear, remount or refocus it. Do not refresh on
`window.focus`. Late images keep their box with `overflow-anchor: none`.

## NAS regression seams

- `BrowserClient.goals(fid,{history:false,limit:50,cursor})` reads current
  goals; `history:true` is a terminal-only partition, not "include history".
  Fixtures must be partition-faithful.
- `planWindow(start,end,now)` compares RFC3339 instants on half-open
  `[start,end)`; it labels plan windows only, never actual execution. Clock
  timers dispose on navigation.
- Missing/broken chat media falls back to the shared Avatar with the real name.
- Only status/error presentation translates technical codes; message text,
  retry identity, canCancel/canRetry and the composer are untouched.
- `worn-items=[]` means no registered wear, not "naked"; wardrobe has no
  wearing-state authority.

## Related

- [Command receipt / draft recovery](command-receipt-draft-recovery.md)
- [Feedback UX](feedback-ux-contract.md)
- [Browser boundary](../backend/browser-boundary-contract.md)
- [Quality guidelines](quality-guidelines.md)
