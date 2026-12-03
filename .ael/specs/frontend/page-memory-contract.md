---
paths:
    - apps/web/src/react-app/pages/MemoryPage.jsx
    - apps/web/src/react-app/pages/MemoryRecordSummary.jsx
    - apps/web/src/react-app/pages/SelfPage.tsx
    - apps/web/src/approved-ui/memory-presentation.mjs
    - apps/web/src/approved-ui/memory-record-summary.mjs
    - apps/web/src/v3-domain/reflection.js
    - apps/web/src/v3-domain/self.js
    - apps/web/src/v3/proto/components/reflection-progress.js
    - apps/web/src/v3/proto/components/self-claims.js
---

# Memory page (记忆): memories, reflection and self claims

Routes: `#/c/:fid/growth`, `/growth/memory/:memId`, `/growth/reflection[/:refId]`,
`/growth/self[/claim/:claimId]`.

## Reading

- MemoryPage composes three read domains through `useWorkspaceRead` (Owner,
  fid, identity, request epoch). Failed loaders keep their original cursor; the
  previous identity is hidden before a new-scope effect.
- `adopt` accepts an already-checked server readback and invalidates older
  reads; secondary refresh failures never replace the new detail with the old revision.
- Memory calendar date is local `created_at`; never substitute source or
  `occurred_at`. Counts describe loaded records. `aboutOwner` is a Core query,
  never synthetic tags or text matching. Scores use the actual 0–1 scale.
- Copy distinguishes idle conversation segments from formal daily memories;
  chat alone never fabricates a memory record.
- Confirmed empty and filtered-empty have distinct copy (filtered offers other
  keywords/clearing filters). On mobile filters open in a Sheet.
- Desktop search is at most 320px wide; filter wrappers keep 130px.

## Commands

- Managed memory mutations are CAS-only (no client idempotency key): content
  <= 4096 UTF-16 units, `evidenceRefs`, version/target fields only. Source, date,
  classification, importance and tags are read-only.
- Unknown admission requires explicit current-object review; acknowledged
  failures recover by reads only. When an unknown correction is reconciled via
  `readLatest`/`confirmLatest`, adopt the validated object into the reader and
  refresh list/history/source as well as the command baseline, keeping current
  editable text. This is not proof the lost command succeeded.
- Revise replaces support refs; history keeps old refs; source pagination pins
  the revision. Restore adds a revision. `memoryRevisionReason` prefers the
  current `semantic_reason` over a single-ref fallback.
- Reflection feedback is an OwnerRequest; "agree" is not adoption.
- Self claims: review / forget / restore only (no text update). Review is Owner
  acknowledgement and does not change revision/confidence. Restore requires an
  accepted, complete active/uncertain snapshot and source validation; validate
  returned operation/IDs and Owner/claim/fid before clearing recovery state.
- Dialog and command focus sources are separate so closing an editor returns to
  the original card.

## Tests

`apps/web/test/demo-replica-memory.test.mjs`.

## Related

[Memory backend](../backend/fluctlight-memory-contract.md) ·
[Diary](page-diary-contract.md)
