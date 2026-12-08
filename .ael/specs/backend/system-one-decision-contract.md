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
    - apps/core-go/internal/core/reply_effects.go
    - apps/core-go/internal/core/turn_reading.go
    - apps/core-go/internal/core/reply_effects_test.go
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
`reply.media_claim`, `reply.outfit_claim`, `reply.promise_claim`,
`reply.plan_claim`, `reply.affect`, `reply.relationship`,
`reply.goal_relevance`.

`Config.Allows(point)` = global `enabled` AND the point flag; `media.*` points
additionally require `media_enabled`. Missing media point keys and missing
`reply.*` keys default to on. The
`kev_decisions` decision-point check is rebuilt idempotently on every migration
run when it lacks any point in `systemOneDecisionPointNames`
(`systemOneReplyMediaClaimPointSQL`); a new point is added to that list.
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

### `reply.*` — reply effects

The person's requests are acted on before the reply (turn actions, T-411,
[Act Before Speech](turn-actions-contract.md)); the reading below covers what
the character does on her own and skips any effect already executed this
turn.

Direct private reply (`reply_effects.go`, T-384) and, after publication, every other character message (T-397). The character model
expresses and decides; it does not have to remember to call side-effect tools.
When the model submits the direct reply, before that reply enters the turn
trace, System One reads it and Core runs what it says happened:

1. One request, state `{current_input, speech, action}` (thought parts are
   never read):
   - `reply_image` (point `reply.media_claim`, yes/no): does the reply say the
     character takes a photo, sends a picture or shows an image now? Plans,
     offers awaiting an answer, questions, refusals, hypotheticals and
     remembered pictures are `no`.
   - `reply_image_subject` (same point, choice `me` / `me_with_others` /
     `others` / `nobody`): who is in the picture.
   - `reply_outfit` (point `reply.outfit_claim`, yes/no): does the reply say
     the character changes into, puts on or takes off clothing now?
   - `reply_promise` (point `reply.promise_claim`, yes/no): does the reply make
     or accept a promise with the other person to do something later, with or
     without a set time?
   - `reply_plan` (point `reply.plan_claim`, choice `now` / `later` /
     `none`, T-409): does the character change what they are doing or their
     own schedule, and when? `now` (setting off or starting something at
     once, getting ready to leave now, on the way) runs `schedule.replan`
     with `go_now`; `later` (moving, cancelling or adding something later)
     runs the planner; `none` (keeps doing what they were doing; plans only
     talked about, suggested, asked or promised) runs nothing. One choice
     replaces two yes/no questions that both had to agree (observed 12-08:
     "这就出门！" scored "changes plans" no 0.61). Not asked when the model
     already called `schedule.edit` or `intention.schedule` this turn.
   - Turn reading (T-386, `turn_reading.go`; no tool, settled with the
     reply): `reply_affect` (point `reply.affect`, choice `much_better` /
     `better` / `none` / `tense` / `worse` / `much_worse`): how the exchange
     moved the character's feelings; `reply_relationship` (point
     `reply.relationship`, choice `closer` / `none` / `distant`);
     `reply_goal` (point `reply.goal_relevance`, asked only when the
     projection offers active Goals: up to four under `goal_N` labels with
     their description as criteria, plus `none`).
   A claim question is asked only when its point is enabled, the tool is
   enabled, installed for the run and not already called this turn (by the
   model or by Core); a reading question only when its point is enabled.
2. Only after an admitted outfit `yes`: one question per slot that has other
   owned, available, not-worn items (point `reply.outfit_claim`). Choices are
   `keep` (names the current wearing) and the slot's items under short labels
   (`item_N`, description as criteria); the label maps back to the item ID in
   Core, so only owned available IDs can be chosen.
3. Core runs, in order: `wardrobe.wear` (`mode: outfit`, chosen IDs as the
   garments of a whole outfit, T-410; see [Act Before Speech](turn-actions-contract.md));
   `schedule.replan` with an `intent` quoting the current input, speech and
   action and asking to change only what the character stated (going
   somewhere now starts now; a place missing from the world is proposed through
   the planner's `new_places`); `promise.propose` with arguments from one
   structured call (`reply_action_check` / `reply_effect_promise_v2`, routed to
   the chat text model unless configured otherwise: `is_promise`, title, `has_time`,
   RFC3339 window, activity, place — a missing, invalid or past time records
   the promise without a time); then
   `media.image.generate` (`intent` from the current input, speech and action;
   `capture.in_frame` from the subject answer, `me` when it abstains). Both go
   through the invoker's ordinary `ExecuteWithID` path under call IDs
   `reply_effect_<digest>` bound by `RecordCoreToolCall` to the reply's model
   request at tool index ≥ 1000, so validation, receipts, diagnostics and
   settlement are the model's own. Because they run before the reply is
   appended, settlement chains their authority receipts ahead of the reply's.
   A reply about to be sent back for a same-batch schedule/wardrobe refresh
   runs nothing.

Admission by question (T-396, `reply_reading_policy.go`). The small System
One model spreads probability over neighbouring options, so the global guard
alone dropped nearly every reading. Each answer still records the global
policy outcome; Core then judges it with `Result.AdmitAnswer` (the audited
answer while its configuration is still in force):

- Readings — `reply_affect` sums options by direction (better =
  much_better+better, worse = worse+much_worse, tense, none); `reply_relationship`
  and `reply_goal` take each option as a direction. The leading direction is
  taken when its share is ≥ 0.45 and ≥ 0.10 ahead of the next; within
  better/worse the stronger option wins ties. Otherwise nothing is read.
- Actions — `reply_image`, `reply_outfit` — are taken when
  `yes` is the single most likely answer and holds ≥ 0.35 (observed: a reply
  saying it sent the picture scored yes 0.41 / no 0.36 / unclear 0.22; a
  refusal scored yes 0.37 / no 0.42). `reply_image_subject` and the outfit
  slot questions take the leading option under the reading rule; an
  unresolved subject still defaults to `me`, an unresolved slot is kept.
- `reply_plan` — the plans change when `now` + `later` together hold ≥ 0.35
  and more than any other option; the more likely of the two says when, `now`
  on a tie. A guarded answer is taken as it is.
- `reply_promise` — a guarded `yes` records the promise. A guarded-out answer
  with p(yes) ≥ 0.35 and above p(no) is tentative: the extraction's
  `is_promise` must be true, otherwise nothing is recorded
  (`reply.effects.skipped`, `tentative_promise_not_confirmed`).

Every reply's questions are recorded as `reply.effects.read` (question,
choice, probabilities, global outcome, rule, outcome); a reply for which no
question is asked records `reply.effects.skipped` with the reason.

Every path that sends a character message to the person is covered (T-397).
The direct main reply is read before it commits (above). The fact-only Writer,
WakeUp proactive messages and resumed drafts only have text once published:
after `conversation_reply` completes, System One reads the committed message
(canonical text split into speech and action; the inner voice is dropped) and
Core runs the same claim questions and effects under call IDs derived from the
message ID. A replayed or duplicate-suppressed publication runs nothing; a
picture is not generated when the message already carries media. The same
request asks the turn-reading questions (T-398); the reading travels on the
reply's own trace result as `turn_reading` (`ADKCapabilityTrace.AnnotateResult`)
and settles with the run that consumes the trace: a conversation turn applies
it to the frozen decision exactly like the direct reply (appraisal, goal
candidates, one relationship step with the speaker, evidence the turn's
source fact); a WakeUp applies the appraisal (source: the WakeUp fact) and one
relationship step with the conversation owner, inside a savepoint — a reading
that cannot settle is recorded as `reply.turn_reading.unsettled` and never
loses the WakeUp record. WakeUp readings link no goal.

The turn reading is stored on the private reply run under the reply's call
ID and applied when that reply is prepared: Core writes the appraisal into the
frozen decision from a fixed policy table (direction → reward, loss,
social_threat, controllability, expected_effect, relevance;
`relationship_significance` 0.6 when the relationship moved; evidence
`current_message`), replacing any model-written numbers, and `none` writes no
appraisal (no state revision). A chosen goal label becomes a
`goal_event_candidates` entry for that Goal ref, so the unified settlement
links the message and queues `goal.evaluate`. `closer` / `distant` revises
the relationship with the speaker in the reply transaction (see
[Cognitive runtime](fluctlight-cognitive-runtime.md)). Each reading is
recorded as `reply.turn_reading`.

Nothing is invented: a failed or handled receipt stays the turn's outcome
(the next turn reads the real wearing and recent outcomes); a confirmed outfit
change that matches no owned item wears nothing
(`reply.effects.outfit_unresolved`). `no`, unclear, disabled points and any
System One failure run nothing and never hold the reply
(`reply.effects.unavailable`). Every run is recorded as
`reply.effects.applied` with status, error code and cause. The reply is never
returned to the model because of what it says about a picture or clothes.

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
| A `reply.*` claim not admitted under its rule, or its tool already called this turn | Nothing run; reply proceeds |
| Promise extraction fails or is invalid | No promise; `reply.effects.unavailable`; reply proceeds |
| Reply-effect tool fails | Receipt kept as the outcome; reply proceeds |
| Turn reading unclear, `none`, disabled or System One fails | No appraisal, relationship or goal change from the reading; reply proceeds |

## Tests

`ai/decision/decision_test.go`, `system_one_test.go`, `system_one_context_test.go`,
`system_one_diagnostics_test.go`, `system_one_wakeup_gate_test.go`,
`reply_effects_test.go` (unit and DB turns: narrated picture, narrated outfit, outfit then picture, timed and untimed promise; replan intent),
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
