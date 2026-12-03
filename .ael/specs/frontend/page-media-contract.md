---
paths:
    - apps/web/src/react-app/pages/MediaPage.tsx
    - apps/web/src/react-app/pages/MediaWorkspace.jsx
    - apps/web/src/react-app/views/MediaWorkspace.jsx
    - apps/web/src/react-app/shared/MediaPreview.tsx
    - apps/web/src/react-app/shared/MediaSourceResults.tsx
    - apps/web/src/react-app/shared/MediaTaskRecovery.tsx
    - apps/web/src/react-app/shared/MediaUpload.tsx
    - apps/web/src/react-app/shared/MediaDetail.jsx
    - apps/web/src/react-app/shared/MediaGeneration.jsx
    - apps/web/src/react-app/shared/MediaGrants.jsx
    - apps/web/src/react-app/shared/MediaLifecycle.jsx
    - apps/web/src/react-app/shared/MediaParts.jsx
    - apps/web/src/react-app/shared/AvatarWorkspace.jsx
    - apps/web/src/react-app/shared/VisualIdentityRecord.jsx
    - apps/web/src/react-app/shared/VisualWorkspace.jsx
    - apps/web/src/react-app/shared/useMediaFollow.js
    - apps/web/src/approved-ui/media-presentation.mjs
    - apps/web/src/v3-domain/media.js
    - apps/web/src/v3-domain/avatar.js
    - apps/web/src/v3-domain/visual.js
    - apps/web/src/v3/proto/components/media-assets.js
    - apps/web/src/v3/proto/components/media-generation-drawer.js
    - apps/web/src/v3/proto/components/media-generation.js
    - apps/web/src/v3/proto/components/media-lifecycle.js
    - apps/web/src/v3/proto/components/media-metadata.js
    - apps/web/src/v3/proto/components/media-reference-grants.js
    - apps/web/src/v3/proto/components/media-upload.js
    - apps/web/src/v3/proto/components/visual-identity-records.js
    - apps/web/src/v3/proto/components/visual-review.js
    - apps/web/src/v3/proto/components/visual-style.js
    - apps/web/src/v3/proto/components/display-avatar.js
    - apps/web/src/styles/replica-media.css
    - apps/web/src/styles/v3-media-regression.css
---

# Media page (媒体): library, visual identity, generation, display avatar

MediaWorkspace owns four tabs and native routes `/media`, `/media/:mdId`,
`/c/:fid/media/{avatar,identity,identity/edit,generate,:mdId}`.

## Scope and reading

- Global media never inherits a generic `route.fid` or the shell's selected
  role: only an explicit `/c/:fid/media` path or `fid` query filters the library
  (default: all characters). The visual/generation target follows the shell role
  when no route target is given. Owner/role/query/object fences apply.
- Closing a deep-linked asset uses its local `returnTo`; an in-place asset
  dialog keeps its list context. One metadata dialog is active at a time.
- Asset revision and metadata revision are distinct; submit only supported
  mutable fields; keep bytes, source snapshots and unknown fields.
  `readable=false` prevents playback. Initial read failure stays unknown — not
  an empty library, missing definition or missing canonical image. Decorative
  art appears only in empty presentation. No favourites or initial-avatar mode
  (no formal writes exist).
- Card images fill a 108px cover preview (block layout); detail images use
  contain in a taller frame. Dialogs keep 590/860px bounds with internal
  scrolling (356px at a 390px viewport). Media forms keep the single-column
  `.replica-media .lp-form` rule.

## Visual identity and review

- Visual brief: four text fields with its own revision/history; saving it never
  changes candidates, canonical image, body or wearing. Generation freezes
  `expectedVisualRevision`/`expectedBriefRevision`; the response may be pending
  or queued. Keep only received request/session/task IDs; never invent a task
  link for a pending queue receipt or claim `supersedeSessionId` ended a session.
- Review pins the candidate and its visual/review revision; reference, sheet and
  avatar are reviewed separately. Rejection collects correction feedback;
  sliders show percent but submit 0–1. Accepting canonical is separate from
  `character_sheet_pending` and the sheet asset readback. A later canonical is
  described as later, never relabelled as the original.
- Old review UI context persists apart from the current candidate; its recovery
  stays reachable after a decision or newer attempt (not only via `canReview`).
- The visual-identity timeline shows server-recorded stages/events only; the
  frontend never judges image content or invents a stage. Times use the shared
  Beijing format.
- Existing identity/candidates/display avatar load automatically; observers only
  watch the captured character/session, never generate/review/accept, and keep
  successful images when a later read fails.

## Generation and Owner image requests

- Requests freeze optional item, place and grant versions; source review checks
  the same selection fingerprint at adoption — a changed grant revision needs
  explicit selection. Suggestion/intent/task completion and readable asset are
  separate. Follow request IDs by GET, pause while hidden; no client cancel.
- The shared form/observer/drawer (also used by current-scene and current-outfit
  entries) keeps immutable submitted bodies, result checkpoints and newer drafts
  across refresh; unknown identities survive reset; rebase rechecks source
  selection after async reads and confirmation. Closing observation never cancels.
- `WorkspaceCommandDialog` `resetDraft` edits only the current draft, keeping the
  frozen command.

## Display avatar and grants

- Avatar RadioGroup exposes only `canonical` and `asset`. Default uses the
  separately generated accepted avatar; explicit asset selection is untouched by
  background generation. Reads never start generation. `avatar=null` means use
  the source-identity fallback. Only a new selection previews current media,
  checking asset revision/version/SHA. Saving never alters canonical identity or
  grants; success refreshes the shared product projection.
- Grants need a real Owner-owned target, purpose, asset revision, reason and
  explicit confirmation; revoke stops future use only. Deletion checks total
  `reference_count`; accepted deletion tombstones and follows the deletion
  record; no byte restore. Revoked/unreadable rows keep their original recovery.

## Owner uploads

`MediaUpload` (64 MiB, type, fingerprint): store only immutable file
descriptors and command/result IDs. Refresh confirms the existing producer
without resending bytes; unsettled work requires the exact original file.
Recheck Owner and original key after async reads/hashing; late responses cannot
recreate logout-cleared storage; an older metadata command cannot overwrite a
newer local draft.

## Tests

`apps/web/test/demo-replica-media.test.mjs`.

## Related

[Owner media backend](../backend/fluctlight-media-contract.md) ·
[Visual identity](../backend/visual-identity-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md)
