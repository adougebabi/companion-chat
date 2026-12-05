package core

import (
	"strings"
	"testing"
	"time"
)

func chatWorldPrompt(world map[string]any) string {
	return renderChatRuntimeMarkdown(map[string]any{"current_state": map[string]any{"data": map[string]any{"life_context": map[string]any{"activity": "买东西", "world_environment": world}}}})
}

func TestChatWorldEnvironmentIsReadableText(t *testing.T) {
	world := map[string]any{
		"name": "日常世界", "background": "一座海边小城", "source": "owner_world_setting", "revision": 3,
		"current_place": map[string]any{"id": "place-1", "name": "杂货店", "description": "街角的小店", "atmosphere": "安静", "source": "event", "authority_status": "confirmed"},
		"nearby_public_npcs": []any{
			map[string]any{"actor_id": "actor-npc-1", "name": "周予安", "public_role": "店主", "npc_activity": "在整理货架", "known": false, "presence_id": "presence-1", "presence_source": "routine", "knowledge": "public_presence_only"},
			map[string]any{"actor_id": "actor-npc-2", "name": "林小满", "public_role": "店员", "known": true, "relationship_label": "熟人", "relationship_summary": "常一起聊天"},
		},
		"npc_opportunities":    []any{map[string]any{"opportunity_id": "opp-1", "revision": 2, "npc_actor_id": "actor-npc-1", "npc_name": "周予安", "expires_at": "2026-10-19T08:00:00Z", "status": "opportunity_not_interaction"}},
		"known_npcs":           []any{map[string]any{"name": "林小满", "actor_id": "actor-npc-2", "relationship_summary": "常一起聊天", "source": "recorded_relationship"}},
		"active_world_effects": []any{map[string]any{"run_id": "run-1", "description": "天空落下短暂的小雨。", "effects": []any{map[string]any{"kind": "weather", "scope": "world", "value": "小雨"}}}},
	}
	text := chatWorldPrompt(world)
	for _, want := range []string{"所在世界：日常世界——一座海边小城", "你现在所在的地方：杂货店——街角的小店；氛围：安静", "周予安（店主），此刻：在整理货架，你还不认识", "林小满（店员），你认识，是你的熟人：常一起聊天", "opportunity_id=opp-1，revision=2", "世界里正在发生：天空落下短暂的小雨。"} {
		if !strings.Contains(text, want) {
			t.Fatalf("readable world missing %q:\n%s", want, text)
		}
	}
	for _, leaked := range []string{"{\"", "actor-npc-1", "presence-1", "public_presence_only", "owner_world_setting", "run-1"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("world environment still carries raw data %q:\n%s", leaked, text)
		}
	}
}

// Against PostgreSQL: the character only has a schedule saying it will be at
// the grocer, so the grocer's resident is not in its context. Once it has
// actually arrived, the resident appears by name, not known; after a recorded
// relationship, as known.
func TestChatContextShowsLocalNPCOnlyAfterArrival(t *testing.T) {
	f := seedWardrobeToolFixture(t)
	now := time.Date(2026, 10, 19, 6, 0, 0, 0, time.UTC) // 14:00 Asia/Shanghai
	f.app.Clock = func() time.Time { return now }
	pool := f.repository.Pool()
	if _, err := f.app.DispatchWorldSurface(f.ctx, "PUT", "/internal/fluctlights/"+f.fluctlightID+"/world", nil, f.ownerID, map[string]any{"name": "日常世界", "creation_preset": "daily", "expected_revision": 0, "reason": "npc context test", "idempotency_key": "npc-context"}); err != nil {
		t.Fatal(err)
	}
	var world, grocer, npcActor string
	if err := pool.QueryRow(f.ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id=$1`, f.fluctlightID).Scan(&world); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(f.ctx, `SELECT (SELECT id FROM public.world_places WHERE world_id=$1 AND framework_key='["shops","grocer"]'),(SELECT actor_id FROM public.world_npcs WHERE world_id=$1 AND name='周予安')`, world).Scan(&grocer, &npcActor); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`DELETE FROM public.life_schedule_items WHERE schedule_id IN (SELECT id FROM public.life_schedules WHERE fluctlight_id=$1)`, `DELETE FROM public.life_schedules WHERE fluctlight_id=$1`} {
		if _, err := pool.Exec(f.ctx, statement, f.fluctlightID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO public.life_schedules(id,fluctlight_id,local_date,timezone,status,generated_from,evidence_refs,revision,reschedule_policy,idempotency_key,request_digest,result) VALUES('npc-ctx-schedule',$1,'2026-10-19','Asia/Shanghai','accepted','test','["fact"]',1,'{}','npc-ctx-schedule',$2,'{"id":"npc-ctx-schedule","status":"accepted","revision":1,"expected_context_revision":"life_ctx_before","resulting_context_revision":"life_ctx_after","replayed":false}')`, f.fluctlightID, stableDigest("npc-ctx-schedule")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO public.life_schedule_items(id,schedule_id,start_at,end_at,activity,scene,location,item_type,status,priority,flexibility,interruption_cost,place_id) VALUES('npc-ctx-item','npc-ctx-schedule',$1,$2,'去杂货店买东西','杂货店','杂货店','planned','planned','0.5','0.5','0.5',$3)`, now.Add(-time.Hour), now.Add(2*time.Hour), grocer); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.RepairWorldNPCPresence(f.ctx, 20); err != nil {
		t.Fatal(err)
	}
	var present int
	if err := pool.QueryRow(f.ctx, `SELECT count(*) FROM public.world_npc_presence_runs WHERE world_id=$1 AND place_id=$2 AND actor_id=$3 AND status='active' AND start_at<=$4 AND end_at>$4`, world, grocer, npcActor, now).Scan(&present); err != nil || present != 1 {
		t.Fatalf("resident not at the grocer: %d %v", present, err)
	}

	environment, err := f.app.worldEnvironmentContext(f.ctx, f.fluctlightID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := environment["nearby_public_npcs"]; exists {
		t.Fatalf("a schedule estimate alone must not bring local NPCs: %v", environment["nearby_public_npcs"])
	}
	if text := chatWorldPrompt(environment); strings.Contains(text, "周予安") {
		t.Fatalf("local NPC shown before arrival:\n%s", text)
	}

	if count, err := f.app.EnsureScheduledArrivals(f.ctx, 50); err != nil || count != 1 {
		t.Fatalf("arrival = %d err=%v", count, err)
	}
	environment, err = f.app.worldEnvironmentContext(f.ctx, f.fluctlightID, "")
	if err != nil {
		t.Fatal(err)
	}
	text := chatWorldPrompt(environment)
	if !strings.Contains(text, "周予安") || !strings.Contains(text, "你还不认识") || strings.Contains(text, npcActor) || strings.Contains(text, "{\"") {
		t.Fatalf("arrived context does not name the local NPC readably:\n%s", text)
	}

	if _, err := pool.Exec(f.ctx, `INSERT INTO public.relationships(id,owner_fluctlight_id,target_actor_id,role,metrics,summary,revision) VALUES('npc-ctx-rel',$1,$2,'{"label":"熟人"}','{}','常在店里聊几句',1)`, f.fluctlightID, npcActor); err != nil {
		t.Fatal(err)
	}
	environment, err = f.app.worldEnvironmentContext(f.ctx, f.fluctlightID, "")
	if err != nil {
		t.Fatal(err)
	}
	if text := chatWorldPrompt(environment); !strings.Contains(text, "你认识，是你的熟人：常在店里聊几句") {
		t.Fatalf("known local NPC not shown with the relationship:\n%s", text)
	}
}
