---
paths:
    - apps/core-go/internal/core/studio_jobs.go
    - apps/core-go/internal/core/studio_runtime.go
    - apps/core-go/internal/core/studio_retry.go
    - apps/core-go/internal/core/studio_media.go
    - apps/core-go/internal/core/studio_media_reviewed_recovery.go
    - apps/core-go/internal/core/studio_materials.go
    - apps/core-go/internal/core/studio_model_snapshot.go
    - apps/core-go/internal/core/studio_references.go
    - apps/core-go/internal/core/studio_catalog.go
    - apps/core-go/internal/core/studio_catalog_commands.go
    - apps/core-go/internal/core/resource_packs.go
    - apps/core-go/internal/workflow/studio.go
    - apps/core-go/internal/httpapi/browser/studio_validation.go
    - apps/core-go/internal/migrations/studio_jobs.go
    - apps/core-go/internal/migrations/studio_media.go
---

# Studio Contract

Studio lets the Owner get definition assistance, isolated fictional text and
preview images for a Studio resource (`studio_resource`) and its current
working draft. Studio never uses a private conversation as transport, never
reads or writes Life/Memory, and never borrows a Fluctlight identity.

Definition kinds owned elsewhere:
world items, outfits and world frameworks →
[Life & world](fluctlight-life-world-contract.md); character templates,
initialization validation and Foundation application →
[Initialization preparation](initialization-preparation-contract.md);
visual styles → [Visual identity](visual-identity-contract.md#owner-visual-brief);
working-draft UI → [Command receipt and draft recovery](../frontend/command-receipt-draft-recovery.md).

## Jobs and attempts

- Routes (Core `/internal/studio/...`, browser `/api/studio/...`):
  `POST /studio/jobs`, `GET /studio/jobs[/:id]`,
  `POST /studio/jobs/:id/{retry|discard|save-material|resume-reviewed}`,
  `GET /studio/materials[/:id[/history]]`,
  `POST /studio/materials/:id/{retain|release}`.
- Job kinds: `assistant`, `text_preview`, `image_preview` (the latter requires
  the Image domain plugin enabled; see
  [Tool availability](tool-availability-contract.md)).
- Admission is Owner-authorized, checks the resource is active and
  `resource_revision` matches, validates the draft (incomplete drafts are valid
  assistant input), bounds `instruction` to 1..4000 characters, and atomically
  inserts the job (`studio_jobs`, frozen `snapshot` + `source_digest`),
  attempt 1 and its `studio.generate` workflow intent. Unknown fields are
  rejected.
- `purpose=foundation_prepare` is only for an `assistant` job on an exact
  published text character template, without a reference image.
- Typed references in the draft are verified against this Owner's catalogues
  at admission and frozen in `allowed_references`; generated references must
  stay in that set, and event references cannot combine independent worlds.
  This lookup is not a Life read. Admission takes the Owner reference-graph
  advisory lock (`lockStudioReferenceGraphTx`) shared with archive/publish.
- Model I/O runs outside transactions on the lifecycle dispatcher/Temporal
  path (`ProcessStudioGeneration`).

## Model routing and outputs

- `assistant`: the formal `studio_assistant` agent (generic cognitive
  assignment) returns `proposal` or `needs_input`. A proposal must satisfy the
  full definition schema. `needs_input` keeps the original name/body and names
  the missing choice instead of inventing a default or ID.
- `foundation_prepare`: reuses the initialization agent and validation,
  returning a reviewable `character-template` proposal without persisting an
  initialization credential.
- `text_preview`: the persona writer assignment (`conversation_reply` role)
  produces labelled fictional text.
- No life tools, Memory or persona context are installed for any kind. Model
  stage selection is frozen per attempt (`studio_model_snapshot.go`).
- Validated output is staged on the attempt before final completion. An
  explicit retry of a completed valid stage reuses it without a new model call.
  Discard/failure cannot be overwritten by late output; zero-row state writes
  never prove completion.
- Output is a proposal; only explicit adoption changes the working draft.
  Text and image material are explicit resource relations and never replace a
  canonical definition body.

## Failure and retry

- Confirmed transient failures (timeouts, transport errors, HTTP 429/5xx) are
  reconciled by `ReconcileStudioWorkflowFailure` into new domain attempts with
  durable backoff 15 s then 60 s, at most three executions per automatic
  series. An explicit Owner retry (only from `failed`) starts a fresh series.
- Permanent validation/configuration/cancellation/quota/auth failures and
  exhausted series settle the job `failed`.
- Failed attempts are immutable; each successor has its own stable workflow ID
  and inherits a validated staged output. Repeated terminal observations cannot
  enqueue another successor, replace a newer attempt or resurrect
  completed/discarded jobs. Temporal Activity attempts stay at one because the
  domain fence forbids replaying a failed attempt.
- A Temporal Describe outage or empty observation is not a model failure: the
  job stays queryable with `workflow_status_unavailable` and does not consume
  its execution budget. Confirmed terminal states and dead-letter branches
  close the product row through typed hooks.

## Image preview media delegation

- `image_preview` uses the ordinary capture plan resolver, optional System One,
  Media Prompt, media workflow, quality policy and private storage
  ([Media Capture Plan](media-capture-plan-contract.md),
  [Media](fluctlight-media-contract.md)). Intents/assets use
  `media_scope='studio'`, the real Owner actor and Studio job, null Fluctlight
  ownership and no conversation/message/Moment target. Formal media reads
  exclude Studio scope; pixels go through the authenticated binary proxy.
- Studio images use only the selected definition source as input
  (`first_person=studio_definition`, no task actor). For no-human images,
  NPC/character/persona definitions drop `name` and `body`.
- Capture plans stage before delegation. The planning workflow delegates to
  one stable media intent (`studio_media_<digest(job)>`) plus a media workflow;
  planning completion is not image completion. A committed active media
  delegation keeps ownership; a late planning timeout cannot replace it.
- Retry preserves the plan, Provider job, quality state and ready asset. Retry
  is refused while a prior media child is active
  (`studio_media_execution_active`) or when a submission outcome is unknown
  (`media_submission_review_required`). An unknown submission resumes only via
  `resume-reviewed` with `submission_reviewed=true` and exact job, attempt and
  media revisions.
- Every terminal media failure carries its originating workflow ID (including
  the Activity callback). Lock the job, then the media row; compare the
  captured origin with the media row and current attempt before any product
  write. Never reload the newest workflow as the old callback's identity.
  Dispatcher fallback updates use the same fence. A verified ready asset is the
  recovery authority, including after terminal fallback: finish the product
  atomically with media completion instead of regenerating.
- Reference images: nonhuman references need an owned retained source with a
  validated generated plan/normalization; person/upload references need an
  explicit Owner grant targeting this resource
  ([Media](fluctlight-media-contract.md#explicit-reference-grants)).
  Unsupported or legacy sources are never guessed compatible.
- Discarded late pixels never become formal publication or a grant. Only
  explicit `save-material` retention turns a completed preview into resource
  material; retained material stays readable after discard.

## Resource catalogue

- `GET /studio/resources?kind=&q=&published=&cursor=&limit=` applies kind,
  literal (wildcard-safe) name search and publication existence in SQL before
  keyset pagination. Version history pages `studio_resource_versions` by
  Owner/keyset, not working-draft metadata. Sources/definitions are private
  and `no-store`.
- Exact-version reads resolve the Owner's `studio_resource_versions` row;
  working body or latest publication is never a substitute. Unknown
  Owner/version is unavailable; wrong kind is an input rejection.
- Copy declares draft/published and the exact source version under resource
  revision CAS, creates one independent unpublished resource with
  `copied_from` evidence, and never copies runtime references, materials or
  publication authority. Its command key replays the same new ID.
- Delete is an archive that keeps publication/job/material history. Archive is
  rejected while active definitions reference the resource (world/place/NPC/
  event definitions, linked creation templates, typed `resource_id` refs,
  saved outfits, pending/accepted Foundation sources). A resource referencing
  its own older version does not block its archive. Restore only returns
  catalogue availability.
- Archive, apply, publish and job admission share the resource row fence; a
  previously analyzed preview cannot bypass a later archive.
- Browser transport normalizes envelope/reference fields but preserves the
  opaque definition `body` for resource writes and job snapshots.

## Resource packs (import/export)

Public definition packs move Studio resources between installations; they are
definitions only, never runtime facts.

- Routes: `GET /studio/packs/export[?id=]`, `POST /studio/packs/validate`,
  `POST /studio/packs` (import, 201), `GET /studio/packs/:packId`,
  `POST /studio/packs/:packId/groups/:index/adopt`. Web entry: data tools
  (`apps/web/src/v3-domain/data-tools.js`).
- Format `fluctlight-resource-pack.v1`: `schema, created_at, resources,
  groups, preferences, checksum`; at most 3 MiB and 2000 resources. `checksum`
  is the SHA-256 of the pack without it, and each entry has its own checksum;
  a truncated or edited pack is rejected (`resource_pack_invalid`, 422, with a
  JSON path). Prototype/demo data is not an importable pack.
- A pack must not contain credentials, media grants or runtime fact fields
  (passwords/keys/secrets, asset/grant IDs, owner/fluctlight/actor/conversation
  IDs, memories, conversations, inner state, life facts, schedules, moments) or
  permanent-harm content. Each entry is validated with its kind's own
  definition validator (item, outfit, visual_style, character_template,
  persona_fragment, event_template, world/place/NPC field allowlist).
- Export reads non-archived resources in one read-only repeatable-read
  transaction and includes the referenced published versions (outfit members).
- Import requires `expected_digest` equal to the validated digest (otherwise
  `revision_conflict`, re-validate). In one world-command transaction under the
  Studio reference-graph lock it creates every entry as a new **unpublished
  draft** resource with fresh IDs (outfit members remapped to the imported
  copies) and `pack_source` provenance, plus one `studio_pack` record. Import
  never publishes and never writes Life (`life_write: false`).
- Group adoption turns one pack group into an Owner actor group under pack
  revision CAS: an existing group with the same name is reused
  (`reused_existing`), members are never moved, and adopting the same index
  twice is `pack_group_already_adopted`.

## Error matrix

| Condition | Result |
| --- | --- |
| Unknown Owner/resource, archived resource, stale revision | explicit error; no job |
| Missing required reference/input | `needs_input`; draft unchanged |
| Generated invented or cross-world reference | output rejected |
| Transient Provider failure | new attempt after 15 s / 60 s; failed after three |
| Permanent Provider/config/validation failure | job `failed`; explicit retry available |
| Temporal status unavailable | execution preserved; `workflow_status_unavailable` |
| Late model output after failed/discarded | real terminal result preserved |
| Retry of completed stage | staged output reused; no model call |
| Retry with active media child | `studio_media_execution_active` |
| Media submission unknown | `media_submission_review_required`; resume only after review |
| Stale media callback origin | no product write |
| Save preview as material | material relation only |

## Tests

`studio_jobs_test.go`, `studio_retry_test.go`, `studio_media_test.go`,
`studio_media_reviewed_recovery_test.go`, `studio_catalog*_test.go`,
`studio_model_snapshot*_test.go`, workflow `studio_test.go` and browser
`studio_validation_test.go`. Controlled Provider/PG fixtures do not prove model
quality ([Quality guidelines](quality-guidelines.md)).

## Related

- [Media](fluctlight-media-contract.md)
- [Media Capture Plan](media-capture-plan-contract.md)
- [Life & world](fluctlight-life-world-contract.md)
- [Initialization preparation](initialization-preparation-contract.md)
- [Persistence](fluctlight-persistence-contract.md)
