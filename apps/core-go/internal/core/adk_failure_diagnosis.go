package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// maxADKFailedToolAttempts bounds the per-termination summary. The complete
// per-call Tool events remain in diagnostic_events.
const maxADKFailedToolAttempts = 8

// adkToolResultProblem returns the bounded code of a Tool result that did not
// complete, or "" for a completed/accepted result. A handled result carrying a
// warning (for example invalid_arguments) executed no effect.
func adkToolResultProblem(status, errorCode string, output map[string]any) string {
	switch strings.TrimSpace(status) {
	case "failed", "rejected", "cancelled", "timeout":
		return firstString(strings.TrimSpace(errorCode), strings.TrimSpace(status))
	case "handled":
		return strings.TrimSpace(stringValue(output["warning_code"]))
	}
	return ""
}

// adkToolResultDetail is the bounded feedback Core returned to the model for an
// unsuccessful result (schema validation text, recovery hint). It never
// contains Tool arguments or model text.
func adkToolResultDetail(output map[string]any) string {
	detail := strings.TrimSpace(stringValue(output["detail"]))
	if detail == "" {
		detail = strings.TrimSpace(stringValue(output["recovery"]))
	}
	if detail == "" {
		return ""
	}
	return boundedOperationalCause(detail)
}

// adkFailedToolAttempts summarizes the unsuccessful Tool results of one ADK
// run so a failed run names the step, attempt and recorded cause. attempt is
// the 1-based position among results of the same capability.
func adkFailedToolAttempts(trace *ADKCapabilityTrace) []map[string]any {
	_, results := trace.Snapshot()
	attempts := map[string]int{}
	failed := []map[string]any{}
	for _, result := range results {
		name := strings.TrimSpace(result.CapabilityName)
		attempts[name]++
		output := mapValue(result.Output)
		code := adkToolResultProblem(result.Status, result.ErrorCode, output)
		if code == "" {
			continue
		}
		item := map[string]any{"capability": name, "call_id": strings.TrimSpace(result.CallID), "status": result.Status, "code": code, "attempt": attempts[name]}
		if detail := adkToolResultDetail(output); detail != "" {
			item["detail"] = detail
		}
		if identity, ok := trace.ModelIdentity(result.CallID); ok {
			if identity.ProviderRequestID != "" {
				item["model_call_id"] = identity.ProviderRequestID
			}
			if identity.ModelCallSequence > 0 {
				item["model_sequence"] = identity.ModelCallSequence
			}
		}
		failed = append(failed, item)
	}
	if len(failed) > maxADKFailedToolAttempts {
		failed = failed[len(failed)-maxADKFailedToolAttempts:]
	}
	return failed
}

// ownerTaskFailureDiagnosis reads the latest failed ADK termination recorded
// for the task's correlation (directly or through a child model run). It is a
// bounded projection: codes, counts, attempt positions and Core-authored
// feedback only, never prompts, responses or Tool arguments.
func (a *App) ownerTaskFailureDiagnosis(ctx context.Context, correlationID string) (map[string]any, error) {
	if strings.TrimSpace(correlationID) == "" {
		return nil, nil
	}
	var raw []byte
	var at time.Time
	err := a.DB.Pool().QueryRow(ctx, `SELECT jsonb_build_object(
		'stage',payload->'stage','reason',payload->'reason','iterations',payload->'iterations','tool_call_count',payload->'tool_call_count',
		'tool_result_count',payload->'tool_result_count','failed_tool_results',payload->'failed_tool_results','role',payload->'role',
		'model_call_id',payload->'model_call_id','finish_reason',payload#>'{response_metadata,finish_reason}'),created_at
		FROM public.diagnostic_events
		WHERE event_type='adk.run.termination' AND payload->>'status'='failed'
		AND (correlation_id=$1 OR correlation_id IN (SELECT DISTINCT correlation_id FROM public.diagnostic_model_runs WHERE metrics->>'parent_run_id'=$1))
		ORDER BY created_at DESC,id DESC LIMIT 1`, correlationID).Scan(&raw, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	diagnosis := map[string]any{"at": at.Format(time.RFC3339Nano)}
	for key, value := range decodeObject(raw) {
		if value != nil {
			diagnosis[key] = value
		}
	}
	return diagnosis, nil
}
