package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// T-351: the 4-bit local model wrote "拍了张全身照" as an action and never
// called the image tool.
const replyMediaClaimFixture = `{"parts":[{"type":"speech","text":"那……那我就真的去试一下了。"},{"type":"action","text":"走到落地窗边，侧过身，从侧面拍了张全身照。"},{"type":"thought","text":"这样拍会显得太生疏吗？"}],"decision":{"response_intent":"reply"}}`

func replyMediaClaimInvoker(t *testing.T, choice string) (*appADKCapabilityInvoker, *int, func()) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request decision.Request
		_ = json.NewDecoder(r.Body).Decode(&request)
		answers := map[string]any{}
		for id := range request.Questions {
			p := map[string]float64{"yes": 0.05, "no": 0.05, "unclear": 0.05}
			p[choice] = 0.9
			answers[id] = map[string]any{"type": "choice", "choice": choice, "confidence": 0.9, "probabilities": p}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Endpoint = server.URL
	ids := 0
	app := &App{SystemOne: &decision.Service{Settings: &systemOneFixedSettings{config: config}, Store: &systemOneMemoryStore{}, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}}
	invoker := &appADKCapabilityInvoker{app: app, trace: &ADKCapabilityTrace{}, request: ADKCapabilityRequest{Surface: CapabilitySurfaceConversation, Projection: ContextProjection{FluctlightID: "actor", CurrentUserText: "当然不介意"}}}
	return invoker, &calls, server.Close
}

func TestReplyMediaClaimSendsBackAConfirmedClaimOnce(t *testing.T) {
	withReplyActionsOffered(t)
	invoker, calls, closeServer := replyMediaClaimInvoker(t, "yes")
	defer closeServer()
	code, detail, blocked := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(replyMediaClaimFixture))
	if !blocked || code != replyMediaClaimCode || detail == "" || *calls != 1 {
		t.Fatalf("blocked=%v code=%q calls=%d", blocked, code, *calls)
	}
	// The correction is given once per turn; the next reply is published.
	invoker.trace.Append(CapabilityInvocation{CallID: "reply-1", CapabilityName: conversationReplyCapabilityName}, CapabilityResult{CallID: "reply-1", CapabilityName: conversationReplyCapabilityName, Status: "rejected", ErrorCode: code})
	if _, _, again := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(replyMediaClaimFixture)); again || *calls != 1 {
		t.Fatalf("second correction or System One call: again=%v calls=%d", again, *calls)
	}
}

func TestReplyMediaClaimKeepsReplyWhenNotConfirmedOrNotCandidate(t *testing.T) {
	withReplyActionsOffered(t)
	for _, choice := range []string{"no", "unclear"} {
		invoker, calls, closeServer := replyMediaClaimInvoker(t, choice)
		if _, _, blocked := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(replyMediaClaimFixture)); blocked || *calls != 1 {
			t.Fatalf("%s: blocked=%v calls=%d", choice, blocked, *calls)
		}
		closeServer()
	}
	invoker, calls, closeServer := replyMediaClaimInvoker(t, "yes")
	defer closeServer()
	// No cue: System One is not asked.
	plain := `{"parts":[{"type":"speech","text":"好呀，晚点聊。"},{"type":"action","text":"笑着点点头。"}]}`
	if _, _, blocked := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(plain)); blocked || *calls != 0 {
		t.Fatalf("plain reply: blocked=%v calls=%d", blocked, *calls)
	}
	// A cue only in the inner voice is not a claim to the other person.
	thought := `{"parts":[{"type":"speech","text":"嗯。"},{"type":"thought","text":"要不要拍张照片给他？"}]}`
	if _, _, blocked := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(thought)); blocked || *calls != 0 {
		t.Fatalf("thought-only cue: blocked=%v calls=%d", blocked, *calls)
	}
	// The image tool was called this turn: nothing to correct.
	invoker.trace.AppendInvocation(CapabilityInvocation{CallID: "img", CapabilityName: "media.image.generate"})
	if _, _, blocked := invoker.replyClaimsUnsentMedia(context.Background(), directMainReplyCapability{}, []byte(replyMediaClaimFixture)); blocked || *calls != 0 {
		t.Fatalf("after image call: blocked=%v calls=%d", blocked, *calls)
	}
	// Only the direct reply is checked.
	fresh, freshCalls, closeFresh := replyMediaClaimInvoker(t, "yes")
	defer closeFresh()
	if _, _, blocked := fresh.replyClaimsUnsentMedia(context.Background(), conversationReplyCapability{}, []byte(replyMediaClaimFixture)); blocked || *freshCalls != 0 {
		t.Fatalf("non-direct reply checked: blocked=%v calls=%d", blocked, *freshCalls)
	}
}

func TestReplyMediaClaimPointIsOnForSavedConfigurations(t *testing.T) {
	config := decision.DefaultConfig()
	config.Enabled = true
	delete(config.Points, replyMediaClaimPoint)
	if err := config.Validate(); err != nil || !config.Allows(replyMediaClaimPoint) {
		t.Fatalf("saved configuration without the new point: validate=%v allows=%v", err, config.Allows(replyMediaClaimPoint))
	}
	config.Points[replyMediaClaimPoint] = false
	if config.Allows(replyMediaClaimPoint) {
		t.Fatal("Owner switch-off ignored")
	}
}
