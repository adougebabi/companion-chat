package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/core"
)

func decodeRouteFailure(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", response.Body.String(), err)
	}
	return body
}

func TestReadOnlyErrorKeepsGenuineOutcomesAndMakesInternalFailuresRetryable(t *testing.T) {
	server := &Server{}
	for _, tc := range []struct {
		name        string
		status      int
		code        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"core not found on a 404 route keeps route code", 404, "fluctlight_not_found", fmt.Errorf("read: %w", core.ErrNotFound), 404, "fluctlight_not_found", ""},
		{"core not found on a 403 list route is 404", 403, "fluctlights_unavailable", core.ErrNotFound, 404, "not_found", "The requested resource was not found"},
		{"ownership refusal is 403", 404, "fluctlight_not_found", core.ErrUnauthorized, 403, "forbidden", "The current account cannot access this resource"},
		{"core 403 on a 403 route keeps route code", 403, "fluctlights_unavailable", &CoreError{Status: 403, Code: "forbidden"}, 403, "fluctlights_unavailable", ""},
		{"specific core 4xx code is preserved", 422, "relationship_edit_failed", &CoreError{Status: 409, Code: "relationship_revision_conflict", Message: "private detail"}, 409, "relationship_revision_conflict", ""},
		{"stale sentinel is a 409", 422, "foundation_revision_rollback_failed", core.ErrFoundationRevisionStale, 409, "foundation_revision_stale", ""},
		{"invalid conversation request is 422", 502, "conversation_unavailable", core.ErrConversationInvalid, 422, "conversation_request_invalid", ""},
		{"unknown read failure is 503", 403, "fluctlights_unavailable", errors.New("pgconn: connection refused"), 503, "fluctlights_temporarily_unavailable", routeFailureUnavailableMessage},
		{"core 5xx is 503", 404, "fluctlight_not_found", &CoreError{Status: 502, Code: "surface_failed", Message: "SQLSTATE secret"}, 503, "fluctlight_temporarily_unavailable", routeFailureUnavailableMessage},
		{"timeout is 503", 403, "moments_unavailable", context.DeadlineExceeded, 503, "moments_temporarily_unavailable", routeFailureUnavailableMessage},
		{"core 408 cancellation is 503", 403, "worlds_unavailable", &CoreError{Status: 408, Code: "request_cancelled"}, 503, "worlds_temporarily_unavailable", routeFailureUnavailableMessage},
		{"unknown command failure keeps command fallback", 422, "life_event_failed", errors.New("event kind is invalid"), 422, "life_event_failed", ""},
		{"command 5xx is 503", 422, "life_event_failed", &CoreError{Status: 500, Code: "x"}, 503, "life_event_temporarily_unavailable", routeFailureUnavailableMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const message = "Route message"
			if tc.wantMessage == "" {
				tc.wantMessage = message
			}
			response := httptest.NewRecorder()
			server.readOnlyError(tc.status, tc.code, message)(response, tc.err)
			body := decodeRouteFailure(t, response)
			if response.Code != tc.wantStatus || body["code"] != tc.wantCode || body["message"] != tc.wantMessage {
				t.Fatalf("got %d %v, want %d %s %q", response.Code, body, tc.wantStatus, tc.wantCode, tc.wantMessage)
			}
			if strings.Contains(response.Body.String(), "SQLSTATE") || strings.Contains(response.Body.String(), "private") || strings.Contains(response.Body.String(), "pgconn") {
				t.Fatalf("internal detail leaked: %s", response.Body.String())
			}
		})
	}
}

func TestReadErrorMakesUnknownGETFailuresRetryable(t *testing.T) {
	response := httptest.NewRecorder()
	(&Server{}).readError(422, "workflow_status_failed", "Workflow status is unavailable", "")(response, errors.New("workflow runtime is unavailable"))
	if body := decodeRouteFailure(t, response); response.Code != 503 || body["code"] != "workflow_status_temporarily_unavailable" {
		t.Fatalf("got %d %v", response.Code, body)
	}
}

type historyFailureBackend struct {
	Backend
	err error
}

func (b historyFailureBackend) DoJSON(context.Context, string, string, string, any) (map[string]any, error) {
	return nil, b.err
}

func TestConversationHistoryDistinguishesMissingFromTemporaryFailure(t *testing.T) {
	for _, tc := range []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{core.ErrNotFound, 404, "conversation_not_found"},
		{core.ErrUnauthorized, 403, "forbidden"},
		{fmt.Errorf("read Core conversation: %w", errors.New("connection reset")), 503, "history_temporarily_unavailable"},
		{&CoreError{Status: 401, Code: "unauthenticated"}, 401, "unauthenticated"},
	} {
		handler := newBrowserTestHandler(historyFailureBackend{Backend: &fakeBackend{}, err: tc.err})
		request := httptest.NewRequest(http.MethodGet, "/api/conversations/c-1/messages?beforeSequence=20", nil)
		request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session"})
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if body := decodeRouteFailure(t, response); response.Code != tc.wantStatus || body["code"] != tc.wantCode {
			t.Fatalf("%v: got %d %v", tc.err, response.Code, body)
		}
	}
}

func TestTemporarilyUnavailableCodeDerivation(t *testing.T) {
	for input, want := range map[string]string{
		"fluctlights_unavailable":       "fluctlights_temporarily_unavailable",
		"fluctlight_not_found":          "fluctlight_temporarily_unavailable",
		"provider_configuration_failed": "provider_configuration_temporarily_unavailable",
		"developing_self_read_failed":   "developing_self_temporarily_unavailable",
		"":                              "service_temporarily_unavailable",
	} {
		if got := temporarilyUnavailableCode(input); got != want {
			t.Fatalf("%q -> %q, want %q", input, got, want)
		}
	}
}

func TestBrowserErrorResponsesIncludeTraceIDsOn400And404(t *testing.T) {
	handler := newBrowserTestHandler(&fakeBackend{})

	// 404 unknown route
	req404 := httptest.NewRequest(http.MethodGet, "/api/nonexistent-probe", nil)
	req404.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session"})
	res404 := httptest.NewRecorder()
	handler.ServeHTTP(res404, req404)
	body404 := decodeRouteFailure(t, res404)
	header404 := res404.Header().Get("X-Request-Id")
	if res404.Code != http.StatusNotFound || header404 == "" || body404["request_id"] != header404 {
		t.Fatalf("404 missing trace id: status=%d header=%q body=%v", res404.Code, header404, body404)
	}

	// 400 invalid JSON / invalid request
	req400 := httptest.NewRequest(http.MethodPost, "/api/fluctlights/fl-1/foundation-revisions", strings.NewReader("{bad json"))
	req400.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session"})
	req400.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "csrf"})
	req400.Header.Set("X-CSRF-Token", "csrf")
	res400 := httptest.NewRecorder()
	handler.ServeHTTP(res400, req400)
	body400 := decodeRouteFailure(t, res400)
	header400 := res400.Header().Get("X-Request-Id")
	if res400.Code != http.StatusBadRequest || header400 == "" || body400["request_id"] != header400 {
		t.Fatalf("400 missing trace id: status=%d header=%q body=%v", res400.Code, header400, body400)
	}
}
