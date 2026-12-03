---
paths:
    - apps/core-go
    - packages/core-client
    - packages/browser-client
    - infra
---

# Visual Identity Contract

## Scenario: Durable self-creation and renderer continuity

### 1. Scope / Trigger

- Trigger: a Fluctlight is initialized, a WakeUp finds no accepted canonical visual identity, or the current Visual Identity attempt advances through image generation, vision review, regeneration, or character-sheet creation.
- Ownership: Go Core owns visual identity state and CAS; Go Worker/Temporal owns orchestration on `lifecycle`; MediaWorkflow remains the only ComfyUI executor on `media`; browser boundary/Vue expose only safe projections and proxied assets.

### 2. Signatures

- `ensureVisualIdentityInitializationTx(ctx, tx, fluctlightID, triggerType, sourceFactID, corePersona) -> sessionID` creates/reuses the aggregate, session, attempt 1, timeline event and `visual_identity.initialize` intent in the caller transaction.
- `RunVisualIdentityAgent(ctx, VisualIdentityAgentInput)` owns prompt, multimodal context, model, Tools and final contract.
- `App.ExecuteTool` independently executes `visual_identity.initialize`, `visual_identity.generate_candidate`, `visual_identity.commit_review`, and `visual_identity.finalize`.
- `ProcessVisualIdentity(ctx, sessionID) -> {session_id, attempt, status, stage, media_intent_id?, asset_id?}` advances one idempotent checkpoint.
- `VisualIdentityWorkflow(ctx, Input{fluctlight_id, session_id, intent_id})` runs on `lifecycle` and continue-as-news while Core state is pending.
- `ContextProjection.visual_identity` and Fluctlight detail `visual_identity` expose the current safe snapshot and bounded timeline.
- `chestCupToLoRAWeight(cup) -> (weight, adapterVersion, error)` normalizes A/B/C/D and returns a finite `[-10,10]` weight.
- `normalizeVisualIdentityObservations(value any) -> ([]any,error)` canonicalizes review observations before persistence; `validateVisualIdentityAgentToolProgress(expected, trace)` counts committed progress after correctable Tool mistakes.

### 3. Contracts

- Tables: `fluctlight_visual_identities`, `_revisions`, `_sessions`, `_attempts`, and `_timeline` are Fluctlight-scoped. Sessions have one active (`queued|running`) row per Fluctlight; attempts are unique by `(session_id, attempt_number)`.
- Session triggers are `initialization|wakeup`; initial and WakeUp triggers share the same Core helper. On WakeUp, the model must issue exactly one `visual_identity.initialize` tool call when no active canonical exists; the independent Tool accepts an explicit authorized business source and reuses an active session; source-name prefixes are not execution gates.
- Attempt stages are `seed_requested`, `seed_ready`, `image_requested`, `image_ready`, `vision_requested`, `vision_ready`, `patch_requested`, `patch_ready`, `regenerate`, `accepted`, `character_sheet_requested`, `character_sheet_ready`, and `completed`.
- The complete `visual_identity` Agent uses the shared native Eino loop. It calls `generate_candidate`, consumes the committed receipt, and returns a durable waiting state while media runs. On review, Core reads authorized ready asset bytes from object storage and sends an actual `image_url` content block. `commit_review` records observations and `accepted|regenerate`; `finalize` requires a completed character-sheet intent, ready asset and accepted derived-image review when one exists. The caller does not run a separate vision/patch decision loop.
- The Agent's model-visible session packet is a visual/task-status projection, not the persisted session or full persona snapshot. Session/Fluctlight/media/asset IDs, renderer adapter version, narrative `background`/`background_story`, and duplicate card-section/view lists stay Core-owned. Attempt number/status, visual traits, review feedback and the real image remain visible. Model-facing Tool receipts omit the same internal IDs while the durable Core receipt retains them for resume and settlement.
- A rejected review is copied into the next attempt as `previous_review`. Renderer-constraint refresh must preserve that review and its previous-asset coordinate in the durable snapshot. The next Agent input and deterministic seed prompt retain supplied summary, feedback, actual observations, missing sections and scores as review evidence so regeneration can address the observed failure; the asset ID itself remains Core-only. Do not invent absent values or discard distinct observations.
- The deterministic seed and character-sheet prompt renders confirmed `currently_worn` descriptions from the effective Life snapshot as current clothing. When current wear is known, historical Foundation appearance prose, `outfit`/`clothing`, `daily_outfit_preferences`, and prewritten `visible_text` cannot override it or restore clothing into a known-empty state. Foundation fields cannot supply `currently_worn`; wardrobe inventory alone never proves current wear. An unknown wearing state has no current-clothing assertion.
- Image prompts project visual traits without appending name or age metadata; original appearance prose and source snapshots remain unchanged. Neither the template nor media instructions require information, introduction, personality-keyword or signature panels, or invent bow ties/school badges. Keep the three views, six expressions, outfit/actual accessories, facial detail and palette requirements.
- Vision, patch and the production Visual Identity Agent reject visible text, pseudo-text, letters, numbers, signatures, logos and watermarks, including incidental/unreadable characters. Vision records the defect with low identity_match; patch/Agent choose regenerate even when the face matches. Missing lettering or information/signature panels is never a rejection reason.
- Model `commit_review.observations` prefers 1–24 bounded nonempty strings. A single string or a flat object whose sorted keys map to text or text arrays is also accepted, then normalized to the same array before writing `vision_result`/`patch_result`. Empty, nested, non-text, overlong or over-count model observations are rejected; Core never invents visual observations. A shape error is a non-retryable Tool result that the same Agent may correct within its request lifetime, not an Activity/Agent infrastructure failure. The checkpoint succeeds only after exactly one non-replayed `completed|accepted` review result; failed attempts and idempotent replay do not count as another commit.
- Explicit Owner manual review may accept a ready candidate with only its decision, expected attempt/revision and idempotency key. Scores, observations, summary and reason are optional and remain absent when not supplied. Manual regeneration requires actual correction evidence; its feedback and any supplied observations, missing sections or scores are retained for the next attempt. Preserve Owner authorization, candidate readiness, CAS, audit, replay and manual provenance; this does not weaken the model's real-image authority or its complete review schema.
- Run identity is `visual_identity_agent:native_tools_v2:<session_id>:attempt-<n>:<action_required>`. The protocol suffix leaves legacy failed checkpoints untouched; it does not change durable media operation IDs or resubmit already accepted media. Pending media does not trigger new model requests. Failed runs retain committed Tool receipts and do not replay the whole decision loop.
- Automatic regeneration of the initial reference is bounded to three attempts. `accepted` promotes canonical and atomically queues separate character-sheet and avatar media intents, each bound to that canonical revision; rejected attempts and assets remain immutable history.
- The reference and character-sheet stages continue to use the same character-card template. The `avatar` stage freezes the character's relevant identity, current active personality and preferences and asks the formal `media_prompt` model to choose its own subject, composition and style, including subjects other than a person. If the design depicts the character, preserve the accepted facial features, skin tone and hair. The model outputs only an English image prompt; the composition is square, suited to circular cropping, and text-free. Do not append a forced portrait template or require a face when reviewing a non-person avatar. The accepted reference is supplied through `{{visual_identity_reference_image}}` when the selected avatar workflow declares that input; such a workflow remains responsible for its own reference-image effects. An older queued intent lacking a character snapshot freezes one before its first design or explicit quality retry. A failed or empty text-model result does not silently fall back to a generic image prompt; a previously persisted prompt remains frozen for recovery.
- Character-sheet and avatar candidates each have an independent persisted review bound to the exact candidate, canonical image and visual revision. Enabled vision reviews the actual candidate and accepted reference; only a genuine pass with unchanged vision configuration may auto-accept. Disabled/unavailable vision or a non-passing final candidate leaves that image awaiting explicit Owner review. Owner acceptance does not require fabricated scores or reasons; rejection requires actual correction feedback and queues a new candidate. A later completion or review from an old reference cannot replace the current one.
- Character-sheet finalization requires its own accepted review for newly created derived-image tasks. Avatar acceptance updates the generated-avatar source without changing an explicit Owner-selected display asset. Existing roles without an avatar task may explicitly queue one; reading a page does not start generation. Default display mode reads the accepted generated avatar, not the canonical reference.
- Renderer constraints preserve `chest_cup`, resolved `chest_lora_weight`, and `adapter_version`. Mapping is explicit code (`A=-5`, `B=-3`, `C=-1`, `D=1` in adapter v1) and must be bumped when tuning changes.
- `media.comfyui.visual_identity_workflows` may supply explicit `seed`/`character_sheet`/`avatar` variants; a shared `visual_identity_workflow` and then the legacy `workflow` are fallbacks. A stage-specific graph takes precedence over the shared graph. `{{prompt}}` injects text, while `{{chest_lora_weight}}` (or `{{renderer_constraints.chest_lora_weight}}`) injects a validated numeric weight when it occupies a whole JSON value; missing weight is an error. For an image-to-image LoadImage node, use the canonical `{{visual_identity_reference_image}}` placeholder in its `inputs.image` value. Core uploads the authorized reference to ComfyUI `/upload/image` and replaces the placeholder with the returned input filename before `/prompt`; missing/unauthorized assets fail without submitting a job. Provider/job persistence uses the existing MediaWorkflow.
- New image intents freeze `image_dimensions`: avatar ratio 1:1, reference/character-sheet ratio 2:3, and default resolution string `768`. The card generation prompt uses its frozen ratio; visual review accepts both new 2:3 and legacy 3:4 vertical cards. A graph may opt in with numeric `{{width}}` / `{{height}}` and string `{{ratio}}` / `{{aspect_ratio}}` / `{{resolution}}` placeholders; `{{resolution}}` is a standalone preset such as `768`, not a width×height string. Fixed or image-derived graph geometry remains untouched; actual pixels depend on the graph consuming these values. Older frozen 3:4 and width×height values, submitted jobs, and previously frozen prompts are not rewritten; a new task is needed when a newly configured node cannot accept an old value.
- Browser detail may include stage summaries, attempt/session IDs, safe asset IDs and proxied image URLs. It must not include provider payloads, credentials, raw prompts, binary data, or private storage locators.
- The long Visual Identity Activity records an immediate heartbeat and keeps a
  heartbeat interval below its Temporal heartbeat timeout while queued on a
  Provider, media checkpoint or database boundary.
- A terminal failed workflow for a still-queued/running session is recoverable
  through the same stable workflow ID with failed-only reuse and bounded
  backoff. Reconciliation preserves the bounded terminal reason instead of
  clearing it or hot-looping the old failed Run every Worker tick.
- Activity success is reported only after the authoritative session/attempt/
  timeline/domain settlement is durably written. A failed terminal settlement,
  zero-row CAS, or failed status update returns an Activity error and lifecycle
  diagnostic; it must never be converted into a successful Workflow result.
- Dispatcher, Temporal Activity, and Provider queue capacity reserve bounded
  progress for WakeUp/Reflection. Visual Identity retry/backlog may wait or age,
  but it cannot occupy every lifecycle/provider slot indefinitely.

### 4. Validation & Error Matrix

| Condition | Result |
| --- | --- |
| Missing/unsupported cup or adapter output outside `[-10,10]` | Set `renderer_config_pending`; do not create a provider media job. |
| No visual identity row on an old Fluctlight | Read as `missing`; initialization/WakeUp lazily creates the durable rows. |
| Provider role missing, invalid final Agent output, or missing Comfy workflow | Return the precise failure or configuration wait, retain committed effects and bounded timeline; never synthesize a semantic fallback prompt or rerun a failed decision after commit. |
| Duplicate initialization/WakeUp | Reuse the active session and stable intent/workflow/media IDs; no duplicate external submission. |
| `commit_review` decision `regenerate` with attempts remaining | Mark prior attempt `rejected_not_self`, append timeline, create the next attempt, preserve prior asset/vision/patch. |
| `commit_review` decision `regenerate` at attempt 3 | Set session `awaiting_review`; stop automatic generation. |
| Review observations are a valid flat object or one text value | Normalize to bounded string array, keep real-image/asset authorization and decision checks. |
| Model observations are empty, nested, non-text or unbounded | Non-retryable `invalid_arguments` or `visual_identity_review_invalid` Tool result; no review write; Agent may correct arguments. |
| Owner accepts a ready reference candidate without optional evidence | Record the explicit manual decision without inventing scores or observations; queue independent character sheet and avatar candidates. |
| Derived image has no current model pass | Preserve its actual candidate and wait for explicit Owner review; do not display it as accepted. |
| Owner requests regeneration without any actual correction evidence | Reject the review before a new attempt is created. |
| Failed argument call precedes one valid `commit_review` call | One durable review commit and normal final checkpoint; no fixed model/Tool round cap. |
| Accepted reference attempt | CAS increment canonical revision, preserve candidate asset, and queue separate character-sheet and avatar intents. The sheet session completes only after its own accepted review; avatar acceptance is tracked independently. |
| Worker restart/provider retry | Re-read Core state, reuse persisted provider job IDs, and continue from the latest stable stage. |
| Visual Identity Activity exceeds 30 seconds in Provider/media work | Periodic heartbeat keeps the Activity lease alive; cancellation remains cooperative. |
| Reconciliation sees a failed Run while the session remains recoverable | Back off and create a new failed-only Run; never reinterpret the old Run handle as a successful dispatch. |
| Provider/media result exists but authoritative Visual Identity settlement fails | Return Activity failure, keep bounded retry/reconcile state, and record the exact persistence stage. |
| Visual Identity backlog coexists with due WakeUp/Reflection | Reserved/aged lifecycle capacity admits the due cognition within the configured bound. |
| Scene Image requiring self identity without active canonical | Return explicit `identity_pending`; never infer appearance from role/scene text. |

### 5. Good / Base / Bad Cases

- Good: initialization creates a session, attempt 1 produces an image, vision returns observations, patch returns `regenerate`, attempt 2 is shown beside attempt 1, and an accepted attempt becomes canonical with a character sheet.
- Good: a WakeUp with missing identity emits a concise model-realized notice and queues/reuses the same session through the Tool-owned short transaction.
- Good: the model initially sends object-shaped observations, receives schema feedback or normalization, then commits one honest image review without regenerating the candidate image.
- Base: no ComfyUI visual workflow is configured; the timeline remains at pending/configuration while the user can add JSON in Media settings.
- Bad: parsing “自拍/两人/胸部” in a prompt, changing canonical state from a rejected attempt, generating a new Provider ID after retry, or returning MinIO/ComfyUI URLs to the browser.
- Bad: log a persistence failure and still return Activity success, or allow
  Visual Identity retries to starve every cognition Provider slot.
- Bad: abort the whole ADK run on a correctable `observations` type mistake, silently flatten nested/unbounded data, or treat two accepted review calls as one checkpoint.

### 6. Tests Required

- Migration tests assert all five tables, indexes, compatibility column and idempotent startup.
- Unit tests cover cup normalization/adapter boundaries, seed/review schemas, explicit workflow selection, visual identity context binding and timeline stage labels.
- Text-policy regressions cover name/age metadata exclusion without rewriting prose, no invented information/signature panels or accessories, and physical Provider requests for both render stages and all three review protocols. Typed review requests use an isolated database; controlled responses prove transport, not live visual quality.
- Observation tests cover array, one string, sorted flat object, empty/nested/non-text/oversized rejection, persisted canonical `vision_result`, and one committed progress result after a failed ToolCall.
- Integration tests cover independent Tool transaction idempotency, missing-identity notice, media job reuse, multimodal vision input, accepted/regenerate loop, three-attempt stop, canonical/character-sheet CAS and restart recovery.
- Controlled PostgreSQL/MinIO tests verify exact image bytes in the model request, Tool receipt feedback and no replay after invalid final output. Live `TestFormalAgentE2E/visual_identity` uses real Provider/ComfyUI/S3 through production handlers; it does not alone prove Temporal transport/history recovery.
- Controlled real-image Agent regression sends one invalid ToolCall, verifies the next physical model input carries a bounded field/type failure, then sends corrected review arguments and asserts one canonical commit.
- Workflow tests cover heartbeat-before-work, stable-ID failed recovery,
  explicit duplicate-start disposition, preserved failure/backoff and
  protection of wake-up/reflection dispatch from visual retry starvation.
- Failure-injection tests assert attempt/session/timeline settlement errors and
  zero-row CAS cannot produce a successful Activity/Workflow result.
- API/browser boundary tests assert detail projection authorization and absence of provider secrets/locators; browser tests assert timeline refresh, media event merge, stable image boxes and safe missing/pending states.

### 7. Wrong vs Correct

#### Wrong

```go
if strings.Contains(prompt, "胸") { weight = -3 }
createNewProviderJobOnRetry()
```

#### Correct

```go
weight, version, err := chestCupToLoRAWeight(appearance["chest_cup"])
// Freeze cup + weight + adapter version on the attempt; retry the persisted
// media intent and let the structured patch decide whether to regenerate.
```

For review arguments, the equivalent boundary is:

```go
observations, err := normalizeVisualIdentityObservations(review["observations"])
if err != nil { return failedCapabilityResult(invocation, "visual_identity_review_invalid", false), err }
review["observations"] = observations // one bounded persisted shape
```


## Scenario: Native checkpoint execution and semantic no-op refresh (2026-10-10)

### 1. Scope / Trigger
A visual checkpoint returned summary without Tool execution; waiting refreshes also repeatedly updated the same aggregate and advanced facts.

### 2. Signatures
`visualIdentityPhysicalRequestPolicy` reads durable session state before each physical request. `visualIdentityStageDefinitions` filters the validated three-Tool private catalog to action_required. Existing ensure/refresh aggregate SQL gains NULL-safe row-wise IS DISTINCT FROM.

### 3. Contracts
Only the current canonical stage Tool is exposed; unchanged required action/attempt means forced native execution and no final grammar. Once the durable checkpoint advances, remove the completed stage Tool from the final request and restore the final schema. If a Provider nevertheless returns another ToolCall despite the empty catalog, preserve its real physical response in diagnostics, do not dispatch the Tool, and end the round with the actual durable state; ordinary Provider errors and invalid final text remain failures. Pending media returns without a model request or another job. The native_tools_v2 checkpoint namespace preserves old failed history and accepted media operation IDs. Aggregate ensure/refresh UPDATE only when status, identity_snapshot, renderer_constraints or adapter_version differ; canonical promotion and real changes still advance facts. No new migration or CAS exemption.

### 4. Validation & Error Matrix
| Condition | Behavior |
| --- | --- |
| No matching canonical stage Tool | visual_identity_agent_stage_tool_invalid |
| Policy DB read/cancellation failure | propagate; no invented progress |
| Checkpoint is unchanged after a correctable Tool rejection | Keep the stage Tool available so the model can correct its arguments. |
| Checkpoint advanced and Provider repeats the completed Tool | Do not dispatch again; retain the raw response and use the persisted stage/status. |
| Same aggregate repair fields | no physical UPDATE/facts bump |
| Genuine renderer/identity change | UPDATE/facts bump remains |

### 5. Good / Base / Bad Cases
Good: generate_candidate native receipt → pending media → review native receipt → finalize. Base: waiting poll is read-only for identical aggregate inputs. Bad: final grammar suppresses required native execution, or disable the whole visual facts fence.

### 6. Tests Required
`TestVisualIdentity*` covers HTTP Generate/Stream phases, a Provider repeating an already committed Tool despite an empty catalog, canonical stage inventory, versioned checkpoint IDs and no-op SQL. PG tests verify one durable intent, truthful physical diagnostics and no duplicate Tool execution after that repeat, old failed checkpoint recovery, repeated ensure/refresh generation stability and actual renderer change; SKIP without isolated DB.

### 7. Wrong vs Correct
Wrong: update updated_at on every poll. Correct: compare semantic business fields before UPDATE and preserve real invalidation.

Ordinary media branch-first v1 owns whether VisualIdentity is queried or used at all; scene/animal/object and nonself branches must not require the task actor canonical image. VisualIdentity seed/character-sheet lifecycle and its exact templates are unchanged. See media-prompt-contract.md for partial/face projection, current body adapter and separate reference channels.

## Optional independent vision (2026-10-13)
`vision.understanding` defaults disabled and binds only vision_understanding. Typed domain entry, raw Provider before assignment/secret lookup, and queued physical image submission recheck the gate. Text generate/finalize use generic cognitive assignment; actual review freezes the independent vision binding. Missing/disabled/unavailable optional review preserves bytes-ready candidate plus skipped/unverified provenance, transitions to existing awaiting_review and stops polling. Initialization reuses that checkpoint; turning vision on does not bulk retry prior skips. Existing canonical assets remain unchanged. For ordinary media, quality skip continues object storage/generation/publication and never claims pass. For newly generated character sheets and avatars, storage may still complete, but skipped or non-passing review leaves the candidate awaiting Owner review and does not make it the accepted visual asset. Direct review needs explicit Owner manual source; native review needs private session/asset/config authority from a real image request. Timeline and persisted provenance distinguish manual from vision. The explicit Owner/CSRF-protected settings test sends a small randomized color panel only when requested; settings reads have no model I/O.
