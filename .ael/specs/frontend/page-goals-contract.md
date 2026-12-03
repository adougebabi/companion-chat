---
paths:
    - apps/web/src/react-app/pages/GoalsPage.jsx
    - apps/web/src/v3-domain/goal-planning.js
    - apps/web/src/approved-ui/goal-presentation.mjs
    - apps/web/src/approved-ui/goal-record-presentation.mjs
    - apps/web/src/v3/proto/components/goal-ordering.js
    - apps/web/src/v3/proto/components/goal-records.js
---

# Goals page (目标)

Routes: `#/c/:fid/life/goals`, `/life/goal/:goalId` (native GoalsPage),
`/life/planning` (retained planning tool via DomainPage).

## Reading

- Current and terminal-history partitions are read independently, each with
  its own cursor and retry. Confirmed empty uses `EmptyState variant="page"`.
- `goalAssessment` matches goal scope, current criteria version and criterion
  IDs; backend progress is authoritative. Stage/commitment evaluations never
  satisfy the parent goal. Evidence pagination never erases a saved judgment.
- A new detail selection resets evidence/history and reads that goal's records.
  Malformed evidence/history responses (missing or non-object `items`) are
  rejected before adoption; the confirmed goal and its read retry stay.
- Confirmed edits, state commands and a matched evaluation terminal refresh the
  selected detail's evidence/history through their kind epochs; closed or other
  goals are not refreshed. Secondary read failures keep confirmed goal data.

## Commands

- `WorkspaceCommandDialog` / `createDomainCommand`. `afterAcknowledged` merges
  the returned entity identity into the current draft while keeping newer
  fields — also for a late acknowledgement after close/reopen — and the merged
  draft is persisted before the receipt is cleared. Latest-object review gets the
  current draft so recovered creates can read their real ID.
- Cancel discards only an unsubmitted draft; pending originals and accepted
  readbacks stay recoverable.
- State-command readback must reach the receipt's revision; same-version status
  receipts must match the actual goal state. Evaluation receipt `pending` is a
  request status and is excluded from that comparison. Reassessment follows the
  original evaluation request ID and never marks a goal completed directly.
- Manual order and dependencies are real backend writes (no local-array sort);
  source provenance is separate from prerequisites. Turning auto-planning off
  does not stop existing execution. A 409 keeps the draft and rereads authority.
  Candidate/capacity errors are shown as such — never report activation when
  only saved or requested.
- Expected-completion inputs are Beijing time (see
  [app shell](app-shell-navigation-contract.md)).

## Tests

`apps/web/test/demo-replica-goals.test.mjs`.

## Related

[Goal evaluation](../backend/goal-evaluation-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md)
