---
paths:
    - apps/web/src/react-app/shared/DiagnosticsWorkspace.jsx
    - apps/web/src/react-app/shared/TaskRecordDialog.tsx
    - apps/web/src/react-app/pages/TaskDetailPage.tsx
    - apps/web/src/react-app/shared/TaskExecutionResults.tsx
    - apps/web/src/react-app/shared/TaskFailureDiagnosis.tsx
    - apps/web/src/react-app/shared/WorkflowRecovery.tsx
    - apps/web/src/react-app/shared/DiagnosticCreationContext.tsx
    - apps/web/src/react-app/shared/DiagnosticRecordView.tsx
    - apps/web/src/react-app/shared/DiagnosticRecords.tsx
    - apps/web/src/react-app/shared/DiagnosticReplayPanel.tsx
    - apps/web/src/react-app/shared/DiagnosticStatus.tsx
    - apps/web/src/react-app/pages/DiagnosticRecordPage.tsx
    - apps/web/src/react-app/pages/DiagnosticLookupPage.tsx
    - apps/web/src/react-app/pages/OperationIssuesPage.tsx
    - apps/web/src/react-app/shared/ServiceDiagnostics.tsx
    - apps/web/src/react-app/shared/ModelCallDetails.tsx
    - apps/web/src/react-app/shared/ModelTranscript.tsx
    - apps/web/src/react-app/shared/CallRecordView.tsx
    - apps/web/src/approved-ui/task-model-call-presentation.mjs
    - apps/web/src/approved-ui/task-presentation.mjs
    - apps/web/src/approved-ui/task-failure-presentation.mjs
    - apps/web/src/approved-ui/diagnostic-object-read.mjs
    - apps/web/src/approved-ui/diagnostic-record-export.mjs
    - apps/web/src/approved-ui/call-record-presentation.mjs
    - apps/web/src/approved-ui/request-record-presentation.mjs
    - apps/web/src/approved-ui/model-route-presentation.mjs
    - apps/web/src/approved-ui/technical-entry-policy.mjs
    - apps/web/src/lib/diagnostic-presentation.ts
    - apps/web/src/v3-domain/diagnostics.js
    - apps/web/src/styles/replica-diagnostics.css
    - apps/web/src/styles/replica-diagnostic-calls.css
---

# Diagnostics and tasks (诊断与任务)

`#/diag?view=tasks|calls|health` (DiagnosticsWorkspace) plus native
`/diag/task/:id`, `/diag/request/:id`, `/diag/record/:kind/:ref`,
`/diag/workflow/:id`, `/diag/recovery`, `/diag/lookup`; `/diag/:section` is the
retained records tool. URLs keep only `view`, `taskId`, `correlationId` and a
valid `returnTo`. Explicit views/correlated links beat the Owner display
preference; a fresh entry defaults to tasks.

## Task list and TaskRecordDialog (follows code)

- Task list: loaded-count badge, source-aware creation context
  (`DiagnosticCreationContext` reads only valid current-Owner records — no record,
  no card), three metrics (3→2→1 columns), status/type filters and role search,
  compact rows with human type/status/time subtitle; opaque IDs stay technical.
- `TaskRecordDialog` defaults to `presentation="sheet"`: a right wide
  `ResponsiveSheet` (860px) with fixed header, one scrolling body and the
  recovery footer outside the body; focus returns to the connected trigger or the
  page heading. The diagnostics task list opens it with `presentation="dialog"`
  (centred `WorkspaceDialog`, wide, max 860px). Both embed `TaskDetailPage`.
- Task detail tabs: 执行阶段 (default; confirmed business phases + real task
  events), 模型调用 (diagnostic surface only; `TaskExecutionResults` lazily reads
  correlated model-run records: rounds, success/failure, per-call
  status/duration/input/output/error), 任务信息 (human fields, lifecycle and full
  task JSON behind explicit controls).
- Failure diagnosis (`TaskFailureDiagnosis`): a failed/dead-letter task with
  a Core `failure_diagnosis` shows a card at the top of 执行阶段 and 模型调用:
  停止原因 (Chinese for the termination reason), 失败步骤 (Tool label;
  diagnostic surface adds the capability name) and each unsuccessful attempt
  ("第 N 次尝试 · 参数校验不通过 / 回复决定没有通过校验 / …" plus a readable
  hint translated from Core's schema feedback). The diagnostic surface also
  shows the Core feedback text and an expandable 查看原始错误 with the
  diagnosis JSON; the business surface shows human labels only. The task
  failure reason uses the same summary instead of the generic code message;
  without a diagnosis the previous message stays.
- A physical call that completed but whose Tool results were rejected/failed
  (`tool_summaries` status failed/rejected/cancelled/timeout, or handled with
  a warning) is labelled 已返回 · 工具未通过 (amber), opens like a failure and
  lists each rejected Tool with its reason; it is never shown as 成功.
- Progress is recorded business state only — never a percentage from status or
  lifecycle `steps.name` (dispatcher/workflow_start/activity). Event counts and
  `attempt_count` never become physical call rounds. A newer attempt cannot
  supply old-task stages. Render a translated status once if the event title
  already contains it. Unknown task types/actions resolve via own-key lookups only.
- `WorkflowRecovery` is the single state owner; `controlTarget`/`detailsTarget`
  portals place real controls in the Dialog/Sheet/Inbox footer without
  remounting commands or losing body/key/CAS/accepted state. Actions come only
  from actual `allowed_actions`, run ID, revision and resettable checkpoints —
  never derived from status. A control receipt is accepted submission, not
  completion. No simulated restart/reset/skip.

## Model-call records

The detail strip uses the same content-width line tabs and responsive type
scale as the diagnostic workspace. Reading views distinguish absent, null
and empty payloads with Chinese descriptions, format replay instants in Beijing
time, and translate stages. The explicitly opened source record preserves
exact payloads, stage codes and timestamps.

- Recent-call list and 590px detail: model, purpose, duration, request and
  response, close footer (one 36px row, full width on mobile). Purpose labels use
  actual scenario/schema/logical role before generic binding; unknown codes stay
  distinguishable. System One requests have their own stored request/response.
- Full raw values, tools, unknown fields, false/zero/null/empty and errors stay
  available. Sequence/round/stage/time are shown only when recorded; list
  position is "reading order", counts say 已读取 when only loaded rows are known.
- Missing correlation performs no global query. Empty results, absent request or
  response, and failed reads have separate explanations; absent data never
  proves no invocation. Retry/pagination keep the original correlation/cursor and
  reject late Owner/task/correlation responses; a correlation change clears
  auxiliary panels and cursors. Shared correlation may hold several attempts.
- Historical search submits to the server query; loaded-only filters are
  labelled as such. Filter inputs stay drafts until Query; polling, paging and
  export use the applied snapshot. Each record kind keeps its own cursor and
  filter epoch; loading an older page pauses polling until an explicit latest
  refresh; rows merge by stable ID. Raw timestamps in technical views keep
  milliseconds and offset.

## Service diagnostics (health)

Browser storage / saved model configuration / image-service rows. Refresh reads
saved config/readiness and probes only its own transient browser keys.
Configured ≠ reachable; readiness ≠ model health; media reachable ≠ generated.
Explicit POST tests are separate and adopted results keep Owner/config/epoch
scope. Saved bindings are counted independently of editable slots or drafts.
Diagnostics are best-effort (see
[diagnostics backend](../backend/fluctlight-diagnostics-contract.md)).

## Tests

`apps/web/test/diagnostic-task-detail.test.mjs`, `diagnostic-model-calls.test.mjs`,
`diagnostic-workspace.test.mjs`, `task-llm-detail.test.mjs`.

## Related

[Management](page-management-contract.md) ·
[Creation](page-creation-contract.md) ·
[Feedback UX](feedback-ux-contract.md)
