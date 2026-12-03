---
paths:
    - apps/web/src/react-app/pages/WorldPage.jsx
    - apps/web/src/react-app/views/WorldPage.jsx
    - apps/web/src/react-app/shared/WorldAutomaticEvents.jsx
    - apps/web/src/react-app/shared/WorldFields.jsx
    - apps/web/src/react-app/shared/WorldPlaceHistory.jsx
    - apps/web/src/react-app/shared/WorldRecord.jsx
    - apps/web/src/react-app/shared/WorldRuntimePanels.jsx
    - apps/web/src/react-app/shared/WorldScenePreview.tsx
    - apps/web/src/approved-ui/world-event-scope.mjs
    - apps/web/src/approved-ui/world-expansion.mjs
    - apps/web/src/approved-ui/world-fields.mjs
    - apps/web/src/approved-ui/world-presence.mjs
    - apps/web/src/approved-ui/world-sources.mjs
    - apps/web/src/v3-domain/world-details.js
    - apps/web/src/v3-domain/world-events.js
    - apps/web/src/v3-domain/world-items.js
    - apps/web/src/v3-domain/world-management.js
    - apps/web/src/v3/proto/components/world-definition.js
    - apps/web/src/v3/proto/components/world-event-runtime.js
    - apps/web/src/v3/proto/components/world-events.js
    - apps/web/src/v3/proto/components/world-framework-generator.js
    - apps/web/src/v3/proto/components/world-items.js
    - apps/web/src/v3/proto/components/world-presentation.js
    - apps/web/src/v3/proto/components/world-venues.js
    - apps/web/src/v3/proto/components/place-defaults.js
    - apps/web/src/v3/proto/components/place-definition.js
    - apps/web/src/v3/proto/components/event-definition.js
    - apps/web/src/v3/proto/components/item-definition.js
    - apps/web/src/v3/proto/components/runtime-world-framework.js
    - apps/web/src/styles/replica-world.css
    - apps/web/src/styles/v3-world-review.css
---

# World page (世界)

Character route `#/c/:fid/world` (WorldPage, which owns its own heading) plus
retained tools for places, items, events, scene and editors. Global `#/worlds`
renders the Studio world directory.

## Reading

- WorldPage owns Owner/fid-scoped catalogue/snapshot reads (`useWorkspaceRead`);
  App does not preload or render a duplicate heading. Catalogue records belong
  to one Fluctlight; shared worlds are deduplicated by world ID, and directory
  characters are read paths, not world owners.
- Inspect inactive worlds via `catalogWorld`; never select a world just to browse.
  Item/template/event catalogues read the active binding only — inactive detail
  tabs explain that boundary instead of reading the active world under another name.
- Current-world badge derives from `active_binding.world_id`. Selection CAS uses
  `active_binding.revision`; world/place/item/template/run revisions are separate.
  Selection receipt `life_write=false` never proves a new place or activity.
- Place cards show the current character only for a matching bound world and an
  explicit stable place ID; schedule-based and inferred context is labelled as
  such. NPCs use current presence before planned position (prediction labelled).
  Never match location names or default a place; a description-only location is
  shown as text, explained as not linked to a world place.
- Event section: world templates first; automatic generation diagnostics are a
  secondary disclosure. Event detail shows schedule, place, description, loaded
  run count and enabled state, with real trigger, original-run recovery, source
  and paginated history. Life-event detail shows only recorded results.
- `worldEventInScope` admits a row for this character only when it is the
  character's own event, or an exact ambient projection for this world
  (`fluctlight_id=null`, `record_kind=world_event_execution`,
  `context_scope=ambient`, `source=world_execution`, `status=applied`,
  `life_write=false`); unknown or foreign attribution is rejected.
- `WorldRecord` projects Chinese fields, hides known internal metadata and
  offers the full source as a download; it never mutates the world.
- Confirmed complete empty directories hide the redundant reread button;
  unread/failed/partial sources keep real recovery. `WorldArt` is decorative only.

## Commands

All world/place/category/binding/item/default/event commands use
`WorkspaceCommandDialog`; `afterAcknowledged` merges accepted identity using the
actual executed body. World creation has a cross-refresh recovery entry. Validate
receipt and minimum object revision before clearing readback recovery.

- `WorldWrite` never sends unsupported kind/scene/status. 世界观 edits change
  `background` and omit an untouched `description`. Unchanged/invalid/stale/busy/
  retired saves are disabled in UI and handler. Empty ordinary definitions cannot save.
- Place names and established venue categories are immutable (alias and
  descriptive fields editable); status is explicitly preserved on update.
  Unchanged furniture/connections/roomItems and world itemPool are omitted so
  nested unknown data survives. Strings and string arrays stay distinct types;
  object arrays have a readable view plus explicit full-structure editing; raw
  objects never render `[object Object]`.
- Adopting a reviewed baseline replaces untouched draft fields with latest values
  and keeps actual user changes. A recovered place create adopts the acknowledged
  name/category and keeps conflicting identity input as explicit unapplied draft.
- Place defaults need place and default revisions; only capture of actual
  `current_saved`/`current_definition` or restore of a recorded baseline. Opening
  history from an editor keeps the editor draft.
- Item policy changes use item revision and never add inventory. Acquisition
  appends to the role's unsent chat draft and never auto-sends.
- Template trigger returns a real queued execution; applied/filtered/failed are
  recorded outcomes. Retry keeps run identity and needs template + run revisions,
  enabled template and valid expiry. Queued-run observation pauses while hidden.
- Framework generation produces a reviewable proposal; saving/applying use the
  owning commands. Optional framework keys/names must already be strings.
- After an accepted world binding, read its catalogue and shared role detail;
  never infer the role physically moved. A failed readback recovers by GET only.
- New existing-world selections join the same world ID; shared joins keep their
  own body/key and known-CAS review, and never override a later confirmed selection.

## Tests

`apps/web/test/demo-replica-world.test.mjs`.

## Related

[Shared world](../backend/shared-world-contract.md) ·
[Life and world](../backend/fluctlight-life-world-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md)
