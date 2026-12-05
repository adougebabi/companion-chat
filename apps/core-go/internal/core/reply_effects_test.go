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

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// T-351/T-384: the 4-bit local model wrote "拍了张全身照" as an action and never
// called the image tool. The reply is now read and the picture is sent.
const replyEffectsPhotoFixture = `{"parts":[{"type":"speech","text":"那……那我就真的去试一下了。"},{"type":"action","text":"走到落地窗边，侧过身，从侧面拍了张全身照发过去。"},{"type":"thought","text":"这样拍会显得太生疏吗？"}],"decision":{"response_intent":"reply"}}`

const replyEffectsOutfitFixture = `{"parts":[{"type":"action","text":"换上那条白色连衣裙和凉鞋，转了个圈。"},{"type":"speech","text":"换好啦，好看吗？"}]}`

type replyEffectsServer struct {
	mu        sync.Mutex
	answers   map[string]string // question id prefix → choice
	requests  []decision.Request
	questions []string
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
		if _, ok := question.Criteria["unclear"]; !ok {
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
		answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": 0.9, "probabilities": p}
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
	// One request carries all first-round questions; the thought is not read.
	if len(fake.requests) != 1 || len(fake.requests[0].Questions) != 3 || strings.Contains(fake.requests[0].State, "生疏") {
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
		c.Points[replyMediaClaimPoint] = false
		c.Points[replyOutfitClaimPoint] = false
	})
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), replyEffectsWardrobe); !plan.empty() || len(fake.requests) != 0 {
		t.Fatalf("disabled: plan=%#v requests=%d", plan, len(fake.requests))
	}
	// The model already called the image tool and there is no wardrobe: nothing to ask.
	invoker, fake = replyEffectsInvoker(t, map[string]string{"takes a photo, sends a picture": "yes"}, nil)
	invoker.trace.AppendInvocation(CapabilityInvocation{CallID: "img", CapabilityName: "media.image.generate"})
	if plan := invoker.planReplyEffects(context.Background(), []byte(replyEffectsPhotoFixture), nil); !plan.empty() || len(fake.requests) != 0 {
		t.Fatalf("after image call: plan=%#v requests=%d", plan, len(fake.requests))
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
