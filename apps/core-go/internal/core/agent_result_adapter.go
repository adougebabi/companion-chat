package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// agentCommittedOutcome is the application-facing view of a completed Agent
// run. Tool calls are audit records here: the ADK bridge has already executed
// and committed them before they entered the trace.
type agentCommittedOutcome struct {
	Invocations []CapabilityInvocation
	Results     []CapabilityResult
}

var errAgentFinalContractInvalid = errors.New("agent_final_contract_invalid")

func committedAgentOutcome(trace *ADKCapabilityTrace) (agentCommittedOutcome, error) {
	if trace == nil {
		return agentCommittedOutcome{}, nil
	}
	invocations, results := trace.Snapshot()
	resultByCall := make(map[string]CapabilityResult, len(results))
	for _, result := range results {
		callID := strings.TrimSpace(result.CallID)
		if callID == "" {
			return agentCommittedOutcome{}, errors.New("agent_tool_result_identity_missing")
		}
		if _, duplicate := resultByCall[callID]; duplicate {
			return agentCommittedOutcome{}, errors.New("agent_tool_result_identity_duplicate")
		}
		resultByCall[callID] = result
	}
	for _, invocation := range invocations {
		result, found := resultByCall[strings.TrimSpace(invocation.CallID)]
		if !found || result.CapabilityName != invocation.CapabilityName {
			return agentCommittedOutcome{}, errors.New("agent_tool_result_missing")
		}
	}
	return agentCommittedOutcome{Invocations: invocations, Results: results}, nil
}

func committedConversationReplyResult(results []CapabilityResult) (CapabilityResult, bool) {
	for index := len(results) - 1; index >= 0; index-- {
		result := results[index]
		if result.CapabilityName == "conversation.reply" && result.Status == "completed" && stringValue(mapValue(result.Output)["target_kind"]) == "conversation_message" && strings.TrimSpace(stringValue(mapValue(result.Output)["target_ref"])) != "" {
			return result, true
		}
	}
	return CapabilityResult{}, false
}

func committedConversationReplyResults(results []CapabilityResult) []CapabilityResult {
	replies := make([]CapabilityResult, 0)
	seen := make(map[string]bool)
	for _, result := range results {
		if result.CapabilityName != "conversation.reply" || result.Status != "completed" || stringValue(mapValue(result.Output)["target_kind"]) != "conversation_message" {
			continue
		}
		messageID := stringValue(mapValue(result.Output)["target_ref"])
		if messageID == "" || seen[messageID] {
			continue
		}
		seen[messageID] = true
		replies = append(replies, result)
	}
	return replies
}

func mediaIntentFromCommittedResults(results []CapabilityResult) string {
	for index := len(results) - 1; index >= 0; index-- {
		result := results[index]
		if result.CapabilityName != "media.image.generate" || (result.Status != "accepted" && result.Status != "completed") {
			continue
		}
		if id := strings.TrimSpace(stringValue(mapValue(result.Output)["media_intent_id"])); id != "" {
			return id
		}
	}
	return ""
}

func (a *App) loadCommittedAssistantMessage(ctx context.Context, conversationID, fluctlightID string, result CapabilityResult) (map[string]any, error) {
	messageID := strings.TrimSpace(stringValue(mapValue(result.Output)["target_ref"]))
	if messageID == "" {
		return nil, errors.New("agent_reply_target_missing")
	}
	var id, ownerConversation, authorID, kind, text string
	var sequence int
	var attachments []byte
	var createdAt time.Time
	var snapshot messageTime
	if err := a.DB.Pool().QueryRow(ctx, `SELECT id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,created_at,sender_timezone,sender_utc_offset_minutes,sender_sent_at FROM public.conversation_messages WHERE id=$1`, messageID).Scan(&id, &ownerConversation, &sequence, &authorID, &kind, &text, &attachments, &createdAt, &snapshot.zone, &snapshot.offset, &snapshot.sentAt); err != nil {
		return nil, err
	}
	if ownerConversation != conversationID || authorID != fluctlightID || kind != "assistant" {
		return nil, ErrUnauthorized
	}
	message := map[string]any{
		"id": id, "conversation_id": ownerConversation, "sequence": sequence,
		"author_actor_id": authorID, "kind": kind, "text": text,
		"attachment_refs": decodeArray(attachments), "created_at": createdAt.UTC().Format(instantLayout),
	}
	snapshot.addTo(message)
	return message, nil
}

// handleTurn is the production conversation caller for the unified Agent
// runtime. It owns input acceptance and final product projection only. Tool
// execution happens inside the Eino loop and the trace is consumed strictly as
// an audit/committed-result channel.
func (a *App) handleTurn(ctx context.Context, actorID, conversationID string, payload map[string]any, callbacks turnCallbacks, claimStream bool) (TurnResult, error) {
	authorizationActorID := firstString(payload["authorization_actor_id"], actorID)
	fluctlightID := strings.TrimSpace(stringValue(payload["fluctlight_id"]))
	text := strings.TrimSpace(stringValue(payload["text"]))
	idempotency := strings.TrimSpace(stringValue(payload["idempotency_key"]))
	turnID := strings.TrimSpace(stringValue(payload["turn_id"]))
	if turnID == "" {
		turnID = "turn_" + stableDigest(conversationID+":"+idempotency)
	}
	if fluctlightID == "" || text == "" || idempotency == "" {
		return TurnResult{}, errors.New("conversation_turn_invalid")
	}
	snapshot, err := parseMessageTime(payload)
	if err != nil {
		return TurnResult{}, err
	}
	if _, err := a.DB.GetFluctlight(ctx, fluctlightID, authorizationActorID); err != nil {
		return TurnResult{}, err
	}
	if authorizationActorID != actorID {
		if err := a.authorizeActorTurn(ctx, authorizationActorID, actorID, fluctlightID, conversationID); err != nil {
			return TurnResult{}, err
		}
	}

	claimOwner := ""
	if claimStream {
		claimOwner = "go-stream:" + randomID("claim_")
	}
	claimSettled := !claimStream
	var user map[string]any
	var inboxID string
	var supersededInboxIDs []string
	var acceptedWakeUpDue time.Time
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		// A user-message commit and a Wake-up final settlement serialize on
		// one lifecycle lock. The new idle epoch becomes visible atomically
		// with the accepted message, before post-commit cancellation hints.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || $1))`, fluctlightID); err != nil {
			return err
		}
		if err := lockLifeContextTx(ctx, tx, fluctlightID); err != nil {
			return err
		}
		var existingID, existingText, existingAuthor, existingTurnID, existingSourceFactID, existingCorrelationID string
		var existingSequence int
		var existingAttachments []byte
		var existingCreatedAt time.Time
		var existingTime messageTime
		err := tx.QueryRow(ctx, `SELECT id,sequence,text,author_actor_id,attachment_refs,created_at,COALESCE(turn_id,''),COALESCE(source_fact_id,''),COALESCE(correlation_id,''),sender_timezone,sender_utc_offset_minutes,sender_sent_at FROM public.conversation_messages WHERE conversation_id=$1 AND idempotency_key=$2`, conversationID, idempotency).Scan(&existingID, &existingSequence, &existingText, &existingAuthor, &existingAttachments, &existingCreatedAt, &existingTurnID, &existingSourceFactID, &existingCorrelationID, &existingTime.zone, &existingTime.offset, &existingTime.sentAt)
		messageExists := err == nil
		if err == nil {
			if existingAuthor != actorID || existingText != text || !jsonEqual(existingAttachments, payload["attachment_refs"]) || (existingTurnID != "" && existingTurnID != turnID) || !snapshot.equal(existingTime) {
				return ErrConflict
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !messageExists {
			var participantCount int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM public.conversation_participants WHERE conversation_id=$1 AND actor_id IN ($2,$3) AND status='active'`, conversationID, actorID, fluctlightID).Scan(&participantCount); err != nil {
				return err
			}
			if participantCount != 2 {
				return errors.New("conversation_not_found")
			}
			preparation, err := readPersonaPreparationStatus(ctx, tx, fluctlightID)
			if err != nil {
				return err
			}
			if err := personaPreparationChatError(preparation); err != nil {
				return err
			}
		}
		var enqueueErr error
		inboxID, supersededInboxIDs, enqueueErr = a.enqueueTurnFactTx(ctx, tx, actorID, authorizationActorID, fluctlightID, conversationID, turnID, idempotency, text, payload["attachment_refs"], snapshot, claimOwner)
		if enqueueErr != nil {
			return enqueueErr
		}
		correlationID := "turn:" + turnID
		if messageExists {
			if (existingSourceFactID != "" && existingSourceFactID != inboxID) || (existingCorrelationID != "" && existingCorrelationID != correlationID) {
				return ErrConflict
			}
			if existingSourceFactID == "" || existingTurnID == "" || existingCorrelationID == "" {
				if _, err := tx.Exec(ctx, `UPDATE public.conversation_messages SET turn_id=COALESCE(turn_id,$2),source_fact_id=COALESCE(source_fact_id,$3),correlation_id=COALESCE(correlation_id,$4) WHERE id=$1`, existingID, turnID, inboxID, correlationID); err != nil {
					return err
				}
			}
			user = map[string]any{"id": existingID, "conversation_id": conversationID, "sequence": existingSequence, "author_actor_id": existingAuthor, "kind": "user", "text": existingText, "attachment_refs": decodeArray(existingAttachments), "created_at": existingCreatedAt.UTC().Format(instantLayout)}
			existingTime.addTo(user)
			return nil
		}
		var sequence int
		if err := tx.QueryRow(ctx, `SELECT next_sequence FROM public.conversation_heads WHERE conversation_id=$1 FOR UPDATE`, conversationID).Scan(&sequence); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE public.conversation_heads SET next_sequence=$2 WHERE conversation_id=$1`, conversationID, sequence+1); err != nil {
			return err
		}
		messageID := turnID
		if !strings.HasPrefix(messageID, "message_") {
			messageID = randomID("message_")
		}
		attachments := payload["attachment_refs"]
		if attachments == nil {
			attachments = []any{}
		}
		var createdAt time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO public.conversation_messages (id,conversation_id,sequence,author_actor_id,kind,text,attachment_refs,idempotency_key,turn_id,source_fact_id,correlation_id,sender_timezone,sender_utc_offset_minutes,sender_sent_at) VALUES ($1,$2,$3,$4,'user',$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING created_at`, messageID, conversationID, sequence, actorID, text, jsonBytes(attachments), idempotency, turnID, inboxID, correlationID, snapshot.zone, snapshot.offset, snapshot.sentAt).Scan(&createdAt); err != nil {
			return err
		}
		if err := a.recordGoalMessageTx(ctx, tx, fluctlightID, messageID, ""); err != nil {
			return err
		}
		user = map[string]any{"id": messageID, "conversation_id": conversationID, "sequence": sequence, "author_actor_id": actorID, "kind": "user", "text": text, "attachment_refs": attachments, "created_at": createdAt.UTC().Format(instantLayout)}
		snapshot.addTo(user)
		if err := setWakeUpIdleEpochTx(ctx, tx, fluctlightID, messageID, createdAt); err != nil {
			return err
		}
		if err := a.enqueueConversationSegmentTx(ctx, tx, fluctlightID, conversationID, false); err != nil {
			return err
		}
		acceptedWakeUpDue = createdAt.UTC().Add(wakeUpFirstIdleDelay)
		return nil
	})
	if err != nil {
		return TurnResult{}, err
	}
	a.cancelSupersededCognitionFacts(ctx, supersededInboxIDs)
	if preemptErr := a.CancelLifecycleForCognition(ctx, fluctlightID, "cognition:"+inboxID); preemptErr != nil {
		a.recordDiagnosticEvent(ctx, "cognition.lifecycle_preemption.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "lifecycle_preemption_failed"})
	}
	if !acceptedWakeUpDue.IsZero() {
		a.scheduleWakeUpHint(ctx, fluctlightID, 0, acceptedWakeUpDue)
	}
	if callbacks.acceptOnly {
		user["turn_id"] = turnID
		user["idempotency_key"] = idempotency
		user["turn_status"] = "pending"
		return TurnResult{UserMessage: user, TurnID: turnID, InboxID: inboxID, CorrelationID: "turn:" + turnID}, nil
	}

	ctx = WithProviderCancellationKey(ctx, inboxID)
	if claimStream {
		defer func() {
			if !claimSettled && claimOwner != "" {
				_ = a.releaseCognitionClaim(ctx, inboxID, claimOwner)
			}
		}()
	}
	ctx, releaseLogical, logicalErr := a.enterLogicalRun(ctx, fluctlightID, "conversation")
	if logicalErr != nil {
		return TurnResult{}, logicalErr
	}
	defer releaseLogical()
	if callbacks.onActionResult != nil {
		if err := callbacks.onActionResult(map[string]any{"message": user, "correlation_id": "turn:" + turnID}); err != nil {
			return TurnResult{}, err
		}
	}

	if replayed, replayedAssistants, replayErr := a.replayCommittedAgentTurn(ctx, user, inboxID, fluctlightID, conversationID, turnID); replayErr != nil {
		return TurnResult{}, replayErr
	} else if replayed != nil {
		if err := emitCommittedAssistantMessages(callbacks, replayedAssistants, replayed.CorrelationID); err != nil {
			return TurnResult{}, err
		}
		claimSettled = true
		return *replayed, nil
	}
	if a.cognitionFactSuperseded(ctx, inboxID) {
		return TurnResult{}, errCognitionTurnSuperseded
	}

	var attemptCount, retryCount int
	var replyRetryMediaID string
	if err := a.DB.Pool().QueryRow(ctx, `SELECT COALESCE(attempt_count,0),COALESCE((payload->>'retry_count')::int,0),COALESCE(payload->'agent_partial'->>$2,'') FROM public.cognition_inbox WHERE id=$1`, inboxID, directReplyRetryKey).Scan(&attemptCount, &retryCount, &replyRetryMediaID); err != nil {
		return TurnResult{}, err
	}
	runID := "turn:" + turnID
	if attemptCount > 0 {
		runID = fmt.Sprintf("turn:%s:attempt:%d", turnID, attemptCount)
	}

	if retryCount > 0 {
		runID = fmt.Sprintf("%s:retry:%d", runID, retryCount)
	}
	runCtx := context.WithValue(WithProviderCorrelation(ctx, "turn:"+turnID), directMainConversationKey{}, true)
	if replyRetryMediaID != "" {
		runCtx = context.WithValue(runCtx, directReplyRetryContextKey{}, directReplyRetryReceipt{intentID: replyRetryMediaID})
	}
	if claimOwner != "" {
		runCtx = context.WithValue(runCtx, directTurnClaimKey{}, directTurnClaim{InboxID: inboxID, Owner: claimOwner})
	}
	run, err := a.RunConversationCognitionAgent(runCtx, ConversationCognitionAgentInput{
		AuthorizationActorID: authorizationActorID, SpeakerActorID: actorID, FluctlightID: fluctlightID,
		ConversationID: conversationID, SourceFactID: inboxID, RunID: runID, CorrelationID: "turn:" + turnID, CurrentInput: text, EnableStreaming: claimStream,
	})
	if errors.Is(err, errDirectTurnSnapshotStale) {
		// A different worker owns the turn or a newer retry owns its budget.
		// Do not mark that newer execution failed or clear its claim.
		return TurnResult{}, err
	}
	projection := run.Projection
	var atomicSettled bool
	if readErr := a.DB.Pool().QueryRow(ctx, `SELECT status='processed' AND COALESCE(payload->'agent_result'->>'settlement_contract','')='direct-main.v1' FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&atomicSettled); readErr != nil {
		return TurnResult{}, readErr
	}
	if atomicSettled {
		replayed, messages, replayErr := a.replayCommittedAgentTurn(ctx, user, inboxID, fluctlightID, conversationID, turnID)
		if replayErr != nil || replayed == nil {
			return TurnResult{}, errors.Join(errors.New("direct_reply_settlement_replay_failed"), replayErr)
		}
		if err := emitCommittedAssistantMessages(callbacks, messages, replayed.CorrelationID); err != nil {
			return TurnResult{}, err
		}
		claimSettled = true
		return *replayed, nil
	}
	outcome, outcomeErr := committedAgentOutcome(run.Trace)
	if outcomeErr != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, agentCommittedOutcome{}, "agent_run_failed", outcomeErr)
		return TurnResult{}, outcomeErr
	}
	replyResults := committedConversationReplyResults(outcome.Results)
	assistantMessages := make([]map[string]any, 0)
	var assistant map[string]any
	if len(replyResults) > 0 {
		for _, replyResult := range replyResults {
			message, loadErr := a.loadCommittedAssistantMessage(ctx, conversationID, fluctlightID, replyResult)
			if loadErr != nil {
				break
			}
			assistantMessages = append(assistantMessages, message)
		}
		if len(assistantMessages) > 0 {
			assistant = assistantMessages[len(assistantMessages)-1]
		}
	}

	if err != nil {
		code := streamTurnFailureCodeWithFallback(err, "agent_run_failed")
		if errors.Is(err, errADKFinalContractInvalid) {
			code = "agent_final_contract_invalid"
			err = fmt.Errorf("%w: %w", errAgentFinalContractInvalid, err)
		}
		if errors.Is(a.failAgentTurnAfterRun(ctx, inboxID, outcome, code, err), errDirectReplyCapacityDeferred) {
			claimSettled = true
			return TurnResult{ReplyStatus: "retry_scheduled", UserMessage: user, TurnID: turnID,
				CorrelationID: "turn:" + turnID, MediaIntentID: mediaIntentFromCommittedResults(outcome.Results)}, nil
		}
		if len(assistantMessages) > 0 {
			a.recordDiagnosticEvent(ctx, "cognition.turn.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "agent_run_failed_after_reply", "safe_cause": boundedLifecycleCause(err.Error())})
			_ = emitCommittedAssistantMessages(callbacks, assistantMessages, "turn:"+turnID)
			claimSettled = true
			mediaIntentID := mediaIntentFromCommittedResults(outcome.Results)
			return TurnResult{UserMessage: user, Assistant: assistant, MediaIntentID: mediaIntentID, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil
		}
		return TurnResult{}, err
	}
	if a.cognitionFactSuperseded(ctx, inboxID) {
		return TurnResult{}, errCognitionTurnSuperseded
	}

	decision := cloneMap(run.Completion.Structured)
	if decision == nil {
		decision = map[string]any{}
	}
	if _, err := freezeDecisionInfluences(decision, projection, false); err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "agent_final_contract_invalid", err)
		if len(assistantMessages) > 0 {
			a.recordDiagnosticEvent(ctx, "cognition.turn.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "agent_final_contract_invalid_after_reply", "safe_cause": boundedLifecycleCause(err.Error())})
			_ = emitCommittedAssistantMessages(callbacks, assistantMessages, "turn:"+turnID)
			claimSettled = true
			mediaIntentID := mediaIntentFromCommittedResults(outcome.Results)
			return TurnResult{UserMessage: user, Assistant: assistant, MediaIntentID: mediaIntentID, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil
		}
		return TurnResult{}, fmt.Errorf("%w: %w", errAgentFinalContractInvalid, err)
	}
	if len(mapValue(decision["appraisal"])) == 0 {
		decision["cognitive_state_transition"] = "not_proposed"
	}
	responsePlan, err := normalizeResponsePlan(decision, inboxID, projection)
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "agent_final_contract_invalid", err)
		if len(assistantMessages) > 0 {
			a.recordDiagnosticEvent(ctx, "cognition.turn.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "normalize_response_plan_invalid_after_reply", "safe_cause": boundedLifecycleCause(err.Error())})
			_ = emitCommittedAssistantMessages(callbacks, assistantMessages, "turn:"+turnID)
			claimSettled = true
			mediaIntentID := mediaIntentFromCommittedResults(outcome.Results)
			return TurnResult{UserMessage: user, Assistant: assistant, MediaIntentID: mediaIntentID, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil
		}
		return TurnResult{}, fmt.Errorf("%w: %w", errAgentFinalContractInvalid, err)
	}

	if len(assistantMessages) == 0 && pendingReplyDraft(outcome.Results) == "" {
		err = errors.New("conversation_native_output_missing")
	}
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "agent_output_publication_failed", err)
		return TurnResult{}, fmt.Errorf("agent_output_publication_failed: %w", err)
	}
	mediaIntentID := mediaIntentFromCommittedResults(outcome.Results)
	if err := a.settleAgentConversationTurn(ctx, inboxID, turnID, fluctlightID, actorID, projection, decision, responsePlan, assistant, mediaIntentID, outcome); err != nil {
		// The reply and every Tool result above are already committed facts. A
		// cognition projection failure must not erase or republish them.
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "agent_cognition_settlement_failed", err)
		a.recordDiagnosticEvent(ctx, "cognition.settlement.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "agent_cognition_settlement_failed", "safe_cause": boundedLifecycleCause(err.Error())})
		_ = emitCommittedAssistantMessages(callbacks, assistantMessages, "turn:"+turnID)
		if len(assistantMessages) > 0 {
			claimSettled = true
			return TurnResult{UserMessage: user, Assistant: assistant, MediaIntentID: mediaIntentID, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil
		}
		return TurnResult{}, fmt.Errorf("agent_cognition_settlement_failed: %w", err)
	}
	if followupErr := a.scheduleCognitionFollowups(ctx, fluctlightID); followupErr != nil {
		a.recordDiagnosticEvent(ctx, "cognition.followup.degraded", "warning", fluctlightID, inboxID, "turn:"+turnID, map[string]any{"error_code": "followup_schedule_failed"})
	}
	if err := emitCommittedAssistantMessages(callbacks, assistantMessages, "turn:"+turnID); err != nil {
		return TurnResult{}, err
	}
	claimSettled = true
	replyStatus := "committed"
	if len(assistantMessages) == 0 {
		replyStatus = "waiting_reply"
	}
	return TurnResult{ReplyStatus: replyStatus, UserMessage: user, Assistant: assistant, MediaIntentID: mediaIntentID, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil
}

func emitCommittedAssistantMessages(callbacks turnCallbacks, messages []map[string]any, correlationID string) error {
	for _, message := range messages {
		text := strings.TrimSpace(stringValue(message["text"]))
		if callbacks.onChunk != nil && text != "" {
			if err := callbacks.onChunk(text); err != nil {
				return err
			}
		}
		if callbacks.onActionResult != nil {
			if err := callbacks.onActionResult(map[string]any{"message": message, "correlation_id": correlationID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func replayAgentResultMessageIDs(result map[string]any) []string {
	messageIDs := make([]string, 0)
	seen := make(map[string]bool)
	for _, raw := range arrayValue(result["message_ids"]) {
		if id := stringValue(raw); id != "" && !seen[id] {
			seen[id] = true
			messageIDs = append(messageIDs, id)
		}
	}
	if len(messageIDs) == 0 {
		if id := strings.TrimSpace(stringValue(result["message_id"])); id != "" {
			messageIDs = append(messageIDs, id)
		}
	}
	return messageIDs
}

func (a *App) replayCommittedAgentTurn(ctx context.Context, user map[string]any, inboxID, fluctlightID, conversationID, turnID string) (*TurnResult, []map[string]any, error) {
	var status, errorCode string
	var payload []byte
	if err := a.DB.Pool().QueryRow(ctx, `SELECT status,COALESCE(error_code,''),payload FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&status, &errorCode, &payload); err != nil {
		return nil, nil, err
	}
	if status == "waiting_reply" {
		return &TurnResult{ReplyStatus: "waiting_reply", UserMessage: user, Assistant: map[string]any{}, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil, nil
	}
	if status == "pending" && directReplyCapacityWait(decodeObject(payload), a.now()) > 0 {
		return &TurnResult{ReplyStatus: "retry_scheduled", UserMessage: user, TurnID: turnID, CorrelationID: "turn:" + turnID}, nil, nil
	}
	if status == "failed" {
		var assistantExists bool
		if err := a.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.conversation_messages WHERE conversation_id=$1 AND (idempotency_key=$2 OR (turn_id=$3 AND kind='assistant')))`, conversationID, "assistant:"+turnID, turnID).Scan(&assistantExists); err == nil && assistantExists {
			status = "processed"
		} else {
			return nil, nil, errors.New(firstString(errorCode, "agent_turn_failed"))
		}
	}
	if status != "processed" {
		return nil, nil, nil
	}
	result := mapValue(decodeObject(payload)["agent_result"])
	messageIDs := replayAgentResultMessageIDs(result)
	if len(messageIDs) == 0 {
		rows, err := a.DB.Pool().Query(ctx, `SELECT id FROM public.conversation_messages WHERE conversation_id=$1 AND (turn_id=$2 OR idempotency_key=$3) AND kind='assistant' ORDER BY sequence ASC`, conversationID, turnID, "assistant:"+turnID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var mid string
				if scanErr := rows.Scan(&mid); scanErr == nil && mid != "" {
					messageIDs = append(messageIDs, mid)
				}
			}
		}
	}
	if len(messageIDs) == 0 {
		if len(arrayValue(result["capability_results"])) == 0 {
			return nil, nil, errors.New("processed_agent_turn_result_missing")
		}
		return &TurnResult{UserMessage: user, Assistant: map[string]any{}, MediaIntentID: stringValue(result["media_intent_id"]), TurnID: turnID, CorrelationID: "turn:" + turnID}, nil, nil
	}
	assistants := make([]map[string]any, 0, len(messageIDs))
	for _, messageID := range messageIDs {
		assistant, err := a.loadCommittedAssistantMessage(ctx, conversationID, fluctlightID, CapabilityResult{Output: map[string]any{"target_ref": messageID}})
		if err != nil {
			return nil, nil, err
		}
		assistants = append(assistants, assistant)
	}
	return &TurnResult{UserMessage: user, Assistant: assistants[len(assistants)-1], MediaIntentID: stringValue(result["media_intent_id"]), TurnID: turnID, CorrelationID: "turn:" + turnID}, assistants, nil
}

func (a *App) failAgentTurnAfterRun(ctx context.Context, inboxID string, outcome agentCommittedOutcome, code string, causes ...error) error {
	// Cancellation ends model work, not the bounded recording of facts already
	// committed by a Tool. A retry must see failure rather than replay the run.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var fluctlightID, correlationID string
	var deferredReply bool
	if err := a.DB.Pool().QueryRow(ctx, `SELECT fluctlight_id FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&fluctlightID); err != nil {
		return err
	}
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if err := lockLifeContextTx(ctx, tx, fluctlightID); err != nil {
			return err
		}
		if err := requireConversationBudgetTx(ctx, tx, inboxID, a.now().UTC(), false, true); err != nil {
			return err
		}
		var payload []byte
		if err := tx.QueryRow(ctx, `SELECT fluctlight_id,COALESCE(correlation_id,''),payload FROM public.cognition_inbox WHERE id=$1 FOR UPDATE`, inboxID).Scan(&fluctlightID, &correlationID, &payload); err != nil {
			return err
		}
		data := decodeObject(payload)
		if !conversationBudgetMatches(ctx, inboxID, data) {
			return ErrConflict
		}
		// A direct turn's model binding is runtime metadata, not a committed
		// effect. Keep it across failure while replacing the partial receipts.
		partial := map[string]any{"capability_invocations": outcome.Invocations, "capability_results": outcome.Results}
		previous := mapValue(data["agent_partial"])
		for _, key := range []string{directTurnModelSnapshotKey, directReplyRetryKey} {
			if value, ok := previous[key]; ok {
				partial[key] = value
			}
		}
		if len(causes) > 0 && providerCapacityError(causes[0]) && len(outcome.Results) > 0 {
			last := outcome.Results[len(outcome.Results)-1]
			if last.CapabilityName == conversationReplyCapabilityName && last.ErrorCode == "direct_media_delivery_check_failed" {
				var retryErr error
				deferredReply, retryErr = a.deferDirectReplyCapacityTx(ctx, tx, inboxID, fluctlightID, data, partial)
				if retryErr != nil || deferredReply {
					return retryErr
				}
			}
		}
		if err := a.settleDueAgentFailureTx(ctx, tx, inboxID, fluctlightID, payload, outcome, code); err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',processed_at=now(),claimed_by=NULL,claimed_at=NULL,error_code=$2,payload=jsonb_set(payload,'{agent_partial}',$3::jsonb,true) WHERE id=$1 AND status IN ('pending','claimed')`, inboxID, code, jsonBytes(partial))
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConflict
		}
		// A failed cognition contract cannot authorize a late reply. Explicitly
		// close private candidates while preserving any already published message.
		if _, err := tx.Exec(ctx, `UPDATE public.conversation_reply_drafts SET status='failed',last_error=$2,updated_at=now() WHERE source_fact_id=$1 AND status IN ('prepared','needs_action','waiting_media','ready')`, inboxID, code); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if deferredReply {
		a.recordDiagnosticEvent(ctx, "reply.capacity_retry.scheduled", "info", fluctlightID, inboxID, correlationID,
			map[string]any{"status": "retry", "reason_code": "provider_capacity_transient"})
		return errDirectReplyCapacityDeferred
	}

	stage := "agent_run"
	switch strings.TrimSpace(code) {
	case "agent_final_contract_invalid", "native_cognition_final_contract_invalid":
		stage = "final_contract"
	case "agent_output_publication_failed":
		stage = "output_publication"
	case "agent_cognition_settlement_failed", "native_cognition_settlement_failed":
		stage = "settlement"
	}
	agentID := string(FormalAgentConversationCognition)
	if strings.HasPrefix(code, "native_cognition_") {
		agentID = string(FormalAgentNativeCognition)
	}
	payload := map[string]any{
		"run_id": firstString(correlationID, inboxID), "stage": stage, "status": "failed", "reason": strings.TrimSpace(code),
		"agent_id": agentID, "committed_tool_count": len(outcome.Results),
	}
	if len(causes) > 0 && causes[0] != nil {
		failureStage, failureCode := classifyAgentPostRunFailure(stage, code, causes[0])
		payload["failure_stage"] = failureStage
		payload["failure_code"] = failureCode
		payload["safe_cause"] = boundedLifecycleCause(causes[0].Error())
		var mismatch *currentFactsMismatch
		if errors.As(causes[0], &mismatch) {
			payload["expected_current_facts_revision"] = mismatch.Expected
			payload["actual_current_facts_revision"] = mismatch.Actual
			payload["authority_boundary"] = mismatch.Boundary
			payload["safe_cause"] = boundedLifecycleCause(fmt.Sprintf("%s: expected %s, actual %s (%s)", mismatch.Error(), mismatch.Expected, mismatch.Actual, mismatch.Boundary))
			provenance, provenanceErr := a.currentFactsGenerationProvenance(ctx, fluctlightID, mismatch.Expected, mismatch.Actual)
			if provenanceErr != nil {
				provenance = map[string]any{"available": false, "complete": false, "sources": []any{}}
			}
			payload["current_facts_generation_sources"] = provenance
		}
	}
	a.recordDiagnosticEvent(ctx, "agent.run.termination", "error", fluctlightID, inboxID, correlationID, payload)
	if err := a.scheduleCognitionFollowups(ctx, fluctlightID); err != nil {
		a.recordDiagnosticEvent(ctx, "cognition.followup.degraded", "warning", fluctlightID, inboxID, correlationID, map[string]any{"error_code": "followup_schedule_failed"})
	}
	return nil
}

func (a *App) settleAgentConversationTurn(ctx context.Context, inboxID, turnID, fluctlightID, actorID string, projection ContextProjection, decision, responsePlan, assistant map[string]any, mediaIntentID string, outcome agentCommittedOutcome) error {
	return withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		return a.settleAgentConversationTurnTx(ctx, tx, inboxID, turnID, fluctlightID, actorID, projection, decision, responsePlan, assistant, mediaIntentID, outcome, false)
	})
}

func (a *App) settleAgentConversationTurnTx(ctx context.Context, tx pgx.Tx, inboxID, turnID, fluctlightID, actorID string, projection ContextProjection, decision, responsePlan, assistant map[string]any, mediaIntentID string, outcome agentCommittedOutcome, atomicDirect bool) error {
	if err := requireConversationBudgetTx(ctx, tx, inboxID, a.now().UTC(), true); err != nil {
		return err
	}
	var inboxStatus, inboxError string
	if err := tx.QueryRow(ctx, `SELECT status,COALESCE(error_code,'') FROM public.cognition_inbox WHERE id=$1 FOR UPDATE`, inboxID).Scan(&inboxStatus, &inboxError); err != nil {
		return err
	}
	if inboxStatus == "failed" && inboxError == "superseded_by_newer_turn" {
		return errCognitionTurnSuperseded
	}
	if inboxStatus != "pending" && inboxStatus != "claimed" {
		return ErrConflict
	}
	expectedFoundation, expectedState, expectedLife, expectedFacts, err := a.agentSettlementAuthorityRevisionsTx(ctx, tx, fluctlightID, projection, outcome)
	if err != nil {
		return err
	}
	if err := a.requireCognitionAuthorityRevisionsTx(ctx, tx, fluctlightID, expectedFoundation, expectedState, expectedLife, a.now().UTC()); err != nil {
		return err
	}
	if expectedFacts != "" {
		if err := a.requireCurrentFactsRevisionTx(ctx, tx, fluctlightID, expectedFacts); err != nil {
			return err
		}
	}
	actionType := "reply"
	if strings.TrimSpace(stringValue(assistant["id"])) == "" && pendingReplyDraft(outcome.Results) == "" {
		actionType = "no_op"
	}
	actionID := "agent_turn_" + stableDigest(inboxID)
	// A Writer reply was read after publication (T-398): its reading supplies
	// the appraisal and goal candidates as the direct reply's does.
	publishedReading := turnReading{}
	if !atomicDirect {
		if reading, _, read := publishedTurnReading(outcome.Results); read {
			publishedReading = reading
			applyTurnReadingToDecision(decision, reading)
		}
	}
	if err := a.applyFrozenCognitiveStagesTx(ctx, tx, fluctlightID, inboxID, decision, actionType, actionID, expectedState); err != nil {
		return err
	}
	if err := applyTurnRelationshipTx(ctx, tx, fluctlightID, actorID, projection.ReferenceIndex.ActiveProfileID, publishedReading.Relationship, inboxID); err != nil {
		return err
	}
	if err := persistClaimsTx(ctx, tx, fluctlightID, inboxID, responsePlan, a.now()); err != nil {
		return err
	}
	assessmentID := "assessment_" + stableDigest(inboxID)
	decisionID := "decision_" + stableDigest(inboxID)
	if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_assessments(id,inbox_id,fluctlight_id,payload,schema_version,model,model_version,prompt_version,correlation_id) VALUES($1,$2,$3,$4,'structured-turn.v2','configured','configured','formal-agent.v1',$5) ON CONFLICT DO NOTHING`, assessmentID, inboxID, fluctlightID, jsonBytes(decision), "turn:"+turnID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_decision_proposals(id,assessment_id,fluctlight_id,action_type,payload,confidence,evidence_refs) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, decisionID, assessmentID, fluctlightID, actionType, jsonBytes(decision), jsonString(decision["confidence"]), jsonBytes(arrayValue(decision["evidence_refs"]))); err != nil {
		return err
	}
	messageIDs := make([]any, 0)
	for _, reply := range committedConversationReplyResults(outcome.Results) {
		if id := strings.TrimSpace(stringValue(mapValue(reply.Output)["target_ref"])); id != "" {
			messageIDs = append(messageIDs, id)
		}
	}
	if len(messageIDs) == 0 {
		if id := strings.TrimSpace(stringValue(assistant["id"])); id != "" {
			messageIDs = append(messageIDs, id)
		}
	}
	if err := a.enqueueTurnGoalCandidatesTx(ctx, tx, fluctlightID, inboxID, projection, decision); err != nil {
		return err
	}
	causality, err := frozenDecisionCausality(decision)
	if err != nil {
		return err
	}
	resultPayload := map[string]any{
		"message_id": stringValue(assistant["id"]), "message_ids": messageIDs, "media_intent_id": mediaIntentID,
		"capability_invocations": outcome.Invocations, "capability_results": outcome.Results,
		"goal_refs": decision["goal_refs"], "intention_refs": decision["intention_refs"], "context_references": causality["context_references"],
	}
	if atomicDirect {
		resultPayload["settlement_contract"] = "direct-main.v1"
		if preference := mapValue(responsePlan["output_preference_decision"]); len(preference) > 0 {
			resultPayload["output_preference_decision"] = settledOutputPreference(preference, actionType, outcome.Invocations, outcome.Results, a.capabilityRegistryForContext(ctx))
		}
	}
	settlementStatus := "processed"
	if ref := pendingReplyDraft(outcome.Results); ref != "" && len(messageIDs) == 0 {
		settlementStatus = "waiting_reply"
		resultPayload["reply_draft_ref"] = ref
		if err := enqueueReplyContinuationTx(ctx, tx, ref); err != nil {
			return err
		}
	}
	command, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status=$3::varchar,processed_at=CASE WHEN $3::varchar='processed' THEN now() ELSE NULL END,claimed_by=NULL,claimed_at=NULL,error_code=NULL,payload=jsonb_set(payload,'{agent_result}',$2::jsonb,true) WHERE id=$1 AND status IN ('pending','claimed')`, inboxID, jsonBytes(resultPayload), settlementStatus)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads h SET last_processed_sequence=GREATEST(h.last_processed_sequence,i.sequence) FROM public.cognition_inbox i WHERE h.fluctlight_id=i.fluctlight_id AND i.id=$1`, inboxID); err != nil {
		return err
	}
	if err := a.recordRelationshipInteractionTx(ctx, tx, fluctlightID, actorID, len(mapValue(decision["appraisal"])) > 0, replyProfileFromOutcome(outcome, projection)); err != nil {
		return err
	}
	if err := enqueueQuietPeriodReflectionIntentTx(ctx, tx, fluctlightID, inboxID, a.now().UTC().Add(a.reflectionDelay(ctx)), "conversation_quiet_period"); err != nil {
		return err
	}
	outcomes, err := buildActionOutcomes(actionID, fluctlightID, inboxID, actionType, outcome.Results, resultPayload, a.capabilityRegistry(), a.now().UTC())
	if err != nil {
		return err
	}
	if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
		return err
	}
	_, err = appendProcessedCognitionFactTx(ctx, tx, fluctlightID, "autonomy.result", map[string]any{"action_id": actionID, "source_fact_id": inboxID, "result": resultPayload, "outcomes": outcomes}, "action-result:"+actionID)
	return err
}

func (a *App) agentSettlementAuthorityRevisionsTx(ctx context.Context, tx pgx.Tx, fluctlightID string, projection ContextProjection, outcome agentCommittedOutcome) (int, int, string, string, error) {
	foundation, currentState, lifeContext, currentFacts := projection.ContextRevision, projection.CurrentStateRevision, projection.LifeContextRevision, projection.CurrentFactsRevision
	if start := projection.AuthorityAtRunStart; start != nil {
		foundation, currentState, lifeContext, currentFacts = start.Foundation, start.CurrentState, start.LifeContext, start.CurrentFacts
	}
	resultByCall := make(map[string]CapabilityResult, len(outcome.Results))
	for _, result := range outcome.Results {
		resultByCall[strings.TrimSpace(result.CallID)] = result
	}
	firstInvocation := 0
	if start := projection.AuthorityAtRunStart; start != nil && start.AfterRecoveryCallID != "" {
		rejected, found := resultByCall[start.StaleReplyCallID]
		legacyStale := rejected.Status == "failed" && rejected.ErrorCode == "life_context_stale"
		if !found || rejected.CapabilityName != conversationReplyCapabilityName || (!legacyStale && !handledStaleReplyRecovery(rejected)) {
			return 0, 0, "", "", errors.New("agent_recovery_anchor_invalid")
		}
		boundary, rejection := -1, -1
		for index, invocation := range outcome.Invocations {
			if invocation.CallID == start.AfterRecoveryCallID {
				boundary = index
			}
			if invocation.CallID == start.StaleReplyCallID {
				rejection = index
			}
		}
		if boundary < 0 || rejection < 0 || rejection > boundary {
			return 0, 0, "", "", errors.New("agent_recovery_anchor_invalid")
		}
		// These earlier effects remain in outcomes/audit. Their actual state was
		// reread by the next model decision, so only later receipts extend CAS.
		firstInvocation = boundary + 1
	}
	for _, invocation := range outcome.Invocations[firstInvocation:] {
		result, found := resultByCall[strings.TrimSpace(invocation.CallID)]
		if !found || (result.Status != "completed" && result.Status != "accepted") {
			continue
		}
		definition, registered := a.capabilityRegistry().Definition(invocation.CapabilityName)
		if !registered {
			return 0, 0, "", "", ErrCapabilityNotFound
		}
		if definition.Type == CapabilityTypeQuery && definition.SideEffectClass == "read_only" {
			continue
		}
		operationID := strings.TrimSpace(invocation.Metadata.OperationID)
		if operationID == "" {
			return 0, 0, "", "", errors.New("agent_tool_operation_identity_missing")
		}
		var encoded []byte
		if err := tx.QueryRow(ctx, `SELECT invocation->'authority_revisions' FROM public.tool_executions WHERE fluctlight_id=$1 AND capability_name=$2 AND operation_id=$3`, fluctlightID, invocation.CapabilityName, operationID).Scan(&encoded); err != nil {
			return 0, 0, "", "", err
		}
		var authority ToolAuthorityRevisions
		if err := json.Unmarshal(encoded, &authority); err != nil || strings.TrimSpace(authority.LifeContext) == "" {
			return 0, 0, "", "", errors.New("agent_tool_authority_receipt_invalid")
		}
		if authority.Before == nil {
			return 0, 0, "", "", errors.New("agent_tool_authority_receipt_invalid")
		}
		if err := compareCognitionAuthorityRevisions(foundation, currentState, lifeContext, authority.Before.Foundation, authority.Before.CurrentState, authority.Before.LifeContext); err != nil {
			return 0, 0, "", "", err
		}
		if currentFacts != "" && currentFacts != authority.Before.CurrentFacts {
			return 0, 0, "", "", &currentFactsMismatch{Expected: currentFacts, Actual: authority.Before.CurrentFacts, Boundary: "tool_receipt"}
		}
		foundation, currentState, lifeContext = authority.Foundation, authority.CurrentState, authority.LifeContext
		if currentFacts != "" {
			currentFacts = authority.CurrentFacts
		}
	}
	return foundation, currentState, lifeContext, currentFacts, nil
}

// ProcessWakeUp runs the registered Wake-up Agent and records the already
// committed Tool outcome. It never creates a second autonomy/capability action
// that could replay the Agent's ToolCalls.
func (a *App) ProcessWakeUp(ctx context.Context, fluctlightID string, cycle int) (map[string]any, error) {
	if strings.TrimSpace(fluctlightID) == "" {
		return nil, errors.New("wake_up_fluctlight_id_required")
	}
	if cycle < 0 {
		return nil, errors.New("wake_up_cycle_invalid")
	}
	ctx, releaseLogical, logicalErr := a.enterLogicalRun(ctx, fluctlightID, "wakeup")
	if logicalErr != nil {
		return nil, logicalErr
	}
	defer releaseLogical()

	correlationID := wakeUpCycleCorrelation(fluctlightID, cycle)
	cancelled := func() map[string]any {
		return map[string]any{"fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}
	}
	if a.lifecycleCancellationRequested(ctx, WakeUpProviderCancellationMarker(fluctlightID, cycle)) {
		return cancelled(), nil
	}
	if current, err := a.wakeUpExecutionCurrent(ctx, cycle); err != nil {
		return nil, err
	} else if !current {
		return cancelled(), nil
	}
	settings, err := a.readWakeUpSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		nextDue, err := a.ensureWakeUpNextDue(ctx, fluctlightID, cycle, "wake_up_disabled")
		if errors.Is(err, errLifecycleSupersededByCognition) {
			return cancelled(), nil
		}
		if err != nil {
			return nil, err
		}
		a.scheduleWakeUpHint(ctx, fluctlightID, cycle, nextDue)
		return map[string]any{"fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": "disabled", "reason": "wake_up_disabled", "next_due_at": nextDue.Format(instantLayout)}, nil
	}
	fluctlight, err := a.readFluctlightByID(ctx, fluctlightID)
	if err != nil {
		return nil, err
	}
	if fluctlight.Status != "active" {
		reason, status := "fluctlight_not_active", "inactive"
		if fluctlight.Status == "paused" {
			reason, status = "fluctlight_paused", "paused"
		}
		nextDue, err := a.ensureWakeUpNextDue(ctx, fluctlightID, cycle, reason)
		if errors.Is(err, errLifecycleSupersededByCognition) {
			return cancelled(), nil
		}
		if err != nil {
			return nil, err
		}
		a.scheduleWakeUpHint(ctx, fluctlightID, cycle, nextDue)
		return map[string]any{"fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": status, "reason": reason, "next_due_at": nextDue.Format(instantLayout)}, nil
	}
	ctx = WithProviderExecutionGuard(ctx, a.providerGuardForFluctlight(fluctlightID))
	wakeID := "wake_up_" + stableDigest(fluctlightID+":"+jsonString(cycle))
	var replayStatus, replayAction string
	var replayResult []byte
	if err := a.DB.Pool().QueryRow(ctx, `SELECT status,action_type,result FROM public.cognition_wakeups WHERE id=$1`, wakeID).Scan(&replayStatus, &replayAction, &replayResult); err == nil {
		nextDue, dueErr := a.ensureWakeUpNextDue(ctx, fluctlightID, cycle, "wake_up_replay_repaired")
		if errors.Is(dueErr, errLifecycleSupersededByCognition) {
			return cancelled(), nil
		}
		if dueErr != nil {
			return nil, dueErr
		}
		a.scheduleWakeUpHint(ctx, fluctlightID, cycle, nextDue)
		return map[string]any{"wake_up_id": wakeID, "fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": replayStatus, "reason": "wake_up_replayed", "action_type": replayAction, "result": decodeObject(replayResult), "next_due_at": nextDue.Format(instantLayout)}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var ownerID string
	if err := a.DB.Pool().QueryRow(ctx, `SELECT created_by_actor_id FROM public.fluctlights WHERE id=$1`, fluctlightID).Scan(&ownerID); err != nil {
		return nil, err
	}
	if err := a.repairGoalExecutionHandoffs(ctx, fluctlightID); err != nil {
		return nil, err
	}
	obligations, err := a.goalExecutionObligations(ctx, fluctlightID)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, goalExecutionObligationsKey{}, obligations)
	var manualCycle *int
	if err := a.DB.Pool().QueryRow(ctx, `SELECT (payload->>'kev_manual_cycle')::integer FROM public.platform_workflow_intents WHERE intent_id=$1`, "wake_up_intent:"+fluctlightID).Scan(&manualCycle); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	systemOneEnabled, err := wakeUpSystemOneEnabled(ctx, a.systemOneService(), manualCycle != nil && *manualCycle == cycle)
	if err != nil {
		return nil, err
	}
	// T-412: a due routine runs whatever the WakeUp gate would say.
	dueRoutineList, routineLocation, routineErr := a.dueRoutineActions(ctx, fluctlightID)
	if routineErr != nil {
		a.recordDiagnosticEvent(ctx, "routine.actions.unavailable", "warn", fluctlightID, wakeID, correlationID, map[string]any{"error": routineErr.Error()})
	}
	if systemOneEnabled && len(dueRoutineList) == 0 {
		_, life, err := a.readLifeContextSnapshotAt(ctx, fluctlightID, a.now().UTC())
		if err != nil {
			return nil, err
		}
		if stringValue(life["behavior_state"]) == "sleep" {
			return a.persistSleepingCycle(ctx, wakeID, fluctlightID, cycle)
		}
		state, stateErr := a.systemOneWakeUpState(ctx, fluctlightID, cycle, life)
		if stateErr != nil {
			return nil, stateErr
		}
		allowed, until, err := a.systemOneAutomaticGate(ctx, "runtime.wakeup", fluctlightID, wakeID, state)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return map[string]any{"status": "deferred", "reason": "system_one_deferred", "not_before": until.Format(time.RFC3339Nano), "cycle": cycle}, nil
		}
	}
	conversationID, err := a.EnsureDirectConversation(ctx, ownerID, fluctlightID)
	if err != nil {
		return nil, err
	}
	var routineFacts []map[string]any
	if len(dueRoutineList) > 0 {
		if _, life, lifeErr := a.readLifeContextSnapshotAt(ctx, fluctlightID, a.now().UTC()); lifeErr == nil && stringValue(life["behavior_state"]) != "sleep" {
			routineFacts = a.runDueRoutines(ctx, dueRoutineList, routineLocation, fluctlightID, ownerID, conversationID, wakeID)
		}
	}
	projectionRequest := ContextProjectionRequest{
		AuthorizationActorID: ownerID, TargetActorID: ownerID, TriggerSource: "periodic_check", FluctlightID: fluctlightID,
		ConversationID: conversationID, SourceFactID: wakeID,
		MemoryOperation: MemoryForWakeUp, MemoryConversationMode: MemoryConversationExact,
	}
	projection, err := a.BuildContextProjectionFor(ctx, projectionRequest)
	if err != nil {
		return nil, err
	}
	if stringValue(projection.LifeContext["behavior_state"]) == "sleep" {
		return a.persistSleepingCycle(ctx, wakeID, fluctlightID, cycle)
	}
	obligations = bindGoalExecutionObligations(obligations, projection.ReferenceIndex)
	ctx = context.WithValue(ctx, goalExecutionObligationsKey{}, obligations)
	decorateProjection := func(decorateCtx context.Context, target *ContextProjection) error {
		active, identityErr := a.hasActiveVisualIdentity(decorateCtx, fluctlightID)
		if identityErr != nil {
			return identityErr
		}
		if !active {
			if target.VisualIdentity == nil {
				target.VisualIdentity = map[string]any{}
			}
			target.VisualIdentity["missing"] = true
		}
		return nil
	}
	if err := decorateProjection(ctx, &projection); err != nil {
		return nil, err
	}
	policy, err := a.EvaluateAutonomyPolicy(ctx, fluctlightID, "capability", a.now().UTC())
	if err != nil {
		return nil, err
	}
	_ = policy // Effect authorization is rechecked atomically by each Tool; internal cognition can continue.
	ctx, err = a.withPrivateReplyRun(ctx, ToolExecutionRequest{AuthorizationPolicy: "autonomy", AuthorizationActorID: ownerID,
		FluctlightID: fluctlightID, ConversationID: conversationID, EvidenceID: wakeID, OperationID: "wake:" + wakeID, Surface: CapabilitySurfaceWakeUp},
		"")
	if err != nil {
		return nil, err
	}
	definitions := capabilityCatalog(a.capabilityRegistryForContext(ctx), CapabilitySurfaceWakeUp)
	schema := wakeUpResponseSchema()
	// WakeUp has one surface-owned fixed protocol. The dedicated rule remains
	// here for legacy formal-Agent callers, while surface rendering deduplicates
	// it instead of stacking the shared conversation/life protocols.
	operationRules := []string{capabilityWakeUpPolicyInstruction}
	if replyRun := replyRunFromContext(ctx); replyRun != nil && replyRun.Settings.Mode == "fact_only" {
		operationRules = append(operationRules, factOnlyConversationPolicy)
	}
	wakeInput := map[string]any{"cycle": cycle, "trigger_source": "periodic_check", "target_actor": "actor_user", "has_new_inbound_message": false, "schedule_status": wakeUpScheduleStatus(projection.Schedule), "goal_execution_obligations": publicGoalExecutionObligations(obligations)}
	if len(routineFacts) > 0 {
		wakeInput["routine_actions_done"] = routineFacts
		operationRules = append(operationRules, routineActionsDoneRule)
	}
	currentInput := jsonString(wakeInput)
	assembly, assembledProjection, err := a.assembleProjectionPromptForSurface(ctx, ProviderContextSurfaceWakeUp, projection, "cognitive_assessment", operationRules, currentInput, definitions, "wake_up_response", schema)
	if err != nil {
		return nil, err
	}
	projection = assembledProjection
	assembly = declareAssembledTaskInputSlots(assembly,
		PromptSlotTrace{SlotID: "wakeup_event", Source: "wakeup_cycle", SourceRefs: taskOptionalSourceRef("fact", wakeID), Reason: "periodic_wakeup_trigger"},
		PromptSlotTrace{SlotID: "wakeup_obligations", Source: "goal_execution_obligations_and_schedule", Reason: "current_wakeup_handoff"},
	)
	providerCtx := WithPromptDiagnostics(WithProviderCancellationKey(WithProviderCorrelation(WithProviderScenario(ctx, "wake_up"), correlationID), WakeUpProviderCancellationMarker(fluctlightID, cycle)), replyRunDiagnostics(ctx, assembly.Diagnostics))
	providerCtx = a.bindProjectionRefresh(providerCtx, projectionRequest, ProviderContextSurfaceWakeUp, "cognitive_assessment", operationRules, currentInput, definitions, "wake_up_response", schema, decorateProjection)
	assembly.ResponseFormat = schema
	providerCtx = withPhysicalModelRequestPolicy(providerCtx, wakeUpPhysicalRequestPolicy{})
	run, runErr := a.RunFormalAgent(providerCtx, FormalAgentWakeUp, FormalAgentRunInput{
		Prompt: assembly, Definitions: definitions,
		SchemaName: "wake_up_response", EnableThinking: structuredThinkingEnabledForSchema("wake_up_response"),
		Capability: &ADKCapabilityRequest{
			AuthorizationPolicy:  "autonomy",
			AuthorizationActorID: ownerID, FluctlightID: fluctlightID, ConversationID: conversationID,
			SourceFactID: wakeID, ActionID: "agent_wake_" + stableDigest(wakeID), OperationID: "wake:" + wakeID,
			CorrelationID: correlationID, Surface: CapabilitySurfaceWakeUp, Projection: projection,
		},
	})
	if run.Projection != nil {
		projection = *run.Projection
	}
	outcome, outcomeErr := committedAgentOutcome(run.Trace)
	if outcomeErr != nil {
		return nil, outcomeErr
	}
	if runErr != nil {
		// Tool facts remain committed. Record the failed Agent cycle so a retry
		// does not replay the complete run.
		_, persistErr := a.persistCommittedWakeUp(ctx, wakeID, fluctlightID, cycle, projection, map[string]any{"action_type": "no_op", "response_intent": "agent_failed", "influences": []any{}}, outcome, conversationID, "failed", "agent_run_failed")
		if persistErr != nil {
			return nil, persistErr
		}
		return nil, runErr
	}
	assessment, err := normalizeWakeUpAssessment(run.Completion.Structured)
	if err != nil {
		return nil, err
	}
	if _, err := freezeDecisionInfluences(assessment, projection, false); err != nil {
		return nil, err
	}
	status, reason := "no_op", "no_action_selected"
	if wakeUpCommittedActionType(outcome) != "no_op" {
		status, reason = "completed", "agent_tools_committed"
	}
	if a.lifecycleCancellationRequested(ctx, WakeUpProviderCancellationMarker(fluctlightID, cycle)) {
		status, reason = "cancelled", "superseded_by_cognition"
	}
	return a.persistCommittedWakeUp(ctx, wakeID, fluctlightID, cycle, projection, assessment, outcome, conversationID, status, reason)
}

// wakeUpCommittedActionType derives the public action classification only from
// authoritative native Tool receipts. The final model field remains useful as
// a diagnostic intent, but cannot claim an effect that did not commit.
func wakeUpPublishedReplyResults(results []CapabilityResult) []CapabilityResult {
	unsuppressed := make([]CapabilityResult, 0, len(results))
	for _, result := range results {
		if stringValue(mapValue(result.Output)["delivery_status"]) != "duplicate_suppressed" {
			unsuppressed = append(unsuppressed, result)
		}
	}
	return committedConversationReplyResults(unsuppressed)
}

func wakeUpCommittedActionType(outcome agentCommittedOutcome) string {
	hasReply, hasMoment, hasCapability := false, false, false
	for _, result := range outcome.Results {
		if result.Status != "completed" && result.Status != "accepted" {
			continue
		}
		output := mapValue(result.Output)
		switch result.CapabilityName {
		case conversationReplyCapabilityName:
			hasReply = hasReply || (result.Status == "completed" && stringValue(output["target_kind"]) == "conversation_message" && strings.TrimSpace(stringValue(output["target_ref"])) != "" && stringValue(output["delivery_status"]) != "duplicate_suppressed")
			continue
		case "moment.publish":
			hasMoment = hasMoment || (result.Status == "completed" && stringValue(output["target_kind"]) == "moment" && strings.TrimSpace(stringValue(output["target_ref"])) != "")
			continue
		}
		hasCapability = true
	}
	switch {
	case hasReply:
		return "proactive_message"
	case hasMoment:
		return "moment"
	case hasCapability:
		return "capability"
	default:
		return "no_op"
	}
}

func (a *App) persistCommittedWakeUp(ctx context.Context, wakeID, fluctlightID string, cycle int, projection ContextProjection, assessment map[string]any, outcome agentCommittedOutcome, conversationID, status, reason string) (map[string]any, error) {
	correlationID := wakeUpCycleCorrelation(fluctlightID, cycle)
	actionType := wakeUpCommittedActionType(outcome)
	factID := "wake_fact_" + stableDigest(wakeID)
	result := map[string]any{"status": status, "reason": reason, "response_intent": stringValue(assessment["response_intent"]), "conversation_id": conversationID, "capability_invocations": outcome.Invocations, "capability_results": outcome.Results}
	cadence, cadenceDiagnostics := wakeUpCadencePlanFromAssessment(assessment, a.now())
	cadence.Boundary = wakeUpLifeBoundary(projection, a.now().UTC())
	result["next_wake"] = cadenceDiagnostics
	var nextDue time.Time
	superseded := false
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || $1))`, fluctlightID); err != nil {
			return err
		}
		current, err := wakeUpExecutionCurrentTx(ctx, tx, cycle)
		if err != nil {
			return err
		}
		if !current {
			superseded = true
			return nil
		}
		stateRevision := -1
		if status != "failed" && status != "cancelled" {
			foundation, currentState, lifeContext, currentFacts, err := a.agentSettlementAuthorityRevisionsTx(ctx, tx, fluctlightID, projection, outcome)
			if err != nil {
				return err
			}
			stateRevision = currentState
			if err := a.requireCognitionAuthorityRevisionsTx(ctx, tx, fluctlightID, foundation, currentState, lifeContext, a.now().UTC()); err != nil {
				return err
			}
			if currentFacts != "" {
				if err := a.requireCurrentFactsRevisionTx(ctx, tx, fluctlightID, currentFacts); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,1,0) ON CONFLICT DO NOTHING`, fluctlightID); err != nil {
			return err
		}
		var sequence int
		if err := tx.QueryRow(ctx, `SELECT next_sequence FROM public.cognition_inbox_heads WHERE fluctlight_id=$1 FOR UPDATE`, fluctlightID).Scan(&sequence); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads SET next_sequence=$2,last_processed_sequence=GREATEST(last_processed_sequence,$3) WHERE fluctlight_id=$1`, fluctlightID, sequence+1, sequence); err != nil {
			return err
		}
		actionID := "agent_wake_" + stableDigest(wakeID)
		outcomes, err := buildActionOutcomes(actionID, fluctlightID, factID, actionType, outcome.Results, result, a.capabilityRegistry(), a.now().UTC())
		if err != nil {
			return err
		}
		payload := map[string]any{"event_type": "internal.wake_up", "wake_up_id": wakeID, "cycle": cycle, "action_type": actionType, "correlation_id": correlationID, "conversation_id": conversationID, "outcomes": outcomes}
		if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,processed_at) VALUES($1,$2,$3,'internal.wake_up',$4,$5,$6,$7,now(),'processed',now()) ON CONFLICT DO NOTHING`, factID, fluctlightID, sequence, jsonBytes(payload), wakeID, correlationID, wakeID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_wakeups(id,fluctlight_id,cycle,internal_dynamics,attention,thought,desire,agency,action_type,action_id,result,reflection_intent_id,status) VALUES($1,$2,$3,$4,'{}','{}','{}','{}',$5,NULL,$6,NULL,$7) ON CONFLICT DO NOTHING`, wakeID, fluctlightID, cycle, jsonBytes(projection.InnerState), actionType, jsonBytes(result), status); err != nil {
			return err
		}
		if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
			return err
		}
		// A proactive message was read after publication (T-398): the feeling
		// and relationship it shows settle with the WakeUp fact.
		if status != "failed" && status != "cancelled" {
			if reading, messageID, read := publishedTurnReading(outcome.Results); read {
				// A reading that cannot settle never loses the WakeUp record.
				savepoint, err := tx.Begin(ctx)
				if err != nil {
					return err
				}
				if err := a.settleWakeUpTurnReadingTx(ctx, savepoint, fluctlightID, factID, actionType, actionID, stateRevision, conversationID, projection, reading); err != nil {
					_ = savepoint.Rollback(ctx)
					a.recordDiagnosticEvent(ctx, "reply.turn_reading.unsettled", "warning", fluctlightID, factID, correlationID, map[string]any{"message_id": messageID, "error": boundedLifecycleCause(err.Error())})
				} else if err := savepoint.Commit(ctx); err != nil {
					return err
				}
			}
		}
		if err := appendOutboxTx(ctx, tx, "cognition.fact.created", "fluctlight", fluctlightID, fluctlightID, wakeID, correlationID, "wake-fact:"+wakeID, payload); err != nil {
			return err
		}
		if goalExecutionHandoffSettlementEligible(status) {
			obligations, _ := ctx.Value(goalExecutionObligationsKey{}).([]map[string]any)
			if err := settleGoalExecutionHandoffsTx(ctx, tx, fluctlightID, wakeID, obligations, a.now().UTC()); err != nil {
				return err
			}
		}
		nextDue, err = updateWakeUpNextDueTx(ctx, tx, fluctlightID, cycle, a.now().UTC(), cadence)
		if err != nil {
			return err
		}
		for _, reply := range wakeUpPublishedReplyResults(outcome.Results) {
			messageID := stringValue(mapValue(reply.Output)["target_ref"])
			var messageAt time.Time
			if err := tx.QueryRow(ctx, `SELECT created_at FROM public.conversation_messages WHERE id=$1 AND author_actor_id=$2 AND kind='assistant'`, messageID, fluctlightID).Scan(&messageAt); err != nil {
				return err
			}
			if err := setWakeUpIdleEpochTx(ctx, tx, fluctlightID, messageID, messageAt); err != nil {
				return err
			}
			nextDue = messageAt.UTC().Add(wakeUpFirstIdleDelay)
		}
		if status != "failed" && status != "cancelled" {
			if ref := pendingReplyDraft(outcome.Results); ref != "" {
				if err := enqueueReplyContinuationTx(ctx, tx, ref); err != nil {
					return err
				}
			}
		}
		return appendOutboxTx(ctx, tx, "wake_up.completed", "fluctlight", fluctlightID, fluctlightID, wakeID, correlationID, "wake-up:"+wakeID, map[string]any{"wake_up_id": wakeID, "cycle": cycle, "action_type": actionType, "correlation_id": correlationID, "next_due_at": nextDue.Format(instantLayout)})
	})
	if err != nil {
		return nil, err
	}
	if superseded {
		return map[string]any{"wake_up_id": wakeID, "fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": "cancelled", "reason": "superseded_by_cognition"}, nil
	}
	a.scheduleWakeUpHint(ctx, fluctlightID, cycle, nextDue)
	return map[string]any{"wake_up_id": wakeID, "fluctlight_id": fluctlightID, "cycle": cycle, "correlation_id": correlationID, "status": status, "reason": reason, "action_type": actionType, "result": result, "next_due_at": nextDue.Format(instantLayout)}, nil
}

// ProcessNativeCognitionFact consumes the final contract and the Tool trace
// produced by the registered native-cognition Agent. No ToolCall is prepared
// or executed again after the Agent returns.
// bindIntentionDueFact replaces the pre-transition reference with the exact
// due revision visible in this Agent projection. The durable fact remains the
// audit source; neither a Provider-supplied ref nor a guessed token is trusted.
func decisionReferencesDueEntity(refs []string, current ContextReferenceIndex, expected ContextReference) bool {
	if expected.EntityID == "" {
		return false
	}
	for _, ref := range refs {
		entry, ok := current.ByRef[ref]
		if ok && entry.Kind == expected.Kind && entry.EntityID == expected.EntityID {
			return true
		}
	}
	return false
}

func (a *App) bindIntentionDueFact(ctx context.Context, fluctlightID string, payload []byte, projection ContextProjection) ([]byte, map[string]any, error) {
	fact := decodeObject(payload)
	candidate := mapValue(fact["candidate"])
	intentionID := strings.TrimSpace(stringValue(fact["source_fact_id"]))
	attemptID := strings.TrimSpace(stringValue(candidate["attempt_id"]))
	revision := intValue(candidate["intention_revision"])
	if intentionID == "" || attemptID == "" || revision <= 0 || !validAgencyReference(stringValue(candidate["intention_ref"]), ContextReferenceIntention) || !validAgencyReference(stringValue(candidate["goal_ref"]), ContextReferenceGoal) {
		return nil, nil, errors.New("intention_due_fact_identity_invalid")
	}
	var goalID, currentAttempt, status string
	var currentRevision int
	if err := a.DB.Pool().QueryRow(ctx, `SELECT COALESCE(goal_id,''),COALESCE(current_attempt_id,''),status,revision FROM public.fluctlight_intentions WHERE id=$1 AND fluctlight_id=$2`, intentionID, fluctlightID).Scan(&goalID, &currentAttempt, &status, &currentRevision); err != nil {
		return nil, nil, err
	}
	if goalID == "" || currentAttempt != attemptID || status != string(IntentionDue) || currentRevision != revision {
		return nil, nil, errors.New("intention_due_fact_stale")
	}
	goalRef, intentionRef := "", ""
	for ref, entry := range projection.ReferenceIndex.ByRef {
		switch {
		case entry.Kind == ContextReferenceGoal && entry.EntityID == goalID:
			goalRef = ref
		case entry.Kind == ContextReferenceIntention && entry.EntityID == intentionID && entry.Revision == revision:
			intentionRef = ref
		}
	}
	if goalRef == "" || intentionRef == "" || stringValue(decodeObject(projection.ReferenceIndex.ByRef[intentionRef].Snapshot)["goal_ref"]) != goalRef {
		return nil, nil, errors.New("intention_due_fact_reference_stale")
	}
	candidate["goal_ref"], candidate["intention_ref"] = goalRef, intentionRef
	fact["candidate"] = candidate
	return jsonBytes(fact), fact, nil
}

func (a *App) ProcessNativeCognitionFact(ctx context.Context, inboxID string) error {
	logicalOwner, logicalErr := a.logicalRunOwner(ctx, inboxID)
	if logicalErr != nil {
		return logicalErr
	}
	ctx, releaseLogical, logicalErr := a.enterLogicalRun(ctx, logicalOwner, "native_cognition")
	if logicalErr != nil {
		return logicalErr
	}
	defer releaseLogical()

	var fluctlightID, eventType, status, errorCode string
	var payload []byte
	if err := a.DB.Pool().QueryRow(ctx, `SELECT fluctlight_id,event_type,payload,status,COALESCE(error_code,'') FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&fluctlightID, &eventType, &payload, &status, &errorCode); err != nil {
		return err
	}
	if status == "processed" {
		return nil
	}
	if status == "failed" {
		return errors.New(firstString(errorCode, "native_cognition_failed"))
	}
	if eventType == intentionDueFactType {
		stopped, err := a.prepareNativeDueAttempt(ctx, inboxID, fluctlightID)
		if err != nil {
			return err
		}
		if stopped {
			return nil
		}
	}
	factPayload := decodeObject(payload)
	if depth := intValue(factPayload["native_cognition_depth"]); nativeCognitionCycleGuarded(depth) {
		return a.settleNativeCognitionCycleGuard(ctx, inboxID, depth)
	}
	if preemptErr := a.CancelLifecycleForCognition(ctx, fluctlightID, "cognition:"+inboxID); preemptErr != nil {
		a.recordDiagnosticEvent(ctx, "native_cognition.lifecycle_preemption.degraded", "warning", fluctlightID, inboxID, "native-cognition:"+inboxID, map[string]any{"error_code": "lifecycle_preemption_failed"})
	}
	var ownerID string
	if err := a.DB.Pool().QueryRow(ctx, `SELECT created_by_actor_id FROM public.fluctlights WHERE id=$1`, fluctlightID).Scan(&ownerID); err != nil {
		return err
	}
	// Bind an existing private-contact authority before building the snapshot,
	// so any selected message Tool and refreshed continuation share one scope.
	contactID, contactErr := a.DB.DirectConversationID(ctx, ownerID, fluctlightID)
	if errors.Is(contactErr, ErrNotFound) {
		if failErr := a.failAgentTurnAfterRun(ctx, inboxID, agentCommittedOutcome{}, "direct_conversation_missing", ErrNotFound); failErr != nil {
			return failErr
		}
		return nil
	}
	if contactErr != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, agentCommittedOutcome{}, "native_cognition_projection_failed", contactErr)
		return contactErr
	}
	projectionRequest := ContextProjectionRequest{
		ConversationID:       contactID,
		AuthorizationActorID: ownerID, TargetActorID: ownerID, TriggerSource: eventType, FluctlightID: fluctlightID,
		SourceFactID: inboxID, MemoryOperation: MemoryForNativeCognition,
		MemoryConversationMode: MemoryConversationGlobalOnly,
		MemoryCues:             []MemoryQueryCue{{Kind: "native_event_type", Text: eventType}, {Kind: "native_fact", Text: jsonString(compactProviderFact(payload))}},
	}
	if eventType == ownerDiaryReplyFactType {
		candidate := mapValue(factPayload["candidate"])
		currentInput := jsonString(map[string]any{"kind": "owner_response_to_diary", "diary_body": candidate["diary_body"], "owner_response": candidate["feedback"], "scope": "remote communication about a subjective diary; no physical co-presence or body rewrite"})
		projectionRequest.CurrentUserText = currentInput
		replyCtx, replyErr := a.withPrivateReplyRun(ctx, ToolExecutionRequest{AuthorizationActorID: ownerID, SubjectActorID: ownerID, FluctlightID: fluctlightID, ConversationID: contactID, EvidenceID: inboxID, RunID: "diary-reply:" + inboxID, OperationID: "diary-reply:" + inboxID, Surface: CapabilitySurfaceNativeCognition}, currentInput)
		if replyErr != nil {
			return replyErr
		}
		ctx = replyCtx
	}
	projection, err := a.BuildContextProjectionFor(ctx, projectionRequest)
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, agentCommittedOutcome{}, "native_cognition_projection_failed", err)
		return err
	}
	// A due fact is enqueued before the Intention's due revision is projected.
	// Bind its persisted entity/attempt to the current, scoped reference index
	// before showing the fact to the model or checking its influences.
	if eventType == intentionDueFactType {
		payload, factPayload, err = a.bindIntentionDueFact(ctx, fluctlightID, payload, projection)
		if err != nil {
			_ = a.failAgentTurnAfterRun(ctx, inboxID, agentCommittedOutcome{}, "native_cognition_due_binding_failed", err)
			return err
		}
		// The model may commit an activity Tool and fail before final settlement.
		// Freeze the scoped, Core-owned due references before any Tool can run.
		candidate := mapValue(factPayload["candidate"])
		goalRef, intentionRef := stringValue(candidate["goal_ref"]), stringValue(candidate["intention_ref"])
		frozen := map[string]any{"inbox_id": inboxID, "intention_id": factPayload["source_fact_id"], "attempt_id": candidate["attempt_id"],
			"intention_revision": candidate["intention_revision"], "goal_ref": goalRef, "intention_ref": intentionRef,
			"context_references": map[string]ContextReference{goalRef: projection.ReferenceIndex.ByRef[goalRef], intentionRef: projection.ReferenceIndex.ByRef[intentionRef]}}
		freezeErr := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
			if err := a.beginDueAttemptTx(ctx, tx, fluctlightID, inboxID, frozen); err != nil {
				return err
			}
			command, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET payload=jsonb_set(payload,'{due_context}',$2::jsonb,true) WHERE id=$1 AND fluctlight_id=$3 AND status IN ('pending','claimed') AND payload->>'source_fact_id'=$4`, inboxID, jsonBytes(frozen), fluctlightID, stringValue(factPayload["source_fact_id"]))
			if err != nil {
				return err
			}
			if command.RowsAffected() != 1 {
				return ErrConflict
			}
			return nil
		})
		if freezeErr != nil {
			return freezeErr
		}
	}
	providerCtx := WithProviderCorrelation(WithProviderScenario(ctx, "native_cognition"), "native-cognition:"+inboxID)
	taskResult, runErr := a.RunNativeCognitionTask(providerCtx, NativeCognitionTaskInput{EventType: eventType, Fact: payload, Projection: projection, ProjectionRequest: projectionRequest})
	outcome, outcomeErr := committedAgentOutcome(taskResult.Trace)
	if outcomeErr != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "agent_trace_invalid", outcomeErr)
		return outcomeErr
	}
	if runErr != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "native_cognition_agent_failed", runErr)
		return runErr
	}
	initialReferences := projection.ReferenceIndex
	projection = taskResult.Projection
	stages, semanticStages, err := normalizeCognitiveStages(taskResult.Completion.Structured, len(outcome.Invocations) > 0)
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "native_cognition_final_contract_invalid", err)
		return err
	}
	if _, err := freezeDecisionInfluences(stages, projection, false); err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "native_cognition_influences_invalid", err)
		return err
	}
	stages["goal_event_candidates"] = taskResult.Completion.Structured["goal_event_candidates"]
	causality, err := frozenDecisionCausality(stages)
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "native_cognition_causality_invalid", err)
		return err
	}
	if !semanticStages {
		stages["cognitive_state_transition"] = "not_proposed"
	}
	if eventType == intentionDueFactType {
		dueFact := mapValue(factPayload["candidate"])
		goalRef := strings.TrimSpace(stringValue(dueFact["goal_ref"]))
		intentionRef := strings.TrimSpace(stringValue(dueFact["intention_ref"]))
		// A committed Tool can revise the Intention and refresh its opaque ref.
		// The final influences must still name the same authorized entities, not
		// a token whose revision existed before that Tool committed.
		if goalRef == "" || intentionRef == "" || !decisionReferencesDueEntity(decisionServiceRefValues(stages["goal_refs"]), projection.ReferenceIndex, initialReferences.ByRef[goalRef]) || !decisionReferencesDueEntity(decisionServiceRefValues(stages["intention_refs"]), projection.ReferenceIndex, initialReferences.ByRef[intentionRef]) {
			err := errors.New("intention_due_service_influences_required")
			_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "intention_due_service_influences_required", err)
			return err
		}
	}
	settlement := map[string]any{"status": "completed", "capability_invocations": outcome.Invocations, "capability_results": outcome.Results,
		"goal_refs": stages["goal_refs"], "intention_refs": stages["intention_refs"], "context_references": causality["context_references"]}
	if eventType == intentionDueFactType {
		settlement["status"], settlement["reason_code"] = dueActionSettlement(outcome.Results, a.capabilityRegistry())
	}
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		foundation, currentRevision, lifeContext, currentFacts, err := a.agentSettlementAuthorityRevisionsTx(ctx, tx, fluctlightID, projection, outcome)
		if err != nil {
			return err
		}
		if err := a.requireCognitionAuthorityRevisionsTx(ctx, tx, fluctlightID, foundation, currentRevision, lifeContext, a.now().UTC()); err != nil {
			return err
		}
		if currentFacts != "" {
			if err := a.requireCurrentFactsRevisionTx(ctx, tx, fluctlightID, currentFacts); err != nil {
				return err
			}
		}
		if err := a.enqueueTurnGoalCandidatesTx(ctx, tx, fluctlightID, inboxID, projection, stages); err != nil {
			return err
		}
		actionID := "agent_native_" + stableDigest(inboxID)
		if err := a.applyFrozenCognitiveStagesTx(ctx, tx, fluctlightID, inboxID, stages, "no_op", actionID, currentRevision); err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='processed',processed_at=now(),claimed_by=NULL,claimed_at=NULL,error_code=NULL,payload=jsonb_set(payload,'{agent_result}',$2::jsonb,true) WHERE id=$1 AND status IN ('pending','claimed')`, inboxID, jsonBytes(settlement))
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads h SET last_processed_sequence=GREATEST(h.last_processed_sequence,i.sequence) FROM public.cognition_inbox i WHERE h.fluctlight_id=i.fluctlight_id AND i.id=$1`, inboxID); err != nil {
			return err
		}
		outcomes, err := buildActionOutcomes(actionID, fluctlightID, inboxID, "no_op", outcome.Results, settlement, a.capabilityRegistry(), a.now().UTC())
		if err != nil {
			return err
		}
		allOutcomes := outcomes
		if eventType == intentionDueFactType {
			// The start Tool already committed its pending outcomes alongside its
			// activity. Keep that frozen causality, even if the activity resolved
			// while the model was producing the final contract.
			remaining := make([]ActionOutcome, 0, len(outcomes))
			for _, candidate := range outcomes {
				var existingID, existingRef string
				lookupErr := tx.QueryRow(ctx, `SELECT id,COALESCE(external_ref,'') FROM public.cognition_action_outcomes WHERE action_id=$1 AND call_id=$2`, actionID, candidate.CallID).Scan(&existingID, &existingRef)
				if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
					return lookupErr
				}
				if lookupErr == nil {
					if existingID != candidate.ID || (candidate.ExternalRef != "" && candidate.ExternalRef != existingRef) {
						return errors.New("native_due_outcome_conflict")
					}
					continue
				}
				remaining = append(remaining, candidate)
			}
			outcomes = remaining
		}
		if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
			return err
		}
		_, err = appendProcessedCognitionFactTx(ctx, tx, fluctlightID, "autonomy.result", map[string]any{"action_id": actionID, "source_fact_id": inboxID, "result": settlement, "outcomes": allOutcomes}, "action-result:"+actionID)
		return err
	})
	if err != nil {
		_ = a.failAgentTurnAfterRun(ctx, inboxID, outcome, "native_cognition_settlement_failed", err)
		return err
	}
	if followupErr := a.scheduleCognitionFollowups(ctx, fluctlightID); followupErr != nil {
		a.recordDiagnosticEvent(ctx, "native_cognition.followup.degraded", "warning", fluctlightID, inboxID, "native-cognition:"+inboxID, map[string]any{"error_code": "followup_schedule_failed"})
	}
	return nil
}

// ProcessDailyReview records the registered Agent's committed Tool results in
// the autonomy ledger. There is no follow-up autonomy.action or
// capability.action intent because those calls already ran in the Agent loop.
func (a *App) ProcessDailyReview(ctx context.Context, fluctlightID, localDate string) (map[string]any, error) {
	fluctlight, err := a.readFluctlightByID(ctx, fluctlightID)
	if err != nil {
		return nil, err
	}
	if fluctlight.Status != "active" {
		return map[string]any{"fluctlight_id": fluctlightID, "local_date": localDate, "timezone": stringValue(fluctlight.Identity["timezone"]), "status": "inactive"}, nil
	}
	timezone := firstString(fluctlight.Identity["timezone"], "Asia/Shanghai")
	location, err := time.LoadLocation(canonicalTimezone(timezone))
	if err != nil {
		return nil, err
	}
	if localDate == "" {
		localDate = a.now().In(location).Format("2006-01-02")
	}
	_, err = time.ParseInLocation("2006-01-02", localDate, location)
	if err != nil {
		return nil, errors.New("daily_review_date_invalid")
	}
	release, acquired, err := a.tryDailyReviewExecutionLock(ctx, fluctlightID, localDate)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return map[string]any{"fluctlight_id": fluctlightID, "local_date": localDate, "timezone": location.String(), "status": "in_progress"}, nil
	}
	defer release()
	var scheduleReady bool
	if err := a.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.life_schedules WHERE fluctlight_id=$1 AND local_date=$2 AND status='accepted')`, fluctlightID, localDate).Scan(&scheduleReady); err != nil {
		return nil, err
	}
	if !scheduleReady {
		return map[string]any{"fluctlight_id": fluctlightID, "local_date": localDate, "timezone": location.String(), "status": "pending", "error_code": "schedule_pending"}, nil
	}
	ownerID, conversationID, err := a.directTarget(ctx, fluctlightID)
	if errors.Is(err, ErrNotFound) {
		return map[string]any{"fluctlight_id": fluctlightID, "local_date": localDate, "timezone": location.String(), "status": "rejected", "error_code": "direct_conversation_missing"}, nil
	}
	if err != nil {
		return nil, err
	}
	sourceFactID := "daily-review:" + fluctlightID + ":" + localDate
	projectionRequest := ContextProjectionRequest{
		AuthorizationActorID: ownerID, TargetActorID: ownerID, TriggerSource: "daily_review", FluctlightID: fluctlightID,
		ConversationID: conversationID, SourceFactID: sourceFactID,
		MemoryOperation: MemoryForDailyReview, MemoryConversationMode: MemoryConversationExact,
	}
	projection, err := a.BuildContextProjectionFor(ctx, projectionRequest)
	if err != nil {
		return nil, err
	}
	workflowID := "go-autonomy:" + fluctlightID + ":" + localDate
	actionID := "autonomy_" + stableDigest(workflowID)
	var existingStatus, existingType string
	if err := a.DB.Pool().QueryRow(ctx, `SELECT status,action_type FROM public.autonomy_actions WHERE id=$1`, actionID).Scan(&existingStatus, &existingType); err == nil {
		return map[string]any{"action_id": actionID, "action_type": existingType, "local_date": localDate, "timezone": location.String(), "status": existingStatus}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	policy, err := a.EvaluateAutonomyPolicy(ctx, fluctlightID, "capability", a.now().UTC())
	if err != nil {
		return nil, err
	}
	taskResult, runErr := a.RunDailyReviewTask(ctx, DailyReviewTaskInput{LocalDate: localDate, Projection: projection, ProjectionRequest: projectionRequest})
	outcome, outcomeErr := committedAgentOutcome(taskResult.Trace)
	if outcomeErr != nil {
		return nil, outcomeErr
	}
	decision := cloneMap(taskResult.Completion.Structured)
	if decision == nil {
		decision = map[string]any{}
	}
	if runErr == nil {
		if _, err := freezeDecisionInfluences(decision, taskResult.Projection, false); err != nil {
			return nil, err
		}
	}
	actionType := "no_op"
	status := "completed"
	if len(outcome.Results) > 0 {
		actionType = "capability"
		for _, result := range outcome.Results {
			if result.CapabilityName == "conversation.reply" && result.Status == "completed" {
				actionType = "proactive_message"
			}
			if result.CapabilityName == "moment.publish" && result.Status == "completed" {
				actionType = "moment"
			}
		}
	}
	if runErr != nil {
		status = "failed"
	}
	payload := map[string]any{
		"conversation_id": conversationID, "source_fact_id": sourceFactID,
		"decision": decision, "capability_invocations": outcome.Invocations, "capability_results": outcome.Results,
	}
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if status != "failed" {
			foundation, currentState, lifeContext, currentFacts, err := a.agentSettlementAuthorityRevisionsTx(ctx, tx, fluctlightID, taskResult.Projection, outcome)
			if err != nil {
				return err
			}
			if err := a.requireCognitionAuthorityRevisionsTx(ctx, tx, fluctlightID, foundation, currentState, lifeContext, a.now().UTC()); err != nil {
				return err
			}
			if currentFacts != "" {
				if err := a.requireCurrentFactsRevisionTx(ctx, tx, fluctlightID, currentFacts); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.autonomy_actions(id,fluctlight_id,action_type,payload,policy_snapshot,expected_revisions,status,workflow_id,provider_request_id,created_at,settled_at,error_code) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,now(),now(),$10)`, actionID, fluctlightID, actionType, jsonBytes(payload), jsonBytes(policy.Snapshot), jsonBytes(map[string]any{"foundation_revision": taskResult.Projection.ContextRevision, "current_state_revision": taskResult.Projection.CurrentStateRevision, "life_context_revision": taskResult.Projection.LifeContextRevision}), status, workflowID, "formal_agent_daily_"+stableDigest(actionID), nullableString(map[bool]string{true: "agent_run_failed"}[runErr != nil])); err != nil {
			return err
		}
		outcomes, err := buildActionOutcomes(actionID, fluctlightID, sourceFactID, actionType, outcome.Results, payload, a.capabilityRegistry(), a.now().UTC())
		if err != nil {
			return err
		}
		if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
			return err
		}
		factID, err := appendProcessedCognitionFactTx(ctx, tx, fluctlightID, "autonomy.result", map[string]any{"action_id": actionID, "action_type": actionType, "status": status, "local_date": localDate, "capability_results": outcome.Results, "outcomes": outcomes}, "daily-review-result:"+actionID)
		if err != nil {
			return err
		}
		if err := insertReflectionIntentTx(ctx, tx, "reflection_intent:daily:"+actionID, "reflection:daily:"+actionID, map[string]any{"fluctlight_id": fluctlightID, "source_fact_id": factID, "action_id": actionID}); err != nil {
			return err
		}
		// Goal daily review has its own durable local 03:00 clock. Accepting a
		// schedule or finishing DailyReview must not mint another evaluation.
		return appendOutboxTx(ctx, tx, "autonomy.result.recorded", "fluctlight", fluctlightID, fluctlightID, actionID, "daily-review-result:"+actionID, "daily-review-result:"+actionID, payload)
	})
	if err != nil {
		return nil, err
	}
	if runErr != nil {
		return nil, runErr
	}
	return map[string]any{"action_id": actionID, "action_type": actionType, "local_date": localDate, "timezone": location.String(), "status": status, "owner_actor_id": ownerID, "capability_results": outcome.Results}, nil
}

func firstStringFromSlice(values []string) string {
	if len(values) > 0 {
		return values[0]
	}
	return ""
}
