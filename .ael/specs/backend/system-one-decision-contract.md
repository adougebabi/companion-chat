---
paths:
    - apps/core-go/internal/ai/decision
    - apps/core-go/internal/core/system_one_context.go
    - apps/core-go/internal/core/system_one_context_test.go
    - apps/core-go/internal/core/system_one_decisions.go
    - apps/core-go/internal/core/system_one_diagnostics.go
    - apps/core-go/internal/core/system_one_diagnostics_test.go
    - apps/core-go/internal/core/system_one_persona.go
    - apps/core-go/internal/core/system_one_test.go
    - apps/core-go/internal/core/system_one_three_tool_test.go
    - apps/core-go/internal/core/system_one_tools.go
    - apps/core-go/internal/core/system_one_wakeup_gate_test.go
    - apps/core-go/internal/core/system_one_wakeup_integration_test.go
    - apps/core-go/internal/core/tool_preselect.go
    - apps/core-go/internal/httpapi/system_one.go
    - apps/core-go/cmd/system-one-config
    - apps/core-go/internal/migrations/system_one_decisions.go
    - apps/core-go/internal/migrations/system_one_one_minute.go
    - apps/core-go/internal/migrations/system_one_timeout.go
    - apps/core-go/internal/migrations/system_one_timeout_test.go
    - apps/core-go/internal/migrations/media_system_one.go
---

# System One Decision Contract

## Scope

System One is the external small-model decision service. It
answers bounded multiple-choice questions at fixed decision points. It is a
selection adapter over existing execution — not an Agent, loop or fallback
model — and it never grants resource rights.

## Signatures

- `decision.Service.Decide(ctx, point, scope, state, candidates) ([]Result, error)`
- `decision.Service.DecideWithBatchState(ctx, point, scope, candidates, stateForBatch)`
- `Result.Admit(ctx) (Outcome, error)`; `Result.Finish(ctx, status, reason, actionID) error`
- Outcomes: `yes`, `no`, `use_original`.
- Wire: `POST <endpoint>` (default `http://127.0.0.1:8010/v1/systemone`) with
  `{state: string, questions: {id: {type:"choice", instructions, criteria}}}`;
  response `{answers: {id: {choice, confidence, probabilities}}}`.
- Owner settings key `system_one`; encrypted credential purpose `system_one:systemone`.
- `GET /api/diagnostics/system-one-decisions` → `{items, next_cursor, snapshot}` with
  explicit snake_case filters (Owner only).
- `POST /api/settings/system-one/test-connection` with `{}`: manual, no business effect.
- CLI `system-one-config --endpoint <url> [--disable] [--media-only --backup <new-file>]`.
- Tables `system_one_decisions`, `system_one_deferrals`; spool dir
  `FLUCTLIGHT_SYSTEM_ONE_SPOOL_DIR` (default `/var/lib/fluctlight/kev`, one per process).

Migration `0121_system_one` keeps Owner settings, CAS revisions and encrypted
credentials. Old ciphertext still authenticates with its original purpose.
The canonical SQL names are writable views of the existing audited tables.
Historical HTTP routes, Temporal history markers, spool mounts, backup volume
identities and provider model IDs retain compatibility.

## Decision points

`decision.Points`: `runtime.wakeup`, `runtime.reflection`,
`goal.completion_check`, `goal.replenish_plan`, `tools.select`,
`persona.switch`, `context.select`, `media.subject_route`,
`media.capture_plan`, `media.view_plan`, `world.event.admit`,
`reply.media_claim`.

`Config.Allows(point)` = global `enabled` AND the point flag; `media.*` points
additionally require `media_enabled`. Missing media point keys and a missing
`reply.media_claim` key default to on. The `kev_decisions` decision-point check
is widened idempotently on every migration run
(`systemOneReplyMediaClaimPointSQL`).
Saved configs must contain the first seven points; unknown keys are rejected.

## Defaults (`decision.DefaultConfig`)

| Field | Default | Bounds |
| --- | --- | --- |
| `enabled` | false | — |
| `media_enabled` | false | — |
| all point flags | true | — |
| `timeout_ms` (per request) | 60000 | 50–60000 |
| `budget_ms` (shared stage) | 60000 | ≥ timeout, ≤ 120000 |
| `concurrency` | 1 | 1–16 |
| `batch_size` (questions/request) | 8 | 1–8 |
| `request_bytes` / `response_bytes` | 256 KiB / 1 MiB | bounded |
| `strategy` | `choice_guarded` | or `choice_argmax` |
| `min_probability` / `min_margin` | 0.65 / 0.15 | [0,1] |
| `max_deferrals` / `deferral_seconds` | 3 / 60 | 1–100 / 1–86400 |
| `retention_days` | 7 | 1–90 |

Defaults apply only when the setting is absent. Saved Owner settings are never
silently overwritten; a forward migration may change a saved value only when
the Owner explicitly asked for it (the existing one-minute timeout migration
raised the request timeout and a shorter stage budget once, preserving every
other field and later edits). A connection test does not enable saved settings.
Timeouts and stage budgets are wall-clock bounds, never token limits.

## Core rules

- Disabled points build no candidates and make no HTTP call.
- Parent cancellation ends the business request (no fallback work). Only child
  timeout, invalid response, size/budget failure or unavailable settings fall
  back to the original path for the affected question/batch.
- Answer parsing (`ParseChoiceAnswer`) binds to the question's criteria: every
  probability key must be an offered choice, finite in [0,1], sum to one and
  agree with the selected argmax. `unclear`/`unknown`, or (guarded) below
  `min_probability`/`min_margin`, → `use_original` with
  `abstained_or_guarded`.
- Batches carry only their own candidates' state (`DecideWithBatchState`).
  Deadline causes are distinguished: `request_timeout`, `budget_exhausted`,
  `stage_budget_exhausted`, `request_cancelled` (also during body reads).
- The complete raw response and each raw answer are durably stored before
  adoption. If PostgreSQL fails, a bounded fsync'd append journal is used
  (process lock, torn-tail quarantine, capacity limit); if both fail, original
  path with `audit_unavailable`. Import is by stable identity/recorded_at,
  never replays business effects; retention deletes only bounded batches.
- `Admit` rechecks the config version: a changed config yields
  `original_used/config_changed`, disable yields `discarded_after_disable`,
  unreadable settings `settings_unavailable`. A stored model `yes` stays `yes`
  in the audit even if not applied.
- Settings read failures emit bounded `system_one.unavailable` diagnostics,
  distinguishable from disabled configuration. Each System One HTTP batch also
  appears once in model-call diagnostics.

## Points in detail

### Automatic gates (`runtime.wakeup`, `runtime.reflection`, `goal.completion_check`, `goal.replenish_plan`)

`systemOneAutomaticGate` asks "should this eligible automatic process run now?".
Only an admitted `no` defers: a `system_one_deferrals` row stores count and
`deferred_until = now + deferral_seconds`; WakeUp returns
`{status:"deferred", reason:"system_one_deferred", not_before}`, Reflection/Goal flows
keep their watermarks, attempts and `available_at`. `yes`, `unclear`,
disabled, unreadable settings, service failure or deferral persistence failure
run the original process. Reaching `max_deferrals` records
`max_deferral_original` and runs the original. Manual WakeUp skips the gate;
a sleeping Fluctlight records a sleeping cycle before any System One call.
A deferral never marks an event processed or a task complete.

### `tools.select` — chat tool preselection

Only the conversation-cognition Agent preselects (`preselectChatTools`):

1. Embeddings rank every second-tier tool's purpose (`chatToolPurposesZH`,
   else directory purpose) against the latest message plus up to four prior
   turns.
2. If `tools.select` is enabled, System One answers one choice question over
   the top 8 candidates plus `none`. Below the guard, tools with probability ≥
   0.25 (max 3) are used unless `none` is most likely.
3. Otherwise the chat text model answers the same question
   (`chat_tool_preselect_v1`, max 3).
4. Otherwise the top 3 embedding matches.
5. No embeddings: nothing preselected.

All stages share one 10 s budget (embedding ≤ 4 s, System One ≤ 20 s, LLM ≤
15 s, each capped by what remains). Preselection never fails the turn; the
trace is recorded as `chat.tools.preselected`. Preselected tools join the first native request. A single
`capability_catalog({"names":[]})` opens all enabled tools installed for that run,
including their parameters, for the next native request. The first-stage top
eight only ranks candidates. See [Tool availability](tool-availability-contract.md).

### `persona.switch`

Entry (1), current: the character switches through native tools
`persona.switch` (persistent) or `persona.takeover` (this turn). When
`persona.switch` is installed and the point enabled, the gate
(`system_one_persona.go`) inspects the complete model response, including its tool
batch, before it is released to the tool node (once per run; streams are
consumed with a 2 MiB bound; skipped in a run that already switched on
schedule). It asks one question per enabled declared `persistent_semantic`
switch rule applicable to the active profile; `persistent_deterministic`
clock rules are evaluated by Core and never sent (see
[Persona layer](persona-layer-contract.md)). The state is
`{active_profile, current_input, reply, actions, scene}`: the reply text, the
arguments only of scene-changing actions (`scene_event`, `presence_event`,
`life.activity.advance`, others by name) and the life-context scene, activity,
location and current time — never the full current state. On a single
highest-priority `yes`, Core prepares the switch, rechecks the persona
revision, and executes the independent `persona.switch` Tool with operation
`system_one_switch_<id>` and the expected revision; the proposed batch is discarded
and the turn regenerates against refreshed context. The committed switch
(invocation with that operation ID and its receipt) is appended to the turn's
ADK trace, because settlement extends the current-facts CAS through the trace
receipts; without it every reply after the switch fails `current_facts_stale`
(T-376). Ties → `original_used/
ambiguous_rules`; stale revision → refresh; `no` keeps the profile. Rejected
proposals are excluded from Agent events/ExecutedToolCalls via request-scoped
callbacks; no synthetic native IDs or Tool successes.

Entry (2), planned (T-291): after the reply candidate and before publication,
System One (LLM fallback) checks takeover rules; on a hit the target persona is
activated and this turn's reply regenerated, with no further switch check in
the regenerated turn. `RunTakeoverJudge`/`RunTakeoverReply` exist but have no
production callers. The tool-free persistent-switch assessment
(`RunPersistentSwitchTask`) is used only for Owner-requested switches.

### `context.select`

Only recalled material is a candidate: optional active, resident and retrieved
memories and conversation summaries. Runtime facts (schedule, wardrobe,
relationships, communication and current state) are the character's current
reality and always stay; required fragments and protocol history are never
candidates. All candidates go through one `DecideWithBatchState` call (batched
by `batch_size`). Each question is in Chinese and carries its own fragment as
plain text (its `content`/`summary` wording, plus open threads), with criteria
yes = 有帮助，应该保留 / no = 和当前输入无关 / unclear; the shared state is only
`当前输入：<input>`. An admitted `no` drops that fragment; anything else keeps
it. Selection starts before persona loading on a frozen copy, with a
60 s whole-stage wall clock (settings, queue, HTTP, audit); an earlier request
timeout or parent cancellation wins. Expiry, partial or unavailable results
keep the complete original input. Only the consumer handoff marks answers
applied; late results finalize as `original_used`; slow audit writes never
extend the wait.

### `media.*`

Subject route, capture plan and view plan questions (multi-choice; a mixed
second batch may carry per-question points, each rechecked at Admit). Off
switches mean no media HTTP. Details in
[Media capture plan](media-capture-plan-contract.md).

### `reply.media_claim`

Direct private reply only, before the reply Tool executes
(`reply_media_claim.go`). Asked only when the image plugin is enabled, this
turn has no `media.image.generate` invocation and no earlier correction, and a
local cue (拍了张、照片、截图、插画、发过去、给你看 …) matches a speech or action
part; thought parts are never checked. One choice question: does the reply say
the character has already taken a photo or sent a picture now (plans, offers,
refusals, hypotheticals, remembered pictures and gestures are `no`)? State:
`{current_input, speech, action}`. An admitted `yes` returns the reply to the
model once as `rejected` / `reply_media_claim_without_image` (call the image
tool first, or rewrite without the claim); the next reply is published as it
is. `no`, unclear, disabled or any failure never holds the reply.

### `world.event.admit`

Mandatory gate: a generated world event enters the executable store only with
an admitted audited `yes` and a still-current config at commit. Disabled,
unclear, `no` or failure never admits (no original-path fallback). See
[Shared world](shared-world-contract.md).

## Error matrix

| Condition | Behaviour |
| --- | --- |
| Global/point disabled | Zero HTTP; original path |
| Parent cancelled | Cancelled error, no fallback |
| Invalid envelope / question ID mismatch / oversize | Batch original, evidence labelled |
| Unknown choice, bad distribution | Original for that question |
| Config changed after response | `original_used/config_changed` |
| DB and spool unavailable | Original, `audit_unavailable` |
| Torn journal tail | Quarantine tail, keep complete rows |
| Automatic gate `no` | Defer up to `max_deferrals`, then original |
| `world.event.admit` not `yes` | Not admitted |
| `reply.media_claim` not `yes`, or already corrected this turn | Reply proceeds |

## Tests

`ai/decision/decision_test.go`, `system_one_test.go`, `system_one_context_test.go`,
`system_one_diagnostics_test.go`, `system_one_wakeup_gate_test.go`,
`reply_media_claim_test.go`,
`system_one_wakeup_integration_test.go`, `tool_preselect_test.go`,
`tool_preselect_budget_test.go`, `migrations/system_one_timeout_test.go`. Temporal
tests cover durable deferral and manual override. Live System One probes
(`live_system_one_preselect_test.go`) are opt-in and separate from controlled HTTP.

## Related

- [Tool availability](tool-availability-contract.md)
- [Prompt composition](prompt-composition-contract.md)
- [Fluctlight autonomy](fluctlight-autonomy-contract.md)
- [Persona layer](persona-layer-contract.md)
- [Diagnostics](fluctlight-diagnostics-contract.md)
