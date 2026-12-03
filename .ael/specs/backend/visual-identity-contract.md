---
paths:
    - apps/core-go/internal/core/visual_identity.go
    - apps/core-go/internal/core/visual_identity_agent.go
    - apps/core-go/internal/core/visual_identity_tools.go
    - apps/core-go/internal/core/visual_identity_failure.go
    - apps/core-go/internal/core/visual_identity_model_snapshot.go
    - apps/core-go/internal/core/visual_asset_review.go
    - apps/core-go/internal/core/visual_brief.go
    - apps/core-go/internal/core/visual_generation_queue.go
    - apps/core-go/internal/core/owner_visual_review.go
    - apps/core-go/internal/core/owner_visual_submission_recovery.go
    - apps/core-go/internal/core/generated_avatar.go
    - apps/core-go/internal/core/display_avatar.go
    - apps/core-go/internal/httpapi/browser/visual_brief_validation.go
    - apps/core-go/internal/migrations/visual_brief.go
    - apps/core-go/internal/migrations/visual_identity_model_snapshot.go
---

# Visual Identity Contract

A Fluctlight's durable canonical look: reference image generation and review,
derived character sheet and avatar, renderer constraints, the Owner visual
brief and the display avatar.

## Ownership

- Go Core owns Visual Identity state and CAS. `VisualIdentityWorkflow`
  (`internal/workflow`) orchestrates on the `lifecycle` queue and
  continues-as-new while Core state is pending. The media workflow remains the
  only ComfyUI executor ([Media](fluctlight-media-contract.md)).
- Tables `fluctlight_visual_identities`, `_revisions`, `_sessions`,
  `_attempts`, `_timeline` are Fluctlight-scoped. One active session per
  Fluctlight; attempts are unique by `(session_id, attempt_number)`.
- Visual Identity media intents are workflow-owned: they never bind to a
  conversation or create chat messages; Diagnostics and the timeline are their
  projection surfaces.

## Session lifecycle

- `ensureVisualIdentityInitializationTx` creates/reuses the aggregate,
  session, attempt 1, timeline event and `visual_identity.initialize` intent in
  the caller's transaction. Triggers: `initialization|wakeup`, same helper.
- On WakeUp with no active canonical, the model issues exactly one
  `visual_identity.initialize` call; the Tool accepts an authorized business
  source and reuses an active session. Source-name prefixes are not gates.
- Attempt stages: `seed_requested → seed_ready → image_requested →
  image_ready → vision_requested → vision_ready → patch_requested →
  patch_ready → regenerate | accepted → character_sheet_requested →
  character_sheet_ready → completed`.
- Automatic reference regeneration is bounded to three attempts
  (`visualIdentityMaxAttempts`); `regenerate` at attempt 3 sets the session
  `awaiting_review`.
- `accepted` CAS-promotes the canonical revision (keeping the candidate asset)
  and atomically queues separate character-sheet and avatar intents bound to
  that canonical revision. Rejected attempts and assets are immutable history.
- Owner-requested regeneration goes through
  `fluctlight_visual_generation_requests` (idempotency key, expected visual and
  brief revisions). Requests start FIFO only when no session is
  `queued|running|character_sheet_pending|awaiting_review`; a paused or retired
  character keeps its queue pending.

## Agent and tools

- The `visual_identity` agent uses the shared native tool loop. Tools:
  `visual_identity.initialize`, `generate_candidate`, `commit_review`,
  `finalize`, each executable independently via `App.ExecuteTool`.
- `ProcessVisualIdentity(ctx, sessionID)` advances one idempotent checkpoint.
  Run identity: `visual_identity_agent:native_tools_v2:<session>:attempt-<n>:
  <action_required>`. Pending media triggers no model request. Failed runs keep
  committed receipts and never replay the whole decision loop.
- Only the current stage's tool is exposed (`visualIdentityPhysicalRequestPolicy`
  reads durable session state before each physical request). While the
  checkpoint is unchanged (including after a correctable rejection), the stage
  tool stays forced. Once it advances, the completed tool is removed and the
  final schema restored. A Provider that still returns the completed tool call
  is not dispatched; the raw response is kept in diagnostics and the round ends
  on the durable state.
- The model-visible session packet is a visual/task-status projection.
  Session/Fluctlight/media/asset IDs, adapter version, narrative
  `background`/`background_story` and duplicate card/view lists stay Core-only,
  as do internal IDs in model-facing receipts.
- Final status must reflect durable state: `waiting`, `awaiting_review`,
  `completed` (only after `finalize` committed the sheet) or `failed`.

## Review

- On review, Core reads the authorized ready asset bytes and sends a real
  `image_url` content block (formatting rules:
  [Media Capture Plan](media-capture-plan-contract.md#model-input-formatting)).
- `commit_review` records observations and `accepted|regenerate`.
  Observations: 1–24 bounded non-empty strings; a single string or a flat object
  of text/text arrays is normalized (`normalizeVisualIdentityObservations`).
  Empty, nested, non-text, overlong or over-count values are a non-retryable
  Tool result (`invalid_arguments`/`visual_identity_review_invalid`) the agent
  may correct; Core never invents observations. The checkpoint counts exactly
  one non-replayed committed review.
- A rejected review is copied into the next attempt as `previous_review`
  (summary, feedback, observations, missing sections, scores); renderer
  constraint refresh preserves it. The asset ID stays Core-only.
- Visible text, pseudo-text, letters, numbers, signatures, logos or watermarks
  are a defect (low `identity_match`, choose regenerate even if the face
  matches). Missing lettering or info panels is never a rejection reason.
- Owner manual review: acceptance needs only decision, expected
  attempt/revision and idempotency key; scores/observations/reason stay absent
  unless supplied. Regeneration requires actual correction evidence, which
  carries into the next attempt. Manual provenance is recorded separately from
  vision provenance.
- An externally ambiguous candidate/sheet submission is resumed only through
  explicit Owner review of the original paused Run
  (`resumeReviewedVisualSubmission`, `submission_reviewed=true`, exact
  workflow/run/revisions); see the submission fence in
  [Media](fluctlight-media-contract.md#renderer-submission-comfyui).

## Optional vision

`vision.understanding` is disabled by default and binds only the
`vision_understanding` role. The gate is rechecked at typed entry, raw Provider
assignment and queued image submission. Text generate/finalize use the generic
cognitive assignment.

- Missing/disabled/unavailable vision keeps the bytes-ready candidate with
  `skipped`/unverified provenance, moves to `awaiting_review` and stops polling.
  Enabling vision later does not bulk-retry earlier skips.
- Character-sheet and avatar candidates each have an independent persisted
  review bound to the exact candidate, canonical image and visual revision.
  Only a genuine pass under unchanged vision config auto-accepts; otherwise the
  candidate awaits Owner review and is never displayed as accepted. A late
  result from an old reference cannot replace the current one.
- `finalize` requires a completed character-sheet intent, ready asset and an
  accepted review for newly created derived-image tasks.

## Prompts

- Reference and character-sheet stages use the fixed character-card template
  (three views, six expressions, outfit/actual accessories, facial detail,
  palette). Traits are projected without appending name or age; no info,
  introduction, keyword or signature panels; no invented bow ties/badges.
- Current clothing comes only from the effective Life snapshot's confirmed
  `currently_worn`. When known, historical Foundation appearance prose, outfit
  preferences and pre-written text cannot override it or restore clothing into a
  known-empty state. Wardrobe inventory never proves wear; unknown wearing
  asserts no current clothing.
- Avatar stage: the character's relevant identity, active personality and
  preferences are frozen on the intent (older intents freeze it before first
  design/retry). The formal `media_prompt` model designs its own subject,
  composition and style (non-person subjects allowed), outputs only an English
  prompt, square and text-free, suited to circular crop. If it depicts the
  character, accepted face, skin tone and hair are preserved. No forced
  portrait template. A failed/empty model result never falls back to a generic
  prompt; a persisted prompt stays frozen for recovery.
- The Owner visual brief (below) is reference guidance only; it cannot override
  confirmed appearance, current wear, fixed composition or instructions.

## Renderer constraints and workflows

- `chestCupToLoRAWeight` maps A/B/C/D to `-5/-3/-1/1` under
  `chest-cup-adapter.v1`; result must be finite in `[-10,10]`. Tuning changes
  bump the adapter version. Constraints keep `chest_cup`, `chest_lora_weight`,
  `adapter_version`. Missing/unsupported cup → `renderer_config_pending`, no
  Provider job. Never derive weights from prompt text.
- Workflow selection: `media.comfyui.visual_identity_workflows.{seed|
  character_sheet|avatar}`, then shared `visual_identity_workflow`, then the
  legacy `workflow`. `{{prompt}}` injects text; `{{chest_lora_weight}}` /
  `{{renderer_constraints.chest_lora_weight}}` inject the validated number
  (missing → error).
- `{{visual_identity_reference_image}}` in a LoadImage `inputs.image` is
  replaced with the filename returned by ComfyUI `/upload/image` for the
  authorized reference; missing/unauthorized assets fail before `/prompt`.
- Dimensions frozen per intent: avatar 1:1, reference/sheet 2:3, resolution
  `768`. Review accepts new 2:3 and legacy 3:4 cards. Placeholder semantics and
  legacy immutability follow
  [Media Capture Plan](media-capture-plan-contract.md#dimensions).
- Ordinary image branches decide whether Visual Identity is read at all;
  scene/animal/object/non-self images never require the canonical image. Image
  requiring self identity without an active canonical returns
  `identity_pending`.

## Durability

- The long Activity heartbeats immediately and below its heartbeat timeout
  while waiting on Provider, media or DB.
- A terminal failed workflow for a still queued/running session is recovered
  through the same stable workflow ID with failed-only reuse and bounded
  backoff; the bounded terminal reason is preserved, never hot-looped.
- Activity success is reported only after session/attempt/timeline/domain
  settlement is durably written. Failed settlement or zero-row CAS returns an
  Activity error and lifecycle diagnostic.
- Lifecycle dispatcher, Activity and Provider queue capacity reserve progress
  for WakeUp/Reflection; Visual Identity backlog may wait or age but never
  occupies every slot.
- Aggregate ensure/refresh updates only when status, `identity_snapshot`,
  `renderer_constraints` or `adapter_version` actually differ (NULL-safe
  `IS DISTINCT FROM`); identical polls do not bump facts.

## Owner visual brief

`fluctlight_visual_briefs` holds four bounded text fields with its own
revision/history. It is guidance for future sessions: new sessions freeze the
full brief; it never changes effective body, wearing, canonical asset or
workflows. A published Studio `visual-style.v1` may be applied to the brief:
apply checks Foundation and brief revisions, requires keep/override for every
changed field, records source/version and local overrides, and uses the same
brief writer/history/audit in one transaction. Manual refinement keeps the
source and recalculates overrides.

## Display avatar

- Default (`mode=canonical`) shows the accepted generated avatar, not the
  canonical reference. Generated but unaccepted candidates never become
  avatars.
- `PUT /fluctlights/:id/display-avatar` with `mode=asset` accepts an actual
  readable Owner image plus `expected_asset_revision`; never a client URL.
  It reuses `owner_surface_records` `visual_identity/current` and its
  `visual:<fid>` revision, and atomically writes the preference, immutable
  selection history, audit and the active `display_avatar` reference.
- Reads validate the frozen version/hash and current readability; legacy
  unproven selections remain explicitly unavailable. The Fluctlight directory
  and detail expose the same `avatar` + `avatar_state`; an explicit
  `avatar:null` clears an older image.
- Avatar acceptance updates the generated source without changing an explicit
  Owner-selected asset. Roles without an avatar task may explicitly queue one
  (`display-avatar/generate`); reading a page never starts generation.
- Display preference never changes canonical identity, effective Life or
  model-reference authorization.

## Browser projection

Detail may include stage summaries, attempt/session IDs, safe asset IDs and
proxied image URLs. Never Provider payloads, credentials, raw prompts, binary
data or storage locators.

## Error matrix

| Condition | Result |
| --- | --- |
| No visual identity row (old Fluctlight) | read as `missing`; initialization/WakeUp creates rows |
| Cup missing/unsupported, weight out of range | `renderer_config_pending`; no Provider job |
| Missing role, invalid final output, missing workflow | precise failure/config wait; committed effects kept; no fallback prompt |
| Duplicate initialization/WakeUp | reuse session and stable intent/workflow/media IDs |
| `regenerate` with attempts left | prior attempt `rejected_not_self`, next attempt created |
| `regenerate` at attempt 3 | session `awaiting_review` |
| Invalid observations | non-retryable Tool result; no write; agent may correct |
| Owner regeneration without correction evidence | rejected before a new attempt |
| Derived image without current model pass | awaits Owner review; not displayed as accepted |
| No matching stage tool | `visual_identity_agent_stage_tool_invalid` |
| Provider repeats a committed stage tool | not dispatched; durable state used |
| Media ready but settlement fails | Activity failure with persistence stage |
| Worker restart / Provider retry | resume from latest stage; persisted Provider job reused |

## Tests

`visual_identity_test.go`, `visual_identity_tools_test.go`,
`visual_identity_text_policy_test.go`, `visual_identity_failure_test.go`,
`visual_identity_model_snapshot*_test.go`, `visual_brief_test.go` and workflow
tests cover the rules above. `visual_identity_live_e2e_test.go` is the opt-in
live path. Controlled responses prove transport, not visual quality
([Quality guidelines](quality-guidelines.md)).

## Related

- [Media](fluctlight-media-contract.md)
- [Media Capture Plan](media-capture-plan-contract.md)
- [Studio](studio-contract.md)
- [Fluctlight autonomy](fluctlight-autonomy-contract.md) (WakeUp)
- [Diagnostics](fluctlight-diagnostics-contract.md)
