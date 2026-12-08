---
paths:
    - apps/web/src/react-app/pages/LifePage.jsx
    - apps/web/src/react-app/views/LifePage.jsx
    - apps/web/src/react-app/views/NowPage.jsx
    - apps/web/src/react-app/pages/SchedulePage.jsx
    - apps/web/src/react-app/shared/NowState.tsx
    - apps/web/src/react-app/shared/ScheduleTimeline.tsx
    - apps/web/src/react-app/shared/SchedulePromises.jsx
    - apps/web/src/react-app/shared/PromiseRecords.jsx
    - apps/web/src/react-app/shared/schedule-presentation.mjs
    - apps/web/src/react-app/shared/useMinuteClock.ts
    - apps/web/src/lib/life-surface.ts
    - apps/web/src/approved-ui/promise-presentation.mjs
    - apps/web/src/v3/proto/components/schedule-records.js
    - apps/web/src/styles/replica-life.css
    - apps/web/src/styles/mobile-life.css
---

# Now (此刻) and Schedule (日程) pages

## Now

- Consumes the LifePage model; `loading.life` includes schedule reads. Reads the
  current-world authority through an Owner/fid-scoped `useWorkspaceRead`;
  missing life context never implies "no bound world"; failed reads keep a GET retry.
- Shows up to four arrangements around the current instant in the character's
  life timezone, including the nearest earlier one. Time-based presentation
  updates while the page stays open (`useMinuteClock`).
- `WearingSummary` uses confirmed `_wardrobe.wearing.worn_items` only; catalogue
  rows may supply names, never prove wearing. Missing/malformed `worn_items` is a
  failed read (keep last confirmed projection); `[]` is authoritative empty.
- Missing weather, temperature and state stay missing. Partial schedule failures
  retain confirmed rows and appear once. The old life-timeline page is removed.

## Schedule presentation

- Plan windows (past/current/future) are shown separately from recorded
  execution. `ScheduleTimeline` derives execution style from `action_status`
  only — elapsed time never claims an action started or completed. A current
  window may be highlighted as a plan; missing execution stays unconfirmed.
- Tabs: timeline / suggestions / habits / promises (old `section` and
  `/planning` URLs redirect). The toolbar date uses the native date input; the
  separate planning-date editor is unchanged. Times are edited as Beijing time.
- Demo accept/reject simulations never become Owner commands.

## Schedule commands

Provider: `v3/providers/life.ts` (`schedules`, `requests`, `request`,
`scheduleItem*`, `submitSchedule`, `schedulePending`, `retrySchedule`,
`rebaseSchedule`, `releaseSchedule`).

- Calendar reads carry Owner/fid/date epochs; a failed refresh keeps that date's
  snapshot; unread is unknown, not zero. Older replies are ignored before assignment.
- Any existing schedule record for a date, including `items=[]`, disables
  ordinary generation. Date edits reread their calendar/context revision first.
- Frozen body/key are stored before sending; validate receipt ID and fid before
  releasing. Only a first explicit `409 revision_conflict` permits a reviewed
  rebase with a new identity (keeping date/reason or the original item operation);
  an unknown attempt followed by a conflict stays unknown and replays.
- Recovering a pending date restores its original date/reason before freezing.
  `RequestStatus` observes actual requests, pauses while hidden, keeps records
  through read errors; `deferred` / `awaiting_goal` are observable, not success.
  Accepted intention is not completed action. Proposed cards stay distinct from
  accepted items.
- Conflict review emphasises the frozen proposal's activity, interval, place
  and reason; the full original protocol sits in a disclosure.
- `jsonValueSnapshot(dto)` detaches nested proxies before structured clone/edit.
- Generation retry policy is backend-owned (see
  [life/world contract](../backend/fluctlight-life-world-contract.md)).

| Condition | Behavior |
| --- | --- |
| Initial calendar failure | Unknown count + retry; no fake empty date |
| Missing/foreign receipt | Keep original body/key |
| Existing empty record | Protected; generation disabled |
| No character scope | No scoped request before shell redirect |
| Disconnected dialog source | Focus falls back to page heading |

## Tests

Proposal, reschedule and arrangement forms show populated civil dates in Chinese. Selecting a day preserves the original civil-date value and Beijing offsets at the command boundary; an unchanged existing instant preserves its original precision.

`apps/web/test/demo-replica-now.test.mjs`, `demo-replica-schedule.test.mjs`,
`schedule-receipt-recovery.test.mjs`.

## Related

[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Wardrobe](page-wardrobe-contract.md) · [Goals](page-goals-contract.md)
