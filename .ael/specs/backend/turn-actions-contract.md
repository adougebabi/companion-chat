---
summary: Core decides and executes the character's actions (picture, outfit set, go now, routine selfies) before the chat model writes, and hands them to it as facts.
paths:
    - apps/core-go/internal/core/turn_actions.go
    - apps/core-go/internal/core/turn_actions_test.go
    - apps/core-go/internal/core/wardrobe_outfit_change.go
    - apps/core-go/internal/core/wardrobe_outfit_change_test.go
    - apps/core-go/internal/core/routine_actions.go
    - apps/core-go/internal/core/routine_actions_test.go
    - apps/core-go/internal/migrations/act_before_speech.go
    - apps/core-go/internal/core/reply_action_tags.go
    - apps/core-go/internal/core/reply_action_tags_test.go
---

# Act Before Speech Contract

The character's actions — sending a picture, changing clothes, going
somewhere now — are decided and executed by Core **before** the chat model
writes, and handed to it as facts. The chat model describes what already
happened; it never has to remember to call a tool (T-410–T-412). What the
character does on her own she marks with an action tag in the same reply, and
Core runs it (T-413).

Why: reading actions out of the reply text (T-351, T-384, T-396–T-409) fails
in both directions. A habitual daily selfie is never mentioned in chatty text;
a reply that only says "这就来啦" after the person urged "立刻！" is not read as
a picture (observed 12-08 03:43: no 0.49 / unclear 0.42); a reply that names
only the dress changes only the dress and leaves the old shoes and socks.

## Sources of an action

1. **The person's request** (T-411). Before the direct or fact-only private
   reply, System One reads the current input with the last messages and asks
   what the person asks the character to do now.
2. **The character's routines** (T-412). Routine actions extracted from the
   persona's `recurring_commitments` and `life_habits` (e.g. "每天早上发一张
   自拍到动态") run at their time from WakeUp, without any text mentioning
   them.
3. **The character's own words.** For things the character does on her own:
   the direct reply ends with action tags (T-413, below); kinds without a tag
   are still read by the post-reply reading (`reply_effects.go`). Both skip
   any effect already executed before the reply this turn or already called
   by the model.

## Action tags (T-413, `reply_action_tags.go`)

Why: MeroMero narrates a photo or a change of clothes without calling a Tool,
and System One reading free text misses some and the picture then disagrees
with what the text said. Inline marks come from the same generation as the
words; the 12-08 probe on MeroMero tagged 10/12 positives and 0/9 negatives
once the rule said tags are not a status bar and the outfit tag names only the
changed garments. Owner priority: a missed picture is worse than an extra one.

- Direct chat protocol rule 5: when the character really takes a picture,
  changes clothes or sets off now, the last part is a speech part holding only
  tags, one per line: `[拍照: 画面]`, `[换装: 换上的几件]`, `[出发: 去哪里]`,
  `[买下: 买什么]` (full-width 【】 and ：, and a tag without content, are accepted). Most
  replies carry none.
- Tags are removed from every part and from plain text before normalisation
  (`replyPartFields`, `adoptReplyParts`, `replyArgumentText`); a part that was
  only tags is dropped; a reply that was only tags has nothing to send
  (`direct_reply_parts_invalid`). The streaming `candidate_preview` also hides
  a tag still being written (`stripPartialReplyActionTag`).
- `planReplyEffects` reads tags from the raw reply arguments. A tagged kind
  runs without its claim question, also when System One or its point is off;
  an untagged kind keeps its question. Availability rules are unchanged: a
  Tool the model already called or a turn action already ran is not run again.
  - `[拍照]` → `media.image.generate`; the scene is added to the intent
    (`画面：…`); who is in it comes from the subject question, else `me`.
  - `[出发]` → `schedule.replan` with `go_now`, deferred until the reply is
    committed; the place is given to the go-now extraction
    (`character_sets_off_to`) and the replan intent.
  - `[换装]` → the named garments are anchors of `wardrobe.wear` `mode:
    outfit` (T-410 builds the whole set). A name is the one available
    wearable item whose description equals or contains it (or is contained by
    it); else the one SKU the current place sells (T-415, by name, then
    description; a set means all its pieces). Other names go to one System One
    batch (`reply.outfit_claim`) asking, per name, which item it is (`item_N`,
    a shop SKU `shop_N`, or `not_owned`) and what kind of garment it is
    (stored slot); the top option is taken. A SKU piece she already has (tried
    on or bought, `source_world_item_id`) is worn as that item; otherwise it is
    a try-on registered with `wardrobe.borrow` carrying its `world_item_id`. A garment she does
    not own is a **try-on** (owner choice B): Core registers it with
    `wardrobe.borrow` (lender `试穿`, slot from the answer, description = the
    name) and wears it as an anchor, so it is kept and can be bought later.
    Without an answer or without `wardrobe.borrow` the name is dropped
    (`reply.effects.outfit_unresolved`, `tag_item_unresolved`).
  - `[买下]` (T-415) → `wardrobe.buy`. Each name is a tried-on shop item
    (borrowed with `source_world_item_id`, by description), else a SKU of the
    current place; a bare `[买下]` buys the shop try-ons she is wearing.
    Unmatched names are `reply.effects.buy_unresolved`.
- Execution order and call identity are those of the reply effects: try-on
  registration (index 4) → outfit (0) → buy (5) → promise (3) → picture (1);
  go now after the reply commits.

## Turn actions (T-411, `turn_actions.go`)

Hook: `RunConversationCognitionAgent`, after `withPrivateReplyRun` and before
the direct-turn snapshot and prompt assembly; not for a reply retry. One
System One batch, state `{recent_messages, current_input, character}` where
`recent_messages` are the last four messages (`对方:` / `角色:`) and
`character` is the current place, activity and worn items:

| Question | Point | Options | Action |
| --- | --- | --- | --- |
| `turn_picture` | `reply.media_claim` | yes / no / unclear | does the person ask for a picture now (including repeating or urging an earlier request)? |
| `turn_picture_subject` | `reply.media_claim` | me / me_with_others / others / nobody | who should be in it |
| `turn_outfit` | `reply.outfit_claim` | yes / no / unclear | does the person ask the character to put on, change into, take off or try on clothing now? |
| `turn_go` | `reply.plan_claim` | yes / no / unclear | does the person ask the character to go somewhere or start doing something right now? |

Each is taken when `yes` is the single most likely answer with ≥ 0.35 (the
action rule of `reply_reading_policy.go`). Execution order, each through
`ExecuteTool` under operation `turn-action:<source_fact>:<name>`:

1. outfit — when the current place sells SKUs (T-415), one more System One
   choice `turn_outfit_shop` (`none` / `shop_N` over that shelf) asks which
   SKU the person asks her to try on; a chosen SKU (a set means each piece)
   wears the pieces she already has from it and tries the rest on with one
   `wardrobe.borrow` (lender `试穿`, `world_item_id` per piece), and these are
   the anchors (the fact carries `trying_on_from_shop`). Otherwise the slot
   questions of the post-reply outfit path, asked about the request, pick the
   requested owned items as anchors. Then `wardrobe.wear` `mode: outfit`
   (below);
2. go — `schedule.replan` with `go_now` from the go-now extraction
   (T-408), using the current input as the statement;
3. picture — `media.image.generate` with target `conversation`, `intent`
   from the recent messages and current input, `capture.in_frame` from the
   subject answer; it runs after 1–2 so it shows the new outfit and place.

The projection is rebuilt after an executed action, and
`stable["turn_actions_done"]` lists what happened (picture being taken and
what it shows, outfit now worn, where the character went) with the rule:
these already happened before your reply; describe them as done, do not call
tools for them again. Executed names are put on the context so the post-reply
reading does not ask or run them again. A failed action is listed as failed so
the reply does not claim it. The character may still refuse in words; the
request was the person's and the effect is already recorded.

## Outfits change as whole sets (T-410, `wardrobe_outfit_change.go`)

- `fluctlight_wardrobe_outfits.kind` is `saved` (default) or `trial`;
  `fluctlight_wardrobe_states.current_outfit_id` names the outfit being worn
  (null after an ad-hoc partial wear).
- `wardrobe.wear` `mode: outfit`: `item_ids` are the garments that must be
  worn (anchors), or `outfit_id` names an outfit. Prepare resolves a complete
  outfit:
  1. `outfit_id` given: exactly that outfit.
  2. else a `saved` outfit of the working profile containing every anchor
     whose items are all available (most recently updated first);
  3. else a **trial outfit**: the current worn items, minus every slot an
     anchor occupies or conflicts with (`full_body`/`dress` ↔ `upper_body`/
     `lower_body`), plus the anchors; then one System One request (point
     `reply.outfit_claim`) picks, per coordinating slot (outer, socks, shoes,
     accessory, and a body slot the anchors left open), which available item
     completes the outfit for the anchors and the current scene (argmax). The
     worn item is one option marked as worn, never the default; `none` is
     offered for optional slots; without an answer the worn item stays. The
     trial outfit is saved (`kind=trial`, name `试穿 <anchor descriptions>`)
     so it can be bought or kept later.
  ExecuteTx saves the trial outfit when needed and wears the whole outfit,
  setting `current_outfit_id` (null after any other wear).
- The post-reply outfit path, turn actions and the wear after a completed
  shopping activity use `mode: outfit`. An Owner's wear request stays
  `partial` (the Owner chose one exact item). `partial` always takes off worn
  items that conflict with a newly worn one-piece, top or bottom.
- Try-on: shop items registered with `wardrobe.borrow` are available anchors;
  the trial outfit keeps them so a later purchase can take the outfit as is.

## Routine actions (T-412, `routine_actions.go`)

- `fluctlight_routine_actions`: per Fluctlight and profile, extracted from
  `recurring_commitments` + `life_habits` by one structured task
  (`routine_actions_v1`, routed like the reply action check) whenever the
  source digest changes; the previous extraction is replaced. Each routine:
  `kind` (`share_photo`), `subject` (`selfie` / `outfit` / `scenery` /
  `food` / `other`), `channel` (`moment` / `private_message`), local window
  `start`–`end` (HH:MM), `days` (`daily` / `weekdays` / `weekends`),
  `description` (the source wording).
- Due: the local time (schedule timezone) is inside the window on a matching
  day, the character is awake, and no run exists for `(routine, local_date)`
  (`fluctlight_routine_runs`, unique). WakeUp's next due time is clamped to
  the next window start so a window is never skipped.
- WakeUp runs a due routine before its System One gate and its model
  (a due routine is not deferred; a sleeping character skips it). For
  `moment`, Core calls `moment.publish` with the routine as the independent
  Moment Writer's topic (the Writer still writes the text and is told a
  picture taken now is attached), then `media.image.generate` with target
  `moment`; for `private_message`, the picture goes to the owner's
  conversation. The WakeUp model receives `routine_actions_done` in its input
  and only writes the words around it. The run row records the outcome.
