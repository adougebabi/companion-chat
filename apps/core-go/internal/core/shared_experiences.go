package core

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A shared experience is one summarized stretch of real conversation between
// the character and its Owner: a conversation segment cut at an idle gap. It
// keeps the exact message window it summarizes, so the Owner can open the
// original messages and the chat can recall what happened without a Memory
// retelling it. Segments consolidated by the retired daily Memory remain
// experiences. Communication never proves physical co-presence.

const (
	sharedExperienceChatLimit  = 6
	sharedExperienceChatBudget = 1800
)

type sharedExperienceSegment struct {
	ID, ConversationID, Summary, EndingState, Timezone, LocalDate, Digest string
	From, To, Revision                                                    int
	Refs                                                                  []string
	OpenThreads, CoreEvents                                               []any
	StartedAt, EndedAt                                                    time.Time
	Messages                                                              []ConversationSummarySourceMessage
}

const sharedExperienceSelectSQL = `SELECT s.id,s.conversation_id,s.from_sequence,s.to_sequence,s.source_message_refs,s.source_digest,s.summary,s.revision,
 COALESCE(s.ending_state,''),s.open_threads,s.core_events,COALESCE(s.timezone,''),COALESCE(s.local_date::text,''),s.started_at,s.ended_at
 FROM public.conversation_summaries s
 WHERE s.owner_fluctlight_id=$1 AND s.status IN ('active','consolidated') AND s.started_at IS NOT NULL AND s.ended_at IS NOT NULL
 AND EXISTS(SELECT 1 FROM public.conversation_participants f WHERE f.conversation_id=s.conversation_id AND f.actor_id=$1)
 AND EXISTS(SELECT 1 FROM public.conversation_participants h WHERE h.conversation_id=s.conversation_id AND h.actor_id=$2)`

func scanSharedExperienceRows(rows pgx.Rows) ([]sharedExperienceSegment, error) {
	defer rows.Close()
	result := make([]sharedExperienceSegment, 0)
	for rows.Next() {
		var item sharedExperienceSegment
		var refs, openThreads, coreEvents []byte
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.From, &item.To, &refs, &item.Digest, &item.Summary, &item.Revision,
			&item.EndingState, &openThreads, &coreEvents, &item.Timezone, &item.LocalDate, &item.StartedAt, &item.EndedAt); err != nil {
			return nil, err
		}
		item.Refs = conversationSummarySourceRefValues(decodeArray(refs))
		item.OpenThreads, item.CoreEvents = decodeArray(openThreads), decodeArray(coreEvents)
		result = append(result, item)
	}
	return result, rows.Err()
}

// loadSharedExperienceSource reads the exact summarized window. A segment
// whose messages changed, or whose sources fed a corrected Memory, is not a
// trustworthy experience and is skipped, as summary retrieval already does.
func loadSharedExperienceSource(ctx context.Context, q lifeContextQuerier, fid string, item *sharedExperienceSegment) (bool, error) {
	length := item.To - item.From + 1
	if length < 1 || length > conversationSummaryMaxMessages {
		return false, nil
	}
	messages, err := readConversationSummaryMessages(ctx, q, item.ConversationID, item.From, item.To, length)
	if err != nil {
		return false, err
	}
	if len(messages) != length || !sameStringSlice(conversationSummarySourceRefs(messages), item.Refs) || conversationSummarySourceDigest(messages) != item.Digest {
		return false, nil
	}
	corrected, err := summaryContainsCorrectedMemorySource(ctx, q, fid, item.ConversationID, item.From, item.To)
	if err != nil || corrected {
		return false, err
	}
	item.Messages = messages
	return true, nil
}

func sharedExperienceHref(fid string, item sharedExperienceSegment) string {
	query := url.Values{"conversation": {item.ConversationID}}
	if len(item.Messages) > 0 {
		query.Set("message", item.Messages[0].ID)
	}
	return "#/c/" + url.PathEscape(fid) + "/chat?" + query.Encode()
}

func sharedExperienceItem(fid string, item sharedExperienceSegment) map[string]any {
	first, last := "", ""
	if len(item.Messages) > 0 {
		first, last = item.Messages[0].ID, item.Messages[len(item.Messages)-1].ID
	}
	return map[string]any{
		"id": item.ID, "kind": "conversation_segment", "summary": item.Summary, "ending_state": item.EndingState,
		"core_events": stringSliceAny(conversationSegmentTexts(item.CoreEvents)), "open_threads": stringSliceAny(conversationSegmentTexts(item.OpenThreads)),
		"conversation_id": item.ConversationID, "revision": item.Revision,
		"started_at": item.StartedAt.UTC().Format(time.RFC3339Nano), "ended_at": item.EndedAt.UTC().Format(time.RFC3339Nano),
		"local_date": item.LocalDate, "timezone": item.Timezone, "message_count": len(item.Messages),
		"first_message_id": first, "last_message_id": last, "source_ref": "conversation_summary:" + item.ID,
		"copresent": false, "href": sharedExperienceHref(fid, item),
	}
}

func conversationSegmentTexts(values []any) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if text := strings.TrimSpace(stringValue(value)); text != "" {
			result = append(result, text)
		}
	}
	return result
}

// OwnerSharedExperiences lists summarized conversation stretches, newest first.
func (a *App) OwnerSharedExperiences(ctx context.Context, owner, fid string, q url.Values) (map[string]any, error) {
	if _, err := a.DB.GetFluctlight(ctx, fid, owner); err != nil {
		return nil, err
	}
	limit, err := reflectionReadPage(q)
	if err != nil {
		return nil, err
	}
	scope := stableDigest(jsonString([]any{"shared-experience-segments", owner, fid}))
	cursor, err := decodeOwnerReadCursor(q.Get("cursor"), scope)
	if err != nil || (q.Get("cursor") != "" && (cursor.ID == "" || cursor.Time.IsZero())) {
		return nil, invalid("invalid shared experience cursor")
	}
	rows, err := a.DB.Pool().Query(ctx, sharedExperienceSelectSQL+` AND ($3='' OR (s.ended_at,s.id)<($4,$3)) ORDER BY s.ended_at DESC,s.id DESC LIMIT $5`, fid, owner, cursor.ID, cursor.Time, limit+1)
	if err != nil {
		return nil, err
	}
	candidates, err := scanSharedExperienceRows(rows)
	if err != nil {
		return nil, err
	}
	items := []any{}
	next := ""
	for index := range candidates {
		if index == limit {
			last := candidates[index-1]
			next = encodeOwnerReadCursor(ownerReadCursor{Scope: scope, ID: last.ID, Time: last.EndedAt})
			break
		}
		ok, err := loadSharedExperienceSource(ctx, a.DB.Pool(), fid, &candidates[index])
		if err != nil {
			return nil, err
		}
		if ok {
			items = append(items, sharedExperienceItem(fid, candidates[index]))
		}
	}
	return map[string]any{"items": items, "next_cursor": next, "physical_presence_source": "requires_explicit_confirmed_joint_participation"}, nil
}

// OwnerSharedExperience returns one experience with the original messages it
// summarizes.
func (a *App) OwnerSharedExperience(ctx context.Context, owner, fid, id string, q url.Values) (map[string]any, error) {
	if len(q) > 0 {
		return nil, invalid("shared experience detail does not accept filters")
	}
	if _, err := a.DB.GetFluctlight(ctx, fid, owner); err != nil {
		return nil, err
	}
	rows, err := a.DB.Pool().Query(ctx, sharedExperienceSelectSQL+` AND s.id=$3`, fid, owner, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	candidates, err := scanSharedExperienceRows(rows)
	if err != nil {
		return nil, err
	}
	if len(candidates) != 1 {
		return nil, ErrNotFound
	}
	item := candidates[0]
	ok, err := loadSharedExperienceSource(ctx, a.DB.Pool(), fid, &item)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	result := sharedExperienceItem(fid, item)
	messages := make([]any, 0, len(item.Messages))
	for _, message := range item.Messages {
		if message.Kind != "user" && message.Kind != "assistant" {
			continue
		}
		speaker := "other"
		switch message.AuthorActorID {
		case owner:
			speaker = "owner"
		case fid:
			speaker = "character"
		}
		messages = append(messages, map[string]any{
			"id": message.ID, "sequence": message.Sequence, "author_actor_id": message.AuthorActorID, "speaker": speaker,
			"message_kind": message.Kind, "text": message.Text, "created_at": message.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	result["messages"] = messages
	return result, nil
}

// sharedExperiencesForChat selects the latest finished experiences for the
// chat runtime context. Segments overlapping the raw recent messages of the
// current conversation are skipped; those messages are already in the prompt.
func (a *App) sharedExperiencesForChat(ctx context.Context, projection ContextProjection) ([]map[string]any, error) {
	if a == nil || a.DB == nil || projection.FluctlightID == "" || projection.OwnerActorID == "" {
		return nil, nil
	}
	recentFrom := 0
	for _, message := range projection.RecentMessages {
		if sequence := intValue(message["sequence"]); sequence > 0 && (recentFrom == 0 || sequence < recentFrom) {
			recentFrom = sequence
		}
	}
	rows, err := a.DB.Pool().Query(ctx, sharedExperienceSelectSQL+` AND NOT (s.conversation_id=$3 AND $4>0 AND s.to_sequence>=$4) ORDER BY s.ended_at DESC,s.id DESC LIMIT $5`,
		projection.FluctlightID, projection.OwnerActorID, projection.ConversationID, recentFrom, sharedExperienceChatLimit*2)
	if err != nil {
		return nil, err
	}
	candidates, err := scanSharedExperienceRows(rows)
	if err != nil {
		return nil, err
	}
	selected := make([]map[string]any, 0, sharedExperienceChatLimit)
	used := 0
	for index := range candidates {
		if len(selected) == sharedExperienceChatLimit {
			break
		}
		item := candidates[index]
		cost := len([]rune(item.Summary)) + len([]rune(item.EndingState))
		if used+cost > sharedExperienceChatBudget {
			continue
		}
		ok, err := loadSharedExperienceSource(ctx, a.DB.Pool(), projection.FluctlightID, &item)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		used += cost
		entry := map[string]any{"when": sharedExperienceWhen(item), "summary": item.Summary}
		if item.EndingState != "" {
			entry["ending_state"] = item.EndingState
		}
		if threads := conversationSegmentTexts(item.OpenThreads); len(threads) > 0 {
			entry["open_threads"] = stringSliceAny(threads)
		}
		selected = append(selected, entry)
	}
	// Oldest first reads as a timeline.
	for left, right := 0, len(selected)-1; left < right; left, right = left+1, right-1 {
		selected[left], selected[right] = selected[right], selected[left]
	}
	return selected, nil
}

func sharedExperienceWhen(item sharedExperienceSegment) string {
	location, err := time.LoadLocation(item.Timezone)
	if err != nil || item.Timezone == "" {
		location = time.UTC
	}
	start, end := item.StartedAt.In(location), item.EndedAt.In(location)
	if start.Format("2006-01-02") == end.Format("2006-01-02") {
		return start.Format("2006-01-02 15:04") + "–" + end.Format("15:04")
	}
	return start.Format("2006-01-02 15:04") + "–" + end.Format("2006-01-02 15:04")
}
