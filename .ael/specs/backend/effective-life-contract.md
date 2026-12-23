---
paths:
    - apps/core-go/internal/core/effective_life.go
    - apps/core-go/internal/core/effective_life_agent_loop_test.go
    - apps/core-go/internal/core/effective_life_backfill.go
    - apps/core-go/internal/core/effective_life_backfill_test.go
    - apps/core-go/internal/core/effective_life_prompt_test.go
    - apps/core-go/internal/core/current_authority.go
    - apps/core-go/internal/core/wardrobe_borrow_capability.go
    - apps/core-go/internal/core/wardrobe_borrow_capability_test.go
    - apps/core-go/internal/core/shop_purchase.go
    - apps/core-go/internal/core/wardrobe_capabilities.go
    - apps/core-go/internal/core/wardrobe_capabilities_test.go
    - apps/core-go/internal/core/wardrobe_event.go
    - apps/core-go/internal/core/wardrobe_event_test.go
    - apps/core-go/internal/core/wardrobe_initialization_recovery.go
    - apps/core-go/internal/core/wardrobe_initialization_recovery_errors_test.go
    - apps/core-go/internal/core/wardrobe_initialization_recovery_test.go
    - apps/core-go/internal/core/wardrobe_item_input.go
    - apps/core-go/internal/core/wardrobe_item_input_test.go
    - apps/core-go/internal/core/wardrobe_metadata.go
    - apps/core-go/internal/core/wardrobe_model_snapshot.go
    - apps/core-go/internal/core/wardrobe_outfit_writer.go
    - apps/core-go/internal/core/wardrobe_persona_recovery_test.go
    - apps/core-go/internal/core/wardrobe_preparation.go
    - apps/core-go/internal/core/wardrobe_preparation_failure.go
    - apps/core-go/internal/core/wardrobe_preparation_prompt.go
    - apps/core-go/internal/core/wardrobe_preparation_prompt_test.go
    - apps/core-go/internal/core/wardrobe_recovery_test.go
    - apps/core-go/internal/core/wardrobe_selection.go
    - apps/core-go/internal/core/wardrobe_selection_feedback_test.go
    - apps/core-go/internal/core/wardrobe_selection_fence.go
    - apps/core-go/internal/core/wardrobe_selection_integration_test.go
    - apps/core-go/internal/core/wardrobe_selection_test.go
    - apps/core-go/internal/core/wardrobe_tags.go
    - apps/core-go/internal/core/wardrobe_world_structure_test.go
    - apps/core-go/internal/core/appearance_style_capability.go
    - apps/core-go/internal/core/habit_capabilities.go
    - apps/core-go/internal/core/persona_detail_capability.go
    - apps/core-go/internal/core/life_activity_authority.go
    - apps/core-go/internal/core/life_activity_capabilities.go
    - apps/core-go/internal/core/life_activity_capabilities_test.go
    - apps/core-go/internal/core/life_activity_native.go
    - apps/core-go/internal/core/life_activity_resolution.go
    - apps/core-go/internal/core/activity_resolution_lifecycle.go
    - apps/core-go/internal/workflow/activity_resolution.go
    - apps/core-go/internal/workflow/wardrobe.go
    - apps/core-go/cmd/effective-life-backfill
---

# Effective Life Contract

Current body, wardrobe, worn clothing, profile habits and virtual activity
results are separate from the immutable Foundation. Main, WakeUp,
NativeCognition, independent Tools, `persona.detail`, Schedule input and media
all read the same current authorities. Switching speaking profile never
restores an old body or outfit.

Tables: `fluctlight_appearance_states`/`_revisions`,
`fluctlight_wardrobe_states`/`_items`/`_outfits`/`_outfit_items`,
`fluctlight_worn_items`, `fluctlight_profile_habits`/`_revisions`,
`fluctlight_life_activity_runs`; confirmed results in `life_events` and
`cognition_action_outcomes`.

## Ownership

- Foundation and its analysis source are history. The compiled working persona
  (`working-persona.compilation.v2`) holds stable mechanisms, preferences and
  effective habits, never mutable hair, injuries, clothing or inventory. A
  failed compilation never publishes a baseline substitute; a body or clothing
  change does not trigger recompilation.
- Body and wardrobe inventory belong to the Fluctlight; outfit plans and habit
  revisions belong to the speaking profile (legacy shared plans are copied
  before editing). Body fields are `known | cleared | unknown`. Wardrobe
  `inventory_complete=false` means a missing record does not prove absence.
  Initial items enter the wardrobe only when explicitly recorded as held or
  worn. Initial Foundation appearance/clothing is consumed once; an absent
  current value never means "reapply the initial value".
- The canonical identity image is a visual reference, not current hair or
  clothing authority.

## Tools

| Tool | Contract |
| --- | --- |
| `wardrobe.inspect` | Bounded; reports scope and page completeness. Also exposes the current-world catalogue (`catalogue`, `catalogue_detail`) whose IDs are `world_item_id`, not inventory IDs; `shop` lists what the current place sells (pieces and sets) |
| `wardrobe.wear` | Recorded available item IDs only. `partial` replaces selected slots and keeps others, and takes off worn items a new one-piece/top/bottom conflicts with; `remove_slots` only removes slots with no selected replacement; `full` replaces the whole outfit and is never a conflict fallback; `outfit` wears a whole resolved outfit (saved, or a saved trial composition) — see [Act Before Speech](turn-actions-contract.md) |
| `wardrobe.outfit.save` | Saves a profile-scoped combination of actual item IDs; saving neither acquires nor dresses |
| `wardrobe.borrow` / `wardrobe.return` | Shop loans, below |
| `wardrobe.buy` | Buy at the current shop, below |
| `habit.inspect` / `habit.decide` | Explicit habit decision; never changes current wear |
| `appearance.style` | Bounded temporary arrangement; cannot store colour-change prose or replace a confirmed dye result |
| `intention.inspect` / `intention.decide` | Create, qualify, update, pause, resume, cancel; completion only from a verified result |
| `life.activity.start` / `life.activity.advance` | Timed virtual activity, below |
| `persona.detail` | Current detail filters mutable legacy extension keys recursively; `operation=history` returns the accepted Foundation revision labelled `historical_foundation` |

The Owner wardrobe read (`GET /api/fluctlights/{id}/wardrobe?cursor=`) reuses
the inspect query: 30 items per page, opaque item-ID cursor (<= 128 bytes),
loaded when the drawer opens; current wearing is shown separately from the
effective Life snapshot. An empty page with `inventory_complete=false` means
"no recorded item".

### Clothing metadata and plans

Standard `clothing_type` values (eight) plus a multi-season array; old
`full_body`/custom slots stay readable. Worn and outfit-member rows use actual
item IDs, with partial unique indexes for non-accessory slots (several
accessories allowed) — never the old `(fid, slot)` upsert. Tags are a
Fluctlight directory (many-to-many with plans); rename/removal updates all
affected plans and revisions atomically under wardrobe CAS. Metadata-only
rename preserves members, including archived ones.

Wardrobe preparation at initialization (stock + tagged plans, then a
`wardrobe.wear` selection) is specified in
[Initialization preparation](initialization-preparation-contract.md);
failure feedback in [Wardrobe failure feedback](wardrobe-failure-feedback-contract.md).

### Borrowed shop clothing

```text
wardrobe.borrow({lender, reason, items:[{category, slot, description, world_item_id?}]})
wardrobe.return({reason, item_ids:[recorded_id]})
wardrobe.buy({reason, item_ids?:[recorded_id], world_item_ids?:[sku]})
```

- Registered transactional Tools on Conversation, WakeUp and NativeCognition
  with CurrentLife context, awake check, Owner/autonomy authorization, prepared
  wardrobe revision CAS and the Tool operation ledger. The model supplies no
  ownership, revision or idempotency fields.
- Borrow: 1–8 concrete wearable descriptions (category/slot <= 64 chars,
  description/reason <= 512, lender <= 256). Each item gets a confirmed,
  already-ended `wardrobe_gain` Event (never scene authority) and a server
  item ID with `ownership=borrowed`. No auto-wear, no purchase, no Goal
  completion. Inspect and reuse recorded items before borrowing.
- Shop try-on (T-415): an item with `world_item_id` is that SKU's single
  piece — category/slot/description come from the catalogue, the model's
  values are ignored — and only at the place that sells it, directly or as a
  piece of an available set sold there (`shop_place_required`, `shop_item_unavailable`, `shop_item_not_a_piece`
  are handled no-effect). The item records `source_world_item_id`/revision.
- Buy (T-415): at the current place (sold there directly or as a piece of a
  set sold there), an available borrowed item with a SKU
  becomes `owned` in place; an untried SKU (a set: each piece) is added as an
  owned item through its own confirmed `wardrobe_gain` Event linked to the
  SKU; owned pieces are reported as `already_owned` (all owned: handled
  `purchase_already_owned`). A loan from a person is returned, not bought.
  One confirmed `wardrobe_purchase` Event records the purchase; no stock, no
  price. Wardrobe CAS, revision bump and outbox as for loans.
- Return: 1–8 distinct instance-scoped IDs that are wearable, borrowed and
  available; a `wardrobe_unavailable` effect clears worn links and keeps
  ownership/source/history. Restoring one's own outfit is a separate wear.
- Batch effects, outbox and receipt commit atomically; same-operation replay
  returns the original IDs; a changed payload conflicts.

## Virtual activities

- `life.activity.start` returns `accepted` with `activity_id` and
  `not_before`; it creates one authority Event and links the run to it in the
  same transaction (`authority_event_id`, bounded `active_until` — see
  [Life World](fluctlight-life-world-contract.md)). A due-linked start commits
  activity, receipt and pending ActionOutcomes together, so a later final-model
  failure cannot orphan the attempt.
- `life.activity.advance` checks elapsed time, obtains a separate structured
  virtual result and atomically records Event, item/body effect, Outcome and
  linked Intention transition. `deferred` stays pending and is not consent to
  extend. Repeated extension from the same source does not add minutes again;
  extending `active_until` never moves `not_before`.
- A paused, cancelled, edited or pause/resumed Intention cannot be completed
  by a stale result; the elapsed activity and its actual effect still stay in
  history and its Outcome resolves, skipping the superseded attempt.
- Scheduled `hair_dye` starts only from a due accepted item linked to an active
  Intention; planning and start keep the current `hair_color`; the completed
  result must confirm exactly the requested colour and changes only
  `hair_color`. For a scheduled activity without a confirmed result, advance
  locks and checks the linked Intention first; pause/cancel/expiry closes the
  run `cancelled` with no body effect.
- An activity started without an Intention registers `life.activity.resolve`
  in the same transaction (stable `activity_resolution:<activity_id>` intent
  and workflow ID, original `not_before`); Temporal waits for that time and
  respects pause. Repair scans only missing/failed intents or completed
  acquisitions whose selected wear follow-up is missing.
- Only a frozen `wear_after_acquisition:true` decision on a wearable purchase
  requests post-acquisition wear: the actual acquired item IDs go to one
  partial `wardrobe.wear` with operation `activity-wear:<activity_id>`. Failure
  or no acquisition is not worn success; replay never grants or wears twice.
  Local midnight never changes current wearing.
- External real payments are out of scope.
- Logical-lease fencing preserves PostgreSQL errors other than missing/token
  mismatch. Only SQLSTATE 40001 allows up to three whole database-only retries
  with the same operation identity; Provider preparation stays outside the
  retry; connection loss, lease loss and unknown commit never auto-retry.

## Current-state fence

`fluctlight_context_generations` is the Fluctlight-scoped read/settlement
fence. Relevant writes (including semantic correction or deletion of a
cognition source, `cognition_claims`, new user `conversation_messages`)
advance the generation in the owning transaction. A projection compares
generations before and after reading; a mutating Tool receipt records before
and after; settlement locks the generation row before checking. An assistant
message insert does not advance the fence (its turn settlement does). Never
replace this with timestamps or history scans.

The Provider-visible current appearance carries one `appearance:ctx_...`
reference built from its snapshot (excluding `captured_at`). Models cite that
token as evidence, not invented `current_state:` tokens or raw wardrobe IDs.
Media requests freeze appearance and wardrobe revisions; completion locks both
authority rows through its stale comparison and commit.

## Model guidance (prompt rules over domain validation)

- An outfit change must complete through `wardrobe.wear` with recorded IDs
  before a photo is requested or the change is claimed; purchase, planning,
  failed wear or accepted media are not proof. Historical photos are described
  by their frozen capture appearance.
- Decision order: current place -> authorized own scene transition -> actual
  acquisition or borrowing -> wear -> photo. Do not assume a shop from a wish
  or history, and do not change scene merely to manufacture a precondition.
- Runtime owns current facts; a summary's `ending_state` is labelled
  `historical_conversation`. If old prose claims new clothes but `worn_items`
  disagrees, reconcile and acknowledge; no invented excuses.
- Scene/Schedule conflicts are resolved from effective Life, current time and
  active activities (valid Event above accepted Schedule) through authorized
  Tools; failed calls leave actual state authoritative. Do not repeat a failed
  call with identical arguments.
- The shared domain-fact authority rule is embedded once in the emitted
  runtime protocol; persona never overrides effective body/wearing/inventory.
  See [Prompt composition](prompt-composition-contract.md).

## Backfill

`go run ./cmd/effective-life-backfill --owner <id> (--all|--fluctlights <ids>) [--apply]`
creates missing baselines (preview writes nothing; rerun reports `skipped` and
keeps newer changes), then `persona-backfill` recompiles the v2 portrait.
`VerifyEffectiveLifeReady` fails readiness when baselines are missing.

## Error matrix

| Condition | Result |
| --- | --- |
| Free-text appearance/outfit lacks temporal/ownership evidence | `appearance_description_requires_semantic_classification` / `outfit_preference_does_not_prove_ownership` |
| Missing/unavailable/wrong-scope item, stale revision, changed payload | Reject without partial effect; same operation replays |
| Foreign Owner wardrobe read, cursor > 128 bytes | Reject before listing |
| Activity before `not_before` / result `deferred` | Accepted/pending; no item, body effect or successful attempt |
| Failed purchase on a due Intention | No item; Outcome settled; Intention requalifies |
| Selected slot also in `remove_slots` | Removal for that slot is ignored; the selected item replaces it |
| Partial with nothing selected or removed | Handled `wardrobe_no_change_requested` |
| Borrow invalid / lender or source missing | `borrowing_items_invalid` / `borrowing_lender_required` / `borrowing_source_required` |
| Return owned/unavailable/non-wearable | `borrowed_item_not_returnable` |
| Wear a returned item | `wardrobe_item_unavailable` |
| Stale wardrobe revision | `wardrobe_revision_conflict` |
| Borrow/return while sleeping | `life_state_sleeping` |
| Failed portrait compilation | Last consistent authority kept; explicit error |

## Tests

`effective_life*_test.go`, `wardrobe_borrow_capability_test.go`,
`r9_lease_fence_test.go`, `r9_recovery_test.go`, workflow timer tests; the
formal Tool matrix follows `formalToolAdapterInventory`. See
[Quality guidelines](quality-guidelines.md).

## Related

- [Life World](fluctlight-life-world-contract.md) · [Goal, Life consistency](goal-life-consistency-contract.md) · [Autonomy](fluctlight-autonomy-contract.md)
- [Media capture plan](media-capture-plan-contract.md) · [Persona layer](persona-layer-contract.md)
