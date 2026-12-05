package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const chatPromiseCapabilityName = "promise.propose"

const (
	chatPromiseScheduleAttempts   = 3
	chatPromiseScheduleRetryAfter = "20 minutes"
	// A window that has already opened is scheduled from now plus this lead,
	// leaving the planner time before its slot starts.
	chatPromiseScheduleLead = 5 * time.Minute
	// The remaining window must still hold an appointment of this length.
	chatPromiseScheduleMinimumSlot = 10 * time.Minute
)

// chatPromiseScheduleWindowSQL matches schedule requests made for the current
// promise window: an already open window is requested from a later start.
const chatPromiseScheduleWindowSQL = `(s.payload->>'start_at')::timestamptz>=p.window_start AND (s.payload->>'start_at')::timestamptz<p.window_end`

// chatPromiseScheduleStart returns where the appointment slot starts: the
// window start, or for an already open window the next minute after the lead.
// It reports false when the rest of the window is too short to schedule.
func chatPromiseScheduleStart(windowStart, windowEnd, now time.Time) (time.Time, bool) {
	start := windowStart
	if earliest := now.Add(chatPromiseScheduleLead); start.Before(earliest) {
		start = earliest.Truncate(time.Minute)
		if start.Before(earliest) {
			start = start.Add(time.Minute)
		}
	}
	return start, windowEnd.Sub(start) >= chatPromiseScheduleMinimumSlot
}

type chatPromiseService struct {
	record func(context.Context, string, string, string, string, map[string]any) (string, error)
	now    func() time.Time
}

// chatPromiseGoalOutcome is the standing relationship goal every chat promise
// hangs under; calling promise.propose is the character's own acceptance.
const chatPromiseGoalOutcome = "守住和对方的约定"

type chatPromiseCapability struct{ service *chatPromiseService }

func newChatPromiseService(app *App) *chatPromiseService {
	if app == nil {
		return nil
	}
	return &chatPromiseService{record: app.recordChatPromiseLinkTx, now: app.now}
}
func (chatPromiseCapability) Definition() CapabilityDefinition {
	return CapabilityDefinition{
		Name: chatPromiseCapabilityName, Version: "v1", Type: CapabilityTypeAction,
		Description: "Record a promise you make or accept with them (meeting, doing something together or for them). Calling it means you accept. title: what was agreed, short. starts_at/due_at: explicit future RFC3339 with offset, both or neither; omit both when no time was agreed. activity: short, e.g. 在广场见面. place: place name if known. A timed promise goes onto that day's schedule automatically.",
		Surfaces:    []CapabilitySurface{CapabilitySurfaceConversation}, FailurePolicy: FailurePolicyOptionalInternal,
		InputSchema:  objectSchema(map[string]any{"title": map[string]any{"type": "string", "maxLength": 120}, "starts_at": stringSchema(), "due_at": stringSchema(), "activity": map[string]any{"type": "string", "maxLength": 80}, "place": map[string]any{"type": "string", "maxLength": 80}, "reason": map[string]any{"type": "string", "minLength": 1, "maxLength": 500}}, []string{"reason"}, false),
		OutputSchema: objectSchema(map[string]any{"promise_request_id": stringSchema(), "promise_status": stringSchema(), "accepted_by_character": map[string]any{"type": "boolean"}, "scheduled": map[string]any{"type": "boolean"}, "window_start": map[string]any{"type": []any{"string", "null"}}, "window_end": map[string]any{"type": []any{"string", "null"}}, "place": stringSchema(), "place_matched": map[string]any{"type": "boolean"}, "detail": stringSchema()}, []string{"promise_request_id", "promise_status", "accepted_by_character", "scheduled", "window_start", "window_end"}, false), SideEffectClass: "native_projection", SuccessBoundary: "promise_accepted", CompletionBoundary: "promise_accepted", OutcomeReferenceField: "promise_request_id", ConcurrencyClass: "exclusive", SupportsRetry: true,
	}
}
func (chatPromiseCapability) RequiredContext() []ContextSlot { return nil }
func (chatPromiseCapability) Execute(_ context.Context, inv CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(inv)
}
func (c chatPromiseCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, inv CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	args, err := capabilityExecutionArguments(inv, c.Definition())
	if err != nil {
		return failedCapabilityResult(inv, "invalid_arguments", false), err
	}
	if c.service == nil || inv.Metadata.ConversationID == "" || inv.SourceFactID == "" {
		return handledCapabilityResult(inv, "promise_source_required", "needs_input", nil), nil
	}
	var source, sourceText string
	err = tx.QueryRow(ctx, `SELECT m.id,m.text FROM public.conversation_messages m WHERE m.conversation_id=$1 AND m.author_actor_id=$2 AND m.kind='user' AND (m.source_fact_id=$3 OR m.id=$3) AND EXISTS(SELECT 1 FROM public.conversation_participants p WHERE p.conversation_id=m.conversation_id AND p.actor_id=$4 AND p.status='active') ORDER BY m.sequence DESC LIMIT 1`, inv.Metadata.ConversationID, inv.Metadata.AuthorizationActorID, inv.SourceFactID, inv.Metadata.FluctlightID).Scan(&source, &sourceText)
	if errors.Is(err, pgx.ErrNoRows) {
		return handledCapabilityResult(inv, "promise_source_required", "needs_input", nil), nil
	}
	if err != nil {
		return failedCapabilityResult(inv, "promise_source_read_failed", true), err
	}
	if len([]rune(sourceText)) > 2000 {
		return handledCapabilityResult(inv, "promise_source_too_long", "needs_input", map[string]any{"recovery": "Please use a concise explicit appointment proposal; the original message is preserved."}), nil
	}
	// The agreed thing, as the character (or Core, for a reply effect) states
	// it; the source message stays linked as originating_message_id.
	args["title"] = firstString(strings.TrimSpace(stringValue(args["title"])), sourceText)
	open := strings.TrimSpace(stringValue(args["starts_at"])) == "" && strings.TrimSpace(stringValue(args["due_at"])) == ""
	var start, end time.Time
	if !open {
		var e1, e2 error
		start, e1 = time.Parse(time.RFC3339Nano, stringValue(args["starts_at"]))
		end, e2 = time.Parse(time.RFC3339Nano, stringValue(args["due_at"]))
		if e1 != nil || e2 != nil {
			return handledCapabilityResult(inv, "invalid_arguments", "needs_input", map[string]any{"detail": "starts_at/due_at require RFC3339 offsets, both or neither"}), nil
		}
	}
	key := "chat-promise:" + stableDigest(inv.Metadata.FluctlightID+":"+source+":"+strings.TrimSpace(stringValue(args["title"]))+":"+start.UTC().Format(instantLayout)+":"+end.UTC().Format(instantLayout))
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, key); err != nil {
		return failedCapabilityResult(inv, "promise_lock_failed", true), err
	}
	var previous []byte
	err = tx.QueryRow(ctx, `SELECT response FROM public.owner_surface_idempotency WHERE owner_actor_id=$1 AND idempotency_key=$2`, inv.Metadata.AuthorizationActorID, key).Scan(&previous)
	if err == nil {
		return CapabilityResult{CallID: inv.CallID, CapabilityName: inv.CapabilityName, Status: "accepted", Output: decodeObject(previous)}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return failedCapabilityResult(inv, "promise_replay_read_failed", true), err
	}
	// The standing goal comes first so a full goal set leaves nothing behind.
	at := c.service.now().UTC()
	profile, err := (&intentionService{}).resolveProfile(ctx, tx, inv.Metadata.FluctlightID, "")
	if err != nil {
		return failedCapabilityResult(inv, "promise_profile_unavailable", true), err
	}
	goal, err := ensureChatPromiseGoalTx(ctx, tx, inv.Metadata.FluctlightID, profile, key, at)
	if err != nil {
		var capability *CapabilityError
		if errors.As(err, &capability) && capability.Code == "goal_capacity_exceeded" {
			return handledCapabilityResult(inv, "promise_goal_capacity_full", "needs_input", map[string]any{"detail": "Your active goals are full, so this appointment was not recorded. Tell them honestly; nothing changed."}), nil
		}
		return failedCapabilityResult(inv, "promise_goal_unavailable", true), err
	}
	activity := strings.TrimSpace(stringValue(args["activity"]))
	placeText := strings.TrimSpace(stringValue(args["place"]))
	body := map[string]any{"title": args["title"], "reason": args["reason"], "idempotency_key": key}
	if open {
		ctx = withOpenPromiseWindow(ctx)
	} else {
		body["starts_at"], body["due_at"] = args["starts_at"], args["due_at"]
	}
	surface := NewOwnerSurface(nil, SurfaceHooks{EnqueueLifeRequest: c.service.record, Now: c.service.now})
	ctx = context.WithValue(ctx, surfaceDBTxKey{}, tx)
	request, err := surface.insertRequest(ctx, postgresSurfaceTx{tx}, inv.Metadata.AuthorizationActorID, inv.Metadata.FluctlightID, "promise", body)
	if err != nil {
		var domain *SurfaceError
		if errors.As(err, &domain) || errors.Is(err, ErrInvalidArguments) {
			return handledCapabilityResult(inv, "promise_proposal_invalid", "needs_input", map[string]any{"detail": truncateRunes(err.Error(), 300)}), nil
		}
		return failedCapabilityResult(inv, "promise_proposal_failed", false), err
	}
	id := stringValue(request.Payload["id"])
	record, found, err := (postgresSurfaceTx{tx}).Get(ctx, inv.Metadata.AuthorizationActorID, id)
	if err != nil {
		return failedCapabilityResult(inv, "promise_source_save_failed", true), err
	}
	if !found {
		return failedCapabilityResult(inv, "promise_source_save_failed", true), ErrNotFound
	}
	placeID, placeName, err := matchChatPromisePlaceTx(ctx, tx, inv.Metadata.FluctlightID, placeText)
	if err != nil {
		return failedCapabilityResult(inv, "promise_place_read_failed", true), err
	}
	record.Payload["originating_message_id"] = source
	if activity != "" {
		record.Payload["activity"] = activity
	}
	if placeText != "" {
		record.Payload["place"] = map[string]any{"id": placeID, "name": firstString(placeName, placeText), "text": placeText}
	}
	if err := (postgresSurfaceTx{tx}).Save(ctx, record); err != nil {
		return failedCapabilityResult(inv, "promise_source_save_failed", true), err
	}
	scope := ownerPromiseScope{ID: id, Owner: inv.Metadata.AuthorizationActorID, FluctlightID: inv.Metadata.FluctlightID}
	link, err := readPromiseLinkTx(ctx, tx, scope.Owner, scope.FluctlightID, id, true)
	if err != nil {
		return failedCapabilityResult(inv, "promise_link_missing", true), err
	}
	expected := firstString(activity, "按约定赴约")
	if _, err := acceptPromiseTx(ctx, tx, scope, goal, stringValue(link["title"]), expected, "chat:"+source, "角色在聊天里答应了这个约定", at, false); err != nil {
		return failedCapabilityResult(inv, "promise_accept_failed", false), err
	}
	output := map[string]any{"promise_request_id": id, "promise_status": "accepted", "accepted_by_character": true, "scheduled": false, "window_start": nil, "window_end": nil, "detail": "Recorded and agreed with no fixed time. It stays among your promises and intentions until you do it; it has not happened yet."}
	if !open {
		output["window_start"], output["window_end"], output["detail"] = args["starts_at"], args["due_at"], chatPromiseScheduleDetail(start, end, at)
	}
	if placeText != "" {
		output["place"], output["place_matched"] = firstString(placeName, placeText), placeID != ""
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.owner_surface_idempotency(owner_actor_id,idempotency_key,digest,response) VALUES($1,$2,$3,$4)`, inv.Metadata.AuthorizationActorID, key, stableDigest(jsonString(args)), jsonBytes(output)); err != nil {
		return failedCapabilityResult(inv, "promise_receipt_failed", true), err
	}
	return CapabilityResult{CallID: inv.CallID, CapabilityName: inv.CapabilityName, Status: "accepted", Output: output}, nil
}

// chatPromiseScheduleDetail tells the model what scheduling will actually do.
func chatPromiseScheduleDetail(start, end, now time.Time) string {
	if _, ok := chatPromiseScheduleStart(start, end, now); !ok {
		return "Recorded and agreed, but too little of the time window remains to place it on the schedule; it has not happened yet."
	}
	if start.Before(now.Add(chatPromiseScheduleLead)) {
		return "Recorded and agreed. The window has already started, so it will be placed on today's schedule within a few minutes; it has not happened yet."
	}
	return "Recorded and agreed. It will be placed on that day's schedule automatically; it has not happened yet."
}

// Only accepted, genuinely linked chat proposals may enter a date plan.
// Existing request rows (including failed ones) remain the recovery authority.
func (a *App) EnsureAcceptedChatPromiseSchedules(ctx context.Context, limit int) (int, error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	// A promise needs a schedule request for its current window unless it already
	// has a valid appointment or a live/completed request for that window. Failed
	// attempts are retried after a cooldown, at most chatPromiseScheduleAttempts
	// times per window, so a reschedule naturally starts a fresh round.
	rows, err := a.DB.Pool().Query(ctx, `SELECT p.owner_actor_id,p.fluctlight_id,p.request_id,p.window_start,p.window_end,p.timezone,p.revision,(SELECT count(*) FROM public.owner_schedule_requests s WHERE s.fluctlight_id=p.fluctlight_id AND s.payload->>'promise_id'=p.request_id AND (`+chatPromiseScheduleWindowSQL+`) AND s.status IN ('failed','conflict')) FROM public.owner_promise_links p JOIN public.owner_surface_records r ON r.id=p.request_id AND r.owner_actor_id=p.owner_actor_id JOIN public.fluctlights f ON f.id=p.fluctlight_id AND f.status='active' WHERE r.payload->>'originating_message_id' IS NOT NULL AND p.accepted_at IS NOT NULL AND p.cancelled_at IS NULL AND p.commitment_id IS NOT NULL AND p.intention_id IS NOT NULL AND p.window_end>now()+$4::interval AND NOT EXISTS(SELECT 1 FROM public.life_schedule_items si JOIN public.life_schedules ls ON ls.id=si.schedule_id WHERE ls.fluctlight_id=p.fluctlight_id AND ls.status='accepted' AND si.promise_request_id=p.request_id AND si.start_at>=p.window_start AND si.end_at<=p.window_end) AND NOT EXISTS(SELECT 1 FROM public.owner_schedule_requests s WHERE s.fluctlight_id=p.fluctlight_id AND s.payload->>'promise_id'=p.request_id AND (s.status IN ('queued','running') OR ((`+chatPromiseScheduleWindowSQL+`) AND (s.status='completed' OR s.updated_at>now()-$2::interval)))) AND (SELECT count(*) FROM public.owner_schedule_requests s WHERE s.fluctlight_id=p.fluctlight_id AND s.payload->>'promise_id'=p.request_id AND (`+chatPromiseScheduleWindowSQL+`) AND s.status IN ('failed','conflict'))<$3 ORDER BY p.window_start,p.request_id LIMIT $1`, limit, chatPromiseScheduleRetryAfter, chatPromiseScheduleAttempts, fmt.Sprintf("%d seconds", int((chatPromiseScheduleLead+chatPromiseScheduleMinimumSlot)/time.Second)))
	if err != nil {
		return 0, err
	}
	type row struct {
		owner, fid, id, zone string
		start, end           time.Time
		revision, attempts   int
	}
	var values []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.owner, &r.fid, &r.id, &r.start, &r.end, &r.zone, &r.revision, &r.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		values = append(values, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	// One failing promise must not block the rest of the batch: rows are
	// ordered by window, so aborting would retry the same row first forever.
	failures := []error{}
	fail := func(r row, e error) {
		slog.Warn("chat_promise_schedule_failed", "promise_id", r.id, "fluctlight_id", r.fid, "error", e)
		failures = append(failures, fmt.Errorf("chat promise schedule %s: %w", r.id, e))
	}
	for _, r := range values {
		zone, e := time.LoadLocation(r.zone)
		if e != nil {
			fail(r, e)
			continue
		}
		start, schedulable := chatPromiseScheduleStart(r.start, r.end, a.now())
		if !schedulable {
			continue
		}
		date := start.In(zone).Format("2006-01-02")
		if start.After(a.now().AddDate(0, 0, 30)) {
			continue
		}
		calendar, e := a.OwnerSchedules(ctx, r.owner, r.fid, url.Values{"from": []string{date}, "to": []string{date}})
		if e != nil {
			fail(r, e)
			continue
		}
		days := arrayValue(calendar["days"])
		if len(days) == 0 {
			continue
		}
		revision := intValue(mapValue(mapValue(days[0])["schedule"])["revision"])
		body := map[string]any{"local_date": date, "expected_revision": revision, "expected_life_context_revision": calendar["context_revision"], "promise_id": r.id, "expected_promise_revision": r.revision, "start_at": start.Format(instantLayout), "end_at": r.end.Format(instantLayout), "reason": "将角色已接受的聊天约定安排到对应日期", "idempotency_key": fmt.Sprintf("chat-promise-schedule:%s:%d:%d:%s", r.id, start.Unix(), r.attempts, stableDigest(fmt.Sprint(revision, ":", calendar["context_revision"])))}
		if _, e := a.DispatchOwnerSurface(ctx, "POST", "/internal/fluctlights/"+r.fid+"/schedules/requests", nil, r.owner, body); e != nil {
			var domain *SurfaceError
			if errors.As(e, &domain) && domain.Status >= 400 && domain.Status < 500 || errors.Is(e, ErrConflict) || errors.Is(e, ErrInvalidArguments) || errors.Is(e, ErrNotFound) || errors.Is(e, ErrUnauthorized) {
				slog.Warn("chat_promise_schedule_deferred", "promise_id", r.id, "error", e)
				continue
			}
			fail(r, e)
			continue
		}
		count++
	}
	return count, errors.Join(failures...)
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// recordChatPromiseLinkTx records the request link without queuing a second,
// background decision: the chat tool call itself is the acceptance.
func (a *App) recordChatPromiseLinkTx(ctx context.Context, owner, fid, id, kind string, body map[string]any) (string, error) {
	tx, ok := SurfaceDBTx(ctx)
	if !ok {
		return "", errors.New("owner_life_transaction_required")
	}
	if kind != "promise" {
		return "", ErrInvalidArguments
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fluctlight_lifecycle:' || $1))`, fid); err != nil {
		return "", err
	}
	if err := lockLifeContextTx(ctx, tx, fid); err != nil {
		return "", err
	}
	if err := a.validateOwnerLifeRequestTx(ctx, tx, owner, fid, kind, body); err != nil {
		return "", err
	}
	return "", a.createPromiseLinkTx(ctx, tx, owner, fid, id, body)
}

// matchChatPromisePlaceTx resolves a spoken place name to one of the
// character's world places: exact name first, then a unique containment match.
func matchChatPromisePlaceTx(ctx context.Context, tx pgx.Tx, fid, text string) (string, string, error) {
	if text == "" {
		return "", "", nil
	}
	rows, err := tx.Query(ctx, `SELECT p.id,p.name FROM public.world_places p JOIN public.fluctlight_world_bindings b ON b.world_id=p.world_id WHERE b.fluctlight_id=$1 AND p.status='active' ORDER BY p.id`, fid)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	var partialID, partialName string
	partial := 0
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return "", "", err
		}
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if name == text {
			return id, name, nil
		}
		if strings.Contains(text, name) || strings.Contains(name, text) {
			partial++
			partialID, partialName = id, name
		}
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}
	if partial == 1 {
		return partialID, partialName, nil
	}
	return "", "", nil
}

// ensureChatPromiseGoalTx returns the active standing goal for chat promises
// in this profile scope, creating it on first use.
func ensureChatPromiseGoalTx(ctx context.Context, tx pgx.Tx, fid, profile, requestID string, at time.Time) (GoalAuthority, error) {
	var id string
	var revision int
	err := tx.QueryRow(ctx, `SELECT id,revision FROM public.fluctlight_goals WHERE fluctlight_id=$1 AND COALESCE(profile_id,'')=$2 AND desired_outcome=$3 AND status='active' ORDER BY updated_at DESC,id DESC LIMIT 1`, fid, profile, chatPromiseGoalOutcome).Scan(&id, &revision)
	if err == nil {
		return loadGoalAuthorityTx(ctx, tx, fid, "goal:ctx_"+stableDigest(id), ContextReference{EntityID: id, Revision: revision})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return GoalAuthority{}, err
	}
	id = "goal_promise_" + stableDigest(fid+"\x1f"+profile+"\x1f"+requestID)
	evidence := []string{requestID}
	goal, record, err := CreateGoalAuthority(GoalAuthority{EntityID: id, SchemaVersion: goalAuthoritySchemaVersion, Ref: "goal:ctx_" + stableDigest(id), FluctlightID: fid, ProfileID: profile, DesiredOutcome: chatPromiseGoalOutcome, SuccessCriteria: []string{"答应过的约定按时赴约"}, Motivation: "答应对方的事要做到", Scope: "personal", Importance: 0.7, Urgency: 0.5, Status: GoalActive, Revision: 1, EvidenceRefs: evidence}, evidence, at)
	if err != nil {
		return GoalAuthority{}, err
	}
	if _, err := persistGoalAuthorityTx(ctx, tx, nil, goal, record, "chat-promise-goal:"+id); err != nil {
		return GoalAuthority{}, err
	}
	return goal, nil
}
