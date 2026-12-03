---
paths:
    - apps/web/src/react-app/pages/PeoplePage.jsx
    - apps/web/src/react-app/views/PeoplePage.jsx
    - apps/web/src/react-app/shared/AboutYouPanel.jsx
    - apps/web/src/react-app/shared/PeopleParts.jsx
    - apps/web/src/react-app/shared/PeopleSourceSheet.jsx
    - apps/web/src/react-app/shared/PersonDefinition.jsx
    - apps/web/src/react-app/shared/PersonDetail.jsx
    - apps/web/src/react-app/shared/PersonRecords.jsx
    - apps/web/src/approved-ui/people-commands.mjs
    - apps/web/src/approved-ui/people-presentation.mjs
    - apps/web/src/v3-domain/about-you.js
    - apps/web/src/v3-domain/npc-management.js
    - apps/web/src/v3/proto/components/npc-runtime-records.js
    - apps/web/src/styles/replica-people.css
---

# People page (人物关系) and About You

PeoplePage owns world people, About You and relationship tabs plus native
routes `/c/:fid/people/{list,npcs,npc/new,npc/:id,npc/:id/edit,owner}`;
relationship revision `/people/relation/:relId` is a retained tool. The page
owns its own heading.

## Reading

- A person is "known" only when a stored relationship targets that Actor and
  belongs to the active personality or the global null scope. Directory
  membership, predicted presence or a declined encounter never imply acquaintance.
  Current presence, prediction, default home and confirmed historical encounters
  are separate location facts.
- Relationship display uses the shared Chinese role fallback for `unknown`
  (headline and source/revision Sheets); user-authored prose is never rewritten.
  Known `metrics` numbers use Chinese percent labels; imported relations don't
  imply an authored owner target or stable trend without source.
- About You never traverses the full ActorContext recursively. Knowledge,
  relationship basis and revisions open a bounded `PeopleSourceSheet` (only its
  body scrolls; header and download footer stay; no scrollbar gutter) with
  Chinese fields and real revision times; full raw values via explicit download.
  Self-authored facts, learned facts, relationship revisions and lived shared
  experiences are separate datasets. History counts loaded field records.
- Confirmed empty relationship directory uses `EmptyState variant="page"`.

## About You commands

- `readBackground`/`saveBackground`: submit only changed fields; omission keeps
  hidden/unknown values. Age and gender are free strings; nulls/booleans keep
  real values. Owner uses current-facts CAS (`facts_gen_N`); other humans use
  their opaque context version. Owner reasons <= 500 code points; other Actor
  reasons <= 1000 UTF-8 bytes; checked before any request.
- Owner readback needs coherent background/current-facts proof; a newer context
  fact ID alone cannot prove an older Owner detail. `owner_defined` facts stay
  separate from learned statements and effective memories.
- Dirty cancellation requires a real discard confirmation.

## NPC and encounter commands

- NPC edits keep the complete routine/status/enabled/positionMode body; reviewed
  rebases replace untouched values and keep actual edits. Reference-blocked
  deletion keeps the original command and offers archive via the runtime update.
- New person: save definition → publish exact version → read preview → explicit
  apply. Persist only the resource identity/version pointer; never create
  runtime NPCs directly. Core keeps `local_overrides`; previews cannot promise to
  overwrite them. Apply receipt must prove resource/version/runtime revision; a
  later current source is presented as superseding, not as the original version.
  Global NPC definitions need no runtime character; an existing runtime with an
  empty diff disables apply (UI and handler).
- Actual encounters need explicit confirmation, real place/time/evidence and
  life-context revision. Receipts include encounter/event/relationship/memory IDs
  and readback verifies them before closing. Opportunity retry reassesses the
  original revision and never forces acquaintance.
- Command forms render complete groups with `replica-profile replica-people
  companion-form-stack lp-wide` on the portaled root. Inline edits resolve newly
  mounted button refs after paint to restore focus.

## Tests

`apps/web/test/demo-replica-people.test.mjs`.

## Related

[NPC runtime](../backend/npc-runtime-contract.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md)
