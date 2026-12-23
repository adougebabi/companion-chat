---
paths:
    - apps/core-go/internal/core/schedule_capability.go
    - apps/core-go/internal/core/schedule_edit_capability.go
    - apps/core-go/internal/core/schedule_edit_scene_align_test.go
    - apps/core-go/internal/core/schedule_generation.go
    - apps/core-go/internal/core/schedule_generation_live_test.go
    - apps/core-go/internal/core/schedule_generation_test.go
    - apps/core-go/internal/core/schedule_inspect_capability.go
    - apps/core-go/internal/core/schedule_places.go
    - apps/core-go/internal/core/schedule_recovery.go
    - apps/core-go/internal/core/schedule_repair_feedback_test.go
    - apps/core-go/internal/core/schedule_replan_test.go
    - apps/core-go/internal/core/schedule_service.go
    - apps/core-go/internal/core/schedule_service_test.go
    - apps/core-go/internal/core/schedule_tool_regression_test.go
    - apps/core-go/internal/core/schedule_validation_regression_test.go
    - apps/core-go/internal/core/scheduled_activity_capability.go
    - apps/core-go/internal/core/scheduled_activity_closure_test.go
    - apps/core-go/internal/core/scheduled_intention_missed_test.go
    - apps/core-go/internal/core/scheduled_intention_runtime.go
    - apps/core-go/internal/core/scheduled_life_action.go
    - apps/core-go/internal/core/scheduled_life_action_concrete_test.go
    - apps/core-go/internal/core/scheduled_resolution_recovery.go
    - apps/core-go/internal/core/scheduled_resolution_recovery_test.go
    - apps/core-go/internal/core/life_context.go
    - apps/core-go/internal/core/life_context_authority_test.go
    - apps/core-go/internal/core/life_context_commands.go
    - apps/core-go/internal/core/life_context_e2e_test.go
    - apps/core-go/internal/core/life_context_service.go
    - apps/core-go/internal/core/life_context_service_test.go
    - apps/core-go/internal/core/life_context_surface_test.go
    - apps/core-go/internal/core/life_context_test.go
    - apps/core-go/internal/core/life_place.go
    - apps/core-go/internal/core/life_behavior.go
    - apps/core-go/internal/core/place_defaults.go
    - apps/core-go/internal/core/shopping_catalogue.go
    - apps/core-go/internal/core/shopping_items.go
    - apps/core-go/internal/core/world_items.go
    - apps/core-go/internal/core/shop_catalogue.go
    - apps/core-go/internal/migrations/world_catalogue_seed.go
    - apps/core-go/internal/core/world_catalog.go
    - apps/core-go/internal/core/world_framework.go
    - apps/core-go/internal/core/studio_outfits.go
    - apps/core-go/internal/core/inventory_outfit_management.go
    - apps/core-go/internal/workflow/schedule_ledger.go
---

# Fluctlight Life World Contract

A Schedule is a versioned domain life plan for one local day, not cron.
Semantic planning and replanning belong to the model (`cognitive_assessment`
role); Go Core owns validation, versions, context authority, time math,
transactions and workflow. Temporal provides durable timing only.

Identity, occupation, weekday and clock are prompt inputs, never code rules:
`occupation == student && hour < 16 -> studying` and "clone yesterday" are
forbidden.

## Foundation life profile

Foundation `life_profile` holds `appearance`, `social_background`,
`preferences`, `life_habits`, `recurring_commitments`, `relationship_seeds`,
`character_constraints`. Provenance is `user_explicit`, `user_inferred` or
`model_generated`; empty placeholders and `notes` as a semantic fallback are
invalid. Habits and commitments are Schedule inputs, never direct triggers.

## Schedule versions

- One local date has immutable versions and exactly one active accepted
  version. A version records local date/timezone, generation source, items,
  reschedule policy, previous version, trigger/evidence/reason,
  model/prompt/policy versions, diff, status and revision.
- Accepted items cover the full local day without gaps or overlaps; free time,
  rest and sleep are explicit items. Each item names exactly one activity and
  one scene; if the Provider combines alternatives Core splits them into
  contiguous segments. Finer segments when activity/scene changes; a
  continuous activity (e.g. a film) may stay one block.
- Provider enum hints (`very_high | high | medium | low | very_low`) normalize
  to bounded numbers. `UTC+8` canonicalizes to `Asia/Shanghai`.
- Replan replaces only current/future segments through a new version; completed
  history stays. An executable future item stores `intention_id` and a
  validated closed `action_plan` (ordinary text stays descriptive). Replans
  preserve each open link and its plan or fail acceptance; the planner gets the
  `completed_before` boundary and schemas whose link enums contain only
  existing future items of the frozen schedule.
- **Ordinary intention follow-through** (T-419, `intention_follow_through.go`,
  worker repair loop): an open candidate Intention with no executable item is
  read once by System One (point `goal.replenish_plan`): done / now / later
  (later_today, tomorrow, this_week) / none, from the intention, its goal, the
  time, today's schedule and the recent messages. done ends it, none drops
  it; now/later asks `schedule.replan` (Core call, Autonomy surface) to place
  it as one plain item of that day carrying `follow_through_ref`, stored as
  `life_schedule_items.follow_through_intention_id` (no `action_plan`, never
  executed by the activity runtime). Planner enums include current-schedule
  refs plus the ones Core passes; replans keep a ref on its item. When the
  item has passed in the accepted schedule the Intention ends; a ref dropped
  by a later replan is placed again (3 tries). An Intention without a Goal
  stays `candidate` by rule and ends by expiring now. No reading leaves it
  untouched and asks again after 30 minutes (5 times). State:
  `intention_follow_through`.
- Completed history is Core's: the planner sees only unfinished items, with
  times in the character's zone and offset, and returns items from
  `completed_before` on. Core copies the accepted items before the boundary,
  ends the running one there, drops planner items that end by it, starts a
  crossing one at it, and continues the running item until the planner's first
  item. A proposed place key given as `place_id` becomes the `place_ref`;
  `planned_action_slot` is dropped when there is no planned action.
- A replacement is rejected while an executable activity from the current
  version is `in_progress`, or `deferred` with an `in_progress` Intention.
  Cancelling an accepted Schedule cancels its open linked Intentions and their
  trigger intents in the same transaction (also when the item window has
  ended); a Goal with no other open Intention is cancelled.
- User commitments are explicit high-authority facts. Affect, drives, Goals or
  interaction may lead the model to propose a replan; code thresholds never
  invent schedule changes.

### Places in the Schedule

Generation/replanning receives the declared residence, the bound world's
settings/timezone and active places. Items select an existing
`place_ref`/`place_id` or propose `new_places` local keys, which Core
validates and registers during acceptance after replay/CAS. No text-to-ID or
same-name matching. `location_kind=transit` has no venue ID; unknown stays
unknown. A plan never proves travel or arrival. World-specific replan rules are
in [Shared world](shared-world-contract.md).

### Tools

- `schedule.inspect` — today's accepted schedule (`list` with paging, or
  `detail` by `item_id`); executable `action_plan` data is stripped.
- `schedule.edit` — targeted `move | revise | cancel` of a future item with
  `expected_revision`; cancel also cancels linked Intentions.
- `schedule.replan` — model replan of remaining segments. With `go_now`
  (activity, duration, existing `place_id` or `new_place`) Core lays it out
  without the planner: history kept, the activity from this minute, covered
  items cut or moved after it, a new place proposed through `new_places`, and
  the current scene aligned (arrival) in the same transaction. Without
  `place_id` or `new_place` the activity happens where she is: the item takes
  the current life `place_id` (and location), so starting something in a shop
  keeps its shelf (T-415) and the place's photo prompt. A chat reply
  that says the character goes now uses it; in direct chat it runs after the
  reply is committed.
- `intention.schedule` — links a future virtual action to an item; see
  [Autonomy](fluctlight-autonomy-contract.md).

## Current-day lifecycle

- Creation commits exactly one stable `schedule.current_day` intent
  (`intent_id=schedule_intent:{fid}`, `workflow_id=schedule:{fid}`, queue
  `lifecycle`) with the Foundation; it never calls a model or starts Temporal.
  Initial ordering (world/persona -> wardrobe -> schedule -> visual identity) is
  in [Initialization preparation](initialization-preparation-contract.md).
- `CurrentDayScheduleWorkflow` is long-lived: its Activity
  (`EnsureCurrentDaySchedule`) reloads the Fluctlight, canonicalizes the IANA
  zone and generates only a missing Schedule for the **current** local date —
  never a missed historical date. It then sleeps to the zone-aware local
  midnight (`workflow.Now`, `workflow.Sleep`) and continues as new. A missing
  or invalid zone fails new histories explicitly.
- Real generation errors use the Activity retry policy and then fail visibly.
  Owner rule: two attempts. The Activity already retries twice, but the outer
  intent budget (`scheduleMaximumAttempts`) is still three executions before
  dead-letter — task T-288. Only CAS / life-context staleness returns `pending`
  (5-minute sleep, continue as new, fresh snapshot). Owner recovery
  (`POST .../schedules/recover`) re-arms the original intent; see
  [Owner schedules](owner-schedule-story-contract.md).
- A `reflection`-role response without `items` is never an accepted plan.
  Schedule and daily review share the timezone default (`Asia/Shanghai` when the
  identity field is absent).
- WakeUp needs one accepted (or superseded) Schedule to exist before its first
  release; later pending days do not block it.

## Context authority

- Order: confirmed active Event > accepted current Schedule item > explicit
  `unplanned / schedule_pending`. No accepted plan means pending, never a
  fabricated past activity.
- Conversation Presence (`life_presence_overlays`, authenticated actor) only
  overlays user presence/current task; it never fabricates scene, activity,
  location or Event. Legacy `life_presence` is not authority.
- `life_context.scene/activity/location` is the Fluctlight's (`actor_self`)
  fact; `scene_event` changes only that subject. A human's self-reported
  location is conversation evidence, never a Fluctlight move.
- Timezone change preserves history, supersedes future versions and regenerates
  future plans/timers in the new zone. DST: gaps reject, folds take the earlier
  instant; offsets are stored, naive local strings never compared.
- Activation zone priority: explicit/model-recognized
  `core_persona.identity.timezone`, then the validated device zone
  (`initializationTimezone`), then `Asia/Shanghai`. An invalid explicit zone
  rejects activation. Browser `datetime-local` values are wall clock in the
  Fluctlight zone.

### Activity boundary and publication freshness

- `life.activity.start` creates one authority Event linked by
  `authority_event_id`; `active_until` is bounded by the current item/Event and
  a finite result window. A run projects as current only while both boundaries
  hold. Scene end/switch, Owner cancellation and expiry close linked runs; a
  late result writes no wardrobe/body effect. `source_event_id` is the result
  Event, distinct from the authority Event. Activity details are in
  [Effective Life](effective-life-contract.md).
- A model-authored reply carries the Life Context revision frozen for that
  decision into the publication transaction; a changed revision rejects the
  message with `ErrLifeContextStale` (user message kept). An Event sourced by
  the same turn's frozen source fact may advance the revision without blocking
  its own reply. Committed replies replay unchanged.

## World catalogue, shopping and outfits

- **Framework.** World definitions use `world-framework.v1`:
  `venues[{key,name,places:[{key,name,alias,floor,description,atmosphere,
  furniture,layout,visual_prompt}]}]` with definition-local keys. Applying an exact
  publication materializes the venue directory and places in one CAS/
  idempotent command; each place has a stable `[category_key, place_key]`
  framework key. Reapply appends missing keys and preserves existing IDs,
  names and local edits. Canonical place names are fixed; alias/floor/
  description/atmosphere/furniture/layout stay editable. Browsing or
  materialization never moves anyone.
- **Place visual prompt (T-414).** `details.visual_prompt` (<= 1000) is a
  Chinese image description of what a camera sees at the place (space,
  light, furnishings, materials, colours; no people, actions or text). World
  generation, schedule `new_places` and the go-now new place ask for it; the
  Owner may set it by SQL. A self-in-frame picture at the current place uses
  it ([Media capture plan](media-capture-plan-contract.md)).
- **Venue categories.** `PUT .../world/catalog/{wid}` accepts
  `venueCategories[{id,name}]` (at most 32, unique non-empty IDs/names, all
  existing entries retained, IDs and names fixed after creation). A category
  may exist without places; it is metadata, not an enterable store.
- **World items.** `item-definition.v1` is a bounded
  `item_kind/category/slot/description` with no ownership, wearing or
  credentials, applied to a `world_items` catalogue entry. Catalogue IDs are
  `world_item_id`, distinct from inventory IDs. Text `item_pool` or a
  definition never grants inventory.
- **Shop catalogue (T-415, T-416).** World items belong to the shared world:
  `fluctlight_id` (creator provenance) and the Studio source pair are
  optional, so the Owner seeds SKUs by SQL
  ([template](../../../docs/world-shop-catalogue-seeding.md)). `place_id` is
  the place that sells it (null: anywhere). A single piece is
  `{item_kind: wearable|object, category, slot (wearable only), description}`;
  a set is `{item_kind: set, description, components: [1-8 single SKU ids of
  the same world]}` and is available only while every piece is. Rows that do
  not validate are skipped on read, never shown half-valid. At a place that
  sells something the chat world environment lists up to 12 SKUs
  (`items_for_sale`, hourly rotation by `md5(id||hour)`); browsing never
  changes inventory. Trying on and buying are `wardrobe.borrow` /
  `wardrobe.buy` ([Effective Life](effective-life-contract.md)); inventory
  may link a world item without a Studio source, a Studio source still needs
  its world item.
- **Shopping.** `life.activity.start` takes single item fields or a bundle
  array, never both. Under the Life/registry lock it validates exact item
  fields, current world, availability and the bound place, and freezes
  `catalogue_source` in the request (a set is refused with
  `shopping_catalogue_set_use_pieces`: buy its pieces); the model never supplies source authority.
  A text location never establishes place identity. Precondition failures are
  handled no-effect feedback: `shopping_catalogue_place_required`
  (`required_place_id`) or `shopping_catalogue_definition_mismatch` (`field`,
  `expected_value`). Only a due successful result grants inventory; the insert
  records the `purchase_result` Event plus exact resource/version/world entry
  atomically (legacy free-description shopping keeps null provenance).
  Different activities may buy copies; one activity never duplicates its
  acquisition. Wearing is separate.
- **Outfit definitions.** `outfit-definition.v1` references 1–16 exact
  wearable item publications with no repeated slot. Applying it maps each
  reference to an actual inventory ID chosen by the Owner (same-slot
  substitute only as an explicit recorded override) and calls the existing
  profile-scoped outfit writer (`saveOutfitTx`). It neither acquires nor
  dresses. Archive guards protect referenced sources, worlds, places and saved
  combinations.

## Error matrix

| Condition | Result |
| --- | --- |
| Gaps/overlaps/out-of-day times/invalid zone | Reject; keep prior version or pending |
| Unauthorized Actor/Event/Goal reference | Reject before acceptance |
| Replan rewrites history or drops an open link | Reject; keep existing plan |
| Edit targets past / unknown item | `schedule_edit_history_immutable` / `schedule_item_not_found` |
| Edit CAS mismatch | `schedule_edit_revision_stale` |
| Edit/replan while activity running | `schedule_active_activity_replan_blocked` |
| Invented `intention_id` / corrupt stored plan | `schedule_replan_intention_link_unknown` / `schedule_replan_action_plan_missing` |
| Duplicate dispatch / restart | Same intent/workflow ID; existing current day is a no-op |
| Offline across midnight | Only the current day is generated |
| Category remove/rename, stale world revision | Reject; prior authority kept |
| Catalogue item needs another place | Handled needs_input, no start |
| Completed shopping without item | Activity ends; wardrobe and acquisition Goal unchanged |

## Tests

`schedule_*_test.go`, `life_context*_test.go`, `r8_recovery_test.go`,
`workflow/workflow_test.go` (local midnight, DST, continue-as-new). See
[Quality guidelines](quality-guidelines.md).

## Related

- [Effective Life](effective-life-contract.md) · [Shared world](shared-world-contract.md) · [Autonomy](fluctlight-autonomy-contract.md)
- [Owner schedules and story](owner-schedule-story-contract.md) · [Workflow](fluctlight-workflow-contract.md) · [Studio](studio-contract.md)
