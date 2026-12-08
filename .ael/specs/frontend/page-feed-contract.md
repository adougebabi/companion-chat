---
paths:
    - apps/web/src/react-app/pages/FeedPage.jsx
    - apps/web/src/react-app/views/FeedPage.jsx
    - apps/web/src/react-app/shared/FeedDetail.jsx
    - apps/web/src/react-app/shared/FeedMediaPicker.jsx
    - apps/web/src/react-app/shared/FeedParts.jsx
    - apps/web/src/react-app/shared/FeedPost.jsx
    - apps/web/src/approved-ui/feed-presentation.mjs
    - apps/web/src/v3/moment-reading.mjs
    - apps/web/src/v3-domain/moments.js
    - apps/web/src/v3/proto/components/moment-card.js
    - apps/web/src/v3/proto/components/moment-composer.js
    - apps/web/src/styles/replica-feed.css
---

# Feed page (动态)

FeedPage owns `#/feed` and the native `/feed/:postId` dialog, using the
moments provider's paged list/record/comments/interaction APIs only.

## Reading

- Queries bind fid/status/q/cursor; changing scope resets the cursor. A role
  filter selects `owner_fluctlight_id` scope, not author identity. "我发布的"
  filters loaded records by `author_type=user` and keeps older-page loading
  available and labelled.
- Global reads use `useWorkspaceRead` with `characterScoped=false` (Owner,
  identity and epoch fences kept); the feed works with no selected character.
  `RequestStatus ownerScoped` may follow an explicit request/fid while another
  role is selected, validating request ID and fid.
- Authors, counts, `viewer_reaction`, media readability and timestamps are
  formal data; `like_count` is not `reaction_count`. Owner-authored posts
  (`author_type=user`) show the author as "我". Unreadable media stays
  unavailable. Busy and error are checked before showing an empty result.
- `momentReading` is a narrow reading projection for historical corruption,
  explicitly labelled with an original-text disclosure; stored text and
  legitimate languages are never rewritten.
- Every confirmed detail refresh adopts the record into the list (filters
  applied, older revisions refused). A hidden detail leaves no stale visible card.

## Commands

- Publishing always uses the Owner's identity. `createMoment`'s `worldId` is a
  Fluctlight scope ID, not a runtime world ID. Attachments keep their producer
  scope and never prove real events.
- Sharing suggestions return an OwnerRequest, not a post; show the actual
  decision and link a publication only from real result effects. A failed
  suggestion or failed dynamic may seed a separate editable draft, submitted only
  by explicit send; failure history stays.
- Comment / reaction / hide / restore / NPC retry use `WorkspaceCommandDialog`
  with original body/key and object revision. Comment drafts key on post ID.
  Comment receipts are updated moments: verify new revision/count and actual
  author/text, following comment cursors if the accepted comment moved to an
  older page (never get stuck checking only the latest page).
- Hide keeps comments/provenance and blocks interaction until restore. NPC retry
  reassesses only the original interaction and cannot create acquaintance or copresence.
- Known publication/suggestion drafts and command recovery stay reachable after
  refresh; resolved records clear after verified success.
- Composer group root: `replica-feed companion-form-stack lp-wide`.

## Tests

`apps/web/test/demo-replica-feed.test.mjs`.

## Related

[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Media](page-media-contract.md)
