---
paths:
    - apps/core-go/internal/core/developing_self.go
    - apps/core-go/internal/core/evolution_overlay.go
    - apps/core-go/internal/core/evolution_overlay_test.go
    - apps/core-go/internal/core/evolution_persistence.go
    - apps/core-go/internal/core/evolution_persistence_test.go
    - apps/core-go/internal/core/personality_runtime.go
    - apps/core-go/internal/core/persona_action_capabilities.go
    - apps/core-go/internal/core/persona_action_service.go
    - apps/core-go/internal/core/persona_compilation.go
    - apps/core-go/internal/core/persona_detail_capability.go
    - apps/core-go/internal/core/persona_governance.go
    - apps/core-go/internal/core/persona_switch_rules.go
    - apps/core-go/internal/core/persistent_switch_assessment.go
    - apps/core-go/internal/core/persistent_switch_assessment_test.go
    - apps/core-go/internal/core/persistent_switch_gate.go
    - apps/core-go/internal/core/persistent_switch_gate_test.go
    - apps/core-go/internal/core/system_one_persona.go
    - apps/core-go/internal/core/owner_persona.go
    - apps/core-go/internal/core/owner_persona_detail.go
    - apps/core-go/internal/core/owner_persona_execution.go
    - apps/core-go/internal/core/owner_persona_execution_test.go
    - apps/core-go/internal/core/owner_persona_test.go
    - apps/core-go/internal/core/takeover_scope.go
    - apps/core-go/internal/core/tool_profile_scope.go
    - apps/core-go/internal/core/working_persona.go
    - apps/core-go/internal/core/working_persona_backfill.go
    - apps/core-go/internal/core/working_persona_chain_test.go
    - apps/core-go/internal/core/working_persona_fixture_test.go
    - apps/core-go/internal/core/working_persona_persistence.go
    - apps/core-go/internal/core/working_persona_test.go
    - apps/core-go/cmd/persona-backfill
---

# Persona Layer Contract

The three persona layers (Core Persona, Developing Self, Current State), the
multi-profile personality system and how profiles switch, slow evolution via
Reflection, the compiled Working Persona and the `persona.detail` query.
How a Foundation is first produced and normalised from the Owner description is
in [Initialization preparation](initialization-preparation-contract.md).

## 1. Layers and authority

- **Core Persona** — `fluctlights.core_persona`, Owner-governed and read-only to
  automatic processes. Groups: `identity`, `personality`, `behavioral_policy`,
  `life_profile`, plus `personality_system`. The legacy page-shaped columns
  are synchronized projections of the same instance, not separate evolution
  targets.
- **Personality system** — `core_persona.personality_system` declares profiles
  with stable semantic `id`s, `switching` rules, `takeover_rules` and
  cooldowns. `fluctlight_personality_runtime.active_profile_id` is the
  persistent dominant profile; `default` is a valid virtual not-yet-selected
  shared scope even when named profiles exist. Goals, intentions and directed
  relationships may carry `profile_id`; a missing scope is shared fallback.
  ContextProjection selects the active profile before compaction. Persona
  action Tools are only installed for multi-profile projections.
- **Developing Self** — one row per claim in `fluctlight_developing_self_claims`
  (`category`, `claim`, `value`, `confidence`, `evidence_refs`, `provenance`,
  `status`, `revision`, optional expiry/supersession); append-only history in
  `fluctlight_developing_self_revisions`. Sourced soft context; it can never
  mutate Core Persona.
- **Current State** — `fluctlight_inner_states` (`pad`, `mood`, `momentum`,
  `regulation`, `drives`, `conflicts`, `revision`, `last_updated_at`) plus the
  resolved current context. Server-initialised neutral; never produced by the
  initialization model. Numeric rules: [Cognitive runtime](fluctlight-cognitive-runtime.md).

Authority is domain-scoped, not a blanket ordering. Core Persona constrains
stable identity and behaviour. Actual body, wearing, inventory, scene and
activity come from their effective domain state and committed Tool results even
when persona prose or summaries disagree. Historical dialogue is evidence of
what was said, not proof that a state change happened.

## 2. Provider projection

- ContextProjection exposes canonical `core_persona`, `developing_self` and
  `current_state` plus the identity/personality/policy compatibility view.
  Frozen actions keep the projection captured at assessment; realization never
  re-reads mutable persona state.
- Main conversation and WakeUp send the compiled Working Persona (§5) as one
  `working_persona.portrait_text` field in the system persona section. It omits
  persistence IDs, revisions, timestamps and foreign keys but keeps semantic
  profile IDs so cognition can name the active profile. Current State,
  memories, goals, intentions, recent messages and
  `life_context.current_time/timezone` stay dynamic context sections — see
  [Prompt composition](prompt-composition-contract.md).
- Developing Self is not sent to chat contexts (main conversation, fact-only
  cognition and writer, takeover reply, WakeUp): a 2026-12-09 ablation with the
  chat model showed no measurable effect on replies (T-420). Reflection, daily
  review, native cognition, goal evaluation and the moment writer still read
  it (`developingSelfInContext`, `provider_context.go`).

## 3. Persona switching

Three triggers exist by design: a clock window (scheduled switch, Core), a
scene or conversation atmosphere (semantic switch, System One), and a
per-turn forced takeover (planned, see (2)). Profiles are stages of one
integrating self, not independent characters.

**(1) The character decides — current.** Native Tools executed through
`App.ExecuteTool`, inside the shared Eino loop or as direct commands:

- `persona.switch` — persistent. Validates declared rules, source/target
  profiles, cooldown (`switching.cooldown_seconds` persisted as runtime
  cooldown) and authorization; commits the `active_profile_id` transition once
  with one audited operation; the next run uses it too.
- `persona.takeover` — this run only. Commits/audits a per-run decision and
  returns `working_persona` (the target's saved portrait) without touching
  `active_profile_id`; the next run restores the persistent profile.
- **Scheduled switch** (`persona_switch_schedule.go`): a switching rule with
  `kind: persistent_deterministic` and `schedule: {start, end}` (24-hour
  `HH:MM` in the character timezone; windows may wrap midnight, start ≠ end)
  is evaluated by Core before the first model call of a run that has
  `persona.switch` installed. Inside the window, if the source profile matches
  and the target differs, Core prepares and executes `persona.switch` with
  operation `schedule_switch:<rule_id>:<window_start>`, then refreshes the
  context. The receipt makes it apply at most once per window (a later switch
  in the same window stands); a failed precondition (cooldown, revision)
  writes no receipt and is retried next run. A run that switched on schedule
  skips the System One gate. A deterministic rule without a valid schedule is
  disabled with `switch_schedule_invalid`. Clock windows are never sent to
  System One or a model, and are never inferred from condition text.
  The Owner declares and edits switching rules in the creation preview and on
  the profile page; an Owner foundation revision that changes
  `personality_system.switching` is rejected (422 `switch_rules_invalid`)
  unless every rule has a unique id, a declared target, a declared source
  different from the target (if any), kind empty/`persistent_semantic`/
  `persistent_deterministic`, a boolean `enabled` (if any), a valid window
  for a clock rule and a condition for a scene rule.
- **System One gate** (`system_one_persona.go`): before the first native response batch
  is released to the Tool node, System One evaluates the declared
  `persistent_semantic` switching rules (entering a place or scene, an
  atmosphere of the conversation) that apply to the current profile. Its state
  is the situation only: the current user input, the proposed reply, the
  actions (arguments only for scene-changing `scene_event`, `presence_event`,
  `life.activity.advance`; others by name) and the life-context scene
  (scene, activity, location, current time). Denied rules are
  recorded and the batch continues. If exactly one highest-priority rule is
  admitted and the persona runtime revision is unchanged, Core executes
  `persona.switch` for that rule, discards the original batch and refreshes the
  projection; equal-priority ties keep the original batch (`ambiguous_rules`);
  a changed revision records `persona_revision_changed` and refreshes. See
  [System One decision](system-one-decision-contract.md).
- A turn's `personality_decision` field in the final cognition/direct decision
  is a proposal, not an applied switch. Unauthorized proposals are removed and
  recorded (`persistent_switch_gate.go`); no keyword or server-side mood
  heuristic switches profiles.

**(2) Pre-publication forced takeover — planned (T-291).** After the reply
candidate is generated and before it is published, System One (falling back to
the LLM) checks the declared `takeover_rules`. On a hit, the target persona is
activated and this turn's reply is regenerated; the original candidate is never
published. The regenerated turn performs no further switch check and triggers
no switch (loop guard). Not implemented: the `takeover_judge`/`takeover_reply`
Agents exist but have no production caller, so do not rely on this path as
live.

**Owner-requested switch.** An Owner request enqueues an intent;
`ProcessOwnerPersonaSwitchIntent` runs the tool-free `persistent_switch`
assessment against only the requested target's declared conditions (Owner
confirmation is evidence of the request, never proof that another condition is
true), then commits under the original dual CAS. Provider I/O stays outside
transactions; failures settle bounded public codes only. This is the only
remaining use of the persistent-switch assessment.

### Scope after a switch

- `ToolExecutionRequest.WorkingProfileID` / `InvocationMetadata.WorkingProfileID`
  scope subsequent reads and mutations to the committed working profile.
  Relationships prefer owned rows over shared and exclude foreign-profile rows;
  shared memories keep only the current profile's perspective.
- The working persona includes the target's accepted evolution overlays. A
  missing overlay uses the declared baseline; a corrupt/unreadable overlay
  fails and never silently reverts to baseline.
- `CapabilityResult.ActingProfileID` attributes the actual reply;
  `replyProfileFromOutcome` gives Relationship settlement the profile that
  actually published, even if a later Tool changed the working profile.
- A failed final model response does not roll back a committed switch or reply.
  No outer second CAS or hidden judge/second-generation ceiling.

| Condition | Result |
| --- | --- |
| Unknown/disabled rule, wrong source/target, cooldown active | Explicit rejection; no scope escalation |
| Target overlay corrupt/unavailable | Error; no successful persona receipt |
| Takeover writes `active_profile_id` | Contract failure |
| Same operation, different payload/profile | Conflict |
| Final model fails after switch | Switch kept; run recorded failed |

## 4. Developing Self and evolution

```text
reflect({developing_self_candidates, memory_candidates, relationship_observations,
         drive_candidates, preference_candidates, trigger_candidates,
         personality_evolution_candidates, behavior_policy_evolution_candidates})
GET  /api/fluctlights/{id}/developing-self
POST /api/fluctlights/{id}/developing-self/{claimId}/rollback   {expectedRevision, reason}
POST /api/fluctlights/{id}/developing-self/{claimId}/forget     {expectedRevision, reason}
```

- Reflection V2 returns `developing_self_candidates` and allowlisted,
  profile-scoped `personality_evolution_candidates` /
  `behavior_policy_evolution_candidates`. Identity anchors, the
  `personality`/`behavioral_policy` baselines, Owner/security/permission/
  provider/infrastructure fields and legacy `personality_candidates` /
  `self_model_candidates` are automatic-read-only; a legacy key makes the
  structured result invalid.
- Accepted slow-evolution candidates pass evidence, confidence, max-delta and
  cooldown policy, then write separate revisioned overlays. The evidence bar is
  a count of distinct live evidence (numeric ≥ 3, categorical ≥ 4): the
  candidate's own refs plus those of earlier reflections that pushed the same
  field in the same direction. The proposed wording of a categorical value
  need not repeat; repeating the same facts in more windows adds nothing
  (`persona-evolution.policy.v2`); ContextProjection
  composes a bounded `effective_persona` without rewriting the baseline.
  Rollback appends a compensating revision.
- Every Developing Self mutation records an outcome (`accepted`, `rejected`,
  `conflict`, `rollback`, `forgotten`) with reason code, evidence refs,
  confidence, provenance, source window and revision/CAS. Evidence must belong
  to the Fluctlight's reflection window; aliases of one fact count once;
  repeated claims without new evidence are no-ops.
- Owner governance uses explicit rollback/forget with CAS, never arbitrary JSON
  replacement. Reflection validation and watermark rules:
  [Cognitive runtime](fluctlight-cognitive-runtime.md).

| Condition | Result |
| --- | --- |
| Candidate targets Core Persona or unknown category | Reject with bounded diagnostic; Core untouched |
| Missing/foreign/duplicate evidence, confidence outside `0..1` | Reject or `insufficient_evidence` |
| Stale reflection window or claim revision | Conflict; newer state kept |
| Owner rollback/forget with stale revision | Conflict; claim and ledger unchanged |
| Too little distinct evidence / low-confidence / forbidden overlay | Deferred (`insufficient_evidence`) / rejected; baseline and effective persona unchanged |
| Current State missing in a read model | Bounded empty snapshot; never a synthesized change |

Bad: three aliases of one fact satisfy an evidence count, or one positive user
reaction changes `personality.agreeableness`. Correct:
`applyDevelopingSelfCandidateTx` writes an evidence-backed claim and Core
Persona stays Owner-governed.

## 5. Compiled Working Persona

```text
App.CompileWorkingPersona(ctx, PersonaCompilationInput) -> CompiledWorkingPersona
App.BackfillWorkingPersonas(ctx, ownerID, fluctlightIDs, all, apply)
App.VerifyWorkingPersonasReady(ctx) -> error        // API and Worker startup
public.fluctlight_working_personas(fluctlight_id, profile_id, source_revision, source_hash,
    overlay_revision, rules_version, budget_runes*, status, compiled_json)
// *budget_runes is a retired NOT NULL column filled with a fixed value; never read.
go run ./cmd/persona-backfill --owner <id> (--fluctlights a,b | --all) [--apply]
```

- Compilation triggers: creation, accepted Foundation revision/rollback,
  accepted stable persona overlay, or a changed rule version — for every
  declared speaking profile. Ordinary conversation, affect, schedule, clothing,
  Memory, Developing Self and unrelated Reflection revisions never compile.
  `portrait_overlay_revision` is the maximum effective persona overlay
  revision, not `fluctlight_evolution_states.revision` (which also moves for
  non-persona domains).
- The `persona_compilation` Agent uses the `initialization` model role and
  `json_object` transport. Its response has one field, `portrait_text`; Core
  binds profile and source metadata. The text must be non-empty; one semantic
  repair call is allowed. Portrait length is not capped: no rune target is sent
  to the model, the response schema has no `maxLength`, and Core never rejects
  or truncates a long portrait. A persisted `working_persona_budget` setting is
  ignored (Owner decision: no app-level caps). The compiler sees shared
  identity/life facts, the selected profile, accepted overlays and filtered
  shared mechanisms — never sibling profile bodies, switching/takeover rules,
  transient state or provenance bookkeeping. Blank-slate uses a deterministic
  local portrait.
- Compile outside the transaction, then publish source and portraits in one
  short transaction with revision/overlay checks. A non-persona
  Foundation change may carry a portrait forward when the filtered source hash
  is unchanged. Older rows with `facts` stay readable.
- Main and WakeUp load exactly one saved portrait matching source
  revision/hash, overlay revision, rule version and budget; there is no
  full-persona fallback. Startup fails until backfill has run.
- `persona.detail` (read-only): `list` returns section IDs/descriptions; `read`
  returns `profile_id`, source/overlay revisions, a 2048-rune segment and
  `cursor`/`next_cursor`/`has_more`; `history` marks Foundation wording as
  historical. Core binds owner/resource/speaking profile — model arguments
  cannot choose an identity. Results are Tool data, never system instruction.
- Backfill previews by default; `--all --apply` is an explicit paid operation.

| Condition | Result |
| --- | --- |
| Missing/stale portrait, changed rule version | `working_persona_missing` / `working_persona_version_mismatch`; no source dump |
| Empty text | Reject; at most one repair; nothing published |
| Foundation/overlay changes during compilation | CAS conflict; prior consistent portrait kept |
| Backfill dry run or current row | `would_compile` / `skipped`; no model call |
| Foreign Owner/profile, invalid section/cursor | Authorization / not-found / invalid-arguments; no data |

## Tests

`takeover_scope_matrix_test.go`, `persona_switch_schedule_test.go`, `persona_tool_overlay_test.go`,
`working_persona_chain_test.go` and the Developing Self / overlay suites run
against real PostgreSQL with controlled Provider requests. Real Provider cases
(`TestFormalAgentE2E/persona_compilation`, `conversation_persona_detail`) are
separate serial evidence — see [Quality guidelines](quality-guidelines.md).

## Related

- [Initialization preparation](initialization-preparation-contract.md) — Foundation analysis, normalization, activation
- [Cognitive runtime](fluctlight-cognitive-runtime.md) — Reflection, numeric state
- [System One decision](system-one-decision-contract.md) — persona gate
- [Structured turn](structured-turn-contract.md) — Tool execution boundary
- [Reply expression](reply-expression-contract.md) — how the Writer uses `portrait_text`
