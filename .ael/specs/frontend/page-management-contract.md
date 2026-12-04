---
paths:
    - apps/web/src/react-app/pages/ManagementPage.jsx
    - apps/web/src/react-app/views/ManagementPage.jsx
    - apps/web/src/react-app/pages/InboxPage.jsx
    - apps/web/src/react-app/shared/SettingsSections.jsx
    - apps/web/src/react-app/shared/SettingsField.tsx
    - apps/web/src/react-app/shared/ModelDirectory.jsx
    - apps/web/src/react-app/shared/CommandSyncAction.tsx
    - apps/web/src/react-app/shared/LocalBackupsPanel.tsx
    - apps/web/src/react-app/shared/useManagementView.js
    - apps/web/src/approved-ui/management-navigation.mjs
    - apps/web/src/approved-ui/settings-sections.mjs
    - apps/web/src/approved-ui/configuration-ack.mjs
    - apps/web/src/approved-ui/configuration-draft.mjs
    - apps/web/src/approved-ui/configuration-plan.mjs
    - apps/web/src/approved-ui/notification-previews.mjs
    - apps/web/src/approved-ui/notification-title.mjs
    - apps/web/src/approved-ui/inbox-location.mjs
    - apps/web/src/state/notification-counter.mjs
    - apps/web/src/lib/configuration-forms.ts
    - apps/web/src/lib/system-one-presentation.ts
    - apps/web/src/v3-domain/data-tools.js
    - apps/web/src/v3-domain/backups.js
    - apps/web/src/v3/proto/components/autonomy-fields.js
    - apps/web/src/v3/proto/components/autonomy-modes.js
    - apps/web/src/v3/proto/components/configuration-fields.js
    - apps/web/src/styles/replica-management.css
---

# Management (管理中心): settings, notifications and data

Routes: `#/settings?section=…`, `#/diag?view=…` (see
[diagnostics](page-diagnostics-contract.md)), `#/data` and `/data/*` tools,
`#/inbox`.

## Layout

- `managementCategories` (eight icon categories: models, conversation/vision,
  image generation, plugins, autonomy/quiet hours, notifications/background,
  diagnostics, data, advanced). Directory actions navigate to real
  `/settings?section=`, `/diag?view=tasks` and `/data` routes; `/settings`
  always selects configuration.
- 180px secondary directory + 28px gap; page heading and category navigation
  stay outside the right-hand scroller; on narrow screens the categories are one
  horizontal scroll row. A valid `returnTo` (`#/…`) shows one return control.

## Configuration

The only selectable reply failure policy is explicit failure (error). Historical legacy_fallback settings display as effective error, matching Core. Opening the page leaves configuration untouched. A later change to the reply configuration writes its supported policy.

- Saved values are authoritative; Core defaults supply new unsaved values.
  `value_sources[key] === "runtime_default"` marks runtime defaults; only
  acknowledged values become `stored`. Viewing a category never mutates config.
  Initial read failure blocks save; temporary defaults are never shown as saved.
- `configurationPlan(snapshot)` validates the full snapshot before writing.
  Each write kind (`endpoint:<id>`, `binding:<role>`, `secret:<purpose>`,
  `autonomy:<fid>`, `settings`) has its own command record
  `fluctlight:approved-config-command:[scope,kind]`; character quiet policy has
  its own revision and `fluctlight:approved-policy:` record. In-flight saves of
  one slot never clear newer edits or other slots. `acknowledgeConfiguration`
  advances only exact receipt `applied_versions` and the submitted baseline.
- Connection drafts persist only allowlisted ordinary fields and CAS versions;
  credentials and credential-bearing URLs stay in memory. One model-purpose draft
  per role; changing endpoint clears dependent model/window immediately, changing
  model clears its loaded window. A selected endpoint is not a saved binding;
  an unsaved connection cannot be tested (explain save-first); a saved directory
  never claims to test an edited draft. Unused roles are optional; a partly
  filled role needs all required fields. Directory reads never create a dirty draft.
- Configured ≠ reachable ≠ healthy; a healthy saved config is not a test pass —
  a failed call / `last_error` takes priority near the test control.
- Fact-only reply limits display as the minimum of the role binding and reply
  limits; unknown stays unknown. Reply timeout includes queueing.
- No app-level token caps are offered (see
  [prompt composition](../backend/prompt-composition-contract.md)). The wake-up
  interval is effectively fixed at 600s in Core; copy must not promise other
  values take effect.
- System One (`system_one`) uses one main card, visible endpoint and source field order;
  child-option guidance describes the real master gate without coercing values.
  Role-timeout guidance is shared via `aria-describedby`.
- Autonomy labels come from `autonomyModes`: 允许自治行动 / 暂停新自治行动 /
  屏蔽自治外发 (unknown → 自治状态待确认); notification muting is separate.
  Unknown autonomy action strings and open-object fields are preserved.
- Clean forms show no permanent save bar (compact disabled footer); dirty /
  recovery / save feedback stays in normal flow. `scrollTo` keeps nested
  technical disclosures closed except for explicit validation recovery.
- `CommandSyncAction`: read-latest in the secondary menu, direct action for a
  real conflict, absent during unknown or accepted-readback recovery.
- No saved-endpoint deletion or purpose transfer without a real command.

## Notifications and pending (`#/inbox`)

- Notifications and each pending kind have independent cursors/retry; unknown
  is not empty. Read ≠ resolve. Mark-all uses the server-returned `as_of`.
- The global counter (`{count, alert_count}`) is Owner/session-generation and
  epoch fenced, independent of character selection; a confirmed write starts a
  refresh without reversing success. The bell counts unread notifications only.
- Groups start collapsed and keep every distinct notice and its read command.
  Message previews require the exact authenticated conversation/message/author
  scope, stay transient, and fall back to the generic notice otherwise. Icons use
  committed `source_kind` and the five pending kinds; unknown → neutral icon.
  Only a single leading `#` is normalized for internal navigation.
- A task source opens `TaskDetailPage` (business surface) inside the inbox `WorkspaceDialog`; reading and controlling a task
  stay separate operations.

## Data tools (`#/data`)

- Packs create independent definition drafts; import binds the exact JSON and
  validation digest and never publishes, applies or replaces runtime data;
  changed input needs revalidation. Business backups need their real operator
  and explicit isolated restore target. No snapshot reset, fake download, backup
  deletion or timeline rollback.
- `LocalBackupsPanel` keeps Owner-scoped exported packs under
  `fluctlight-local-backups:<owner>` — explicit browser copies, never live
  authority. Failures keep prior copies; unreadable storage blocks overwrite;
  Owner change drops late responses; import fills the validation draft only.

## Tests

`apps/web/test/demo-replica-management.test.mjs`, `demo-replica-inbox.test.mjs`,
`notification-counter.test.mjs`.

## Related

[Configuration backend](../backend/fluctlight-configuration-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[App shell](app-shell-navigation-contract.md)
