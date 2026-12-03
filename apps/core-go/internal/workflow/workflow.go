package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/core"
	"github.com/jackc/pgx/v5"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

const (
	LifecycleQueue                = "lifecycle"
	WorldEventQueue               = "world-events"
	CriticalLifecycleQueue        = "lifecycle-critical"
	MediaQueue                    = "media"
	InteractionQueue              = "interaction"
	VisualIdentityQueue           = "visual-identity"
	WorkerDeploymentName          = "fluctlight"
	DefaultWorkerBuildID          = "platform-v1"
	mediaActivityMaximumAttempts  = 3
	visualIdentityRetryDelay      = 5 * time.Second
	visualIdentityMaximumAttempts = 5
	visualIdentityHeartbeatEvery  = 10 * time.Second
	reflectionRetryDelay          = 5 * time.Minute
	reflectionMaximumAttempts     = 5
	goalEvaluationMaximumAttempts = 5
	wakeUpMaximumAttempts         = 5
	scheduleMaximumAttempts       = 3
	cognitionMaximumAttempts      = 3
	actionMaximumAttempts         = 5
	defaultWakeUpIntervalSeconds  = 10 * 60
	minWakeUpIntervalSeconds      = 10 * 60
	maxWakeUpIntervalSeconds      = 10 * 60
	dispatcherIntentOrder         = "CASE WHEN intent_type = 'persona.compile' THEN 0 WHEN intent_type LIKE 'cognition.%' THEN 0 WHEN intent_type LIKE 'media.%' THEN 1 WHEN intent_type LIKE 'schedule.%' THEN 2 WHEN intent_type LIKE 'wake_up.%' THEN 3 WHEN intent_type LIKE 'daily_review.%' THEN 4 WHEN intent_type LIKE 'autonomy.%' THEN 5 WHEN intent_type LIKE 'capability.%' THEN 6 WHEN intent_type LIKE 'reflection.%' THEN 7 WHEN intent_type LIKE 'visual_identity.%' THEN 8 ELSE 9 END"
	reconcileIntentQuery          = `SELECT intent_id,workflow_id,intent_type,payload,COALESCE(status,'pending'),COALESCE(attempt_count,0) FROM public.platform_workflow_intents WHERE intent_id > $2 AND ((status='pending' AND (next_attempt_at IS NULL OR next_attempt_at <= now())) OR status IN ('started','cancel_requested') OR (status='retry' AND (next_attempt_at IS NULL OR next_attempt_at <= now())) OR (status='failed' AND intent_type IN ('wake_up.current','schedule.current_day','wardrobe.initialize','cognition.processing','intention.trigger','autonomy.action','capability.action','reflection.run','goal.evaluate','goal.plan','visual_identity.initialize','persona.compile','conversation.segment','conversation.daily_memory')) OR (status='failed' AND intent_type='memory.embedding' AND (next_attempt_at IS NULL OR next_attempt_at <= now()) AND ` + memoryEmbeddingProviderAvailableSQL + `)) ORDER BY intent_id LIMIT $1`
)

// memoryEmbeddingProviderAvailableSQL gates the failed-embedding backfill.
// An intent pinned to an endpoint needs that endpoint; an unpinned one needs a
// configured embedding role. Without a provider, failed embeddings are not
// selected at all, so reconciliation neither churns Temporal nor dead-letters
// work that becomes runnable once an embedding model is configured.
const memoryEmbeddingProviderAvailableSQL = `(CASE WHEN COALESCE(platform_workflow_intents.payload->>'provider_endpoint_id','')='' THEN EXISTS(SELECT 1 FROM public.model_roles r JOIN public.provider_endpoints e ON e.id=r.provider_endpoint_id WHERE r.role='embedding' AND e.capability_status<>'failed') ELSE EXISTS(SELECT 1 FROM public.provider_endpoints e WHERE e.id=platform_workflow_intents.payload->>'provider_endpoint_id' AND e.capability_status<>'failed') END)`

const (
	memoryEmbeddingRetryBaseDelay = 5 * time.Minute
	memoryEmbeddingRetryMaxDelay  = 6 * time.Hour
)

// memoryEmbeddingRetryDelay backs off failed embedding backfills
// exponentially (5m, 10m, 20m ... capped at 6h). Embeddings are derived data,
// so retries never dead-letter; the cap bounds cost during a long outage.
func memoryEmbeddingRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := memoryEmbeddingRetryBaseDelay
	for step := 1; step < attempt; step++ {
		delay *= 2
		if delay >= memoryEmbeddingRetryMaxDelay {
			return memoryEmbeddingRetryMaxDelay
		}
	}
	return delay
}

func workflowIntentMaximumAttempts(intentType string) int {
	switch strings.TrimSpace(intentType) {
	case "studio.generate", "diary.generate", "media.delete", "schedule.owner":
		return 1
	case "goal.plan":
		return goalEvaluationMaximumAttempts
	case "goal.evaluate":
		return goalEvaluationMaximumAttempts
	case "reflection.run":
		return reflectionMaximumAttempts
	case "persona.owner_switch", "persona.compile":
		return cognitionMaximumAttempts
	case "cognition.processing":
		return cognitionMaximumAttempts
	case "autonomy.action", "capability.action":
		return actionMaximumAttempts
	case "intention.trigger":
		// An active scheduled activity may outlast a Provider outage. Its
		// domain state, rather than an attempt count, decides when retry ends.
		return 0
	case "memory.embedding":
		// Derived and idempotent: backfill after a provider outage is bounded by
		// memoryEmbeddingRetryDelay and the configured-provider gate, not by a
		// dead-letter count.
		return 0
	case "wake_up.current":
		return wakeUpMaximumAttempts
	case "schedule.current_day", "wardrobe.initialize":
		return scheduleMaximumAttempts
	default:
		return 0
	}
}

func workflowIntentRetryExhausted(intentType string, attemptCount int) bool {
	maximum := workflowIntentMaximumAttempts(intentType)
	return maximum > 0 && attemptCount >= maximum
}

func visualIdentityFailureIsTerminal(reason string) bool {
	if core.ProviderCapacityFailure(reason) {
		return false
	}
	text := strings.ToLower(reason)
	for _, needle := range []string{
		"insufficient_user_quota",
		"provider http 403",
		"provider http 401",
		"provider http 400",
		"status code 403",
		"status code 401",
		"status code 400",
		"http 403",
		"http 401",
		"invalid schema",
		"invalid_schema",
		"response_format",
	} {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func visualIdentityReconcileDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := visualIdentityRetryDelay
	for step := 1; step < attempt; step++ {
		if delay >= time.Minute {
			return time.Minute
		}
		delay *= 2
	}
	if delay > time.Minute {
		return time.Minute
	}
	return delay
}

func conversationLifecycleAwaitingNewRun(intentType, currentIntentStatus, terminalStatus string) bool {
	return conversationGenerationFencedIntent(intentType) &&
		(terminalStatus == "completed" || terminalStatus == "failed") &&
		(currentIntentStatus == "pending" || currentIntentStatus == "retry")
}

func conversationGenerationFencedIntent(intentType string) bool {
	return intentType == "conversation.segment" || intentType == "conversation.daily_memory"
}

// ApplicationService specifies the narrow operations invoked by Temporal activities.
// This decouples the workflow activities from the monolithic *core.App struct.
type ApplicationService interface {
	ProcessDailyReview(ctx context.Context, fluctlightID, localDate string) (map[string]any, error)
	ProcessWakeUp(ctx context.Context, fluctlightID string, cycle int) (map[string]any, error)
	ProcessCognitionInbox(ctx context.Context, inboxID string) (map[string]any, error)
	ProcessIntentionTrigger(ctx context.Context, intentionID string) (map[string]any, error)
	ResolveScheduledLifeActivity(ctx context.Context, activityID string) (map[string]any, error)
	ProcessMediaIntent(ctx context.Context, intentID string) (map[string]any, error)
	ProcessAutonomyAction(ctx context.Context, actionID string) (map[string]any, error)
	ProcessCapabilityAction(ctx context.Context, actionID string) (map[string]any, error)
	ProcessReflection(ctx context.Context, fluctlightID, triggerEventID string) (map[string]any, error)
	ProcessMemoryEmbeddingIntentAt(ctx context.Context, intentID, memoryID string, revision int, providerEndpointID, modelID string) (map[string]any, error)
	ProcessConversationSummaryIntent(ctx context.Context, intentID, fluctlightID, conversationID, sourceMessageID string, sourceSequence, fromSequence, toSequence int, sourceDigest string, sourceMessageRefs []string) (map[string]any, error)
	ProcessConversationSegmentIntentAt(ctx context.Context, intentID string, generation int64) (map[string]any, error)
	ProcessGoalEvaluationIntent(ctx context.Context, intentID string) (map[string]any, error)
	ProcessGoalPlanningIntent(ctx context.Context, intentID string) (map[string]any, error)
	ProcessConversationDailyMemoryIntentAt(ctx context.Context, intentID string, generation int64) (map[string]any, error)
	EnsureCurrentDaySchedule(ctx context.Context, fluctlightID string) (map[string]any, error)
	ProcessVisualIdentity(ctx context.Context, sessionID string) (map[string]any, error)
	EnsureVisualIdentityInitializationWithPersona(ctx context.Context, fluctlightID, personaID, visualIdentityID string, options map[string]any) (string, error)
	FailAutonomyAction(ctx context.Context, actionID, reason string) (map[string]any, error)
	RecordLifecycleDiagnosticBestEffort(ctx context.Context, diagnostic core.LifecycleDiagnostic)
	RecordMediaActivityFailure(ctx context.Context, intentID, sourceWorkflow, message string) error
}

var runtime struct {
	sync.RWMutex
	app ApplicationService
}

var workflowDiagnosticSampleState = struct {
	sync.Mutex
	last map[string]time.Time
}{last: map[string]time.Time{}}

func Configure(app ApplicationService) {
	runtime.Lock()
	defer runtime.Unlock()
	runtime.app = app
}

func app() ApplicationService { runtime.RLock(); defer runtime.RUnlock(); return runtime.app }

// WorkerDeploymentBuildID returns the immutable build identity used by every
// queue worker and by the deployment bootstrap. Keeping this resolution in one
// place prevents a Worker from registering one version while the bootstrap
// routes another version as current.
func WorkerDeploymentBuildID() string {
	buildID := strings.TrimSpace(os.Getenv("TEMPORAL_WORKER_BUILD_ID"))
	if buildID == "" {
		return DefaultWorkerBuildID
	}
	return buildID
}

// WorkerDeploymentVersionSetter is the minimal Temporal control seam used by
// the startup bootstrap. Keeping it narrow also makes retry behavior testable
// without replacing the workflow runtime or its task queues.
type WorkerDeploymentVersionSetter interface {
	SetCurrentVersion(context.Context, client.WorkerDeploymentSetCurrentVersionOptions) (client.WorkerDeploymentSetCurrentVersionResponse, error)
}

// EnsureWorkerDeploymentCurrentVersion makes a fresh Temporal namespace ready
// for application workflows. Worker Deployment versions are created lazily by
// the first poller, so this call retries until the versioned pollers have been
// observed. It is safe on every restart: setting the already-current version is
// an idempotent operation, while a missing/invalid poller fails readiness rather
// than allowing new intents to accumulate in the unversioned queue.
func EnsureWorkerDeploymentCurrentVersion(ctx context.Context, handle WorkerDeploymentVersionSetter, buildID string) error {
	return ensureWorkerDeploymentCurrentVersion(ctx, handle, buildID, 2*time.Second, 60)
}

func ensureWorkerDeploymentCurrentVersion(ctx context.Context, handle WorkerDeploymentVersionSetter, buildID string, retryInterval time.Duration, maxAttempts int) error {
	buildID = strings.TrimSpace(buildID)
	if buildID == "" {
		return fmt.Errorf("Temporal Worker Deployment build ID is empty")
	}
	if handle == nil {
		return fmt.Errorf("Temporal Worker Deployment handle is nil")
	}
	if retryInterval < 0 {
		retryInterval = 0
	}
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		_, err := handle.SetCurrentVersion(ctx, client.WorkerDeploymentSetCurrentVersionOptions{BuildID: buildID})
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt == maxAttempts-1 {
			break
		}
		timer := time.NewTimer(retryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("set Temporal Worker Deployment %q current version to %q: %w", WorkerDeploymentName, buildID, lastErr)
}

type Input struct {
	WorldID            string   `json:"world_id,omitempty"`
	DiaryAttemptID     string   `json:"diary_attempt_id,omitempty"`
	SystemOneOriginal  bool     `json:"kev_original,omitempty"`
	IntentID           string   `json:"intent_id"`
	CorrelationID      string   `json:"correlation_id"`
	CausationID        string   `json:"causation_id"`
	FluctlightID       string   `json:"fluctlight_id"`
	SessionID          string   `json:"session_id"`
	LocalDate          string   `json:"local_date"`
	Cycle              int      `json:"cycle"`
	IdleVersion        int      `json:"idle_version,omitempty"`
	IdleEpoch          string   `json:"idle_epoch,omitempty"`
	IdleSince          string   `json:"idle_since,omitempty"`
	IdleSlot           int      `json:"idle_slot,omitempty"`
	IdlePhase          string   `json:"idle_phase,omitempty"`
	ActionID           string   `json:"action_id"`
	MemoryID           string   `json:"memory_id"`
	Revision           int      `json:"revision"`
	ProviderEndpointID string   `json:"provider_endpoint_id"`
	ModelID            string   `json:"model_id"`
	InboxID            string   `json:"inbox_id"`
	IntentionID        string   `json:"intention_id"`
	ActivityID         string   `json:"activity_id"`
	DueAt              string   `json:"due_at"`
	ConversationID     string   `json:"conversation_id"`
	SourceMessageID    string   `json:"source_message_id"`
	SourceSequence     int      `json:"source_sequence"`
	FromSequence       int      `json:"from_sequence"`
	ToSequence         int      `json:"to_sequence"`
	SourceDigest       string   `json:"source_digest"`
	SourceGeneration   int64    `json:"source_generation,omitempty"`
	GenerationBound    bool     `json:"conversation_generation_bound,omitempty"`
	SourceMessageRefs  []string `json:"source_message_refs"`
}

// VisualIdentityWorkflow coordinates the image/vision/patch loop while the
// actual image provider remains owned by MediaWorkflow on the media queue.
// Continue-as-new keeps the orchestration history bounded; all durable state
// and candidate assets live in the Core-owned PostgreSQL tables.
func VisualIdentityWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 20 * time.Minute, HeartbeatTimeout: 30 * time.Second, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	if input.SessionID == "" {
		return nil, fmt.Errorf("visual identity session is required")
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessVisualIdentityActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	status := stringValue(result["status"])
	if status == "completed" || status == "failed" || status == "cancelled" || status == "awaiting_review" {
		return result, nil
	}
	stage := stringValue(result["stage"])
	if stage == "image_submission_unknown" || stage == "character_sheet_submission_unknown" {
		version := workflow.GetVersion(ctx, "visual-media-submission-unknown-pause", workflow.DefaultVersion, 1)
		if version != workflow.DefaultVersion {
			// A person must review the uncertain submission before the parent
			// continues. Replaying older workflow histories keeps their old path.
			control.paused = true
		}
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	if err := workflow.Sleep(ctx, 5*time.Second); err != nil {
		return nil, err
	}
	return nil, workflow.NewContinueAsNewError(ctx, VisualIdentityWorkflow, input)
}

// WakeUpWorkflow executes one internal-life cycle. The next cycle is released
// by the Redis debounce hint after the configured quiet period; PostgreSQL and
// the stable workflow intent remain the durable authorities.
func WakeUpWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessWakeUpActivity, input).Get(ctx, &result); err != nil {
		// A failed cycle is reconciled as a retryable intent. Do not schedule a
		// next quiet-period key when no wake-up fact was committed.
		return nil, err
	}
	version := workflow.GetVersion(ctx, "kev-wakeup-deferral", workflow.DefaultVersion, 1)
	if stringValue(result["status"]) == "deferred" && version == workflow.DefaultVersion {
		input.SystemOneOriginal = true
		if err := workflow.ExecuteActivity(ctx, ProcessWakeUpActivity, input).Get(ctx, &result); err != nil {
			return nil, err
		}
	}
	if version != workflow.DefaultVersion && stringValue(result["status"]) == "deferred" {
		manual, err := systemOneWakeUpWait(ctx, systemOneWorkflowDelay(ctx, result))
		if err != nil {
			return nil, err
		}
		if manual {
			input.SystemOneOriginal = true
		}
		return nil, workflow.NewContinueAsNewError(ctx, WakeUpWorkflow, input)
	}
	if stringValue(result["status"]) == "inactive" {
		return result, nil
	}
	return result, nil
}

func wakeUpInterval(result map[string]any) time.Duration {
	seconds := defaultWakeUpIntervalSeconds
	if raw, ok := result["interval_seconds"]; ok {
		if parsed, valid := wakeUpNumber(raw); valid {
			seconds = int(parsed)
		}
	}
	if seconds < minWakeUpIntervalSeconds {
		seconds = minWakeUpIntervalSeconds
	}
	if seconds > maxWakeUpIntervalSeconds {
		seconds = maxWakeUpIntervalSeconds
	}
	return time.Duration(seconds) * time.Second
}

func wakeUpNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func CognitionProcessingWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessCognitionActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	watchReply := workflow.GetVersion(ctx, "cognition-reply-deadline-v1", workflow.DefaultVersion, 1)
	if stringValue(result["status"]) == "retry_scheduled" {
		delay := 15 * time.Second
		if seconds, ok := result["retry_after_seconds"].(float64); ok && seconds > 0 && seconds <= 60 {
			delay = time.Duration(seconds) * time.Second
		}
		if err := workflow.Sleep(ctx, delay); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, CognitionProcessingWorkflow, input)
	}
	if stringValue(result["status"]) == "waiting_for_agent" || watchReply >= 1 && stringValue(result["status"]) == "waiting_reply" {
		if err := workflow.Sleep(ctx, 5*time.Second); err != nil {
			return nil, err
		}
		if err := control.waitUntilResumed(ctx); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, CognitionProcessingWorkflow, input)
	}
	// Old histories keep their recorded successful completion; new executions
	// must not turn a durable business failure into Temporal success.
	if workflow.GetVersion(ctx, "cognition-business-outcome-v1", workflow.DefaultVersion, 1) >= 1 && stringValue(result["status"]) == "failed" {
		return nil, temporal.NewNonRetryableApplicationError("聊天回合未完成", "cognition_business_failed", nil, stringValue(result["error_code"]))
	}
	return result, nil
}

// IntentionTriggerWorkflow owns the durable wait/reassessment boundary for a
// typed Intention. Time triggers sleep on Temporal history; event and semantic
// triggers periodically ask Core whether a new authoritative fact exists.
func IntentionTriggerWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 5 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	if input.IntentionID == "" {
		return nil, fmt.Errorf("intention id is required")
	}
	if input.ActivityID != "" {
		if input.DueAt != "" {
			dueAt, parseErr := time.Parse(time.RFC3339Nano, input.DueAt)
			if parseErr != nil {
				return nil, fmt.Errorf("activity due_at invalid: %w", parseErr)
			}
			if delay := dueAt.Sub(workflow.Now(ctx)); delay > 0 {
				if err := workflow.Sleep(ctx, delay); err != nil {
					return nil, err
				}
			}
		}
		var resolved map[string]any
		if err := workflow.ExecuteActivity(ctx, ResolveScheduledLifeActivityActivity, input).Get(ctx, &resolved); err != nil {
			return nil, err
		}
		if status := stringValue(resolved["status"]); status == "deferred" || status == "pending" || status == "in_progress" {
			input.DueAt = stringValue(resolved["not_before"])
			if input.DueAt == "" {
				return nil, fmt.Errorf("scheduled activity retry boundary missing")
			}
			return nil, workflow.NewContinueAsNewError(ctx, IntentionTriggerWorkflow, input)
		}
		return resolved, nil
	}
	if input.DueAt != "" {
		dueAt, parseErr := time.Parse(time.RFC3339Nano, input.DueAt)
		if parseErr != nil {
			return nil, fmt.Errorf("intention due_at invalid: %w", parseErr)
		}
		if delay := dueAt.Sub(workflow.Now(ctx)); delay > 0 {
			if err := workflow.Sleep(ctx, delay); err != nil {
				return nil, err
			}
		}
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessIntentionTriggerActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	version := workflow.GetVersion(ctx, "scheduled-intention-activity-followup", workflow.DefaultVersion, 1)
	if version != workflow.DefaultVersion && stringValue(result["status"]) == "activity_started" {
		input.ActivityID = stringValue(result["activity_id"])
		input.DueAt = stringValue(result["not_before"])
		if input.ActivityID == "" || input.DueAt == "" {
			return nil, fmt.Errorf("scheduled activity start returned no identity or boundary")
		}
		return nil, workflow.NewContinueAsNewError(ctx, IntentionTriggerWorkflow, input)
	}
	if stringValue(result["status"]) == "pending" {
		if err := workflow.Sleep(ctx, time.Minute); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, IntentionTriggerWorkflow, input)
	}
	return result, nil
}

func PlatformControlWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var stop bool
	stopCh := workflow.GetSignalChannel(ctx, "stop")
	workflow.Go(ctx, func(ctx workflow.Context) {
		stopCh.Receive(ctx, &stop)
	})
	if err := workflow.Await(ctx, func() bool { return stop }); err != nil {
		return nil, err
	}
	return map[string]any{"status": "stopped", "intent_id": input.IntentID}, nil
}

func DailyReviewWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessDailyReviewActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if dailyReviewNeedsRetry(result) {
		// Activation enqueues schedule generation and daily review together.
		// If the review observes the schedule before it is accepted, keep the
		// durable workflow alive and retry after the schedule workflow has had a
		// chance to settle instead of losing the only daily contact decision. A
		// stale activation date must not be carried into the retry: schedule
		// generation always owns the current local day, so let the activity
		// recalculate it after the bounded wait.
		if err := workflow.Sleep(ctx, 5*time.Minute); err != nil {
			return nil, err
		}
		next := input
		next.LocalDate = ""
		return nil, workflow.NewContinueAsNewError(ctx, DailyReviewWorkflow, next)
	}
	if stringValue(result["status"]) == "inactive" {
		return result, nil
	}
	// A date-scoped daily-review workflow is one-shot after that date settles.
	// The next accepted local-day Schedule creates the next date-scoped intent;
	// keeping this workflow alive would accumulate one permanent reviewer per day.
	return result, nil
}

func dailyReviewNeedsRetry(result map[string]any) bool {
	return stringValue(result["status"]) == "pending"
}

func MediaWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 20 * time.Minute, HeartbeatTimeout: 30 * time.Second, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: mediaActivityMaximumAttempts}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := control.waitUntilResumed(ctx); err != nil {
			return nil, err
		}
		var result map[string]any
		if err := workflow.ExecuteActivity(ctx, ProcessMediaActivity, input).Get(ctx, &result); err != nil {
			return nil, err
		}
		if stringValue(result["status"]) == "quality_retry" {
			if attempt == 0 {
				continue
			}
			return nil, fmt.Errorf("media quality retry loop exceeded")
		}
		return result, nil
	}
	return nil, fmt.Errorf("media workflow completed without a result")
}

func CurrentDayScheduleWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	// Initial schedule generation is a real structured Provider call and may
	// take several minutes on a local model. The previous 30s activity timeout
	// cancelled every first attempt before the Provider could respond.
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, EnsureCurrentDayScheduleActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	result["intent_id"] = input.IntentID
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	if stringValue(result["status"]) == "pending" {
		if err := workflow.Sleep(ctx, 5*time.Minute); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, CurrentDayScheduleWorkflow, input)
	}
	if stringValue(result["status"]) == "inactive" {
		return result, nil
	}
	// Keep the stable lifecycle workflow alive across local-day boundaries. The
	// activity supplies the canonical timezone; workflow.Now is deterministic
	// and the timer survives Worker restarts without wall-clock calls in the
	// workflow body.
	timezone := stringValue(result["timezone"])
	// Older histories can replay the former 24-hour fallback. New cycles fail
	// visibly instead of silently drifting when an activity loses its timezone.
	if workflow.GetVersion(ctx, "schedule-midnight-timezone-required", workflow.DefaultVersion, 1) != workflow.DefaultVersion {
		if strings.TrimSpace(timezone) == "" {
			return nil, errors.New("schedule_timezone_missing")
		}
		if _, err := time.LoadLocation(timezone); err != nil {
			return nil, fmt.Errorf("schedule_timezone_invalid: %w", err)
		}
	}
	delay := nextLocalMidnightDelay(workflow.Now(ctx), timezone)
	if err := workflow.Sleep(ctx, delay); err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	return nil, workflow.NewContinueAsNewError(ctx, CurrentDayScheduleWorkflow, input)
}

func nextLocalMidnightDelay(now time.Time, timezone string) time.Duration {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return 24 * time.Hour
	}
	localNow := now.In(location)
	next := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location).AddDate(0, 0, 1)
	delay := next.Sub(now)
	if delay < time.Second {
		return time.Second
	}
	return delay
}

type workflowControl struct {
	paused         bool
	pauseConsumed  bool
	resumeConsumed bool
}

func registerWorkflowControl(ctx workflow.Context) (*workflowControl, error) {
	// Keep an explicit replay marker for every long-lived workflow. Existing
	// histories resolve to DefaultVersion; new histories carry version 1 so a
	// future contract change can branch deterministically with GetVersion.
	_ = workflow.GetVersion(ctx, "go-core-workflow-contract", workflow.DefaultVersion, 1)
	control := &workflowControl{}
	if err := workflow.SetQueryHandler(ctx, "status", func() (string, error) {
		if control.paused {
			return "paused", nil
		}
		return "running", nil
	}); err != nil {
		return nil, err
	}
	pauseCh := workflow.GetSignalChannel(ctx, "pause")
	resumeCh := workflow.GetSignalChannel(ctx, "resume")

	version := workflow.GetVersion(ctx, "repeated-owner-workflow-controls", workflow.DefaultVersion, 1)
	if err := workflow.SetQueryHandler(ctx, "control_capabilities", func() ([]string, error) {
		actions := []string{}
		if version != workflow.DefaultVersion || !control.pauseConsumed {
			actions = append(actions, "pause")
		}
		if version != workflow.DefaultVersion || !control.resumeConsumed {
			actions = append(actions, "resume")
		}
		return actions, nil
	}); err != nil {
		return nil, err
	}
	if version == workflow.DefaultVersion {
		workflow.Go(ctx, func(ctx workflow.Context) {
			var ignored any
			pauseCh.Receive(ctx, &ignored)
			if ctx.Err() == nil {
				control.paused = true
				control.pauseConsumed = true
			}
		})
		workflow.Go(ctx, func(ctx workflow.Context) {
			var ignored any
			resumeCh.Receive(ctx, &ignored)
			if ctx.Err() == nil {
				control.paused = false
				control.resumeConsumed = true
			}
		})
	} else {
		// Repeated receives survive replay. Commands permit resume only after the
		// previous pause is observed, so opposite signals are not queued blindly.
		workflow.Go(ctx, func(ctx workflow.Context) {
			selector := workflow.NewSelector(ctx)
			selector.AddReceive(pauseCh, func(ch workflow.ReceiveChannel, more bool) {
				var ignored any
				ch.Receive(ctx, &ignored)
				if ctx.Err() == nil {
					control.paused = true
				}
			})
			selector.AddReceive(resumeCh, func(ch workflow.ReceiveChannel, more bool) {
				var ignored any
				ch.Receive(ctx, &ignored)
				if ctx.Err() == nil {
					control.paused = false
				}
			})
			for ctx.Err() == nil {
				selector.Select(ctx)
			}
		})
	}

	return control, nil
}

func (control *workflowControl) waitUntilResumed(ctx workflow.Context) error {
	return workflow.Await(ctx, func() bool { return !control.paused })
}

func AutonomyActionWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessAutonomyActionActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func CapabilityActionWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessCapabilityActionActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func ReflectionWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessReflectionActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	version := workflow.GetVersion(ctx, "kev-reflection-deferral", workflow.DefaultVersion, 1)
	if stringValue(result["status"]) == "deferred" && version == workflow.DefaultVersion {
		input.SystemOneOriginal = true
		if err := workflow.ExecuteActivity(ctx, ProcessReflectionActivity, input).Get(ctx, &result); err != nil {
			return nil, err
		}
	}
	if version != workflow.DefaultVersion && stringValue(result["status"]) == "deferred" {
		if err := workflow.Sleep(ctx, systemOneWorkflowDelay(ctx, result)); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, ReflectionWorkflow, input)
	}
	return result, nil
}

// Goal evaluation owns a bounded assessment, not a second execution runtime.
func GoalEvaluationWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessGoalEvaluationActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if stringValue(result["status"]) == "deferred" {
		if err := workflow.Sleep(ctx, systemOneVersionedDelay(ctx, result, "kev-GoalEvaluationWorkflow-timer")); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, GoalEvaluationWorkflow, input)
	}
	return result, nil
}

func ProcessGoalEvaluationActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessGoalEvaluationIntent(ctx, input.IntentID)
}

func GoalPlanningWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessGoalPlanningActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if stringValue(result["status"]) == "deferred" {
		if err := workflow.Sleep(ctx, systemOneVersionedDelay(ctx, result, "kev-GoalPlanningWorkflow-timer")); err != nil {
			return nil, err
		}
		return nil, workflow.NewContinueAsNewError(ctx, GoalPlanningWorkflow, input)
	}
	return result, nil
}

func ProcessGoalPlanningActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessGoalPlanningIntent(ctx, input.IntentID)
}

func MemoryEmbeddingWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessMemoryEmbeddingActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func ConversationSummaryWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	control, err := registerWorkflowControl(ctx)
	if err != nil {
		return nil, err
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	if input.IntentID == "" || input.FluctlightID == "" || input.ConversationID == "" || input.SourceMessageID == "" || input.SourceSequence < 1 || input.FromSequence < 1 || input.ToSequence < input.FromSequence || input.ToSequence > input.SourceSequence || input.SourceDigest == "" || len(input.SourceMessageRefs) == 0 {
		return nil, fmt.Errorf("conversation summary input is invalid")
	}
	var result map[string]any
	for {
		if err := workflow.ExecuteActivity(ctx, ProcessConversationSummaryActivity, input).Get(ctx, &result); err != nil {
			return nil, err
		}
		if result["status"] != "pending" {
			break
		}
		due, err := time.Parse(time.RFC3339Nano, fmt.Sprint(result["next_due_at"]))
		if err != nil {
			return nil, fmt.Errorf("conversation summary pending time invalid: %w", err)
		}
		delay := due.Sub(workflow.Now(ctx))
		if delay <= 0 {
			delay = time.Second
		}
		if err := workflow.Sleep(ctx, delay); err != nil {
			return nil, err
		}
		if err := control.waitUntilResumed(ctx); err != nil {
			return nil, err
		}
	}
	if err := control.waitUntilResumed(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func ConversationSegmentWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessConversationSegmentActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func ConversationDailyMemoryWorkflow(ctx workflow.Context, input Input) (map[string]any, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}})
	var result map[string]any
	if err := workflow.ExecuteActivity(ctx, ProcessConversationDailyMemoryActivity, input).Get(ctx, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func ProcessDailyReviewActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessDailyReview(ctx, input.FluctlightID, input.LocalDate)
}

func ProcessWakeUpActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	if input.SystemOneOriginal {
		ctx = core.WithSystemOneOriginal(ctx)
	}
	ctx, input = prepareActivityLifecycleContext(ctx, input, "wake_up")
	ctx = core.WithLifecycleIntentID(ctx, input.IntentID)
	ctx = core.WithWakeUpIdleEpoch(ctx, input.IdleEpoch)
	ctx = core.WithWakeUpCycle(ctx, input.Cycle)
	ctx = core.WithProviderCancellationKey(ctx, core.WakeUpProviderCancellationMarker(input.FluctlightID, input.Cycle))
	recordActivityLifecycle(application, ctx, input, "wake_up", core.LifecycleTransitionActivityStarted, "running", "activity_started", nil)
	slog.Default().Info("Go Worker wake-up activity started", "fluctlight_id", input.FluctlightID, "cycle", input.Cycle, "correlation_id", input.CorrelationID)
	result, err := application.ProcessWakeUp(ctx, input.FluctlightID, input.Cycle)
	if err != nil {
		recordActivityLifecycle(application, ctx, input, "wake_up", core.LifecycleTransitionFailed, "failed", "wake_up_activity_failed", err)
		errorCode, errorReason := core.ProviderErrorInfo(err)
		logAttrs := []any{"fluctlight_id", input.FluctlightID, "cycle", input.Cycle, "correlation_id", input.CorrelationID, "error_type", fmt.Sprintf("%T", err), "error_code", errorCode}
		if errorReason != "" {
			logAttrs = append(logAttrs, "error_reason", errorReason)
		}
		slog.Default().Error("Go Worker wake-up activity failed", logAttrs...)
	} else {
		transition, status, reason := wakeUpLifecycleOutcome(result)
		recordActivityLifecycle(application, ctx, input, "wake_up", transition, status, reason, nil)
		slog.Default().Info("Go Worker wake-up activity completed", "fluctlight_id", input.FluctlightID, "cycle", input.Cycle, "correlation_id", input.CorrelationID, "status", stringValue(result["status"]))
	}
	return result, err
}

func ProcessCognitionActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessCognitionInbox(ctx, input.InboxID)
}

func ProcessIntentionTriggerActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessIntentionTrigger(ctx, input.IntentionID)
}

func ResolveScheduledLifeActivityActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ResolveScheduledLifeActivity(ctx, input.ActivityID)
}

func PlatformControlActivity(ctx context.Context, input Input) (map[string]any, error) {
	return map[string]any{"status": "ready", "intent_id": input.IntentID}, nil
}

func ProcessMediaActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	result, err := application.ProcessMediaIntent(ctx, input.IntentID)
	if err != nil {
		// Keep the durable media target truthful after Temporal exhausts its
		// bounded activity retries. The workflow intent reconciliation records
		// the execution failure separately; this row is what product reads. Save
		// the bounded application error before reconciliation can replace it with
		// the generic workflow_terminal_failure fallback.
		activityErr := mediaActivityFailure(err)
		var nonretryable *temporal.ApplicationError
		terminal := !activity.IsActivity(ctx) || activity.GetInfo(ctx).Attempt >= mediaActivityMaximumAttempts || errors.As(activityErr, &nonretryable) && nonretryable.NonRetryable()
		if terminal {
			message := boundedTemporalFailureMessage(&failurepb.Failure{Message: err.Error()})
			if message != "" {
				originWorkflow := ""
				if activity.IsActivity(ctx) {
					originWorkflow = activity.GetInfo(ctx).WorkflowExecution.ID
				}
				if repairErr := application.RecordMediaActivityFailure(ctx, input.IntentID, originWorkflow, message); repairErr != nil {
					slog.Default().Warn("Go Worker could not persist terminal media failure", "intent_id", input.IntentID, "error", repairErr)
				}
			}
		}
		return nil, activityErr
	}
	return result, nil
}

func ProcessAutonomyActionActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return processActionActivity(application, ctx, input, "autonomy", application.ProcessAutonomyAction)
}

func ProcessCapabilityActionActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return processActionActivity(application, ctx, input, "capability", application.ProcessCapabilityAction)
}

func processActionActivity(application ApplicationService, ctx context.Context, input Input, surface string, execute func(context.Context, string) (map[string]any, error)) (map[string]any, error) {
	ctx, input = prepareActivityLifecycleContext(ctx, input, surface)
	recordActivityLifecycle(application, ctx, input, surface, core.LifecycleTransitionActivityStarted, "running", "activity_started", nil)
	result, err := execute(ctx, input.ActionID)
	if err != nil {
		recordActivityLifecycle(application, ctx, input, surface, core.LifecycleTransitionFailed, "failed", "action_activity_failed", err)
		return nil, err
	}
	transition, status, reason := actionLifecycleOutcome(result)
	recordActivityLifecycle(application, ctx, input, surface, transition, status, reason, nil)
	return result, nil
}

func actionLifecycleOutcome(result map[string]any) (core.LifecycleTransition, string, string) {
	status := firstString(result["status"], firstString(result["action_status"], "completed"))
	transition := core.LifecycleTransitionCompletedNoop
	if status == "completed" {
		transition = core.LifecycleTransitionCompletedActionable
	}
	return transition, status, firstString(result["reason"], firstString(result["error_code"], "action_settled"))
}

func ProcessReflectionActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	if input.SystemOneOriginal {
		ctx = core.WithSystemOneOriginal(ctx)
	}
	ctx, input = prepareActivityLifecycleContext(ctx, input, "reflection")
	ctx = core.WithLifecycleIntentID(ctx, input.IntentID)
	ctx = core.WithProviderCancellationKey(ctx, core.ReflectionProviderCancellationMarker(input.IntentID))
	recordActivityLifecycle(application, ctx, input, "reflection", core.LifecycleTransitionActivityStarted, "running", "activity_started", nil)
	result, err := application.ProcessReflection(ctx, input.FluctlightID, input.CorrelationID)
	if err != nil {
		recordActivityLifecycle(application, ctx, input, "reflection", core.LifecycleTransitionFailed, "failed", "reflection_activity_failed", err)
		return nil, err
	}
	transition, status, reason := reflectionLifecycleOutcome(result)
	recordActivityLifecycle(application, ctx, input, "reflection", transition, status, reason, nil)
	return result, nil
}

func wakeUpLifecycleOutcome(result map[string]any) (core.LifecycleTransition, string, string) {
	transition := core.LifecycleTransitionCompletedNoop
	status := stringValue(result["status"])
	if status == "queued" {
		transition = core.LifecycleTransitionQueued
	} else if actionType := stringValue(result["action_type"]); status == "completed" && actionType != "" && actionType != "no_op" {
		transition = core.LifecycleTransitionCompletedActionable
	}
	return transition, status, firstString(result["reason"], "wake_up_completed")
}

func reflectionLifecycleOutcome(result map[string]any) (core.LifecycleTransition, string, string) {
	transition := core.LifecycleTransitionCompletedNoop
	status := stringValue(result["status"])
	if status == "applied" {
		transition = core.LifecycleTransitionCompletedActionable
	}
	return transition, status, firstString(result["reason"], firstString(status, "reflection_completed"))
}

func prepareActivityLifecycleContext(ctx context.Context, input Input, surface string) (context.Context, Input) {
	input.CorrelationID = lifecycleCorrelationForIntent(input.IntentID, surface, input)
	ctx = core.WithProviderCorrelation(ctx, input.CorrelationID)
	if activity.IsActivity(ctx) {
		info := activity.GetInfo(ctx)
		attemptIdentity := strings.Join([]string{
			info.WorkflowExecution.RunID,
			info.ActivityID,
			fmt.Sprint(info.Attempt),
		}, ":")
		ctx = core.WithProviderAttemptIdentity(ctx, attemptIdentity)
	}
	return ctx, input
}

func recordActivityLifecycle(application ApplicationService, ctx context.Context, input Input, surface string, transition core.LifecycleTransition, status, reason string, activityErr error) {
	if application == nil {
		return
	}
	info := activity.Info{}
	if activity.IsActivity(ctx) {
		info = activity.GetInfo(ctx)
	}
	application.RecordLifecycleDiagnosticBestEffort(ctx, activityLifecycleDiagnostic(input, surface, transition, status, reason, activityErr, info))
}

func activityLifecycleDiagnostic(input Input, surface string, transition core.LifecycleTransition, status, reason string, activityErr error, info activity.Info) core.LifecycleDiagnostic {
	diagnostic := core.LifecycleDiagnostic{
		Surface: surface, Transition: transition,
		FluctlightID: input.FluctlightID, CorrelationID: input.CorrelationID,
		CausationID: input.CausationID, IntentID: input.IntentID,
		WorkflowID: info.WorkflowExecution.ID, RunID: info.WorkflowExecution.RunID,
		ActivityType: info.ActivityType.Name, ActivityID: info.ActivityID,
		Stage: "activity", Status: status, ReasonCode: reason,
		Attempt: int(info.Attempt),
	}
	if diagnostic.CorrelationID == "" {
		diagnostic.CorrelationID = lifecycleCorrelationForIntent(input.IntentID, surface, input)
	}
	if activityErr != nil {
		diagnostic.Severity = "error"
		diagnostic.ErrorCategory = "activity"
		diagnostic.ErrorCode = reason
		diagnostic.Retryable = true
		diagnostic.SafeCause = safeActivityErrorCause(activityErr)
		if providerCode := core.ProviderErrorCode(activityErr); providerCode == "tool_call_invalid" {
			diagnostic.ErrorCode = providerCode
		}
	}
	return diagnostic
}

// safeActivityErrorCause keeps Provider protocol failures diagnosable without
// copying model-controlled call IDs, names, or arguments into lifecycle rows.
// Other activity errors retain the existing bounded Temporal leaf message.
func safeActivityErrorCause(err error) string {
	if err == nil {
		return ""
	}
	code, reason := core.ProviderErrorInfo(err)
	if code == "tool_call_invalid" {
		if reason != "" {
			return code + ": " + reason
		}
		return code
	}
	return boundedTemporalFailureMessage(&failurepb.Failure{Message: err.Error()})
}

func ProcessMemoryEmbeddingActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessMemoryEmbeddingIntentAt(ctx, input.IntentID, input.MemoryID, input.Revision, input.ProviderEndpointID, input.ModelID)
}

func ProcessConversationSummaryActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessConversationSummaryIntent(ctx, input.IntentID, input.FluctlightID, input.ConversationID, input.SourceMessageID, input.SourceSequence, input.FromSequence, input.ToSequence, input.SourceDigest, input.SourceMessageRefs)
}

func ProcessConversationSegmentActivity(ctx context.Context, input Input) (map[string]any, error) {
	if !input.GenerationBound {
		return nil, errors.New("conversation_segment_legacy_workflow_unbound")
	}
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessConversationSegmentIntentAt(ctx, input.IntentID, input.SourceGeneration)
}

func ProcessConversationDailyMemoryActivity(ctx context.Context, input Input) (map[string]any, error) {
	if !input.GenerationBound {
		return nil, errors.New("conversation_daily_memory_legacy_workflow_unbound")
	}
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.ProcessConversationDailyMemoryIntentAt(ctx, input.IntentID, input.SourceGeneration)
}

func EnsureCurrentDayScheduleActivity(ctx context.Context, input Input) (map[string]any, error) {
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	return application.EnsureCurrentDaySchedule(ctx, input.FluctlightID)
}

func ProcessVisualIdentityActivity(ctx context.Context, input Input) (map[string]any, error) {
	stopHeartbeat := startVisualIdentityHeartbeat(ctx, input.SessionID)
	defer stopHeartbeat()
	activity.RecordHeartbeat(ctx, map[string]any{"session_id": input.SessionID, "phase": "loading"})
	application := app()
	if application == nil {
		return nil, fmt.Errorf("Go Core Worker is not configured")
	}
	ctx, input = prepareActivityLifecycleContext(ctx, input, "visual_identity")
	recordActivityLifecycle(application, ctx, input, "visual_identity", core.LifecycleTransitionActivityStarted, "running", "activity_started", nil)
	result, err := application.ProcessVisualIdentity(ctx, input.SessionID)
	if err != nil {
		recordActivityLifecycle(application, ctx, input, "visual_identity", core.LifecycleTransitionFailed, "failed", "visual_identity_activity_failed", err)
		return nil, err
	}
	transition := core.LifecycleTransitionCompletedNoop
	status := firstString(result["status"], "waiting")
	if status == "completed" {
		transition = core.LifecycleTransitionCompletedActionable
	} else if status == "waiting" || status == "queued" || status == "running" {
		transition = core.LifecycleTransitionQueued
	}
	recordActivityLifecycle(application, ctx, input, "visual_identity", transition, status, firstString(result["error_code"], firstString(result["stage"], "visual_identity_checkpoint")), nil)
	return result, nil
}

func startVisualIdentityHeartbeat(ctx context.Context, sessionID string) func() {
	if !activity.IsActivity(ctx) {
		return func() {}
	}
	heartbeatCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(visualIdentityHeartbeatEvery)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				activity.RecordHeartbeat(heartbeatCtx, map[string]any{"session_id": sessionID, "phase": "in_flight"})
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// StartWorkers starts exactly one worker per canonical task queue and returns a
// fatal-error channel. WakeUp and Reflection use an isolated critical lane;
// their registrations remain on the general lifecycle lane so histories that
// were scheduled there before the isolation can still complete. The caller
// must terminate the process when the fatal-error channel receives an error;
// otherwise a live-but-not-polling Worker would silently leave durable intents
// stuck in PostgreSQL.
// Explicit restart and context shutdown share one physical SDK stop. The SDK
// worker's Stop method may close channels and is not safe to call twice.
type managedWorker struct {
	worker.Worker
	stopOnce sync.Once
}

func (w *managedWorker) Stop() { w.stopOnce.Do(w.Worker.Stop) }

func StartWorkers(ctx context.Context, temporalClient client.Client, logger *slog.Logger) ([]worker.Worker, <-chan error, error) {
	if logger == nil {
		logger = slog.Default()
	}
	queues := []string{LifecycleQueue, WorldEventQueue, CriticalLifecycleQueue, MediaQueue, InteractionQueue, VisualIdentityQueue, ReplyContinuationQueue}
	workers := make([]worker.Worker, 0, len(queues))
	fatalErrors := make(chan error, len(queues))
	buildID := WorkerDeploymentBuildID()
	for _, queue := range queues {
		// General lifecycle work keeps two slots. WakeUp and Reflection receive
		// two additional slots on CriticalLifecycleQueue, so Provider-backed
		// Daily Review/Schedule/Summary work cannot consume their capacity.
		concurrency := 2
		if queue == CriticalLifecycleQueue {
			concurrency = 2
		}
		if queue == MediaQueue {
			concurrency = 1
		}
		if queue == VisualIdentityQueue {
			concurrency = 1
		}
		if queue == InteractionQueue {
			concurrency = 2
		}
		w := worker.New(temporalClient, queue, worker.Options{
			MaxConcurrentActivityExecutionSize: concurrency,
			DeploymentOptions: worker.DeploymentOptions{
				UseVersioning: true,
				Version: worker.WorkerDeploymentVersion{
					DeploymentName: WorkerDeploymentName,
					BuildID:        buildID,
				},
				DefaultVersioningBehavior: workflow.VersioningBehaviorAutoUpgrade,
			},
			OnFatalError: func(err error) {
				select {
				case fatalErrors <- err:
				default:
				}
			},
		})
		switch queue {
		case WorldEventQueue:
			w.RegisterWorkflow(WorldEventGenerationWorkflow)
			w.RegisterActivity(GenerateWorldEventActivity)
		case LifecycleQueue:
			// Owner-request cognition has independent capacity from private chat.
			// Keep the interaction registrations for pre-isolation histories.
			w.RegisterWorkflow(CognitionProcessingWorkflow)
			w.RegisterActivity(ProcessCognitionActivity)
			w.RegisterWorkflow(OwnerScheduleWorkflow)
			w.RegisterActivity(ProcessOwnerScheduleActivity)
			w.RegisterWorkflow(WardrobePreparationWorkflow)
			w.RegisterActivity(ProcessWardrobePreparationActivity)
			w.RegisterWorkflow(StudioWorkflow)
			w.RegisterActivity(ProcessStudioActivity)
			w.RegisterWorkflow(DiaryWorkflow)
			w.RegisterActivity(ProcessDiaryActivity)
			// Keep WakeUp and Reflection registered here until every history that
			// predates CriticalLifecycleQueue has completed or been drained.
			w.RegisterWorkflow(WakeUpWorkflow)
			w.RegisterWorkflow(DailyReviewWorkflow)
			w.RegisterWorkflow(CurrentDayScheduleWorkflow)
			w.RegisterWorkflow(ReflectionWorkflow)
			w.RegisterWorkflow(IntentionTriggerWorkflow)
			w.RegisterWorkflow(ActivityResolutionWorkflow)
			w.RegisterWorkflow(MemoryEmbeddingWorkflow)
			w.RegisterWorkflow(OwnerPersonaSwitchWorkflow)
			w.RegisterWorkflow(PersonaPreparationWorkflow)
			w.RegisterWorkflow(ConversationSummaryWorkflow)
			w.RegisterWorkflow(ConversationSegmentWorkflow)
			w.RegisterWorkflow(GoalEvaluationWorkflow)
			w.RegisterWorkflow(GoalPlanningWorkflow)
			w.RegisterWorkflow(ConversationDailyMemoryWorkflow)
			w.RegisterWorkflow(PlatformControlWorkflow)
			w.RegisterWorkflow(VisualIdentityWorkflow)
			w.RegisterActivity(ProcessDailyReviewActivity)
			w.RegisterActivity(ProcessWakeUpActivity)
			w.RegisterActivity(EnsureCurrentDayScheduleActivity)
			w.RegisterActivity(ProcessReflectionActivity)
			w.RegisterActivity(ProcessIntentionTriggerActivity)
			w.RegisterActivity(ResolveScheduledLifeActivityActivity)
			w.RegisterActivity(ProcessMemoryEmbeddingActivity)
			w.RegisterActivity(ProcessOwnerPersonaSwitchActivity)
			w.RegisterActivity(ProcessPersonaPreparationActivity)
			w.RegisterActivity(ProcessConversationSummaryActivity)
			w.RegisterActivity(ProcessConversationSegmentActivity)
			w.RegisterActivity(ProcessGoalEvaluationActivity)
			w.RegisterActivity(ProcessGoalPlanningActivity)
			w.RegisterActivity(ProcessConversationDailyMemoryActivity)
			w.RegisterActivity(PlatformControlActivity)
			w.RegisterActivity(ProcessVisualIdentityActivity)
		case CriticalLifecycleQueue:
			w.RegisterWorkflow(WakeUpWorkflow)
			w.RegisterWorkflow(ReflectionWorkflow)
			w.RegisterActivity(ProcessWakeUpActivity)
			w.RegisterActivity(ProcessReflectionActivity)
		case VisualIdentityQueue:
			// New Visual Identity executions use an isolated capacity lane. Keep
			// the lifecycle registrations above until pre-isolation histories have
			// completed or continued-as-new on their original task queue.
			w.RegisterWorkflow(VisualIdentityWorkflow)
			w.RegisterActivity(ProcessVisualIdentityActivity)
		case MediaQueue:
			w.RegisterWorkflow(MediaDeletionWorkflow)
			w.RegisterActivity(ProcessMediaDeletionActivity)
			w.RegisterWorkflow(MediaWorkflow)
			w.RegisterActivity(ProcessMediaActivity)
		case ReplyContinuationQueue:
			w.RegisterWorkflow(ReplyContinuationWorkflow)
			w.RegisterActivity(ProcessReplyContinuationActivity)
		case InteractionQueue:
			w.RegisterWorkflow(AutonomyActionWorkflow)
			w.RegisterWorkflow(CapabilityActionWorkflow)
			w.RegisterWorkflow(CognitionProcessingWorkflow)
			w.RegisterActivity(ProcessAutonomyActionActivity)
			w.RegisterActivity(ProcessCapabilityActionActivity)
			w.RegisterActivity(ProcessCognitionActivity)
		}
		workers = append(workers, &managedWorker{Worker: w})
	}
	for _, current := range workers {
		go func(current worker.Worker) {
			// Run(nil) owns the worker lifecycle and reports both startup and
			// fatal poller errors. Passing nil deliberately disables the SDK's
			// process-wide signal channel; shutdown is coordinated below.
			if err := current.Run(nil); err != nil && ctx.Err() == nil {
				select {
				case fatalErrors <- err:
				default:
				}
			}
		}(current)
	}
	go func() {
		<-ctx.Done()
		for _, current := range workers {
			current.Stop()
		}
	}()
	return workers, fatalErrors, nil
}

type Dispatcher struct {
	App             *core.App
	Client          client.Client
	Started         map[string]struct{}
	reconcileCursor string
}

// ReconcileOnce reflects Temporal terminal states back into the durable intent
// ledger. Dispatch is intentionally at-least-once; this pass closes the crash
// window where Temporal accepted a start but PostgreSQL was not updated.
func (d *Dispatcher) ReconcileOnce(ctx context.Context, limit int) (int, error) {
	if limit < 1 {
		limit = 1
	}
	rows, err := d.App.DB.Pool().Query(ctx, reconcileIntentQuery, limit, d.reconcileCursor)
	if err != nil {
		return 0, err
	}
	// Release the DB connection before contacting Temporal. Advance a stable
	// keyset cursor even for healthy long-lived workflows, then wrap once.
	type candidate struct {
		id, workflowID, kind, status string
		payload                      []byte
		attempts                     int
	}
	batch := []candidate{}
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.workflowID, &item.kind, &item.payload, &item.status, &item.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	if len(batch) == 0 && d.reconcileCursor != "" {
		d.reconcileCursor = ""
		return d.ReconcileOnce(ctx, limit)
	}
	count := 0
	for _, item := range batch {
		d.reconcileCursor = item.id
		intentID, workflowID, intentType, currentIntentStatus, payload, attemptCount := item.id, item.workflowID, item.kind, item.status, item.payload, item.attempts
		// Dispatch starts/adopts these stable clocks. The previous terminal Run
		// must not close a queued recovery or move its backoff deadline forward.
		if (intentType == "world.events.generate" || intentType == "schedule.current_day" || intentType == "wardrobe.initialize" || providerCapacityQueued(intentType, payload) || conversationGenerationFencedIntent(intentType)) && (currentIntentStatus == "pending" || currentIntentStatus == "retry") {
			continue
		}
		var input Input
		if err := json.Unmarshal(payload, &input); err != nil {
			input = Input{IntentID: intentID}
		} else {
			input = hydrateLifecycleInput(intentID, intentType, payload, input)
		}
		if intentType == "cognition.processing" {
			var intentStatus, inboxStatus string
			var claimedAt *time.Time
			lookupErr := d.App.DB.Pool().QueryRow(ctx, `SELECT i.status,COALESCE(c.status,''),c.claimed_at FROM public.platform_workflow_intents i LEFT JOIN public.cognition_inbox c ON c.id=i.payload->>'inbox_id' WHERE i.intent_id=$1`, intentID).Scan(&intentStatus, &inboxStatus, &claimedAt)
			if lookupErr != nil {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionFailed, "reconcile_dependency_lookup", "retry", "cognition_dependency_lookup_failed", attemptCount, lookupErr)
				continue
			}
			if intentStatus == "failed" && (inboxStatus == "pending" || (inboxStatus == "claimed" && (claimedAt == nil || time.Since(*claimedAt) >= 10*time.Minute))) {
				if intentType != "reflection.run" && workflowIntentRetryExhausted(intentType, attemptCount) {
					if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, workflowID, intentType, "", attemptCount, "cognition_retry_exhausted"); exhaustErr != nil {
						return count, exhaustErr
					}
					if d.Started != nil {
						delete(d.Started, intentID)
					}
					count++
					continue
				}
				command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now(),started_at=NULL,completed_at=NULL,last_error=NULL WHERE intent_id=$1 AND status='failed'`, intentID)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() != 1 {
					continue
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionRetryScheduled, "workflow_reconcile", "retry", "cognition_retry_scheduled", attemptCount, nil)
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
		}
		execution, describeErr := d.Client.DescribeWorkflowExecution(ctx, normalizedWorkflowID(workflowID), "")
		// Observation outages cannot prove an initialization or schedule failed.
		// A failed ledger may also refer to an earlier Run of a running execution.
		if (intentType == "schedule.current_day" || intentType == "wardrobe.initialize") && (describeErr != nil || execution == nil || execution.WorkflowExecutionInfo == nil) {
			continue
		}
		if (intentType == "schedule.current_day" || intentType == "wardrobe.initialize") && currentIntentStatus == "failed" {
			repaired, repairErr := reconcileFailedScheduleLedger(ctx, intentID, execution, describeErr, d.App.DB.Pool().Exec)
			if repairErr != nil {
				return count, repairErr
			}
			if repaired {
				runID := execution.WorkflowExecutionInfo.GetExecution().GetRunId()
				reason := "schedule_running_ledger_repaired"
				if intentType == "wardrobe.initialize" {
					reason = "wardrobe_running_ledger_repaired"
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionAlreadyRunning, "workflow_reconcile", "started", reason, attemptCount, nil)
				if d.Started != nil {
					d.Started[intentID] = struct{}{}
				}
				count++
				continue
			}
		}
		if intentType == "studio.generate" || intentType == "diary.generate" || intentType == "media.generation" || intentType == "media.delete" {
			if describeErr != nil || execution == nil || execution.WorkflowExecutionInfo == nil {
				// Observation failure says nothing about an in-flight model task.
				// Its execution budget cannot be spent on a failed status lookup.
				if _, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET last_error='workflow_status_unavailable' WHERE intent_id=$1 AND status IN ('started','cancel_requested')`, intentID); err != nil {
					return count, err
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionRetryScheduled, "workflow_describe", "unknown", "workflow_status_unavailable", attemptCount, describeErr)
				continue
			}
			if _, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET last_error=NULL WHERE intent_id=$1 AND last_error='workflow_status_unavailable'`, intentID); err != nil {
				return count, err
			}
		}
		if describeErr != nil {
			// A just-started execution may not be visible immediately. Leave the
			// intent untouched and let the next pass retry the lookup.
			if intentType != "reflection.run" && intentType != "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount) {
				if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, workflowID, intentType, "", attemptCount, "workflow_describe_retry_exhausted"); exhaustErr != nil {
					return count, exhaustErr
				}
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
			if intentType == "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount) {
				retryInterval := "5 minutes"
				newAttemptCount := attemptCount
				if attemptCount >= 5 {
					retryInterval = "30 minutes"
					newAttemptCount = 0
				}
				if _, err := d.App.DB.Pool().Exec(ctx, fmt.Sprintf(`UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '%s',attempt_count=$2,started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($3,''),last_error,'wake_up_describe_exhausted') WHERE intent_id=$1 AND status IN ('pending','started','failed')`, retryInterval), intentID, newAttemptCount, describeErr.Error()); err != nil {
					return count, err
				}
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
			d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionFailed, "workflow_describe", "retry", "workflow_describe_failed", attemptCount, describeErr)
			continue
		}
		if execution == nil || execution.WorkflowExecutionInfo == nil {
			if intentType != "reflection.run" && intentType != "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount) {
				if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, workflowID, intentType, "", attemptCount, "workflow_describe_empty"); exhaustErr != nil {
					return count, exhaustErr
				}
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
			if intentType == "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount) {
				retryInterval := "5 minutes"
				newAttemptCount := attemptCount
				if attemptCount >= 5 {
					retryInterval = "30 minutes"
					newAttemptCount = 0
				}
				if _, err := d.App.DB.Pool().Exec(ctx, fmt.Sprintf(`UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '%s',attempt_count=$2,started_at=NULL,completed_at=NULL,last_error='wake_up_describe_empty' WHERE intent_id=$1 AND status IN ('pending','started','failed')`, retryInterval), intentID, newAttemptCount); err != nil {
					return count, err
				}
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
			d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionFailed, "workflow_describe", "retry", "workflow_describe_empty", attemptCount, errors.New("workflow_describe_empty"))
			continue
		}
		runID := ""
		if execution.WorkflowExecutionInfo.GetExecution() != nil {
			runID = execution.WorkflowExecutionInfo.GetExecution().GetRunId()
		}
		status := execution.WorkflowExecutionInfo.GetStatus()
		if status == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
			if intentType == "world.events.generate" && currentIntentStatus == "started" && worldEventActivityStale(execution, time.Now().UTC()) {
				reclaimed, reclaimErr := d.reclaimWorldEventActivity(ctx, input, workflowID, runID, attemptCount, payload)
				if reclaimErr != nil {
					return count, reclaimErr
				}
				if reclaimed {
					count++
				}
				continue
			}
			if currentIntentStatus != "started" {
				command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='started',started_at=COALESCE(started_at,now()),completed_at=NULL,next_attempt_at=NULL,attempt_count=attempt_count+1,last_error=NULL WHERE intent_id=$1 AND (status IS NULL OR status IN ('pending','retry')) AND (intent_type NOT IN ('conversation.daily_memory','conversation.segment') OR payload=$2::jsonb)`, intentID, payload)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() == 1 {
					d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionAlreadyRunning, "workflow_reconcile", "started", "workflow_running_ledger_repaired", attemptCount+1, nil)
					if d.Started != nil {
						d.Started[intentID] = struct{}{}
					}
					count++
				}
			}
			continue
		}
		intentStatus := strings.ToLower(status.String())
		if status == enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED {
			intentStatus = "completed"
		} else if status == enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED {
			intentStatus = "cancelled"
		} else if status == enumspb.WORKFLOW_EXECUTION_STATUS_FAILED || status == enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT || status == enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED {
			intentStatus = "failed"
		}
		if conversationLifecycleAwaitingNewRun(intentType, currentIntentStatus, intentStatus) {
			// A source correction or a later same-day segment can reopen the
			// stable intent after its previous Temporal Run finished. Dispatch
			// owns pending/retry admission; reconciliation of the old Run must
			// neither erase this source set nor push its retry deadline forward.
			continue
		}
		terminalFailure := ""
		if intentStatus == "failed" {
			var historyErr error
			terminalFailure, historyErr = d.terminalFailureReason(ctx, normalizedWorkflowID(workflowID), runID)
			if historyErr != nil {
				// Keep the intent eligible for reconciliation. A transient history
				// read failure must not make us commit the generic fallback forever.
				slog.Default().Warn("Go Worker could not read terminal workflow failure", "intent_id", intentID, "workflow_id", workflowID, "correlation_id", input.CorrelationID, "error_type", fmt.Sprintf("%T", historyErr))
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "workflow_history", "retry", "workflow_history_read_failed", attemptCount, historyErr)
				continue
			}
		}
		if intentStatus == "failed" && providerCapacityIntent(intentType) && core.ProviderCapacityFailure(terminalFailure) {
			decision := providerCapacityRetryDecision(payload, attemptCount)
			command, err := d.App.DB.Pool().Exec(ctx, providerCapacityRetrySQL, intentID, payload, attemptCount, decision.status, decision.attempts, decision.retries, int64(decision.delay/time.Second), terminalFailure)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				transition, reason := core.LifecycleTransitionRetryScheduled, "provider_capacity_transient"
				if decision.status == "dead_letter" {
					transition, reason = core.LifecycleTransitionFailed, "provider_capacity_wait_exhausted"
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, transition, "workflow_reconcile", decision.status, reason, decision.attempts, errors.New(terminalFailure))
				delete(d.Started, intentID)
				count++
			}
			continue
		}
		if intentType == "studio.generate" && intentStatus == "failed" {
			if terminalFailure == "" && status == enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT {
				terminalFailure = "studio_workflow_timeout"
			}
			outcome, err := d.App.ReconcileStudioWorkflowFailure(ctx, intentID, terminalFailure)
			if err != nil {
				return count, err
			}
			transition := core.LifecycleTransitionFailed
			if outcome.Status == "retry" {
				transition = core.LifecycleTransitionRetryScheduled
			}
			d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, transition, "workflow_reconcile", outcome.Status, outcome.ReasonCode, attemptCount, errors.New(firstString(terminalFailure, "studio_workflow_failed")))
			if d.Started != nil {
				delete(d.Started, intentID)
			}
			count++
			continue
		}
		if (intentType == "schedule.current_day" || intentType == "wardrobe.initialize") && intentStatus == "failed" {
			surface := "schedule"
			if intentType == "wardrobe.initialize" {
				surface = "wardrobe"
			}
			// Keep each Workflow's Activity policy. Subsequent executions use
			// durable exponential backoff (one, then two minutes).
			delay := time.Minute
			if attemptCount > 1 {
				delay *= 2
			}
			nextStatus := "retry"
			if workflowIntentRetryExhausted(intentType, attemptCount) {
				nextStatus = "dead_letter"
			}
			command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents
				SET status=$5::varchar,next_attempt_at=CASE WHEN $5::varchar='retry' THEN now()+($2 * interval '1 second') ELSE NULL END,
				started_at=NULL,completed_at=CASE WHEN $5::varchar='dead_letter' THEN now() ELSE NULL END,
				last_error=COALESCE(NULLIF($3,''),last_error,$6::text||'_workflow_failed'),
				payload=CASE WHEN intent_type='schedule.current_day' THEN payload||'{"initial_schedule_degraded":true}'::jsonb ELSE payload END
				WHERE intent_id=$1 AND status IN ('started','failed') AND attempt_count=$4`, intentID, int64(delay/time.Second), terminalFailure, attemptCount, nextStatus, surface)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				transition, reason := core.LifecycleTransitionRetryScheduled, surface+"_retry_scheduled"
				if nextStatus == "dead_letter" {
					transition, reason = core.LifecycleTransitionFailed, surface+"_retry_exhausted"
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, transition, "workflow_reconcile", nextStatus, reason, attemptCount, errors.New(firstString(terminalFailure, surface+"_workflow_failed")))
				delete(d.Started, intentID)
				count++
			}
			continue
		}
		if intentType != "reflection.run" && intentType != "wake_up.current" && intentStatus == "failed" && workflowIntentRetryExhausted(intentType, attemptCount) {
			if err := d.deadLetterExhaustedIntent(ctx, input, intentID, workflowID, intentType, runID, attemptCount, terminalFailure); err != nil {
				return count, err
			}
			if d.Started != nil {
				delete(d.Started, intentID)
			}
			count++
			continue
		}
		if intentType == "persona.owner_switch" && (intentStatus == "failed" || intentStatus == "cancelled" || intentStatus == "terminated") {
			if _, err := d.App.FailOwnerPersonaSwitchIntent(ctx, intentID); err != nil {
				return count, err
			}
			if d.Started != nil {
				delete(d.Started, intentID)
			}
			count++
			continue
		}
		if intentType == "goal.evaluate" && intentStatus == "failed" {
			command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '1 minute',started_at=NULL,completed_at=NULL,last_error=$2 WHERE intent_id=$1 AND status IN ('pending','started','failed')`, intentID, terminalFailure)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() > 0 {
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
			}
			continue
		}
		if intentType == "visual_identity.initialize" && intentStatus == "failed" {
			handled, reconcileErr := d.reconcileVisualIdentityFailure(ctx, input, intentID, workflowID, runID, attemptCount, terminalFailure)
			if reconcileErr != nil {
				return count, reconcileErr
			}
			if handled {
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
		}
		if conversationGenerationFencedIntent(intentType) && intentStatus == "failed" {
			retryDelay := 5 * time.Minute
			nextAttemptCount := attemptCount
			if attemptCount >= 5 {
				retryDelay = 30 * time.Minute
				nextAttemptCount = 0
			}
			command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents
				SET status='retry',next_attempt_at=now()+($2 * interval '1 second'),attempt_count=$3,
				started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($4,''),last_error,'conversation_lifecycle_workflow_terminal')
				WHERE intent_id=$1 AND status IN ('pending','started','failed')
				AND (intent_type NOT IN ('conversation.daily_memory','conversation.segment') OR (status IN ('started','failed') AND attempt_count=$5 AND payload=$6::jsonb))`, intentID, int64(retryDelay/time.Second), nextAttemptCount, terminalFailure, attemptCount, payload)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "workflow_reconcile", "retry", "conversation_lifecycle_retry_scheduled", attemptCount, errors.New(firstString(terminalFailure, "workflow_terminal_failure")))
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
			}
			continue
		}
		if intentType == "memory.embedding" && intentStatus == "failed" {
			retryDelay := memoryEmbeddingRetryDelay(attemptCount)
			command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents
				SET status='retry',next_attempt_at=now()+($2 * interval '1 second'),
				started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($3,''),last_error,'memory_embedding_workflow_terminal')
				WHERE intent_id=$1 AND status IN ('started','failed') AND attempt_count=$4`, intentID, int64(retryDelay/time.Second), terminalFailure, attemptCount)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionRetryScheduled, "workflow_reconcile", "retry", "memory_embedding_retry_scheduled", attemptCount, errors.New(firstString(terminalFailure, "memory_embedding_workflow_terminal")))
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
			}
			continue
		}
		if intentType == "wake_up.current" {
			var fluctlightStatus string
			lookupErr := d.App.DB.Pool().QueryRow(ctx, `SELECT status FROM public.fluctlights WHERE id=(SELECT payload->>'fluctlight_id' FROM public.platform_workflow_intents WHERE intent_id=$1)`, intentID).Scan(&fluctlightStatus)
			if lookupErr != nil {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "reconcile_dependency_lookup", "retry", "wakeup_dependency_lookup_failed", attemptCount, lookupErr)
				continue
			}
			if wakeUpIntentShouldRetry(fluctlightStatus, intentStatus) {
				retryInterval := "5 minutes"
				newAttemptCount := attemptCount
				if attemptCount >= 5 {
					retryInterval = "30 minutes"
					newAttemptCount = 0
				}
				command, err := d.App.DB.Pool().Exec(ctx, fmt.Sprintf(`UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '%s',attempt_count=$2,started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($3,''),last_error,'wake_up_workflow_terminal') WHERE intent_id=$1 AND status IN ('pending','started','retry','failed','cancelled')`, retryInterval), intentID, newAttemptCount, terminalFailure)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() != 1 {
					continue
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionRetryScheduled, "workflow_reconcile", "retry", "wake_up_workflow_terminal", newAttemptCount, errors.New(firstString(terminalFailure, "wake_up_workflow_terminal")))
				slog.Default().Warn("Go Worker wake-up workflow requeued after terminal execution", "intent_id", intentID, "workflow_id", workflowID, "temporal_status", intentStatus, "fluctlight_status", fluctlightStatus, "next_attempt", retryInterval)
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
		}
		if (intentType == "autonomy.action" || intentType == "capability.action") && intentStatus == "failed" {
			var actionStatus string
			lookupErr := d.App.DB.Pool().QueryRow(ctx, `SELECT status FROM public.autonomy_actions WHERE id=(SELECT payload->>'action_id' FROM public.platform_workflow_intents WHERE intent_id=$1)`, intentID).Scan(&actionStatus)
			if lookupErr != nil {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "reconcile_dependency_lookup", "retry", "action_dependency_lookup_failed", attemptCount, lookupErr)
				continue
			}
			if actionIntentShouldRetry(actionStatus) {
				command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '5 seconds',started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($2,''),last_error,'action_workflow_terminal') WHERE intent_id=$1 AND status='failed'`, intentID, terminalFailure)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() != 1 {
					continue
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionRetryScheduled, "workflow_reconcile", "retry", "action_workflow_terminal", attemptCount, errors.New(firstString(terminalFailure, "action_workflow_terminal")))
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
		}
		if intentType == "intention.trigger" && intentStatus == "failed" {
			var intentionStatus string
			if err := d.App.DB.Pool().QueryRow(ctx, `SELECT status FROM public.fluctlight_intentions WHERE id=$1`, input.IntentionID).Scan(&intentionStatus); err != nil {
				return count, err
			}
			if intentionStatus == "qualified" || intentionStatus == "due" || intentionStatus == "in_progress" {
				command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',next_attempt_at=now()+interval '5 minutes',started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($2,''),last_error,'intention_trigger_failed') WHERE intent_id=$1 AND status IN ('started','failed','retry')`, intentID, terminalFailure)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() == 1 {
					if d.Started != nil {
						delete(d.Started, intentID)
					}
					count++
				}
				continue
			}
		}
		if intentType == "reflection.run" && intentStatus == "failed" {
			var fluctlightID, fluctlightStatus string
			var attemptCount int
			var hasEvidence bool
			err := d.App.DB.Pool().QueryRow(ctx, `
				SELECT f.id,f.status,i.attempt_count,
					EXISTS(
						SELECT 1
						FROM public.cognition_inbox AS c
						WHERE c.fluctlight_id=f.id
						  AND c.status='processed'
						  AND c.sequence>COALESCE((
							SELECT watermark
							FROM public.cognition_reflection_windows
							WHERE fluctlight_id=f.id
						  ),0)
					)
				FROM public.platform_workflow_intents AS i
				JOIN public.fluctlights AS f ON f.id=i.payload->>'fluctlight_id'
				WHERE i.intent_id=$1`, intentID).Scan(&fluctlightID, &fluctlightStatus, &attemptCount, &hasEvidence)
			if err != nil {
				slog.Default().Warn("Go Worker Reflection retry eligibility lookup failed",
					"intent_id", intentID,
					"workflow_id", workflowID,
					"error_type", fmt.Sprintf("%T", err),
				)
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "reconcile_dependency_lookup", "retry", "reflection_dependency_lookup_failed", attemptCount, err)
				continue
			}
			if reflectionIntentShouldRetry(fluctlightStatus, hasEvidence, attemptCount) {
				command, err := d.App.DB.Pool().Exec(ctx, `
					UPDATE public.platform_workflow_intents
					SET status='retry',
						next_attempt_at=now()+($2 * interval '1 second'),
						started_at=NULL,
						completed_at=NULL,
						last_error=COALESCE(NULLIF($3,''),'reflection_workflow_terminal')
					WHERE intent_id=$1 AND status IN ('started','failed')`,
					intentID, int64(reflectionRetryDelay/time.Second), terminalFailure,
				)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() != 1 {
					continue
				}
				d.App.RecordLifecycleDiagnosticBestEffort(ctx, core.LifecycleDiagnostic{
					Surface: "reflection", Transition: core.LifecycleTransitionRetryScheduled, Severity: "warn",
					FluctlightID: fluctlightID, CorrelationID: input.CorrelationID, CausationID: input.CausationID,
					IntentID: intentID, WorkflowID: normalizedWorkflowID(workflowID), RunID: runID,
					Stage: "workflow_reconcile", Status: "retry",
					ReasonCode: "reflection_workflow_terminal", ErrorCode: "reflection_workflow_terminal",
					Retryable: true, Attempt: attemptCount, MaxAttempts: reflectionMaximumAttempts,
					NextDueAt: time.Now().UTC().Add(reflectionRetryDelay), SafeCause: terminalFailure,
				})
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
			command, err := d.App.DB.Pool().Exec(ctx, `
				UPDATE public.platform_workflow_intents
				SET status='dead_letter',
					completed_at=COALESCE(completed_at,now()),
					last_error=COALESCE(NULLIF($2,''),'reflection_retry_exhausted')
				WHERE intent_id=$1 AND status IN ('started','failed')`, intentID, terminalFailure)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				d.App.RecordLifecycleDiagnosticBestEffort(ctx, core.LifecycleDiagnostic{
					Surface: "reflection", Transition: core.LifecycleTransitionFailed, Severity: "error",
					FluctlightID: fluctlightID, CorrelationID: input.CorrelationID, CausationID: input.CausationID,
					IntentID: intentID, WorkflowID: normalizedWorkflowID(workflowID), RunID: runID,
					Stage: "workflow_reconcile", Status: "dead_letter",
					ReasonCode: "reflection_retry_exhausted", ErrorCode: "reflection_retry_exhausted",
					Retryable: false, Attempt: min(attemptCount, reflectionMaximumAttempts), MaxAttempts: reflectionMaximumAttempts,
					SafeCause: terminalFailure,
				})
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
			}
			continue
		}
		if intentType == "visual_identity.initialize" && intentStatus == "failed" {
			var sessionStatus string
			lookupErr := d.App.DB.Pool().QueryRow(ctx, `SELECT status FROM public.fluctlight_visual_identity_sessions WHERE id=(SELECT payload->>'session_id' FROM public.platform_workflow_intents WHERE intent_id=$1)`, intentID).Scan(&sessionStatus)
			if lookupErr != nil {
				if errors.Is(lookupErr, pgx.ErrNoRows) {
					command, settleErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='dead_letter',completed_at=COALESCE(completed_at,now()),last_error='visual_identity_session_not_found' WHERE intent_id=$1 AND status='failed'`, intentID)
					if settleErr != nil {
						return count, settleErr
					}
					if command.RowsAffected() == 1 {
						d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "workflow_reconcile", "dead_letter", "visual_identity_session_not_found", attemptCount, lookupErr)
						if d.Started != nil {
							delete(d.Started, intentID)
						}
						count++
					}
					continue
				}
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "reconcile_dependency_lookup", "retry", "visual_identity_dependency_lookup_failed", attemptCount, lookupErr)
				continue
			}
			if sessionStatus == "queued" || sessionStatus == "running" {
				if visualIdentityFailureIsTerminal(terminalFailure) || attemptCount >= visualIdentityMaximumAttempts {
					reason := "visual_identity_terminal_provider_failure"
					if !visualIdentityFailureIsTerminal(terminalFailure) {
						reason = "visual_identity_retry_exhausted"
					}
					handled, settleErr := d.deadLetterVisualIdentityIntent(ctx, input, intentID, workflowID, runID, attemptCount, reason, func(tx pgx.Tx) error {
						_, err := tx.Exec(ctx, `UPDATE public.fluctlight_visual_identity_sessions SET status='failed',last_error=$2,updated_at=now() WHERE id=(SELECT payload->>'session_id' FROM public.platform_workflow_intents WHERE intent_id=$1) AND status IN ('queued','running','character_sheet_pending')`, intentID, reason)
						return err
					})
					if settleErr != nil {
						return count, settleErr
					}
					if handled {
						slog.Default().Warn("Go Worker visual identity workflow stopped after terminal failure", "intent_id", intentID, "workflow_id", workflowID, "temporal_status", intentStatus, "session_status", sessionStatus, "failure", terminalFailure, "reason", reason)
						if d.Started != nil {
							delete(d.Started, intentID)
						}
						count++
					}
					continue
				}
				retryDelay := visualIdentityReconcileDelay(attemptCount)
				command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',attempt_count=COALESCE(attempt_count,0)+1,next_attempt_at=now()+($2 * interval '1 second'),started_at=NULL,completed_at=NULL,last_error=COALESCE(NULLIF($3,''),'visual_identity_workflow_terminal') WHERE intent_id=$1 AND status IN ('pending','retry','started')`, intentID, int64(retryDelay/time.Second), terminalFailure)
				if err != nil {
					return count, err
				}
				if command.RowsAffected() != 1 {
					continue
				}
				slog.Default().Warn("Go Worker visual identity workflow requeued after terminal failure", "intent_id", intentID, "workflow_id", workflowID, "temporal_status", intentStatus, "session_status", sessionStatus, "next_attempt", retryDelay, "failure", terminalFailure)
				if d.Started != nil {
					delete(d.Started, intentID)
				}
				count++
				continue
			}
		}
		if intentType == "media.delete" {
			if err := d.App.ReconcileMediaDeletionTerminal(ctx, intentID, intentStatus); err != nil {
				return count, err
			}
		}
		if intentType == "studio.generate" {
			if err := d.App.ReconcileStudioWorkflowTerminal(ctx, intentID, intentStatus); err != nil {
				return count, err
			}
		}
		if intentType == "diary.generate" {
			if err := d.App.ReconcileDiaryWorkflowTerminal(ctx, intentID, intentStatus); err != nil {
				return count, err
			}
		}
		if intentType == "media.generation" && intentStatus != "completed" {
			if err := d.App.ReconcileUncertainMediaSubmission(ctx, intentID); err != nil {
				return count, err
			}
			if err := d.App.ReconcileStudioMediaTerminal(ctx, intentID, "workflow_"+intentStatus); err != nil {
				return count, err
			}
		}
		if intentType == "media.generation" && intentStatus == "failed" {
			// Activity code may not run on a timeout, cancellation, or worker
			// crash. Close the product-facing media target here as the final
			// reconciliation fallback so the retry action remains available.
			command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.media_intents m SET status='failed',revision=m.revision+1 FROM public.platform_workflow_intents w WHERE w.intent_id=$1 AND m.id=w.payload->>'intent_id' AND m.workflow_id=w.workflow_id AND m.status IN ('pending','running')`, intentID)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 0 {
				var mediaStatus string
				var sameWorkflow bool
				if err := d.App.DB.Pool().QueryRow(ctx, `SELECT m.status,m.workflow_id=w.workflow_id FROM public.media_intents m JOIN public.platform_workflow_intents w ON m.id=w.payload->>'intent_id' WHERE w.intent_id=$1`, intentID).Scan(&mediaStatus, &sameWorkflow); err != nil {
					return count, fmt.Errorf("verify terminal media settlement %s: %w", intentID, err)
				}
				if sameWorkflow && (mediaStatus == "pending" || mediaStatus == "running") {
					return count, fmt.Errorf("verify terminal media settlement %s: media_terminal_status_not_written", intentID)
				}
			}
		}
		// A completed execution can carry a failed durable inbox (including
		// pre-fix workflow histories). Consult the exact current intent/source.
		if intentType == "cognition.processing" && intentStatus == "completed" && input.InboxID != "" {
			var businessStatus, businessError string
			if err := d.App.DB.Pool().QueryRow(ctx, `SELECT c.status,COALESCE(c.error_code,'') FROM public.cognition_inbox c JOIN public.platform_workflow_intents w ON w.payload->>'inbox_id'=c.id AND w.payload->>'fluctlight_id'=c.fluctlight_id WHERE w.intent_id=$1 AND w.workflow_id=$2 AND c.id=$3`, intentID, workflowID, input.InboxID).Scan(&businessStatus, &businessError); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				return count, err
			}
			if businessStatus == "failed" {
				intentStatus, terminalFailure = "failed", firstString(businessError, "conversation_turn_failed")
				if businessError == "user_cancelled" {
					intentStatus = "cancelled"
				}
			}
		}
		command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status=$2::varchar,completed_at=COALESCE(completed_at,now()),last_error=CASE WHEN $2::varchar='failed' THEN COALESCE(NULLIF(last_error,''),NULLIF($3,''),'workflow_terminal_failure') ELSE last_error END WHERE intent_id=$1 AND workflow_id=$6 AND (status IS NULL OR status IN ('pending','started','cancel_requested','retry','failed'))
			AND (intent_type NOT IN ('conversation.daily_memory','conversation.segment','cognition.processing') OR (status IN ('started','cancel_requested','failed') AND attempt_count=$4 AND payload=$5::jsonb))`, intentID, intentStatus, terminalFailure, attemptCount, payload, workflowID)
		if err != nil {
			return count, err
		}
		if command.RowsAffected() != 1 {
			continue
		}
		if intentStatus == "failed" {
			d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "workflow_reconcile", intentStatus, "workflow_terminal_failed", attemptCount, errors.New(firstString(terminalFailure, "workflow_terminal_failure")))
		} else if intentStatus == "cancelled" {
			d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionCancelled, "workflow_reconcile", intentStatus, "workflow_cancelled", attemptCount, nil)
		}
		if d.Started != nil {
			delete(d.Started, intentID)
		}
		count++
	}
	if d.App != nil {
		if err := d.App.RepairVisualGenerationQueue(ctx, limit); err != nil {
			return count, err
		}
	}
	return count, nil
}

// reconcileVisualIdentityFailure closes a terminal Visual Identity workflow
// when its durable dependency graph is already broken. A missing session,
// attempt, media intent, or candidate asset cannot be repaired by replaying
// the same Temporal Activity; replaying it only creates an endless
// visual_identity_activity_failed/no-rows loop.
func (d *Dispatcher) reconcileVisualIdentityFailure(ctx context.Context, input Input, intentID, workflowID, runID string, attemptCount int, terminalFailure string) (bool, error) {
	if d == nil || d.App == nil || d.App.DB == nil {
		return false, errors.New("visual_identity_reconcile_unavailable")
	}
	sessionID := strings.TrimSpace(input.SessionID)
	if sessionID == "" {
		if err := d.App.DB.Pool().QueryRow(ctx, `SELECT payload->>'session_id' FROM public.platform_workflow_intents WHERE intent_id=$1`, intentID).Scan(&sessionID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			return false, err
		}
	}
	var profileID, sessionStatus, characterSheetIntentID string
	var currentAttempt int
	lookupErr := d.App.DB.Pool().QueryRow(ctx, `SELECT visual_identity_id,status,current_attempt,COALESCE(character_sheet_media_intent_id,'') FROM public.fluctlight_visual_identity_sessions WHERE id=$1`, sessionID).Scan(&profileID, &sessionStatus, &currentAttempt, &characterSheetIntentID)
	if errors.Is(lookupErr, pgx.ErrNoRows) {
		return d.deadLetterVisualIdentityIntent(ctx, input, intentID, workflowID, runID, attemptCount, "visual_identity_session_not_found", nil)
	}
	if lookupErr != nil {
		return false, lookupErr
	}
	terminalCode := ""
	var exists bool
	if err := d.App.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.fluctlight_visual_identities WHERE id=$1)`, profileID).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		terminalCode = "visual_identity_profile_not_found"
	}
	var attemptID, mediaIntentID, candidateAssetID string
	if terminalCode == "" {
		if err := d.App.DB.Pool().QueryRow(ctx, `SELECT id,COALESCE(media_intent_id,''),COALESCE(candidate_asset_id,'') FROM public.fluctlight_visual_identity_attempts WHERE session_id=$1 AND attempt_number=$2`, sessionID, currentAttempt).Scan(&attemptID, &mediaIntentID, &candidateAssetID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				terminalCode = "visual_identity_attempt_not_found"
			} else {
				return false, err
			}
		}
	}
	if terminalCode == "" && mediaIntentID != "" {
		if err := d.App.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.media_intents WHERE id=$1)`, mediaIntentID).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			terminalCode = "visual_identity_media_intent_not_found"
		}
	}
	if terminalCode == "" && candidateAssetID != "" {
		if err := d.App.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.media_assets WHERE id=$1)`, candidateAssetID).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			terminalCode = "visual_identity_candidate_asset_not_found"
		}
	}
	if terminalCode == "" && characterSheetIntentID != "" {
		if err := d.App.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.media_intents WHERE id=$1)`, characterSheetIntentID).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			terminalCode = "visual_identity_character_sheet_intent_not_found"
		}
	}
	if terminalCode == "" && strings.Contains(strings.ToLower(terminalFailure), "no rows in result set") {
		terminalCode = "visual_identity_dependency_not_found"
	}
	if terminalCode != "" {
		return d.deadLetterVisualIdentityIntent(ctx, input, intentID, workflowID, runID, attemptCount, terminalCode, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE public.fluctlight_visual_identity_sessions SET status='failed',last_error=$2,updated_at=now() WHERE id=$1 AND status IN ('queued','running','character_sheet_pending')`, sessionID, terminalCode)
			return err
		})
	}
	switch sessionStatus {
	case "completed", "awaiting_review":
		command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='completed',completed_at=COALESCE(completed_at,now()),last_error=COALESCE(NULLIF(last_error,''),$2) WHERE intent_id=$1 AND status IN ('started','failed','retry')`, intentID, "visual_identity_"+sessionStatus)
		if err != nil {
			return false, err
		}
		if command.RowsAffected() == 1 {
			d.recordIntentLifecycle(ctx, input, "visual_identity.initialize", workflowID, runID, core.LifecycleTransitionCompletedNoop, "workflow_reconcile", sessionStatus, "visual_identity_"+sessionStatus, attemptCount, nil)
			return true, nil
		}
	case "failed", "cancelled":
		return d.deadLetterVisualIdentityIntent(ctx, input, intentID, workflowID, runID, attemptCount, "visual_identity_session_"+sessionStatus, nil)
	}
	return false, nil
}

func (d *Dispatcher) deadLetterVisualIdentityIntent(ctx context.Context, input Input, intentID, workflowID, runID string, attemptCount int, reason string, before func(pgx.Tx) error) (bool, error) {
	tx, err := d.App.DB.Pool().Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if before != nil {
		if err := before(tx); err != nil {
			return false, err
		}
	}
	var fluctlightID string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(payload->>'fluctlight_id','') FROM public.platform_workflow_intents WHERE intent_id=$1`, intentID).Scan(&fluctlightID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if strings.TrimSpace(fluctlightID) != "" {
		if err := d.App.ReleaseVisualGenerationQueueTx(ctx, tx, fluctlightID); err != nil {
			return false, err
		}
	}
	command, err := tx.Exec(ctx, `UPDATE public.platform_workflow_intents SET status='dead_letter',completed_at=COALESCE(completed_at,now()),last_error=$2 WHERE intent_id=$1 AND status IN ('pending','retry','started','failed')`, intentID, reason)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	if command.RowsAffected() == 1 {
		d.recordIntentLifecycle(ctx, input, "visual_identity.initialize", workflowID, runID, core.LifecycleTransitionFailed, "workflow_reconcile", "dead_letter", reason, attemptCount, errors.New(reason))
		return true, nil
	}
	return false, nil
}

// terminalFailureReason reads the terminal workflow event because Temporal's
// visibility response intentionally omits the failure payload. The reason is
// used only as a bounded diagnostic string; stack traces and encoded details
// are never copied into the product-facing error.
func (d *Dispatcher) terminalFailureReason(ctx context.Context, workflowID, runID string) (string, error) {
	if d == nil || d.Client == nil || strings.TrimSpace(workflowID) == "" {
		return "", nil
	}
	iter := d.Client.GetWorkflowHistory(ctx, workflowID, runID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	last := ""
	for iter.HasNext() {
		event, err := iter.Next()
		if err != nil {
			return "", fmt.Errorf("read workflow history: %w", err)
		}
		if event == nil {
			continue
		}
		if reason := temporalTerminalFailureMessage(event); reason != "" {
			last = reason
		}
	}
	return last, nil
}

func temporalTerminalFailureMessage(event *historypb.HistoryEvent) string {
	if event == nil || event.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED {
		return ""
	}
	attrs := event.GetWorkflowExecutionFailedEventAttributes()
	if attrs == nil {
		return ""
	}
	return boundedTemporalFailureMessage(attrs.GetFailure())
}

func boundedTemporalFailureMessage(failure *failurepb.Failure) string {
	if failure == nil {
		return ""
	}
	// Temporal wraps Activity failures several times. The leaf is the useful
	// application error (for example the provider/placeholder failure), while
	// the outer message is usually only "activity task failed".
	message, capacityMessage := "", ""
	for current := failure; current != nil; current = current.GetCause() {
		if value := strings.TrimSpace(current.GetMessage()); value != "" {
			message = value
			if core.ProviderCapacityFailure(value) {
				capacityMessage = value
			}
		}
	}
	// A provider HTTP error can unwrap to a response-body read failure. Keep
	// the deepest capacity evidence instead of replacing it with that I/O cause,
	// so reconciliation refunds the attempt before ordinary retry exhaustion.
	if capacityMessage != "" {
		message = capacityMessage
	}
	message = strings.Join(strings.Fields(message), " ")
	if runes := []rune(message); len(runes) > 1024 {
		message = string(runes[:1024])
	}
	return message
}

func wakeUpIntentShouldRetry(fluctlightStatus, workflowStatus string) bool {
	if fluctlightStatus != "active" {
		return false
	}
	return workflowStatus == "failed" || workflowStatus == "cancelled" || workflowStatus == "terminated" || workflowStatus == "timed_out"
}

func actionIntentShouldRetry(actionStatus string) bool {
	switch strings.TrimSpace(actionStatus) {
	case "frozen", "running":
		// A terminal Temporal failure before the action's own settlement boundary
		// leaves the action executable. Requeue the intent so a worker restart or
		// transient provider/database error cannot strand the capability forever.
		return true
	default:
		return false
	}
}

func reflectionIntentShouldRetry(fluctlightStatus string, hasEvidence bool, attemptCount int) bool {
	return fluctlightStatus == "active" && hasEvidence && attemptCount < reflectionMaximumAttempts
}

// workflowIDReusePolicy gives recurring/requeued intents the reuse semantics
// required by their stable workflow IDs while keeping one-shot intents
// protected from accidental duplicate starts.
func workflowIDReusePolicy(intentType string) enumspb.WorkflowIdReusePolicy {
	if intentType == "conversation.daily_memory" {
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE
	}
	if intentType == "conversation.segment" {
		// A corrected raw message can return to an earlier digest. The same
		// source identity then needs a new immutable Summary revision even after
		// its previous Temporal run completed.
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE
	}
	if intentType == "wake_up.current" {
		// Reconciliation deliberately retries both failed and completed wake-up
		// executions for live Fluctlights. ALLOW_DUPLICATE is therefore required
		// for a stable wake-up ID; the cognition_wakeups cycle key keeps each
		// cycle idempotent even when a terminal execution is replayed.
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE
	}
	if intentType == "visual_identity.initialize" || intentType == "wardrobe.initialize" || intentType == "schedule.current_day" || intentType == "world.events.generate" {
		// Reconciliation retries only a terminal failed Visual Identity workflow.
		// The stable workflow ID must therefore admit a new run after failure but
		// must not reopen a successfully completed identity workflow.
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY
	}
	if intentType == "reflection.run" || intentType == "goal.evaluate" {
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY
	}
	if intentType == "memory.embedding" {
		// Failed embedding backfills are requeued by reconciliation; a completed
		// (ready or stale) embedding for the same Memory revision stays closed.
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY
	}
	if intentType == "cognition.processing" || intentType == "intention.trigger" || intentType == "life.activity.resolve" || intentType == "autonomy.action" || intentType == "capability.action" {
		// These intents are explicitly requeued after a terminal failed
		// execution while their durable inbox/action remains executable. Reusing
		// the stable ID must therefore admit a new run after failure; otherwise
		// Temporal returns a closed-ID duplicate error and the dispatcher can
		// loop forever while pretending the old run is still active.
		return enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY
	}
	return enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE
}

func workflowStartOptions(workflowID, taskQueue, intentType string) client.StartWorkflowOptions {
	return client.StartWorkflowOptions{
		ID:                                       workflowID,
		TaskQueue:                                taskQueue,
		WorkflowIDReusePolicy:                    workflowIDReusePolicy(intentType),
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}
}

func (d *Dispatcher) DispatchOnce(ctx context.Context, limit int) (int, error) {
	if limit < 1 {
		limit = 1
	}
	if d.Started == nil {
		d.Started = make(map[string]struct{})
	}
	// PostgreSQL status is authoritative. Do not exclude IDs from the
	// in-memory Started map: a prior dispatch can have been reset to pending by
	// reconciliation/retry while this process still retains the old map entry.
	// Such an intent must be eligible for dispatch again.
	// Rank one candidate per intent class before admitting a second item from
	// any class. Priority still orders each fairness round, but one large media
	// or visual backlog cannot consume the entire dispatcher LIMIT.
	query := dispatcherCandidateQuery()
	rows, err := d.App.DB.Pool().Query(ctx, query, limit)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		intentID, workflowID, queue, intentType string
		payload                                 []byte
		attemptCount                            int
	}
	candidates := []candidate{}
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.intentID, &item.workflowID, &item.queue, &item.intentType, &item.payload, &item.attemptCount); err != nil {
			rows.Close()
			return 0, err
		}
		candidates = append(candidates, item)
	}
	readErr := rows.Err()
	rows.Close()
	if readErr != nil {
		return 0, readErr
	}
	count := 0
	for _, item := range candidates {
		intentID, workflowID, queue, intentType, payload, attemptCount := item.intentID, item.workflowID, item.queue, item.intentType, item.payload, item.attemptCount
		var input Input
		if err := json.Unmarshal(payload, &input); err != nil {
			if intentType == "media.delete" {
				if err := d.App.ReconcileMediaDeletionTerminal(ctx, intentID, "failed"); err != nil {
					return count, err
				}
			}
			reason := boundedTemporalFailureMessage(&failurepb.Failure{Message: "workflow payload invalid: " + err.Error()})
			command, writeErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='failed',last_error=$2,attempt_count=attempt_count+1,completed_at=now() WHERE intent_id=$1 AND status IN ('pending','retry')`, intentID, reason)
			if writeErr != nil {
				return count, fmt.Errorf("settle invalid workflow payload %s: %w", intentID, writeErr)
			}
			if intentType == "media.generation" {
				if err := d.App.ReconcileStudioMediaTerminal(ctx, intentID, "invalid_workflow_payload"); err != nil {
					return count, err
				}
				if _, writeErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.media_intents m SET status='failed',revision=m.revision+1 FROM public.platform_workflow_intents w WHERE w.intent_id=$1 AND m.id=w.payload->>'intent_id' AND m.workflow_id=w.workflow_id AND m.status IN ('pending','running')`, intentID); writeErr != nil {
					return count, fmt.Errorf("settle invalid media workflow payload %s: %w", intentID, writeErr)
				}
			}
			if command.RowsAffected() == 1 {
				d.recordIntentLifecycle(ctx, Input{IntentID: intentID}, intentType, workflowID, "", core.LifecycleTransitionFailed, "payload_decode", "failed", "workflow_payload_invalid", attemptCount+1, err)
			}
			slog.Default().Warn("Go Worker intent payload invalid; marked failed", "intent_id", intentID, "error", err)
			continue
		}
		input = hydrateLifecycleInput(intentID, intentType, payload, input)
		if conversationGenerationFencedIntent(intentType) {
			// An older Temporal run did not bind a generation at dispatch time.
			// Only a newly started run can prove which durable generation it owns.
			input.GenerationBound = true
		}
		cognitionEventType := ""
		// Wake-up repair can reopen any dead letter. Preserve the independent
		// capacity bound at admission as well, before contacting Temporal.
		if providerCapacityExhausted(intentType, payload) {
			command, err := d.App.DB.Pool().Exec(ctx, providerCapacityExhaustedSQL, intentID, payload)
			if err != nil {
				return count, err
			}
			if command.RowsAffected() == 1 {
				d.recordIntentLifecycle(ctx, input, intentType, workflowID, "", core.LifecycleTransitionFailed, "workflow_start", "dead_letter", "provider_capacity_wait_exhausted", attemptCount, nil)
				count++
			}
			continue
		}
		if intentType != "reflection.run" && intentType != "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount) {
			if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, workflowID, intentType, "", attemptCount, "workflow_retry_exhausted"); exhaustErr != nil {
				return count, exhaustErr
			}
			count++
			continue
		}
		if intentType == "cognition.processing" {
			if preemptErr := d.App.CancelLifecycleForCognition(ctx, input.FluctlightID, "dispatcher:"+intentID); preemptErr != nil {
				// The durable status transition is performed even when a Redis or
				// Temporal cancellation request is unavailable. Keep dispatching the
				// cognition; its own Provider/transaction guards fail closed if the
				// superseded lifecycle is still returning.
				slog.Default().Warn("Go Worker lifecycle preemption degraded before cognition", "intent_id", intentID, "fluctlight_id", input.FluctlightID, "error_type", fmt.Sprintf("%T", preemptErr))
			}
			var claimed bool
			if err := d.App.DB.Pool().QueryRow(ctx, `SELECT COALESCE(status='claimed' AND claimed_at > now()-interval '10 minutes',false),event_type FROM public.cognition_inbox WHERE id=$1`, input.InboxID).Scan(&claimed, &cognitionEventType); err != nil {
				return count, err
			}
			if claimed {
				// The synchronous NDJSON responder owns this fact while it is
				// generating the visible reply. Its atomic claim prevents a second
				// Worker execution; dispatch after the claim expires is the durable
				// crash-recovery path.
				continue
			}
		}
		workflowFn := any(nil)
		taskQueue := queue
		// Every post-cutover execution receives a stable Go namespace. This
		// fences closed/active executions created by the retired runtime while
		// preserving deterministic replay for this intent after restarts.
		goWorkflowID := normalizedWorkflowID(workflowID)
		switch intentType {
		case "world.events.generate":
			workflowFn = WorldEventGenerationWorkflow
			taskQueue = WorldEventQueue
		case "media.delete":
			workflowFn = MediaDeletionWorkflow
			taskQueue = MediaQueue
		case "studio.generate":
			workflowFn = StudioWorkflow
			taskQueue = LifecycleQueue
		case "diary.generate":
			workflowFn = DiaryWorkflow
			taskQueue = LifecycleQueue
		case "visual_identity.initialize":
			workflowFn = VisualIdentityWorkflow
			taskQueue = VisualIdentityQueue
		case "wake_up.current":
			workflowFn = WakeUpWorkflow
			taskQueue = CriticalLifecycleQueue
		case "daily_review.current_day":
			workflowFn = DailyReviewWorkflow
			taskQueue = LifecycleQueue
		case "media.generation":
			var exists bool
			if err := d.App.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.media_intents WHERE id=$1)`, input.IntentID).Scan(&exists); err != nil {
				return count, err
			}
			if !exists {
				command, writeErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='failed',last_error='media_intent_not_found',attempt_count=attempt_count+1,completed_at=now() WHERE intent_id=$1 AND (status IS NULL OR status IN ('pending','retry'))`, intentID)
				if writeErr != nil {
					return count, fmt.Errorf("settle missing media intent %s: %w", intentID, writeErr)
				}
				if command.RowsAffected() == 1 {
					d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, "", core.LifecycleTransitionFailed, "dependency_lookup", "failed", "media_intent_not_found", attemptCount+1, errors.New("media_intent_not_found"))
				}
				continue
			}
			workflowFn = MediaWorkflow
			taskQueue = MediaQueue
		case "wardrobe.initialize":
			workflowFn = WardrobePreparationWorkflow
			taskQueue = LifecycleQueue
		case "schedule.owner":
			workflowFn = OwnerScheduleWorkflow
			taskQueue = LifecycleQueue
		case "schedule.current_day":
			workflowFn = CurrentDayScheduleWorkflow
			taskQueue = LifecycleQueue
		case "autonomy.action":
			workflowFn = AutonomyActionWorkflow
			taskQueue = InteractionQueue
		case "capability.action":
			workflowFn = CapabilityActionWorkflow
			taskQueue = InteractionQueue
		case "reflection.run":
			workflowFn = ReflectionWorkflow
			taskQueue = CriticalLifecycleQueue
		case "intention.trigger":
			workflowFn = IntentionTriggerWorkflow
			taskQueue = LifecycleQueue
		case "life.activity.resolve":
			workflowFn = ActivityResolutionWorkflow
			taskQueue = LifecycleQueue
		case "memory.embedding":
			workflowFn = MemoryEmbeddingWorkflow
			taskQueue = LifecycleQueue
		case "persona.owner_switch":
			workflowFn = OwnerPersonaSwitchWorkflow
			taskQueue = LifecycleQueue
		case "persona.compile":
			workflowFn = PersonaPreparationWorkflow
			taskQueue = LifecycleQueue
		case "conversation.summary":
			workflowFn = ConversationSummaryWorkflow
			taskQueue = LifecycleQueue
		case "goal.evaluate":
			workflowFn = GoalEvaluationWorkflow
		case "goal.plan":
			workflowFn = GoalPlanningWorkflow
			taskQueue = LifecycleQueue
		case "conversation.segment":
			workflowFn = ConversationSegmentWorkflow
			taskQueue = LifecycleQueue
		case "conversation.daily_memory":
			workflowFn = ConversationDailyMemoryWorkflow
			taskQueue = LifecycleQueue
		case "cognition.processing":
			workflowFn = CognitionProcessingWorkflow
			taskQueue = cognitionDispatchTaskQueue(cognitionEventType)
		case "platform.control":
			workflowFn = PlatformControlWorkflow
			taskQueue = LifecycleQueue
		default:
			slog.Default().Warn("Go Worker intent type unsupported; leaving pending", "intent_id", intentID, "intent_type", intentType)
			continue
		}
		d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, "", core.LifecycleTransitionQueued, "dispatcher", "queued", "dispatcher_selected", attemptCount+1, nil)
		execution, err := d.Client.ExecuteWorkflow(ctx, workflowStartOptions(goWorkflowID, taskQueue, intentType), workflowFn, input)
		if err != nil && !temporal.IsWorkflowExecutionAlreadyStartedError(err) {
			slog.Default().Warn("Go Worker workflow start failed", "intent_id", intentID, "error", err)
			if intentType != "reflection.run" && intentType != "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount+1) {
				if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, goWorkflowID, intentType, "", attemptCount+1, err.Error()); exhaustErr != nil {
					return count, exhaustErr
				}
				count++
				continue
			}
			command, writeErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',last_error=$2,attempt_count=attempt_count+1,next_attempt_at=now()+interval '5 seconds' WHERE intent_id=$1 AND (status IS NULL OR status IN ('pending','retry')) AND (intent_type NOT IN ('conversation.daily_memory','conversation.segment') OR payload=$3::jsonb)`, intentID, boundedTemporalFailureMessage(&failurepb.Failure{Message: err.Error()}), payload)
			if writeErr != nil {
				return count, fmt.Errorf("settle workflow start failure %s: %w", intentID, writeErr)
			}
			if command.RowsAffected() != 1 {
				currentStatus, statusErr := d.readWorkflowIntentStatus(ctx, intentID)
				if statusErr != nil {
					return count, fmt.Errorf("read workflow start failure settlement %s: %w", intentID, statusErr)
				}
				if dispatchIntentRaceSettled(currentStatus) || (conversationGenerationFencedIntent(intentType) && (currentStatus == "pending" || currentStatus == "retry")) {
					continue
				}
				return count, fmt.Errorf("settle workflow start failure %s: workflow_start_retry_not_written", intentID)
			}
			d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, "", core.LifecycleTransitionRetryScheduled, "workflow_start", "retry", "workflow_start_failed", attemptCount+1, err)
			continue
		}
		alreadyStarted := temporal.IsWorkflowExecutionAlreadyStartedError(err)
		runID := workflowRunIdentity(execution, err)
		if alreadyStarted && conversationGenerationFencedIntent(intentType) {
			// The running execution may belong to a completed older source set.
			// Do not consume the newly queued generation by adopting that run.
			if _, retryErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET next_attempt_at=now()+interval '5 seconds' WHERE intent_id=$1 AND status IN ('pending','retry') AND payload=$2::jsonb`, intentID, payload); retryErr != nil {
				return count, retryErr
			}
			continue
		}
		if alreadyStarted && intentType != "reflection.run" && workflowIntentMaximumAttempts(intentType) > 0 {
			described, describeErr := d.Client.DescribeWorkflowExecution(ctx, goWorkflowID, runID)
			running := describeErr == nil && described != nil && described.WorkflowExecutionInfo != nil && described.WorkflowExecutionInfo.GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
			if !running {
				reason := "workflow_id_reuse_not_running"
				if describeErr != nil {
					reason = "workflow_id_reuse_describe_failed"
				}
				if intentType != "reflection.run" && intentType != "wake_up.current" && workflowIntentRetryExhausted(intentType, attemptCount+1) {
					if exhaustErr := d.deadLetterExhaustedIntent(ctx, input, intentID, goWorkflowID, intentType, runID, attemptCount+1, reason); exhaustErr != nil {
						return count, exhaustErr
					}
				} else {
					command, retryErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='retry',last_error=$2,attempt_count=attempt_count+1,next_attempt_at=now()+interval '5 seconds' WHERE intent_id=$1 AND status IN ('pending','retry')`, intentID, reason)
					if retryErr != nil {
						return count, retryErr
					}
					if command.RowsAffected() == 1 {
						d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionRetryScheduled, "workflow_start", "retry", reason, attemptCount+1, describeErr)
					}
				}
				count++
				continue
			}
		}
		command, statusErr := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='started',started_at=COALESCE(started_at,now()),attempt_count=attempt_count+1,last_error=NULL WHERE intent_id=$1 AND (status IS NULL OR status IN ('pending','retry')) AND (intent_type NOT IN ('conversation.daily_memory','conversation.segment') OR payload=$2::jsonb)`, intentID, payload)
		if statusErr != nil || command.RowsAffected() != 1 {
			// Temporal already accepted the start. Leave the durable row visible
			// to the next reconciliation pass rather than hiding a DB failure in
			// the in-memory Started set.
			if statusErr != nil {
				slog.Default().Warn("Go Worker intent status update failed after Temporal start", "intent_id", intentID, "error", statusErr)
			} else {
				slog.Default().Warn("Go Worker intent status changed before Temporal start settlement", "intent_id", intentID, "workflow_id", goWorkflowID)
			}
			if statusErr != nil {
				d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionFailed, "workflow_start_settlement", "retry", "workflow_start_settlement_failed", attemptCount+1, statusErr)
				return count, fmt.Errorf("settle workflow start %s: %w", intentID, statusErr)
			}
			currentStatus, readErr := d.readWorkflowIntentStatus(ctx, intentID)
			if readErr != nil {
				return count, fmt.Errorf("read workflow start settlement %s: %w", intentID, readErr)
			}
			if dispatchIntentRaceSettled(currentStatus) || (conversationGenerationFencedIntent(intentType) && (currentStatus == "pending" || currentStatus == "retry")) {
				if currentStatus == "started" {
					d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionAlreadyRunning, "workflow_start_settlement", "started", "workflow_start_race_reconciled", attemptCount+1, nil)
					d.Started[intentID] = struct{}{}
					count++
				}
				continue
			}
			settlementErr := errors.New("workflow_start_status_not_written")
			d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionFailed, "workflow_start_settlement", "retry", "workflow_start_settlement_failed", attemptCount+1, settlementErr)
			return count, fmt.Errorf("settle workflow start %s: %w", intentID, settlementErr)
		}
		if alreadyStarted {
			slog.Default().Info("Go Worker workflow already running; intent ledger reconciled", "intent_id", intentID, "workflow_id", goWorkflowID, "workflow_type", intentType)
			d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionAlreadyRunning, "workflow_start", "started", "workflow_already_running", attemptCount+1, nil)
		} else {
			slog.Default().Info("Go Worker workflow dispatched", "intent_id", intentID, "workflow_id", goWorkflowID, "workflow_type", intentType)
			d.recordIntentLifecycle(ctx, input, intentType, goWorkflowID, runID, core.LifecycleTransitionDispatched, "workflow_start", "started", "workflow_dispatched", attemptCount+1, nil)
		}
		d.Started[intentID] = struct{}{}
		count++
	}
	return count, nil
}

func normalizedWorkflowID(workflowID string) string {
	if strings.HasPrefix(workflowID, "go:") {
		return workflowID
	}
	return "go:" + workflowID
}

func (d *Dispatcher) deadLetterExhaustedIntent(ctx context.Context, input Input, intentID, workflowID, intentType, runID string, attemptCount int, terminalFailure string) error {
	const reason = "workflow_retry_exhausted"
	if intentType == "media.generation" {
		if err := d.App.ReconcileStudioMediaTerminal(ctx, intentID, reason); err != nil {
			return err
		}
	}
	if intentType == "media.delete" {
		if err := d.App.ReconcileMediaDeletionTerminal(ctx, intentID, "failed"); err != nil {
			return err
		}
	}
	if intentType == "studio.generate" {
		if err := d.App.ReconcileStudioWorkflowTerminal(ctx, intentID, reason); err != nil {
			return err
		}
	}
	if intentType == "diary.generate" {
		if err := d.App.ReconcileDiaryWorkflowTerminal(ctx, intentID, reason); err != nil {
			return err
		}
	}
	if intentType == "persona.owner_switch" {
		if _, err := d.App.FailOwnerPersonaSwitchIntent(ctx, intentID); err != nil {
			return err
		}
	}

	if intentType == "autonomy.action" || intentType == "capability.action" {
		if actionID := strings.TrimSpace(input.ActionID); actionID != "" {
			if _, err := d.App.FailAutonomyAction(ctx, actionID, reason); err != nil && !errors.Is(err, core.ErrConflict) {
				return fmt.Errorf("settle exhausted action %s: %w", actionID, err)
			}
		}
	}
	if intentType == "cognition.processing" && strings.TrimSpace(input.InboxID) != "" {
		if _, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',error_code=$2,claimed_by=NULL,claimed_at=NULL,processed_at=COALESCE(processed_at,now()) WHERE id=$1 AND status IN ('pending','claimed')`, input.InboxID, reason); err != nil {
			return fmt.Errorf("settle exhausted cognition %s: %w", input.InboxID, err)
		}
	}
	command, err := d.App.DB.Pool().Exec(ctx, `UPDATE public.platform_workflow_intents SET status='dead_letter',completed_at=COALESCE(completed_at,now()),last_error=$2 WHERE intent_id=$1 AND status IN ('pending','retry','started','failed')`, intentID, reason)
	if err != nil {
		return fmt.Errorf("dead-letter workflow intent %s: %w", intentID, err)
	}
	if command.RowsAffected() == 1 {
		d.recordIntentLifecycle(ctx, input, intentType, workflowID, runID, core.LifecycleTransitionFailed, "workflow_reconcile", "dead_letter", reason, attemptCount, errors.New(firstString(terminalFailure, reason)))
		slog.Default().Error("Go Worker workflow retry budget exhausted; intent dead-lettered", "intent_id", intentID, "workflow_id", workflowID, "intent_type", intentType, "attempt_count", attemptCount)
	}
	return nil
}

func workflowRunIdentity(execution client.WorkflowRun, startErr error) string {
	if execution != nil && strings.TrimSpace(execution.GetRunID()) != "" {
		return strings.TrimSpace(execution.GetRunID())
	}
	var alreadyStartedErr *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(startErr, &alreadyStartedErr) {
		return strings.TrimSpace(alreadyStartedErr.RunId)
	}
	return ""
}

func (d *Dispatcher) readWorkflowIntentStatus(ctx context.Context, intentID string) (string, error) {
	var status string
	if err := d.App.DB.Pool().QueryRow(ctx, `SELECT COALESCE(status,'pending') FROM public.platform_workflow_intents WHERE intent_id=$1`, intentID).Scan(&status); err != nil {
		return "", err
	}
	return strings.TrimSpace(status), nil
}

func dispatchIntentRaceSettled(status string) bool {
	status = strings.TrimSpace(status)
	return status != "" && status != "pending" && status != "retry"
}

func inputMap(payload []byte) map[string]any {
	var result map[string]any
	if err := json.Unmarshal(payload, &result); err != nil {
		return map[string]any{}
	}
	return result
}
func stringValue(value any) string {
	if result, ok := value.(string); ok {
		return result
	}
	return ""
}

func firstString(value any, fallback string) string {
	if result := strings.TrimSpace(stringValue(value)); result != "" {
		return result
	}
	return strings.TrimSpace(fallback)
}

func lifecycleCorrelationForIntent(intentID, surface string, input Input) string {
	if correlationID := strings.TrimSpace(input.CorrelationID); correlationID != "" {
		return correlationID
	}
	if surface == "wake_up" && strings.TrimSpace(input.FluctlightID) != "" && input.Cycle >= 0 {
		return fmt.Sprintf("wake_up:%s:cycle:%d", strings.TrimSpace(input.FluctlightID), input.Cycle)
	}
	if intentID = strings.TrimSpace(intentID); intentID != "" {
		return intentID
	}
	if input.IntentID = strings.TrimSpace(input.IntentID); input.IntentID != "" {
		return input.IntentID
	}
	if fluctlightID := strings.TrimSpace(input.FluctlightID); fluctlightID != "" {
		return strings.TrimSpace(surface) + ":" + fluctlightID
	}
	return strings.TrimSpace(surface) + ":unknown"
}

func lifecycleSurfaceForIntent(intentType string) string {
	switch intentType {
	case "media.delete":
		return "media_delete"
	case "studio.generate":
		return "studio"
	case "wake_up.current":
		return "wake_up"
	case "goal.evaluate":
		return "goal"
	case "reflection.run":
		return "reflection"
	case "visual_identity.initialize":
		return "visual_identity"
	case "media.generation":
		return "media"
	case "daily_review.current_day":
		return "daily_review"
	case "schedule.current_day":
		return "schedule"
	case "wardrobe.initialize":
		return "wardrobe"
	case "autonomy.action":
		return "autonomy"
	case "capability.action":
		return "capability"
	case "cognition.processing":
		return "cognition"
	case "memory.embedding":
		return "memory"
	case "conversation.summary":
		return "conversation_summary"
	case "conversation.segment":
		return "conversation_summary"
	case "conversation.daily_memory":
		return "memory"
	case "intention.trigger":
		return "intention"
	case "platform.control":
		return "platform"
	default:
		return "workflow"
	}
}

func hydrateLifecycleInput(intentID, intentType string, payload []byte, input Input) Input {
	values := inputMap(payload)
	if input.IntentID == "" {
		input.IntentID = intentID
	}
	if input.ActionID == "" {
		input.ActionID = stringValue(values["action_id"])
	}
	if input.MemoryID == "" {
		input.MemoryID = stringValue(values["memory_id"])
	}
	if input.FluctlightID == "" {
		input.FluctlightID = stringValue(values["fluctlight_id"])
	}
	if input.CorrelationID == "" {
		input.CorrelationID = stringValue(values["correlation_id"])
	}
	if input.CausationID == "" {
		input.CausationID = stringValue(values["causation_id"])
	}
	if input.CausationID == "" {
		for _, key := range []string{"source_fact_id", "action_id", "inbox_id", "wake_up_id"} {
			if value := strings.TrimSpace(stringValue(values[key])); value != "" {
				input.CausationID = value
				break
			}
		}
	}
	input.CorrelationID = lifecycleCorrelationForIntent(intentID, lifecycleSurfaceForIntent(intentType), input)
	return input
}

func (d *Dispatcher) recordIntentLifecycle(ctx context.Context, input Input, intentType, workflowID, runID string, transition core.LifecycleTransition, stage, status, reason string, attempt int, lifecycleErr error) {
	if d == nil || d.App == nil {
		return
	}
	surface := lifecycleSurfaceForIntent(intentType)
	input.CorrelationID = lifecycleCorrelationForIntent(input.IntentID, surface, input)
	if (stage == "workflow_describe" || stage == "reconcile_dependency_lookup") && !shouldRecordWorkflowDiagnostic(input.CorrelationID+":"+stage+":"+reason+":"+fmt.Sprint(attempt), time.Now().UTC()) {
		return
	}
	diagnostic := core.LifecycleDiagnostic{
		Surface: surface, Transition: transition,
		FluctlightID: input.FluctlightID, CorrelationID: input.CorrelationID,
		CausationID: input.CausationID, IntentID: input.IntentID,
		WorkflowID: normalizedWorkflowID(workflowID), RunID: runID,
		Stage: stage, Status: status, ReasonCode: reason, Attempt: max(attempt, 0),
	}
	if lifecycleErr != nil {
		diagnostic.Severity = "error"
		diagnostic.ErrorCategory = "workflow"
		diagnostic.ErrorCode = reason
		diagnostic.Retryable = status == "retry" || status == "queued" || status == "started"
		diagnostic.SafeCause = boundedTemporalFailureMessage(&failurepb.Failure{Message: lifecycleErr.Error()})
	}
	d.App.RecordLifecycleDiagnosticBestEffort(ctx, diagnostic)
}

func shouldRecordWorkflowDiagnostic(key string, now time.Time) bool {
	workflowDiagnosticSampleState.Lock()
	defer workflowDiagnosticSampleState.Unlock()
	last := workflowDiagnosticSampleState.last[key]
	if !last.IsZero() && now.Sub(last) < time.Minute {
		return false
	}
	workflowDiagnosticSampleState.last[key] = now
	return true
}

func systemOneWorkflowDelay(ctx workflow.Context, result map[string]any) time.Duration {
	if at, err := time.Parse(time.RFC3339Nano, stringValue(result["not_before"])); err == nil {
		delta := at.Sub(workflow.Now(ctx))
		if delta > 0 && delta <= 24*time.Hour {
			return delta
		}
	}
	return 30 * time.Second
}
func systemOneVersionedDelay(ctx workflow.Context, result map[string]any, change string) time.Duration {
	if workflow.GetVersion(ctx, change, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return 30 * time.Second
	}
	return systemOneWorkflowDelay(ctx, result)
}

// Manual execution interrupts only a System One deferral; normal model cancellation
// and lifecycle controls retain their original ownership.
func systemOneWakeUpWait(ctx workflow.Context, delay time.Duration) (bool, error) {
	timerCtx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(timerCtx, delay)
	manual := false
	selector := workflow.NewSelector(ctx)
	selector.AddFuture(timer, func(workflow.Future) {})
	selector.AddReceive(workflow.GetSignalChannel(ctx, "kev.force_original"), func(channel workflow.ReceiveChannel, more bool) {
		var ignored any
		channel.Receive(ctx, &ignored)
		manual = true
	})
	selector.Select(ctx)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return manual, nil
}

func mediaActivityFailure(err error) error {
	// A business failure can wrap a lost-response timeout/cancellation. Its
	// nonretryable classification must win; retrying that submission is unsafe.
	var failure *core.CapabilityError
	if errors.As(err, &failure) && !failure.Retryable {
		return temporal.NewNonRetryableApplicationError(err.Error(), failure.Code, err)
	}
	return err
}
