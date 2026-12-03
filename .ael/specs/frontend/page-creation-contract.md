---
paths:
    - apps/web/src/react-app/pages/LibraryPage.jsx
    - apps/web/src/react-app/pages/CharacterWizardPage.jsx
    - apps/web/src/react-app/views/CharacterWizard.jsx
    - apps/web/src/react-app/pages/CharacterDetailPage.jsx
    - apps/web/src/react-app/views/CharacterDetailPage.jsx
    - apps/web/src/react-app/pages/GovernancePage.tsx
    - apps/web/src/react-app/shared/CreationPreviewValue.jsx
    - apps/web/src/react-app/shared/CreationRecoveryFeedback.jsx
    - apps/web/src/react-app/shared/CreationScaleHint.jsx
    - apps/web/src/react-app/shared/CreationStructureEditor.jsx
    - apps/web/src/react-app/shared/PersonaSwitchRulesEditor.jsx
    - apps/web/src/approved-ui/persona-switch-rules.mjs
    - apps/web/src/react-app/shared/PreparationSteps.jsx
    - apps/web/src/react-app/shared/InitializationRecoveryNotice.jsx
    - apps/web/src/react-app/shared/ProfileForm.jsx
    - apps/web/src/react-app/shared/ProfileGovernance.jsx
    - apps/web/src/react-app/shared/ProfileRecordSummary.jsx
    - apps/web/src/react-app/shared/ProfileField.tsx
    - apps/web/src/state/creation-controller.mjs
    - apps/web/src/approved-ui/creation-progress.mjs
    - apps/web/src/approved-ui/creation-recovery-state.mjs
    - apps/web/src/approved-ui/creation-recovery.mjs
    - apps/web/src/approved-ui/profile-edit-draft.mjs
    - apps/web/src/approved-ui/profile-fields.mjs
    - apps/web/src/approved-ui/profile-presentation.mjs
    - apps/web/src/v3/creation-activation-failure.mjs
    - apps/web/src/v3/creation-draft.mjs
    - apps/web/src/v3/creation-feedback.mjs
    - apps/web/src/v3/creation-json.mjs
    - apps/web/src/v3/creation-world.mjs
    - apps/web/src/v3/initialization-progress.mjs
    - apps/web/src/styles/replica-creation.css
    - apps/web/src/styles/replica-profile.css
---

# Library, character creation and character profile

## Library (角色库)

- Reads the real directory/detail projection and creation recovery; no fake
  characters, worlds or recent-chat times. Directory `identity.occupation`,
  colour and `last_conversation_at` stay in the projection before details load.
  Saved creation drafts are listed; a server character is never hidden because
  its group has not loaded. Confirmed first-use/filtered empty uses
  `EmptyState variant="page"`.
- `fluctlight:library-view:${owner}` (sessionStorage) holds only search/tag/view,
  persisted while mounted; storage failure never blocks the directory; Owner
  change releases the old key. No match → clear filters, keep real directory.

## Creation wizard (`#/library/create`)

- `createCreationController` with durable Owner-scoped recovery. Four icon
  steps; world source is an explicit choice of existing runtime world, exact
  published world version or default daily world; person sources include
  description, JSON, blank and published template. Fresh drafts start at
  description with the real default world; source changes are explicit. App
  keys the page by path+query, so a historical resume remounts the controller;
  changing the URL never replays activation or erases the current draft.
  Step changes scroll the shell's `.workspace-page` to top and focus the step heading.
- Directory cards read exact immutable publications; append retries keep the
  failed cursor and merge by resource ID. Hide a source only after a complete
  successful empty read; a presentation fallback never calls choose/create, and
  an explicit tab choice is tracked apart from automatic fallback.
- Analysis stops at preview; leaving aborts its observer and invalidates the
  epoch; returning restores editable input with a fresh request identity. After
  every async boundary recheck Owner, requestId, activated ID and source mode.
- Preview: `previewDefinition()` / `updatePreviewDefinition(value)` edit the full
  business preview (excluding `analysis_id`/`correlation_id`). Personality
  sliders write `core_persona.personality` through it. Null/false/0, unknown
  extensions and nested types survive; removed name/timezone never fall back to
  older input (`previewDefinitionEdited`). Timezone required; age optional.
  Unapplied full JSON is a durable draft that blocks activation and grouped edits.
  `CreationPreviewValue` uses Chinese labels for aliases and known extensions,
  marks genuinely unknown fields (by their own key or Chinese name, never a
  bare 其他设定 N), avoids placeholder walls for empty persona
  slots; source JSON and commands keep every field. Narrow theme tabs are one
  horizontally scrolling row.
- Structure editor edit state: persona references inside
  `personality_system` (active/dominant/default/source/target persona,
  `conflict_resolution.priority`) are chosen from declared profiles by name,
  never typed as raw ids; an undeclared id stays as a marked option. Profile
  ids show read-only with an explicit edit action; new profiles get a unique
  generated id. Nested groups are indented with counts or 未填写; empty groups
  and custom-field entry explain how to add content. The same styles apply in
  the mobile review sheet (`creation-review-sheet`).
- Persona switch rules (`personality_system.switching`) use the dedicated
  `PersonaSwitchRulesEditor` inside the structure editor: kind 定时 (clock
  window, `schedule.start/end` HH:MM) or 场景 / 氛围 (condition text), target
  and optional source chosen from declared profiles, priority, enabled.
  `approved-ui/persona-switch-rules.mjs` holds the shared normalize, readable
  line, validation and template; applying the group is blocked while any rule
  is invalid, and a clock rule without wording records its window as
  condition. The preview shows one readable line per rule.
- Activation freezes the reviewed body/requestId; `activate(true)` replays it.
  The accepted checkpoint persists `activationSnapshot` before releasing pending
  identity; afterwards earlier steps are locked and only the same role recovers.
  A definitive 400/422 or reviewed first stale-analysis rejection keeps
  `rejectedPreviewText` as credential-free editable input needing fresh analysis.

## Preparation progress

- Seven rows in order analysis / world / wardrobe / schedule / reference /
  sheet / avatar, each from its own authority; only actual ready stages count
  and failed reads are unknown. World ready requires a non-empty
  `worldRuntimeId` equal to the actual current `/world` ID plus group/persona
  checks; that same proof drives completion and the chat CTA. Ready images need
  readable assets; `awaiting_review` links "前往审阅候选" and is not ready.
- One blocker cause/action area; blocked unstarted phases have no own retry;
  failed supported recovery calls the original dispatcher ("重试此环节").
  `deferStage` is a local, confirmed departure that keeps resume state, the
  original task and recovery entry — no skip API, never marks a stage complete.
- Observation pauses while hidden/editing and is bounded; reads never start generation.

## Character profile (角色档案, `#/c/:fid/profile`)

- Fields derive from real records with schema types; patch only changed leaves
  (untouched array elements kept). Personality, current state and developing
  self are read-only. Save = proposal + acceptance with baseline CAS; stale
  proposals allow explicit reread/rebase; readback keeps post-submit edits.
- `portraitPresentation` interprets declared scalar lines only; identical rows
  are counted within one text, distinct values and raw source remain.
- Persona names come from declared profiles; current persona only from runtime.
- 人格切换规则 is its own section (readable lines; the generic system summary
  omits `switching`). Editing uses the same rules editor and saves one
  foundation revision whose only change is `personality_system.switching`
  (proposal + accept, baseline revision CAS, then readback at the accepted
  revision); invalid rules are not submitted.
  Governance (`/c/:fid/governance`) stays a secondary link.

## Tests

`apps/web/test/demo-replica-library.test.mjs`, `demo-replica-creation.test.mjs`,
`demo-replica-creation-ui.test.mjs`, `demo-replica-profile.test.mjs`,
`persona-switch-rules.test.mjs`.

## Related

[Initialization preparation](../backend/initialization-preparation-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Diagnostics](page-diagnostics-contract.md)
