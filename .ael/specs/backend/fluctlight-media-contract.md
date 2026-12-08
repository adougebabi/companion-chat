---
paths:
    - apps/core-go/internal/core/media.go
    - apps/core-go/internal/core/media_service.go
    - apps/core-go/internal/core/media_lifecycle.go
    - apps/core-go/internal/core/media_quality.go
    - apps/core-go/internal/core/media_submission_guard.go
    - apps/core-go/internal/core/media_delivery_evidence.go
    - apps/core-go/internal/core/moment_media_delivery_evidence.go
    - apps/core-go/internal/core/media_publication_time.go
    - apps/core-go/internal/core/media_reference_grants.go
    - apps/core-go/internal/core/media_model_snapshot.go
    - apps/core-go/internal/core/owner_media_upload.go
    - apps/core-go/internal/core/owner_media_library.go
    - apps/core-go/internal/core/owner_media_requests.go
    - apps/core-go/internal/core/diagnostic_media_recovery.go
    - apps/core-go/internal/workflow/media_delete.go
    - apps/core-go/internal/httpapi/browser_media_upload.go
    - apps/core-go/internal/httpapi/browser/media_upload.go
    - apps/core-go/internal/httpapi/browser/media_validation.go
    - apps/core-go/internal/migrations/media_lifecycle.go
    - apps/core-go/internal/migrations/media_submission_guard.go
    - apps/core-go/internal/migrations/media_reference_grants.go
    - apps/core-go/internal/migrations/media_publication_time.go
    - apps/core-go/internal/migrations/owner_media.go
    - apps/core-go/internal/migrations/owner_media_requests.go
    - infra/backup
    - infra/minio
---

# Fluctlight Media Contract

Asset lifecycle, renderer submission, quality review, delivery evidence and
Owner reference grants for image (and deferred video/audio) media. How an
image request is planned and its prompt written is owned by
[Media Capture Plan](media-capture-plan-contract.md).

## Ownership

- Go Core owns media identity, authorization and state (`media_intents`,
  `media_assets`, `media_references`, deletions, grants). Object storage owns
  bytes. The Go browser boundary is an authorized transport proxy, never a
  media-state owner.
- Storage is S3-compatible only; Docker Compose defaults to a single-node
  persistent MinIO. MinIO-specific administration stays in deployment tooling.
- `media_scope` is `fluctlight` or `studio`, mutually exclusive. Studio media
  has null Fluctlight ownership and the real Owner actor/job
  ([Studio](studio-contract.md)). Owner uploads have their own Owner producer.

## Asset shape and storage

Asset fields: `id/version`, owner (`owner_fluctlight_id` or Studio owner),
`kind/mime_type/byte_size/sha256`, `bucket/object_key/object_version/etag`,
`provider_request_id/workflow_id`, `status` (`pending|uploading|ready|
unavailable|tombstoned|deleted`) and lifecycle timestamps.

- Buckets are private; versioning is enabled with explicit lifecycle retention
  for non-current versions.
- Object keys are stable generated identities (`media/{asset_id}/v1`), never
  user filenames or local absolute paths.
- PostgreSQL records SHA-256 and byte size; ETag is not an integrity proof.
- Generation/upload happens after a committed media intent. The final
  transaction validates workflow ID, revision, checksum, size and references
  before marking `ready`. Upload success followed by a DB failure reuses the
  same key/request identity or is collected as an orphan; it never yields a
  second user-visible asset.
- PostgreSQL and object storage are backed up under one manifest (DB snapshot
  identity, bucket/version scope, counts, integrity results); a backup without
  matching verification is not restorable (`infra/backup`).

## Read authorization

- The browser addresses media by asset ID only (`GET /api/media/:assetId`).
  Core authorizes Actor/Conversation/Message/Moment/reference scope and issues
  a short-lived internal grant (asset/version, range policy, expiry, content
  metadata, internal object request). The grant is not returned to the browser.
- The proxy may forward bytes, Range, ETag, Content-Type, Content-Length and
  cache headers from the grant. It must not infer authorization, query media
  tables, mint grants or expose bucket/key/credentials.
- Only `ready` assets get grants. Invalid ranges fail without reading another
  object/version. Cookies/CSRF/origin: [Browser boundary](browser-boundary-contract.md).

## Media targets and delivery

- **Conversation**: a direct conversation may run `media.image.generate`
  without a `conversation.reply` sibling. The intent binds `conversation_id`
  (no `message_id`); when the asset is ready the media workflow creates one
  idempotent `media_reference` message. Reply-owned image components are
  governed by [Reply publication](reply-publication-contract.md).
- **Moment**: the text Moment publishes first. Its image starts only from a
  frozen `media.image.generate` invocation (`delivery_target=current_moment`);
  never from an asset list, keyword branch or renderer inference.
  `media_intents.moment_id` (FK to `moments`) is mandatory for Moment images.
  Success records one ready asset, a `target_type="moment"` reference, and
  idempotently attaches it to the original Moment. Failure keeps the text
  Moment and creates no fake reference.
- **WakeUp**: may request a standalone image with no conversation/Moment
  target; the intent stays durable and unattached until a later product
  projection references the asset.
- **Visual Identity** seed/candidate/character-sheet/avatar intents are
  workflow-owned; they never bind to a conversation or create chat messages
  ([Visual identity](visual-identity-contract.md)).
- **Delivery evidence**: a ready asset alone never proves delivery. Delivery
  requires the original target's durable reference plus, where applicable,
  the actual attachment. An intent with both conversation and Moment targets
  needs matching evidence per target; partial delivery stays visible and never
  becomes full delivery or triggers automatic publication of the missing one.
  Only the transaction that actually adds an attachment may certify its
  publication time; unknown legacy times stay unknown.
- Video is deferred: the Moment/conversation image branch never creates a
  video intent.

## Renderer submission (ComfyUI)

- The external Provider job ID is persisted on the committed intent right
  after submission. Retries reuse it for polling/cancellation and never submit
  a second job for the same intent. A ready asset is the replay boundary;
  retries only re-apply idempotent projections.
- Submission fence: `renderer_submission_started=true, status='submitting'`
  is committed immediately before `POST /prompt`. Only a definite ComfyUI
  validation rejection (HTTP 400 with `node_errors` and
  `prompt_outputs_failed_validation|invalid_prompt_id`) clears it back to
  `pending`. Transport errors, cancellation after submit, or a terminated
  workflow mark the intent `submission_unknown` (`media_submission_ambiguous`,
  non-retryable) and the ActionOutcome unknown. Such an intent is never
  resubmitted automatically; only an explicitly reviewed recovery
  (`submission_reviewed=true`) may continue it.
- Long media activities heartbeat at start and periodically during prompt
  generation, submission, download and polling; once `provider_job_id` exists,
  retries skip prompt generation and poll that job.
- When the final Activity attempt fails, persist a bounded application error to
  the media target and its workflow intent before reconciliation applies a
  generic terminal fallback. A transient Temporal history read failure leaves
  the intent eligible for a later pass.
- Every submission appends the fixed no-text policy: the positive prompt keeps
  the no-text instruction, declared negative inputs (`negative`/
  `negative_prompt` edges, named negative fields, `{{negative_prompt}}`) get the
  fixed exclusion terms. Shared encoders reached by positive conditioning
  (including Flux `ConditioningZeroOut` negatives) get no raw exclusion tokens.
  Do not invent negative nodes. Diagnostics preserve the actual submitted graph.
- Renderer constraints accept top-level `renderer_constraints` and
  `context_binding.visual_identity.renderer_constraints`; explicit top-level
  values win. Every configured workflow variant must receive
  `chest_lora_weight` when its graph declares the placeholder; missing weight is
  `chest_lora_weight_missing`.
- Media model stages are frozen on the intent before the first Provider
  request; older intents without a frozen stage keep their behaviour and are
  diagnosed.

## Quality review

Quality state lives on `media_intents`: `quality_retry_count`,
`quality_retry_guidance`, `quality_retry_feedback` (bounded JSONB),
`quality_verdict` (`pass|retry|reject|skipped`) and the candidate SHA.

1. The downloaded candidate is reviewed by the configured visual reviewer with
   the frozen concept, final provider prompt and the real image.
2. Infrastructure-only review failure records `skipped` (fail-open). This is
   not a pass and must not be described as inspected.
3. First explicit non-pass (`retry`/`reject`): persist feedback, rerun the
   Media Prompt agent with `previous_provider_prompt` + `quality_feedback`,
   then generate once more for the same intent and frozen concept.
4. Second non-pass: keep the actual verdict. Ordinary delivery fails with a
   bounded quality error, without upload/publish and without a third
   generation. A derived Visual Identity candidate may be stored privately for
   explicit Owner review; only a real pass auto-accepts it.
5. Resuming a failed candidate never silently re-reviews it into a pass.

`ProcessMediaIntent` returns `intent_id`, `status`, `quality_verdict` and
`quality_check_verdict` (the latest actual review verdict).

Historical `retry_accepted` means a non-passing second candidate kept under a
former policy. New processing never writes it. An unfinished ordinary intent
with that value must not publish on recovery; it may only settle an existing
effect proven by target + attachment/reference evidence. Completed history
and references are never rewritten or recreated.

Quality review messages keep the frozen concept as an object (not an escaped
JSON string) in the text part and the image part byte-identical; see
[Media Capture Plan](media-capture-plan-contract.md#model-input-formatting).

## Retry and recovery

- A media retry locks the media row and the optional workflow-intent row in
  separate statements (no `FOR UPDATE` on the nullable side of a `LEFT JOIN`),
  rejects paused/started/cancel-requested executions, repairs a missing legacy
  workflow intent, preserves the frozen provider prompt, and distinguishes
  transient runtime restarts from permanent payload/identity errors.
- Owner diagnostic recovery (`RetryOwnerDiagnosticMedia`) is a domain attempt:
  `mode=resume` keeps prompt, Provider job, verdict and candidate;
  `mode=regenerate` explicitly clears only those stages. It needs
  `expected_revision` + idempotency key, refuses while execution is active,
  and refuses Studio/Visual Identity intents (they recover from their own
  task). A terminal action outcome is never overwritten by later success.

## Deletion

Deletion first removes/invalidates active references and commits a
tombstone + workflow intent; reads are denied from that point. Deletion is
refused while an active producer, pending generation reference or active
Visual Identity session still uses the asset. Physical version deletion is
retryable and only then marks `deleted` (matching bucket/key/version/sha).
Object already absent is idempotent success after validating the intended
version. Object-store outages never delete references speculatively.

## Owner uploads and library

- Authentication and CSRF precede multipart parsing. One bounded file is
  spooled privately, sniffed and hashed. Owner/key admission freezes filename,
  canonical MIME, size, checksum and storage scope.
- S3 I/O happens outside result transactions. The same key reuses a verified
  exact object version; missing versioning or scope change is an explicit
  failure. `ready` is committed only after exact-version byte verification.
  Unknown outcomes are queried by key (`GET /api/media-uploads/by-key`), never
  reassigned a new identity.
- Library filters run in SQL before keyset pagination; role filters require an
  actual asset owner or reference. Original uploads are not auto-associated
  with every character. Readability reports source/storage/lifecycle failure
  explicitly; missing historical source snapshots remain unknown.
- Annotation edits use two revisions and a stable command identity, lock the
  asset in a separate statement before reading the annotation, and never change
  bytes/provenance/permissions. Hiding an annotation is not deletion or
  authorization revocation.
- Display-avatar selection: [Visual identity](visual-identity-contract.md#display-avatar).

## Explicit reference grants

`media_reference_grant` freezes Owner, exact asset version/revision/checksum/
size/MIME, a target (`studio_resource` or Owner image request) and purpose
(`scene|animal|object|person`).

- Creation requires explicit confirmation and a currently readable image
  ≤ 32 MiB. Provenance is `owner_explicit_unverified_content`: it never
  substitutes for visual review, nonhuman proof, a current body or Actor
  identity. Reading an asset or choosing a display avatar creates no grant.
- Target and content are immutable; changing them is a new grant. Revocation
  compares grant revision and keeps history. Usage records come from the
  actual Studio/request job snapshots.
- Admission and queueing verify the exact grant. The media workflow validates
  again before reading, reads exact bytes with size/SHA checks, and re-checks
  revocation after the read and again after reference upload, immediately
  before submitting a new Provider job. Already externalized jobs keep their
  polling/cancel behaviour.

## Owner image requests

- General and item image requests use the durable Owner request plus the
  NativeCognition workflow; HTTP does no Provider I/O. The item route binds its
  target; optional scene/item sources carry revisions, are frozen at
  admission and revalidated under the Tool transaction. Source metadata only
  informs the picture, never Life, inventory, wearing or position.
- The server alone binds `owner_media_request` to the wrapped image capability.
  `media_intents.owner_request_id` is UNIQUE and the request row is locked, so
  one request yields at most one intent even with repeated Tool calls or lost
  final JSON. Recovery reads committed receipts before another agent run.
- A ready result publishes request/item references transactionally; no
  compatibility chat message or Moment is manufactured. Product reads expose
  assessment, media lifecycle and ready asset separately; "accepted" means
  queued, not delivered.

## Error matrix

| Condition | Result |
| --- | --- |
| Actor not authorized for asset | not-found/forbidden; no grant |
| Asset not `ready` / tombstoned / deleted | no read grant |
| Browser sends bucket/key | unsupported; asset ID only |
| Checksum/size mismatch | asset stays unavailable; not attached |
| Upload ok, result transaction crashes | retry with stable key; no duplicate asset |
| Renderer submit outcome unknown | `submission_unknown`; no automatic resubmit |
| Definite ComfyUI validation rejection | fence cleared; ordinary failure handling |
| First review `retry`/`reject` | persist feedback, one prompt correction, one regeneration |
| Second review non-pass | actual verdict kept; no ordinary delivery; no third image |
| Review infrastructure failure | `skipped`; never reported as pass |
| Historical `retry_accepted`, unfinished | no publish; settle only proven existing delivery |
| Tombstone committed, physical delete fails | stays tombstoned/hidden; retry delete |
| Grant revoked during reference read/upload | no new Provider job |
| Backup lacks manifest verification | not restorable |

## Tests

Core media tests (`media_test.go`, `media_retry_test.go`,
`media_quality_test.go`, `media_reference_grants_test.go`,
`media_publication_time_test.go`, `owner_media_*_test.go`), browser
`media_upload_test.go` / `media_submission_guard_test.go` and workflow
`m2_media_submission_reconcile_test.go` cover the rules above. Fixture and controlled
transport tests do not prove live renderer or reviewer behaviour
([Quality guidelines](quality-guidelines.md)).

## Related

- [Media Capture Plan](media-capture-plan-contract.md)
- [Visual identity](visual-identity-contract.md)
- [Studio](studio-contract.md)
- [Persistence](fluctlight-persistence-contract.md)
- [Diagnostics](fluctlight-diagnostics-contract.md)
- [Browser boundary](browser-boundary-contract.md)
- Owner media UI drafts/refresh: [Command receipt and draft recovery](../frontend/command-receipt-draft-recovery.md)
