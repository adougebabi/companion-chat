package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/migrations"
)

var ErrNotFound = errors.New("resource not found")
var ErrUnauthorized = errors.New("resource is not authorized")
var ErrConflict = errors.New("resource revision conflict")

// DBTX is the unified database query and execution interface implemented by both *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// FluctlightRepository provides domain access to Fluctlight entities.
type FluctlightRepository interface {
	ListFluctlights(context.Context, string) ([]Fluctlight, error)
	GetFluctlight(context.Context, string, string) (Fluctlight, error)
}

// AuthRepository provides session and authentication resolution.
type AuthRepository interface {
	ResolveSession(context.Context, string) (string, error)
}

// ConversationRepository provides conversation history access.
type ConversationRepository interface {
	DirectConversationID(context.Context, string, string) (string, error)
	History(context.Context, string, string, *int, int) (ConversationPage, error)
}

// Repository aggregates the Core read-side query interfaces.
type Repository interface {
	Ping(context.Context) error
	AuthRepository
	FluctlightRepository
	ConversationRepository
}

type PostgresRepository struct{ pool *pgxpool.Pool }

func (r *PostgresRepository) Pool() *pgxpool.Pool {
	if r == nil {
		return nil
	}
	return r.pool
}

func NewPostgresRepository(ctx context.Context, databaseURL string) (*PostgresRepository, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create Core database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping Core database: %w", err)
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) Close() { r.pool.Close() }

func (r *PostgresRepository) Ping(ctx context.Context) error { return r.pool.Ping(ctx) }

// VerifySchemaHead reports whether the database ledger is exactly this build's
// migration head. It is read-only: API and Worker never auto-migrate.
func (r *PostgresRepository) VerifySchemaHead(ctx context.Context) error {
	return migrations.VerifyHead(ctx, r.pool)
}

func (r *PostgresRepository) ResolveSession(ctx context.Context, token string) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", ErrUnauthorized
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	digest := sha256.Sum256([]byte(token))
	var actorID string
	err := r.pool.QueryRow(ctx, `
		SELECT human_actor_id
		FROM public.auth_sessions
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()
	`, hex.EncodeToString(digest[:])).Scan(&actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", fmt.Errorf("resolve Core session: %w", err)
	}
	touchCtx, touchCancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer touchCancel()
	_, _ = r.pool.Exec(touchCtx, `UPDATE public.auth_sessions SET last_seen_at=now() WHERE token_hash=$1 AND (last_seen_at IS NULL OR last_seen_at<now()-interval '5 minutes')`, hex.EncodeToString(digest[:]))
	return actorID, nil
}

func (r *PostgresRepository) ListFluctlights(ctx context.Context, ownerActorID string) ([]Fluctlight, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT f.id, f.core_persona, f.identity, f.personality, f.behavioral_policy, f.life_profile, f.provenance, f.status, f.current_revision,
		       COALESCE((SELECT COUNT(*) FROM public.conversation_messages m JOIN public.conversations c ON c.id=m.conversation_id LEFT JOIN public.conversation_read_positions rp ON rp.conversation_id=c.id AND rp.actor_id=$1 WHERE c.created_by_actor_id=$1 AND m.author_actor_id=f.id AND m.sequence>COALESCE(rp.last_read_sequence,0) AND (SELECT count(*) FROM public.conversation_participants p WHERE p.conversation_id=c.id AND p.status='active')=2),0),
		       (SELECT MAX(m.created_at) FROM public.conversation_messages m JOIN public.conversations c ON c.id=m.conversation_id JOIN public.conversation_participants p ON p.conversation_id=c.id AND p.actor_id=f.id AND p.status='active' WHERE c.created_by_actor_id=$1 AND (SELECT count(*) FROM public.conversation_participants cp WHERE cp.conversation_id=c.id AND cp.status='active')=2)
		FROM public.fluctlights f
		WHERE f.created_by_actor_id = $1 AND f.status <> 'retired'
		ORDER BY f.created_at
	`, ownerActorID)
	if err != nil {
		return nil, fmt.Errorf("list Core Fluctlights: %w", err)
	}
	defer rows.Close()
	result := make([]Fluctlight, 0)
	for rows.Next() {
		fluctlight, err := scanFluctlight(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, fluctlight)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Core Fluctlights: %w", err)
	}
	return result, nil
}

func (r *PostgresRepository) GetFluctlight(ctx context.Context, id, ownerActorID string) (Fluctlight, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT f.id, f.core_persona, f.identity, f.personality, f.behavioral_policy, f.life_profile, f.provenance, f.status, f.current_revision,
		       0, NULL::timestamptz
		FROM public.fluctlights f
		WHERE f.id = $1 AND f.created_by_actor_id = $2
	`, id, ownerActorID)
	fluctlight, err := scanFluctlight(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Fluctlight{}, ErrNotFound
	}
	return fluctlight, err
}

func (r *PostgresRepository) FluctlightOwnerTx(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var owner string
	err := tx.QueryRow(ctx, `SELECT created_by_actor_id FROM public.fluctlights WHERE id=$1`, id).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return owner, err
}

func (r *PostgresRepository) DirectConversationID(ctx context.Context, ownerActorID, fluctlightActorID string) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		SELECT conversation_id
		FROM public.fluctlight_direct_conversations
		WHERE owner_actor_id = $1 AND fluctlight_actor_id = $2
	`, ownerActorID, fluctlightActorID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

func (r *PostgresRepository) History(ctx context.Context, conversationID, actorID string, before *int, limit int) (ConversationPage, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 200 {
		limit = 200
	}
	var conversation Conversation
	var title *string
	err := r.pool.QueryRow(ctx, `
		SELECT c.id, c.created_by_actor_id, c.title, c.revision, c.created_at, c.updated_at
		FROM public.conversations c
		JOIN public.conversation_participants p ON p.conversation_id = c.id
		WHERE c.id = $1 AND p.actor_id = $2 AND p.status = 'active'
	`, conversationID, actorID).Scan(&conversation.ID, &conversation.CreatedByActor, &title, &conversation.Revision, &conversation.CreatedAt, &conversation.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConversationPage{}, ErrNotFound
	}
	if err != nil {
		return ConversationPage{}, fmt.Errorf("read Core conversation: %w", err)
	}
	conversation.Title = title
	participantRows, err := r.pool.Query(ctx, `
		SELECT conversation_id, actor_id, role, status, joined_at, left_at
		FROM public.conversation_participants WHERE conversation_id = $1 ORDER BY joined_at, actor_id
	`, conversationID)
	if err != nil {
		return ConversationPage{}, fmt.Errorf("read Core participants: %w", err)
	}
	participants := make([]Participant, 0)
	for participantRows.Next() {
		var item Participant
		if err := participantRows.Scan(&item.ConversationID, &item.ActorID, &item.Role, &item.Status, &item.JoinedAt, &item.LeftAt); err != nil {
			participantRows.Close()
			return ConversationPage{}, fmt.Errorf("scan Core participant: %w", err)
		}
		participants = append(participants, item)
	}
	participantRows.Close()
	query := `SELECT m.id, m.conversation_id, m.sequence, m.author_actor_id, m.kind, m.text, m.attachment_refs, m.created_at,
		m.sender_timezone,m.sender_utc_offset_minutes,m.sender_sent_at,
		COALESCE(m.turn_id,''), COALESCE(m.idempotency_key,''), COALESCE(i.status,''), COALESCE(i.error_code,''),COALESCE(w.status,''),
		COALESCE(jsonb_typeof(i.payload->'agent_result')='object' AND i.payload->'agent_result'<>'{}'::jsonb,false),
		jsonb_build_object('capability_results',COALESCE((
			SELECT jsonb_agg(jsonb_build_object('capability_name',r.value->'capability_name','status',r.value->'status'))
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(i.payload#>'{agent_partial,capability_results}')='array'
				THEN i.payload#>'{agent_partial,capability_results}' ELSE '[]'::jsonb END) r(value)
		),'[]'::jsonb)),
		CASE WHEN m.kind='user' AND m.turn_id IS NOT NULL THEN EXISTS(
			SELECT 1 FROM public.conversation_messages a
			WHERE a.conversation_id=m.conversation_id AND a.kind='assistant' AND a.turn_id=m.turn_id
		) ELSE false END,
		COALESCE(i.id,''),COALESCE(i.fluctlight_id,''),` + directReplyRetryFailureEvidenceSQL + `,
		CASE WHEN m.kind='user' AND i.status='failed' THEN EXISTS(
			SELECT 1 FROM public.conversation_messages n WHERE n.conversation_id=m.conversation_id AND n.kind='user' AND n.sequence>m.sequence
		) ELSE false END
		FROM public.conversation_messages m LEFT JOIN public.cognition_inbox i ON i.id=m.source_fact_id
		LEFT JOIN public.platform_workflow_intents w ON w.intent_id='cognition_intent:'||i.id
		WHERE m.conversation_id = $1`
	args := []any{conversationID}
	if before != nil {
		query += " AND m.sequence < $2"
		args = append(args, *before)
	}
	query += fmt.Sprintf(" ORDER BY m.sequence DESC LIMIT %d", limit+1)
	messageRows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return ConversationPage{}, fmt.Errorf("read Core messages: %w", err)
	}
	defer messageRows.Close()
	messages := make([]Message, 0, limit)
	var retryCandidate struct {
		index                int
		source, fluctlightID string
	}
	registry, err := NewCapabilityRegistry(builtinCapabilities(nil)...)
	if err != nil {
		return ConversationPage{}, fmt.Errorf("load retry capability metadata: %w", err)
	}
	for messageRows.Next() {
		var item Message
		var attachmentJSON, partialJSON []byte
		var inboxStatus, inboxError, workflowStatus string
		var hasAgentResult, assistantExists, newerUser bool
		var source, fluctlightID, underlyingFailure string
		if err := messageRows.Scan(&item.ID, &item.ConversationID, &item.Sequence, &item.AuthorActorID, &item.Kind, &item.Text, &attachmentJSON, &item.CreatedAt, &item.SenderTimezone, &item.SenderUTCOffsetMinutes, &item.SenderSentAt, &item.TurnID, &item.IdempotencyKey, &inboxStatus, &inboxError, &workflowStatus, &hasAgentResult, &partialJSON, &assistantExists, &source, &fluctlightID, &underlyingFailure, &newerUser); err != nil {
			return ConversationPage{}, fmt.Errorf("scan Core message: %w", err)
		}
		if item.Kind == "user" && item.TurnID != "" {
			switch {
			case assistantExists || inboxStatus == "processed" || (inboxStatus == "failed" && inboxError == "superseded_by_newer_turn"):
				item.TurnStatus = "completed"
			case inboxStatus == "claimed" || inboxStatus == "waiting_reply":
				item.TurnStatus = "running"
			case inboxStatus == "pending":
				item.TurnStatus = "pending"
			case inboxStatus == "failed" && inboxError == "user_cancelled":
				item.TurnStatus = "cancelled"
				item.TurnErrorCode = "user_cancelled"
				item.TurnRetryable = workflowStatus != "started" && workflowStatus != "running" && workflowStatus != "cancel_requested"
			case inboxStatus == "failed":
				item.TurnStatus = "failed"
				item.TurnErrorCode = safeStreamTurnErrorCode(inboxError)
				if item.TurnErrorCode == "" {
					item.TurnErrorCode = "conversation_turn_failed"
				}
				item.TurnRetryable = workflowStatus != "started" && workflowStatus != "running" && workflowStatus != "cancel_requested"
			}
			if (item.TurnStatus == "failed" || item.TurnStatus == "cancelled") && !assistantExists && (inboxError == "agent_partial_committed" || hasAgentResult || partialHasCommittedMutation(decodeObject(partialJSON), registry)) {
				item.TurnErrorCode = "agent_partial_committed"
				item.TurnRetryable = false
			}
			if item.TurnStatus == "failed" && item.AuthorActorID == actorID && conversation.CreatedByActor == actorID &&
				!newerUser && directReplyRetryFailure(inboxError, workflowStatus, underlyingFailure) && !hasAgentResult {
				retryCandidate.index, retryCandidate.source, retryCandidate.fluctlightID = len(messages), source, fluctlightID
			}
		} else {
			item.IdempotencyKey = ""
		}
		if err := json.Unmarshal(attachmentJSON, &item.AttachmentRefs); err != nil {
			return ConversationPage{}, fmt.Errorf("decode Core attachments: %w", err)
		}
		messages = append(messages, item)
	}
	if err := messageRows.Err(); err != nil {
		return ConversationPage{}, fmt.Errorf("iterate Core messages: %w", err)
	}
	messageRows.Close()
	if retryCandidate.source != "" {
		receipt, err := directReplyRetryImage(ctx, r.pool, registry, retryCandidate.source, actorID, retryCandidate.fluctlightID, conversationID)
		if err != nil {
			return ConversationPage{}, fmt.Errorf("read reply recovery receipt: %w", err)
		}
		if receipt.intentID != "" {
			item := &messages[retryCandidate.index]
			item.TurnErrorCode = "agent_partial_committed"
			item.TurnRetryable = false
			item.TurnReplyRetryable = true
		}
	}
	var nextBefore *int
	if len(messages) > limit {
		value := messages[limit-1].Sequence
		nextBefore = &value
		messages = messages[:limit]
	}
	for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
		messages[left], messages[right] = messages[right], messages[left]
	}
	var pendingMedia []ConversationPendingMedia
	if before == nil {
		mediaRows, err := r.pool.Query(ctx, `
			SELECT m.id, m.owner_fluctlight_id, m.status, m.created_at
			FROM public.media_intents m
			WHERE m.conversation_id = $1
			  AND m.kind = 'image'
			  AND m.studio_job_id IS NULL
			  AND NOT EXISTS (
			    SELECT 1 FROM public.conversation_messages cm
			    WHERE cm.conversation_id = $1
			      AND cm.idempotency_key = 'media:' || m.id || ':conversation-result'
			  )
			  AND (
			    m.status IN ('pending', 'submitting', 'running', 'reviewed_ready')
			    OR (m.status IN ('failed', 'cancelled', 'submission_unknown') AND m.created_at >= now() - interval '30 minutes')
			  )
			  AND NOT EXISTS (
			    SELECT 1 FROM public.conversation_messages u
			    LEFT JOIN public.cognition_inbox ci ON ci.id = u.source_fact_id
			    WHERE u.conversation_id = $1
			      AND u.kind = 'user'
			      AND u.sequence = (
			        SELECT MAX(u2.sequence) FROM public.conversation_messages u2
			        WHERE u2.conversation_id = $1 AND u2.kind = 'user' AND u2.created_at <= m.created_at + interval '1 second'
			      )
			      AND ci.status = 'failed'
			      AND NOT EXISTS (
			        SELECT 1 FROM public.conversation_messages a
			        WHERE a.conversation_id = $1 AND a.kind = 'assistant' AND a.turn_id = u.turn_id
			      )
			  )
			ORDER BY m.created_at ASC, m.id ASC
			LIMIT 20
		`, conversationID)
		if err != nil {
			return ConversationPage{}, fmt.Errorf("read Core conversation pending media: %w", err)
		}
		defer mediaRows.Close()
		for mediaRows.Next() {
			var intentID, ownerID, status string
			var createdAt time.Time
			if err := mediaRows.Scan(&intentID, &ownerID, &status, &createdAt); err != nil {
				return ConversationPage{}, fmt.Errorf("scan Core conversation pending media: %w", err)
			}
			viewStatus := "generating"
			if status == "failed" || status == "cancelled" || status == "submission_unknown" {
				viewStatus = "failed"
			}
			pendingMedia = append(pendingMedia, ConversationPendingMedia{
				ID:           "pending_media_" + stableDigest(intentID),
				FluctlightID: ownerID,
				Status:       viewStatus,
				CreatedAt:    createdAt.UTC().Format(time.RFC3339Nano),
			})
		}
		if err := mediaRows.Err(); err != nil {
			return ConversationPage{}, fmt.Errorf("iterate Core conversation pending media: %w", err)
		}
	}
	return ConversationPage{Conversation: conversation, Participants: participants, Messages: messages, NextBefore: nextBefore, PendingMedia: pendingMedia}, nil
}

type rowScanner interface{ Scan(...any) error }

func scanFluctlight(row rowScanner) (Fluctlight, error) {
	var result Fluctlight
	var corePersona, identity, personality, policy, lifeProfile, provenance []byte
	if err := row.Scan(&result.ID, &corePersona, &identity, &personality, &policy, &lifeProfile, &provenance, &result.Status, &result.CurrentRevision, &result.UnreadCount, &result.LastConversationAt); err != nil {
		return Fluctlight{}, err
	}
	for name, value := range map[string][]byte{"core_persona": corePersona, "identity": identity, "personality": personality, "behavioral_policy": policy, "life_profile": lifeProfile, "provenance": provenance} {
		decoded := make(map[string]any)
		if err := json.Unmarshal(value, &decoded); err != nil {
			return Fluctlight{}, fmt.Errorf("decode Core %s: %w", name, err)
		}
		switch name {
		case "core_persona":
			result.CorePersona = decoded
		case "identity":
			result.Identity = decoded
		case "personality":
			result.Personality = decoded
		case "behavioral_policy":
			result.BehavioralPolicy = decoded
		case "life_profile":
			result.LifeProfile = decoded
		case "provenance":
			result.Provenance = decoded
		}
	}
	return result, nil
}
