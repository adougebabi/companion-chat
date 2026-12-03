---
paths:
    - apps/web/src/react-app/pages/WardrobePage.jsx
    - apps/web/src/react-app/views/WardrobePage.jsx
    - apps/web/src/react-app/renderers/GarmentArt.jsx
    - apps/web/src/react-app/shared/WardrobeItemArt.tsx
    - apps/web/src/react-app/shared/WardrobePreparation.jsx
    - apps/web/src/react-app/shared/WearingSummary.tsx
    - apps/web/src/react-app/shared/WorkspaceGarmentArt.tsx
    - apps/web/src/approved-ui/wardrobe-preparation.mjs
    - apps/web/src/lib/wardrobe-form.ts
    - apps/web/src/v3-domain/life-wardrobe.js
    - apps/web/src/v3/proto/components/outfit-catalogue.js
    - apps/web/src/v3/proto/components/outfit-composer.js
    - apps/web/src/v3/proto/components/outfit-definition.js
    - apps/web/src/v3/proto/components/outfit-editor.js
    - apps/web/src/v3/proto/components/outfit-library.js
    - apps/web/src/v3/proto/components/outfit-preview.js
    - apps/web/src/v3/proto/components/inventory-actions.js
    - apps/web/src/v3/proto/components/inventory-editor.js
    - apps/web/src/v3/proto/components/inventory-effects.js
    - apps/web/src/v3/proto/components/inventory-records.js
    - apps/web/src/v3/proto/components/wardrobe-drafts.js
    - apps/web/src/v3/proto/components/wardrobe-preparation.js
    - apps/web/src/v3/proto/components/wearing-history.js
    - apps/web/src/v3/proto/components/clothing-records.js
---

# Wardrobe page (衣柜)

## Reading

- Inventory controller with three stable tabs (current garment catalogue first,
  plans/方案库, compose). Route query restores `q`, `state=archived|current` and
  aliases `clothes/garments`, `plans/outfits`, `compose`, even while mounted.
- Actual wearing is its own authoritative read, separate from saved plans; cold
  entry to 此刻 or 衣柜 loads it independently. `WearingSummary` and card badges
  use confirmed `worn_items` only; missing/malformed is a failed read, `[]` is
  known-empty, and a worn ID absent from the catalogue resolves from its read row.
- Archived catalogue and item/outfit history keep independent cursors and scope
  epochs; archived records are read-only (no restore command).
- Decorative `GarmentArt` never represents a real image or colour.
- Preparation is a view slot after the heading (not CSS-reordered), compact
  within today's wearing region; real errors and original recovery stay reachable.
  Preparation phases need the same `task_id` and `fluctlight_id` plus the
  committed fact `preparation.result.inventory_committed`; stable failure codes
  outrank legacy strings, and arbitrary provider/SQL errors never imply an
  unassigned model.

## Item entry (`lib/wardrobe-form.ts`)

- `WardrobeItemDraft = {itemKind: wearable|object, category, slot, description,
  ownership, availability}`; `wardrobeItemPayload` emits snake_case
  (`item_kind`, …). Ownership `owned|borrowed|unknown`; availability
  `available|unavailable|lost` (never `stored`). Description required, <= 512
  code points.
- Ordinary objects send `item_kind=object`, `slot=""`. Category presets
  constrain the slot choices (slots render only after a category is chosen) and
  a category change resets an incompatible slot; a mismatched category/slot
  blocks submit. Presets are UI choices, not a domain enum: existing custom
  categories/slots stay readable and are never coerced.
- Success clears the description; failure keeps the draft; the form resets on
  character change. Bulk JSON lives in a collapsed advanced entry.

## Commands

- Composition validates both selected IDs and their saved slot/type before
  normalisation; one ordinary garment per slot, multiple accessories. Missing or
  moved items require explicit removal/reselection. Archive confirmations recheck
  readonly/busy at execution.
- Outfit choice reads current inventory/outfit versions before confirmation and
  shows the actual garment/outfit before the reason field; rebase updates that
  preview with the submitted target/fences.
- An accepted wear request is `requestUnresolved` until a domain terminal status
  is observed; transport errors keep the receipt and block another wear
  submission. Only `completed` + `disposition=no_change` means already wearing.
  Readback errors are shown separately from the domain status, reason and
  original diagnostic link; rereading never reruns the mutation.
- The latest request identity per Owner/character/outfit is kept in
  sessionStorage after settlement (identity/routing/terminal marker only, never
  business outcomes) and reread after refresh, ordered by submission.
- Direct-write commands set `readbackPending` before `onSaved`; until readback
  succeeds the same operation returns its original record and recovery runs
  `onSaved` only. Saved outfits have no deletion API: deletion stays disabled.
- Name-only PATCH does not resubmit archived members. Logout/Owner change clears
  wardrobe draft/command prefixes. Dialog return focus captures
  `event.currentTarget` (macOS clicks may not focus buttons).

## Tests

`apps/web/test/demo-replica-wardrobe.test.mjs`, `workspace-command-readback.test.mjs`.

## Related

[Wardrobe failure feedback](../backend/wardrobe-failure-feedback-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Now and schedule](page-schedule-contract.md)
