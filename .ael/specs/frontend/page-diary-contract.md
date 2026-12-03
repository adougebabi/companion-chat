---
paths:
    - apps/web/src/react-app/pages/DiaryPage.jsx
    - apps/web/src/react-app/shared/DiaryGeneration.jsx
    - apps/web/src/approved-ui/diary-generation.mjs
    - apps/web/src/v3-domain/diary.js
    - apps/web/src/v3/providers/diary.ts
    - apps/web/src/v3/proto/components/calendar-reading.js
---

# Diary page (日记) and shared experiences

Routes: `#/c/:fid/life/diary`, `/life/diary/:entryId`, `/life/shared`
(retained shared-experience tool).

## Reading

- All / favourite / shared directories are read independently with frozen
  failed cursors and Owner/fid/selection/read-order fences. The toolbar has only
  all/favourite filters; the narrow filter drives the same favourite state and
  reader as the desktop checkbox (no second cache).
- The paper renders the real date and body. Missing title/mood/authorship are
  shown as missing, never filled from Demo seeds. Index excerpts are width-bounded
  (`min-width: 0`) for ellipsis; the full body is unchanged.
- Diary date is the authoritative local day. Default lists show all loaded rows
  unless a date/month is explicitly selected; URL persistence must not turn the
  implicit current month into a filter. Calendar dots/counts are the same loaded
  records as the list; explicit date seeking reads at most three cursor pages per
  action and offers continuation — a partial range never proves emptiness.
- Empty-body entries are not offered as readable entries. No body/attempt →
  compact explanation and disabled reply; a confirmed body removes that guidance.
- Older background reads cannot replace a newer same-revision projection or
  newer annotation. After annotation changes refresh both all and favourite caches.

## Commands

The generation form displays civil dates in Chinese using the shared date control, with the same surface and sizing as the promise forms. The timezone selector displays localized labels (北京时间 for Asia/Shanghai) and keeps the original IANA value for validation, submission and readback.

- Annotations (inline `WorkspaceCommandDialog`): CAS on `annotation.revision`,
  whitespace preserved, max 5000 code points.
- Reply: CAS on the diary revision; returns an OwnerRequest, not proof of a chat reply.
- Generation targets `entry.date` with states pending / running / ready /
  no_content / failed / inactive, each distinct from prose. Only closed local
  dates are admitted (today stays closed; explain this before opening the form).
  failed/inactive need an explicitly reviewed diary revision; ready/no_content
  are preserved by Core. Follow the original diary ID, pause while hidden, keep
  source/attempt/task records reachable. Pointers and drafts are Owner/fid
  scoped and cleared on logout.
- Shared experiences are listed as conversation-segment cards (summary, time,
  ending state, open threads) from the shared-experience page endpoint; a card
  opens a detail view with the window's original messages from the detail
  endpoint. Footprints sit in a related-records disclosure. They are remote
  messages and never imply physical copresence; the chat href uses the exact
  chat source reader (see [chat page](page-chat-contract.md)) and Escape
  returns to `shared?view=records`. Backend shape:
  [Owner schedule and story](../backend/owner-schedule-story-contract.md).

## Tests

`apps/web/test/demo-replica-diary.test.mjs`, `request-reason-diary.test.mjs`,
`diary-messages-shared-raw-fields.test.mjs`.

## Related

[Memory](page-memory-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md)
