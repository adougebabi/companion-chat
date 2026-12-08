---
paths:
    - apps/web/src/v3/providers/persistent-command.mjs
    - apps/web/src/state/domain-command.mjs
    - apps/web/src/state/workspace.mjs
    - apps/web/src/approved-ui/staged-command.mjs
    - apps/web/src/approved-ui/configuration-ack.mjs
    - apps/web/src/approved-ui/configuration-draft.mjs
    - apps/web/src/v3/providers/life.ts
    - apps/web/src/v3/providers/world.ts
    - apps/web/src/v3-domain/goal-planning.js
    - apps/web/src/react-app/shared/WorldRuntimePanels.jsx
    - apps/web/src/react-app/shared/CommandSyncAction.tsx
    - apps/web/src/react-app/shared/DomainPrimitives.tsx
---

# Command receipts, frozen requests and draft recovery

Single owner of the browser-side mutation recovery rules. It records how the
frontend uses existing Core/BrowserClient protocols; it adds no backend API,
status or model rule. Chat turns follow the same principles with their own
identity model in [State management](state-management.md).

## Mechanisms

| Mechanism | Use |
| --- | --- |
| `persistentCommand` (`v3/providers/persistent-command.mjs`) | Stores `{version:1, idempotencyKey, attempts, value}` for one command slot |
| `createDomainCommand` (`state/domain-command.mjs`) | Draft + pending command + acknowledged outcome per Owner/scope; clears all records on Owner change |
| `workspace.command(label, operation, value, run, opts)` | Workspace-level commands in `sessionStorage` under `fluctlight:approved-command:[owner,fid,operation]`, with request checkpoints |
| `stagedCommand` (`approved-ui/staged-command.mjs`) | Multi-stage requests; each stage's immutable request is stored, results always come from the server |

## Core rules

1. **Freeze on submit.** The first submission freezes the exact body and
   idempotency key (plus CAS baseline and reason). The editable draft is a
   separate object; edits made during submission or post-receipt reads stay in
   the draft. Reread the current draft after an awaited `onSaved` before
   closing.
2. **Unknown outcome = same request.** Network/5xx/timeout keeps the frozen
   record; retry replays the identical body and key. A different new draft is
   refused ("原提议的受理结果尚未确认") while it waits; the draft is kept.
   Refresh, navigation and remount restore the pending record.
3. **Release only on proof of no effect.** The record is released when:
   attempt 1 returned 400/422 (not in `retainedValidationCodes`; the draft stays
   editable); a deterministic 4xx (`retryable:false` or a listed terminal code,
   never 401/403/408/425/429); a first-attempt pre-admission CAS 409 (recorded
   as rejection, released explicitly); a status read returns
   `failed` + `no_effect:true`; or an explicit stop gets a server-confirmed
   `cancelled`. A 404 lookup alone never erases a pending record; a late stop
   response cannot clear another identity.
4. **CAS-only endpoints** (no idempotency support) never invent replay keys
   (`casOnly`); an unknown admission requires explicit review of the current
   object.
5. **Receipt then GET-only readback.** Once acknowledged, keep the receipt
   (revision and acknowledged projection) and recover only with GETs; never
   send a second mutation. Latest revision must be `>=` the receipt revision;
   at the same revision the selected fields must match the acknowledged
   projection, otherwise report incomplete readback and keep the receipt. A
   newer authoritative revision may supersede it.
6. **Owner/scope/epoch fence.** Records are keyed by Owner and scope
   (fid/world/object). A late response for another Owner, character or view
   generation never publishes; logout or Owner switch clears session records.
   One mounted editor owns the draft of an Owner/fid slot; an older editor may
   merge only a same-key acknowledgement into the pending record and never
   persists its stale draft over the reopened editor.
7. **No silent rebase.** When the baseline changed (409, candidate/source
   review, newer revision), keep the draft, show the changed baseline and
   require explicit adoption; an explicit latest-baseline read preserves the
   current input. While an original command is unresolved, every new save
   admission (including form submit) is disabled.
8. **Accepted is not completed.** A receipt or `queued` status means accepted;
   show progress until authoritative revision/run state advances. Never report
   activation/completion when only saved or requested.
9. **Corrupt records** stop new submission with an explicit message; the
   original bytes are kept for review.

## Domain specifics

### Goals and planning

- `lifeClient.updateGoalSet(fid, base, changes, reason, key?)` sends
  `expectedVersion`, `expectedFactsRevision`, `reason`, `idempotencyKey` to
  `PUT /api/fluctlights/{fid}/goal-set`; the result carries
  `commit_succeeded: true`, the committed revision and the full projection.
- `lifeClient.plan(fid, key?)` sends the original key to
  `POST /api/fluctlights/{fid}/goal-planning`. A planning receipt is not
  evidence that planning finished or a goal was achieved.
- Manual `order` contains every current **active** goal exactly once
  (no candidate/paused/closed IDs). Order and dependencies are real backend
  writes; source provenance is separate from prerequisites. Turning automatic
  planning off does not stop running execution.
- Readback labels: `只读恢复已保存提交结果`, `只读恢复规划任务历史`.

### Actor context

`updateActorContext` sends `expectedContextVersion`, `idempotencyKey`,
`operation` (`correct`|`change`) and `reason`. The Owner background command
uses its own `expectedCurrentFactsRevision`; neither CAS substitutes for the
other. Private/cross-instance Actors are rejected by the backend.

### World events

Retry posts to `.../world/templates/{templateId}/runs/{runId}/retry` with
`expectedRevision`, `expectedRunRevision`, reason and the original key. The
receipt is only `{id, status:"queued", revision}`: validate the original run
ID and `revision == expectedRunRevision + 1`, then GET the run and validate
fid, world, template, run ID and minimum revision. A foreign-scope run is
rejected and recovery retained. Saved fields, the exact applied definition and
the recorded baseline are independent: preview/capture never changes place
fields, explicit restore may. A verified applied definition can be the
effective source at revision `0`; keep that zero. Missing publication is
unreadable, never an invented default.

### Self governance

Adopting a checked latest baseline updates both the pending command revision
and the open detail, and refreshes list, revisions and Owner reviews. A
forget/restore receipt followed by the same revision is consistent only when
status matches; otherwise keep GET-only recovery. Owner review is an
independent acknowledgement: it does not require the forget/restore status,
append a semantic revision or raise confidence. Restore appends a revision;
history and evidence/provenance are never rewritten.

### Configuration

First-attempt 422 keeps the editable draft and releases the record;
network/5xx keeps the frozen body. Stop calls
`cancelUnacceptedConfigurationCommand`: only a confirmed `cancelled` identity
is discarded, a committed one recovers its receipt, an unknown response keeps
it. Structured fields validate atomically before the write and focus the
failing field.

### Native change/blur (`FieldPort`)

`FieldPort.commit` forwards input and an immediate `change` for checkbox,
radio, select, date and datetime-local. `FieldPort.blur` forwards `focusout`
and submits `change` only for text-like/number controls. Never replay an
immediate change on blur: a synchronous redraw in `onchange` removes the
focused port and a second change re-enters `innerHTML` replacement. File
inputs keep their dedicated branch.

## Error matrix

| Condition | Required behaviour |
| --- | --- |
| Write accepted, GET fails or is older than receipt | Keep receipt; GET-only recovery, no second write |
| Same revision, projection differs from acknowledgement | Keep receipt, report incomplete readback |
| Response lost before acknowledgement | Keep frozen body/key; new input stays in the draft |
| Receipt arrives after the same slot reopened | Merge same-key acknowledgement only |
| 409 / baseline changed | Keep draft, reload authority, explicit adoption |
| World retry returns minimal receipt | Validate it, then read the run |
| Record storage unreadable or corrupt | Block new admission; offer reread/export |
| Checkable onchange redraws | Exactly one change; focusout and FormData valid |

Tests: `goal-planning-recovery`, `demo-replica-world`, `r11-domain-primitives`,
`demo-replica-memory`, `self-history-fixture`, `v3-persistent-command`,
`workspace-command-readback`, `provider-atomic-save`.

## Related

- [Feedback UX](feedback-ux-contract.md)
- [State management](state-management.md)
- [Quality guidelines](quality-guidelines.md)
