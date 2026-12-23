package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"github.com/jackc/pgx/v5"
)

// followThroughSystemOne answers by the intention text in the state.
type followThroughSystemOne struct {
	mu       sync.Mutex
	byAction map[string]string // action substring -> done/now/later/none ("" = unclear)
	when     string
	requests int
	states   []string
}

func (s *followThroughSystemOne) handler(w http.ResponseWriter, r *http.Request) {
	var request decision.Request
	_ = json.NewDecoder(r.Body).Decode(&request)
	s.mu.Lock()
	s.requests++
	s.states = append(s.states, request.State)
	s.mu.Unlock()
	answers := map[string]any{}
	for id, question := range request.Questions {
		choice := ""
		for key := range question.Criteria {
			if choice == "" || key < choice {
				choice = key
			}
		}
		even := false
		if strings.Contains(question.Instructions, "What happens with it?") {
			even = true
			for action, answer := range s.byAction {
				if strings.Contains(request.State, action) && answer != "" {
					even = false
				}
			}
			for action, answer := range s.byAction {
				if strings.Contains(request.State, action) && answer != "" {
					choice = answer
				}
			}
		} else if strings.Contains(question.Instructions, "If she does it later, when?") && s.when != "" {
			choice = s.when
		}
		p := map[string]float64{}
		rest := 0.1 / float64(len(question.Criteria)-1)
		for key := range question.Criteria {
			p[key] = rest
		}
		p[choice] = 0.9
		if even {
			for key := range question.Criteria {
				p[key] = 1 / float64(len(question.Criteria))
			}
		}
		answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": p[choice], "probabilities": p}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
}

// followThroughPlanner places every intention Core passes as the first hour
// from completed_before, then the rest of the day.
type followThroughPlanner struct {
	inputs *[]SchedulePlanInput
	place  bool
}

func (p followThroughPlanner) Plan(ctx context.Context, input SchedulePlanInput) (map[string]any, error) {
	if len(input.FollowThrough) == 0 {
		input.FollowThrough = followThroughPlacementFromContext(ctx)
	}
	*p.inputs = append(*p.inputs, input)
	location, _ := time.LoadLocation(stringValue(input.Schedule["timezone"]))
	start, err := time.Parse(time.RFC3339, stringValue(input.Schedule["completed_before"]))
	if err != nil {
		start = time.Now().UTC().Truncate(time.Minute)
	}
	local := start.In(location)
	dayEnd := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location).AddDate(0, 0, 1)
	items := []any{}
	cursor := start
	if p.place {
		for _, entry := range input.FollowThrough {
			end := cursor.Add(time.Hour)
			items = append(items, map[string]any{"start_at": cursor.In(location).Format(time.RFC3339), "end_at": end.In(location).Format(time.RFC3339), "activity": stringValue(entry["action"]), "scene": "家", "item_type": "planned", "status": "planned", "priority": 0.5, "flexibility": 0.5, "interruption_cost": 0.5, "follow_through_ref": entry["follow_through_ref"]})
			cursor = end
		}
	}
	items = append(items, map[string]any{"start_at": cursor.In(location).Format(time.RFC3339), "end_at": dayEnd.Format(time.RFC3339), "activity": "阅读", "scene": "书房", "item_type": "planned", "status": "planned", "priority": 0.5, "flexibility": 0.5, "interruption_cost": 0.5})
	planned := map[string]any{"items": items, "reschedule_policy": map[string]any{}}
	adoptCompletedScheduleHistory(input, planned)
	return planned, nil
}

func seedFollowThroughIntention(t *testing.T, ctx context.Context, repository *PostgresRepository, fluctlightID, id, action string) {
	t.Helper()
	at := time.Now().UTC()
	evidence := []string{"foundation:" + fluctlightID}
	intention := IntentionAuthority{
		EntityID: id, SchemaVersion: intentionAuthoritySchemaVersion, Ref: "intention:ctx_" + stableDigest(id), FluctlightID: fluctlightID,
		ActionIntent: action, ExpectedOutcome: action, Trigger: TypedIntentionTrigger{Type: IntentionTriggerSemantic},
		Expiration: at.Add(24 * time.Hour), Confidence: 0.8, Status: IntentionCandidate, Revision: 1, EvidenceRefs: evidence,
	}
	created, record, err := CreateIntentionAuthority(intention, evidence, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := withTransaction(ctx, repository.Pool(), func(tx pgx.Tx) error {
		_, err := persistIntentionAuthorityTx(ctx, tx, nil, created, record, "intention:test:"+id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func intentionStatusForTest(t *testing.T, ctx context.Context, repository *PostgresRepository, id string) (string, string) {
	t.Helper()
	var status, followStatus string
	if err := repository.Pool().QueryRow(ctx, `SELECT i.status,COALESCE(t.status,'') FROM public.fluctlight_intentions i LEFT JOIN public.intention_follow_through t ON t.intention_id=i.id WHERE i.id=$1`, id).Scan(&status, &followStatus); err != nil {
		t.Fatal(err)
	}
	return status, followStatus
}

func TestIntentionFollowThroughDecidesPlacesAndCompletes(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID := "follow-owner", "follow-fluctlight"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	app := &App{DB: repository}
	life := currentLifeForTest(t, ctx, app, fluctlightID, time.Now().UTC())
	if _, err := app.AcceptSchedule(ctx, ownerID, fluctlightID, fullDaySchedulePayloadForTest(time.Now().UTC(), "follow-base", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	seedFollowThroughIntention(t, ctx, repository, fluctlightID, "intent-dress", "试穿长裙给对方看")
	seedFollowThroughIntention(t, ctx, repository, fluctlightID, "intent-draw", "画完第二张线稿")
	seedFollowThroughIntention(t, ctx, repository, fluctlightID, "intent-chat", "主动询问对方喜欢什么穿衣风格")
	seedFollowThroughIntention(t, ctx, repository, fluctlightID, "intent-unclear", "也许做点什么")

	fake := &followThroughSystemOne{byAction: map[string]string{"试穿长裙": "done", "画完第二张线稿": "now", "主动询问": "none"}, when: "later_today"}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer server.Close()
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	ids := 0
	app.SystemOne = &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}

	if decided, err := app.decideNewIntentions(ctx, 10); err != nil || decided != 3 {
		rows, _ := repository.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE fluctlight_id=$1 ORDER BY created_at`, fluctlightID)
		for rows != nil && rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Log(kind, payload)
		}
		t.Log(fake.states)
		t.Fatalf("decided=%d err=%v requests=%d", decided, err, fake.requests)
	}
	// Goal-less intentions stay candidates by rule and end by expiring now.
	for id, want := range map[string][2]string{
		"intent-dress":   {"candidate", "completed"},
		"intent-chat":    {"candidate", "cancelled"},
		"intent-draw":    {"candidate", "placing"},
		"intent-unclear": {"candidate", "unread"},
	} {
		if status, follow := intentionStatusForTest(t, ctx, repository, id); status != want[0] || follow != want[1] {
			t.Fatalf("%s status=%s follow=%s want %v", id, status, follow, want)
		}
	}
	// An unread intention is not asked again before its retry time.
	before := fake.requests
	if decided, err := app.decideNewIntentions(ctx, 10); err != nil || decided != 0 || fake.requests != before {
		t.Fatalf("unread intention asked again at once: decided=%d err=%v requests=%d->%d", decided, err, before, fake.requests)
	}

	// Placement: schedule.replan with the intention passed to the planner.
	inputs := []SchedulePlanInput{}
	app.SchedulePlanner = followThroughPlanner{inputs: &inputs, place: true}
	app.Schedule = NewScheduleService(repository.Pool(), app.SchedulePlanner, app)
	app.ContextResolver = NewAppContextResolver(app)
	app.Capabilities = app.capabilityRegistry()
	runtime, err := NewCapabilityRuntime(app.Capabilities, app.ContextResolver)
	if err != nil {
		t.Fatal(err)
	}
	app.Runtime = runtime
	if placed, err := app.placeFollowThroughIntentions(ctx, 10); err != nil || placed != 1 {
		t.Fatalf("placed=%d err=%v", placed, err)
	}
	if len(inputs) != 1 || len(inputs[0].FollowThrough) != 1 || inputs[0].FollowThrough[0]["follow_through_ref"] != "intent-draw" || inputs[0].FollowThrough[0]["when"] != "now" {
		t.Fatalf("planner input = %#v", inputs)
	}
	if _, follow := intentionStatusForTest(t, ctx, repository, "intent-draw"); follow != "scheduled" {
		var lastError string
		_ = repository.Pool().QueryRow(ctx, `SELECT COALESCE(last_error,'') FROM public.intention_follow_through WHERE intention_id='intent-draw'`).Scan(&lastError)
		rows, _ := repository.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'tool.%' OR event_type LIKE 'capability.%' ORDER BY created_at`)
		for rows != nil && rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Log(kind, payload)
		}
		t.Fatalf("follow-through after placement = %s last_error=%s", follow, lastError)
	}
	var itemEnd time.Time
	if err := repository.Pool().QueryRow(ctx, `SELECT item.end_at FROM public.life_schedule_items item JOIN public.life_schedules s ON s.id=item.schedule_id AND s.status='accepted' WHERE item.follow_through_intention_id='intent-draw'`).Scan(&itemEnd); err != nil {
		t.Fatalf("placed item not linked: %v", err)
	}
	// The planner sees the link on the next replan so it can keep it.
	readTx, err := repository.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := app.Schedule.CurrentAcceptedScheduleTx(ctx, readTx, fluctlightID)
	_ = readTx.Rollback(ctx)
	if err != nil {
		t.Fatal(err)
	} else {
		found := false
		for _, raw := range arrayValue(schedule["items"]) {
			found = found || mapValue(raw)["follow_through_ref"] == "intent-draw"
		}
		if !found {
			t.Fatalf("schedule read lost follow_through_ref: %#v", schedule["items"])
		}
	}

	// Not finished yet: nothing completes.
	if completed, err := app.completeFollowThroughIntentions(ctx, 10); err != nil || completed != 0 {
		t.Fatalf("completed early=%d err=%v", completed, err)
	}
	// Once the item has passed, the intention completes.
	app.Clock = fixedClock(itemEnd.Add(time.Minute))
	if completed, err := app.completeFollowThroughIntentions(ctx, 10); err != nil || completed != 1 {
		t.Fatalf("completed=%d err=%v", completed, err)
	}
	if status, follow := intentionStatusForTest(t, ctx, repository, "intent-draw"); status != "candidate" || follow != "completed" {
		t.Fatalf("intent-draw status=%s follow=%s", status, follow)
	}
}

func TestIntentionFollowThroughKeepsIntentionsWithoutSystemOne(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID := "follow-off-owner", "follow-off-fluctlight"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	seedFollowThroughIntention(t, ctx, repository, fluctlightID, "intent-off", "画完第二张线稿")
	app := &App{DB: repository}
	config := decision.DefaultConfig()
	config.Enabled = false
	app.SystemOne = &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}}
	if decided, err := app.decideNewIntentions(ctx, 10); err != nil || decided != 0 {
		t.Fatalf("decided=%d err=%v", decided, err)
	}
	if status, follow := intentionStatusForTest(t, ctx, repository, "intent-off"); status != "candidate" || follow != "unread" {
		t.Fatalf("status=%s follow=%s", status, follow)
	}
}

func TestFollowThroughPlannerSchemaAndInstruction(t *testing.T) {
	input := SchedulePlanInput{
		Schedule:      map[string]any{"revision": 2, "items": []any{map[string]any{"id": "old", "follow_through_ref": "intent-old"}}},
		FollowThrough: []map[string]any{{"follow_through_ref": "intent-new", "action": "画线稿", "when": "now"}},
	}
	schema := schedulePlannerOutputSchemaForInput(input)
	refs := arrayValue(mapValue(mapValue(mapValue(mapValue(mapValue(schema["properties"])["items"])["items"])["properties"])["follow_through_ref"])["enum"])
	if jsonString(refs) != `["","intent-new","intent-old"]` {
		t.Fatalf("follow_through_ref enum = %s", jsonString(refs))
	}
	instruction := scheduleReplanPlannerInstruction(input)
	if !strings.Contains(instruction, "follow_through lists") || !strings.Contains(instruction, "keep that exact follow_through_ref") {
		t.Fatalf("instruction = %s", instruction)
	}
	if model := scheduleReplanModelInput(input); len(arrayValue(model["follow_through"])) != 1 {
		t.Fatalf("model input = %#v", model)
	}
	if placeAfter := followThroughPlaceAfter("later", "tomorrow", time.Unix(0, 0)); placeAfter.Sub(time.Unix(0, 0)) != 20*time.Hour {
		t.Fatalf("tomorrow placement at %v", placeAfter)
	}
}
