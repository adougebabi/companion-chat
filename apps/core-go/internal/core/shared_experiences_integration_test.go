package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func insertSharedExperienceSegment(t *testing.T, ctx context.Context, repository *PostgresRepository, fluctlightID, conversationID, id string, from, to int, summary, digest string) {
	t.Helper()
	messages, err := readConversationSummaryMessages(ctx, repository.Pool(), conversationID, from, to, to-from+1)
	if err != nil {
		t.Fatal(err)
	}
	if digest == "" {
		digest = conversationSummarySourceDigest(messages)
	}
	started, ended := messages[0].CreatedAt, messages[len(messages)-1].CreatedAt
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_summaries(id,owner_fluctlight_id,conversation_id,from_sequence,to_sequence,source_message_refs,source_digest,summary,status,revision,provider_endpoint_id,model_id,provider_request_id,prompt_version,schema_version,policy_version,request_digest,idempotency_key,started_at,ended_at,timezone,local_date,ending_state,open_threads,core_events)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,'active',1,'shared-provider','shared-model',$1,$9,$10,$11,$1,$1,$12,$13,'Asia/Shanghai',($13 AT TIME ZONE 'Asia/Shanghai')::date,$14,$15,$16)`,
		id, fluctlightID, conversationID, from, to, jsonBytes(conversationSummarySourceRefs(messages)), digest, summary,
		conversationSegmentPromptVersion, conversationSegmentSchemaVersion, conversationSummaryPolicyVersion, started, ended,
		"结尾："+summary, jsonBytes([]any{"待续：" + summary}), jsonBytes([]any{"事件：" + summary})); err != nil {
		t.Fatal(err)
	}
}

func seedSharedExperiences(t *testing.T) (context.Context, *PostgresRepository, *App, string, string, string) {
	t.Helper()
	ctx, repository, ownerID, fluctlightID, conversationID := seedConversationSummaryAuthority(t)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id) VALUES($1,$2),($1,$3) ON CONFLICT DO NOTHING`, conversationID, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	seedConversationSummaryMessages(t, ctx, repository, ownerID, fluctlightID, conversationID, 1, 12)
	base := time.Date(2026, 11, 20, 2, 0, 0, 0, time.UTC)
	for sequence := 1; sequence <= 12; sequence++ {
		if _, err := repository.Pool().Exec(ctx, `UPDATE public.conversation_messages SET created_at=$2 WHERE id=$1`, "summary-message-"+numberString(sequence, 0), base.Add(time.Duration(sequence)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES('shared-provider','openai_compatible','http://shared.invalid','shared-secret','ready',now())`); err != nil {
		t.Fatal(err)
	}
	insertSharedExperienceSegment(t, ctx, repository, fluctlightID, conversationID, "segment-a", 1, 4, "一起计划了周末。", "")
	// Consolidated by the retired daily Memory; still a shared experience.
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.conversation_summaries SET status='consolidated' WHERE id='segment-a'`); err != nil {
		t.Fatal(err)
	}
	insertSharedExperienceSegment(t, ctx, repository, fluctlightID, conversationID, "segment-b", 5, 8, "聊了工作上的烦心事。", "")
	// Its messages no longer match the summarized window: not an experience.
	insertSharedExperienceSegment(t, ctx, repository, fluctlightID, conversationID, "segment-drifted", 9, 12, "已经失效的总结。", "stale-digest")
	return ctx, repository, &App{DB: repository}, ownerID, fluctlightID, conversationID
}

func TestPostgresSharedExperiencesListSegmentsWithSourceWindow(t *testing.T) {
	ctx, _, app, ownerID, fluctlightID, conversationID := seedSharedExperiences(t)
	first, err := app.OwnerSharedExperiences(ctx, ownerID, fluctlightID, url.Values{"limit": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	items := first["items"].([]any)
	// The drifted segment ends last; it is skipped without hiding segment-b.
	if len(items) != 0 && mapValue(items[0])["id"] != "segment-b" {
		t.Fatalf("first page=%#v", items)
	}
	var seen []string
	page := first
	for range 5 {
		for _, raw := range page["items"].([]any) {
			item := mapValue(raw)
			if item["kind"] != "conversation_segment" || item["conversation_id"] != conversationID || item["copresent"] != false || intValue(item["message_count"]) != 4 {
				t.Fatalf("item=%#v", item)
			}
			seen = append(seen, stringValue(item["id"]))
		}
		next := stringValue(page["next_cursor"])
		if next == "" {
			break
		}
		if page, err = app.OwnerSharedExperiences(ctx, ownerID, fluctlightID, url.Values{"limit": {"1"}, "cursor": {next}}); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(seen) != "[segment-b segment-a]" {
		t.Fatalf("paged experiences=%v", seen)
	}
	all, err := app.OwnerSharedExperiences(ctx, ownerID, fluctlightID, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	b := mapValue(all["items"].([]any)[0])
	if b["summary"] != "聊了工作上的烦心事。" || b["first_message_id"] != "summary-message-5" || b["last_message_id"] != "summary-message-8" || fmt.Sprint(b["open_threads"]) != "[待续：聊了工作上的烦心事。]" {
		t.Fatalf("segment-b=%#v", b)
	}
	if _, err := app.OwnerSharedExperiences(ctx, "someone-else", fluctlightID, url.Values{}); err == nil {
		t.Fatal("another actor read the Owner's shared experiences")
	}
}

func TestPostgresSharedExperienceDetailReturnsOriginalMessages(t *testing.T) {
	ctx, _, app, ownerID, fluctlightID, _ := seedSharedExperiences(t)
	detail, err := app.OwnerSharedExperience(ctx, ownerID, fluctlightID, "segment-a", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	messages := detail["messages"].([]any)
	if len(messages) != 4 {
		t.Fatalf("messages=%#v", messages)
	}
	if first := mapValue(messages[0]); first["speaker"] != "owner" || first["id"] != "summary-message-1" {
		t.Fatalf("first=%#v", first)
	}
	if second := mapValue(messages[1]); second["speaker"] != "character" || second["id"] != "summary-message-2" {
		t.Fatalf("second=%#v", second)
	}
	for _, id := range []string{"segment-drifted", "missing"} {
		if _, err := app.OwnerSharedExperience(ctx, ownerID, fluctlightID, id, url.Values{}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s err=%v", id, err)
		}
	}
	if _, err := app.OwnerSharedExperience(ctx, ownerID, fluctlightID, "segment-a", url.Values{"x": {"1"}}); err == nil {
		t.Fatal("detail accepted a filter")
	}
}

func TestPostgresSharedExperiencesForChatSkipRecentWindow(t *testing.T) {
	ctx, _, app, ownerID, fluctlightID, conversationID := seedSharedExperiences(t)
	projection := ContextProjection{FluctlightID: fluctlightID, OwnerActorID: ownerID, ConversationID: conversationID}
	all, err := app.sharedExperiencesForChat(ctx, projection)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0]["summary"] != "一起计划了周末。" || all[1]["summary"] != "聊了工作上的烦心事。" {
		t.Fatalf("chat experiences (oldest first)=%#v", all)
	}
	if all[0]["when"] != "2026-11-20 11:00–14:00" || all[0]["ending_state"] != "结尾：一起计划了周末。" {
		t.Fatalf("chat experience fields=%#v", all[0])
	}
	// Messages 7-8 are already in the prompt verbatim; segment-b overlaps them.
	projection.RecentMessages = []map[string]any{{"sequence": 7}, {"sequence": 8}}
	recent, err := app.sharedExperiencesForChat(ctx, projection)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0]["summary"] != "一起计划了周末。" {
		t.Fatalf("overlap not skipped: %#v", recent)
	}
	rendered := renderChatRuntimeMarkdown(map[string]any{"shared_experiences": anySlice(all), "conversation_summaries": []any{map[string]any{"summary": "整体概要"}}})
	for _, want := range []string{"# 共同经历", "时间：2026-11-20 11:00–14:00", "聊到最后：结尾：一起计划了周末。", "# 这个对话的概要"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered context missing %q:\n%s", want, rendered)
		}
	}
}

func anySlice(values []map[string]any) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = value
	}
	return result
}
