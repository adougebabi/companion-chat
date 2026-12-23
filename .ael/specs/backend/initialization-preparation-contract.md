---
paths:
    - apps/core-go/internal/core/persona_preparation.go
    - apps/core-go/internal/core/structured_termination.go
    - apps/core-go/internal/core/studio_foundation.go
    - apps/core-go/internal/core/studio_catalog.go
    - apps/core-go/internal/core/wardrobe_preparation.go
    - apps/core-go/internal/workflow/creation_order.go
    - apps/core-go/internal/workflow/persona_preparation.go
    - apps/core-go/internal/httpapi/browser/creation_analysis.go
---

# Initialization and Preparation Contract

How a character is analysed, activated and prepared up to its first WakeUp,
and how Studio character templates feed that path. Persona semantics (Core
Persona, Developing Self, switching) live in
[Persona layer](persona-layer-contract.md); browser draft/preview state in
[State management (web)](../frontend/state-management.md).

## Analysis

- Input is exactly one of: description text, structured JSON, or a published
  template selector `resourceId`/`resourceVersion`. Description limit is
  60,000 UTF-8 bytes at browser, boundary and Core
  (`InitializationDescriptionMaxBytes`); nothing truncates, oversized input is
  rejected before the Provider.
- One generation task per attempt, `response_format.type=json_object` (not the
  constrained `json_schema` path) with the canonical vocabulary/skeleton in the
  prompt. Ten-minute Provider timeout; no output cap or token headroom gate
  ([Prompt composition](prompt-composition-contract.md)). One physical
  generation per Owner attempt, even for malformed output; a complete fenced
  JSON object is accepted, prose/partial output is not.
- `finish_reason=length` is never a successful final JSON even if it parses:
  typed `initialization_response_truncated`, no repair, no activation
  (`structured_termination.go`). Non-empty unparseable output →
  `initialization_response_invalid_json`. Timeout/cancel identity takes
  precedence (`initialization_provider_timeout`); partial persona text never
  appears in the public error.
- Every user-triggered analysis gets a fresh `initialization-analysis:*`
  correlation and Provider idempotency identity; separate clicks never replay a
  cached invalid result.
- A successful analysis is persisted as an immutable Owner-scoped source
  (original text/digest, Provider/model, prompt/schema versions,
  classification/evidence, derivations, coverage, structured projection) and
  returns `analysis_id` plus diagnostic `correlation_id`. Source ordering uses
  the admission timestamp captured before Provider I/O, so a slow older response
  cannot supersede a newer one.

### Normalization and validation

- Safe structural normalization runs before validation: missing schema version,
  empty relationship/goal/intention arrays, `developing_self.claims`,
  extensions, null identity placeholders, empty Life Profile containers, a
  single-profile scaffold when no profiles were proposed; missing analysed
  fields become null, missing containers typed empties.
- Mechanical alias mapping before defaults: `profession/location/values` →
  `occupation/residence/core_values`, intention `description` → `action`,
  `linked_goal_id` → goal index, relationship `actor` → `target_actor_id`,
  `type/intimacy` → open role label. No keyword classification of prose.
- Optional malformed values keep their originals in
  `extensions.recovered_fields` with `extensions.initialization_warnings`;
  invalid timezone becomes null with a warning (device timezone is the explicit
  activation fallback); unknown takeover targets are kept as non-executable
  rules. Never invent relationship meaning or goals.
- Before the preview is stored, initial goals (analysed and standard JSON)
  pass the life-goal screen of the [Goal planner](goal-planner-contract.md)
  (T-421). A chat strategy or a goal needing online shopping/delivery leaves
  `initial_goals`; its original and those of its intentions stay in
  `extensions.recovered_fields` with a preview warning so the Owner can add
  it back; the remaining intentions keep pointing at the same goals.
- `life_profile.relationship_seeds` stays in the Life Profile.
  `prepareInitializationResponse` validates both `initial_relationships` and
  `relationship_seeds` (activation falls back to the latter when the former is
  empty): arrays of objects targeting the Owner alias (`actor_user` or a
  supported human alias), optional `profile_id` resolving to a declared profile
  or the shared scope. Prose seeds, foreign/self targets and undeclared profiles
  fail. `active_profile_id=default` is a valid virtual shared scope.
- A result with no source-supported semantics →
  `initialization_response_semantic_empty` (retryable); it never becomes a
  neutral default Persona. Remaining invalid values → 422
  `initialization_persona_invalid` with `details.correlation_id` and
  `details.validation_error.{type,path}`; logs carry only those fields.

## Activation

- `activate_creation` submits the explicit `analysis_id`. Core serializes
  analysis persistence and activation on the Owner row and accepts only the
  latest successful unlinked source, linking it to the initialization
  Foundation revision. Missing and wrong-owner IDs look the same publicly.
- The typed preview may be edited (Core Persona, Developing Self, extensions,
  goals, intentions, `actor_user` relationships); authority is the explicit
  source ID plus freshness, not a digest of the model output. A replay must
  match the linked source and frozen activation payload.
- The Owner's chosen name is applied to shared identity and every profile name
  before compilation; profile IDs, nicknames, source prose and the analysis
  stay intact. Persisted `portrait_text` never contains a template name.
- Current State is server-initialized, never model-generated. Modes are
  `llm_defined` and `blank_slate`; blank-slate carries no Foundation
  (`blank_slate_foundation_forbidden`), uses safe defaults and a
  deterministic portrait with no model call.
- Errors: `activation_analysis_required`, `activation_analysis_invalid`,
  `activation_analysis_stale` (conflict), `activation_persona_invalid`,
  `activation_request_conflict`, `activation_persistence_failed`, each with an
  activation correlation ID; never raw DB/Provider text or Persona content.
- A known first-attempt 400/422 returns the Owner to editable input with the
  field path; an unknown outcome keeps the original command identity and never
  starts a second activation.
- The source text appears only in the collapsed Owner-only detail panel
  (private, no-store); prompts, logs, Diagnostics and exports omit it.

## Preparation and bootstrap order

- `AdmitFluctlight` / `AdmitFoundationDecisionExpected` persist the source and
  a `persona.compile` intent atomically. `ProcessPersonaPreparationIntent` runs
  the compiler outside any transaction and publishes under
  source/lifecycle/habits/overlay CAS; a source revision change or retirement
  during compilation discards the result.
- A failed compile keeps the saved source. Detail `persona_preparation` shows
  pending/running/failed/ready, revision, intent identity and `can_recover`.
  `POST /api/fluctlights/:fid/persona-preparation/recover`
  `{expectedRevision, idempotencyKey}` creates exactly one new intent; stale
  revision conflicts first. Chat admission while preparing/failed:
  [Workflow](fluctlight-workflow-contract.md#persona-preparation).
- Bootstrap order, enforced before ranking/`LIMIT` by `creationStageReadySQL`
  and only for creations with an initialization `persona.compile`:

  world binding → persona compile → `wardrobe.initialize` (also needs the
  world binding) → initial `schedule.current_day` (after wardrobe completed) →
  `visual_identity.initialize` (after wardrobe, and after the initial Schedule
  is accepted or has definitively failed/degraded) → `wake_up.current` (needs
  an accepted Schedule).

  A failed initial Schedule releases visual initialization in degraded state;
  WakeUp still waits for an accepted Schedule. Missing images never block
  non-image life preparation. Later routine Schedule/wardrobe/visual jobs do not
  re-enter this chain. Retry budgets and wardrobe recovery:
  [Workflow](fluctlight-workflow-contract.md).
- The initial-day Schedule returns ready/inactive, pending only for a real
  stale life-context snapshot, or a real error that reaches the finite retry
  policy — never nil-error pending forever, and never a fabricated accepted
  plan to unblock initialization. Retry count:
  [Life world](fluctlight-life-world-contract.md).

## Studio character templates

- `character-template.v1` holds exactly one description or initialization
  object, excludes Actor backgrounds and runtime/source identity, and passes the
  existing initializer validation at save and publish (`characterTemplateSource`,
  also for partial updates/retagging). Invalid → 400 with the same
  `validation_error` metadata; the draft is unchanged.
- A selector resolves in Core to the Owner's exact `studio_resource_versions`
  row (never the working body or "latest"); its id/version/digest go into the
  source `classification_evidence`. Normal freshness, single use, compilation
  and activation replay apply. New initialization links lock the template
  resource against archive; archive after preview still blocks activation.
- Text templates show `preparation_required`. Studio assistant
  `purpose=foundation_prepare` (exact published text version, matching
  body/name) reuses the initializer Agent and validation without
  `AnalyzeDescription` or an Owner credential and returns a reviewable
  template proposal; only explicit adopt/save/publish makes it usable.

### Applying a template to an existing character

- `persona-fragment.v1` carries explicit changes to identity, personality,
  behavioral_policy, life_profile and personality_system. Published templates
  contribute only their explicit core fields — never normalization defaults or
  initialization Goal/relationship/Self seeds — and cannot change the running
  active profile.
- Differences are JSON-Pointer leaf paths; `keep` omits a patch, `override`
  uses the exact published value. The Foundation proposer stores source/version
  FK plus immutable choices in one CAS/idempotency transaction and locks the
  source against archive. The receipt is `applied=false` and links to the
  governed accept/compile step — never reported as applied.
- Replay identifies the original payload and source before diffing against new
  state, so an accepted application returns the same proposal. The accepted
  revision compiles through the Working Persona path. Existing profile IDs are
  kept; new profiles initialize only missing habit rows on commit; body,
  wardrobe, existing habits and runtime are not reseeded. Missing existing
  habit data is an error.

## Tests

`internal/core/persona_preparation_test.go`, `studio_foundation_test.go`,
`internal/workflow/creation_order_test.go` (prerequisite SQL against migrated
PostgreSQL), `internal/httpapi/browser/creation_analysis_test.go`; truncation
and single-generation tests next to `structured_termination.go`.

## Related

- [Persona layer](persona-layer-contract.md), [Studio](studio-contract.md)
- [Workflow](fluctlight-workflow-contract.md), [Autonomy](fluctlight-autonomy-contract.md)
- [Diagnostics](fluctlight-diagnostics-contract.md) — analysis correlation, validation details.
