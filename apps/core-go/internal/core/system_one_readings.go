package core

import (
	"context"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// systemOneReadings asks several choice questions about one state in one
// System One batch and returns each question's leading option by candidate
// ID. A question System One could not answer admissibly reads "" — callers
// treat that as "no reading" and keep their default.
func (a *App) systemOneReadings(ctx context.Context, point string, scope decision.Scope, state string, candidates []decision.Candidate) (map[string]string, error) {
	readings := map[string]string{}
	service := a.systemOneService()
	if service == nil || len(candidates) == 0 {
		return readings, nil
	}
	if on, err := service.EnabledWithError(ctx, point); err != nil || !on {
		return readings, err
	}
	for index := range candidates {
		candidates[index].Point = point
	}
	results, err := service.DecideWithBatchState(ctx, point, scope, candidates, func([]decision.Candidate) string { return state })
	if err != nil {
		return readings, err
	}
	for index := range results {
		result := &results[index]
		id := result.Record.CandidateID
		reading := ""
		if _, admitErr := result.Admit(ctx); admitErr == nil {
			if answer, _ := result.AdmitAnswer(ctx); answer != nil {
				reading = replyOptionReading(answer.Probabilities)
			}
		}
		readings[id] = reading
		status := "original_used"
		if reading != "" {
			status = "applied"
		}
		_ = result.Finish(ctx, status, "reading:"+reading, "")
	}
	return readings, nil
}
