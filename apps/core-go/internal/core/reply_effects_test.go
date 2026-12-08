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

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// T-351/T-384: the 4-bit local model wrote "拍了张全身照" as an action and never
// called the image tool. The reply is now read and the picture is sent.
const replyEffectsPhotoFixture = `{"parts":[{"type":"speech","text":"那……那我就真的去试一下了。"},{"type":"action","text":"走到落地窗边，侧过身，从侧面拍了张全身照发过去。"},{"type":"thought","text":"这样拍会显得太生疏吗？"}],"decision":{"response_intent":"reply"}}`

const replyEffectsOutfitFixture = `{"parts":[{"type":"action","text":"换上那条白色连衣裙和凉鞋，转了个圈。"},{"type":"speech","text":"换好啦，好看吗？"}]}`

type replyEffectsServer struct {
	mu      sync.Mutex
	answers map[string]string // question id prefix → choice
	// probabilities, by instruction prefix, replaces the 0.9 answer with a
	// spread like the real small model's; choice is its argmax.
	probabilities map[string]map[string]float64
	requests      []decision.Request
	questions     []string
}

func (s *replyEffectsServer) handler(w http.ResponseWriter, r *http.Request) {
	var request decision.Request
	_ = json.NewDecoder(r.Body).Decode(&request)
	s.mu.Lock()
	s.requests = append(s.requests, request)
	s.mu.Unlock()
	answers := map[string]any{}
	for id, question := range request.Questions {
		s.mu.Lock()
		s.questions = append(s.questions, id)
		s.mu.Unlock()
		choice := "unclear"
		if _, ok := question.Criteria[turnReadingNone]; ok {
			choice = turnReadingNone
		} else if _, ok := question.Criteria["unclear"]; !ok {
			choice = replyEffectKeep
			if _, ok := question.Criteria[choice]; !ok {
				for key := range question.Criteria {
					choice = key
					break
				}
			}
		}
		for prefix, answer := range s.answers {
			if strings.Contains(question.Instructions, prefix) {
				choice = answer
			}
		}
		p := map[string]float64{}
		rest := 0.1 / float64(len(question.Criteria)-1)
		for key := range question.Criteria {
			p[key] = rest
		}
		p[choice] = 0.9
		for prefix, spread := range s.probabilities {
			if strings.Contains(question.Instructions, prefix) {
				p = spread
				best := -1.0
				for key, value := range spread {
					if value > best {
						choice, best = key, value
					}
				}
			}
		}
		answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": p[choice], "probabilities": p}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
}

func replyEffectsInvoker(t *testing.T, answers map[string]string, mutate func(*decision.Config)) (*appADKCapabilityInvoker, *replyEffectsServer) {
	t.Helper()
	fake := &replyEffectsServer{answers: answers}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(server.Close)
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	if mutate != nil {
		mutate(&config)
	}
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
	invoker := &appADKCapabilityInvoker{app: app, trace: &ADKCapabilityTrace{}, request: ADKCapabilityRequest{Surface: CapabilitySurfaceConversation, FluctlightID: "fl", SourceFactID: "fact", Projection: ContextProjection{FluctlightID: "fl", CurrentUserText: "穿上给我看看？拍一张"}}}
	return invoker, fake
}

func replyEffectsWardrobe(ctx context.Context) ([]map[string]any, []map[string]any, error) {
	return []map[string]any{
			{"id": "top-1", "slot": "top", "description": "灰色卫衣", "availability": "available"},
			{"id": "dress-1", "slot": "dress", "description": "白色连衣裙", "availability": "available"},
			{"id": "shoes-1", "slot": "shoes", "description": "运动鞋", "availability": "available"},
			{"id": "shoes-2", "slot": "shoes", "description": "白色凉鞋", "availability": "available"},
			{"id": "coat-1", "slot": "outer", "description": "风衣", "availability": "unavailable"},
		}, []map[string]any{
			{"id": "top-1", "slot": "top", "description": "灰色卫衣"},
			{"id": "shoes-1", "slot": "shoes", "description": "运动鞋"},
		}, nil
}

func TestReplyEffectsPlanSendsThePictureTheReplyClaims(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"takes a photo, sends a picture": "yes",
		"who is in the picture":          "me",
		"changes into, puts on":          "no",
	}, nil)
	plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), replyEffectsWardrobe)
	if !plan.Image || plan.ImageInFrame != "me" || plan.Outfit || len(plan.WearItemIDs) != 0 {
		t.Fatalf("plan = %#v", plan)
	}
	// One request carries all first-round questions (five claims, feeling and
	// relationship); the thought is not read.
	if len(fake.requests) != 1 || len(fake.requests[0].Questions) != 7 || strings.Contains(fake.requests[0].State, "生疏") {
		t.Fatalf("requests = %#v", fake.requests)
	}
	intent := replyEffectImageIntent(plan)
	if !strings.Contains(intent, "全身照") || !strings.Contains(intent, "拍一张") || strings.Contains(intent, "生疏") {
		t.Fatalf("intent = %q", intent)
	}
}

func TestReplyEffectsPlanWearsOnlyOwnedAvailableItemsTheReplyNames(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"takes a photo, sends a picture": "no",
		"changes into, puts on":          "yes",
		"For the dress slot":             "item_1",
		"For the shoes slot":             "item_1",
	}, nil)
	plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsOutfitFixture), replyEffectsWardrobe)
	if plan.Image || !plan.Outfit || strings.Join(plan.WearItemIDs, ",") != "dress-1,shoes-2" {
		t.Fatalf("plan = %#v", plan)
	}
	if len(fake.requests) != 2 {
		t.Fatalf("requests = %d", len(fake.requests))
	}
	// Worn and unavailable items are never offered; top has nothing else to
	// change into, so it is not asked.
	second := jsonString(fake.requests[1])
	for _, absent := range []string{"风衣", "For the top slot", "For the outer slot"} {
		if strings.Contains(second, absent) {
			t.Fatalf("second request offers %q: %s", absent, second)
		}
	}
	if !strings.Contains(second, "keeps wearing: 运动鞋") {
		t.Fatalf("keep option does not name the current wearing: %s", second)
	}
}

func TestReplyEffectsPlanRunsNothingWithoutAConfirmedClaim(t *testing.T) {
	// unclear everywhere
	invoker, fake := replyEffectsInvoker(t, nil, nil)
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), replyEffectsWardrobe); !plan.empty() || plan.Image || plan.Outfit {
		t.Fatalf("unclear answers produced effects: %#v", plan)
	}
	if len(fake.requests) != 1 {
		t.Fatalf("requests = %d", len(fake.requests))
	}
	// A change of clothes that names nothing owned wears nothing.
	invoker, _ = replyEffectsInvoker(t, map[string]string{"changes into, puts on": "yes"}, nil)
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsOutfitFixture), replyEffectsWardrobe); !plan.Outfit || len(plan.WearItemIDs) != 0 || !plan.empty() {
		t.Fatalf("plan = %#v", plan)
	}
	// Disabled points make no request.
	invoker, fake = replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes"}, func(c *decision.Config) {
		for _, point := range []string{replyMediaClaimPoint, replyOutfitClaimPoint, replyPromiseClaimPoint, replyPlanClaimPoint, replyAffectPoint, replyRelationshipPoint, replyGoalPoint} {
			c.Points[point] = false
		}
	})
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), replyEffectsWardrobe); !plan.empty() || len(fake.requests) != 0 {
		t.Fatalf("disabled: plan=%#v requests=%d", plan, len(fake.requests))
	}
	// The model already called the image tool: the picture is not asked again.
	invoker, fake = replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes"}, nil)
	invoker.trace.AppendInvocation(CapabilityInvocation{CallID: "img", CapabilityName: "media.image.generate"})
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), nil); plan.Image || strings.Contains(jsonString(fake.requests), "takes a photo") {
		t.Fatalf("after image call: plan=%#v requests=%v", plan, fake.requests)
	}
	// A reply with only an inner voice is not read.
	invoker, fake = replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes"}, nil)
	thought := []byte(`{"parts":[{"type":"thought","text":"要不要拍张照片给他？"}]}`)
	if plan := invoker.planReplyEffects(context.Background(), thought, replyEffectsWardrobe); !plan.empty() || len(fake.requests) != 0 {
		t.Fatalf("thought only: plan=%#v requests=%d", plan, len(fake.requests))
	}
}

// Core runs the tools through the same invoker path as the model's own calls,
// bound to the reply's model request, wearing first and the picture second.
func TestReplyEffectsRunThroughTheInvokerBoundToTheReplyRequest(t *testing.T) {
	registry, err := NewCapabilityRegistry(builtinCapabilities(&App{})...)
	if err != nil {
		t.Fatal(err)
	}
	identity := aiagent.ADKToolCallModelIdentity{ProviderRequestID: "req-1", ModelCallSequence: 2}
	invoker, _ := replyEffectsInvoker(t, map[string]string{
		"takes a photo, sends a picture": "yes",
		"who is in the picture":          "me",
		"changes into, puts on":          "yes",
		"For the dress slot":             "item_1",
	}, nil)
	invoker.scopeRegistry = registry
	invoker.request.OperationID = "turn-op"
	executeReplyEffectsForTest(invoker, "reply-call", identity, []byte(replyEffectsOutfitFixture), replyEffectsWardrobe)
	invocations, results := invoker.trace.Snapshot()
	if len(invocations) != 2 || invocations[0].CapabilityName != wardrobeWearCapabilityName || invocations[1].CapabilityName != "media.image.generate" {
		t.Fatalf("invocations = %#v", invocations)
	}
	if len(results) != 2 {
		t.Fatalf("every Core-run call needs a receipt in the trace: %#v", results)
	}
	if got := decodeObject(invocations[0].Arguments); stringValue(got["mode"]) != "partial" || jsonString(got["item_ids"]) != `["dress-1"]` {
		t.Fatalf("wear arguments = %s", invocations[0].Arguments)
	}
	if got := decodeObject(invocations[1].Arguments); stringValue(mapValue(got["capture"])["in_frame"]) != "me" || !strings.Contains(stringValue(got["intent"]), "白色连衣裙") {
		t.Fatalf("image arguments = %s", invocations[1].Arguments)
	}
	for _, invocation := range invocations {
		id, ok := invoker.trace.ModelIdentity(invocation.CallID)
		if !ok || id.ProviderRequestID != "req-1" || id.ModelCallSequence != 2 || id.ToolIndex < replyEffectToolIndexBase {
			t.Fatalf("identity for %s = %#v %v", invocation.CallID, id, ok)
		}
	}
	// Running again for the same reply does not repeat the effects.
	executeReplyEffectsForTest(invoker, "reply-call", identity, []byte(replyEffectsOutfitFixture), replyEffectsWardrobe)
	if again, _ := invoker.trace.Snapshot(); len(again) != 2 {
		t.Fatalf("effects repeated: %d", len(again))
	}
}

func executeReplyEffectsForTest(i *appADKCapabilityInvoker, callID string, identity aiagent.ADKToolCallModelIdentity, arguments []byte, wardrobe replyEffectWardrobe) {
	i.applyReplyEffectsWith(context.Background(), callID, identity, arguments, wardrobe)
}

func TestReplyOutfitClaimPointIsOnForSavedConfigurations(t *testing.T) {
	for _, point := range []string{replyMediaClaimPoint, replyOutfitClaimPoint} {
		config := decision.DefaultConfig()
		config.Enabled = true
		delete(config.Points, point)
		if err := config.Validate(); err != nil || !config.Allows(point) {
			t.Fatalf("%s: saved configuration without the point: validate=%v allows=%v", point, err, config.Allows(point))
		}
		config.Points[point] = false
		if config.Allows(point) {
			t.Fatalf("%s: Owner switch-off ignored", point)
		}
	}
}

func TestDirectChatProtocolNoLongerAsksForWardrobeOrImageCalls(t *testing.T) {
	for _, banned := range []string{"media.image.generate", "wardrobe.wear", "wardrobe.inspect"} {
		if strings.Contains(directChatProtocol, banned) {
			t.Fatalf("protocol still asks for %s", banned)
		}
	}
	if !strings.Contains(directChatProtocol, "action") || !strings.Contains(jsonString(replyPartsSchema()), `"action"`) {
		t.Fatal("the action part is not offered")
	}
}

// A full direct turn: the model only narrates the selfie in its reply; the
// turn ends with the reply published and a real picture request in the same
// settled turn (T-384).
func TestReplyEffectsDirectTurnSendsTheNarratedPicture(t *testing.T) {
	const speech = "等我一下哦。"
	calls := 0
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			calls++
			call := nativePersonaToolCall(fmt.Sprintf("effects-reply-%d", calls), conversationReplyCapabilityName, map[string]any{
				"parts": []any{
					map[string]any{"type": "speech", "text": speech},
					map[string]any{"type": "action", "text": "举起手机对着镜子拍了张自拍，发了过去。"},
				},
				"decision": map[string]any{"response_intent": "发自拍"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "reply-effects-photo", router)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_visual_identities(id,fluctlight_id,status,identity_snapshot) VALUES('reply-effects-identity',$1,'active','{"identity":{"name":"Fixture identity"}}')`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES('media.comfyui',$1) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, jsonString(map[string]any{
		"baseUrl": "http://comfy.invalid", "workflow": map[string]any{"prompt": "{{prompt}}"},
	})); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	systemOne, fake := replyEffectsInvoker(t, map[string]string{
		"takes a photo, sends a picture": "yes",
		"who is in the picture":          "me",
		"changes into, puts on":          "no",
	}, nil)
	app.SystemOne = systemOne.app.SystemOne
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "能发张自拍吗？", "idempotency_key": "reply-effects-photo-1", "attachment_refs": []any{},
	})
	if err != nil {
		t.Fatalf("turn failed: %v", err)
	}
	if !strings.Contains(stringValue(result.Assistant["text"]), speech) || calls != 1 {
		t.Fatalf("reply not published once: calls=%d assistant=%v", calls, result.Assistant)
	}
	var images int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.media_intents WHERE conversation_id=$1`, conversation).Scan(&images); err != nil || images != 1 {
		rows, _ := repo.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'reply.effects%' OR event_type LIKE 'adk.tool%' ORDER BY created_at`)
		for rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Logf("%s %s", kind, payload)
		}
		rows.Close()
		t.Fatalf("narrated selfie produced %d media intents (err=%v); System One questions=%v", images, err, fake.questions)
	}
}

// A full direct turn: the reply says the character puts on owned boots; the
// turn ends with the boots worn and the reply published (T-384).
func TestReplyEffectsDirectTurnWearsTheNarratedOutfit(t *testing.T) {
	t.Run("wear", func(t *testing.T) { testReplyEffectsDirectTurnWears(t, false) })
	t.Run("wear then picture", func(t *testing.T) { testReplyEffectsDirectTurnWears(t, true) })
}

func testReplyEffectsDirectTurnWears(t *testing.T, picture bool) {
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			call := nativePersonaToolCall("effects-wear-reply", conversationReplyCapabilityName, map[string]any{
				"parts": []any{
					map[string]any{"type": "action", "text": "坐下来换上了那双黑色短靴。"},
					map[string]any{"type": "speech", "text": "换好了，走吧。"},
				},
				"decision": map[string]any{"response_intent": "换鞋出门"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, fmt.Sprintf("reply-effects-wear-%v", picture), router)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_wardrobe_items(id,fluctlight_id,category,slot,description,ownership,availability,source_kind,source_ref,source_item_key) VALUES('reply-effects-boots',$1,'boots','shoes','黑色短靴','owned','available','initialization','fixture:reply-effects','reply-effects-boots')`, fid); err != nil {
		t.Fatal(err)
	}
	if picture {
		if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_visual_identities(id,fluctlight_id,status,identity_snapshot) VALUES('reply-effects-wear-identity',$1,'active','{"identity":{"name":"Fixture identity"}}')`, fid); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES('media.comfyui',$1) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, jsonString(map[string]any{"baseUrl": "http://comfy.invalid", "workflow": map[string]any{"prompt": "{{prompt}}"}})); err != nil {
			t.Fatal(err)
		}
	}
	claim := "no"
	if picture {
		claim = "yes"
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	systemOne, _ := replyEffectsInvoker(t, map[string]string{
		"who is in the picture":          "me",
		"takes a photo, sends a picture": claim,
		"changes into, puts on":          "yes",
		"For the shoes slot":             "item_1",
	}, nil)
	app.SystemOne = systemOne.app.SystemOne
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "穿那双靴子吧", "idempotency_key": "reply-effects-wear-1", "attachment_refs": []any{},
	})
	if err != nil || !strings.Contains(stringValue(result.Assistant["text"]), "换好了") {
		t.Fatalf("turn: err=%v assistant=%v", err, result.Assistant)
	}
	worn, err := readCurrentWornItems(ctx, repo.Pool(), fid)
	if err != nil {
		t.Fatal(err)
	}
	descriptions := []string{}
	for _, item := range worn {
		descriptions = append(descriptions, stringValue(item["description"]))
	}
	if !strings.Contains(strings.Join(descriptions, ","), "黑色短靴") {
		t.Fatalf("worn after the turn = %v", descriptions)
	}
	var images int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.media_intents WHERE conversation_id=$1`, conversation).Scan(&images); err != nil || (images == 1) != picture {
		t.Fatalf("picture=%v media intents=%d err=%v", picture, images, err)
	}
}

const replyEffectsPromiseFixture = `{"parts":[{"type":"speech","text":"好呀，下次我给你做饭，说定了。"}]}`

func TestReplyEffectsPlanAsksAboutPromisesAndPlansInTheSameRequest(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"make or accept a promise":                         "yes",
		"change what they are doing or their own schedule": "none",
		"takes a photo, sends a picture":                   "no",
		"changes into, puts on":                            "no",
	}, nil)
	plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPromiseFixture), replyEffectsWardrobe)
	if !plan.Promise || plan.Replan || plan.Image || plan.Outfit || plan.empty() {
		t.Fatalf("plan = %#v", plan)
	}
	if len(fake.requests) != 1 || len(fake.requests[0].Questions) != 7 {
		t.Fatalf("all first-round questions belong to one request: %#v", fake.requests)
	}
	// A turn in which the model already edited its schedule is not replanned.
	invoker, fake = replyEffectsInvoker(t, map[string]string{"change what they are doing or their own schedule": "later"}, nil)
	invoker.trace.AppendInvocation(CapabilityInvocation{CallID: "edit", CapabilityName: scheduleEditCapabilityName})
	plan = invoker.planReplyEffects(context.Background(), []byte(replyEffectsPromiseFixture), nil)
	if plan.Replan || strings.Contains(jsonString(fake.requests), "change what they are doing or their own schedule") {
		t.Fatalf("replan asked after a schedule edit: %#v", plan)
	}
}

func TestReplyEffectPromiseArgumentsKeepOnlyARealFutureTime(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	plan := replyEffectPlan{Speech: "好呀，说定了。"}
	timed := replyEffectPromiseArgumentsFrom(map[string]any{"title": "周六一起看电影", "has_time": true, "starts_at": "2026-12-05T14:00:00+08:00", "due_at": "2026-12-05T17:00:00+08:00", "activity": "看电影", "place": "影院"}, plan, now)
	if timed["starts_at"] != "2026-12-05T14:00:00+08:00" || timed["due_at"] != "2026-12-05T17:00:00+08:00" || timed["title"] != "周六一起看电影" || timed["place"] != "影院" || timed["reason"] != "好呀，说定了。" {
		t.Fatalf("timed = %#v", timed)
	}
	for name, extracted := range map[string]map[string]any{
		"no time":  {"title": "下次给你做饭", "has_time": false, "starts_at": nil, "due_at": nil, "activity": "", "place": ""},
		"past":     {"title": "x", "has_time": true, "starts_at": "2026-12-01T14:00:00+08:00", "due_at": "2026-12-01T15:00:00+08:00", "activity": "", "place": ""},
		"reversed": {"title": "x", "has_time": true, "starts_at": "2026-12-06T14:00:00+08:00", "due_at": "2026-12-06T13:00:00+08:00", "activity": "", "place": ""},
		"invalid":  {"title": "x", "has_time": true, "starts_at": "周六下午", "due_at": nil, "activity": "", "place": ""},
	} {
		args := replyEffectPromiseArgumentsFrom(extracted, plan, now)
		if _, has := args["starts_at"]; has {
			t.Fatalf("%s: an untrustworthy time was kept: %#v", name, args)
		}
		if _, has := args["due_at"]; has {
			t.Fatalf("%s: an untrustworthy time was kept: %#v", name, args)
		}
	}
}

func TestReplyEffectReplanIntentCarriesTheStatedChange(t *testing.T) {
	intent := replyEffectReplanIntent(replyEffectPlan{CurrentInput: "来湖边找我吧", Speech: "好，我现在就过去。", Action: "拿起外套出门。"})
	for _, want := range []string{"来湖边找我吧", "我现在就过去", "拿起外套出门", "提议新地点", "其余安排不变"} {
		if !strings.Contains(intent, want) {
			t.Fatalf("intent lacks %q: %s", want, intent)
		}
	}
}

// Full direct turns: the reply agrees to something; Core records a real
// promise (with or without a time) and never writes it as a memory (T-385).
func TestReplyEffectsDirectTurnRecordsThePromise(t *testing.T) {
	t.Run("no time", func(t *testing.T) { testReplyEffectsDirectTurnPromise(t, false, false, true) })
	t.Run("timed", func(t *testing.T) { testReplyEffectsDirectTurnPromise(t, true, false, true) })
	// T-396: a promise answer that leans yes without passing the guard is
	// recorded only when the extraction confirms the reply makes one.
	t.Run("tentative confirmed", func(t *testing.T) { testReplyEffectsDirectTurnPromise(t, false, true, true) })
	t.Run("tentative not confirmed", func(t *testing.T) { testReplyEffectsDirectTurnPromise(t, false, true, false) })
}

func testReplyEffectsDirectTurnPromise(t *testing.T, timed, tentative, confirmed bool) {
	var start, end string
	extracted := map[string]any{"is_promise": confirmed, "title": "下次给他做饭", "has_time": false, "starts_at": nil, "due_at": nil, "activity": "做饭", "place": ""}
	if timed {
		start, end = time.Now().Add(48*time.Hour).UTC().Format(time.RFC3339), time.Now().Add(50*time.Hour).UTC().Format(time.RFC3339)
		extracted = map[string]any{"is_promise": confirmed, "title": "后天一起看电影", "has_time": true, "starts_at": start, "due_at": end, "activity": "看电影", "place": ""}
	}
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		on(replyEffectPromiseSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: extracted}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			call := nativePersonaToolCall("effects-promise-reply", conversationReplyCapabilityName, map[string]any{
				"parts":    []any{map[string]any{"type": "speech", "text": "好呀，说定了。"}},
				"decision": map[string]any{"response_intent": "答应"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	key := fmt.Sprintf("reply-effects-promise-%v-%v-%v", timed, tentative, confirmed)
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, key, router)
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id,revision) VALUES($1,'default',0) ON CONFLICT(fluctlight_id) DO NOTHING`, fid); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	systemOne, fake := replyEffectsInvoker(t, map[string]string{"make or accept a promise": "yes"}, nil)
	if tentative {
		fake.probabilities = map[string]map[string]float64{"make or accept a promise": {"yes": 0.44, "no": 0.38, "unclear": 0.18}}
	}
	app.SystemOne = systemOne.app.SystemOne
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "那你下次给我做饭？", "idempotency_key": key, "attachment_refs": []any{},
	})
	if err != nil || !strings.Contains(stringValue(result.Assistant["text"]), "说定了") {
		t.Fatalf("turn: err=%v assistant=%v", err, result.Assistant)
	}
	if tentative && !confirmed {
		var promises, skipped int
		if err := repo.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM public.owner_promise_links WHERE fluctlight_id=$1),(SELECT count(*) FROM public.diagnostic_events WHERE event_type='reply.effects.skipped' AND payload->>'reason'='tentative_promise_not_confirmed')`, fid).Scan(&promises, &skipped); err != nil || promises != 0 || skipped != 1 {
			t.Fatalf("unconfirmed tentative promise: promises=%d skipped=%d err=%v", promises, skipped, err)
		}
		return
	}
	var title string
	var windowStart, windowEnd *time.Time
	var accepted bool
	var intention string
	if err := repo.Pool().QueryRow(ctx, `SELECT title,window_start,window_end,accepted_at IS NOT NULL,COALESCE(intention_id,'') FROM public.owner_promise_links WHERE fluctlight_id=$1`, fid).Scan(&title, &windowStart, &windowEnd, &accepted, &intention); err != nil {
		rows, _ := repo.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'reply.effects%' OR event_type='adk.tool.result' ORDER BY created_at`)
		for rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Logf("%s %s", kind, truncateRunes(payload, 600))
		}
		rows.Close()
		t.Fatalf("no promise recorded: %v", err)
	}
	if title != stringValue(extracted["title"]) || !accepted || intention == "" || (windowStart == nil) == timed || (windowEnd == nil) == timed {
		t.Fatalf("promise title=%q accepted=%v intention=%q window=%v..%v", title, accepted, intention, windowStart, windowEnd)
	}
	var memories int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.memories WHERE owner_fluctlight_id=$1 AND content LIKE '%做饭%'`, fid).Scan(&memories); err != nil || memories != 0 {
		t.Fatalf("the promise was also written as a memory: %d %v", memories, err)
	}
	page, err := app.OwnerPromises(ctx, owner, fid, nil)
	if err != nil || len(arrayValue(page["items"])) != 1 || stringValue(mapValue(arrayValue(page["items"])[0])["lifecycle"]) != "accepted" {
		t.Fatalf("promise list = %v err=%v", page, err)
	}
}

// "我现在就过去" runs schedule.replan with the stated change; the existing
// planner binds the world place or proposes a new one.
func TestReplyEffectsReplanThroughTheInvoker(t *testing.T) {
	registry, err := NewCapabilityRegistry(builtinCapabilities(&App{})...)
	if err != nil {
		t.Fatal(err)
	}
	invoker, _ := replyEffectsInvoker(t, map[string]string{"change what they are doing or their own schedule": "now"}, nil)
	invoker.scopeRegistry = registry
	invoker.request.OperationID = "turn-op"
	reply := []byte(`{"parts":[{"type":"action","text":"拿起外套出门。"},{"type":"speech","text":"好，我现在就去湖边找你。"}]}`)
	executeReplyEffectsForTest(invoker, "reply-call", aiagent.ADKToolCallModelIdentity{ProviderRequestID: "req-1", ModelCallSequence: 1}, reply, nil)
	// T-408: the change of plans waits for the direct reply to be committed.
	if invocations, _ := invoker.trace.Snapshot(); len(invocations) != 0 {
		t.Fatalf("replan ran before the reply was committed: %#v", invocations)
	}
	invoker.runDeferredReplyEffects(context.Background(), "reply-call", CapabilityResult{Status: "rejected"})
	if invocations, _ := invoker.trace.Snapshot(); len(invocations) != 0 {
		t.Fatalf("replan ran for a reply sent back: %#v", invocations)
	}
	executeReplyEffectsForTest(invoker, "reply-call-2", aiagent.ADKToolCallModelIdentity{ProviderRequestID: "req-1", ModelCallSequence: 2}, reply, nil)
	invoker.runDeferredReplyEffects(context.Background(), "reply-call-2", CapabilityResult{Status: "completed"})
	invocations, results := invoker.trace.Snapshot()
	if len(invocations) != 1 || invocations[0].CapabilityName != "schedule.replan" || len(results) != 1 {
		t.Fatalf("invocations = %#v", invocations)
	}
	if intent := stringValue(decodeObject(invocations[0].Arguments)["intent"]); !strings.Contains(intent, "湖边") || !strings.Contains(intent, "提议新地点") {
		t.Fatalf("intent = %q", intent)
	}
}

// T-386: System One reads the exchange and Core computes the numbers.
func TestTurnReadingPlanReadsFeelingRelationshipAndGoal(t *testing.T) {
	invoker, fake := replyEffectsInvoker(t, map[string]string{
		"move the character's own feelings":  "much_better",
		"affect the relationship":            "closer",
		"about one of the character's goals": "goal_1",
	}, nil)
	goalRef := "goal_ref_1"
	invoker.request.Projection.Goals = []map[string]any{
		{"ref": "goal_ref_paused", "status": "paused", "description": "暂停的目标"},
		{"ref": goalRef, "status": "active", "description": "学会做一道拿手菜"},
	}
	invoker.request.Projection.ReferenceIndex = ContextReferenceIndex{ByRef: map[string]ContextReference{
		goalRef:           {Ref: goalRef, Kind: ContextReferenceGoal, EntityID: "goal-1", Revision: 1},
		"goal_ref_paused": {Ref: "goal_ref_paused", Kind: ContextReferenceGoal, EntityID: "goal-2", Revision: 1},
	}}
	plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPromiseFixture), nil)
	if plan.Reading.Affect != "much_better" || plan.Reading.Relationship != "closer" || len(plan.Reading.GoalRefs) != 1 || plan.Reading.GoalRefs[0] != goalRef {
		t.Fatalf("reading = %#v", plan.Reading)
	}
	if !plan.empty() {
		t.Fatalf("a reading runs no tool: %#v", plan)
	}
	if len(fake.requests) != 1 || strings.Contains(jsonString(fake.requests), "暂停的目标") || !strings.Contains(jsonString(fake.requests), "拿手菜") {
		t.Fatalf("only active goals are offered, in the same request: %v", fake.requests)
	}
	// No active goal: the goal question is not asked.
	invoker, fake = replyEffectsInvoker(t, nil, nil)
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPromiseFixture), nil); !plan.Reading.empty() || strings.Contains(jsonString(fake.requests), "character's goals") {
		t.Fatalf("plan=%#v requests=%v", plan.Reading, fake.requests)
	}
}

func TestTurnReadingAppraisalIsCoreComputedAndValid(t *testing.T) {
	if turnReadingAppraisal(turnReading{Affect: "none", Relationship: "closer"}) != nil {
		t.Fatal("no change of feeling must not fabricate an appraisal")
	}
	for affect := range replyAffectCriteria {
		if affect == turnReadingNone {
			continue
		}
		decisionValue := map[string]any{"appraisal": map[string]any{"relevance": 0.1}, "cognitive_state_transition": "not_proposed"}
		applyTurnReadingToDecision(decisionValue, turnReading{Affect: affect, Relationship: "distant", GoalRefs: []string{"g"}})
		appraisal, err := normalizeAppraisal(decisionValue["appraisal"])
		if err != nil || decisionValue["cognitive_state_transition"] != nil {
			t.Fatalf("%s: %v %v", affect, err, decisionValue)
		}
		pleasure := numberOrZero(appraisal["reward"]) - 0.5 - numberOrZero(appraisal["loss"])
		positive := affect == "better" || affect == "much_better"
		if (pleasure > 0) != positive || numberOrZero(appraisal["relationship_significance"]) <= 0 {
			t.Fatalf("%s: pleasure %.2f appraisal %v", affect, pleasure, appraisal)
		}
		if refs := arrayValue(decisionValue["goal_event_candidates"]); len(refs) != 1 || stringValue(mapValue(refs[0])["goal_ref"]) != "g" {
			t.Fatalf("%s goal candidates = %v", affect, refs)
		}
	}
	metrics, filled := withRelationshipBaseline(map[string]any{"trust": 0.9}, "npc")
	if !filled || metrics["trust"] != 0.9 || metrics["familiarity"] != 0.1 || metrics["affection"] != 0.4 {
		t.Fatalf("baseline = %v", metrics)
	}
}

// A full direct turn: System One reads a warm exchange about an active goal.
// The appraisal is stored, the inner state moves off its default, the
// relationship with empty metrics gets the baseline plus the step, and the
// goal is queued for evaluation (T-386).
func TestTurnReadingDirectTurnSettlesFeelingRelationshipAndGoal(t *testing.T) {
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			call := nativePersonaToolCall("turn-reading-reply", conversationReplyCapabilityName, map[string]any{
				"parts":    []any{map[string]any{"type": "speech", "text": "真的吗？你也觉得我做的汤好喝？太开心了！"}},
				"decision": map[string]any{"response_intent": "开心"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "turn-reading", router)
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id,revision) VALUES($1,'default',0) ON CONFLICT(fluctlight_id) DO NOTHING`, []any{fid}},
		{`INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, []any{owner, fid, conversation}},
		{`INSERT INTO public.fluctlight_goals(id,fluctlight_id,profile_id,source,scope,description,desired_outcome,success_criteria,motivation,needs_reflection,importance,urgency,progress,status,evidence_refs,revision,idempotency_key,request_digest) VALUES('turn-reading-goal-'||$1,$1,NULL,'reflection','general','学会做一道拿手菜','做出一道拿手的汤','["做出来"]','想让他吃到',false,'0.8','0.6','0','active','[]',1,'turn-reading-goal-'||$1,'0123456789abcdef0123456789abcdef')`, []any{fid}},
		{`DELETE FROM public.relationships WHERE owner_fluctlight_id=$1 AND target_actor_id=$2`, []any{fid, owner}},
		{`INSERT INTO public.relationships(id,owner_fluctlight_id,profile_id,target_actor_id,role,metrics,trend,summary,emotional_association,provenance,revision) VALUES('turn-reading-rel-'||$1,$1,NULL,$2,'{"label":"朋友"}','{}','stable',NULL,'{}','{}',0)`, []any{fid, owner}},
	} {
		if _, err := repo.Pool().Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatalf("%s: %v", statement.sql, err)
		}
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	var stateRevision int
	if err := repo.Pool().QueryRow(ctx, `SELECT revision FROM public.fluctlight_inner_states WHERE fluctlight_id=$1`, fid).Scan(&stateRevision); err != nil {
		t.Fatal(err)
	}
	systemOne, fake := replyEffectsInvoker(t, map[string]string{
		"move the character's own feelings":  "much_better",
		"affect the relationship":            "closer",
		"about one of the character's goals": "goal_1",
	}, nil)
	app.SystemOne = systemOne.app.SystemOne
	result, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "你做的汤太好喝了，比饭店的还好！", "idempotency_key": "turn-reading-1", "attachment_refs": []any{},
	})
	if err != nil || !strings.Contains(stringValue(result.Assistant["text"]), "太开心了") {
		t.Fatalf("turn: err=%v assistant=%v", err, result.Assistant)
	}
	dump := func() {
		rows, _ := repo.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'reply.%' OR event_type LIKE 'cognition.%' ORDER BY created_at`)
		for rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Logf("%s %s", kind, truncateRunes(payload, 600))
		}
		rows.Close()
		t.Logf("System One questions: %v", fake.questions)
	}
	var appraisals, revision int
	var moodSource string
	var pleasure float64
	if err := repo.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM public.cognition_appraisals WHERE fluctlight_id=$1),revision,COALESCE(mood->>'source',''),COALESCE((pad->>'pleasure')::float8,0) FROM public.fluctlight_inner_states WHERE fluctlight_id=$1`, fid).Scan(&appraisals, &revision, &moodSource, &pleasure); err != nil || appraisals != 1 || revision != stateRevision+1 || moodSource == "server_default" || pleasure <= 0 {
		dump()
		t.Fatalf("appraisals=%d revision %d→%d mood source=%q pleasure=%.3f err=%v", appraisals, stateRevision, revision, moodSource, pleasure, err)
	}
	var metricsRaw []byte
	var relRevision, revisions int
	var trend string
	if err := repo.Pool().QueryRow(ctx, `SELECT metrics,revision,trend,(SELECT count(*) FROM public.relationship_revisions v WHERE v.relationship_id=r.id) FROM public.relationships r WHERE id='turn-reading-rel-'||$1`, fid).Scan(&metricsRaw, &relRevision, &trend, &revisions); err != nil {
		t.Fatal(err)
	}
	metrics := decodeObject(metricsRaw)
	if relRevision != 1 || revisions != 1 || trend != "improving" || numberOrZero(metrics["affection"]) <= 0.5 || numberOrZero(metrics["familiarity"]) <= 0.3 {
		dump()
		t.Fatalf("relationship revision=%d revisions=%d trend=%s metrics=%v", relRevision, revisions, trend, metrics)
	}
	var queued int
	if err := repo.Pool().QueryRow(ctx, `SELECT count(*) FROM public.goal_evaluation_requests WHERE fluctlight_id=$1 AND reason='conversation_candidate'`, fid).Scan(&queued); err != nil || queued != 1 {
		dump()
		t.Fatalf("goal evaluation queued=%d err=%v", queued, err)
	}
}

// T-408 end to end: a direct reply saying the character goes to a place that
// does not exist yet changes the schedule from this minute, registers the
// place and moves the character there.
func TestReplyEffectsGoingNowMovesTheCharacter(t *testing.T) {
	router := newFakeProviderRouter().
		on(directMediaDeliveryCheckSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"claims": []any{}}}
		}).
		on(replyEffectGoNowSchema, func(map[string]any) fakeProviderResult {
			return fakeProviderResult{Structured: map[string]any{"activity": "去商场逛 Lolita 店", "duration_minutes": 120, "item_type": "leisure", "place": "new", "new_place_name": "嘉年华时尚广场", "new_place_description": "有很多服装店的商场"}}
		}).
		otherwise(func(payload map[string]any) fakeProviderResult {
			call := nativePersonaToolCall("effects-go-now-reply", conversationReplyCapabilityName, map[string]any{
				"parts":    []any{map[string]any{"type": "speech", "text": "那人家现在就去逛逛 Lolita 店～"}},
				"decision": map[string]any{"response_intent": "出门"},
			})
			return fakeProviderResult{ToolCalls: []map[string]any{call}}
		})
	ctx, repo, app, owner, fid, conversation := setupMixedMediaReplyTurnWithTransport(t, "reply-effects-go-now", router)
	for _, statement := range []string{
		`INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id,revision) VALUES($1,'default',0) ON CONFLICT(fluctlight_id) DO NOTHING`,
	} {
		if _, err := repo.Pool().Exec(ctx, statement, fid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Pool().Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations(owner_actor_id,fluctlight_actor_id,conversation_id) VALUES($1,$2,$3)`, owner, fid, conversation); err != nil {
		t.Fatal(err)
	}
	persistConversationReplyMode(t, ctx, repo, "direct")
	if _, err := app.DispatchWorldSurface(ctx, "PUT", "/internal/fluctlights/"+fid+"/world", nil, owner, map[string]any{"name": "日常世界", "creation_preset": "daily", "expected_revision": 0, "reason": "go now reply", "idempotency_key": "go-now-reply-world"}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`DELETE FROM public.life_schedule_items WHERE schedule_id IN (SELECT id FROM public.life_schedules WHERE fluctlight_id=$1)`, `DELETE FROM public.life_schedules WHERE fluctlight_id=$1`} {
		if _, err := repo.Pool().Exec(ctx, statement, fid); err != nil {
			t.Fatal(err)
		}
	}
	now := app.now()
	life := currentLifeForTest(t, ctx, app, fid, now)
	if _, err := app.AcceptSchedule(ctx, owner, fid, fullDaySchedulePayloadForTest(now, "go-now-reply-baseline", stringValue(life["context_revision"]))); err != nil {
		t.Fatal(err)
	}
	systemOne, _ := replyEffectsInvoker(t, map[string]string{"change what they are doing or their own schedule": "now"}, nil)
	app.SystemOne = systemOne.app.SystemOne
	if _, err := app.HandleTurn(ctx, owner, conversation, map[string]any{
		"fluctlight_id": fid, "text": "你决定吧，现在时间还早", "idempotency_key": "reply-effects-go-now", "attachment_refs": []any{},
	}); err != nil {
		t.Fatal(err)
	}
	var place string
	if err := repo.Pool().QueryRow(ctx, `SELECT p.id FROM public.world_places p JOIN public.fluctlight_world_bindings b ON b.world_id=p.world_id WHERE b.fluctlight_id=$1 AND p.name='嘉年华时尚广场'`, fid).Scan(&place); err != nil {
		rows, _ := repo.Pool().Query(ctx, `SELECT event_type,payload::text FROM public.diagnostic_events WHERE event_type LIKE 'reply.effects%' OR (event_type='adk.tool.result' AND payload->>'capability'='schedule.replan') ORDER BY created_at`)
		for rows.Next() {
			var kind, payload string
			_ = rows.Scan(&kind, &payload)
			t.Logf("%s %s", kind, truncateRunes(payload, 800))
		}
		rows.Close()
		t.Fatalf("new place not registered: %v", err)
	}
	schedule, life, err := app.readLifeContextSnapshotAt(ctx, fid, app.now())
	if err != nil {
		t.Fatal(err)
	}
	if intValue(schedule["revision"]) != 2 || life["place_id"] != place || life["activity"] != "去商场逛 Lolita 店" {
		t.Fatalf("not at the mall now: revision=%v life=%v", schedule["revision"], life)
	}
}
