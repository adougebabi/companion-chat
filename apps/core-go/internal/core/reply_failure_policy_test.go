package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestReplyTransientRetryIsBoundedButOOMAndTruncationDoNotRetry(t *testing.T) {
	for _, kind := range []string{"transient", "oom", "truncated"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if kind == "oom" {
					w.WriteHeader(500)
					_, _ = w.Write([]byte(`{"error":{"message":"out of memory"}}`))
					return
				}
				if kind == "transient" && calls == 1 {
					w.WriteHeader(503)
					return
				}
				finish := "stop"
				if kind == "truncated" {
					finish = "length"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]any{"role": "assistant", "content": "真实回复"}}}})
			}))
			defer server.Close()
			app := &App{Provider: &ProviderClient{HTTP: server.Client()}}
			config := defaultConversationReplySettings()
			config.Mode = "fact_only"
			config.RetryLimit = 1
			assignment := providerAssignment{Role: conversationReplyModelRole, BaseURL: server.URL, ModelID: "writer", Timeout: time.Second, TokenBudget: 1024, ContextWindowTokens: 16384, MaxInputTokens: 8192, PromptBudgetPolicyVersion: promptBudgetPolicyVersionV1}
			_, err := app.runReplyWithFailurePolicy(context.Background(), ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: assignment, CorrelationID: "controlled-retry"}, &privateReplyRun{Settings: config})
			if kind == "transient" {
				if err != nil || calls != 2 {
					t.Fatalf("transient: calls=%d error=%v", calls, err)
				}
			} else if err == nil || calls != 1 {
				t.Fatalf("unsafe retry/success: calls=%d error=%v", calls, err)
			}
		})
	}
}

func TestReply500AndGetChannelFailedRetryThenExhaustHonestly(t *testing.T) {
	withoutUpstreamRetryDelay(t)
	for _, kind := range []string{"http_500", "get_channel_failed", "exhausted", "client_error", "quota"} {
		t.Run(kind, func(t *testing.T) {
			var mu sync.Mutex
			calls := 0
			keys := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				calls++
				seen := calls
				keys = append(keys, r.Header.Get("Idempotency-Key"))
				mu.Unlock()
				switch kind {
				case "exhausted":
					w.WriteHeader(500)
					_, _ = w.Write([]byte(`{"error":{"message":"upstream failed"}}`))
					return
				case "client_error":
					w.WriteHeader(400)
					_, _ = w.Write([]byte(`{"error":{"message":"bad request"}}`))
					return
				case "quota":
					w.WriteHeader(429)
					_, _ = w.Write([]byte(`{"error":{"message":"insufficient_user_quota"}}`))
					return
				}
				if seen == 1 {
					if kind == "get_channel_failed" {
						w.WriteHeader(503)
						_, _ = w.Write([]byte(`{"error":{"message":"get_channel_failed"}}`))
						return
					}
					w.WriteHeader(500)
					_, _ = w.Write([]byte(`{"error":{"message":"temporary"}}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "真实回复"}}}})
			}))
			defer server.Close()
			app := &App{Provider: &ProviderClient{HTTP: server.Client()}}
			config := defaultConversationReplySettings()
			config.Mode = "fact_only"
			config.RetryLimit = 1
			assignment := providerAssignment{Role: conversationReplyModelRole, BaseURL: server.URL, ModelID: "writer", Timeout: time.Second, TokenBudget: 1024, ContextWindowTokens: 16384, MaxInputTokens: 8192, PromptBudgetPolicyVersion: promptBudgetPolicyVersionV1}
			draft, err := app.runReplyWithFailurePolicy(context.Background(), ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: assignment, CorrelationID: "upstream-retry-" + kind}, &privateReplyRun{Settings: config})
			mu.Lock()
			defer mu.Unlock()
			switch kind {
			case "http_500", "get_channel_failed":
				if err != nil || calls != 2 || draft.Text != "真实回复" || keys[0] == "" || keys[0] != keys[1] {
					t.Fatalf("calls=%d keys=%v draft=%q err=%v", calls, keys, draft.Text, err)
				}
			case "exhausted":
				if err == nil || calls != upstreamProviderMaxRetries+1 || draft.Text == "真实回复" {
					t.Fatalf("exhausted calls=%d draft=%q err=%v", calls, draft.Text, err)
				}
			default:
				if err == nil || calls != 1 || draft.Text == "真实回复" {
					t.Fatalf("terminal calls=%d draft=%q err=%v", calls, draft.Text, err)
				}
			}
		})
	}
}

// The Writer failure is final: no model unavailability, physical timeout or
// upstream error switches the reply to another model.
func TestReplyFailureNeverSwitchesToAnotherModel(t *testing.T) {
	withoutUpstreamRetryDelay(t)
	for _, tc := range []struct {
		name            string
		assignmentError error
		writerStatus    int
		writerTimeout   bool
	}{
		{name: "unconfigured", assignmentError: errors.New("reply_model_unconfigured")},
		{name: "unavailable", assignmentError: errors.New("reply_model_unavailable")},
		{name: "upstream_503", writerStatus: http.StatusServiceUnavailable},
		{name: "physical_timeout", writerTimeout: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writerCalls, otherCalls := 0, 0
			client := &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
				var payload map[string]any
				if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload["model"] != "writer" {
					otherCalls++
					return embeddingHTTPResponse(request, http.StatusOK, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"不应由另一个模型回复"}}]}`), nil
				}
				writerCalls++
				if tc.writerTimeout {
					<-request.Context().Done()
					return nil, request.Context().Err()
				}
				return embeddingHTTPResponse(request, tc.writerStatus, `{"error":"unavailable"}`), nil
			})}
			app := &App{Provider: &ProviderClient{HTTP: client}}
			config := defaultConversationReplySettings()
			config.TimeoutSeconds = 5
			writer := providerAssignment{Role: conversationReplyModelRole, EndpointID: "writer-endpoint", BaseURL: "http://controlled.invalid", ModelID: "writer", Timeout: time.Second}
			if tc.writerTimeout {
				writer.Timeout = 30 * time.Millisecond
			}
			generic := providerAssignment{Role: "generic_llm", EndpointID: "cognition-endpoint", BaseURL: "http://controlled.invalid", ModelID: "cognition", Timeout: time.Second}
			ctx := withFrozenProviderAssignment(context.Background(), "generic_llm", generic)
			run := &privateReplyRun{Settings: config, AssignmentError: tc.assignmentError}
			draft, err := app.runReplyWithFailurePolicy(ctx, ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: writer, CorrelationID: "no-fallback-" + tc.name}, run)
			if err == nil || otherCalls != 0 || draft.Text != "" {
				t.Fatalf("reply failure switched model: draft=%q err=%v writer=%d other=%d", draft.Text, err, writerCalls, otherCalls)
			}
			if (tc.assignmentError != nil) != (writerCalls == 0) {
				t.Fatalf("writer calls=%d with assignment error %v", writerCalls, tc.assignmentError)
			}
		})
	}
}

func TestReplyRefusalAndFailedMediaClaimNeverInvokeFallbackModel(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		wantError  bool
		wantCalls  int
	}{
		{"refusal", "我不想这样做。", false, 1},
		{"unfulfilled_media_claim", "（发送图片）", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writerCalls, fallbackCalls := 0, 0
			router := newFakeProviderRouter().otherwise(func(payload map[string]any) fakeProviderResult {
				if payload["model"] == "writer" {
					writerCalls++
					return fakeProviderResult{Text: tc.text}
				}
				fallbackCalls++
				return fakeProviderResult{Text: "不应由另一个模型重新决定"}
			})
			app := &App{Provider: &ProviderClient{HTTP: &http.Client{Transport: router}}}
			config := defaultConversationReplySettings()
			writer := providerAssignment{Role: conversationReplyModelRole, EndpointID: "writer-endpoint", BaseURL: "http://controlled.invalid", ModelID: "writer", Timeout: time.Second}
			fallback := providerAssignment{Role: "generic_llm", EndpointID: "fallback-endpoint", BaseURL: "http://controlled.invalid", ModelID: "fallback", Timeout: time.Second}
			ctx := withFrozenProviderAssignment(context.Background(), "generic_llm", fallback)
			draft, err := app.runReplyWithFailurePolicy(ctx, ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: writer, CorrelationID: "fallback-" + tc.name}, &privateReplyRun{Settings: config})
			if (err != nil) != tc.wantError || writerCalls != tc.wantCalls || fallbackCalls != 0 {
				t.Fatalf("draft=%q err=%v writer calls=%d fallback calls=%d", draft.Text, err, writerCalls, fallbackCalls)
			}
			if !tc.wantError && draft.Text != tc.text {
				t.Fatalf("character refusal changed: %#v", draft)
			}
		})
	}
}

func TestReplyBadRequestDoesNotInvokeAnotherModel(t *testing.T) {
	writerCalls, fallbackCalls := 0, 0
	router := newFakeProviderRouter().otherwise(func(payload map[string]any) fakeProviderResult {
		if payload["model"] == "writer" {
			writerCalls++
			return fakeProviderResult{Status: http.StatusBadRequest}
		}
		fallbackCalls++
		return fakeProviderResult{Text: "不应调用备用模型"}
	})
	app := &App{Provider: &ProviderClient{HTTP: &http.Client{Transport: router}}}
	config := defaultConversationReplySettings()
	writer := providerAssignment{Role: conversationReplyModelRole, EndpointID: "writer-endpoint", BaseURL: "http://controlled.invalid", ModelID: "writer", Timeout: time.Second}
	fallback := providerAssignment{Role: "generic_llm", EndpointID: "fallback-endpoint", BaseURL: "http://controlled.invalid", ModelID: "fallback", Timeout: time.Second}
	ctx := withFrozenProviderAssignment(context.Background(), "generic_llm", fallback)
	_, err := app.runReplyWithFailurePolicy(ctx, ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: writer, CorrelationID: "bad-request-no-fallback"}, &privateReplyRun{Settings: config})
	if err == nil || writerCalls != 1 || fallbackCalls != 0 {
		t.Fatalf("bad request triggered fallback: err=%v writer=%d fallback=%d", err, writerCalls, fallbackCalls)
	}
}

func TestReplyConsistencyCorrectionTransportFailureDoesNotChangeModels(t *testing.T) {
	withoutUpstreamRetryDelay(t)
	writerCalls, fallbackCalls := 0, 0
	router := newFakeProviderRouter().otherwise(func(payload map[string]any) fakeProviderResult {
		if payload["model"] == "writer" {
			writerCalls++
			if writerCalls == 1 {
				return fakeProviderResult{Text: "（发送图片）"}
			}
			return fakeProviderResult{Status: http.StatusServiceUnavailable}
		}
		fallbackCalls++
		return fakeProviderResult{Text: "不应由另一个模型重新生成"}
	})
	app := &App{Provider: &ProviderClient{HTTP: &http.Client{Transport: router}}}
	config := defaultConversationReplySettings()
	run := &privateReplyRun{Settings: config}
	writer := providerAssignment{Role: conversationReplyModelRole, EndpointID: "writer-endpoint", BaseURL: "http://controlled.invalid", ModelID: "writer", Timeout: time.Second}
	fallback := providerAssignment{Role: "generic_llm", EndpointID: "fallback-endpoint", BaseURL: "http://controlled.invalid", ModelID: "fallback", Timeout: time.Second}
	ctx := withFrozenProviderAssignment(context.Background(), "generic_llm", fallback)
	draft, err := app.runReplyWithFailurePolicy(ctx, ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: writer, CorrelationID: "failed-consistency-correction"}, run)
	code, retryable := capabilityErrorInfo(err, "", true)
	if err == nil || code != "reply_media_placeholder_invalid" || retryable || writerCalls != 1+upstreamProviderMaxRetries+1 || fallbackCalls != 0 {
		t.Fatalf("output consistency failure triggered fallback: draft=%q err=%v writer=%d fallback=%d", draft.Text, err, writerCalls, fallbackCalls)
	}
}

func TestReplyOverallDeadlineNeverInvokesFallback(t *testing.T) {
	withoutUpstreamRetryDelay(t)
	writerCalls, fallbackCalls := 0, 0
	client := &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["model"] != "writer" {
			fallbackCalls++
			return embeddingHTTPResponse(request, http.StatusOK, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"unexpected"}}]}`), nil
		}
		writerCalls++
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	app := &App{Provider: &ProviderClient{HTTP: client}}
	config := defaultConversationReplySettings()
	config.TimeoutSeconds = 5
	run := &privateReplyRun{Settings: config}
	writer := providerAssignment{Role: conversationReplyModelRole, EndpointID: "writer-endpoint", BaseURL: "http://controlled.invalid", ModelID: "writer", Timeout: time.Second}
	fallback := providerAssignment{Role: "generic_llm", EndpointID: "fallback-endpoint", BaseURL: "http://controlled.invalid", ModelID: "fallback", Timeout: time.Second}
	deadline, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	ctx := withFrozenProviderAssignment(deadline, "generic_llm", fallback)
	_, err := app.runReplyWithFailurePolicy(ctx, ConversationReplyTaskInput{Context: replyContextFixture(), Assignment: writer, CorrelationID: "reply-overall-timeout"}, run)
	if !errors.Is(err, context.DeadlineExceeded) || writerCalls == 0 || fallbackCalls != 0 {
		t.Fatalf("overall timeout triggered fallback: err=%v writer=%d fallback=%d", err, writerCalls, fallbackCalls)
	}
}

func TestReplyToolDependencyFailureIsNotModelUnavailability(t *testing.T) {
	for _, status := range []int{503, 504} {
		err := &agentRunFailure{stage: "tool", code: "persona_detail_unavailable", cause: &providerHTTPResponseError{StatusCode: status}}
		if replyErrorCode(err) != "persona_detail_unavailable" {
			t.Fatalf("tool failure became model fallback: status=%d code=%s", status, replyErrorCode(err))
		}
	}
}
