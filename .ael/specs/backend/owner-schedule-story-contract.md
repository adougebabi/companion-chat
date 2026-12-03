---
paths:
    - apps/core-go/internal/core/owner_schedules.go
    - apps/core-go/internal/core/story_overview.go
    - apps/core-go/internal/core/shared_experiences.go
    - apps/core-go/internal/workflow/owner_schedules.go
    - apps/core-go/internal/httpapi/browser/schedule_owner_validation.go
---

# Owner Schedule Requests And Story Reads

Owner-facing cross-day schedule reads, non-overwriting day generation,
promise scheduling, scheduler recovery, and the read-only story overview.

## Signatures

- `GET /api/fluctlights/{fid}/schedules?from=YYYY-MM-DD&to=YYYY-MM-DD`
- `POST /api/fluctlights/{fid}/schedules/requests`;
  `GET /api/fluctlights/{fid}/schedules/requests/{requestId}`
- `POST /api/fluctlights/{fid}/schedules/recover` (`reason`, `idempotencyKey`)
- Workflow intent `schedule.owner` (`OwnerScheduleWorkflow`); HTTP admission
  never calls a model.
- `life_schedule_items.promise_request_id` associates an item with a promise.
- `GET /api/fluctlights/{fid}/shared-experiences/overview` -> `BrowserStoryOverview`
- `GET /api/fluctlights/{fid}/shared-experiences?cursor&limit` ->
  `BrowserSharedExperiencePage` of `BrowserSharedExperience`
- `GET /api/fluctlights/{fid}/shared-experiences/items/{experienceId}` ->
  `BrowserSharedExperienceDetail` (adds the window's original user/assistant
  `messages` with `speaker` owner/character/other)
- `GET /api/fluctlights/{fid}/memories?aboutOwner=true`
- `BrowserMomentRecord.like_count` is distinct from all-reaction `reaction_count`.

## Schedule requests

- Dates use the character's authoritative timezone; ranges are 1–31 days.
- A request carries `localDate`, `expectedRevision`,
  `expectedLifeContextRevision`, `idempotencyKey`, `reason`; a promise request
  adds `promiseId`, `expectedPromiseRevision`, `startAt`, `endAt`.
- Replay of the original request comes before stale date/timezone/mutability
  checks, so a cross-midnight replay returns the original result.
- Admission freezes Foundation/profile/world and life/schedule versions and
  prevents overlapping pending day/promise admissions. Generation never
  overwrites an existing accepted Schedule; it reports preservation.
- Promise associations need the actual accepted execution objects and trusted
  Worker scope; ordinary or model schedule writes cannot create them. An
  association is neither execution nor fulfillment and never becomes an
  executable `action_plan`. Valid future appointments survive replans;
  cancelled or changed-window associations stop being current authority (an
  obsolete D1 association does not block a valid D2 admission).
- After an uncertain transport result the client queries the original durable
  request.

### Scheduler recovery

`schedules/recover` authenticates, audits and commits in one transaction and
re-arms only the original failed/dead-letter `schedule_intent` with its
original payload and workflow identity (Temporal failed-only reuse). Pending,
running or completed intents return an idempotent readback, never a second
scheduler.

## Shared experiences

- A shared experience is one conversation segment (`active` or
  `consolidated`) of a conversation in which both the character and the Owner
  take part, summarizing an exact raw window (definition and chat use:
  [Memory](fluctlight-memory-contract.md)).
- Items carry summary, ending state, core events, open threads, source
  start/end, local date/timezone, message count, first/last message ids and a
  chat href. Segments whose raw window drifted or fed a corrected Memory are
  omitted from the list and are not found in detail.
- Pages order by `(ended_at,id)` descending with an Owner/fid-scoped cursor; a
  page may be shorter than `limit` when candidates are omitted, and
  `next_cursor` stays authoritative. Detail rejects query filters.
  `copresent` is always false.

## Story overview

`OwnerStoryOverview` runs in one read-only repeatable-read transaction
(ownership, active profile, character timezone, counts and cited rows). It
generates no narrative and writes nothing. The response carries
`as_of`, `timezone`, `actor_id`, `profile_id`, and per metric `value`,
`available`, `complete`; footprints are explicitly partial.

- Communication uses the actual participant intervals of shared experiences;
  the first communication is the earliest actual shared message.
- Completed turns deduplicate `(conversation_id, turn_id)` and require an Owner
  user input plus a non-empty persisted assistant reply; split replies count
  once.
- Relationship direction is character -> current Owner: active-profile row
  first, then the null-profile row; never averaged.
- Effective Owner memories have `actor_refs ? owner`, active status and the
  prompt source-liveness predicate (daily memories need all sources live,
  ordinary at least one; `legacy_unknown` keeps its compatibility rule).
- Diary totals count ready day records with a non-empty body from the current
  active attempt.
- Footprints cite original identity/revision/date; undated records stay
  undated, pending promises are never shown as fulfilled.
- `aboutOwner=true` applies the same effective-memory predicate and binds it
  into the cursor scope; default browsing keeps its original inclusion and
  cursor scope. Malformed booleans are rejected.

## Error matrix

| Condition | Result |
|---|---|
| Other Owner/fid or unknown object | Not found / authorization error |
| Range too large, invalid local date | Invalid request |
| Accepted schedule already exists | Preserved; actual result reported |
| Frozen scope/revision changed | Conflict; no new arrangement |
| Promise cancelled, fulfilled or window changed | New admission guarded; history kept |
| Story query with filters | Invalid request (never silently ignored) |
| Any story SQL read fails | The read fails; no fake zeros |
| About-owner cursor reused in another scope | Invalid cursor |

## Tests

`owner_schedules*_test.go`, `story_overview*_test.go`,
`workflow/owner_schedules_test.go`. Browser/Core OpenAPI and generated clients
change together with these routes.

## Related

- [Owner promises](owner-promise-contract.md) · [Life World](fluctlight-life-world-contract.md) · [Memory](fluctlight-memory-contract.md)
- [Command receipts](../frontend/command-receipt-draft-recovery.md)
