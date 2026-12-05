---
paths:
    - apps/core-go/internal/core/world_npc.go
    - apps/core-go/internal/core/world_npc_records.go
    - apps/core-go/internal/core/npc_schedule.go
    - apps/core-go/internal/core/world_presence.go
    - apps/core-go/internal/core/world_character_presence.go
    - apps/core-go/internal/core/world_opportunity.go
    - apps/core-go/internal/core/world_opportunity_cognition.go
    - apps/core-go/internal/core/world_encounter_capability.go
    - apps/core-go/internal/core/world_encounter_response.go
    - apps/core-go/internal/core/world_encounter_runtime_test.go
    - apps/core-go/internal/core/world_encounter_service.go
    - apps/core-go/internal/core/world_encounter_writer.go
    - apps/core-go/internal/core/moment_npc_interactions.go
---

# NPC Presence, Opportunities And Encounters

NPCs are shared world identities executed in world time, independent of any
observing character ([decision 0001](../../decisions/0001-shared-world-independent-actors.md),
[Shared world](shared-world-contract.md)). NPC definitions, NPC Actors,
Fluctlights, the Owner and acquaintances are distinct things.

## Signatures

- `RepairWorldNPCPresence(ctx, limit)`, `RepairNPCOpportunities(ctx, limit)`.
- Tables: `world_npc_presence_runs`, operational `world_npc_runtime_clocks`,
  durable `world_npc_opportunities`; final events in `world_encounters`.
- `world.npc.encounter({opportunity_id, expected_revision, decision: contact|pass, reason})`.
  `npc_response` is not a model argument; the independent formal Agent
  `npc_response` produces it with its own structured contract.
- `GET /api/fluctlights/{fid}/npcs/{npcId}/{encounters|presences|opportunities}`,
  GET one opportunity and `POST .../retry`. Reads are paged and Owner scoped.

## Presence

- `planned_position` is a prediction. Actual NPC presence requires a committed
  run matching NPC revision, place, status and time; it starts at the
  executor's current time and missed offline intervals are never backfilled.
  One NPC presence is executed once per world, whoever created the NPC.
- Each NPC tick runs in its own short transaction with an operational polling
  clock. A failing tick rolls back, records error/backoff separately, lets other
  NPCs progress and is reported in the aggregated error.
- Character presence requires a current confirmed Event or a genuinely started,
  still-effective activity whose authority and linked Intention are active. A
  Schedule, membership or inferred scene is never enough.

## Opportunities

- Actual shared presence creates a durable opportunity per eligible member,
  capturing exact event/activity, world, profile and NPC presence versions.
  A 30-minute cooldown per (Fluctlight, NPC) pair applies on top of normal
  autonomy budgets. Joining or browsing a world never creates acquaintance.
- Current environment context carries only relevant, bounded public
  presence/opportunity facts, never the whole NPC catalogue or private NPC
  definitions. A nearby NPC appears only while the character has presence at
  that place (a bare schedule estimate brings none) and carries its public
  name, public role, current presence activity, and from the character's own
  relationships whether it is known with that relationship's label and
  summary. Opportunities carry the NPC's public name.

## Encounters

- NativeCognition chooses contact / pass / defer. For `contact` the Preparer
  runs the independent NPC response outside the effect transaction, using only
  that NPC's private definition and its real relevant interaction history, and
  freezes the first prepared result for the source/definition key. Every
  Preparer path emits a non-empty frozen payload; `pass` freezes
  `state: not_required` without a model call.
- Final execution shares the Life lock with NPC/definition writers and rechecks
  sources, profile, world, versions, current policy and the frozen response.
  Accepted contact may create acquaintance; decline records a sourced attempt
  and memory with no new relationship; pass records no encounter. Event,
  optional relationship, memory, opportunity terminal state, outbox and Tool
  receipt commit together.
- Encounters write the interacting actor's directed relationship and private
  memory. The private NPC definition/reason never enters character Tool output
  or episodic memory. The NPC model keeps its shared interaction experience,
  labelled with participant names.
- `virtual_world_encounter` attribution is the Fluctlight plus the actual
  opportunity — never Owner confirmation or implied human co-presence. Permanent
  harm is unavailable.
- Without a world binding, NPC reads return `422 world_not_configured`; reads
  never initialize a world.

## Error matrix

| Condition | Behaviour |
| --- | --- |
| Pure GET or catalogue application | No movement, opportunity, acquaintance or memory |
| No effective routine/place | No executed presence; explicit prediction/unknown |
| One bad NPC tick | Error/backoff persisted; others advance; error visible |
| Old opportunity revision | Handled no-effect state conflict |
| Event/activity cancelled or expired; world/profile/NPC changed | No interaction side effects |
| Character supplies `npc_response` | Input schema rejects it |
| NPC model failure | Real failed task; no default acceptance |
| Receipt already committed | Original result; no new model call or effect |
| Retry after source expired | Rejected; old presence not revived |

## Tests

`world_encounter_runtime_test.go`, `npc_cross_process_recovery_test.go`,
`shared_worlds_test.go`. Cross-world isolation is proven only with two
distinct configured worlds. See [Quality guidelines](quality-guidelines.md).

## Related

- [Shared world](shared-world-contract.md) · [Autonomy](fluctlight-autonomy-contract.md) · [Memory](fluctlight-memory-contract.md)
