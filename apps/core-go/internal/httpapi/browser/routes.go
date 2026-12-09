package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/instant"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const initializationDescriptionMaxBytes = 60000

// Options is the transport-only composition for the public browser API. It
// never receives a database, cache, object-store or workflow dependency.
type Options struct {
	Backend       Backend
	TrustedOrigin string
	SecureCookies bool
}

type Server struct {
	backend       Backend
	trustedOrigin string
	secureCookies bool
}

func New(options Options) *Server {
	if options.Backend == nil {
		panic("browser backend is required")
	}
	secure := options.SecureCookies
	if !secure && !strings.Contains(options.TrustedOrigin, "http://") {
		secure = true
	}
	return &Server{
		backend:       options.Backend,
		trustedOrigin: normalizeOrigin(options.TrustedOrigin),
		secureCookies: secure,
	}
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		corsHeaders(response, request, s.trustedOrigin)
		wrapped := &commonResponseWriter{ResponseWriter: response, secure: s.secureCookies, request: request, requestID: resolveRequestID(request)}
		if request.Method == http.MethodOptions {
			optionsResponse(wrapped, request, s.trustedOrigin)
			return
		}
		s.route(wrapped, request)
	})
}

func (s *Server) route(response http.ResponseWriter, request *http.Request) {
	path := request.URL.Path

	if path == "/health/live" {
		if !method(response, request, http.MethodGet) {
			return
		}
		writeJSON(response, http.StatusOK, liveHealth())
		return
	}
	if path == "/health/ready" {
		if !method(response, request, http.MethodGet) {
			return
		}
		if !isReady(request.Context(), s.backend.Health) {
			writeJSON(response, http.StatusServiceUnavailable, unavailableHealth())
			return
		}
		writeJSON(response, http.StatusOK, readyHealth())
		return
	}
	if path == "/api/platform/ping" {
		if !method(response, request, http.MethodGet) {
			return
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodGet, "/internal/platform/ping", "", nil)
		if err != nil {
			writeError(response, http.StatusBadGateway, "core_unavailable", "Core platform is unavailable")
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	}

	// Authentication has a small number of anonymous endpoints.
	if path == "/auth/session" {
		if !method(response, request, http.MethodGet) {
			return
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodGet, "/internal/auth/session", cookieValue(request, sessionCookieName), nil)
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			// A database/transport failure is not proof that the session was
			// revoked. Preserve the credential so recovery can recheck it.
			writeError(response, http.StatusServiceUnavailable, "session_service_unavailable", "Session service is unavailable; retry when the service recovers")
			return
		}
		if !truthy(value["authenticated"]) {
			clearSessionCookie(response, s.secureCookies)
			writeJSON(response, http.StatusUnauthorized, map[string]any{"authenticated": false})
			return
		}
		sessionResponse := map[string]any{"authenticated": true}
		if actorID := value["actor_id"]; actorID != nil {
			sessionResponse["actorId"] = actorID
		}
		writeJSON(response, http.StatusOK, sessionResponse)
		return
	}
	if path == "/auth/setup-status" {
		if !method(response, request, http.MethodGet) {
			return
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodGet, "/internal/auth/setup-status", "", nil)
		if err != nil {
			writeError(response, http.StatusBadGateway, "core_unavailable", "Core authentication is unavailable")
			return
		}
		writeJSON(response, http.StatusOK, map[string]any{"setupAvailable": truthy(value["setup_available"])})
		return
	}
	if path == "/auth/login" || path == "/auth/setup" {
		if !method(response, request, http.MethodPost) {
			return
		}
		body, ok := readBody(response, request)
		if !ok || !validatePassword(body["password"]) || (path == "/auth/setup" && !validateString(body["setupToken"], 16, 1<<20)) {
			if ok {
				writeError(response, http.StatusBadRequest, "invalid_request", "Request validation failed")
			}
			return
		}
		if !mutationGuard(response, request, s.trustedOrigin) {
			return
		}
		coreBody := map[string]any{"password": body["password"]}
		endpoint := "/internal/auth/login"
		if path == "/auth/setup" {
			endpoint = "/internal/auth/setup"
			coreBody["setup_token"] = body["setupToken"]
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodPost, endpoint, "", coreBody)
		if err != nil {
			writeJSON(response, http.StatusUnauthorized, map[string]any{"authenticated": false})
			return
		}
		sessionToken := stringValue(value["session_token"])
		if sessionToken == "" || !truthy(value["authenticated"]) {
			writeJSON(response, http.StatusUnauthorized, map[string]any{"authenticated": false})
			return
		}
		setSessionCookie(response, sessionToken, s.secureCookies)
		setCSRFCookie(response, newCSRFToken(), s.secureCookies)
		authenticated := map[string]any{"authenticated": true}
		if actorID := value["actor_id"]; actorID != nil {
			authenticated["actorId"] = actorID
		}
		writeJSON(response, http.StatusOK, authenticated)
		return
	}
	if path == "/auth/logout" || path == "/auth/revoke-all" || path == "/auth/password" {
		if !method(response, request, http.MethodPost) {
			return
		}
		var passwordBody map[string]any
		if path == "/auth/password" {
			var valid bool
			passwordBody, valid = readBody(response, request)
			if !valid || !validatePassword(passwordBody["password"]) {
				if valid {
					writeError(response, http.StatusBadRequest, "invalid_request", "Request validation failed")
				}
				return
			}
		}
		if !mutationGuard(response, request, s.trustedOrigin) {
			return
		}
		session := cookieValue(request, sessionCookieName)
		if path != "/auth/logout" && session == "" {
			writeError(response, http.StatusUnauthorized, "unauthenticated", "Authentication is required")
			return
		}
		if path == "/auth/password" {
			if _, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/auth/reset-password", session, map[string]any{"password": passwordBody["password"]}); err != nil {
				writeError(response, http.StatusForbidden, "password_change_failed", "Password could not be changed")
				return
			}
			clearSessionCookie(response, s.secureCookies)
			setCSRFCookie(response, newCSRFToken(), s.secureCookies)
			response.WriteHeader(http.StatusNoContent)
			return
		}
		if session != "" {
			endpoint := "/internal/auth/revoke-current"
			failureCode, failureMessage := "logout_failed", "Session could not be revoked"
			if path == "/auth/revoke-all" {
				endpoint, failureCode, failureMessage = "/internal/auth/revoke-all", "revoke_failed", "Session revocation failed"
			}
			if _, err := s.backend.DoJSON(request.Context(), http.MethodPost, endpoint, session, nil); err != nil {
				if path == "/auth/logout" {
					clearSessionCookie(response, s.secureCookies)
					setCSRFCookie(response, newCSRFToken(), s.secureCookies)
					response.WriteHeader(http.StatusNoContent)
					return
				}
				writeError(response, http.StatusForbidden, failureCode, failureMessage)
				return
			}
		}
		clearSessionCookie(response, s.secureCookies)
		setCSRFCookie(response, newCSRFToken(), s.secureCookies)
		response.WriteHeader(http.StatusNoContent)
		return
	}

	// The remaining browser API requires a resolved opaque session.
	if strings.HasPrefix(path, "/api/") {
		s.routeAPI(response, request)
		return
	}
	writeError(response, http.StatusNotFound, "not_found", "Route not found")
}

func (s *Server) routeAPI(response http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/api/diagnostic-export" && request.Method == http.MethodGet {
		s.diagnosticStreamExport(response, request)
		return
	}
	if s.routeSurface(response, request) {
		return
	}
	if s.routeGoals(response, request) {
		return
	}
	path := request.URL.Path
	if s.conversationRoutes(response, request) {
		return
	}
	if s.memoryRoutes(response, request) {
		return
	}
	methodName := request.Method

	if conversationID, ok := match(path, "/api/conversations/:conversationId/turn"); ok {
		if methodName != http.MethodPost {
			methodNotAllowed(response, http.MethodPost)
			return
		}
		body, valid := s.mutationBody(response, request, validateConversationTurn)
		if !valid {
			return
		}
		session := cookieValue(request, sessionCookieName)
		mapped := map[string]any{
			"text":            body["text"],
			"fluctlight_id":   body["fluctlightId"],
			"attachment_refs": stringArray(body["attachmentRefs"]),
			"idempotency_key": body["idempotencyKey"],
		}
		if value, exists := body["senderActorId"]; exists {
			mapped["sender_actor_id"] = value
		}
		if value, exists := body["turnId"]; exists {
			mapped["turn_id"] = value
		}
		for source, target := range map[string]string{"senderTimezone": "sender_timezone", "senderUtcOffsetMinutes": "sender_utc_offset_minutes", "senderSentAt": "sender_sent_at"} {
			if value, exists := body[source]; exists {
				mapped[target] = value
			}
		}
		if err := s.streamTurn(request.Context(), session, conversationID, mapped, response); err != nil {
			if request.Context().Err() != nil {
				return
			}
			s.conversationTurnError(response, err)
		}
		return
	}
	if conversationID, turnID, ok := match2(path, "/api/conversations/:conversationId/turn/:turnId/cancel"); ok {
		if methodName != http.MethodPost {
			methodNotAllowed(response, http.MethodPost)
			return
		}
		session, valid := s.requireForMethod(response, request, http.MethodPost)
		if !valid {
			return
		}
		_, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/conversations/"+escape(conversationID)+"/turn/"+escape(turnID)+"/cancel", session, map[string]any{})
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			var coreErr *CoreError
			if errors.As(err, &coreErr) && coreErr.Status == http.StatusNotFound {
				writeError(response, http.StatusNotFound, "conversation_turn_not_found", "Conversation turn is unavailable")
				return
			}
			writeError(response, http.StatusBadGateway, "conversation_cancel_failed", "Conversation cancellation could not be completed")
			return
		}
		response.WriteHeader(http.StatusNoContent)
		return
	}
	if conversationID, turnID, ok := match2(path, "/api/conversations/:conversationId/turn/:turnId/retry-reply"); ok {
		if methodName != http.MethodPost {
			methodNotAllowed(response, http.MethodPost)
			return
		}
		session, valid := s.requireForMethod(response, request, http.MethodPost)
		if !valid {
			return
		}
		_, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/conversations/"+escape(conversationID)+"/turn/"+escape(turnID)+"/retry-reply", session, map[string]any{})
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			var coreErr *CoreError
			if errors.As(err, &coreErr) && coreErr.Status == http.StatusNotFound {
				writeError(response, http.StatusNotFound, "conversation_turn_not_found", "Conversation turn is unavailable")
			} else if errors.As(err, &coreErr) && coreErr.Status == http.StatusConflict {
				writeError(response, http.StatusConflict, "conversation_reply_retry_unavailable", "Reply recovery is no longer available for this turn")
			} else {
				writeError(response, http.StatusBadGateway, "conversation_reply_retry_failed", "Reply recovery could not be scheduled")
			}
			return
		}
		response.WriteHeader(http.StatusNoContent)
		return
	}

	// Authenticated read-only routes.
	if path == "/api/settings" && methodName == http.MethodGet {
		s.callMap(response, request, "/internal/settings", http.MethodGet, nil, s.configurationError, func(value map[string]any) any { return mapSettings(value) })
		return
	}
	if path == "/api/capability-requests" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/capability-requests", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "capability_requests_unavailable", "Capability requests are unavailable"), func(value any) any { return browserCapabilityRequests(value) })
		return
	}
	if path == "/api/providers/endpoints" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/providers/endpoints", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "provider_configuration_failed", "Provider endpoints are unavailable"), nil)
		return
	}
	if path == "/api/providers" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/providers", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "provider_configuration_failed", "Provider configuration is unavailable"), nil)
		return
	}
	if path == "/api/fluctlights" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/fluctlights", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "fluctlights_unavailable", "Fluctlights are unavailable"), nil)
		return
	}
	if worldID, ok := match(path, "/api/worlds/:worldId"); ok && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/worlds/"+escape(worldID), http.MethodGet, nil, s.readOnlyError(http.StatusNotFound, "world_not_found", "World is unavailable"), nil)
		return
	}
	if path == "/api/worlds" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/worlds", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "worlds_unavailable", "Worlds are unavailable"), nil)
		return
	}
	if path == "/api/actor-groups" && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/actor-groups", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "actor_groups_unavailable", "Actor groups are unavailable"), nil)
		return
	}
	if path == "/api/moments" && methodName == http.MethodGet {
		includeHidden := request.URL.Query().Get("includeHidden") == "true"
		s.callAny(response, request, "/internal/moments?include_hidden="+strconv.FormatBool(includeHidden), http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "moments_unavailable", "Moments are unavailable"), nil)
		return
	}
	if path == "/api/diagnostics" && methodName == http.MethodGet {
		s.diagnostics(response, request)
		return
	}
	if (path == "/api/diagnostics/system-one-decisions" || path == "/api/diagnostics/kev-decisions") && methodName == http.MethodGet {
		query := url.Values{}
		for _, key := range []string{"actor_self", "actor_user", "agent", "decision_point", "id", "request_id", "policy_outcome", "call_status", "application_status", "correlation_id", "run_id", "from", "to", "limit", "cursor"} {
			value := request.URL.Query().Get(key)
			if len(value) > 8192 {
				writeError(response, http.StatusBadRequest, "diagnostics_filter_invalid", "Invalid filter")
				return
			}
			if value != "" {
				query.Set(key, value)
			}
		}
		s.callAny(response, request, "/internal/diagnostics/system-one-decisions?"+query.Encode(), http.MethodGet, nil, s.surfaceStatusError(http.StatusForbidden, "system_one_diagnostics_unavailable", "System One diagnostics are unavailable"), nil)
		return
	}
	if path == "/api/settings/vision/test" && methodName == http.MethodPost {
		_, ok := s.mutationBody(response, request, func(value map[string]any) bool { return len(value) == 0 })
		if !ok {
			return
		}
		s.callAny(response, request, "/internal/settings/vision/test", http.MethodPost, map[string]any{}, s.readOnlyError(http.StatusForbidden, "vision_test_failed", "Vision test failed"), nil)
		return
	}
	if (path == "/api/settings/system-one/test-connection" || path == "/api/settings/kev/test-connection") && methodName == http.MethodPost {
		_, ok := s.mutationBody(response, request, func(value map[string]any) bool { return len(value) == 0 })
		if !ok {
			return
		}
		s.callAny(response, request, "/internal/settings/system-one/test-connection", http.MethodPost, map[string]any{}, s.readOnlyError(http.StatusForbidden, "system_one_connection_failed", "System One connection test failed"), nil)
		return
	}
	if path == "/api/diagnostics/lifecycle" && methodName == http.MethodGet {
		s.diagnosticLifecycle(response, request)
		return
	}
	if path == "/api/diagnostics/model-runs" && methodName == http.MethodGet {
		s.diagnosticModelRuns(response, request)
		return
	}
	if path == "/api/diagnostics/agent-runs" && methodName == http.MethodGet {
		s.diagnosticAgentRuns(response, request)
		return
	}
	if path == "/api/diagnostics/media-prompts" && methodName == http.MethodGet {
		s.diagnosticMediaPrompts(response, request)
		return
	}
	if path == "/api/diagnostics/export" && methodName == http.MethodGet {
		s.diagnosticsExport(response, request)
		return
	}
	if path == "/api/diagnostics/workflows" && methodName == http.MethodGet {
		session, ok := s.requireSession(response, request)
		if !ok {
			return
		}
		query := request.URL.Query().Get("query")
		value, err := s.backend.DoAny(request.Context(), http.MethodGet, "/internal/diagnostics/workflows?query="+url.QueryEscape(query), session, nil)
		if err != nil {
			writeError(response, http.StatusBadGateway, "workflow_runtime_unavailable", "Workflow runtime is unavailable")
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	}
	if path == "/api/diagnostics" && methodName == http.MethodDelete {
		s.clearDiagnostics(response, request)
		return
	}

	// Provider and conversation collection operations.
	if path == "/api/providers/endpoints" && methodName == http.MethodPut {
		body, ok := s.mutationBody(response, request, validateProviderEndpoint)
		if !ok {
			return
		}
		mapped := map[string]any{"endpoint_id": body["endpointId"], "kind": body["kind"], "base_url": body["baseUrl"], "secret_purpose": body["secretPurpose"], "expected_versions": body["expectedVersions"], "idempotency_key": body["idempotencyKey"]}
		if secrets, present := body["secrets"]; present {
			mapped["secrets"] = secrets
		}
		if clear, present := body["clearSecrets"]; present {
			mapped["clear_secrets"] = clear
		}
		s.callNoContent(response, request, "/internal/providers/endpoints", http.MethodPut, mapped, 403, "provider_configuration_failed", "Provider configuration failed")
		return
	}
	if endpointID, ok := match(path, "/api/providers/endpoints/:endpointId/models"); ok && methodName == http.MethodGet {
		if !validateString(endpointID, 1, 128) {
			writeError(response, http.StatusBadRequest, "invalid_request", "Request validation failed")
			return
		}
		session, valid := s.requireSession(response, request)
		if !valid {
			return
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodGet, "/internal/providers/endpoints/"+escape(endpointID)+"/models", session, nil)
		if err != nil {
			writeError(response, http.StatusUnprocessableEntity, "provider_models_unavailable", "Provider models are unavailable")
			return
		}
		writeJSON(response, http.StatusOK, map[string]any{"endpointId": value["endpoint_id"], "models": value["models"]})
		return
	}
	if path == "/api/providers/roles" && methodName == http.MethodPut {
		body, ok := s.mutationBody(response, request, validateModelRole)
		if !ok {
			return
		}
		session, valid := s.requireSession(response, request)
		if !valid {
			return
		}
		corePayload := map[string]any{
			"expected_versions": body["expectedVersions"], "idempotency_key": body["idempotencyKey"],
			"role":            body["role"],
			"endpoint_id":     body["endpointId"],
			"model_id":        body["modelId"],
			"timeout_seconds": body["timeoutSeconds"],
		}
		if body["clearOverride"] == true {
			corePayload["clear_override"] = true
		}
		if value, present := body["temperature"]; present {
			corePayload["temperature"] = value
		}
		if value, present := body["topP"]; present {
			corePayload["top_p"] = value
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodPut, "/internal/providers/roles", session, corePayload)
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			providerRoleError(response, err)
			return
		}
		writeJSON(response, http.StatusOK, browserProviderPreflight(value))
		return
	}
	if path == "/api/settings" && methodName == http.MethodPut {
		body, ok := s.mutationBody(response, request, validateSettings)
		if !ok {
			return
		}
		mapped := map[string]any{"values": objectValue(body["values"]), "secrets": objectValue(body["secrets"]), "clear_secrets": stringArray(body["clearSecrets"]), "expected_versions": body["expectedVersions"], "idempotency_key": body["idempotencyKey"]}
		s.callMap(response, request, "/internal/settings", http.MethodPut, mapped, s.configurationError, func(value map[string]any) any { return mapSettings(value) })
		return
	}
	if path == "/api/conversations" && methodName == http.MethodPost {
		body, ok := s.mutationBody(response, request, validateConversationCreate)
		if !ok {
			return
		}
		mapped := map[string]any{"participant_actor_ids": body["participantActorIds"]}
		if _, exists := body["title"]; exists {
			mapped["title"] = body["title"]
		}
		s.callMap(response, request, "/internal/conversations", http.MethodPost, mapped, s.readOnlyError(http.StatusBadGateway, "conversation_unavailable", "Conversation is unavailable"), func(value map[string]any) any {
			page := browserPage(value)
			if conversation, ok := page["conversation"].(map[string]any); ok {
				if id := stringValue(conversation["id"]); id != "" {
					conversation["segment_id"] = id
					conversation["started_at"] = conversation["createdAt"]
				}
			}
			// Creating a conversation does not rewrite long-term memory, relationships, or life facts.
			page["long_term_revision_unchanged"] = true
			return page
		})
		return
	}
	if path == "/api/fluctlights" && methodName == http.MethodPost {
		body, ok := s.mutationBody(response, request, validateFluctlightCreate)
		if !ok {
			return
		}
		s.callMap(response, request, "/internal/fluctlights", http.MethodPost, body, s.readOnlyError(http.StatusConflict, "fluctlight_create_failed", "Fluctlight could not be created"), nil)
		return
	}
	if path == "/api/fluctlight-creations/analysis" && methodName == http.MethodPost {
		body, ok := s.mutationBody(response, request, validCreationAnalysisInput)
		if !ok {
			return
		}
		descriptionText, _ := body["description"].(string)
		if strings.TrimSpace(descriptionText) == "" {
			if _, hasCore := body["core_persona"]; hasCore {
				if encoded, err := json.Marshal(body); err == nil {
					descriptionText = string(encoded)
				}
			} else if rawJSON := object(body["json"]); len(rawJSON) > 0 {
				if encoded, err := json.Marshal(rawJSON); err == nil {
					descriptionText = string(encoded)
				}
			}
		}
		if body["resourceId"] == nil && !validateInitializationDescription(descriptionText) {
			writeError(response, http.StatusRequestEntityTooLarge, "initialization_description_too_large", "Description exceeds the 60000-byte UTF-8 limit")
			return
		}
		session, valid := s.requireSession(response, request)
		if !valid {
			return
		}
		mapped := map[string]any{"description": descriptionText}
		if body["resourceId"] != nil {
			mapped = map[string]any{"resource_id": body["resourceId"], "resource_version": body["resourceVersion"]}
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/fluctlight-creations/analysis", session, mapped)
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			s.creationError(response, err, "analysis")
			return
		}
		response.Header().Set("Cache-Control", "private, no-store")
		writeJSON(response, http.StatusOK, value)
		return
	}
	if path == "/api/fluctlight-creations/activate" && methodName == http.MethodPost {
		body, ok := s.mutationBody(response, request, validateActivation)
		if !ok {
			return
		}
		session, valid := s.requireSession(response, request)
		if !valid {
			return
		}
		mapped := map[string]any{"request_id": body["requestId"], "initialization_mode": body["initializationMode"], "schema_version": body["schemaVersion"], "name": body["name"], "core_persona": body["corePersona"], "developing_self": body["developingSelf"], "extensions": body["extensions"]}
		if timezone, exists := body["initializationTimezone"]; exists {
			mapped["initialization_timezone"] = timezone
		}
		if analysisID, exists := body["analysisId"]; exists {
			mapped["analysis_id"] = analysisID
		}
		if worldID, exists := body["worldId"]; exists {
			mapped["world_id"] = worldID
		}
		if body["useDefaultWorld"] == true {
			mapped["use_default_world"] = true
		}
		if resourceID, exists := body["worldResourceId"]; exists {
			mapped["world_resource_id"] = resourceID
			mapped["world_resource_version"] = body["worldResourceVersion"]
		}
		if actorUser, exists := body["actorUser"]; exists {
			mapped["actor_user"] = actorUser
		}
		for from, to := range map[string]string{"initialGoals": "initial_goals", "initialIntentions": "initial_intentions", "initialRelationships": "initial_relationships"} {
			if value, exists := body[from]; exists {
				mapped[to] = value
			}
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/fluctlight-creations/activate", session, mapped)
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			s.creationError(response, err, "activation")
			return
		}
		writeJSON(response, http.StatusOK, value)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/developing-self"); ok && methodName == http.MethodGet {
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/developing-self", http.MethodGet, nil, s.readError(http.StatusUnprocessableEntity, "developing_self_read_failed", "Developing Self could not be loaded", ""), nil)
		return
	}
	if fluctlightID, claimID, action, ok := developingSelfAction(path); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, func(value map[string]any) bool {
			return validateRevisionReason(value)
		})
		if !valid {
			return
		}
		mapped := map[string]any{"expected_revision": body["expectedRevision"], "reason": body["reason"]}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/developing-self/"+escape(claimID)+"/"+action, http.MethodPost, mapped, s.readOnlyError(http.StatusUnprocessableEntity, "developing_self_"+action+"_failed", "Developing Self claim governance failed"), nil)
		return
	}

	// Actor group, Fluctlight, Moment, Memory, Relationship, Life World and
	// Workflow routes are all explicit below.  Each handler keeps its own
	// request mapping and stable error table.
	if path == "/api/actor-groups" && methodName == http.MethodPost {
		body, ok := s.mutationBody(response, request, func(value map[string]any) bool { return validateString(value["name"], 1, 128) })
		if !ok {
			return
		}
		s.callMap(response, request, "/internal/actor-groups", http.MethodPost, map[string]any{"name": body["name"]}, s.readOnlyError(http.StatusUnprocessableEntity, "actor_group_create_failed", "Actor group could not be created"), nil)
		return
	}
	if groupID, ok := match(path, "/api/actor-groups/:groupId/members"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, func(value map[string]any) bool { return validateString(value["actorId"], 1, 128) })
		if !valid {
			return
		}
		session, ok := s.requireForMethod(response, request, http.MethodPost)
		if !ok {
			return
		}
		_, err := s.backend.DoJSON(request.Context(), http.MethodPost, "/internal/actor-groups/"+escape(groupID)+"/members", session, map[string]any{"actor_id": body["actorId"]})
		if err != nil {
			var coreErr *CoreError
			if errors.As(err, &coreErr) && coreErr.Code == "retired_actor_group_forbidden" {
				writeError(response, http.StatusUnprocessableEntity, "retired_actor_group_forbidden", "A retired character cannot be placed in an ordinary group")
				return
			}
			writeError(response, http.StatusUnprocessableEntity, "actor_group_assign_failed", "Actor could not be assigned")
			return
		}
		response.WriteHeader(http.StatusNoContent)
		return
	}
	if groupID, actorID, ok := match2(path, "/api/actor-groups/:groupId/members/:actorId"); ok && methodName == http.MethodDelete {
		s.callNoContent(response, request, "/internal/actor-groups/"+escape(groupID)+"/members/"+escape(actorID), http.MethodDelete, nil, 422, "actor_group_remove_failed", "Actor could not be removed")
		return
	}

	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId"); ok && methodName == http.MethodGet {
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID), http.MethodGet, nil, s.readOnlyError(http.StatusNotFound, "fluctlight_not_found", "Fluctlight is unavailable"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/conversation"); ok && methodName == http.MethodGet {
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/conversation", http.MethodGet, nil, s.readOnlyError(http.StatusNotFound, "fluctlight_conversation_unavailable", "Fluctlight conversation is unavailable"), func(value map[string]any) any { return browserPage(value) })
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/moments"); ok && methodName == http.MethodGet {
		includeHidden := request.URL.Query().Get("includeHidden") == "true"
		s.callAny(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/moments?include_hidden="+strconv.FormatBool(includeHidden), http.MethodGet, nil, s.readOnlyError(http.StatusNotFound, "fluctlight_moments_unavailable", "Fluctlight Moments are unavailable"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/goal-set"); ok && (methodName == http.MethodGet || methodName == http.MethodPut) {
		var mapped map[string]any
		if methodName == http.MethodPut {
			body, valid := readBody(response, request)
			if !valid {
				return
			}
			mapped = map[string]any{"expected_version": body["expectedVersion"], "expected_facts_revision": body["expectedFactsRevision"], "idempotency_key": body["idempotencyKey"], "reason": body["reason"]}
			for browserKey, coreKey := range map[string]string{"autoPlanningEnabled": "auto_planning_enabled", "orderingMode": "ordering_mode", "maxActiveGoals": "max_active_goals", "order": "order", "changes": "changes", "dependencies": "dependencies", "recoveryPolicy": "recovery_policy", "sourceReviews": "source_reviews", "reviewedGoalIds": "reviewed_goal_ids"} {
				if v, exists := body[browserKey]; exists {
					mapped[coreKey] = v
				}
			}
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/goal-set", methodName, mapped, goalRouteError, nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/goal-planning"); ok && (methodName == http.MethodGet || methodName == http.MethodPost) {
		var body map[string]any
		if methodName == http.MethodPost {
			v, valid := readBody(response, request)
			if !valid {
				return
			}
			body = map[string]any{"idempotency_key": v["idempotencyKey"]}
		}
		s.callAny(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/goal-planning", methodName, body, s.readOnlyError(422, "goal_planning_failed", "规划请求未提交"), nil)
		return
	}
	if fluctlightID, actorID, ok := match2(path, "/api/fluctlights/:fluctlightId/actor-context/:actorId"); ok && (methodName == http.MethodGet || methodName == http.MethodPut) {
		var mapped map[string]any
		if methodName == http.MethodPut {
			v, valid := s.mutationBody(response, request, validateActorContextUpdate)
			if !valid {
				return
			}
			mapped = map[string]any{"background": v["background"], "expected_context_version": v["expectedContextVersion"], "idempotency_key": v["idempotencyKey"], "reason": v["reason"], "operation": v["operation"]}
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/actor-context/"+escape(actorID), methodName, mapped, actorContextRouteError, nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/actor-user-background"); ok && methodName == http.MethodPut {
		body, valid := s.mutationBody(response, request, validateActorUserBackgroundUpdate)
		if !valid {
			return
		}
		mapped := map[string]any{"background": body["background"], "operation": body["operation"], "reason": body["reason"], "idempotency_key": body["idempotencyKey"], "expected_current_facts_revision": body["expectedCurrentFactsRevision"]}
		response.Header().Set("Cache-Control", "no-store, private")
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/actor-user-background", http.MethodPut, mapped, actorContextRouteError, nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/detail"); ok && methodName == http.MethodGet {
		response.Header().Set("Cache-Control", "no-store, private")
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/detail", http.MethodGet, nil, s.readOnlyError(http.StatusNotFound, "fluctlight_not_found", "Fluctlight detail is unavailable"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/wardrobe"); ok && methodName == http.MethodGet {
		cursor := request.URL.Query().Get("cursor")
		if len(cursor) > 128 {
			writeError(response, http.StatusBadRequest, "wardrobe_cursor_invalid", "衣橱分页参数无效，请刷新后重试")
			return
		}
		response.Header().Set("Cache-Control", "no-store, private")
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/wardrobe?cursor="+url.QueryEscape(cursor), http.MethodGet, nil, wardrobeRouteError(http.StatusNotFound, "wardrobe_unavailable", "暂时无法读取衣橱，请稍后重试"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/wardrobe/items"); ok && methodName == http.MethodPost {
		body, ok := readBody(response, request)
		if !ok {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/wardrobe/items", http.MethodPost, body, wardrobeRouteError(422, "wardrobe_add_failed", "衣橱物品添加失败，请稍后重试"), nil)
		return
	}
	if fluctlightID, itemID, ok := match2(path, "/api/fluctlights/:fluctlightId/wardrobe/items/:itemId"); ok && methodName == http.MethodPut {
		body, ok := readBody(response, request)
		if !ok {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/wardrobe/items/"+escape(itemID), http.MethodPut, body, wardrobeRouteError(422, "wardrobe_update_failed", "衣橱物品更新失败，请稍后重试"), nil)
		return
	}
	if fluctlightID, itemID, ok := match2(path, "/api/fluctlights/:fluctlightId/wardrobe/items/:itemId"); ok && methodName == http.MethodDelete {
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/wardrobe/items/"+escape(itemID), http.MethodDelete, nil, wardrobeRouteError(422, "wardrobe_delete_failed", "衣橱物品删除失败，请稍后重试"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/wake-up"); ok && methodName == http.MethodPost {
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/wake-up", http.MethodPost, map[string]any{}, s.readOnlyError(http.StatusUnprocessableEntity, "wake_up_trigger_failed", "Wake-up could not be triggered"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/autonomy-actions"); ok && methodName == http.MethodGet {
		s.callAny(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/autonomy-actions", http.MethodGet, nil, s.readOnlyError(http.StatusForbidden, "autonomy_actions_unavailable", "Autonomy actions are unavailable"), nil)
		return
	}
	if requestID, ok := match(path, "/api/capability-requests/:requestId/review"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateCapabilityRequestReview)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/capability-requests/"+escape(requestID)+"/review", http.MethodPost, map[string]any{"status": body["status"], "note": body["note"], "capability_version": body["capabilityVersion"], "expected_revision": body["expectedRevision"], "idempotency_key": body["idempotencyKey"]}, s.readOnlyError(http.StatusUnprocessableEntity, "capability_request_review_failed", "Capability request could not be reviewed"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/status"); ok && methodName == http.MethodPut {
		body, valid := s.mutationBody(response, request, validateFluctlightStatus)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/status", http.MethodPut, map[string]any{"status": body["status"], "expected_revision": body["expectedRevision"], "reason": body["reason"]}, s.readOnlyError(422, "fluctlight_status_failed", "Fluctlight status could not be changed"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/retire"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateRevisionReason)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/retire", http.MethodPost, map[string]any{"expected_revision": body["expectedRevision"], "reason": body["reason"]}, s.readOnlyError(422, "fluctlight_retire_failed", "Fluctlight could not be retired"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/moments/read"); ok && methodName == http.MethodPost {
		s.callNoContent(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/moments/read", http.MethodPost, map[string]any{}, 422, "moment_read_failed", "Moments could not be marked read")
		return
	}

	// Foundation revisions, memories and relationship rollback.
	if fid, ok := match(path, "/api/fluctlights/:fluctlightId/persona-preparation/recover"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, func(value map[string]any) bool {
			return onlyKeys(value, "expectedRevision", "idempotencyKey") && validateInteger(value["expectedRevision"], 0) && validateString(value["idempotencyKey"], 1, 256)
		})
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fid)+"/persona-preparation/recover", http.MethodPost, map[string]any{"expected_revision": body["expectedRevision"], "idempotency_key": body["idempotencyKey"]}, s.surfaceStatusError(422, "persona_preparation_failed", "人格资料整理暂未恢复"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/foundation-revisions"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateFoundationRevision)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/foundation-revisions", http.MethodPost, map[string]any{"changes": body["changes"], "expected_revision": body["expectedRevision"], "reason": body["reason"], "idempotency_key": body["idempotencyKey"]}, s.surfaceStatusError(422, "foundation_revision_failed", "Foundation revision could not be proposed"), nil)
		return
	}
	if fluctlightID, revisionID, action, ok := foundationAction(path); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateRevisionReason)
		if !valid {
			return
		}
		endpoint := "/internal/fluctlights/" + escape(fluctlightID) + "/foundation-revisions/" + escape(revisionID) + "/" + action
		code, message := "foundation_revision_"+action+"_failed", "Foundation revision could not be "+action+"ed"
		s.callMap(response, request, endpoint, http.MethodPost, map[string]any{"expected_revision": body["expectedRevision"], "reason": body["reason"]}, s.readOnlyError(422, code, message), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/foundation-revisions/rollback"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateFoundationRollback)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/foundation-revisions/rollback", http.MethodPost, map[string]any{"target_revision": body["targetRevision"], "expected_revision": body["expectedRevision"], "reason": body["reason"]}, s.readOnlyError(422, "foundation_revision_rollback_failed", "Foundation revision could not be rolled back"), nil)
		return
	}
	if memoryID, ok := match(path, "/api/memories/:memoryId"); ok && methodName == http.MethodPut {
		body, valid := s.mutationBody(response, request, validateMemoryRevision)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/memories/"+escape(memoryID), http.MethodPut, map[string]any{"expected_revision": body["expectedRevision"], "content": body["content"], "evidence_refs": body["evidenceRefs"]}, conversationRouteError(502, "memory_revision_failed", "Memory could not be revised"), nil)
		return
	}
	if memoryID, ok := match(path, "/api/memories/:memoryId/forget"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateMemoryForget)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/memories/"+escape(memoryID)+"/forget", http.MethodPost, map[string]any{"expected_revision": body["expectedRevision"], "evidence_refs": body["evidenceRefs"]}, conversationRouteError(502, "memory_forget_failed", "Memory could not be forgotten"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/relationships/rollback"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateRelationshipRollback)
		if !valid {
			return
		}
		mapped := map[string]any{"target_actor_id": body["targetActorId"], "target_revision": body["targetRevision"], "expected_revision": body["expectedRevision"], "evidence_refs": body["evidenceRefs"]}
		if profileID, exists := body["profileId"]; exists {
			mapped["profile_id"] = profileID
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/relationships/rollback", http.MethodPost, mapped, s.readOnlyError(422, "relationship_rollback_failed", "Relationship could not be rolled back"), nil)
		return
	}
	if fluctlightID, targetActorID, ok := match2(path, "/api/fluctlights/:fluctlightId/relationships/:targetActorId"); ok && methodName == http.MethodPut {
		body, valid := s.mutationBody(response, request, validateRelationshipEdit)
		if !valid {
			return
		}
		mapped := map[string]any{
			"expected_revision": body["expectedRevision"],
			"evidence_refs":     body["evidenceRefs"],
			"reason":            body["reason"],
		}
		if profileID, exists := body["profileId"]; exists {
			mapped["profile_id"] = profileID
		}
		for from, to := range map[string]string{"role": "role", "metrics": "metrics", "trend": "trend", "summary": "summary", "emotionalAssociation": "emotional_association"} {
			if value, exists := body[from]; exists {
				mapped[to] = value
			}
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/relationships/"+escape(targetActorID), http.MethodPut, mapped, s.readOnlyError(422, "relationship_edit_failed", "Relationship could not be edited"), nil)
		return
	}

	// Life-world and autonomy operations.
	if actionID, ok := match(path, "/api/autonomy-actions/:actionId/govern"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateAutonomyGovernance)
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/autonomy-actions/"+escape(actionID)+"/govern", http.MethodPost, body, s.readOnlyError(422, "autonomy_governance_failed", "Autonomy action could not be governed"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/events"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateLifeEvent)
		if !valid {
			return
		}
		mapped := map[string]any{
			"kind": body["kind"], "start_at": body["startAt"], "end_at": body["endAt"], "evidence_refs": body["evidenceRefs"],
			"expected_life_context_revision": body["expectedLifeContextRevision"], "idempotency_key": body["idempotencyKey"],
		}
		for from, to := range map[string]string{"scene": "scene", "activity": "activity", "location": "location", "placeId": "place_id"} {
			if value, exists := body[from]; exists {
				mapped[to] = value
			}
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/events", http.MethodPost, mapped, s.readOnlyError(422, "life_event_failed", "Life event could not be created"), nil)
		return
	}
	if fluctlightID, eventID, ok := match2(path, "/api/fluctlights/:fluctlightId/events/:eventId/cancel"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateLifeEventCancel)
		if !valid {
			return
		}
		s.callNoContent(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/events/"+escape(eventID)+"/cancel", http.MethodPost, map[string]any{
			"expected_event_revision": body["expectedEventRevision"], "expected_life_context_revision": body["expectedLifeContextRevision"], "idempotency_key": body["idempotencyKey"],
		}, 422, "life_event_cancel_failed", "Life event could not be cancelled")
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/presence"); ok && methodName == http.MethodPut {
		body, valid := s.mutationBody(response, request, validatePresence)
		if !valid {
			return
		}
		mapped := map[string]any{"expected_life_context_revision": body["expectedLifeContextRevision"], "idempotency_key": body["idempotencyKey"]}
		if value, exists := body["currentTask"]; exists {
			mapped["current_task"] = value
		}
		if value, exists := body["userPresence"]; exists {
			mapped["user_presence"] = value
		}
		if value, exists := body["expiresAt"]; exists {
			mapped["expires_at"] = value
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/presence", http.MethodPut, mapped, s.readOnlyError(422, "life_presence_failed", "Presence could not be updated"), nil)
		return
	}
	if fluctlightID, ok := match(path, "/api/fluctlights/:fluctlightId/schedules"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateSchedule)
		if !valid {
			return
		}
		items := make([]any, 0)
		for _, value := range array(body["items"]) {
			item := objectValue(value)
			mapped := map[string]any{"start_at": item["startAt"], "end_at": item["endAt"], "activity": item["activity"], "scene": item["scene"]}
			if v, exists := item["location"]; exists {
				mapped["location"] = v
			}
			if v, exists := item["placeId"]; exists {
				mapped["place_id"] = v
			}
			for from, to := range map[string]string{"itemType": "item_type", "status": "status", "priority": "priority", "flexibility": "flexibility", "interruptionCost": "interruption_cost"} {
				if v, exists := item[from]; exists {
					mapped[to] = v
				}
			}
			items = append(items, mapped)
		}
		mapped := map[string]any{
			"local_date": body["localDate"], "timezone": body["timezone"], "items": items, "evidence_refs": body["evidenceRefs"],
			"expected_revision": body["expectedRevision"], "expected_life_context_revision": body["expectedLifeContextRevision"],
			"idempotency_key": body["idempotencyKey"],
		}
		if value, exists := body["completedBefore"]; exists {
			mapped["completed_before"] = value
		}
		s.callMap(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/schedules", http.MethodPost, mapped, s.readOnlyError(422, "schedule_accept_failed", "Schedule could not be accepted"), nil)
		return
	}
	if fluctlightID, scheduleID, ok := match2(path, "/api/fluctlights/:fluctlightId/schedules/:scheduleId/cancel"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateScheduleCancel)
		if !valid {
			return
		}
		s.callNoContent(response, request, "/internal/fluctlights/"+escape(fluctlightID)+"/schedules/"+escape(scheduleID)+"/cancel", http.MethodPost, map[string]any{
			"expected_revision": body["expectedRevision"], "expected_life_context_revision": body["expectedLifeContextRevision"], "idempotency_key": body["idempotencyKey"],
		}, 422, "schedule_cancel_failed", "Schedule could not be cancelled")
		return
	}

	// Moment interactions.
	if momentID, ok := match(path, "/api/moments/:momentId/comments"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, func(value map[string]any) bool {
			if !validateString(value["text"], 1, 32000) {
				return false
			}
			key, present := value["idempotencyKey"]
			if !present {
				return true
			}
			text, isText := key.(string)
			return isText && validateString(text, 1, 256) && strings.TrimSpace(text) != ""
		})
		if !valid {
			return
		}
		payload := map[string]any{"text": body["text"]}
		if key, present := body["idempotencyKey"]; present {
			payload["idempotency_key"] = key
		}
		s.callMap(response, request, "/internal/moments/"+escape(momentID)+"/comments", http.MethodPost, payload, s.surfaceStatusError(422, "moment_comment_failed", "Moment comment could not be saved"), nil)
		return
	}
	if momentID, ok := match(path, "/api/moments/:momentId/reactions"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateReaction)
		if !valid {
			return
		}
		kind := "like"
		if value, exists := body["kind"]; exists {
			kind = stringValue(value)
		}
		s.callMap(response, request, "/internal/moments/"+escape(momentID)+"/reactions", http.MethodPost, map[string]any{"kind": kind}, s.readOnlyError(422, "moment_reaction_failed", "Moment reaction could not be saved"), nil)
		return
	}
	if momentID, action, ok := momentStatus(path); ok && methodName == http.MethodPost {
		s.callNoContent(response, request, "/internal/moments/"+escape(momentID)+"/"+action, http.MethodPost, map[string]any{}, 422, "moment_status_failed", "Moment status could not be changed")
		return
	}

	// Conversation history/read and browser page conversion.
	if conversationID, ok := match(path, "/api/conversations/:conversationId/messages"); ok && methodName == http.MethodGet {
		session, valid := s.requireSession(response, request)
		if !valid {
			return
		}
		query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), 50))}}
		if before := request.URL.Query().Get("beforeSequence"); before != "" {
			query.Set("before_sequence", before)
		}
		value, err := s.backend.DoJSON(request.Context(), http.MethodGet, "/internal/conversations/"+escape(conversationID)+"/history?"+query.Encode(), session, nil)
		if err != nil {
			if s.publicUnauthorized(response, err) {
				return
			}
			s.readError(http.StatusNotFound, "conversation_not_found", "Conversation is unavailable", "history_temporarily_unavailable")(response, err)
			return
		}
		writeJSON(response, http.StatusOK, browserPage(value))
		return
	}
	if conversationID, ok := match(path, "/api/conversations/:conversationId/read"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, validateReadPosition)
		if !valid {
			return
		}
		mapped := map[string]any{"read_sequence": body["readSequence"]}
		if value, exists := body["deliveredSequence"]; exists {
			mapped["delivered_sequence"] = value
		}
		s.callNoContent(response, request, "/internal/conversations/"+escape(conversationID)+"/read", http.MethodPost, mapped, 403, "conversation_read_failed", "Read state is unavailable")
		return
	}

	// Workflow diagnostics.
	if workflowID, action, ok := workflowRoute(path); ok {
		if methodName == http.MethodGet && (action == "status" || action == "history") {
			s.callMap(response, request, "/internal/diagnostics/workflows/"+escape(workflowID)+"/"+action, http.MethodGet, nil, s.readError(422, "workflow_"+action+"_failed", "Workflow "+action+" is unavailable", ""), nil)
			return
		}
		if methodName == http.MethodPost && (action == "pause" || action == "resume" || action == "cancel") {
			s.callNoContent(response, request, "/internal/diagnostics/workflows/"+escape(workflowID)+"/"+action, http.MethodPost, map[string]any{}, 422, "workflow_command_failed", "Workflow command failed")
			return
		}
	}
	if workflowID, ok := match(path, "/api/diagnostics/workflows/:workflowId/reset"); ok && methodName == http.MethodPost {
		body, valid := s.mutationBody(response, request, func(value map[string]any) bool { return validateInteger(value["historyPoint"], 1) })
		if !valid {
			return
		}
		s.callMap(response, request, "/internal/diagnostics/workflows/"+escape(workflowID)+"/reset", http.MethodPost, map[string]any{"history_point": body["historyPoint"]}, s.readOnlyError(422, "workflow_reset_failed", "Workflow reset failed"), nil)
		return
	}
	if workflowID, ok := match(path, "/api/diagnostics/workflows/:workflowId/restart"); ok && methodName == http.MethodPost {
		s.callMap(response, request, "/internal/diagnostics/workflows/"+escape(workflowID)+"/restart", http.MethodPost, map[string]any{}, s.readOnlyError(422, "workflow_restart_failed", "Workflow restart failed"), nil)
		return
	}
	if mediaIntentID, ok := match(path, "/api/diagnostics/media-prompts/:mediaIntentId/retry"); ok && methodName == http.MethodPost {
		s.callMap(response, request, "/internal/diagnostics/media-prompts/"+escape(mediaIntentID)+"/retry", http.MethodPost, map[string]any{}, mediaRetryError, nil)
		return
	}

	if assetID, ok := match(path, "/api/media/:assetId"); ok && methodName == http.MethodGet {
		s.media(response, request, assetID)
		return
	}

	// A known path with the wrong method should not fall through to Core.
	writeError(response, http.StatusNotFound, "not_found", "Route not found")
}

// streamTurn keeps the Core application stream and browser protocol in one
// process. The pipe is a writer adapter for App.StreamTurn, not an HTTP
// request/response bridge; TranslateCoreNDJSON remains the sole protocol
// translator and observes request cancellation while reading.
func (s *Server) streamTurn(ctx context.Context, session, conversationID string, payload map[string]any, response http.ResponseWriter) error {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := s.backend.StreamTurn(ctx, session, conversationID, payload, &pipeResponseWriter{writer: writer})
		_ = writer.CloseWithError(err)
		done <- err
	}()
	translateErr := TranslateCoreNDJSON(ctx, &http.Response{Body: reader}, response)
	if translateErr != nil {
		_ = reader.CloseWithError(translateErr)
	}
	backendErr := <-done
	if translateErr != nil {
		return translateErr
	}
	return backendErr
}

type pipeResponseWriter struct{ writer *io.PipeWriter }

func (w *pipeResponseWriter) Header() http.Header { return http.Header{} }
func (w *pipeResponseWriter) WriteHeader(int)     {}
func (w *pipeResponseWriter) Write(value []byte) (int, error) {
	return w.writer.Write(value)
}

type routeError func(http.ResponseWriter, error)

func (s *Server) conversationTurnError(response http.ResponseWriter, err error) {
	if s.publicUnauthorized(response, err) {
		return
	}
	code := "conversation_turn_failed"
	var coreErr *CoreError
	if errors.As(err, &coreErr) && coreErr != nil {
		code = browserTurnErrorCode(map[string]any{"code": coreErr.Code})
	}
	slog.Default().Error("Browser conversation turn failed", "error_type", fmt.Sprintf("%T", err), "code", code)
	if code == "persona_preparation_failed" || code == "persona_preparation_pending" {
		writeError(response, http.StatusConflict, code, browserTurnMessage(code))
		return
	}
	// Keep the route's historical 502 status and fixed message. CoreError.Code
	// is accepted only through the same turn allowlist used for NDJSON errors;
	// its message/details may contain provider or persistence data.
	writeError(response, http.StatusBadGateway, code, "The conversation turn failed")
}

func (s *Server) callMap(response http.ResponseWriter, request *http.Request, endpoint, methodName string, body any, onError routeError, mapper func(map[string]any) any) {
	session, ok := s.requireForMethod(response, request, methodName)
	if !ok {
		return
	}
	value, err := s.backend.DoJSON(request.Context(), methodName, endpoint, session, body)
	if err != nil {
		if s.publicUnauthorized(response, err) {
			return
		}
		onError(response, err)
		return
	}
	if mapper != nil {
		writeJSON(response, http.StatusOK, mapper(value))
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) callAny(response http.ResponseWriter, request *http.Request, endpoint, methodName string, body any, onError routeError, mapper func(any) any) {
	session, ok := s.requireForMethod(response, request, methodName)
	if !ok {
		return
	}
	value, err := s.backend.DoAny(request.Context(), methodName, endpoint, session, body)
	if err != nil {
		if s.publicUnauthorized(response, err) {
			return
		}
		onError(response, err)
		return
	}
	if mapper != nil {
		value = mapper(value)
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) callNoContent(response http.ResponseWriter, request *http.Request, endpoint, methodName string, body any, status int, code, message string) {
	session, ok := s.requireForMethod(response, request, methodName)
	if !ok {
		return
	}
	if _, err := s.backend.DoJSON(request.Context(), methodName, endpoint, session, body); err != nil {
		if s.publicUnauthorized(response, err) {
			return
		}
		if strings.HasPrefix(endpoint, "/internal/providers/") {
			s.configurationError(response, err)
			return
		}
		writeError(response, status, code, message)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

func (s *Server) requireForMethod(response http.ResponseWriter, request *http.Request, methodName string) (string, bool) {
	if methodName != http.MethodGet && !mutationGuard(response, request, s.trustedOrigin) {
		return "", false
	}
	return s.requireSession(response, request)
}

func (s *Server) requireSession(response http.ResponseWriter, request *http.Request) (string, bool) {
	session := cookieValue(request, sessionCookieName)
	if session == "" {
		writeError(response, http.StatusUnauthorized, "unauthenticated", "Authentication is required")
		return "", false
	}
	return session, true
}

func (s *Server) mutationBody(response http.ResponseWriter, request *http.Request, validator func(map[string]any) bool) (map[string]any, bool) {
	body, ok := readBody(response, request)
	if !ok || !validator(body) {
		if ok {
			writeError(response, http.StatusBadRequest, "invalid_request", "Request validation failed")
		}
		return nil, false
	}
	if !mutationGuard(response, request, s.trustedOrigin) {
		return nil, false
	}
	if _, ok = s.requireSession(response, request); !ok {
		return nil, false
	}
	return body, true
}

// surfaceStatusError keeps a Core 4xx status, including a stale foundation
// revision conflict, instead of replacing it with the route fallback.
func (s *Server) surfaceStatusError(fallback int, code, message string) routeError {
	return func(response http.ResponseWriter, err error) {
		var coreErr *CoreError
		if errors.As(err, &coreErr) && coreErr != nil && coreErr.Status >= http.StatusBadRequest && coreErr.Status < http.StatusInternalServerError {
			if coreErr.Code != "" {
				code = coreErr.Code
			}
			if coreErr.Message != "" {
				message = coreErr.Message
			}
			writeError(response, coreErr.Status, code, message)
			return
		}
		writeError(response, fallback, code, message)
	}
}

func mediaRetryError(response http.ResponseWriter, err error) {
	var coreErr *CoreError
	if errors.As(err, &coreErr) {
		status := coreErr.Status
		switch {
		case status == http.StatusUnauthorized:
			status = http.StatusUnauthorized
		case status == http.StatusForbidden:
			status = http.StatusForbidden
		case status >= http.StatusInternalServerError:
			status = http.StatusBadGateway
		case status < http.StatusBadRequest:
			status = http.StatusUnprocessableEntity
		}
		writeErrorWithDetails(response, status, coreErr.Code, "Media prompt retry failed", coreErr.Details)
		return
	}
	writeError(response, http.StatusBadGateway, "diagnostics_media_retry_failed", "Media prompt retry failed")
}

func providerRoleError(response http.ResponseWriter, err error) {
	var conflictError *CoreError
	if errors.As(err, &conflictError) && conflictError.Status == 409 {
		writeErrorWithDetails(response, 409, conflictError.Code, "配置版本已变化，请保留草稿并读取最新版本", conflictError.Details)
		return
	}
	var coreErr *CoreError
	if !errors.As(err, &coreErr) {
		writeError(response, http.StatusBadGateway, "provider_preflight_failed", "Provider preflight failed")
		return
	}
	status := http.StatusUnprocessableEntity
	switch {
	case coreErr.Status == http.StatusUnauthorized:
		status = http.StatusUnauthorized
	case coreErr.Status == http.StatusForbidden:
		status = http.StatusForbidden
	case coreErr.Status >= http.StatusInternalServerError:
		status = http.StatusBadGateway
	}
	messages := map[string]string{
		"provider_endpoint_invalid":    "Provider endpoint configuration is invalid",
		"provider_endpoint_not_found":  "Provider endpoint is not configured",
		"provider_model_not_available": "Selected model is not available on the provider endpoint",
		"provider_models_unavailable":  "Provider model list is unavailable",
		"provider_role_invalid":        "Provider role configuration is invalid",
		"provider_sampling_invalid":    "模型温度或 Top P 超出允许范围",
		"provider_preflight_failed":    "Provider preflight failed",
	}
	code := coreErr.Code
	message, knownCode := messages[code]
	if !knownCode {
		code = "provider_preflight_failed"
		message = messages[code]
	}
	writeErrorWithDetails(response, status, code, message, coreErr.Details)
}

func (s *Server) diagnostics(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), 100))}}
	if value := request.URL.Query().Get("correlationId"); value != "" {
		query.Set("correlation_id", value)
	}
	if value := request.URL.Query().Get("fluctlightId"); value != "" {
		query.Set("fluctlight_id", value)
	}
	var rows []map[string]any
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics?"+query.Encode(), session, nil, &rows); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	result := make([]any, 0, len(rows))
	for _, row := range rows {
		result = append(result, browserDiagnostic(row))
	}
	writeJSON(response, http.StatusOK, result)
}

func lifecycleDiagnosticsQuery(request *http.Request, defaultLimit int) url.Values {
	query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), defaultLimit))}}
	for _, field := range []struct{ browser, core string }{
		{"fluctlightId", "fluctlight_id"}, {"correlationId", "correlation_id"},
		{"intentId", "intent_id"}, {"workflowId", "workflow_id"}, {"runId", "run_id"},
		{"surface", "surface"}, {"status", "status"},
	} {
		if value := strings.TrimSpace(request.URL.Query().Get(field.browser)); value != "" {
			query.Set(field.core, value)
		}
	}
	return query
}

func (s *Server) diagnosticLifecycle(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	var value map[string]any
	query := lifecycleDiagnosticsQuery(request, 100)
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics/lifecycle?"+query.Encode(), session, nil, &value); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	events := make([]any, 0)
	for _, raw := range array(value["events"]) {
		events = append(events, browserLifecycleDiagnostic(objectValue(raw)))
	}
	intents := make([]any, 0)
	for _, raw := range array(value["workflow_intents"]) {
		intents = append(intents, browserWorkflowIntentSnapshot(objectValue(raw)))
	}
	writeJSON(response, http.StatusOK, map[string]any{
		"events": events, "workflowIntents": intents, "filters": browserLifecycleFilter(objectValue(value["filters"])),
	})
}

func browserLifecycleDiagnostic(row map[string]any) map[string]any {
	result := map[string]any{
		"id": stringValue(row["id"]), "eventType": stringValue(row["event_type"]),
		"surface": stringValue(row["surface"]), "transition": stringValue(row["transition"]),
		"severity": stringValue(row["severity"]), "correlationId": stringValue(row["correlation_id"]),
		"status": stringValue(row["status"]), "stage": stringValue(row["stage"]),
		"reasonCode": stringValue(row["reason_code"]), "retryable": row["retryable"] == true,
		"createdAt": stringValue(row["created_at"]),
	}
	for _, field := range []struct{ core, browser string }{
		{"fluctlight_id", "fluctlightId"}, {"causation_id", "causationId"},
		{"intent_id", "intentId"}, {"workflow_id", "workflowId"}, {"run_id", "runId"},
		{"activity_type", "activityType"}, {"activity_id", "activityId"},
		{"provider_attempt_id", "providerAttemptId"}, {"provider_request_id", "providerRequestId"}, {"model_run_id", "modelRunId"},
		{"error_category", "errorCategory"}, {"error_code", "errorCode"}, {"safe_cause", "safeCause"},
		{"attempt", "attempt"}, {"max_attempts", "maxAttempts"}, {"next_due_at", "nextDueAt"},
		{"occurred_at", "occurredAt"}, {"occurrence_count", "occurrenceCount"}, {"metadata", "metadata"},
	} {
		if value, exists := row[field.core]; exists {
			result[field.browser] = value
		}
	}
	return result
}

func browserWorkflowIntentSnapshot(row map[string]any) map[string]any {
	result := map[string]any{}
	for _, field := range []struct{ core, browser string }{
		{"intent_id", "intentId"}, {"workflow_id", "workflowId"}, {"runtime_workflow_id", "runtimeWorkflowId"},
		{"task_queue", "taskQueue"}, {"intent_type", "intentType"}, {"status", "status"},
		{"attempt_count", "attemptCount"}, {"fluctlight_id", "fluctlightId"},
		{"correlation_id", "correlationId"}, {"causation_id", "causationId"},
		{"last_error", "lastError"}, {"next_attempt_at", "nextAttemptAt"},
		{"started_at", "startedAt"}, {"completed_at", "completedAt"}, {"created_at", "createdAt"},
	} {
		if value, exists := row[field.core]; exists {
			result[field.browser] = value
		}
	}
	return result
}

func browserLifecycleFilter(row map[string]any) map[string]any {
	return map[string]any{
		"limit": numberValue(row["limit"]), "fluctlightId": stringValue(row["fluctlight_id"]),
		"correlationId": stringValue(row["correlation_id"]), "intentId": stringValue(row["intent_id"]),
		"workflowId": stringValue(row["workflow_id"]), "runId": stringValue(row["run_id"]),
		"surface": stringValue(row["surface"]), "status": stringValue(row["status"]),
	}
}

func (s *Server) diagnosticModelRuns(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), 100))}}
	if value := request.URL.Query().Get("correlationId"); value != "" {
		query.Set("correlation_id", value)
	}
	if cursor := request.URL.Query().Get("cursor"); cursor != "" {
		if len(cursor) > 8192 {
			writeJSON(response, http.StatusBadRequest, map[string]any{"error": "diagnostics_filter_invalid"})
			return
		}
		query.Set("cursor", cursor)
	}
	var page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"next_cursor"`
		Snapshot   string           `json:"snapshot"`
	}
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics/model-runs?"+query.Encode(), session, nil, &page); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	result := make([]any, 0, len(page.Items))
	for _, row := range page.Items {
		result = append(result, browserDiagnosticModelRun(row))
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": result, "nextCursor": page.NextCursor, "snapshot": page.Snapshot})
}

func (s *Server) diagnosticAgentRuns(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), 100))}}
	if value := request.URL.Query().Get("correlationId"); value != "" {
		query.Set("correlation_id", value)
	}
	if cursor := request.URL.Query().Get("cursor"); cursor != "" {
		if len(cursor) > 8192 {
			writeJSON(response, http.StatusBadRequest, map[string]any{"error": "diagnostics_filter_invalid"})
			return
		}
		query.Set("cursor", cursor)
	}
	var page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"next_cursor"`
		Snapshot   string           `json:"snapshot"`
	}
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics/agent-runs?"+query.Encode(), session, nil, &page); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	result := make([]any, 0, len(page.Items))
	for _, row := range page.Items {
		result = append(result, browserDiagnosticAgentRun(row))
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": result, "nextCursor": page.NextCursor, "snapshot": page.Snapshot})
}

func (s *Server) diagnosticMediaPrompts(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	query := url.Values{"limit": []string{strconv.Itoa(queryInt(request.URL.Query().Get("limit"), 20))}}
	var rows []map[string]any
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics/media-prompts?"+query.Encode(), session, nil, &rows); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	result := make([]any, 0, len(rows))
	for _, row := range rows {
		result = append(result, browserDiagnosticMediaPrompt(row))
	}
	writeJSON(response, http.StatusOK, result)
}

func (s *Server) diagnosticsExport(response http.ResponseWriter, request *http.Request) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	query := lifecycleDiagnosticsQuery(request, 500)
	var value map[string]any
	if err := s.backend.DoValue(request.Context(), http.MethodGet, "/internal/diagnostics/export?"+query.Encode(), session, nil, &value); err != nil {
		s.diagnosticsError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) clearDiagnostics(response http.ResponseWriter, request *http.Request) {
	if !mutationGuard(response, request, s.trustedOrigin) {
		return
	}
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	value, err := s.backend.DoJSON(request.Context(), http.MethodDelete, "/internal/diagnostics", session, nil)
	if err != nil {
		writeError(response, http.StatusForbidden, "diagnostics_clear_failed", "Diagnostics could not be cleared")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"cleared": numberValue(value["cleared"])})
}

func (s *Server) publicUnauthorized(response http.ResponseWriter, err error) bool {
	var coreErr *CoreError
	if !errors.As(err, &coreErr) || coreErr == nil || coreErr.Status != http.StatusUnauthorized {
		return false
	}
	clearSessionCookie(response, s.secureCookies)
	setCSRFCookie(response, newCSRFToken(), s.secureCookies)
	writeError(response, http.StatusUnauthorized, "unauthenticated", "Authentication is required")
	return true
}

func (s *Server) diagnosticsError(response http.ResponseWriter, err error) {
	if s.publicUnauthorized(response, err) {
		return
	}
	var coreErr *CoreError
	if errors.As(err, &coreErr) {
		switch {
		case coreErr.Status == http.StatusForbidden && coreErr.Code == "diagnostic_debug_read_disabled":
			writeError(response, 403, coreErr.Code, coreErr.Message)
		case coreErr.Status == http.StatusUnauthorized:
			writeError(response, 401, "unauthenticated", "Authentication is required")
		case coreErr.Status == http.StatusForbidden:
			writeError(response, 403, "diagnostics_forbidden", "Diagnostics are available to the owner only")
		case coreErr.Status >= 500:
			writeErrorWithDetails(response, 503, coreErr.Code, "Diagnostics runtime is unavailable", coreErr.Details)
		case coreErr.Status == http.StatusUnprocessableEntity:
			writeErrorWithDetails(response, 422, coreErr.Code, "Diagnostics request failed", coreErr.Details)
		default:
			writeErrorWithDetails(response, 502, coreErr.Code, "Diagnostics request failed", coreErr.Details)
		}
		return
	}
	writeError(response, 502, "diagnostics_unavailable", "Diagnostics are unavailable")
}

func (s *Server) creationError(response http.ResponseWriter, err error, operation string) {
	var coreErr *CoreError
	if errors.As(err, &coreErr) {
		if coreErr.Status == 401 {
			writeError(response, 401, "unauthenticated", "Authentication is required")
			return
		}
		if coreErr.Status == 422 || coreErr.Status == 400 || coreErr.Status == 404 {
			message := "初始化分析尚需补充，原输入已保留；展开诊断可查看具体字段和关联记录"
			if operation == "activation" {
				message = "人物激活尚未完成，原创建内容已保留；请核对下方具体原因后继续"
			}
			writeErrorWithDetails(response, coreErr.Status, coreErr.Code, message, coreErr.Details)
			return
		}
		if coreErr.Status == http.StatusConflict {
			message := "Fluctlight analysis conflicted with newer state"
			if operation == "activation" {
				message = "Fluctlight activation conflicted with newer state"
			}
			writeErrorWithDetails(response, http.StatusConflict, coreErr.Code, message, coreErr.Details)
			return
		}
		if coreErr.Status >= 500 {
			message := "Fluctlight analysis service is unavailable"
			if operation == "activation" {
				message = "Fluctlight activation service is unavailable"
			}
			if coreErr.Message != "" {
				if coreErr.Details == nil {
					coreErr.Details = map[string]any{}
				}
				if _, ok := coreErr.Details["cause"]; !ok {
					coreErr.Details["cause"] = coreErr.Message
				}
			}
			writeErrorWithDetails(response, 503, coreErr.Code, message, coreErr.Details)
			return
		}
	}
	message, code := "Fluctlight analysis service is unavailable", "fluctlight_analysis_unavailable"
	if operation == "activation" {
		message, code = "Fluctlight activation service is unavailable", "fluctlight_activation_unavailable"
	}
	writeError(response, 502, code, message)
}

func (s *Server) media(response http.ResponseWriter, request *http.Request, assetID string) {
	session, ok := s.requireSession(response, request)
	if !ok {
		return
	}
	if err := s.backend.Media(request.Context(), session, assetID, request.Header.Get("Range"), response); err != nil && request.Context().Err() == nil {
		if s.publicUnauthorized(response, err) {
			return
		}
		if coreErr, ok := err.(*CoreError); ok && coreErr.Status == http.StatusNotFound {
			writeError(response, http.StatusNotFound, "media_unavailable", "Media is unavailable")
			return
		}
		writeError(response, http.StatusBadGateway, "media_unavailable", "Media is unavailable")
	}
}

func method(response http.ResponseWriter, request *http.Request, allowed string) bool {
	if request.Method == allowed {
		return true
	}
	methodNotAllowed(response, allowed)
	return false
}

func methodNotAllowed(response http.ResponseWriter, allowed string) {
	response.Header().Set("Allow", allowed)
	writeError(response, http.StatusMethodNotAllowed, "method_not_allowed", "Method is not allowed")
}

func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(status)
	encoded, err := instant.Marshal(value)
	if err != nil {
		slog.Error("encode Browser response failed", "error", err)
		return
	}
	_, _ = response.Write(append(encoded, '\n'))
}

func writeError(response http.ResponseWriter, status int, code, message string) {
	value := map[string]any{"code": code, "message": message}
	if id := responseRequestID(response); id != "" {
		value["request_id"] = id
	}
	writeJSON(response, status, value)
}

func writeErrorWithDetails(response http.ResponseWriter, status int, code, message string, details map[string]any) {
	value := map[string]any{"code": code, "message": message}
	if id := responseRequestID(response); id != "" {
		value["request_id"] = id
	}
	if safeDetails := sanitizePublicErrorDetails(details); len(safeDetails) > 0 {
		value["details"] = safeDetails
	}
	writeJSON(response, status, value)
}

func readBody(response http.ResponseWriter, request *http.Request) (map[string]any, bool) {
	if request.Body == nil {
		writeError(response, 400, "invalid_request", "Request validation failed")
		return nil, false
	}
	defer request.Body.Close()
	data, err := io.ReadAll(io.LimitReader(request.Body, (1<<20)+1))
	if err != nil {
		writeError(response, 400, "invalid_request", "Request validation failed")
		return nil, false
	}
	if len(data) > 1<<20 {
		writeError(response, 400, "invalid_request", "Request validation failed")
		return nil, false
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		writeError(response, 400, "invalid_request", "Request validation failed")
		return nil, false
	}
	var body map[string]any
	if json.Unmarshal(data, &body) != nil || body == nil {
		writeError(response, 400, "invalid_request", "Request validation failed")
		return nil, false
	}
	return body, true
}

func match(path, pattern string) (string, bool) {
	pathParts, patternParts := splitPath(path), splitPath(pattern)
	if len(pathParts) != len(patternParts) {
		return "", false
	}
	for index := range patternParts {
		if strings.HasPrefix(patternParts[index], ":") {
			continue
		}
		if pathParts[index] != patternParts[index] {
			return "", false
		}
	}
	for index, part := range patternParts {
		if strings.HasPrefix(part, ":") {
			value, _ := url.PathUnescape(pathParts[index])
			return value, true
		}
	}
	return "", false
}

func match2(path, pattern string) (string, string, bool) {
	pathParts, patternParts := splitPath(path), splitPath(pattern)
	if len(pathParts) != len(patternParts) {
		return "", "", false
	}
	values := []string{}
	for index := range patternParts {
		if strings.HasPrefix(patternParts[index], ":") {
			value, _ := url.PathUnescape(pathParts[index])
			values = append(values, value)
		} else if pathParts[index] != patternParts[index] {
			return "", "", false
		}
	}
	if len(values) != 2 {
		return "", "", false
	}
	return values[0], values[1], true
}

func splitPath(path string) []string {
	if path == "/" || path == "" {
		return nil
	}
	if !strings.HasPrefix(path, "/") {
		return nil
	}
	return strings.Split(strings.TrimPrefix(path, "/"), "/")
}
func escape(value string) string { return url.PathEscape(value) }

func foundationAction(path string) (string, string, string, bool) {
	parts := splitPath(path)
	if len(parts) != 6 || parts[0] != "api" || parts[1] != "fluctlights" || parts[3] != "foundation-revisions" || (parts[5] != "accept" && parts[5] != "reject") {
		return "", "", "", false
	}
	return parts[2], parts[4], parts[5], true
}

func developingSelfAction(path string) (string, string, string, bool) {
	parts := splitPath(path)
	if len(parts) != 6 || parts[0] != "api" || parts[1] != "fluctlights" || parts[3] != "developing-self" || (parts[5] != "rollback" && parts[5] != "forget") {
		return "", "", "", false
	}
	return parts[2], parts[4], parts[5], true
}

func momentStatus(path string) (string, string, bool) {
	parts := splitPath(path)
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "moments" && (parts[3] == "hide" || parts[3] == "restore") {
		return parts[2], parts[3], true
	}
	return "", "", false
}
func workflowRoute(path string) (string, string, bool) {
	parts := splitPath(path)
	if len(parts) == 5 && parts[0] == "api" && parts[1] == "diagnostics" && parts[2] == "workflows" {
		return parts[3], parts[4], true
	}
	return "", "", false
}

func validatePassword(value any) bool { return validateString(value, 6, 1<<20) }
func validateInitializationDescriptionShape(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) != ""
}
func validateInitializationDescription(value any) bool {
	text, ok := value.(string)
	return ok && validateInitializationDescriptionShape(text) && len(text) <= initializationDescriptionMaxBytes
}
func validateString(value any, min, max int) bool {
	text, ok := value.(string)
	return ok && utf16Length(text) >= min && utf16Length(text) <= max
}

func utf16Length(value string) int { return len(utf16.Encode([]rune(value))) }
func validateInteger(value any, min int) bool {
	number, ok := value.(float64)
	return ok && math.Trunc(number) == number && number >= float64(min)
}
func validateNumber(value any, min, max float64) bool {
	number, ok := value.(float64)
	return ok && !math.IsNaN(number) && number >= min && number <= max
}
func validateRevisionReason(value map[string]any) bool {
	return validateInteger(value["expectedRevision"], 0) && validateString(value["reason"], 1, 1024)
}
func validateExpectedRevision(value map[string]any) bool {
	return validateInteger(value["expectedRevision"], 0)
}
func validateProviderEndpoint(value map[string]any) bool {
	if !onlyKeys(value, "endpointId", "kind", "baseUrl", "secretPurpose", "secrets", "clearSecrets", "expectedVersions", "idempotencyKey") || !validConfigurationIdentity(value) {
		return false
	}
	if !validateString(value["endpointId"], 1, 128) || !validateString(value["kind"], 1, 64) || !validateString(value["baseUrl"], 8, 1<<20) || !validateString(value["secretPurpose"], 1, 128) {
		return false
	}
	purpose := stringValue(value["secretPurpose"])
	var replacement string
	if raw, present := value["secrets"]; present {
		secrets, ok := raw.(map[string]any)
		if !ok || len(secrets) > 1 {
			return false
		}
		for key, plain := range secrets {
			if key != purpose {
				return false
			}
			if plain == nil {
				continue
			}
			if !validateString(plain, 0, 64<<10) {
				return false
			}
			replacement = plain.(string)
		}
	}
	if raw, present := value["clearSecrets"]; present {
		if !isStringArray(raw) {
			return false
		}
		clear := stringArray(raw)
		if len(clear) > 1 || len(clear) == 1 && (clear[0] != purpose || replacement != "" && replacement != "configured") {
			return false
		}
	}
	return true
}
func validateModelRole(value map[string]any) bool {
	if !onlyKeys(value, "role", "endpointId", "modelId", "tokenBudget", "timeoutSeconds", "contextWindowTokens", "maxInputTokens", "temperature", "topP", "clearOverride", "expectedVersions", "idempotencyKey") || !validConfigurationIdentity(value) {
		return false
	}
	role := stringValue(value["role"])
	agentRole := validAgentModelRoleSyntax(role)
	if value["clearOverride"] == true {
		return agentRole && len(value) == 4
	}
	if raw, ok := value["clearOverride"]; ok && raw != false {
		return false
	}
	legacy := map[string]struct{}{"initialization": {}, "cognitive_assessment": {}, "action_realization": {}, "interaction": {}, "reflection": {}, "media_prompt": {}}
	_, legacyRole := legacy[role]
	valid := (role == "generic_llm" || role == "embedding" || role == "conversation_reply" || role == "vision_understanding" || legacyRole || agentRole) && validateString(value["endpointId"], 1, 128) && validateString(value["modelId"], 1, 256) && validateInteger(value["timeoutSeconds"], 1)
	if !valid {
		return false
	}
	if temperature, present := value["temperature"]; present && temperature != nil && !validateNumber(temperature, 0, 2) {
		return false
	}
	if topP, present := value["topP"]; present && topP != nil && (!validateNumber(topP, 0, 1) || topP.(float64) == 0) {
		return false
	}
	if budget, ok := value["tokenBudget"]; ok && !validateInteger(budget, 1) {
		return false
	}
	if cw, ok := value["contextWindowTokens"]; ok && !validateInteger(cw, 1) {
		return false
	}
	if mi, ok := value["maxInputTokens"]; ok && !validateInteger(mi, 1) {
		return false
	}
	return true
}

func validAgentModelRoleSyntax(role string) bool {
	parts := strings.Split(role, ":")
	if len(role) > 64 || len(parts) < 2 || len(parts) > 3 || parts[0] != "agent" {
		return false
	}
	for _, part := range parts[1:] {
		if part == "" {
			return false
		}
		for _, char := range part {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_') {
				return false
			}
		}
	}
	return true
}
func validateSettings(value map[string]any) bool {
	if !onlyKeys(value, "values", "secrets", "clearSecrets", "expectedVersions", "idempotencyKey") || !validConfigurationIdentity(value) {
		return false
	}
	if values, ok := value["values"]; ok && !isObject(values) {
		return false
	}
	if secrets, ok := value["secrets"]; ok && !isObject(secrets) {
		return false
	}
	for purpose, raw := range objectValue(value["secrets"]) {
		if len(purpose) == 0 || len(purpose) > 128 {
			return false
		}
		if raw != nil {
			if _, ok := raw.(string); !ok {
				return false
			}
		}
	}
	if clear, ok := value["clearSecrets"]; ok && !isStringArray(clear) {
		return false
	}
	return true
}
func validateCapabilityRequestReview(value map[string]any) bool {
	if !onlyKeys(value, "status", "note", "capabilityVersion", "expectedRevision", "idempotencyKey") || !validateInteger(value["expectedRevision"], 1) || !validateString(value["idempotencyKey"], 1, 256) || !validateString(value["status"], 1, 32) {
		return false
	}
	status := stringValue(value["status"])
	if status != "reviewing" && status != "accepted" && status != "rejected" && status != "fulfilled" && status != "cancelled" {
		return false
	}
	if note, exists := value["note"]; !exists || !validateString(note, 1, 2000) {
		return false
	}
	if version, exists := value["capabilityVersion"]; exists && !validateString(version, 0, 128) {
		return false
	}
	return status != "fulfilled" || validateString(value["capabilityVersion"], 1, 128)
}
func validateConversationCreate(value map[string]any) bool {
	actors, ok := value["participantActorIds"]
	if !ok || len(stringArray(actors)) != len(array(actors)) || len(array(actors)) < 1 || len(array(actors)) > 8 {
		return false
	}
	if title, exists := value["title"]; exists && !validateString(title, 0, 256) {
		return false
	}
	return true
}
func validateFluctlightCreate(value map[string]any) bool {
	if id, ok := value["id"]; ok && !validateString(id, 1, 128) {
		return false
	}
	if name, ok := value["name"]; ok && !validateString(name, 0, 256) {
		return false
	}
	return true
}
func validateActivation(value map[string]any) bool {
	if actorUser, exists := value["actorUser"]; exists && (value["initializationMode"] != "llm_defined" || !validateActorUserInput(object(actorUser))) {
		return false
	}
	mode := stringValue(value["initializationMode"])
	if !validateString(value["requestId"], 1, 256) || (mode != "blank_slate" && mode != "llm_defined") {
		return false
	}
	if analysisID, exists := value["analysisId"]; exists && !validateString(analysisID, 1, 128) {
		return false
	}
	if worldID, exists := value["worldId"]; exists && !validateString(worldID, 1, 128) {
		return false
	}
	if useDefault, exists := value["useDefaultWorld"]; exists {
		if _, ok := useDefault.(bool); !ok {
			return false
		}
	}
	_, hasResource := value["worldResourceId"]
	_, hasVersion := value["worldResourceVersion"]
	if hasResource != hasVersion || (hasResource && (!validateString(value["worldResourceId"], 1, 128) || !validateString(value["worldResourceVersion"], 1, 128))) {
		return false
	}
	choices := 0
	for _, chosen := range []bool{value["worldId"] != nil, value["useDefaultWorld"] == true, hasResource} {
		if chosen {
			choices++
		}
	}
	if choices > 1 {
		return false
	}
	if mode == "llm_defined" && (!isObject(value["corePersona"]) || !isObject(value["developingSelf"]) || !validateInteger(value["schemaVersion"], 1)) {
		return false
	}
	if mode == "blank_slate" && !validateString(value["name"], 1, 256) {
		return false
	}
	if timezone, exists := value["initializationTimezone"]; exists {
		if !validateString(timezone, 1, 128) {
			return false
		}
		if _, err := time.LoadLocation(timezone.(string)); err != nil {
			return false
		}
	}
	if core, exists := value["corePersona"]; exists && !isObject(core) {
		return false
	}
	if self, exists := value["developingSelf"]; exists && !isObject(self) {
		return false
	}
	for _, key := range []string{"initialGoals", "initialIntentions", "initialRelationships"} {
		if item, exists := value[key]; exists {
			if _, ok := item.([]any); !ok {
				return false
			}
			for _, child := range array(item) {
				if !isObject(child) {
					return false
				}
			}
		}
	}
	return true
}
func validateFluctlightStatus(value map[string]any) bool {
	status := stringValue(value["status"])
	return (status == "active" || status == "paused") && validateRevisionReason(value)
}
func validateFoundationRevision(value map[string]any) bool {
	return onlyKeys(value, "changes", "expectedRevision", "reason", "idempotencyKey") && validateString(value["idempotencyKey"], 1, 256) && isObject(value["changes"]) && len(objectValue(value["changes"])) > 0 && validateRevisionReason(value)
}
func validateFoundationRollback(value map[string]any) bool {
	return validateRevisionReason(value) && validateInteger(value["targetRevision"], 0)
}
func validateEvidence(value any) bool {
	values := stringArray(value)
	return len(values) == len(array(value)) && len(values) >= 1 && len(values) <= 32
}
func validateMemoryRevision(value map[string]any) bool {
	return validateInteger(value["expectedRevision"], 0) && validateString(value["content"], 1, 4096) && validateEvidence(value["evidenceRefs"])
}
func validateMemoryForget(value map[string]any) bool {
	return validateInteger(value["expectedRevision"], 0) && validateEvidence(value["evidenceRefs"])
}
func validateRelationshipRollback(value map[string]any) bool {
	if !validateString(value["targetActorId"], 1, 128) || !validateInteger(value["targetRevision"], 0) || !validateInteger(value["expectedRevision"], 0) || !validateEvidence(value["evidenceRefs"]) {
		return false
	}
	if profileID, exists := value["profileId"]; exists && !validateString(profileID, 1, 128) {
		return false
	}
	return true
}
func validateRelationshipEdit(value map[string]any) bool {
	if !validateInteger(value["expectedRevision"], 0) || !validateEvidence(value["evidenceRefs"]) || !validateString(value["reason"], 1, 2048) {
		return false
	}
	if profileID, exists := value["profileId"]; exists && !validateString(profileID, 1, 128) {
		return false
	}
	if role, exists := value["role"]; exists && !isObject(role) {
		return false
	}
	if metrics, exists := value["metrics"]; exists && !isObject(metrics) {
		return false
	}
	if emotional, exists := value["emotionalAssociation"]; exists && !isObject(emotional) {
		return false
	}
	if trend, exists := value["trend"]; exists && stringValue(trend) != "improving" && stringValue(trend) != "stable" && stringValue(trend) != "declining" {
		return false
	}
	if summary, exists := value["summary"]; exists && !validateString(summary, 0, 32000) {
		return false
	}
	return true
}
func validateAutonomyGovernance(value map[string]any) bool {
	status := stringValue(value["status"])
	return (status == "paused" || status == "deferred" || status == "cancelled") && validateString(value["reason"], 1, 1024)
}
func validateLifeEvent(value map[string]any) bool {
	if place, exists := value["placeId"]; exists && !validateString(place, 0, 128) {
		return false
	}
	if !validateString(value["kind"], 1, 128) || !validateString(value["startAt"], 1, 1<<20) || !validateString(value["endAt"], 1, 1<<20) || !validateEvidence(value["evidenceRefs"]) || !validateLifeContextCommandIdentity(value) {
		return false
	}
	for _, key := range []string{"scene", "activity", "location"} {
		if item, exists := value[key]; exists && !validateString(item, 0, 512) {
			return false
		}
	}
	return true
}
func validateLifeEventCancel(value map[string]any) bool {
	return validateInteger(value["expectedEventRevision"], 1) && validateLifeContextCommandIdentity(value)
}
func validatePresence(value map[string]any) bool {
	if !validateLifeContextCommandIdentity(value) {
		return false
	}
	if task, ok := value["currentTask"]; ok && !validateString(task, 0, 512) {
		return false
	}
	if presence, ok := value["userPresence"]; ok && !validateString(presence, 0, 128) {
		return false
	}
	if expiresAt, ok := value["expiresAt"]; ok && !validateString(expiresAt, 1, 64) {
		return false
	}
	return stringValue(value["currentTask"]) != "" || stringValue(value["userPresence"]) != ""
}
func validateSchedule(value map[string]any) bool {
	items := array(value["items"])
	if len(items) < 1 || len(items) > 128 || !validateString(value["localDate"], 10, 10) || !validateString(value["timezone"], 1, 128) || !validateEvidence(value["evidenceRefs"]) || !validateInteger(value["expectedRevision"], 0) || !validateLifeContextCommandIdentity(value) {
		return false
	}
	for _, raw := range items {
		item := objectValue(raw)
		if !validateString(item["startAt"], 1, 1<<20) || !validateString(item["endAt"], 1, 1<<20) || !validateString(item["activity"], 1, 128) || !validateString(item["scene"], 1, 128) {
			return false
		}
		if location, exists := item["location"]; exists && !validateString(location, 0, 512) {
			return false
		}
		if place, exists := item["placeId"]; exists && !validateString(place, 0, 128) {
			return false
		}
		for _, key := range []string{"priority", "flexibility", "interruptionCost"} {
			if v, ok := item[key]; ok && !validateNumber(v, 0, 1) {
				return false
			}
		}
		for _, key := range []string{"itemType", "status"} {
			if value, exists := item[key]; exists && !validateString(value, 1, 128) {
				return false
			}
		}
		if _, hasIntention := item["intentionId"]; hasIntention {
			return false
		}
		if _, hasPlan := item["actionPlan"]; hasPlan {
			return false
		}
	}
	return true
}
func validateScheduleCancel(value map[string]any) bool {
	return validateInteger(value["expectedRevision"], 1) && validateLifeContextCommandIdentity(value)
}
func validateLifeContextCommandIdentity(value map[string]any) bool {
	return validateString(value["expectedLifeContextRevision"], 1, 64) && validateString(value["idempotencyKey"], 1, 256)
}
func validateReaction(value map[string]any) bool {
	if kind, ok := value["kind"]; ok {
		k := stringValue(kind)
		return k == "like" || k == "care" || k == "celebrate"
	}
	return true
}
func validateReadPosition(value map[string]any) bool {
	if !validateInteger(value["readSequence"], 0) {
		return false
	}
	if v, ok := value["deliveredSequence"]; ok && !validateInteger(v, 0) {
		return false
	}
	return true
}

func validateConversationTurn(value map[string]any) bool {
	if !validateString(value["text"], 1, 32000) || !validateString(value["fluctlightId"], 1, 128) || !validateString(value["idempotencyKey"], 1, 256) {
		return false
	}
	if attachmentRefs, ok := value["attachmentRefs"]; ok {
		if _, isArray := attachmentRefs.([]any); !isArray {
			return false
		}
		refs := stringArray(attachmentRefs)
		if len(refs) != len(array(attachmentRefs)) || len(refs) > 16 {
			return false
		}
		for _, ref := range refs {
			if !validateString(ref, 1, 512) {
				return false
			}
		}
	}
	if turnID, ok := value["turnId"]; ok && !validateString(turnID, 1, 256) {
		return false
	}
	if sender, exists := value["senderActorId"]; exists && !validateString(sender, 1, 128) {
		return false
	}
	zoneValue, hasZone := value["senderTimezone"]
	offsetValue, hasOffset := value["senderUtcOffsetMinutes"]
	sentValue, hasSent := value["senderSentAt"]
	if hasZone || hasOffset || hasSent {
		if !hasZone || !hasOffset || !hasSent || !validateString(zoneValue, 1, 128) {
			return false
		}
		location, err := time.LoadLocation(zoneValue.(string))
		if err != nil {
			return false
		}
		offset, ok := offsetValue.(float64)
		if !ok || math.Trunc(offset) != offset || offset < -840 || offset > 840 {
			return false
		}
		sent, ok := sentValue.(string)
		if !ok {
			return false
		}
		instant, err := time.Parse(time.RFC3339Nano, sent)
		if err != nil {
			return false
		}
		_, actual := instant.In(location).Zone()
		if actual != int(offset)*60 {
			return false
		}
	}
	return true
}

func array(value any) []any {
	if values, ok := value.([]any); ok {
		return values
	}
	return []any{}
}
func objectValue(value any) map[string]any {
	if values, ok := value.(map[string]any); ok {
		return values
	}
	return map[string]any{}
}
func object(value any) map[string]any { return objectValue(value) }
func isObject(value any) bool         { _, ok := value.(map[string]any); return ok }
func isStringArray(value any) bool {
	values, ok := value.([]any)
	if !ok {
		return false
	}
	for _, entry := range values {
		if _, ok := entry.(string); !ok {
			return false
		}
	}
	return true
}
func stringArray(value any) []any {
	values := array(value)
	result := make([]any, 0, len(values))
	for _, entry := range values {
		if _, ok := entry.(string); ok {
			result = append(result, entry)
		}
	}
	return result
}
func stringValue(value any) string { text, _ := value.(string); return text }
func first(value map[string]any, names ...string) any {
	for _, name := range names {
		if result, ok := value[name]; ok {
			return result
		}
	}
	return nil
}
func truthy(value any) bool { result, ok := value.(bool); return ok && result }
func numberValue(value any) any {
	if value == nil {
		return float64(0)
	}
	return value
}
func queryInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func mapSettings(value map[string]any) map[string]any {
	configuredSecrets := stringArray(value["configured_secrets"])
	if _, exists := value["configured_secrets"]; !exists {
		configuredSecrets = stringArray(value["configuredSecrets"])
	}
	return map[string]any{"values": objectValue(value["values"]), "configuredSecrets": configuredSecrets, "versions": objectValue(value["versions"]), "command": value["command"]}
}

func validateActorUserInput(value map[string]any) bool {
	if len(value) != 1 || !isObject(value["background"]) {
		return false
	}
	fields := map[string]bool{"name": true, "occupation": true, "background": true, "interests": true, "preferences": true, "location_scope": true, "location": true, "timezone": true, "relationship_distance": true, "meeting_confirmed": true, "full_name": true, "age": true, "gender": true, "personality": true, "habits": true, "relationship_description": true, "shared_information": true, "wants_you_to_know": true, "rules": true}
	for key, v := range object(value["background"]) {
		if !fields[key] {
			return false
		}
		if v == nil {
			continue
		}
		if key == "meeting_confirmed" {
			if _, ok := v.(bool); !ok {
				return false
			}
		} else if !validateString(v, 1, 1024) {
			return false
		}
	}
	return true
}
func validateActorUserBackgroundUpdate(value map[string]any) bool {
	allowed := map[string]bool{"background": true, "operation": true, "reason": true, "idempotencyKey": true, "expectedCurrentFactsRevision": true}
	for key := range value {
		if !allowed[key] {
			return false
		}
	}
	return validateActorUserInput(map[string]any{"background": value["background"]}) && (value["operation"] == "correct" || value["operation"] == "change") && validateString(value["reason"], 1, 500) && validateString(value["idempotencyKey"], 1, 256) && validateString(value["expectedCurrentFactsRevision"], 1, 64)
}

func validateActorContextUpdate(value map[string]any) bool {
	allowed := map[string]bool{"background": true, "operation": true, "reason": true, "idempotencyKey": true, "expectedContextVersion": true}
	for key := range value {
		if !allowed[key] {
			return false
		}
	}
	return validateActorUserInput(map[string]any{"background": value["background"]}) && (value["operation"] == "correct" || value["operation"] == "change") && validateString(value["reason"], 1, 1000) && len(stringValue(value["reason"])) <= 1000 && validateString(value["idempotencyKey"], 1, 128) && validateString(value["expectedContextVersion"], 1, 64)
}
