---
paths:
    - apps/core-go/internal/instant
    - apps/core-go/internal/core/actor_facts.go
    - apps/core-go/internal/core/goal_objects.go
    - apps/core-go/internal/core/goal_owner.go
    - apps/core-go/internal/core/goal_review.go
    - apps/core-go/internal/core/goal_daily_review.go
    - apps/core-go/internal/core/goal_reconciliation.go
    - apps/core-go/internal/core/goal_capabilities.go
    - apps/core-go/internal/core/item_use_capability.go
    - apps/core-go/internal/core/history_pollution_repair.go
    - apps/core-go/cmd/history-pollution-repair
    - apps/core-go/cmd/goal-reconcile
    - apps/core-go/internal/httpapi/goals.go
    - apps/core-go/internal/httpapi/browser/goals.go
---

# Goal, Actor Facts And Life Consistency

Field ownership across Persona, Memory, Life World, Autonomy and Goals. The
rule of thumb: current body/place/wardrobe come from effective Life; persona
controls behavioural style; a qualified human statement controls that human's
facts; Goals complete only through Goal Evaluation. A failed Tool, a wish, an
image or authored narrative never creates ownership or a fact.

Goal judgment lives in [Goal Evaluation](goal-evaluation-contract.md);
execution in [Autonomy](fluctlight-autonomy-contract.md); body/wardrobe in
[Effective Life](effective-life-contract.md).

## Time

- Public instants use fixed milliseconds and a numeric offset:
  `instant.Format` -> `YYYY-MM-DDTHH:mm:ss.SSS+00:00`, `instant.FormatLocal`
  for a zone. DB `timestamptz`, cursors and audit keep full precision; dates,
  durations and original user text keep their own types. Operational leases,
  diagnostics and physical runtime timestamps use the real clock;
  `App.Clock()` / `App.now()` is the single injectable business clock.
- Projections record `as_of` and `reference_timezone`. The human's timezone is
  null until explicitly qualified; the sender/browser zone is never location
  authority. A local DST gap fails; an ambiguous fold takes the earlier instant.

## Actor facts

```text
actor.inspect({actor_id?, attribute?, history?, limit?}) -> facts
actor.fact.record({operation: assert|correct|change, attribute, value, reason,
                   assertion_type, corrected_fact_ids?}) -> fact receipt
```

- A fact binds owner, subject, attribute, source/fingerprint, effective
  interval, transition kind, revision and replacement. Inference stays
  uncertain. Native assertions require the actual inbound user source and a
  matching subject (the trusted source binding is applied by Core; the model
  never supplies `source_message_id`). Corrected IDs must share owner, subject
  and attribute (`actor_correction_target_invalid`, full rollback).
- A correction retires linked artifacts; Active, Resident, Self and evolution
  overlay reads filter stale fact revisions. Model-derived outputs
  conservatively link every fact visible to that model call; a late snapshot or
  dependency change rejects the commit. Source edits withdraw current evidence
  but keep admission audit. A stale compiled working persona fails its
  source/version check and is recompiled through the governed path.

### Owner-supplied human background

- Optional initialization root `actor_user.background` (separate from
  `core_persona`): `name, occupation, background, location_scope, location,
  timezone, relationship_distance, meeting_confirmed`. Values are bounded
  non-empty strings or null; `meeting_confirmed` boolean/null; `timezone` a
  valid IANA zone or null. Missing key = no assertion, null = explicit unknown,
  false stays false. Old initialization JSON without `actor_user` stays valid
  and seeds nothing.
- `PUT /api/fluctlights/{id}/actor-user-background` takes `background`,
  `operation=correct|change`, `reason`, `expectedCurrentFactsRevision`,
  `idempotencyKey`. The subject is the authenticated `created_by_actor_id`;
  callers never choose actor, provenance, status or source. Seed and Owner edits
  go through the same Actor-fact transaction service as chat corrections.
- Owner writes hold lifecycle/Actor locks, check current-facts CAS, apply the
  whole batch and record an immutable command result atomically; identical
  retry replays before CAS, a changed payload under the same key conflicts,
  stale CAS returns 409 and the draft is kept. `correct` = old information was
  wrong; `change` = it was true and has changed.

## Life state and items

- Sleep is a typed accepted item/Event. Periodic checks settle due state first
  and then return `no_op/sleeping` with no model call and no physiological
  facts; actions while asleep fail with `life_state_sleeping`. No human speaker
  is synthesized for system triggers.
- Shopping requirements are descriptions until acquisition. A completed
  purchase commits the acquisition Event and all item IDs atomically; a bundle
  succeeds or fails as a whole; an earliest result outside the active window is
  rejected. Ownership does not change wear/use. Only sourced, available, owned
  item IDs can be worn or used (`item.use({operation: start|stop, item_id,
  activity?})`); ordinary objects have no wearing slot.
- Current media capture freezes effective body, worn/used items and their
  versions. Models choose closed style fields; Core renders garments and body
  facts; pixels never write facts. Details in
  [Media capture plan](media-capture-plan-contract.md).
- Historical conversation summaries are labelled historical and never restore a
  scene or outfit; cumulative summary rules live in
  [Memory](fluctlight-memory-contract.md).

## Goal objects and governance

- Goal execution is a projection of existing Goal / Intention / Activity
  records. A shared (NULL profile) Goal stays shared; dynamic execution fields
  never enter opaque reference hashes. Relationship Goals cannot complete from
  shopping.
- Stage and Commitment are typed Goal-owned records with stable criterion IDs
  and versions at every level. Pause / cancel / completion cascade while
  keeping links and audit. Admission still needs active parents and valid
  windows; a shared parent allows a scoped current-persona Intention, a private
  parent requires matching scope. At most eight unfinished Commitments per
  Goal (`goal_commitment_capacity_full`).
- Main-reply message candidates link real persisted messages (even without a
  prebound Intention/Attempt). Candidate / confirmed / rejected / withdrawn
  links and per-criterion judgments stay distinguishable. Plan and governance
  acknowledgements are never business completion; item ownership additionally
  uses inventory-source verification. Optional invalid follow-up candidates are
  audited rejections and cannot roll back a valid completion.
- Final `goal_event_candidates` are validated for count/kind/current membership
  before admission and again at settlement; queued evaluation is not completion.

### Reviews

- Reviews use the Actor's IANA local date with date-derived UTC windows (23/25
  hours across DST). Source arrival requeues the existing cycle in the source
  transaction and increments the review revision; an old decision cannot
  overwrite newer evidence; a review that ended before its claim becomes
  `superseded`.
- Reasons are distinct: no opportunity, not yet due, waiting external,
  sleeping, refusal, blocked, missed opportunity, ineffective attempt,
  incomplete evaluation. Missed/ineffective counters count consecutive cycles
  with thresholds 1..30 (default 3) and audited resets. Hitting a threshold
  demands concrete next steps or a strategy change, never more emotion or
  frequency. Soft expiry is a visible review flag, not completion/cancellation.

### Owner commands and reads

- Owner Goal commands carry authenticated actor/source, expected revision,
  reason and idempotency key. The backend rejects injected actor, source,
  progress, actionPlan and forced completion. Browser 409 keeps the draft's
  frozen Goal ID/version.
- Current and ended history use bounded stable paging; full detail includes
  evidence, evaluation, review, resolution and recent retry/attempt projections.
  Evidence paging is specified in [Goal Evaluation](goal-evaluation-contract.md).
- `cmd/goal-reconcile` defaults to read-only bounded previews. Apply requires
  the reviewed digest, records/replays one batch, flags unverified legacy
  completions without reopening them and queues only planning/evidence work.
  No model calls from SQL, no fabricated stages/proof, no automatic production
  migration.

## History pollution repair

```text
history-pollution-repair --owner ID --reason TEXT --manifest JSON
history-pollution-repair ... --apply --expected-plan-digest DIGEST
history-pollution-repair --owner ID --reason TEXT --rollback-batch ID
```

Exact scoped IDs/revisions; audited dry-run by default. First apply requires
the reviewed digest; replay uses the stable manifest batch; every item
validates before any mutation. Rollback refuses newer state, appends
compensating revisions and never deletes original chat. A stale digest,
revision or newer wardrobe refuses the whole batch; periodic history mixed with
real evidence refuses `periodic_only` classification. A nil replay map must not
be assigned to the interface (a typed-nil would skip the first apply).

## Runtime

- Worker processes started by `StartWorkers` wrap the SDK stop with
  `sync.Once`: explicit restart and context cancellation may race, but each
  physical Worker stops once. A cleanup panic after a passing assertion is a
  failed test.
- Model input has no application token cap; see
  [Prompt composition](prompt-composition-contract.md). Trace `runtime.*`
  breakdowns overlap their parent and must not be summed as disjoint sections.

## Error matrix

| Condition | Result |
| --- | --- |
| Cross-attribute corrected fact ID | `actor_correction_target_invalid`, full rollback |
| Late Actor snapshot/dependency | Conflict, no model-derived commit |
| Action while sleeping | `life_state_sleeping`, no side effect |
| Purchase failed or partial bundle | No inventory, no completion |
| Unsourced / wrong-owner item, stale snapshot | Reject wear/use/capture |
| Model/workflow attempts a garment override | Reject before renderer submission |
| Unsupported background key / invalid zone | Reject; no partial facts |
| Caller supplies subject/source/status | Rejected at the boundary |
| Stale repair digest/revision | Refuse whole batch |

## Tests

Real PostgreSQL plus formal native Tool tests: purchase atomicity/replay,
separate wear/use, sleeping checks, source withdrawal, overlay reload, shared
Goal scope, repair CLI apply/replay/rollback (`history_pollution_repair_test.go`),
`goal_boundary_regression_test.go`, `goal_stage_replay_test.go`. Tool coverage
follows `formalToolAdapterInventory`. See [Quality guidelines](quality-guidelines.md).

## Related

- [Goal Evaluation](goal-evaluation-contract.md) · [Goal Planner](goal-planner-contract.md) · [Autonomy](fluctlight-autonomy-contract.md)
- [Effective Life](effective-life-contract.md) · [Memory](fluctlight-memory-contract.md) · [Diagnostics](fluctlight-diagnostics-contract.md)
