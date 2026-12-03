---
paths:
    - apps/web/src/react-app/pages/StudioPage.tsx
    - apps/web/src/react-app/pages/StudioDirectory.jsx
    - apps/web/src/react-app/pages/StudioEditorPage.tsx
    - apps/web/src/react-app/pages/StudioMaterialPage.tsx
    - apps/web/src/react-app/pages/StudioPreviewPage.tsx
    - apps/web/src/react-app/views/StudioDirectory.jsx
    - apps/web/src/react-app/views/StudioEditor.jsx
    - apps/web/src/react-app/views/StudioJobs.jsx
    - apps/web/src/react-app/shared/StudioDefinitionForm.tsx
    - apps/web/src/react-app/shared/StudioJobs.tsx
    - apps/web/src/react-app/shared/StudioLifecycle.tsx
    - apps/web/src/react-app/shared/StudioApply.jsx
    - apps/web/src/react-app/shared/StudioFields.jsx
    - apps/web/src/react-app/shared/MaterialRetention.tsx
    - apps/web/src/state/studio-editor.mjs
    - apps/web/src/approved-ui/studio-presentation.mjs
    - apps/web/src/v3-domain/studio.js
    - apps/web/src/v3-domain/material.js
    - apps/web/src/v3/proto/components/studio-comparison.js
    - apps/web/src/v3/proto/components/studio-draft-storage.js
    - apps/web/src/v3/proto/components/studio-foundation.js
    - apps/web/src/v3/proto/components/studio-jobs.js
    - apps/web/src/v3/proto/components/studio-material-retention.js
    - apps/web/src/v3/proto/components/studio-working-draft.js
    - apps/web/src/v3/proto/components/foundation-proposal.js
    - apps/web/src/v3/proto/components/character-template.js
    - apps/web/src/styles/replica-studio.css
---

# Studio page (创作中心)

Routes: `#/studio` (`kind=` filter), `/studio/edit/:resId`, `/studio/npc/:resId`,
`/studio/preview`, `/studio/material/:materialId`; `#/worlds` reuses the
directory with `kind=world`.

## Directory

Each directory card repeats its publication or archive label consistently in the badge and footer. When a resource has an update timestamp, read the persisted resource timestamp and show its Beijing calendar year, month, day and time. Missing timestamps stay absent.

- Lists real resource records with edit and create entries. Status badges use
  actual `published_version` independently of `row.status`; archived rows stay
  neutral even with an older publication. Map lookups check own properties.
- Directory filters are Owner-scoped display preferences in sessionStorage
  `fluctlight-studio:${owner}:directory-ui` (fixed-kind views append
  `:${fixedKind}`), never business drafts. App clears them when navigation leaves
  Studio (also editor → other module → Studio); editor/detail return within the
  same visit keeps filters and unsubmitted search. Clearing them never deletes
  working drafts, commands or receipts.
- Legacy `approved-studio:<owner>:directory-command` records stay in their
  original localStorage lane and DTO; new directory archive/restore is blocked
  until that legacy recovery is resolved.

## Working draft and editor

- Generic, NPC-definition and standalone preview pages share one Owner/resource
  working-draft shape (`studio-working-draft.js` / `createStudioEditor`). Reads
  keep an existing CAS baseline. Nine resource kinds use `StudioFields`; full
  JSON and unknown nested extensions stay available. A malformed venue/place
  entry disables structured framework writes with a visible JSON warning. Event
  scope/kind changes drop `place_id` only when the result is not place-scoped.
- A new resource may be dirty ("新资源，尚未保存") for navigation protection; do not
  weaken `dirty()`. New saves checkpoint the actual resource ID in both new and
  actual-ID draft slots before navigation.
- Editor, jobs and lifecycle acceptance pointers are persisted before
  `persistentCommand` clears pending (requires original Owner and exact command
  identity in storage, not a mounted component). Accepted readback retries GETs;
  unknown admission retries the original body/key; Owner cleanup stops late
  responses resurrecting records.
- Draft CAS uses opaque `draft_version`; publish, copy and archive use numeric
  resource revision. Publishing freezes the saved version; preview reads that
  exact publication plus target differences. Published status never proves the
  working draft is published. The version reader scopes its cursor by Owner,
  resource and `published_version` and refreshes after publish without remount.
  Historical copies use `source=published` + `sourceVersion` and are independent,
  unpublished resources.
- A new definition may need creation with an empty diff: honour
  `operation=create` / `create_required=true`, keep Confirm enabled, never say
  "already consistent".

## Assistant jobs and application

- Jobs freeze the actual current working input. Proposals are compared against
  the current full `name/body` (changed fields first); only explicit adoption
  changes the draft — saving/publishing/applying stay separate. Raw `bodyText`
  must be parsed or withdrawn before adoption; changes during confirmation
  invalidate it. One modal at a time; cancel keeps draft, proposal, disclosures,
  focus and scroll. Selected-job polling never resets directory/material pages
  or replaces the composer, and pauses while hidden/submitting. A discarded job
  is "已丢弃", not unknown.
- Application uses `publication.kind`. Place names and NPC `local_overrides`
  stay locked; NPC world/binding is rechecked without claiming atomic CAS.
  Foundation `proposed/applied=false` is a saved proposal needing review. Item
  registration, outfit saves and visual briefs never prove inventory, wearing or
  output. Text-template preparation points to the actual assistant job for
  review/adopt/save/publish before previewing again.
- Material retention uses the shared command lifecycle and keeps original jobs/bytes.

## Tests

`apps/web/test/demo-replica-studio.test.mjs`.

## Related

[Studio backend](../backend/studio-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[World](page-world-contract.md)
