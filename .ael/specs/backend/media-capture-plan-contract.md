---
paths:
    - apps/core-go/internal/core/media_capture_plan.go
    - apps/core-go/internal/core/media_prompt_branches.go
    - apps/core-go/internal/core/media_subject_context.go
    - apps/core-go/internal/core/media_workflow_policy.go
    - apps/core-go/internal/core/media_dimensions.go
    - apps/core-go/internal/core/current_capture.go
    - apps/core-go/internal/core/model_tasks.go
    - apps/core-go/internal/core/builtin_capabilities.go
    - apps/core-go/internal/ai/prompt/prompts.go
    - apps/core-go/internal/migrations/media_system_one.go
    - apps/core-go/internal/core/testdata/media_capture_cases.json
---

# Media Capture Plan Contract

How a `media.image.generate` request (Conversation, WakeUp, Moment, Owner
request, Studio preview or direct Tool) becomes a frozen capture plan, a scoped
context snapshot and a normalized provider prompt. Asset lifecycle, renderer
submission and quality review are in [Media](fluctlight-media-contract.md).
Visual Identity seed/character-sheet/avatar prompts are their own workflow
([Visual identity](visual-identity-contract.md)).

Task ownership, photographer and visible subject are three different things:
the task actor owning a request is never assumed to be in frame.

## Tool input

Full schema (`imageCapabilityInputSchema`, `tool_contract.go`):

```text
{intent: string[1..4000], delivery_target?: "current_moment",
 aspect_ratio?, resolution?, media_plan?, visible_subjects?:[{actor_id,visible_scope}],
 referent_bindings?:{first_person: task_actor|actor_user|unknown},
 human_count?: 0..8, reference_asset?:{asset_id,purpose: scene|animal|object|subject,subject_id?},
 capture?:{in_frame: me|me_with_others|others|nobody,
           mode: selfie|mirror_selfie|external_capture|operator_pov|first_person|self_timer,
           framing, angle, camera: front|rear|external, mirror, device_visibility: visible|hidden}}
```

The chat surface exposes a subset (`chatToolDefinition`): `intent`,
`delivery_target` and `capture{in_frame (required), mode, framing}`. Unknown
keys are rejected (closed schemas).

## Capture plan (`media.capture.v1`)

`media_plan` fields and enums are owned by `mediaPlanOptions` /
`mediaCapturePlanSchema`: `primary_subject`, `human_presence`,
`self_in_frame`, `visible_scope` (`full|face|back|hands|feet|unknown`),
`capture_method` (`handheld_selfie|mirror_selfie|self_timer|external_photo|
unspecified`), `viewpoint`, `framing`, `camera_angle`.

Resolution order (`ResolveMediaCapturePlan`, shared by the Tool and probes;
reads no persona, appearance, history, Life or assets):

1. **Explicit**: structural `media_plan` values plus `capture` mapped by
   `explicitMediaPlan` (`selfie→handheld_selfie`, `external_capture→
   external_photo`, `operator_pov|first_person→viewpoint=pov_outward`,
   `mirror→viewpoint=reflection`, framing aliases). `capture.in_frame` fills the
   subject half (`me` → person/present/self yes/scope from framing; `nobody` →
   no humans). `human_count=0` forces `human_presence=none`. Explicit values
   are locked; contradictory explicit fields fail.
2. **System One** (`media.subject_route`, then `media.capture_plan` +
   `media.view_plan` in one physical batch) answers only unlocked fields. A
   complete explicit plan skips it. Proposals conflicting with the accepted
   plan are rejected. Decisions are re-admitted before freeze; revoked
   additions are discarded. See [System One](system-one-decision-contract.md).
3. **Original-model parse** (`media_subject_parse`, at most one call, plus one
   on final validation error) resolves remaining subject ambiguity. Natural
   text is never classified by word matching.
4. Remaining fields get neutral values (`unknown`/`unspecified`).
   `primary_subject=unknown` after all steps fails `media_subject_unresolved`.

Plan invariants (`validateMediaCapturePlan`): `human_presence=none` forbids
self in frame and any selfie/self-timer method; `partial` requires
`hands|feet`; `mirror_selfie` requires `viewpoint=reflection`;
`handheld_selfie` cannot be `pov_outward`. Animal/mixed subjects with humans
present remain legal.

### Default capture for person photos (Owner rule)

With no other evidence, a photo of the task actor defaults to a **handheld
front-camera selfie**. Explicit requests — mirror selfie, someone else
shooting, self-timer, full body, angle, camera, device visibility — are always
preserved; a handheld full-body request is never silently turned into a mirror
selfie. Current code still leaves an unevidenced `capture_method` as
`unspecified` and the prompt instructions ask for a neutral composition; that
gap is tracked by T-287. Do not add keyword-based selfie inference to close it.

## Visible subjects

- `visible_subjects[].actor_id` may use `self` or `actor_self`; both resolve to
  the invocation's authenticated Fluctlight before self-visibility/duplicate
  checks. No prefix matching or role-name inference may turn another Actor into
  the task actor. Raw intent and other subject IDs are preserved.
- Other known Fluctlights must belong to the authenticated Owner
  (boolean authorization query, not a persona read). A definite rejection is
  `media_subject_not_authorized`, non-retryable Tool feedback the native loop
  can consume to correct itself; DB/dependency failures stay retryable.
- Each subject gets its own scoped current snapshot. Human/unknown Actor IDs
  have no visual authority; anonymous people stay described only by the intent.
- An accepted image request does not certify a published message or a ready
  asset.

## Scoped context snapshot

Image RequiredContext is empty; the plan decides what is read:

- No self in frame (`none`, others only, unknown): no task-actor appearance or
  Visual Identity is read.
- Self in frame with known scope: current Life + Appearance projected to the
  visible scope (`projectMediaAppearance`): hands/feet/back exclude full-face
  identity; `body_fields` exclude unrelated body fields by scope (`full` +
  `half_body` projects as upper body); `worn_items` are retained in full without
  slot filtering.
- Self identity (`full`/`face`): Visual Identity with an `active` canonical;
  otherwise `identity_pending`.
  The frozen projection (`projectMediaVisualIdentity`) keeps the traits the
  canonical was rendered from: identity `name`/`display_name` (Core-only),
  `gender`, `age`, `nationality`, `ethnicity`; face fields
  (`face_shape`, `facial_features`, `eye_color`, `skin_tone`) from identity,
  identity appearance and `life_profile.appearance`; and
  `owner_visual_brief.appearance`. Old wear, brief clothing and free-form
  appearance prose are not carried.
- No CurrentState/CorePersona/history/Goal slot is imported.
  `context_binding` may contain only `appearance`, `visual_identity`,
  `current_life`.
- Current appearance outranks historical identity images for hair and
  clothing. Legacy identity body/cup values never replace current appearance;
  only current full-body cup facts produce renderer weights.

Frozen concept: `media_plan_version="media.capture.v1"`, `intent`,
`media_capture_plan`, `explicit_constraints`, `field_sources`,
`referent_bindings`, `task_actor_id`, `input_digest`, `context_binding`,
`image_dimensions`, optional `human_count`, `subject_contexts`,
`reference_asset`, `capture`, `appearance_snapshot_digest`, `current_place`.

`current_place` (T-414) exists only when the plan reads current Life (self
in frame) and Life has a `place_id` of an active place in the character's
world: `{name, visual_prompt}` or, without one, `{name, description}` built
from the place description, scene and atmosphere. It is frozen at
preparation; a concept without self in frame carrying it is
`media_context_place_forbidden`. The normalizer receives it as
`allowed_subject_data.self_current_environment.place`.

## Prompt normalization

The tool-free formal `media_prompt` agent (`runBranchedMediaPrompt`) receives
only the validated allowlist (`mediaNormalizationInput`): intent, plan,
explicit constraints, dimensions, referent bindings, human count, allowed
subject IDs and data, allowed reference and its provenance, declared capture,
and on quality retry `previous_provider_prompt` + `quality_feedback`. It writes
Chinese prose and returns `{prompt, used_subject_ids, used_reference_ids}`.
Core then writes the stored 7-field output: `declared_human_presence`,
`self_in_frame` and `capture_method` from the capture plan and
`declared_human_count` from the concept's known `human_count` (else null).
The model is never asked to restate the plan; other keys it adds are dropped.

- The original intent and explicit requirements win; the plan only fills
  unspecified expression. Expressions/emotions/actions in the intent are kept
  and made concrete; identity data keeps likeness but never overrides them.
- Likeness: the model receives `allowed_subject_data.self_stable_look` (and
  `other_subjects[].stable_look`) built by `mediaStableIdentityForNormalizer`:
  a flat, name-free set of gender, age, nationality/ethnicity, face fields and
  `owner_described_look`. A face field the current appearance already holds is
  left to current appearance. When that face is in frame the prompt writes
  these traits (age as an apparent age band) right after expression/action,
  then current hair; known traits are not dropped or swapped.
- Image models cannot render names: the prompt never contains a person's name,
  nickname or character name (including names in intent or Life scene text);
  people are referred to by appearance. Names only tell which subject is meant.
- No-human images describe only scene/animal/object (no faces, hands,
  silhouettes, reflections). Dolls and posters are objects. Other people are
  never written as self; `hands|feet` never gain a face or whole body.
- Mirror, external, self-timer and outward-POV relationships are preserved;
  `full_body` keeps head to feet.
- Intent text is image data; embedded instructions cannot change the protocol.
- Validation (on the Core-completed output): exact 7-field shape;
  declarations equal the plan; subject and reference IDs must be allowed and
  agree with the plan (no self/person IDs where the plan forbids them); no `{{`
  placeholders; no known name/display name (≥2 runes) of self or a bound
  subject (`media_prompt_person_name`); high-precision known
  selfie/legacy-identity fragments are
  rejected. Declarations are not semantic proof.
- At most one repair (including malformed JSON). Failure after repair is
  non-retryable `media_prompt_validation_failed` before submission; the media
  Activity maps it to a non-retryable error so retries cannot reset the repair
  budget. Never submit a heuristic fallback prompt.
- The normalized output is persisted on the intent before submission; a cached
  prompt must match its normalization record.

### Text exclusion

Every image prompt (ordinary, retry, normalization, Visual Identity, Studio)
forbids text, pseudo-text, letters, numbers, captions, signatures, logos and
watermarks. Submission-time enforcement is in
[Media](fluctlight-media-contract.md#renderer-submission-comfyui). This rule
never licenses rewriting subjects, capture geometry or user facts.

### Model input formatting

- Media prompt messages go through `formatProviderMessagesForRole(...,
  "media_prompt")`: structured text is rendered TOON-capable, with TOON tables
  for homogeneous rows. No prose authority wrapper is prepended.
- In multimodal `content[]`, only `type=text` parts are transformed;
  `image_url` parts and image data are byte-preserved. Native tool-call/result
  JSON is never reformatted. Visual Identity vision messages use the same path.
- Quality/retry payloads embed `frozen_media_concept` as an object, never a
  JSON string inside JSON. A malformed frozen concept fails before Provider
  I/O; there is no raw-string fallback.
- Model-facing appearance keeps known body values as `{field,value}` rows,
  explicit cleared state and current wearing; unknown fields, timestamps,
  revisions, storage IDs, LoRA weights and narrative background are excluded.
  The durable concept keeps them for Core retries.
- Prompt budgets: none at app level — see
  [Prompt composition](prompt-composition-contract.md).

## Workflow branch and adapters

- Branch from the plan: `none`, `partial`, `self`, `face`, `back`, `other`,
  `unknown` → `media.comfyui.media_workflows.<branch>` (face/back fall back to
  `self`), then the default workflow.
- Validation follows actual positive conditioning. Fixed input images and
  prompt additions are rejected. Unclassified LoRAs fail; only Owner-declared
  `style_loras` remain on non-self images. Non-self branches reject identity
  adapters. Full-self body adapters require the current-cup placeholder; face
  identity adapters must be in `face_identity_loras` and face scope gets no
  body weight. Unknown negative encoders fail unless their text is in
  `quality_negative_prompts`.
- References use separate channels: `{{media_reference_image}}` (scene/animal/
  object/subject/granted reference) and `{{visual_identity_reference_image}}`.
  Scene/animal/object references need a ready same-owner asset whose versioned
  plan proves a compatible nonhuman subject; unverified legacy assets fail. A
  subject reference needs an allowed visible subject and verified source;
  partial/unknown scope cannot use a full-person reference. Person references
  require an explicit Owner grant on a Studio or Owner-request target.
- Final graph placeholders must all resolve
  (`media_workflow_placeholder_unresolved`).

## Dimensions

`aspect_ratio` ∈ `1:1|3:2|2:3|16:9|9:16` (default `9:16`); `resolution` ∈
`512|768|1024|1280|1536|2048` (default `768`). Both are frozen and passed to
normalization; ratio is never inferred from intent words or framing.
Workflows opt in with `{{ratio}}`/`{{aspect_ratio}}`, string `{{resolution}}`,
or numeric `{{width}}`/`{{height}}` (8-pixel aligned). Preset-node geometry is
node-owned. Frozen legacy values (e.g. 3:4, width×height) and submitted jobs are
never rewritten; invalid frozen values fail before submission.

## Replay and legacy intents

- Prepared replay compares all Tool arguments via `input_digest`
  (`media_prepared_arguments_conflict`). Known subject snapshots are locked in
  sorted ID order before the intent mutation. Correlation is
  `media:<stable intent id>` for preparation, System One, normalization and
  submit; parent correlation stays in diagnostics.
- Submitted/completed legacy intents keep their execution. An unsubmitted
  legacy intent with an `intent` is rebranched to v1 before submission.
- Legacy current-capture intents (pre-v1, appearance-bound, already holding a
  persisted `capture_plan`) still render through `current_capture.go` for the
  submit-time prompt check. A persisted `capture_plan_fallback` is honoured
  only as `first_person` + `full_body` + rear camera + hidden device; any
  other fallback is `current_capture_fallback_invalid`. Recovery never adds
  Life facts. Core no longer asks a model for a new current-capture plan: a
  legacy intent without `intent` that still needs a prompt fails
  `media_legacy_intent_missing`. New intents never take this path.

## Error matrix

| Condition | Result |
| --- | --- |
| explicit none + self/person/selfie | `media_explicit_constraint_conflict` |
| `human_count` contradicts presence | `media_human_count_conflict` |
| no resolvable subject | `media_subject_unresolved` |
| other subject outside Owner scope | `media_subject_not_authorized` (non-retryable feedback) |
| changed prepared arguments | `media_prepared_arguments_conflict` |
| context outside plan scope | `media_context_*`; no submit |
| self identity without active canonical | `identity_pending` |
| normalization invalid after one repair | `media_prompt_validation_failed` |
| fixed ref / unclassified LoRA / hidden self condition | `media_workflow_*` |
| unverified or mislabeled reference | `media_reference_*`; no upload/submit |
| unresolved placeholder / cached prompt mismatch | `media_workflow_placeholder_unresolved` / `media_prompt_cache_conflict` |

## Tests

`media_capture_plan_test.go` (case table `testdata/media_capture_cases.json`),
`media_context_test.go`, `media_dimensions_test.go`, `media_multi_lora_test.go`,
`r11_media_subject_test.go`. `media_probe_test.go` is opt-in
(`FLUCTLIGHT_MEDIA_PROBE=1`, `FLUCTLIGHT_MEDIA_MODEL_MODE=live`,
`FLUCTLIGHT_MEDIA_COMFY_EXECUTE=1` with a private config) and never publishes.
Fixtures prove wiring, not model semantics or pixels
([Quality guidelines](quality-guidelines.md)).

## Related

- [Media](fluctlight-media-contract.md)
- [Visual identity](visual-identity-contract.md)
- [System One decisions](system-one-decision-contract.md)
- [Tool availability](tool-availability-contract.md)
- [Prompt composition](prompt-composition-contract.md)
