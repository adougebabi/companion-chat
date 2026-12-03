package browser

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/core"
)

// routeFailureUnavailableMessage is the fixed public text for a retryable
// failure. Internal causes stay in the server log and are never echoed.
const routeFailureUnavailableMessage = "The service is temporarily unavailable; retry later"

// readOnlyError maps a failed Core call for routes that used to write one
// fixed status for every error. Genuine outcomes keep their meaning: a Core
// 4xx keeps its status and specific code, a missing resource is 404 and an
// ownership refusal is 403. Internal, transient and 5xx failures become a
// retryable 503 `<scope>_temporarily_unavailable` instead of being reported as
// missing or forbidden. An unclassified error keeps the route fallback only
// when that fallback is a command rejection (409/422); read fallbacks
// (403/404/5xx) become the retryable 503.
func (s *Server) readOnlyError(status int, code, message string) routeError {
	return routeFailure(status, code, message, temporarilyUnavailableCode(code), status != http.StatusConflict && status != http.StatusUnprocessableEntity)
}

// readError is readOnlyError for a GET route whose historical fallback was a
// 4xx command status: every unclassified failure is a retryable 503.
func (s *Server) readError(status int, code, message, unavailableCode string) routeError {
	if unavailableCode == "" {
		unavailableCode = temporarilyUnavailableCode(code)
	}
	return routeFailure(status, code, message, unavailableCode, true)
}

func routeFailure(status int, code, message, unavailableCode string, unknownIsUnavailable bool) routeError {
	return func(response http.ResponseWriter, err error) {
		failureStatus, failureCode := classifyRouteFailure(err)
		switch {
		case failureStatus == 0 && unknownIsUnavailable, failureStatus >= http.StatusInternalServerError, failureStatus == http.StatusRequestTimeout:
			writeError(response, http.StatusServiceUnavailable, unavailableCode, routeFailureUnavailableMessage)
		case failureStatus == 0:
			writeError(response, status, code, message)
		default:
			writeError(response, failureStatus, publicFailureCode(failureStatus, failureCode, status, code), routeFailureMessage(failureStatus, status, message))
		}
	}
}

// classifyRouteFailure returns the public status and Core code of a failure,
// or status 0 when the error carries no classification.
func classifyRouteFailure(err error) (int, string) {
	var coreErr *CoreError
	if errors.As(err, &coreErr) && coreErr != nil && coreErr.Status >= http.StatusBadRequest {
		return coreErr.Status, coreErr.Code
	}
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(err, core.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, core.ErrUnauthorized):
		// The session already resolved to an actor; the resource is not theirs.
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, core.ErrRetiredActorGroup):
		return http.StatusUnprocessableEntity, core.ErrRetiredActorGroup.Error()
	case errors.Is(err, core.ErrLifeContextStale), errors.Is(err, core.ErrFoundationRevisionStale), errors.Is(err, core.ErrCurrentStateRevisionStale), errors.Is(err, core.ErrCurrentFactsStale):
		return http.StatusConflict, sentinelCode(err, core.ErrLifeContextStale, core.ErrFoundationRevisionStale, core.ErrCurrentStateRevisionStale, core.ErrCurrentFactsStale)
	case errors.Is(err, core.ErrConflict):
		return http.StatusConflict, ""
	case errors.Is(err, core.ErrConversationInvalid), errors.Is(err, core.ErrMemoryQueryInvalid), errors.Is(err, core.ErrDiagnosticsFilterInvalid), errors.Is(err, core.ErrWorkflowCommandRejected):
		return http.StatusUnprocessableEntity, sentinelCode(err, core.ErrConversationInvalid, core.ErrMemoryQueryInvalid, core.ErrDiagnosticsFilterInvalid, core.ErrWorkflowCommandRejected)
	case errors.Is(err, core.ErrInvalidArguments):
		return http.StatusUnprocessableEntity, ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled),
		errors.Is(err, core.ErrWorkflowRuntime), errors.Is(err, core.ErrDiagnosticsUnavailable), errors.Is(err, core.ErrWakeUpClockUnavailable):
		return http.StatusServiceUnavailable, ""
	}
	return 0, ""
}

func sentinelCode(err error, sentinels ...error) string {
	for _, sentinel := range sentinels {
		if errors.Is(err, sentinel) {
			return sentinel.Error()
		}
	}
	return ""
}

// publicFailureCode keeps a specific Core code. Generic codes are replaced by
// the route code when the status matches the route's own outcome, so existing
// codes such as conversation_not_found keep their meaning.
func publicFailureCode(status int, coreCode string, routeStatus int, routeCode string) string {
	generic := coreCode == "" || coreCode == "not_found" || coreCode == "forbidden"
	switch {
	case !generic:
		return coreCode
	case status == routeStatus:
		return routeCode
	case status == http.StatusNotFound:
		return "not_found"
	case status == http.StatusForbidden:
		return "forbidden"
	default:
		return routeCode
	}
}

func routeFailureMessage(status, routeStatus int, routeMessage string) string {
	switch {
	case status == routeStatus:
		return routeMessage
	case status == http.StatusNotFound:
		return "The requested resource was not found"
	case status == http.StatusForbidden:
		return "The current account cannot access this resource"
	default:
		return routeMessage
	}
}

// temporarilyUnavailableCode derives the retryable code from a route code:
// fluctlights_unavailable -> fluctlights_temporarily_unavailable.
func temporarilyUnavailableCode(code string) string {
	scope := code
	for _, suffix := range []string{"_read_failed", "_not_found", "_unavailable", "_failed"} {
		if trimmed, ok := strings.CutSuffix(scope, suffix); ok {
			scope = trimmed
			break
		}
	}
	if scope == "" {
		scope = "service"
	}
	return scope + "_temporarily_unavailable"
}
