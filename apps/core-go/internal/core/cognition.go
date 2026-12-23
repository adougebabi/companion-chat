package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type frozenTurn struct {
	ID         string
	InboxID    string
	ActionType string
	Payload    map[string]any
	StateRev   int
	Status     string
	ErrorCode  string
}

const maxNativeCognitionDepth = 1

func nativeCognitionCycleGuarded(depth int) bool {
	return depth > maxNativeCognitionDepth
}

// ProcessCognitionInbox is the Worker-owned entry point for a committed
// conversation fact. HandleTurn is idempotent on the inbox/message keys, so a
// retry resumes the same fact instead of consuming another turn.
func (a *App) processCognitionInbox(ctx context.Context, inboxID string) (map[string]any, error) {
	if inboxID == "" {
		return nil, errors.New("cognition_inbox_id_required")
	}
	var logicalOwner, eventType string
	logicalErr := a.DB.Pool().QueryRow(ctx, `SELECT fluctlight_id,event_type FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&logicalOwner, &eventType)
	if errors.Is(logicalErr, pgx.ErrNoRows) {
		logicalErr = ErrNotFound
	}
	if logicalErr != nil {
		return nil, logicalErr
	}
	if eventType != ownerLifeRequestFactType {
		var releaseLogical func()
		ctx, releaseLogical, logicalErr = a.enterLogicalRunWithWait(ctx, logicalOwner, "cognition", false)
		if errors.Is(logicalErr, errLogicalAgentBusy) {
			return map[string]any{"inbox_id": inboxID, "status": "waiting_for_agent"}, nil
		}
		if logicalErr != nil {
			return nil, logicalErr
		}
		defer releaseLogical()
	}
	claimOwner := "go-cognition:" + randomID("worker_")
	payload, status, err := a.claimCognitionInbox(ctx, inboxID, claimOwner)
	if errors.Is(err, ErrConflict) {
		return map[string]any{"inbox_id": inboxID, "status": "waiting_for_agent"}, nil
	}
	if err != nil {
		return nil, err
	}
	if status == "waiting_reply" {
		return map[string]any{"inbox_id": inboxID, "status": status}, nil
	}
	if status == "retry_scheduled" {
		wait := directReplyCapacityWait(decodeObject(payload), a.now())
		return map[string]any{"inbox_id": inboxID, "status": status, "retry_after_seconds": max(1, (wait+time.Second-1)/time.Second)}, nil
	}
	if (status == "processed" || status == "failed") && (stringValue(decodeObject(payload)["event_type"]) == ownerReflectionFeedbackFactType || stringValue(decodeObject(payload)["event_type"]) == ownerDiaryReplyFactType) {
		return a.processOwnerReflectionFeedback(ctx, inboxID, decodeObject(payload))
	}
	if status == "processed" {
		return map[string]any{"inbox_id": inboxID, "status": "processed"}, nil
	}
	if status == "failed" {
		var code string
		if err := a.DB.Pool().QueryRow(ctx, `SELECT COALESCE(error_code,'conversation_turn_failed') FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&code); err != nil {
			return nil, err
		}
		return map[string]any{"inbox_id": inboxID, "status": "failed", "error_code": firstString(safeStreamTurnErrorCode(code), "conversation_turn_failed")}, nil
	}
	ctx = context.WithValue(ctx, directTurnClaimKey{}, directTurnClaim{InboxID: inboxID, Owner: claimOwner})
	claimSettled := false
	defer func() {
		if claimSettled {
			return
		}
		if releaseErr := a.releaseCognitionClaim(ctx, inboxID, claimOwner); releaseErr != nil {
			slog.Default().Warn("Go Core cognition claim cleanup failed", "inbox_id", inboxID, "claim_owner", claimOwner, "error", releaseErr)
		}
	}()
	data := decodeObject(payload)
	if _, hasSenderTime := data["sender_timezone"]; !hasSenderTime && stringValue(data["conversation_id"]) != "" && stringValue(data["turn_id"]) != "" {
		// Older accepted turns stored sender time only on the user message.
		// Recover that immutable snapshot before HandleTurn validates the replay.
		var acceptedTime messageTime
		if err := a.DB.Pool().QueryRow(ctx, `SELECT sender_timezone,sender_utc_offset_minutes,sender_sent_at FROM public.conversation_messages WHERE source_fact_id=$1 AND kind='user'`, inboxID).Scan(&acceptedTime.zone, &acceptedTime.offset, &acceptedTime.sentAt); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if acceptedTime.zone != nil {
			acceptedTime.addToPayload(data)
		}
	}
	if stringValue(data["event_type"]) == npcMomentFactType {
		result, err := a.processNPCMoment(ctx, inboxID, data)
		if err != nil {
			return nil, err
		}
		claimSettled = true
		return result, nil
	}
	if stringValue(data["event_type"]) == npcOpportunityFactType {
		result, err := a.processNPCOpportunity(ctx, inboxID, data)
		if err != nil {
			return nil, err
		}
		claimSettled = true
		return result, nil
	}
	if stringValue(data["event_type"]) == ownerLifeRequestFactType {
		// Independent Owner jobs can spend minutes preparing an image or
		// outfit. Their ordered inbox lane and claim fence protect execution;
		// short Tool transactions retain the existing life locks and CAS checks.
		ctx = context.WithValue(ctx, ownerRequestClaimKey{}, ownerRequestClaim{InboxID: inboxID, Owner: logicalOwner, Token: claimOwner})
		result, err := a.processOwnerLifeRequest(ctx, inboxID, data)
		if err != nil {
			return nil, err
		}
		claimSettled = true
		return result, nil
	}
	if stringValue(data["event_type"]) == ownerReflectionFeedbackFactType || stringValue(data["event_type"]) == ownerDiaryReplyFactType {
		result, err := a.processOwnerReflectionFeedback(ctx, inboxID, data)
		if err != nil {
			return nil, err
		}
		claimSettled = true
		return result, nil
	}
	if eventType := stringValue(data["event_type"]); strings.HasPrefix(eventType, "life.") || eventType == intentionDueFactType {
		if depth := intValue(data["native_cognition_depth"]); nativeCognitionCycleGuarded(depth) {
			if err := a.settleNativeCognitionCycleGuard(ctx, inboxID, depth); err != nil {
				return nil, err
			}
			claimSettled = true
			return map[string]any{"inbox_id": inboxID, "status": "processed", "event_type": data["event_type"], "reason_code": "native_cognition_cycle_guarded"}, nil
		}
		if err := a.ProcessNativeCognitionFact(ctx, inboxID); err != nil {
			return nil, err
		}
		claimSettled = true
		return map[string]any{"inbox_id": inboxID, "status": "processed", "event_type": data["event_type"]}, nil
	}
	speakerActorID := stringValue(data["actor_id"])
	authorizationActorID := stringValue(data["authorization_actor_id"])
	if authorizationActorID == "" {
		// Older accepted facts did not persist the separate authorization
		// identity. Recover it from the Fluctlight owner, never from the
		// worker's service identity or the browser connection.
		if err := a.DB.Pool().QueryRow(ctx, `SELECT created_by_actor_id FROM public.fluctlights WHERE id=$1`, stringValue(data["fluctlight_id"])).Scan(&authorizationActorID); err != nil {
			return nil, err
		}
	}
	var result TurnResult
	if speakerActorID != authorizationActorID {
		result, err = a.HandleActorTurn(ctx, authorizationActorID, speakerActorID, stringValue(data["conversation_id"]), data)
	} else {
		result, err = a.HandleTurn(ctx, speakerActorID, stringValue(data["conversation_id"]), data)
	}
	if err != nil {
		return nil, err
	}
	if err := a.releaseCognitionClaim(ctx, inboxID, claimOwner); err != nil {
		return nil, err
	}
	claimSettled = true
	return map[string]any{"inbox_id": inboxID, "status": firstString(result.ReplyStatus, "processed"), "turn_id": result.TurnID, "assistant_message_id": stringValue(result.Assistant["id"]), "media_intent_id": result.MediaIntentID}, nil
}

func (a *App) settleNativeCognitionCycleGuard(ctx context.Context, inboxID string, depth int) error {
	reflectionDelay := a.reflectionDelay(ctx)
	nextReflectionAt := time.Now().UTC().Add(reflectionDelay)
	var fluctlightID string
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		var sequence int
		if err := tx.QueryRow(ctx, `SELECT fluctlight_id,sequence FROM public.cognition_inbox WHERE id=$1 FOR UPDATE`, inboxID).Scan(&fluctlightID, &sequence); err != nil {
			return err
		}
		guard := map[string]any{"status": "guarded", "reason_code": "native_cognition_cycle_guarded", "depth": depth, "max_depth": maxNativeCognitionDepth}
		if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='processed',processed_at=now(),claimed_by=NULL,claimed_at=NULL,payload=jsonb_set(payload,'{cycle_guard}',$2::jsonb,true) WHERE id=$1`, inboxID, jsonBytes(guard)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads SET last_processed_sequence=GREATEST(last_processed_sequence,$2) WHERE fluctlight_id=$1`, fluctlightID, sequence); err != nil {
			return err
		}
		return enqueueQuietPeriodReflectionIntentTx(ctx, tx, fluctlightID, inboxID, nextReflectionAt, "native_cognition_cycle_guarded")
	})
	if err == nil {
		if followupErr := a.scheduleCognitionFollowups(ctx, fluctlightID); followupErr != nil {
			return followupErr
		}
	}
	return err
}

func (a *App) claimCognitionInbox(ctx context.Context, inboxID, claimOwner string) ([]byte, string, error) {
	if claimOwner == "" {
		claimOwner = "go-cognition:" + randomID("worker_")
	}
	var payload []byte
	var fluctlightID, eventType string
	var sequence int
	var status, claimedBy string
	var claimedAt *time.Time
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT fluctlight_id,sequence,payload,status,COALESCE(claimed_by,''),claimed_at,event_type FROM public.cognition_inbox WHERE id=$1 FOR UPDATE`, inboxID).Scan(&fluctlightID, &sequence, &payload, &status, &claimedBy, &claimedAt, &eventType); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if !conversationBudgetMatches(ctx, inboxID, decodeObject(payload)) {
			return ErrConflict
		}
		if status == "processed" || status == "failed" || status == "waiting_reply" {
			return nil
		}
		if status == "pending" && directReplyCapacityWait(decodeObject(payload), a.now()) > 0 {
			status = "retry_scheduled"
			return nil
		}
		if status == "claimed" && claimedBy != "" && claimedAt != nil && time.Since(*claimedAt) < 10*time.Minute {
			return ErrConflict
		}
		if eventType == "conversation.turn" && (status == "pending" || status == "claimed") {
			stopped, err := a.stopAbandonedConversationPartialTx(ctx, tx, inboxID, fluctlightID, decodeObject(payload))
			if err != nil {
				return err
			}
			if stopped {
				status = "failed"
				return nil
			}
		}
		// Automatically reconcile stale claims or exhausted attempts for this Fluctlight
		// before evaluating earlierPending so an abandoned turn or dead background fact
		// does not block all future turns indefinitely.
		_, _ = tx.Exec(ctx, `
			UPDATE public.cognition_inbox
			SET status = CASE WHEN attempt_count >= 3 THEN 'failed' ELSE 'pending' END,
				claimed_by = NULL,
				claimed_at = NULL,
				error_code = CASE WHEN attempt_count >= 3 THEN 'cognition_attempts_exhausted' ELSE error_code END,
				processed_at = CASE WHEN attempt_count >= 3 THEN COALESCE(processed_at, now()) ELSE processed_at END
			WHERE fluctlight_id = $1 AND status = 'claimed' AND claimed_at < now() - interval '10 minutes'`, fluctlightID)
		_, _ = tx.Exec(ctx, `
			UPDATE public.cognition_inbox
			SET status = 'failed',
				error_code = COALESCE(NULLIF(error_code, ''), 'cognition_attempts_exhausted'),
				processed_at = COALESCE(processed_at, now())
			WHERE fluctlight_id = $1 AND status = 'pending' AND attempt_count >= 3`, fluctlightID)

		// Owner requests retain their relative order in an independent lane,
		// without making chat wait for their I/O. Do not reject a recoverable
		// turn merely because the head's
		// last_processed_sequence was not advanced by an older synchronous
		// stream request or by a superseded turn; that would strand a frozen
		// action after the request process dies before message settlement.
		var earlierPending bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM public.cognition_inbox
				WHERE fluctlight_id = $1 AND sequence < $2
				  AND (event_type=$3) = $4
				  AND (
					(status = 'claimed' AND claimed_at >= now() - interval '10 minutes')
					OR (status = 'pending' AND attempt_count < 3)
				  )
			)`, fluctlightID, sequence, ownerLifeRequestFactType, eventType == ownerLifeRequestFactType).Scan(&earlierPending); err != nil {
			return err
		}
		if earlierPending {
			return ErrConflict
		}
		_, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='claimed',claimed_by=$2,claimed_at=now(),attempt_count=attempt_count+1 WHERE id=$1`, inboxID, claimOwner)
		return err
	})
	return payload, status, err
}

// An abandoned turn cannot safely start a new model run after a Tool has
// already committed: a new attempt has different Tool operation identities.
// Existing reply drafts and already published replies have their own recovery
// contracts and must continue to use them.
func (a *App) stopAbandonedConversationPartialTx(ctx context.Context, tx pgx.Tx, inboxID, fluctlightID string, payload map[string]any) (bool, error) {
	// The cognition run rechecks the durable recovery receipt and exposes only
	// the reply capability.
	if directReplyRetryMediaID(payload) != "" {
		return false, nil
	}
	var leaseOwner string
	err := tx.QueryRow(ctx, `SELECT owner_token FROM public.logical_agent_leases WHERE fluctlight_id=$1 AND expires_at>now()`, fluctlightID).Scan(&leaseOwner)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err == nil {
		lease, owned := ctx.Value(logicalAgentLeaseKey{}).(logicalAgentLease)
		if !owned || lease.owner != fluctlightID || lease.token != leaseOwner {
			return false, ErrConflict
		}
	}
	committed, err := a.turnLedgerHasCommittedEffectsTx(ctx, tx, inboxID)
	if err != nil || (!committed && !turnHasCommittedEffects(payload, a.capabilityRegistry())) {
		return false, err
	}
	conversationID, turnID := stringValue(payload["conversation_id"]), stringValue(payload["turn_id"])
	var assistantExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.conversation_messages WHERE conversation_id=$1 AND (idempotency_key=$2 OR (turn_id=$3 AND kind='assistant')))`, conversationID, "assistant:"+turnID, turnID).Scan(&assistantExists); err != nil {
		return false, err
	}
	if assistantExists {
		return false, nil
	}
	var draftRef string
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN count(*)=1 THEN min(id) ELSE '' END FROM public.conversation_reply_drafts WHERE source_fact_id=$1 AND fluctlight_id=$2 AND conversation_id=$3 AND status IN ('generating','prepared','needs_action','waiting_media','ready')`, inboxID, fluctlightID, conversationID).Scan(&draftRef); err != nil {
		return false, err
	}
	if draftRef != "" {
		other, err := a.turnHasEffectsOutsideReplyDraftTx(ctx, tx, inboxID, fluctlightID, draftRef, payload)
		if err != nil || !other {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',error_code='agent_partial_committed',processed_at=now(),claimed_by=NULL,claimed_at=NULL WHERE id=$1 AND status IN ('pending','claimed')`, inboxID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE public.platform_workflow_intents SET last_error='agent_partial_committed' WHERE intent_id=$1`, "cognition_intent:"+inboxID); err != nil {
		return false, err
	}
	if draftRef == "" {
		if _, err := tx.Exec(ctx, `UPDATE public.conversation_reply_drafts SET status='failed',last_error='agent_partial_committed',updated_at=now() WHERE source_fact_id=$1 AND status IN ('prepared','needs_action','waiting_media','ready')`, inboxID); err != nil {
			return false, err
		}
	}
	return true, nil
}

// A draft makes only its own accepted reply and explicitly bound media
// recoverable. An unrelated Tool committed in the same turn is still a
// partial effect and must not be replayed by a fresh model run.
func (a *App) turnHasEffectsOutsideReplyDraftTx(ctx context.Context, tx pgx.Tx, inboxID, fluctlightID, draftRef string, payload map[string]any) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT result FROM public.tool_executions WHERE fluctlight_id=$1 AND invocation->>'source_fact_id'=$2`, fluctlightID, inboxID)
	if err != nil {
		return false, err
	}
	results := []any{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return false, err
		}
		results = append(results, decodeObject(raw))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if len(mapValue(payload["agent_result"])) > 0 {
		return true, nil
	}
	results = append(results, arrayValue(mapValue(payload["agent_partial"])["capability_results"])...)
	for _, raw := range results {
		result := mapValue(raw)
		if !partialHasCommittedMutation(map[string]any{"capability_results": []any{result}}, a.capabilityRegistry()) {
			continue
		}
		output := mapValue(result["output"])
		if stringValue(result["capability_name"]) == conversationReplyCapabilityName && result["status"] == "accepted" && stringValue(output["draft_ref"]) == draftRef {
			continue
		}
		if stringValue(result["capability_name"]) == "media.image.generate" && stringValue(output["media_intent_id"]) != "" {
			var bound bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.conversation_reply_actions WHERE draft_id=$1 AND media_intent_id=$2 AND status='bound')`, draftRef, stringValue(output["media_intent_id"])).Scan(&bound); err != nil {
				return false, err
			}
			if bound {
				continue
			}
		}
		return true, nil
	}
	return false, nil
}

// releaseCognitionClaim makes a failed claim available to the durable retry
// path. It is conditional on the lease owner so a late cleanup from an older
// request cannot clear a newer worker's claim. If an assistant message already
// exists, it is only considered settled when the canonical frozen action has
// also reached completed. An assistant row with a still-frozen action is a
// crash window and must remain retryable.
func (a *App) releaseCognitionClaim(ctx context.Context, inboxID, claimOwner string) error {
	if inboxID == "" || claimOwner == "" {
		return nil
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := a.DB.Pool().Exec(cleanupCtx, `
		UPDATE public.cognition_inbox AS i
		SET status = CASE
			WHEN EXISTS (SELECT 1 FROM public.cognition_frozen_actions f WHERE f.inbox_id=i.id AND f.status='failed') THEN 'failed'
			WHEN EXISTS (
			SELECT 1 FROM public.cognition_frozen_actions f
			WHERE f.inbox_id=i.id AND f.status='completed'
			  AND (f.action_type='no_op' OR EXISTS (
				SELECT 1 FROM public.conversation_messages AS m
				WHERE m.conversation_id = i.payload->>'conversation_id'
				  AND m.idempotency_key = 'assistant:' || (i.payload->>'turn_id')
			  ))
			) THEN 'processed'
			WHEN i.attempt_count >= 3 THEN 'failed'
			ELSE 'pending' END,
			claimed_by = NULL,
			claimed_at = NULL,
			processed_at = CASE WHEN (
				EXISTS (
					SELECT 1
					FROM public.conversation_messages AS m
					WHERE m.conversation_id = i.payload->>'conversation_id'
					  AND m.idempotency_key = 'assistant:' || (i.payload->>'turn_id')
				)
				AND EXISTS (SELECT 1 FROM public.cognition_frozen_actions f WHERE f.inbox_id=i.id AND f.status='completed')
			) OR EXISTS (SELECT 1 FROM public.cognition_frozen_actions f WHERE f.inbox_id=i.id AND f.status='completed' AND f.action_type='no_op') OR i.attempt_count >= 3 THEN COALESCE(i.processed_at, now()) ELSE NULL END,
			error_code = CASE
				WHEN EXISTS (SELECT 1 FROM public.cognition_frozen_actions f WHERE f.inbox_id=i.id AND f.status='failed') THEN (SELECT error_code FROM public.cognition_frozen_actions f WHERE f.inbox_id=i.id AND f.status='failed' ORDER BY f.frozen_at DESC LIMIT 1)
				WHEN i.attempt_count >= 3 THEN COALESCE(NULLIF(i.error_code, ''), 'cognition_attempts_exhausted')
				ELSE NULL END
		WHERE i.id = $1
		  AND i.status = 'claimed'
		  AND i.claimed_by = $2`, inboxID, claimOwner)
	return err
}

// EnqueueTurnFact records the source observation before any model call. The
// per-Fluctlight sequence and idempotency key are durable, so a client retry
// cannot create a second fact or reorder another Fluctlight's work.
func (a *App) EnqueueTurnFact(ctx context.Context, actorID, fluctlightID, conversationID, turnID, idempotency, text string, attachmentRefs any) (string, error) {
	return a.enqueueTurnFact(ctx, actorID, fluctlightID, conversationID, turnID, idempotency, text, attachmentRefs, "")
}

// EnqueueTurnFactClaimed is used by the synchronous NDJSON turn path. It
// claims the inbox row in the same transaction that creates it, so the
// background cognition Worker cannot start the same turn concurrently. If the
// HTTP process dies, the claim expires and the Worker can reclaim the fact.
func (a *App) EnqueueTurnFactClaimed(ctx context.Context, actorID, fluctlightID, conversationID, turnID, idempotency, text string, attachmentRefs any) (string, error) {
	inboxID, _, err := a.enqueueTurnFactClaimed(ctx, actorID, fluctlightID, conversationID, turnID, idempotency, text, attachmentRefs)
	return inboxID, err
}

func (a *App) enqueueTurnFactClaimed(ctx context.Context, actorID, fluctlightID, conversationID, turnID, idempotency, text string, attachmentRefs any) (string, string, error) {
	claimOwner := "go-stream:" + randomID("claim_")
	inboxID, err := a.enqueueTurnFact(ctx, actorID, fluctlightID, conversationID, turnID, idempotency, text, attachmentRefs, claimOwner)
	return inboxID, claimOwner, err
}

func (a *App) enqueueTurnFact(ctx context.Context, actorID, fluctlightID, conversationID, turnID, idempotency, text string, attachmentRefs any, claimOwner string) (string, error) {
	var inboxID string
	var supersededIDs []string
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || $1))`, fluctlightID); err != nil {
			return err
		}
		var enqueueErr error
		inboxID, supersededIDs, enqueueErr = a.enqueueTurnFactTx(ctx, tx, actorID, "", fluctlightID, conversationID, turnID, idempotency, text, attachmentRefs, messageTime{}, claimOwner)
		return enqueueErr
	})
	if err == nil {
		a.cancelSupersededCognitionFacts(ctx, supersededIDs)
		if preemptErr := a.CancelLifecycleForCognition(ctx, fluctlightID, "cognition:"+inboxID); preemptErr != nil {
			slog.Default().Warn("Go Core lifecycle preemption before cognition failed", "fluctlight_id", fluctlightID, "inbox_id", inboxID, "error", preemptErr)
		}
	}
	return inboxID, err
}

// enqueueTurnFactTx is the transaction-injected authority for a conversation
// observation. Interactive callers compose the source message and this fact in
// one short transaction; background/public wrappers still own a transaction.
func (a *App) enqueueTurnFactTx(ctx context.Context, tx pgx.Tx, actorID, authorizationActorID, fluctlightID, conversationID, turnID, idempotency, text string, attachmentRefs any, snapshot messageTime, claimOwner string) (string, []string, error) {
	inboxID := "inbox_" + stableDigest("turn:"+idempotency)
	supersededIDs := make([]string, 0)
	var existing, existingText, existingStatus, existingError, existingClaimedBy string
	var existingPayload []byte
	var existingClaimedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT id,payload,status,COALESCE(error_code,''),COALESCE(claimed_by,''),claimed_at FROM public.cognition_inbox WHERE fluctlight_id=$1 AND idempotency_key=$2 FOR UPDATE`, fluctlightID, idempotency).Scan(&existing, &existingPayload, &existingStatus, &existingError, &existingClaimedBy, &existingClaimedAt); err == nil {
		existingData := decodeObject(existingPayload)
		existingText = stringValue(existingData["text"])
		if existingText != text || stringValue(existingData["conversation_id"]) != conversationID || stringValue(existingData["actor_id"]) != actorID {
			return "", nil, ErrConflict
		}
		if existingStatus == "pending" && directReplyCapacityWait(existingData, a.now()) > 0 {
			return existing, supersededIDs, nil
		}
		if existingStatus == "failed" {
			ledger, err := a.turnLedgerHasCommittedEffectsTx(ctx, tx, existing)
			if err != nil {
				return "", nil, err
			}
			if ledger {
				existingError = "agent_partial_committed"
				if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET error_code=$2 WHERE id=$1`, existing, existingError); err != nil {
					return "", nil, err
				}
			}
		}
		if existingStatus == "failed" && (existingError == "agent_partial_committed" || turnHasCommittedEffects(existingData, a.capabilityRegistry())) {
			return existing, nil, nil
		}
		if existingStatus == "failed" && existingError == "superseded_by_newer_turn" {
			// A repeated request must not revive a candidate already displaced
			// by a newer message. Committed effects remain in their own ledger.
			return existing, nil, nil
		}
		if claimOwner == "" && existingStatus == "failed" && existingError != "superseded_by_newer_turn" {
			var assistantExists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.conversation_messages WHERE conversation_id=$1 AND turn_id=$2 AND kind='assistant')`, conversationID, turnID).Scan(&assistantExists); err != nil {
				return "", nil, err
			}
			if !assistantExists {
				var workflowStatus string
				var startedAt *time.Time
				if err := tx.QueryRow(ctx, `SELECT status,started_at FROM public.platform_workflow_intents WHERE intent_id=$1 FOR UPDATE`, "cognition_intent:"+existing).Scan(&workflowStatus, &startedAt); err != nil {
					return "", nil, err
				}
				if (workflowStatus == "started" || workflowStatus == "running" || workflowStatus == "cancel_requested") && (startedAt == nil || time.Since(*startedAt) < 2*time.Minute) {
					return "", nil, ErrConflict
				}
				if a.Redis != nil {
					if err := a.Redis.Del(ctx, providerCognitionCancelPrefix+existing).Err(); err != nil {
						return "", nil, err
					}
				}
				retryCount := intValue(existingData["retry_count"]) + 1
				budget, err := a.newConversationTurnBudget(ctx, retryCount)
				if err != nil {
					return "", nil, err
				}
				if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='pending',error_code=NULL,processed_at=NULL,claimed_by=NULL,claimed_at=NULL,attempt_count=0,payload=jsonb_set(jsonb_set(payload,'{retry_count}',to_jsonb($2::int),true),'{reply_budget}',$3::jsonb,true) WHERE id=$1`, existing, retryCount, jsonBytes(budget)); err != nil {
					return "", nil, err
				}
				if _, err := tx.Exec(ctx, `UPDATE public.platform_workflow_intents SET status='pending',workflow_id=$2,attempt_count=0,next_attempt_at=now(),started_at=NULL,completed_at=NULL,last_error=NULL WHERE intent_id=$1`, "cognition_intent:"+existing, fmt.Sprintf("cognition:%s:retry:%d", existing, retryCount)); err != nil {
					return "", nil, err
				}
			}
		}
		if claimOwner != "" && existingStatus != "processed" && existingStatus != "waiting_reply" {
			var assistantExists bool
			var frozenStatus, frozenActionType string
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.conversation_messages WHERE conversation_id=$1 AND idempotency_key=$2),COALESCE((SELECT status FROM public.cognition_frozen_actions WHERE inbox_id=$3 ORDER BY frozen_at DESC LIMIT 1),''),COALESCE((SELECT action_type FROM public.cognition_frozen_actions WHERE inbox_id=$3 ORDER BY frozen_at DESC LIMIT 1),'')`, stringValue(existingData["conversation_id"]), "assistant:"+stringValue(existingData["turn_id"]), existing).Scan(&assistantExists, &frozenStatus, &frozenActionType); err != nil {
				return "", nil, err
			}
			if (assistantExists && (frozenStatus == "" || frozenStatus == "completed")) || (!assistantExists && frozenActionType == "no_op" && frozenStatus == "completed") {
				if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='processed',claimed_by=NULL,claimed_at=NULL,processed_at=COALESCE(processed_at,now()),error_code=NULL WHERE id=$1`, existing); err != nil {
					return "", nil, err
				}
			} else if existingStatus == "claimed" && existingClaimedBy != "" && existingClaimedAt != nil && time.Since(*existingClaimedAt) < 2*time.Minute {
				if assistantExists && frozenStatus == "frozen" {
					// The assistant transaction committed before cognition completion.
					// Transfer the lease so the normal recovery path can settle the same
					// frozen invocations/results and complete the inbox idempotently.
					if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET claimed_by=$2,claimed_at=now() WHERE id=$1 AND status='claimed'`, existing, claimOwner); err != nil {
						return "", nil, err
					}
				} else {
					return "", nil, ErrConflict
				}
			} else {
				// A killed stream can leave a committed Tool result before any
				// reply. A new attempt has a different operation identity, so it
				// must not silently execute that action again. Preserve the same
				// partial-commit boundary used by failed and expired turns.
				if (existingStatus == "claimed" || existingStatus == "pending") && !assistantExists {
					stopped, err := a.stopAbandonedConversationPartialTx(ctx, tx, existing, fluctlightID, existingData)
					if err != nil {
						return "", nil, err
					}
					if stopped {
						return existing, supersededIDs, nil
					}
				}
				if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='claimed',claimed_by=$2,claimed_at=now(),attempt_count=attempt_count+1,error_code=NULL WHERE id=$1`, existing, claimOwner); err != nil {
					return "", nil, err
				}
			}
		}
		return existing, supersededIDs, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", nil, err
	}
	rows, err := tx.Query(ctx, `
		UPDATE public.cognition_inbox
		SET status='failed',error_code='superseded_by_newer_turn',processed_at=now(),claimed_by=NULL,claimed_at=NULL
		WHERE fluctlight_id=$1 AND event_type='conversation.turn'
		  AND payload->>'conversation_id'=$2 AND status IN ('pending','claimed','waiting_reply')
		RETURNING id`, fluctlightID, conversationID)
	if err != nil {
		return "", nil, err
	}
	for rows.Next() {
		var oldID string
		if err := rows.Scan(&oldID); err != nil {
			rows.Close()
			return "", nil, err
		}
		supersededIDs = append(supersededIDs, oldID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", nil, err
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_inbox_heads(fluctlight_id,next_sequence,last_processed_sequence) VALUES($1,1,0) ON CONFLICT DO NOTHING`, fluctlightID); err != nil {
		return "", nil, err
	}
	var sequence int
	if err := tx.QueryRow(ctx, `SELECT next_sequence FROM public.cognition_inbox_heads WHERE fluctlight_id=$1 FOR UPDATE`, fluctlightID).Scan(&sequence); err != nil {
		return "", nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads SET next_sequence=$2 WHERE fluctlight_id=$1`, fluctlightID, sequence+1); err != nil {
		return "", nil, err
	}
	if attachmentRefs == nil {
		attachmentRefs = []any{}
	}
	payload := map[string]any{"actor_id": actorID, "authorization_actor_id": authorizationActorID, "fluctlight_id": fluctlightID, "conversation_id": conversationID, "turn_id": turnID, "text": text, "attachment_refs": attachmentRefs, "idempotency_key": idempotency}
	// New turns opt in to a recoverable direct-model binding. Pre-existing
	// turns have no marker and retain their explicitly diagnosed legacy path.
	payload[directTurnModelSnapshotContractKey] = workflowModelSnapshotVersion
	budget, budgetErr := a.newConversationTurnBudget(ctx, 0)
	if budgetErr != nil {
		return "", nil, budgetErr
	}
	payload["reply_budget"] = budget
	if snapshot.zone != nil {
		snapshot.addToPayload(payload)
	}
	status := "pending"
	claimedBy := nullableString("")
	var claimedAt any
	if claimOwner != "" {
		status = "claimed"
		claimedBy = claimOwner
		claimedAt = time.Now().UTC()
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_inbox(id,fluctlight_id,sequence,event_type,payload,causation_id,correlation_id,idempotency_key,occurred_at,status,claimed_by,claimed_at) VALUES($1,$2,$3,'conversation.turn',$4,$5,$6,$7,now(),$8,$9,$10)`, inboxID, fluctlightID, sequence, jsonBytes(payload), turnID, "turn:"+turnID, idempotency, status, claimedBy, claimedAt); err != nil {
		return "", nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.diagnostic_turns(id,fluctlight_id,conversation_id,source_event_id,correlation_id,status) VALUES($1,$2,$3,$1,$4,$5) ON CONFLICT DO NOTHING`, inboxID, fluctlightID, conversationID, "turn:"+turnID, status); err != nil {
		return "", nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.platform_workflow_intents(intent_id,workflow_id,task_queue,intent_type,payload) VALUES($1,$2,'interaction','cognition.processing',$3) ON CONFLICT DO NOTHING`, "cognition_intent:"+inboxID, "cognition:"+inboxID, jsonBytes(map[string]any{"inbox_id": inboxID, "fluctlight_id": fluctlightID, "conversation_id": conversationID, "turn_id": turnID, "idempotency_key": idempotency})); err != nil {
		return "", nil, err
	}
	if err := supersedeLifecycleForCognitionTx(ctx, tx, fluctlightID); err != nil {
		return "", nil, err
	}
	if err := appendOutboxTx(ctx, tx, "cognition.fact.created", "fluctlight", fluctlightID, fluctlightID, turnID, "turn:"+turnID, "cognition:"+idempotency, payload); err != nil {
		return "", nil, err
	}
	return inboxID, supersededIDs, nil
}

func (a *App) cancelSupersededCognitionFacts(ctx context.Context, inboxIDs []string) {
	for _, inboxID := range inboxIDs {
		a.cancelCognitionFact(ctx, inboxID)
	}
}

func (a *App) cancelCognitionFact(ctx context.Context, inboxID string) {
	if a == nil || a.Redis == nil || strings.TrimSpace(inboxID) == "" {
		return
	}
	_ = a.Redis.Set(ctx, providerCognitionCancelPrefix+inboxID, "1", 10*time.Minute).Err()
}

func (a *App) cognitionFactSuperseded(ctx context.Context, inboxID string) bool {
	if a == nil || a.DB == nil || strings.TrimSpace(inboxID) == "" {
		return false
	}
	var status, errorCode string
	if err := a.DB.Pool().QueryRow(ctx, `SELECT status,COALESCE(error_code,'') FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&status, &errorCode); err != nil {
		return false
	}
	return status == "failed" && errorCode == "superseded_by_newer_turn"
}

func (a *App) LoadFrozenTurn(ctx context.Context, inboxID string) (frozenTurn, bool, error) {
	var result frozenTurn
	var payload []byte
	err := a.DB.Pool().QueryRow(ctx, `SELECT id,inbox_id,action_type,payload,state_revision,status,COALESCE(error_code,'') FROM public.cognition_frozen_actions WHERE inbox_id=$1 ORDER BY frozen_at DESC LIMIT 1`, inboxID).Scan(&result.ID, &result.InboxID, &result.ActionType, &payload, &result.StateRev, &result.Status, &result.ErrorCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return frozenTurn{}, false, nil
	}
	if err != nil {
		return frozenTurn{}, false, err
	}
	result.Payload = decodeObject(payload)
	if result.Status == "frozen" {
		if err := validateExecutableCapabilityPayload(result.Payload); err != nil {
			return frozenTurn{}, false, err
		}
		// A payload that declares an unknown stage is corrupt; one that declares
		// none predates the stage machine and stays readable (F03).
		if err := validateFrozenTurnStage(result.Payload); err != nil {
			return frozenTurn{}, false, err
		}
	}
	return result, true, nil
}

func validateExecutableCapabilityPayload(payload map[string]any) error {
	if stringValue(payload["capability_runtime_version"]) != CapabilityRuntimePayloadVersion {
		return errors.New("capability_runtime_version_invalid")
	}
	if _, exists := payload["tool_calls"]; exists {
		return errors.New("capability_runtime_dual_authority")
	}
	if _, exists := payload["tool_results"]; exists {
		return errors.New("capability_runtime_dual_authority")
	}
	if decision := mapValue(payload["decision"]); len(decision) > 0 {
		if _, exists := decision["tool_calls"]; exists {
			return errors.New("capability_runtime_dual_authority")
		}
	}
	for _, key := range []string{"capability_invocations", "capability_results"} {
		if _, exists := payload[key]; !exists {
			return errors.New("capability_runtime_envelope_invalid")
		}
		if _, ok := payload[key].([]any); !ok {
			// Values decoded through typed tests may already be Go slices; round-trip
			// through the canonical decoder to distinguish arrays from objects/null.
			if key == "capability_invocations" {
				if _, err := capabilityInvocationsFromValue(payload[key]); err != nil {
					return errors.New("capability_runtime_envelope_invalid")
				}
			} else if _, err := capabilityResultsFromValue(payload[key]); err != nil {
				return errors.New("capability_runtime_envelope_invalid")
			}
		}
	}
	return nil
}

// frozenDecisionSidecars are the provider codec fields that belong to the frozen
// payload envelope, never to the decision nested inside it. A decision that
// still carried them would give the payload two capability authorities and
// LoadFrozenTurn would reject it as `capability_runtime_dual_authority`.
var frozenDecisionSidecars = []string{"capability_invocations", "tool_calls", "tool_results"}

// stripFrozenDecisionSidecars returns a copy of the decision without the
// provider codec sidecars. PersistTurnDecision and ReplaceFrozenTurnDecision
// must both apply it: the withdrawal path builds its payload from a freshly
// normalized candidate, so skipping the strip makes every takeover unloadable.
func stripFrozenDecisionSidecars(decision map[string]any) map[string]any {
	result := cloneMap(decision)
	if result == nil {
		result = map[string]any{}
	}
	for _, key := range frozenDecisionSidecars {
		delete(result, key)
	}
	return result
}

func (a *App) PersistTurnDecision(ctx context.Context, inboxID, fluctlightID, conversationID, turnID, action string, decision map[string]any, authority turnDecisionAuthority) (frozenTurn, error) {
	if action != "reply" && action != "no_op" {
		return frozenTurn{}, errors.New("decision_effect_invalid")
	}
	assessmentID := "assessment_" + stableDigest(inboxID)
	decisionID := "decision_" + stableDigest(inboxID)
	frozenID := "frozen_" + stableDigest(inboxID)
	decisionProjection := stripFrozenDecisionSidecars(decision)
	if raw, exists := decisionProjection["personality_transition"]; exists {
		plan, err := personalityDecisionPlanFromValue(raw)
		if err != nil || plan == nil || plan.FluctlightID != fluctlightID {
			return frozenTurn{}, errors.New("personality_decision_plan_invalid")
		}
	}
	payload := map[string]any{
		"capability_runtime_version": CapabilityRuntimePayloadVersion, "turn_id": turnID, "conversation_id": conversationID,
		"decision": decisionProjection, "capability_invocations": []CapabilityInvocation{}, "capability_results": []CapabilityResult{},
		persistentSwitchPayloadKey: persistentSwitchPayloadForTurn(authority),
		// A freshly persisted candidate has been frozen but not arbitrated. Only
		// the arbitration point may advance it to winner_ready (F03).
		turnStagePayloadKey: turnStageAFrozen,
	}
	if authority.Scope.ActiveProfileID != "" {
		payload[turnPersonaScopePayloadKey] = turnPersonaScopePayload(authority.Scope)
	}
	// E2 defence in depth: a persistent switch may only be persisted together
	// with the authorization that produced it. E1 makes this unreachable in
	// normal operation.
	if err := validatePersistentSwitchPersistence(payload, decisionProjection); err != nil {
		return frozenTurn{}, err
	}
	if err := validateFrozenDecisionInfluences(decisionProjection); err != nil {
		return frozenTurn{}, err
	}
	if version := stringValue(decisionProjection["context_reference_version"]); version != "" {
		payload["context_reference_version"] = version
		payload["context_reference_index"] = decisionProjection["context_reference_index"]
		payload["influences"] = decisionProjection["influences"]
		payload["goal_refs"] = decisionProjection["goal_refs"]
		payload["intention_refs"] = decisionProjection["intention_refs"]
	}
	invocations, invocationErr := capabilityInvocationsFromValue(decision["capability_invocations"])
	if invocationErr != nil {
		return frozenTurn{}, invocationErr
	}
	projection, projectionOK := contextProjectionFromValue(decision["context_projection"])
	if projectionOK {
		for index := range invocations {
			invocations[index] = normalizeCapabilityInvocationMetadata(invocations[index], fluctlightID, conversationID, inboxID, inboxID, index)
			invocations[index].ActionID = frozenID
			if definition, found := a.capabilityRegistry().Definition(invocations[index].CapabilityName); found {
				invocations[index].ContextSnapshot = capabilitySnapshotForProjection(projection, definition.RequiredContext, frozenID)
			}
		}
		payload["capability_context_snapshot"] = ContextSnapshotFromProjection(projection)
	}
	for index := range invocations {
		invocations[index] = normalizeCapabilityInvocationMetadata(invocations[index], fluctlightID, conversationID, inboxID, inboxID, index)
		invocations[index].ActionID = frozenID
	}
	payload["capability_invocations"] = invocations
	result := frozenTurn{ID: frozenID, InboxID: inboxID, ActionType: action, Payload: payload, Status: "frozen"}
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		var stateRevision int
		if err := tx.QueryRow(ctx, `SELECT revision FROM public.fluctlight_inner_states WHERE fluctlight_id=$1`, fluctlightID).Scan(&stateRevision); err != nil {
			return err
		}
		if projectionOK && stateRevision != projection.CurrentStateRevision {
			return ErrConflict
		}
		result.StateRev = stateRevision
		if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_assessments(id,inbox_id,fluctlight_id,payload,schema_version,model,model_version,prompt_version,correlation_id) VALUES($1,$2,$3,$4,'structured-turn.v1','configured','configured','go-core-turn.v1',$5) ON CONFLICT DO NOTHING`, assessmentID, inboxID, fluctlightID, jsonBytes(decisionProjection), "turn:"+turnID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.cognition_decision_proposals(id,assessment_id,fluctlight_id,action_type,payload,confidence,evidence_refs) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, decisionID, assessmentID, fluctlightID, action, jsonBytes(decisionProjection), jsonString(decision["confidence"]), jsonBytes(arrayValue(decision["evidence_refs"]))); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO public.cognition_frozen_actions(id,decision_id,inbox_id,fluctlight_id,action_type,payload,state_revision,provider_request_id,status) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'frozen') ON CONFLICT DO NOTHING`, frozenID, decisionID, inboxID, fluctlightID, action, jsonBytes(payload), result.StateRev, "provider_turn_"+stableDigest(inboxID))
		return err
	})
	return result, err
}

// AdvanceTurnStage performs one guarded stage transition on a frozen turn. The
// COALESCE makes a payload persisted before the stage machine existed read as
// a_frozen; anything else must match exactly, so two workers cannot both advance
// the same turn and a losing worker observes ErrConflict instead of a silent
// no-op (F03).
func (a *App) AdvanceTurnStage(ctx context.Context, frozenID, from, to string, patch map[string]any) error {
	if strings.TrimSpace(frozenID) == "" {
		return errors.New("frozen_action_id_required")
	}
	if !validTurnStage(from) || !validTurnStage(to) {
		return errors.New("turn_stage_invalid")
	}
	expression := "jsonb_set(payload, '{" + turnStagePayloadKey + "}', to_jsonb($3::text), true)"
	arguments := []any{frozenID, from, to}
	position := 4
	for _, key := range sortedFrozenPayloadKeys(patch) {
		expression = "jsonb_set(" + expression + ", '{" + key + "}', $" + strconv.Itoa(position) + "::jsonb, true)"
		arguments = append(arguments, jsonBytes(patch[key]))
		position++
	}
	query := "UPDATE public.cognition_frozen_actions SET payload=" + expression +
		" WHERE id=$1 AND status='frozen' AND COALESCE(payload->>'" + turnStagePayloadKey + "',$2::text) = $2::text"
	commandTag, err := a.DB.Pool().Exec(ctx, query, arguments...)
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func sortedFrozenPayloadKeys(patch map[string]any) []string {
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// frozenReplyOwner reads the frozen reply owner of a persisted payload. It is
// used by settlement so a takeover reply writes into its own profile scope
// instead of the persistent dominant profile's (design.md 10).
func frozenReplyOwner(payload map[string]any) string {
	scope, ok := turnPersonaScopeFromPayload(payload)
	if !ok {
		return ""
	}
	return scope.ReplyOwner()
}

// frozenTurnOverwrite describes a complete candidate replacement. Every field is
// mandatory on purpose: replacing the winning candidate without replacing the
// material derived from it is exactly the defect M4 describes.
type frozenTurnOverwrite struct {
	ExpectedStage string
	NextStage     string
	Decision      map[string]any
	Invocations   []CapabilityInvocation
	Results       []CapabilityResult
	Winner        map[string]any
	Expected      map[string]any
	Scope         turnPersonaScope
	Takeover      map[string]any
}

// ReplaceFrozenTurnDecision replaces the frozen candidate with the takeover
// reply. It is the only overwrite path and it enforces four things at once:
// the stage guard, the E5 authorization reset, the M4 derived-context rebuild
// and the per-invocation ContextSnapshot recomputation.
func (a *App) ReplaceFrozenTurnDecision(ctx context.Context, frozenID string, overwrite frozenTurnOverwrite) error {
	if strings.TrimSpace(frozenID) == "" {
		return errors.New("frozen_action_id_required")
	}
	if !validTurnStage(overwrite.ExpectedStage) || !validTurnStage(overwrite.NextStage) {
		return errors.New("turn_stage_invalid")
	}
	decision := overwrite.Decision
	if decision == nil {
		return errors.New("frozen_decision_required")
	}
	projection, ok := contextProjectionFromValue(decision["context_projection"])
	if !ok {
		return errors.New("frozen_context_projection_missing")
	}
	// E5: an overwrite never inherits the authorization of the candidate it
	// replaces. The reset also drops any surviving switch field.
	mirror := map[string]any{"decision": decision}
	resetPersistentSwitchAuthorization(mirror, persistentSwitchGrantScenarioTakeover, persistentSwitchRejectedReason)
	decision = mapValue(mirror["decision"])
	if err := validatePersistentSwitchPersistence(map[string]any{persistentSwitchPayloadKey: map[string]any{"authorized": false}}, decision); err != nil {
		return err
	}
	if err := validateFrozenDecisionInfluences(decision); err != nil {
		return err
	}
	invocations := append([]CapabilityInvocation(nil), overwrite.Invocations...)
	for index := range invocations {
		invocations[index] = normalizeCapabilityInvocationMetadata(invocations[index], projection.FluctlightID, projection.ConversationID, projection.SourceFactID, projection.SourceFactID, index)
		invocations[index].ActionID = frozenID
		if definition, found := a.capabilityRegistry().Definition(invocations[index].CapabilityName); found {
			invocations[index].ContextSnapshot = capabilitySnapshotForProjection(projection, definition.RequiredContext, frozenID)
		}
	}
	return withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		// SELECT ... FOR UPDATE is the real mutual exclusion: RowsAffected alone
		// is not a CAS when the status is not changed by the update (M3).
		var raw []byte
		var stage string
		if err := tx.QueryRow(ctx, `SELECT payload, COALESCE(payload->>$2,$3) FROM public.cognition_frozen_actions WHERE id=$1 AND status='frozen' FOR UPDATE`, frozenID, turnStagePayloadKey, turnStageAFrozen).Scan(&raw, &stage); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrConflict
			}
			return err
		}
		if stage != overwrite.ExpectedStage {
			return ErrConflict
		}
		payload := decodeObject(raw)
		payload["decision"] = stripFrozenDecisionSidecars(decision)
		payload["capability_invocations"] = append([]CapabilityInvocation{}, invocations...)
		payload["capability_results"] = append([]CapabilityResult{}, overwrite.Results...)
		payload[turnStagePayloadKey] = overwrite.NextStage
		payload[persistentSwitchPayloadKey] = mirror[persistentSwitchPayloadKey]
		if overwrite.Winner != nil {
			payload[turnWinnerPayloadKey] = overwrite.Winner
		}
		if overwrite.Expected != nil {
			payload[turnExpectedPayloadKey] = overwrite.Expected
		}
		if overwrite.Takeover != nil {
			payload[turnTakeoverPayloadKey] = overwrite.Takeover
		}
		if owner := strings.TrimSpace(overwrite.Scope.ReplyOwnerProfileID); owner != "" {
			payload[turnPersonaScopePayloadKey] = turnPersonaScopePayload(overwrite.Scope)
		}
		// M4: nothing derived from the replaced candidate may survive.
		payload["capability_context_snapshot"] = ContextSnapshotFromProjection(projection)
		for _, key := range []string{"context_reference_version", "context_reference_index", "influences", "goal_refs", "intention_refs"} {
			if value, exists := decision[key]; exists {
				payload[key] = value
			} else {
				delete(payload, key)
			}
		}
		commandTag, err := tx.Exec(ctx, `UPDATE public.cognition_frozen_actions SET payload=$2::jsonb WHERE id=$1 AND status='frozen'`, frozenID, jsonBytes(payload))
		if err != nil {
			return err
		}
		if commandTag.RowsAffected() != 1 {
			return ErrConflict
		}
		return nil
	})
}

// PersistCapabilityResults records the result of a frozen capability call before
// realization. A replay can therefore reuse the same external effect instead
// of submitting a second job when the process crashed after the plugin call.
func (a *App) PersistCapabilityResults(ctx context.Context, frozenID string, results []CapabilityResult) error {
	if frozenID == "" {
		return errors.New("frozen_action_id_required")
	}
	commandTag, err := a.DB.Pool().Exec(ctx, `UPDATE public.cognition_frozen_actions SET payload=jsonb_set(payload,'{capability_results}',$2::jsonb,true) WHERE id=$1 AND status='frozen'`, frozenID, jsonBytes(results))
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func (a *App) persistFrozenCapabilityInvocations(ctx context.Context, frozenID string, invocations []CapabilityInvocation) error {
	if frozenID == "" {
		return errors.New("frozen_action_id_required")
	}
	commandTag, err := a.DB.Pool().Exec(ctx, `UPDATE public.cognition_frozen_actions SET payload=jsonb_set(payload,'{capability_invocations}',$2::jsonb,true) WHERE id=$1 AND status='frozen'`, frozenID, jsonBytes(invocations))
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func (a *App) persistFrozenCapabilityInvocationsTx(ctx context.Context, tx pgx.Tx, frozenID string, invocations []CapabilityInvocation) error {
	if frozenID == "" {
		return errors.New("frozen_action_id_required")
	}
	commandTag, err := tx.Exec(ctx, `UPDATE public.cognition_frozen_actions SET payload=jsonb_set(payload,'{capability_invocations}',$2::jsonb,true) WHERE id=$1 AND status='frozen'`, frozenID, jsonBytes(invocations))
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func capabilitySnapshotForProjection(projection ContextProjection, slots []ContextSlot, actionID string) map[string]any {
	all := ContextSnapshotFromProjection(projection)
	result := map[string]any{"identity": map[string]any{
		"fluctlight_id": projection.FluctlightID, "conversation_id": projection.ConversationID,
		"source_fact_id": projection.SourceFactID, "action_id": actionID,
	}}
	if referenceIndex, ok := all["context_reference_index"]; ok && referenceIndex != nil {
		result["context_reference_index"] = referenceIndex
	}
	for _, slot := range slots {
		if value, ok := all[string(slot)]; ok && value != nil {
			result[string(slot)] = value
		}
	}
	return result
}

func (a *App) CompleteTurnCognition(ctx context.Context, inboxID, frozenID string, realization map[string]any) error {
	reflectionDelay := a.reflectionDelay(ctx)
	nextReflectionAt := time.Now().UTC().Add(reflectionDelay)
	var fluctlightID string
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		var err error
		fluctlightID, err = a.completeTurnCognitionTx(ctx, tx, inboxID, frozenID, realization, nextReflectionAt)
		return err
	})
	if err == nil {
		if followupErr := a.scheduleCognitionFollowups(ctx, fluctlightID); followupErr != nil {
			return followupErr
		}
	}
	return err
}

func frozenResultingStateCausalityTx(ctx context.Context, tx pgx.Tx, fluctlightID, inboxID string, decision map[string]any) (map[string]any, error) {
	var revision int
	var rawState []byte
	if err := tx.QueryRow(ctx, `SELECT resulting_revision,resulting_state FROM public.fluctlight_state_revisions WHERE fluctlight_id=$1 AND source_event_id=$2 ORDER BY resulting_revision DESC LIMIT 1`, fluctlightID, inboxID).Scan(&revision, &rawState); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	result := map[string]any{"resulting_state_revision": revision}
	if strings.TrimSpace(stringValue(decision["context_reference_version"])) == "" {
		return nil, errors.New("frozen_context_reference_version_invalid")
	}
	index, err := contextReferenceIndexFromValue(decision["context_reference_index"])
	if err != nil {
		return nil, err
	}
	fullState := decodeObject(rawState)
	stateSnapshot := map[string]any{}
	for _, key := range []string{"pad", "mood", "momentum", "regulation", "drives", "conflicts", "revision", "last_updated_at", "affect_profile_revision", "affect_policy_version"} {
		if value, exists := fullState[key]; exists {
			stateSnapshot[key] = value
		}
	}
	encoded := jsonBytes(stateSnapshot)
	if len(encoded) == 0 {
		return nil, errors.New("resulting_state_reference_snapshot_invalid")
	}
	scope := index.expectedScope()
	ref := contextReferenceToken(ContextReferenceState, fluctlightID, revision, scope, encoded)
	entry := ContextReference{Ref: ref, Kind: ContextReferenceState, EntityID: fluctlightID, Revision: revision, Scope: scope, Snapshot: encoded}
	references := make(map[string]ContextReference, 1)
	references[ref] = entry
	result["resulting_state_ref"] = ref
	result["resulting_state_references"] = references
	return result, nil
}

// completeTurnCognitionTx is the one transaction-owned settlement used by the
// normal and recovery paths. Callers may compose assistant/native effects and
// claims in the same transaction; this helper never commits or triggers Redis.
func (a *App) completeTurnCognitionTx(ctx context.Context, tx pgx.Tx, inboxID, frozenID string, realization map[string]any, nextReflectionAt time.Time) (string, error) {
	var fluctlightID, actionType string
	var frozenPayload []byte
	if err := tx.QueryRow(ctx, `SELECT fluctlight_id,action_type,payload FROM public.cognition_frozen_actions WHERE id=$1 FOR UPDATE`, frozenID).Scan(&fluctlightID, &actionType, &frozenPayload); err != nil {
		return "", err
	}
	var inboxStatus, inboxError string
	if err := tx.QueryRow(ctx, `SELECT status,COALESCE(error_code,'') FROM public.cognition_inbox WHERE id=$1 FOR UPDATE`, inboxID).Scan(&inboxStatus, &inboxError); err != nil {
		return "", err
	}
	if inboxStatus == "failed" && inboxError == "superseded_by_newer_turn" {
		return "", errCognitionTurnSuperseded
	}
	if inboxStatus != "pending" && inboxStatus != "claimed" {
		return "", ErrConflict
	}
	frozenObject := decodeObject(frozenPayload)
	decision := mapValue(frozenObject["decision"])
	causality, err := frozenDecisionCausality(decision)
	if err != nil {
		return "", err
	}
	resultingState, err := frozenResultingStateCausalityTx(ctx, tx, fluctlightID, inboxID, decision)
	if err != nil {
		return "", err
	}
	if resultingReferences := resultingState["resulting_state_references"]; resultingReferences != nil {
		references, referenceErr := actionOutcomeContextReferences(causality["context_references"])
		if referenceErr != nil {
			return "", referenceErr
		}
		additional, referenceErr := actionOutcomeContextReferences(resultingReferences)
		if referenceErr != nil {
			return "", referenceErr
		}
		for ref, entry := range additional {
			references[ref] = entry
		}
		causality["context_references"] = references
		delete(resultingState, "resulting_state_references")
	}
	for key, value := range resultingState {
		causality[key] = value
	}
	settledRealization := cloneMap(realization)
	for key, value := range causality {
		settledRealization[key] = value
	}
	resultingStateSnapshot := map[string]any{}
	if revision, ok := resultingState["resulting_state_revision"]; ok {
		resultingStateSnapshot["revision"] = revision
	}
	if ref := stringValue(resultingState["resulting_state_ref"]); ref != "" {
		resultingStateSnapshot["ref"] = ref
	}
	command, err := tx.Exec(ctx, `UPDATE public.cognition_frozen_actions SET status='completed',payload=jsonb_set(payload,'{resulting_state}',$3::jsonb,true),realization_payload=$2,completed_at=now() WHERE id=$1 AND status='frozen'`, frozenID, jsonBytes(settledRealization), jsonBytes(resultingStateSnapshot))
	if err != nil {
		return "", err
	}
	if command.RowsAffected() != 1 {
		return "", ErrConflict
	}
	command, err = tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='processed',processed_at=now(),claimed_by=NULL,claimed_at=NULL,error_code=NULL WHERE id=$1 AND status IN ('pending','claimed')`, inboxID)
	if err != nil {
		return "", err
	}
	if command.RowsAffected() != 1 {
		return "", ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE public.cognition_inbox_heads h SET last_processed_sequence=GREATEST(h.last_processed_sequence,i.sequence) FROM public.cognition_inbox i WHERE h.fluctlight_id=i.fluctlight_id AND i.id=$1`, inboxID); err != nil {
		return "", err
	}
	var sourceActorID string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(payload->>'actor_id','') FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&sourceActorID); err != nil {
		return "", err
	}
	if sourceActorID != "" {
		var appraisalPayload []byte
		meaningful := false
		if appraisalErr := tx.QueryRow(ctx, `SELECT payload FROM public.cognition_appraisals WHERE source_fact_id=$1`, inboxID).Scan(&appraisalPayload); appraisalErr == nil {
			meaningful = numberOrZero(mapValue(decodeObject(appraisalPayload))["relationship_significance"]) > 0
		}
		if err := a.recordRelationshipInteractionTx(ctx, tx, fluctlightID, sourceActorID, meaningful, frozenReplyOwner(frozenObject)); err != nil {
			return "", err
		}
	}
	if err := enqueueQuietPeriodReflectionIntentTx(ctx, tx, fluctlightID, inboxID, nextReflectionAt, "conversation_quiet_period"); err != nil {
		return "", err
	}
	capabilityResults, err := capabilityResultsFromValue(settledRealization["capability_results"])
	if err != nil {
		return "", err
	}
	outcomes, err := buildActionOutcomes(frozenID, fluctlightID, inboxID, actionType, capabilityResults, settledRealization, a.capabilityRegistry(), a.now().UTC())
	if err != nil {
		return "", err
	}
	if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
		return "", err
	}
	resultFact := map[string]any{"action_id": frozenID, "source_fact_id": inboxID, "result": settledRealization, "outcomes": outcomes}
	for key, value := range causality {
		resultFact[key] = value
	}
	if _, err := appendProcessedCognitionFactTx(ctx, tx, fluctlightID, "autonomy.result", resultFact, "action-result:"+frozenID); err != nil {
		return "", err
	}
	if actionType == "reply" {
		if messageID := strings.TrimSpace(stringValue(settledRealization["message_id"])); messageID != "" {
			var conversationID string
			if err := tx.QueryRow(ctx, `SELECT conversation_id FROM public.conversation_messages WHERE id=$1`, messageID).Scan(&conversationID); err != nil {
				return "", err
			}
			if err := a.enqueueConversationSegmentTx(ctx, tx, fluctlightID, conversationID, false); err != nil {
				return "", err
			}
		}
	}
	return fluctlightID, nil
}

func enqueueQuietPeriodReflectionIntentTx(ctx context.Context, tx pgx.Tx, fluctlightID, sourceFactID string, nextReflectionAt time.Time, reasonCode string) error {
	// One pending epoch per instance, but a distinct identity per actual chat.
	// Reusing a completed intent would also reuse its Provider cancellation key
	// and allow an old Activity to mistake a newer epoch for its own.
	var lastID string
	var lastAt time.Time
	err := tx.QueryRow(ctx, `SELECT m.id,m.created_at FROM public.conversation_messages m
		JOIN public.conversation_participants p ON p.conversation_id=m.conversation_id
		WHERE p.actor_id=$1 AND p.status='active' AND m.kind IN ('user','assistant')
		ORDER BY m.created_at DESC,m.id DESC LIMIT 1`, fluctlightID).Scan(&lastID, &lastAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		sourceFactID = lastID
		nextReflectionAt = lastAt.UTC().Add(reflectionQuietPeriod)
	}
	trigger := "user_quiet_period"
	if due, byTurns, err := reflectionTurnCountDueTx(ctx, tx, fluctlightID, nextReflectionAt); err != nil {
		return err
	} else if byTurns {
		nextReflectionAt, trigger, reasonCode = due, "conversation_turn_count", "conversation_turn_count"
	}
	epochID := stableDigest(fluctlightID + "\x1f" + sourceFactID)
	intentID := "reflection_intent:" + epochID
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.platform_workflow_intents WHERE intent_id=$1)`, intentID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE public.platform_workflow_intents SET status='superseded',completed_at=now(),last_error='superseded_by_newer_user_activity'
		WHERE intent_type='reflection.run' AND payload->>'fluctlight_id'=$1 AND status IN ('pending','retry')`, fluctlightID); err != nil {
		return err
	}
	payload := map[string]any{"fluctlight_id": fluctlightID, "source_fact_id": sourceFactID, "reason_code": reasonCode, "trigger": trigger}
	_, err = tx.Exec(ctx, `INSERT INTO public.platform_workflow_intents(intent_id,workflow_id,task_queue,intent_type,payload,next_attempt_at)
		VALUES($1,$2,'lifecycle','reflection.run',$3,$4) ON CONFLICT(intent_id) DO NOTHING`, intentID, "reflection:"+epochID, jsonBytes(payload), nextReflectionAt.UTC())
	return err
}

// reflectionTurnThreshold is how many unreflected conversation turns make
// Reflection due without waiting for a quiet period. Continuous chat would
// otherwise keep pushing the quiet boundary forward and never learn anything.
const reflectionTurnThreshold = 12

// reflectionTurnCountDueTx returns "now" when enough conversation turns have
// accumulated past the reflection watermark and no Reflection is already
// running (that run will advance the watermark; the next window waits for it).
func reflectionTurnCountDueTx(ctx context.Context, tx pgx.Tx, fluctlightID string, quietDue time.Time) (time.Time, bool, error) {
	var turns int
	var running bool
	if err := tx.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM public.cognition_inbox i
		    WHERE i.fluctlight_id=$1 AND i.event_type='conversation.turn'
		      AND i.sequence>COALESCE((SELECT w.watermark FROM public.cognition_reflection_windows w WHERE w.fluctlight_id=$1),0)),
		  EXISTS(SELECT 1 FROM public.platform_workflow_intents r
		    WHERE r.intent_type='reflection.run' AND r.payload->>'fluctlight_id'=$1
		      AND r.status IN ('started','running','cancel_requested'))`, fluctlightID).Scan(&turns, &running); err != nil {
		return quietDue, false, err
	}
	if running || turns < reflectionTurnThreshold {
		return quietDue, false, nil
	}
	now := time.Now().UTC()
	if quietDue.Before(now) {
		return quietDue, false, nil
	}
	return now, true, nil
}

func (a *App) FailTurnCognition(ctx context.Context, inboxID, frozenID, code string) error {
	return withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		var fluctlightID, actionType string
		var rawPayload []byte
		if err := tx.QueryRow(ctx, `SELECT fluctlight_id,action_type,payload FROM public.cognition_frozen_actions WHERE id=$1 FOR UPDATE`, frozenID).Scan(&fluctlightID, &actionType, &rawPayload); err != nil {
			return err
		}
		payload := decodeObject(rawPayload)
		causality, err := frozenDecisionCausality(mapValue(payload["decision"]))
		if err != nil {
			return err
		}
		settlement := map[string]any{"status": "failed", "action_status": "failed", "error_code": code}
		for key, value := range causality {
			settlement[key] = value
		}
		capabilityResults, resultsErr := capabilityResultsFromValue(payload["capability_results"])
		if resultsErr != nil {
			capabilityResults = nil
			settlement["reason_code"] = "capability_results_invalid"
		}
		outcomes, outcomeErr := buildActionOutcomes(frozenID, fluctlightID, inboxID, actionType, capabilityResults, settlement, a.capabilityRegistry(), a.now().UTC())
		if outcomeErr != nil {
			outcomes, outcomeErr = buildActionOutcomes(frozenID, fluctlightID, inboxID, actionType, nil, settlement, a.capabilityRegistry(), a.now().UTC())
		}
		if outcomeErr != nil {
			return outcomeErr
		}
		if err := persistActionOutcomesTx(ctx, tx, outcomes); err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `UPDATE public.cognition_frozen_actions SET status='failed',error_code=$2 WHERE id=$1 AND status='frozen'`, frozenID, code)
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE public.cognition_inbox SET status='failed',error_code=$2,processed_at=now() WHERE id=$1 AND status <> 'processed'`, inboxID, code); err != nil {
			return err
		}
		factPayload := map[string]any{"action_id": frozenID, "source_fact_id": inboxID, "result": settlement, "outcomes": outcomes}
		for key, value := range causality {
			factPayload[key] = value
		}
		factID, err := appendProcessedCognitionFactTx(ctx, tx, fluctlightID, "autonomy.result", factPayload, "action-result:"+frozenID)
		if err != nil {
			return err
		}
		if err := insertReflectionIntentTx(ctx, tx,
			"reflection_intent:result:"+frozenID,
			"reflection:result:"+frozenID,
			map[string]any{"fluctlight_id": fluctlightID, "source_fact_id": factID, "action_id": frozenID},
		); err != nil {
			return err
		}
		return appendOutboxTx(ctx, tx, "autonomy.result.recorded", "fluctlight", fluctlightID, fluctlightID, frozenID, "action-result:"+frozenID, "action-result:"+frozenID, factPayload)
	})
}

func (a *App) CognitionFactAge(ctx context.Context, inboxID string) (time.Time, error) {
	var t time.Time
	err := a.DB.Pool().QueryRow(ctx, `SELECT occurred_at FROM public.cognition_inbox WHERE id=$1`, inboxID).Scan(&t)
	return t, err
}

// A failed final decision cannot make a committed mutation eligible for a
// fresh operation identity. Pure query failures may still retry normally.
func partialHasCommittedMutation(value any, registry *CapabilityRegistry) bool {
	for _, raw := range arrayValue(mapValue(value)["capability_results"]) {
		result := mapValue(raw)
		status := stringValue(result["status"])
		if status != "completed" && status != "accepted" {
			continue
		}
		definition, known := registry.Definition(stringValue(result["capability_name"]))
		if !known || definition.SideEffectClass != "read_only" {
			return true
		}
	}
	return false
}
