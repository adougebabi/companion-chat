---
paths:
    - apps/core-go/internal/core/world_shared.go
    - apps/core-go/internal/core/world_bootstrap.go
    - apps/core-go/internal/core/world_defaults.go
    - apps/core-go/internal/core/world_configuration_copy.go
    - apps/core-go/internal/core/world_context.go
    - apps/core-go/internal/core/world_runtime.go
    - apps/core-go/internal/core/world_resources.go
    - apps/core-go/internal/core/world_event_context.go
    - apps/core-go/internal/core/world_event_definition.go
    - apps/core-go/internal/core/world_event_generation.go
    - apps/core-go/internal/core/world_event_life_read.go
    - apps/core-go/internal/core/world_event_reclaim_test.go
    - apps/core-go/internal/core/world_event_reliability_test.go
    - apps/core-go/internal/core/world_event_runtime.go
    - apps/core-go/internal/core/world_event_runtime_test.go
    - apps/core-go/internal/core/world_event_surface.go
    - apps/core-go/internal/core/world_event_visibility_test.go
    - apps/core-go/internal/core/creation_world.go
    - apps/core-go/internal/core/schedule_places.go
    - apps/core-go/internal/workflow/world_events.go
    - apps/core-go/internal/workflow/world_event_recovery.go
    - apps/core-go/internal/httpapi/browser/world_validation.go
---

# Shared World And World Events

Why worlds are shared and actors independent is recorded in
[decision 0001](../../decisions/0001-shared-world-independent-actors.md). This
contract states the resulting invariants, world creation, and world events
(manual templates and the hourly generated events).

## Authority

- A world has its own Owner (`owner_actor_id`) and IANA timezone. Access,
  bindings and world-item/inventory sources are authorized by
  `owner_actor_id` (also in database checks). `life_worlds.fluctlight_id` is
  creation provenance only.
- Joining an existing world keeps its world/place/NPC IDs; an explicit
  configuration copy creates a separate parallel world. Equal names or
  definition provenance never merge worlds.
- Relationships, opportunities and private memories stay scoped to the
  interacting Fluctlight. Actor-facing history and opportunity reads never
  disclose another member's private record IDs.
- Shared writes take the Owner mutation coordinator before sorted actor
  lifecycle/Life locks and object writes; private Tools stay actor-local.
  World/binding/child changes invalidate affected member context generations.
  Model and System One requests stay outside mutation transactions.
- Shared place history is Owner/world scoped and records the operating actor.

## Creating and choosing a world

- Activation, preparation and GET never create a world. New drafts carry no
  default world authorization; a legacy `useDefaultWorld=true` without
  `worldChoiceConfirmed` authorizes nothing.
- Existing worlds are offered for explicit selection; only a complete
  zero-world catalogue read offers 使用日常生活世界 / 创建世界. The daily command
  (`creation_preset: "daily"`) rechecks under the Owner world mutation lock and
  returns `409 world_choice_required` on a concurrent create.
- Every explicit new-world path materializes the supplied framework or the base
  framework (8 places in 3 venue categories) plus 2 independent base NPCs with
  immutable definition provenance and unknown position, and seeds the two
  disabled manual starter event templates. Configuration proves no arrival,
  presence, encounter, relationship or memory. Replay returns the same
  world/place/NPC identities.

## Schedules and presence in a shared world

- Replanning keeps completed intervals with their historical world IDs; only an
  exact carried-forward prior interval may keep an old-world place.
  Current/future intervals use the selected world's active places. World
  changes and legacy unbound future places enqueue durable native
  reassessment; a world-aware Schedule marker and inbox identity prevent repair
  loops. Completed history is never rewritten.
- `scene_event` carries the stable place through preparation, digest,
  active-world and closure validation and the refreshed Life. Scene inference
  alone is not NPC presence; confirmed Events and started effective activities
  are actual-presence authority.
- Native event perception marks whether the source world is still current; a
  world switch never applies old weather to the new world.

Schedule place rules: [Life World](fluctlight-life-world-contract.md). NPC
execution: [NPC runtime](npc-runtime-contract.md).

## World events

### Manual templates

- A published `world-event.v1` definition (condition, trigger
  interval/chance/cooldown, duration, scopes, typed effects) is applied to one
  runtime world explicitly. Saving or publishing never applies or triggers;
  first application starts disabled. An upgrade keeps the enabled policy,
  increments the template revision and filters queued work of old revisions.
- Two manual starter templates exist per world (seeded idempotently, disabled,
  no occurred facts). Generated hourly candidates never appear in the editable
  template directory.
- `RepairWorldEvents(ctx, limit)` runs automatic evaluation, queued effects and
  pending physical recovery, each in a short transaction without external I/O.
  Automatic checks store every candidate outcome, advance from the current
  execution time (no backfill) and apply chance/cooldown/conditions. A manual
  trigger bypasses chance only. Failed effects roll back together, keep a
  failed execution and require explicit retry within the original window.
- Routes: `/world/templates/{id}`, `/runs`, `/runs/{runId}`,
  `/runs/{runId}/retry`, `/world/events`, `/world/events/{eventId}`.
  Unattributed history never inherits the current world.

### Effects

- Effects are explicit structured simulation, never interpretation of chat.
  Ambient events keep real Life Event evidence, native facts, body effects and
  outbox but are not scene/location authority. Current world effects join the
  Life context revision. An identified current-scene activity keeps its stable
  place when the place is omitted.
- World/place effects are shared by world; character effects stay target
  scoped. World-only events need no surrogate Fluctlight or fabricated Life
  Event; their applied run is the authority and actually affected/present
  members receive native facts.
- NPC visits create bounded presence and normal opportunities, never a
  relationship. Readers and encounter validation check
  `world_npc_effective_presence_sources`, which drops a cancelled visitor
  immediately. The interrupted routine stays cancelled history; resumption is
  a new actual segment starting now.
- Permanent harm is unavailable. Only recoverable minor injury, with confirmed
  target presence, is admitted; its recovery runs after the duration even if
  the template is disabled, the world switched or the character retired, via
  the existing body recovery writer.

### Hourly generated events

- One durable clock `world_event_generation:<worldID>` per world on the
  `world-events` queue, at UTC hour boundaries, skipping missed slots,
  independent of character pause or chat. Repair only ensures clocks.
- Generation is a tool-free model task whose input holds world settings, real
  places/NPCs, actually present characters and recent events — no private chat
  or persona. `UNIQUE(world_id, slot_at)` and the world advisory lock fence each
  hour before model I/O; terminal slot states are `no_event`, `failed`,
  `skipped`, `admitted`, `rejected` or explicit `awaiting_system_one`. A world without
  active places or NPCs is `skipped / world_base_objects_missing` with no model
  or System One call.
- A candidate is executable only after System One decision point
  `world.event.admit` returns Yes and admission succeeds. No, unclear,
  disabled, unavailable, invalid or audit failure never queues an event.
  Admission rechecks the stored System One config revision under lock, the
  actual world/context/references, target presence and slot expiry, and links
  approval, template and run atomically. Admitted templates use a generation
  source (no fabricated Studio resource) and run once through the structured
  executor. See [System One](system-one-decision-contract.md).
- One generation is bounded to 10 minutes inside the 15-minute Activity
  timeout. Crash repair closes abandoned generating rows after 10 minutes.
  `ReclaimWorldEventGenerationAttempt` reclaims only an overdue, unpaused
  generation Activity: terminate its exact observed Run ID first (failure to
  observe/terminate keeps the attempt), then CAS the intent to retry after one
  minute and mark the slot `world_event_generation_timeout`. Late model or
  System One results never reopen it. The workflow ends when the world no
  longer exists; explicit cancellation is preserved.

### Visibility

`GET /api/diagnostic-records/{kind}?worldId=&intentType=` filters exactly
(<= 256 runes, part of cursor identity). The world page reads
`world-event-generations` and `world.events.generate` clocks by world (no
fluctlight filter, read-only, may read an unbound world) and shows admission
and execution outcome separately; the dataset is excluded from diagnostic
clear. Task lists show `waiting`, last cycle status and next cycle time.

## Error matrix

| Condition | Result |
| --- | --- |
| No explicit daily choice / partial catalogue | No create command |
| Concurrent daily choices | One world; loser gets `world_choice_required` |
| Publication/application/GET | No execution, movement or acquaintance |
| Unpublished/foreign/stale reference | Explicit rejection, no partial apply |
| Unknown effect, permanent harm | Reject definition/execution |
| Condition/cooldown/chance not met | Durable reason, no fake success |
| Cancelled/expired visit | No current visitor; routine resumes now |
| Old clock waiting on its hourly timer | Not terminated |
| Describe/terminate unavailable | Attempt preserved; retry observation |

## Tests

`shared_worlds_test.go`, `world_event_runtime_test.go`,
`workflow/world_events_test.go`. Database tests create disposable databases.
See [Quality guidelines](quality-guidelines.md).

## Related

- [NPC runtime](npc-runtime-contract.md) · [Life World](fluctlight-life-world-contract.md) · [System One](system-one-decision-contract.md) · [Studio](studio-contract.md)
