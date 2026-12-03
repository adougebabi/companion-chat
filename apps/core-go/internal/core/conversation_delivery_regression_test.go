package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDirectConversationMessageIsDurableDuringCognitionAndNoReplyCannotComplete(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "delivery-owner", "delivery-fluctlight", "delivery-conversation"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversations(id,created_by_actor_id,title) VALUES($1,$2,'delivery regression')`, conversationID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_heads(conversation_id,next_sequence) VALUES($1,1)`, conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'owner','active'),($1,$3,'member','active')`, conversationID, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	endpointID := "delivery-endpoint"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://delivery.invalid','delivery-secret','ready',now())`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('cognitive_assessment',$1,'delivery-model','structured_output,tool_calling',4096,10,'{}')`, endpointID); err != nil {
		t.Fatal(err)
	}
	seedConversationReplyFromCognitive(t, ctx, repository)
	providerReceived := make(chan struct{})
	var providerReceivedOnce sync.Once
	releaseProvider := make(chan struct{})
	app := &App{DB: repository, skipChatToolPreselectLLM: true}
	providerHTTP := &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		_, _ = io.ReadAll(request.Body)
		providerReceivedOnce.Do(func() { close(providerReceived) })
		select {
		case <-releaseProvider:
		case <-request.Context().Done():
			return nil, request.Context().Err()
		}
		structured := map[string]any{
			"action_type": "reply", "response_intent": "acknowledge the direct message", "visible_text": "",
			"influences": []any{},
			"appraisal": map[string]any{
				"relevance": 0.5, "goal_congruence": 0.5, "reward": 0.5, "loss": 0.5, "social_threat": 0.0,
				"controllability": 0.5, "responsibility": 0.5, "relationship_significance": 0.5, "expected_effect": 0.5,
				"evidence_refs": []any{}, "event_kind": "conversation", "direction": "mixed", "drive_signals": []any{},
			},
		}
		response := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": jsonString(structured), "tool_calls": []any{}}}}}
		return embeddingHTTPResponse(request, http.StatusOK, string(jsonBytes(response))), nil
	})}
	app.Provider = &ProviderClient{DB: repository, HTTP: providerHTTP}
	app.ContextResolver = NewAppContextResolver(app)
	app.Capabilities = app.capabilityRegistry()
	runtime, err := NewCapabilityRuntime(app.Capabilities, app.ContextResolver)
	if err != nil {
		t.Fatal(err)
	}
	app.Runtime = runtime
	type turnOutcome struct {
		result TurnResult
		err    error
	}
	done := make(chan turnOutcome, 1)
	go func() {
		result, err := app.HandleTurn(ctx, ownerID, conversationID, map[string]any{
			"fluctlight_id": fluctlightID, "text": "这条消息必须立即可见", "idempotency_key": "delivery-turn", "turn_id": "delivery-turn-1", "attachment_refs": []any{},
		})
		done <- turnOutcome{result: result, err: err}
	}()
	select {
	case <-providerReceived:
	case <-time.After(5 * time.Second):
		close(releaseProvider)
		t.Fatal("Provider did not receive cognition request")
	}
	var durableUserCount, workflowIntentCount, outboxCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages m JOIN public.cognition_inbox i ON i.id=m.source_fact_id WHERE m.conversation_id=$1 AND m.idempotency_key=$2 AND m.kind='user' AND m.turn_id='delivery-turn-1' AND m.correlation_id='turn:delivery-turn-1' AND i.payload->>'turn_id'=m.turn_id`, conversationID, "delivery-turn").Scan(&durableUserCount); err != nil {
		close(releaseProvider)
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.platform_workflow_intents WHERE intent_id IN (SELECT 'cognition_intent:' || source_fact_id FROM public.conversation_messages WHERE conversation_id=$1 AND idempotency_key=$2)`, conversationID, "delivery-turn").Scan(&workflowIntentCount); err != nil {
		close(releaseProvider)
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.platform_outbox_events WHERE idempotency_key='cognition:delivery-turn'`).Scan(&outboxCount); err != nil {
		close(releaseProvider)
		t.Fatal(err)
	}
	if durableUserCount != 1 || workflowIntentCount != 1 || outboxCount != 1 {
		close(releaseProvider)
		t.Fatalf("Provider received cognition before atomic source commit: user=%d workflow=%d outbox=%d", durableUserCount, workflowIntentCount, outboxCount)
	}
	close(releaseProvider)
	var outcome turnOutcome
	select {
	case outcome = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("completed cognition did not settle the direct turn")
	}
	var assistantCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE conversation_id=$1 AND kind='assistant'`, conversationID).Scan(&assistantCount); err != nil {
		t.Fatal(err)
	}
	var inboxStatus string
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.cognition_inbox WHERE fluctlight_id=$1 AND idempotency_key='delivery-turn'`, fluctlightID).Scan(&inboxStatus); err != nil {
		t.Fatal(err)
	}
	var completedFrozenCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.cognition_frozen_actions WHERE fluctlight_id=$1 AND status='completed'`, fluctlightID).Scan(&completedFrozenCount); err != nil {
		t.Fatal(err)
	}
	if outcome.err == nil || !errors.Is(outcome.err, errADKFinalContractInvalid) || assistantCount != 0 || inboxStatus != "failed" || completedFrozenCount != 0 {
		t.Fatalf("no-reply cognition was silently completed: result=%#v err=%v assistant=%d inbox=%s completed_frozen=%d", outcome.result, outcome.err, assistantCount, inboxStatus, completedFrozenCount)
	}
}

func TestDirectConversationStreamsCommittedUserBeforeProviderAndAssistantAfterCommit(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "stream-owner", "stream-fluctlight", "stream-conversation"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversations(id,created_by_actor_id,title) VALUES($1,$2,'stream regression')`, conversationID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_heads(conversation_id,next_sequence) VALUES($1,1)`, conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'owner','active'),($1,$3,'member','active')`, conversationID, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	endpointID := "stream-delivery-endpoint"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://stream-delivery.invalid','stream-delivery-secret','ready',now())`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('cognitive_assessment',$1,'stream-delivery-model','structured_output,tool_calling',4096,10,'{}')`, endpointID); err != nil {
		t.Fatal(err)
	}
	seedConversationReplyFromCognitive(t, ctx, repository)
	providerReceived := make(chan struct{})
	var providerReceivedOnce sync.Once
	releaseProvider := make(chan struct{})
	providerRequests := 0
	app := &App{DB: repository, skipChatToolPreselectLLM: true}
	app.Provider = &ProviderClient{DB: repository, HTTP: &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		requestBody, _ := io.ReadAll(request.Body)
		requestPayload := decodeObject(requestBody)
		providerRequests++
		requestIndex := providerRequests
		if requestIndex == 1 {
			providerReceivedOnce.Do(func() { close(providerReceived) })
			select {
			case <-releaseProvider:
			case <-request.Context().Done():
				return nil, request.Context().Err()
			}
		}
		structured := map[string]any{
			"action_type": "reply", "response_intent": "acknowledge",
			"influences": []any{},
			"appraisal": map[string]any{
				"relevance": 0.5, "goal_congruence": 0.5, "reward": 0.5, "loss": 0.5, "social_threat": 0.0,
				"controllability": 0.5, "responsibility": 0.5, "relationship_significance": 0.5, "expected_effect": 0.5,
				"evidence_refs": []any{}, "event_kind": "conversation", "direction": "mixed", "drive_signals": []any{},
			},
		}
		if !boolValue(requestPayload["stream"]) {
			return nil, errors.New("production stream used non-stream Provider request")
		}
		if requestIndex == 1 {
			toolDelta := map[string]any{
				"role": "assistant",
				"tool_calls": []any{map[string]any{
					"index": 0, "id": "stream-delivery-reply", "type": "function",
					"function": map[string]any{"name": conversationReplyCapabilityName, "arguments": `{"text":"我收到了。"}`},
				}},
			}
			wire := "data: " + jsonString(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": toolDelta, "finish_reason": "tool_calls"}}}) + "\n\n"
			wire += "data: [DONE]\n\n"
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire)), Request: request}, nil
		}
		encoded := []rune(jsonString(structured))
		parts := []string{string(encoded[:len(encoded)/2]), string(encoded[len(encoded)/2:])}
		var wire strings.Builder
		for index, part := range parts {
			choice := map[string]any{"delta": map[string]any{"role": "assistant", "content": part}}
			if index == len(parts)-1 {
				choice["finish_reason"] = "stop"
			}
			wire.WriteString("data: " + jsonString(map[string]any{"choices": []any{choice}}) + "\n\n")
		}
		wire.WriteString("data: [DONE]\n\n")
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire.String())), Request: request}, nil
	})}}
	app.ContextResolver = NewAppContextResolver(app)
	app.Capabilities = app.capabilityRegistry()
	runtime, err := NewCapabilityRuntime(app.Capabilities, app.ContextResolver)
	if err != nil {
		t.Fatal(err)
	}
	app.Runtime = runtime
	var eventLock sync.Mutex
	events := make([]string, 0, 3)
	done := make(chan error, 1)
	go func() {
		_, err := app.handleTurn(ctx, ownerID, conversationID, map[string]any{
			"fluctlight_id": fluctlightID, "text": "请确认收到", "idempotency_key": "stream-delivery-turn", "turn_id": "stream-delivery-turn-1", "attachment_refs": []any{},
		}, turnCallbacks{
			onActionResult: func(payload map[string]any) error {
				message := mapValue(payload["message"])
				if stringValue(message["created_at"]) == "" {
					return fmt.Errorf("authoritative %s frame omitted created_at", stringValue(message["kind"]))
				}
				var committed int
				if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE id=$1`, stringValue(message["id"])).Scan(&committed); err != nil || committed != 1 {
					return fmt.Errorf("authoritative %s frame preceded commit: count=%d err=%v", stringValue(message["kind"]), committed, err)
				}
				eventLock.Lock()
				defer eventLock.Unlock()
				events = append(events, stringValue(message["kind"]))
				return nil
			},
			onChunk: func(text string) error {
				eventLock.Lock()
				defer eventLock.Unlock()
				events = append(events, "token:"+text)
				return nil
			},
		}, true)
		done <- err
	}()
	select {
	case <-providerReceived:
	case <-time.After(5 * time.Second):
		close(releaseProvider)
		t.Fatal("Provider did not receive stream cognition request")
	}
	eventLock.Lock()
	duringProvider := append([]string(nil), events...)
	eventLock.Unlock()
	if fmt.Sprint(duringProvider) != "[user]" {
		close(releaseProvider)
		t.Fatalf("frames before Provider completion=%v, want committed user frame", duringProvider)
	}
	close(releaseProvider)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	eventLock.Lock()
	finalEvents := append([]string(nil), events...)
	eventLock.Unlock()
	if fmt.Sprint(finalEvents) != "[user token:我收到了。 assistant]" {
		t.Fatalf("stream frame order=%v", finalEvents)
	}
	var linkedMessages, sourceFacts int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*),count(DISTINCT source_fact_id) FROM public.conversation_messages WHERE conversation_id=$1 AND turn_id='stream-delivery-turn-1' AND source_fact_id IS NOT NULL AND correlation_id='turn:stream-delivery-turn-1'`, conversationID).Scan(&linkedMessages, &sourceFacts); err != nil {
		t.Fatal(err)
	}
	if linkedMessages != 2 || sourceFacts != 1 {
		t.Fatalf("turn source links messages=%d facts=%d", linkedMessages, sourceFacts)
	}
}

func TestDirectConversationReplyToolWithoutAppraisalCommitsBothMessages(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "reply-tool-owner", "reply-tool-fluctlight", "reply-tool-conversation"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversations(id,created_by_actor_id,title) VALUES($1,$2,'reply tool regression')`, conversationID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_heads(conversation_id,next_sequence) VALUES($1,1)`, conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'owner','active'),($1,$3,'member','active')`, conversationID, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	endpointID := "reply-tool-endpoint"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES($1,'openai_compatible','http://reply-tool.invalid','reply-tool-secret','ready',now())`, endpointID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.model_roles(role,provider_endpoint_id,model_id,required_capabilities,token_budget,timeout_seconds,retry_policy) VALUES('cognitive_assessment',$1,'reply-tool-model','structured_output,tool_calling',4096,10,'{}')`, endpointID); err != nil {
		t.Fatal(err)
	}
	seedConversationReplyFromCognitive(t, ctx, repository)
	app := newTestApp(t, repository, newConversationToolLoopTransport(fakeProviderResult{ToolCalls: []map[string]any{map[string]any{
		"id": "reply-tool-call", "type": "function",
		"function": map[string]any{"name": "conversation.reply", "arguments": jsonString(map[string]any{"text": "我收到你的消息了。"})},
	}}}))
	events := make([]string, 0, 3)
	_, err := app.handleTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "在吗？", "idempotency_key": "reply-tool-turn", "turn_id": "reply-tool-turn-1", "attachment_refs": []any{},
	}, turnCallbacks{
		onActionResult: func(payload map[string]any) error {
			events = append(events, stringValue(mapValue(payload["message"])["kind"]))
			return nil
		},
		onChunk: func(text string) error {
			events = append(events, "token:"+text)
			return nil
		},
	}, true)
	var userCount, assistantCount, stateRevisionCount int
	if queryErr := repository.Pool().QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='user'),count(*) FILTER (WHERE kind='assistant') FROM public.conversation_messages WHERE conversation_id=$1`, conversationID).Scan(&userCount, &assistantCount); queryErr != nil {
		t.Fatal(queryErr)
	}
	if queryErr := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.fluctlight_state_revisions WHERE fluctlight_id=$1 AND source_event_id=(SELECT id FROM public.cognition_inbox WHERE fluctlight_id=$1 AND idempotency_key='reply-tool-turn')`, fluctlightID).Scan(&stateRevisionCount); queryErr != nil {
		t.Fatal(queryErr)
	}
	if err != nil || userCount != 1 || assistantCount != 1 || stateRevisionCount != 0 || fmt.Sprint(events) != "[user token:我收到你的消息了。 assistant]" {
		t.Fatalf("reply-tool turn err=%v user=%d assistant=%d state_revisions=%d events=%v", err, userCount, assistantCount, stateRevisionCount, events)
	}
}

func TestDirectConversationToolCallsExecuteIndependentlyWithoutVisibleReply(t *testing.T) {
	ctx, repository, app, ownerID, fluctlightID, conversationID := setupMixedMediaReplyTurn(t, "tool-only", fakeProviderResult{ToolCalls: []map[string]any{
		{"id": "tool-only-image", "type": "function", "function": map[string]any{
			"name": "media.image.generate", "arguments": jsonString(map[string]any{"intent": "暖色书房中的数位板静物画", "media_plan": mediaTestPlan("object", "none", "no", "unknown")}),
		}},
		{"id": "tool-only-affect", "type": "function", "function": map[string]any{
			"name": "affect_event", "arguments": jsonString(map[string]any{"event": map[string]any{"type": "embarrassed", "confidence": 0.7}}),
		}},
	}})
	result, err := app.HandleTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "帮我记录一下现在的状态", "idempotency_key": "tool-only-turn", "turn_id": "tool-only-turn-1", "attachment_refs": []any{},
	})
	// Private chat cannot complete through image/affect alone. Already committed
	// independent effects survive the truthful final-contract failure.
	if err == nil {
		t.Fatal("chat falsely completed without a private Reply receipt")
	}
	if !strings.Contains(err.Error(), "conversation") {
		t.Fatalf("unexpected failure before publication boundary: %v", err)
	}
	if len(result.Assistant) != 0 {
		t.Fatalf("tool-only direct turn fabricated an assistant message: %#v", result.Assistant)
	}
	var assistantCount, mediaCount, affectCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE conversation_id=$1 AND kind='assistant'`, conversationID).Scan(&assistantCount); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.media_intents WHERE owner_fluctlight_id=$1 AND conversation_id=$2 AND message_id IS NULL`, fluctlightID, conversationID).Scan(&mediaCount); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.fluctlight_inner_state_events WHERE fluctlight_id=$1 AND payload->>'source_fact_id'=(SELECT id FROM public.cognition_inbox WHERE fluctlight_id=$1 AND idempotency_key='tool-only-turn')`, fluctlightID).Scan(&affectCount); err != nil {
		t.Fatal(err)
	}
	if assistantCount != 0 || mediaCount != 1 || affectCount != 1 {
		t.Fatalf("independent tool effects assistant=%d media=%d affect=%d", assistantCount, mediaCount, affectCount)
	}
}

func TestDirectConversationReplyCanonicalToolCallWithEmptyStructuredFieldsCommitsMessage(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "canonical-reply-owner", "canonical-reply-fluctlight", "canonical-reply-conversation"
	seedTurnConversation(t, ctx, repository, ownerID, fluctlightID, conversationID)
	seedCognitiveProviderRole(t, ctx, repository, "canonical-reply-endpoint")
	text := "哦，那还行。\n到点了记得吃，别又拖到八点多。\n我这边客户又回了条，我去看看。"
	router := newConversationToolLoopTransport(fakeProviderResult{ToolCalls: []map[string]any{{
		"call_id":             "canonical-reply-call",
		"capability_name":     "conversation.reply",
		"schema_version":      CapabilityInvocationSchemaVersion,
		"arguments":           map[string]any{"text": text},
		"provider_request_id": "provider:canonical-reply",
		"sequence":            0,
	}}})
	app := newTestApp(t, repository, router)
	result, err := app.HandleTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "你忙完了吗？", "idempotency_key": "canonical-reply-turn", "turn_id": "canonical-reply-turn-1", "attachment_refs": []any{},
	})
	if err != nil {
		t.Fatalf("canonical conversation.reply turn failed: %v", err)
	}
	if stringValue(result.Assistant["text"]) != text {
		t.Fatalf("assistant text = %#v", result.Assistant)
	}
	var assistantCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE conversation_id=$1 AND kind='assistant' AND text=$2`, conversationID, text).Scan(&assistantCount); err != nil {
		t.Fatal(err)
	}
	if assistantCount != 1 {
		t.Fatalf("canonical conversation.reply assistant count = %d", assistantCount)
	}
}

func TestStreamTurnCanonicalConversationReplyWithEmptyStructuredFieldsEmitsAssistantFrame(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "canonical-stream-owner", "canonical-stream-fluctlight", "canonical-stream-conversation"
	seedTurnConversation(t, ctx, repository, ownerID, fluctlightID, conversationID)
	seedCognitiveProviderRole(t, ctx, repository, "canonical-stream-endpoint")
	text := "哦，那还行。\n到点了记得吃，别又拖到八点多。\n我这边客户又回了条，我去看看。"
	router := newConversationToolLoopTransport(fakeProviderResult{ToolCalls: []map[string]any{{
		"call_id":         "canonical-stream-reply-call",
		"capability_name": "conversation.reply",
		"schema_version":  CapabilityInvocationSchemaVersion,
		"arguments":       map[string]any{"text": text},
	}}})
	app := newTestApp(t, repository, router)
	response := httptest.NewRecorder()
	if err := app.StreamTurn(ctx, response, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "你忙完了吗？", "idempotency_key": "canonical-stream-turn", "turn_id": "canonical-stream-turn-1", "attachment_refs": []any{},
	}); err != nil {
		t.Fatalf("canonical conversation.reply stream failed: %v; body=%s", err, response.Body.String())
	}
	var frames []map[string]any
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		var frame map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			t.Fatalf("decode canonical stream frame: %v; line=%s", err, scanner.Text())
		}
		frames = append(frames, frame)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 || stringValue(frames[0]["type"]) != "action_result" || stringValue(frames[1]["type"]) != "token" || stringValue(frames[2]["type"]) != "action_result" || stringValue(frames[3]["type"]) != "completed" {
		t.Fatalf("canonical conversation.reply stream frames = %#v", frames)
	}
	if token := stringValue(mapValue(frames[1]["payload"])["text"]); token != text {
		t.Fatalf("canonical stream token was not the committed reply: %q", token)
	}
	assistant := mapValue(mapValue(frames[2]["payload"])["message"])
	if stringValue(assistant["kind"]) != "assistant" || stringValue(assistant["text"]) != text {
		t.Fatalf("canonical conversation.reply assistant frame = %#v", frames[2])
	}
}

func TestSupersededConversationTurnCannotCommitLateAssistantOrReviveInbox(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "supersede-owner", "supersede-fluctlight", "supersede-conversation"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversations(id,created_by_actor_id,title) VALUES($1,$2,'supersede regression')`, conversationID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_heads(conversation_id,next_sequence) VALUES($1,2)`, conversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'owner','active'),($1,$3,'member','active')`, conversationID, ownerID, fluctlightID); err != nil {
		t.Fatal(err)
	}
	inboxID, frozenID := "superseded-inbox", "superseded-action"
	inboxPayload := map[string]any{"actor_id": ownerID, "conversation_id": conversationID, "turn_id": "superseded-turn", "text": "旧消息"}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,2,0)`, fluctlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,error_code,processed_at) VALUES($2,$1,1,'conversation.turn',$3,$2,$2,$2,now(),'failed','superseded_by_newer_turn',now())`, fluctlightID, inboxID, jsonBytes(inboxPayload)); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.cognition_frozen_actions(id,decision_id,inbox_id,fluctlight_id,action_type,payload,state_revision,provider_request_id,status) VALUES($3,'superseded-decision',$2,$1,'reply',$4,0,'superseded-provider','frozen')`, fluctlightID, inboxID, frozenID, jsonBytes(map[string]any{"decision": map[string]any{"cognitive_state_transition": "not_proposed"}, "capability_results": []CapabilityResult{}})); err != nil {
		t.Fatal(err)
	}
	tx, err := repository.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.conversation_messages(id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key) VALUES('late-assistant',$1,2,$2,'assistant','迟到回复','[]','assistant:superseded-turn')`, conversationID, fluctlightID); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	_, settleErr := (&App{DB: repository}).completeTurnCognitionTx(ctx, tx, inboxID, frozenID, map[string]any{"text": "迟到回复", "capability_results": []CapabilityResult{}}, time.Now().UTC())
	if settleErr == nil || !errors.Is(settleErr, errCognitionTurnSuperseded) {
		_ = tx.Rollback(ctx)
		t.Fatalf("superseded settlement err=%v", settleErr)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var assistantCount int
	var inboxStatus, inboxError, frozenStatus string
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE id='late-assistant'`).Scan(&assistantCount); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT status,COALESCE(error_code,'') FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&inboxStatus, &inboxError); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT status FROM public.cognition_frozen_actions WHERE id=$1`, frozenID).Scan(&frozenStatus); err != nil {
		t.Fatal(err)
	}
	if assistantCount != 0 || inboxStatus != "failed" || inboxError != "superseded_by_newer_turn" || frozenStatus != "frozen" {
		t.Fatalf("superseded turn revived: assistant=%d inbox=%s/%s frozen=%s", assistantCount, inboxStatus, inboxError, frozenStatus)
	}
}

// Authored in S02 and executed only by the S12 isolated-PostgreSQL gate.
func TestDirectConversationSourceFactConflictRollsBackNewUserMessage(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID, fluctlightID, conversationID := "atomic-owner", "atomic-fluctlight", "atomic-conversation"
	seedLifeContextFluctlight(t, ctx, repository, ownerID, fluctlightID)
	for _, seed := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO public.conversations(id,created_by_actor_id,title) VALUES($1,$2,'atomic source')`, []any{conversationID, ownerID}},
		{`INSERT INTO public.conversation_heads(conversation_id,next_sequence) VALUES($1,1)`, []any{conversationID}},
		{`INSERT INTO public.conversation_participants(conversation_id,actor_id,role,status) VALUES($1,$2,'owner','active'),($1,$3,'member','active')`, []any{conversationID, ownerID, fluctlightID}},
		{`INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,2,1)`, []any{fluctlightID}},
		{`INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,processed_at) VALUES($1,$2,1,'conversation.turn',$3,'atomic-turn','turn:atomic-turn','atomic-idempotency',now(),'processed',now())`, []any{"inbox_" + stableDigest("turn:atomic-idempotency"), fluctlightID, jsonBytes(map[string]any{"actor_id": ownerID, "fluctlight_id": fluctlightID, "conversation_id": conversationID, "turn_id": "atomic-turn", "text": "different text", "idempotency_key": "atomic-idempotency"})}},
	} {
		if _, err := repository.Pool().Exec(ctx, seed.query, seed.args...); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{DB: repository, skipChatToolPreselectLLM: true}
	_, err := app.HandleTurn(ctx, ownerID, conversationID, map[string]any{
		"fluctlight_id": fluctlightID, "text": "new text", "idempotency_key": "atomic-idempotency", "turn_id": "atomic-turn", "attachment_refs": []any{},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("source conflict err=%v", err)
	}
	var messageCount, factCount int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.conversation_messages WHERE conversation_id=$1`, conversationID).Scan(&messageCount); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.cognition_inbox WHERE fluctlight_id=$1 AND idempotency_key='atomic-idempotency'`, fluctlightID).Scan(&factCount); err != nil {
		t.Fatal(err)
	}
	if messageCount != 0 || factCount != 1 {
		t.Fatalf("source conflict left message=%d fact=%d", messageCount, factCount)
	}
}
