---
paths:
    - apps/web/src/react-app/shared/Presentation.tsx
    - apps/web/src/react-app/shared/useOperationIssue.ts
    - apps/web/src/react-app/shared/PersonaPreparationFeedback.tsx
    - apps/web/src/react-app/components/ChatTurnFeedback.tsx
    - apps/web/src/approved-ui/creation-recovery-state.mjs
    - apps/web/src/approved-ui/task-presentation.mjs
    - apps/web/src/approved-ui/operation-issue-store.mjs
    - apps/web/src/v3/domain-presentation.mjs
    - apps/web/src/lib/user-feedback.ts
    - apps/web/src/lib/reply-body.mjs
    - apps/web/src/lib/public-body.mjs
---

# Feedback semantics and original-request recovery

Applies to every production page, retained domain tool and command dialog.
Visual tokens come from `.impeccable.md`; a missing design state never hides a
real failure, pending task or recovery constraint.

## Components

`react-app/shared/Presentation.tsx` (also exported from `@/components/patterns`):

```tsx
<Feedback kind="error" title={title} actions={realActions} failure={cause}>
  {specificReason}
</Feedback>
<ResultFeedback notice={notice} onDismiss={n => setNotice(c => c === n ? null : c)} />
<ReaderFeedback source={reader} label="资料" />
```

- `kind` is required: `information | action-required | warning | error |
  success | progress`. The component owns icon, Alert variant, ARIA role and
  `data-feedback-kind`; the business owner chooses kind, copy, actions and
  lifetime.
- `failure` keeps the cause for the collapsed diagnostic and, for
  warning/error/action-required, registers an operation issue
  (`useOperationIssue`) visible in Operation Issues. T-310 supersedes T-23/T-33's
  shell count and placement: the workspace-wide list has one product entry, in
  Management → Diagnostics and Tasks. Retain an observed issue when leaving
  its source, isolate by account, and keep specific failure links tied to a
  record ID and source. Business headers and creation screens omit the global entry.
- `InlineFeedback` is a compatibility wrapper: default `variant="destructive"`
  means `error`, `variant="default"` means `information`. Audit a caller before
  changing its semantics; never neutralize legacy errors by changing defaults.
- `ReaderFeedback`: busy with confirmed data -> progress "上次确认的内容仍保留";
  error with retained data -> warning; error without data -> error; retry
  button only when the reader has a real `retry`.
- Retained DOM ports declare `data-feedback-kind`; the bridge applies the
  semantics. Never infer severity from text or CSS classes.

| Kind | Meaning | Announcement |
| --- | --- | --- |
| information | Explanation or optional guidance | note |
| action-required | Concrete business state with a real next step | note |
| warning | Limited/incomplete data, confirmed content retained | status, polite |
| error | The current operation failed | alert, assertive |
| success | Confirmed completion / persisted result | status, polite |
| progress | Accepted or running work, ongoing read | status, polite |

## Rules

- Primary copy is the normalized specific reason (`readErrorMessage`,
  `errorMessage`, `lib/user-feedback.ts`). `feedbackDiagnostic(cause)` keeps
  code/status/message/correlation/stack in an explicit collapsed disclosure;
  raw diagnostics never appear in page copy and causes are not collapsed into
  one generic summary.
- Field errors sit next to their field with `aria-invalid`/`aria-describedby`,
  receive focus on submit, and clear when that field is corrected.
- Initial-read failure (error, no data) differs from refresh failure with
  confirmed data (warning, data kept). Independent datasets keep independent
  retries: current vs historical goals, list vs unread count, detail vs
  revisions. An unread source means "unknown", never a fabricated zero/empty.
- `ResultFeedback` expires success/information after 6000 ms and allows
  closing; the callback gets the original notice so an old timer never clears
  a newer notice. Warning, progress and action-required never expire; they
  clear from authoritative state.
- Every action button has a real handler at the owning layer; omitted
  capabilities get no no-op recovery button.
- Local reread, navigation, dismissal, expiry and refresh never delete a draft,
  reset a task, replace a frozen request or change a backend status. Fences,
  CAS and GET-only readback follow
  [Command receipt / draft recovery](command-receipt-draft-recovery.md).
- Startup failure is shown before the shell infers a missing session or role.
  A failed directory read is not logged-out state; keep the retry surface and
  clear only `errors.bootstrap` on success, preserving other read errors.
- A local parser error (e.g. Studio JSON) is cleared by adoption or withdrawal
  of that draft only if it still owns the displayed error; a later independent
  request/readback failure stays.

## Recovery matrix

| Source state | UI and action |
| --- | --- |
| Valid unsubmitted creation draft | Compact action-required card, one Continue |
| Creation draft/command corrupt or incompatible | Warning; keep original bytes; real reread/export; no Continue |
| Storage access or getter throws | Error with real reread; block new admission (missing access is not an empty record) |
| Activation result unknown | Action-required; open the original command (body/key/requestId kept) |
| Draft/command requestId mismatch, orphan command | Block new creation; keep both records and diagnostics |
| Archived creation with independent corrupt draft | Open the requested history only; never substitute another draft |
| Preparation accepted/running/awaiting-review/failed | Real per-stage state and allowed action; accepted is not completed |
| Visual session `last_error=vision_disabled` | Saved candidate is unverified; link to 看图理解 settings; manual review stays |
| Original configuration unresolved | Disable new save admission; recover the original receipt first |
| Related read fails after confirmed write | Write stays confirmed; retry sends GET only |
| Task control accepted | Progress until authoritative revision/run advances |

`inspectCreationRecovery({owner, storage, resume})` is read-only;
`requireCreationRecovery(...)` throws a typed error carrying `recoveryState`
when mounting the controller would be unsafe.

## Chat feedback

- `PersonaPreparationFeedback` renders directly before chat messages. While
  preparation is failed/pending the chat keeps the draft and disables send.
  Recovery calls `recoverPersonaPreparation(fid, {expectedRevision,
  idempotencyKey})` through `workspace.command`; after a receipt, a failed
  detail read keeps GET-only readback (no second recovery). The blocked state
  clears only when `detail.persona_preparation.status` reads `ready`. A
  remounted chat restores the unresolved command and reads its own scope if
  the original page is gone. Its links go to real destinations (模型用途
  settings when failed, the character profile); no raw task entry is shown
  on the chat page (technical-entry policy).
- `persona_preparation_failed`/`_pending` are pre-admission rejections even on
  HTTP 409: keep the draft, no phantom message, no unknown-outcome retry, never
  shown as model timeout or connection failure.
- Assistant bubbles, history and reply notifications render `replyBodyText`.
  Malformed JSON or incomplete headings fall back to recovered plain text
  with the same private-section/metadata filter; multiple reply sections
  become paragraphs. An empty cleaned body never falls back to private content.
  User messages are unchanged. Shared Go/JS drift fixtures guard the boundary.

## Task status

`taskStatusPresentation(task, now)` owns six exclusive groups:
attention/running/waiting/completed/ended/unknown. Summary, tab counts, filters,
row badges and task detail all consume it over the same filtered rows, so
counts sum to visible rows. `started` counts as running; after 15 minutes it
stays running with a verification hint. Running age prefers a valid actual
start, then creation evidence, never mutable `updated_at`. Unknown is counted
separately. `readAttentionTasks` reads all `pending('', 'failed_task', cursor)`
pages; Inbox and diagnostics share that membership, and a failed detail read
keeps the row's membership with a real retry. World-cycle labels use
`worldEventClockLabel` from actual cycle evidence (`cycle_started_at`), e.g.
`20:00 整点（20:39 开始）`; "started" alone is insufficient.

Tests: `feedback-semantics`, `creation-recovery-state`,
`conversation-storage-feedback`, `chat-feedback-lifetime`, `ft-r1-defects`,
`reply-body`, `d7-task-taxonomy`, `r34c-task-audit`.

## Related

- [Command receipt / draft recovery](command-receipt-draft-recovery.md)
- [Component guidelines](component-guidelines.md)
- [State management](state-management.md)
