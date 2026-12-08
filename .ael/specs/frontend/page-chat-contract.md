---
paths:
    - apps/web/src/react-app/pages/ChatPage.tsx
    - apps/web/src/react-app/components/ChatTurnFeedback.tsx
    - apps/web/src/react-app/shared/ConversationHistory.tsx
    - apps/web/src/react-app/shared/ChatAttachment.tsx
    - apps/web/src/react-app/shared/ChatReplyExpression.tsx
    - apps/web/src/lib/reply-parts.mjs
    - apps/web/src/react-app/shared/TurnTimeline.tsx
    - apps/web/src/components/chat
    - apps/web/src/composables
    - apps/web/src/lib/message-time.ts
    - apps/web/src/v3/chat-summary-preference.mjs
    - apps/web/src/v3/chat-feedback.mjs
    - apps/web/src/v3/proto/components/chat-life-summary.js
    - apps/web/src/styles/replica-chat.css
    - apps/web/src/styles/v3-chat-summary-review.css
---

# Chat page

## Character reply rendering

An inner-voice disclosure opens downward without moving the visible messages or the reply's left edge. Collapsed, its width follows the widest speech bubble in the same reply; open, it keeps a readable measure of at least `min(17rem, 100%)` of the message row however short the spoken reply is (no character-count thresholds), and returns to the bubble width when collapsed. New or streaming chat messages follow the bottom only while the reader is following the latest messages.

Previously stored assistant text with line-leading `speech:`, `action:` or
`thought:` is read through the same expression renderer in the timeline and
history drawer. User messages retain their literal text. The mobile conversation
menu positions the character list within the sheet body, below its fixed header.

- A character reply is stored as one canonical text (speech lines, （…）
  actions, （心声：…） inner voice; see
  [Reply publication](../backend/reply-publication-contract.md)).
  `lib/reply-parts.mjs` parses it back; `ChatReplyExpression` renders action
  lines, one bubble per spoken part and a folded 心声 block. Legacy and
  proactive replies containing （…） go through the same parser. Never show the
  inner voice as a sent bubble.

## Layout (follows code)

- Two-column layout: conversation + right "此刻" preview (`companion-moment-preview`,
  its own non-collapsible right `Sidebar` inside an independent `SidebarProvider`).
- At <=1050px the preview drops inline below the conversation
  (single-column grid). Below 640px (`useIsMobile`) the aside is not rendered;
  a "此刻" peek button opens it in a `DetailSheet`, and a session-menu Sheet holds
  role switch, history, profile and life links.
- Fold state is a UI preference keyed `fluctlight:chat-summary:[owner,fid]`
  (localStorage), surviving refresh and conversation changes; `.without-preview`
  must override every responsive grid rule.
- `MessageScroller` (provider/viewport/content, one `MessageScrollerItem` per
  message or status row) is the single bounded message scroll owner, starting at
  the end. Bubble times use `messageTimeLabel` (`lib/message-time.ts`): Beijing
  format of `senderSentAt`, falling back to `createdAt`; sender fields stay
  provenance (see [state management](state-management.md)). The composer stays mounted (stream updates
  never remount it) and reachable in the first viewport, including 390px.
- "回到最新消息" (`MessageScrollerButton`) sits in the composer action row beside
  send, rendered only while the reader is away from the end. It never floats over
  the message viewport (it must not cover message or inner-voice text) and never
  adds an empty row above the composer; `MessageScrollerProvider` therefore wraps
  both the scroller and the composer.
- Composer: desktop Enter sends, Shift+Enter newlines; on mobile Enter newlines
  and the button sends. IME composition / keyCode 229 never submits.
- No image picker or copy action; existing historical attachments stay readable.

## Preview content

Compact identity row (avatar/name/activity), one context strip, a schedule
block and a slot-grouped wear block. Nearby people are an optional disclosure;
关于你 is a footer entry. Use actual DTO values only: schedule-derived activity is
labelled as an arrangement, a plan window never implies completion, unknown
source-update times are omitted. Context refreshes every 30s while visible and
not sending.

## Turns and streaming

- Render real stream deltas; the controller replaces them with committed records.
- Ordinary polling is disabled during a send. An explicit targeted status read
  (`refreshActiveTurn(explicit, targetTurnId)`) is GET-only and never drains the
  queued follow-up; queue advancement belongs to the untargeted observer after
  an exact committed user-message receipt. See
  [state management](state-management.md) for queued-follow-up reconciliation.
- A failed cancel leaves the turn possibly running: show the unknown result and
  recover by reading the original turn; never synthesize a cancelled message.
- Long waits show actual elapsed time and the original turn's query; a timer
  alone cannot mark a turn failed or create a new one.
- `clearActiveConversation()` releases `loading` so an initial-read failure stays retryable.
- `ChatAttachment` keeps one trigger node across loading/error/retry and rereads
  the original authenticated URL; keyboard focus survives retry.

## History and exact source messages

- `ConversationHistory` uses the real directory/message/search endpoints.
  Browsing, searching, retrying or closing never selects a session; only explicit
  "continue" does. Search waits for the initial directory admission.
- `/c/:fid/chat/history?q=` and `/c/:fid/chat?conversation=&message=` share the
  role-keyed ChatPage. Confirm the source conversation in the current role's
  directory (offer further directory pages, never substitute another session),
  validate returned message/conversation IDs and integer sequence, read the window
  with `beforeSequence = sequence + 1`, label the anchor. Retry freezes the
  original anchor; a foreign message is an error, never displayed.
- Close returns to a safe local `returnTo` or the role's chat without losing the composer.
- Owner/role/route keys and read epochs reject late results.

## Tests

`apps/web/test/demo-replica-chat.test.mjs`, `conversation-delivery.test.mjs`,
`conversation-scope-recovery.test.mjs`.

## Related

[App shell](app-shell-navigation-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Now and schedule](page-schedule-contract.md)
