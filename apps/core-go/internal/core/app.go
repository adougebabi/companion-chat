package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/jsonvalue"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/redis/go-redis/v9"
)

// App serves as the Composition Root and Application Module Container for Go Core.
// Domain services receive narrow interfaces rather than holding the entire *App.
type App struct {
	// chatToolEmbedder overrides the embedding call used by chat tool
	// preselection (tests); nil uses RunEmbeddingTask.
	chatToolEmbedder func(context.Context, string) (string, []float64, error)
	// skipChatToolPreselectLLM turns off the per-turn text-model tool choice
	// (used by fixtures whose fake providers script every model request).
	skipChatToolPreselectLLM bool
	SystemOne                *decision.Service
	// logicalAgentLeases is an optional test seam for the same durable logical
	// run policy used by production entries. Production uses PostgreSQL.
	logicalAgentLeases logicalAgentLeaseStore
	// --- Persistence & Storage Infrastructure ---
	DB          *PostgresRepository
	Storage     *minio.Client
	S3Bucket    string
	Redis       redis.UniversalClient
	Workflows   WorkflowRuntime
	SettingsKey []byte
	ServiceKey  string
	// DiagnosticDebugReadEnabled is startup-only operator authorization for
	// Owner access to raw diagnostic bodies. Zero value keeps access disabled.
	DiagnosticDebugReadEnabled bool

	// --- AI Provider & Planning Subsystems ---
	Provider        *ProviderClient
	SchedulePlanner SchedulePlanner

	// --- Domain Subsystem Services ---
	Schedule    *ScheduleService
	Memory      *MemoryService
	Media       *MediaService
	Cognition   *CognitionService
	Reflection  *ReflectionService
	LifeContext *LifeContextService

	// --- Capability Execution Subsystems ---
	// ContextResolver and Runtime are the canonical capability execution
	// boundaries for all active calls and replay.
	Capabilities    *CapabilityRegistry
	ContextResolver ContextResolver
	Runtime         *CapabilityRuntime

	// --- System Environment & Clocks ---
	// Clock is an optional injectable time source. Production leaves it nil and
	// the pipeline uses time.Now, so behaviour is unchanged. Tests inject a
	// fixed clock to make settlement ordering deterministic.
	Clock func() time.Time
}

// now returns the application clock. A nil clock preserves the historical
// time.Now behaviour, so injecting one never changes production semantics.
func (a *App) now() time.Time {
	if a != nil && a.Clock != nil {
		return a.Clock()
	}
	return time.Now()
}

type initializationAnalysisError struct {
	Code           string
	CorrelationID  string
	ValidationType string
	Path           string
	Retryable      bool
}

var (
	ErrActivationAnalysisRequired = errors.New("activation_analysis_required")
	ErrActivationAnalysisInvalid  = errors.New("activation_analysis_invalid")
	ErrActivationAnalysisStale    = errors.New("activation_analysis_stale")
	ErrActivationAnalysisConflict = errors.New("activation_analysis_conflict")
)

func (e *initializationAnalysisError) Error() string { return e.Code }

func (e *initializationAnalysisError) PublicDetails() map[string]any {
	details := map[string]any{}
	if e.CorrelationID != "" {
		details["correlation_id"] = e.CorrelationID
	}
	if e.ValidationType != "" || e.Path != "" {
		details["validation_error"] = map[string]any{"type": e.ValidationType, "path": e.Path}
	}
	details["retryable"] = e.Retryable
	return details
}

// SetRedisClient wires the optional Redis acceleration layers (provider queue
// coordination and trigger notifications). Domain state remains PostgreSQL/
// Temporal-owned when Redis is unavailable.
func (a *App) SetRedisClient(client redis.UniversalClient, processID string) {
	if a == nil {
		return
	}
	a.Redis = client
	if a.Provider != nil {
		a.Provider.SetRedisClient(client, processID)
	}
}

func (a *App) SetWorkflowRuntime(runtime WorkflowRuntime) {
	a.Workflows = runtime
}

func NewApp(repository *PostgresRepository, settingsKey, serviceKey, s3Endpoint, s3Region, s3Access, s3Secret, s3Bucket string, useSSL bool) (*App, error) {
	key, err := decodeSettingsKey(settingsKey)
	if err != nil {
		return nil, err
	}
	host := strings.TrimPrefix(strings.TrimPrefix(s3Endpoint, "http://"), "https://")
	storage, err := minio.New(host, &minio.Options{Creds: credentials.NewStaticV4(s3Access, s3Secret, ""), Secure: useSSL, Region: s3Region})
	if err != nil {
		return nil, fmt.Errorf("create object storage client: %w", err)
	}
	app := &App{
		DB:          repository,
		Provider:    &ProviderClient{DB: repository, SettingsKey: key, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		SettingsKey: key,
		ServiceKey:  serviceKey,
		Storage:     storage,
		S3Bucket:    s3Bucket,
	}
	app.Provider.SetRuntimeSupport(newProviderRuntimeSupport(repository))
	app.Provider.generated = newProviderQueue(providerQueueDefaultConcurrency)
	app.Provider.embedding = newProviderQueue(providerQueueDefaultEmbedding)
	app.SchedulePlanner = providerSchedulePlanner{provider: app.Provider, runner: app}
	app.Schedule = NewScheduleService(repository.Pool(), app.SchedulePlanner, app)
	app.Memory = NewMemoryService(repository.Pool(), app)
	app.Media = NewMediaService(repository.Pool(), storage, s3Bucket, app)
	app.Cognition = NewCognitionService(repository.Pool(), app)
	app.Reflection = NewReflectionService(repository.Pool(), app)
	app.LifeContext = NewLifeContextService(repository.Pool(), app)
	registry, registryErr := NewCapabilityRegistry(builtinCapabilities(app)...)
	if registryErr != nil {
		return nil, registryErr
	}
	app.Capabilities = registry
	app.ContextResolver = NewAppContextResolver(app)
	app.Runtime, err = NewCapabilityRuntime(app.Capabilities, app.ContextResolver)
	if err != nil {
		return nil, err
	}
	return app, nil
}

func randomID(prefix string) string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		digest := sha256.Sum256([]byte(prefix + time.Now().UTC().String()))
		return prefix + hex.EncodeToString(digest[:])[:32]
	}
	return prefix + hex.EncodeToString(bytes)
}

// StableFluctlightID is the activation idempotency key. It is deliberately
// derived from the authenticated owner and request id, never from user input.
func StableFluctlightID(actorID, requestID string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(actorID) + ":" + strings.TrimSpace(requestID)))
	return "fluctlight_" + hex.EncodeToString(digest[:])[:32]
}

func withTransaction(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // safe after a successful commit
	if err := fn(tx); err != nil {
		return err
	}
	if err := fenceLogicalAgentRun(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func jsonBytes(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}

func decodeObject(value []byte) map[string]any {
	result := make(map[string]any)
	_ = jsonvalue.Unmarshal(value, &result)
	return result
}

func stringValue(value any) string {
	if result, ok := value.(string); ok {
		return strings.TrimSpace(result)
	}
	return ""
}

func mapValue(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	return map[string]any{}
}

func arrayValue(value any) []any {
	switch result := value.(type) {
	case []any:
		return result
	case []map[string]any:
		items := make([]any, len(result))
		for index, item := range result {
			items[index] = item
		}
		return items
	case []string:
		items := make([]any, len(result))
		for index, item := range result {
			items[index] = item
		}
		return items
	}
	return []any{}
}

func (a *App) ResolveSession(ctx context.Context, token string) (string, error) {
	return a.DB.ResolveSession(ctx, token)
}

func (a *App) Login(ctx context.Context, password string) (string, string, error) {
	if len(password) < 6 {
		a.authAudit(ctx, "login", "", "failed", "password_invalid")
		return "", "", errors.New("authentication_failed")
	}
	var actorID, encodedHash string
	err := a.DB.Pool().QueryRow(ctx, `SELECT human_actor_id, credential_hash FROM public.owner_accounts LIMIT 1`).Scan(&actorID, &encodedHash)
	if err != nil || !verifyArgon2ID(encodedHash, password) {
		a.authAudit(ctx, "login", actorID, "failed", "authentication_failed")
		return "", "", errors.New("authentication_failed")
	}
	token := randomID("session_")
	sessionID := randomID("session_")
	_, err = a.DB.Pool().Exec(ctx, `INSERT INTO public.auth_sessions (id, token_hash, human_actor_id, expires_at, last_seen_at) VALUES ($1,$2,$3,now()+interval '14 days',now())`, sessionID, digestToken(token), actorID)
	if err != nil {
		a.authAudit(ctx, "login", actorID, "failed", "session_create_failed")
		return "", "", fmt.Errorf("create session: %w", err)
	}
	a.authAudit(ctx, "login", actorID, "success", "")
	return actorID, token, nil
}

func (a *App) SetupAvailable(ctx context.Context) (bool, error) {
	var exists bool
	err := a.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.owner_accounts)`).Scan(&exists)
	return !exists, err
}

func (a *App) Setup(ctx context.Context, setupToken, password string) (string, string, error) {
	if len(password) < 6 {
		return "", "", errors.New("setup_unavailable")
	}
	var ownerExists bool
	if err := a.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.owner_accounts)`).Scan(&ownerExists); err != nil {
		return "", "", err
	}
	if ownerExists {
		return "", "", errors.New("setup_unavailable")
	}
	var tokenID string
	err := a.DB.Pool().QueryRow(ctx, `SELECT id FROM public.owner_setup_tokens WHERE token_hash=$1 AND consumed_at IS NULL AND expires_at>now()`, digestToken(setupToken)).Scan(&tokenID)
	if err != nil {
		return "", "", errors.New("setup_unavailable")
	}
	hash, err := hashArgon2ID(password)
	if err != nil {
		return "", "", err
	}
	actorID := randomID("human_")
	token := randomID("session_")
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE public.owner_accounts IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var ownerCount int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM public.owner_accounts`).Scan(&ownerCount); err != nil {
			return err
		}
		if ownerCount != 0 {
			return errors.New("setup_unavailable")
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.owner_setup_tokens WHERE token_hash=$1 AND consumed_at IS NULL AND expires_at>now() FOR UPDATE`, digestToken(setupToken)).Scan(&tokenID); err != nil {
			return errors.New("setup_unavailable")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.actors (id, actor_type) VALUES ($1,'human')`, actorID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.owner_accounts (human_actor_id, credential_hash, parameters, credential_revision, owner_key) VALUES ($1,$2,'argon2id-default',$3,'owner')`, actorID, hash, randomID("credential_")); err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `UPDATE public.owner_setup_tokens SET consumed_at=now() WHERE id=$1 AND consumed_at IS NULL`, tokenID)
		if err != nil {
			return err
		}
		if command.RowsAffected() != 1 {
			return errors.New("setup_unavailable")
		}
		_, err = tx.Exec(ctx, `INSERT INTO public.auth_sessions (id, token_hash, human_actor_id, expires_at, last_seen_at) VALUES ($1,$2,$3,now()+interval '14 days',now())`, randomID("session_"), digestToken(token), actorID)
		return err
	})
	if err != nil {
		a.authAudit(ctx, "setup", actorID, "failed", "setup_unavailable")
		return "", "", err
	}
	a.authAudit(ctx, "setup", actorID, "success", "")
	return actorID, token, nil
}

func (a *App) authAudit(ctx context.Context, action, actorID, result, details string) {
	if a == nil || a.DB == nil {
		return
	}
	_, _ = a.DB.Pool().Exec(ctx, `INSERT INTO public.auth_audit_log(id,action,actor_id,result,details) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO NOTHING`, randomID("auth_audit_"), action, nullableString(actorID), result, details)
}

const initializationResponseShapeInstruction = `Canonical JSON shape: {"schema_version":2,"core_persona":{"schema_version":1,"identity":{"name":"","nickname":null,"gender":null,"age":null,"occupation":null,"height":null,"height_cm":null,"blood_type":null,"birthplace":null,"residence":null,"timezone":null,"birthday":null,"background":null,"background_story":null,"biography":null,"core_values":[],"worldview":null,"notes":null},"personality":{"openness":null,"conscientiousness":null,"extraversion":null,"agreeableness":null,"neuroticism":null,"curiosity":null,"independence":null,"patience":null,"empathy":null,"assertiveness":null,"humor":null,"sociability":null,"risk_tolerance":null},"behavioral_policy":{"response_style":null,"message_length":null,"emoji_frequency":null,"punctuation_style":null,"humor_style":null,"sarcasm_tendency":null,"directness":null,"initiative":null,"topic_initiation":null,"silence_tolerance":null,"response_delay":null,"emotional_expression":null,"conflict_style":null,"refusal_style":null,"intimacy_expression":null},"life_profile":{"appearance":{"description":null,"physical_features":{"hair_length":null,"hair_color":null},"hair_style":null,"injuries":[],"daily_outfit_preferences":[],"style_preferences":{},"wardrobe_items":[{"category":"","slot":"","description":"","ownership":"owned|borrowed|unknown","available":true,"currently_worn":false}]},"social_background":{},"preferences":{},"life_habits":[],"recurring_commitments":[],"relationship_seeds":[],"character_constraints":[],"media_preferences":{}},"personality_system":{"mode":"single|multiple","profiles":[{"id":"stable_id","name":"","identity":{},"personality":{},"behavioral_policy":{},"emotional_state":{},"voice":{},"body_language":{},"behavior_state_machine":{},"behavior_loops":{},"scenario_behavior":{},"secrets":{},"intimacy_progression":{},"output_preferences":{},"fears":[],"stable_motivations":[],"extensions":{}}],"active_profile_id":"default","switching":{"rules":[{"id":"stable_rule_id","kind":"persistent_deterministic|persistent_semantic","condition":"","schedule":{"start":"HH:MM","end":"HH:MM"},"source_profile_id":"stable_profile_id","target_profile_id":"stable_profile_id","priority":0,"enabled":true}]},"forced_activation":{},"takeover_rules":[{"id":"stable_rule_id","kind":"turn_takeover","version":"turn-takeover.v1","condition":"","target_profile_id":"stable_profile_id","source_profile_id":"stable_profile_id","priority":0,"cooldown_seconds":0,"enabled":true,"evidence_refs":[],"extensions":{}}],"influence":{},"core_relationship":null,"core_conflict":null,"conflict_resolution":{},"integration":{},"behavior_state_machine":{},"extensions":{}},"extensions":{}},"developing_self":{"claims":[]},"initial_relationships":[],"initial_goals":[],"initial_intentions":[],"actor_user":{"background":{}},"extensions":{}}. Separate concrete finite wishes into initial_goals once and relationship feelings into initial_relationships; profile stable_motivations are values, preferences and enduring motives, never repeatable action instructions. Preserve the original source independently. Use these canonical keys; never replace them with actor_self, personas, goals, or another custom root. For the listed core_persona.personality and core_persona.behavioral_policy fields, return values supported by the description; unknown fields may be omitted or null. Personality dimensions and behavioral_policy emoji_frequency, sarcasm_tendency, directness, initiative, topic_initiation, silence_tolerance, and emotional_expression are JSON numbers from 0 to 1. response_delay is a nonnegative number of seconds; message_length is short, medium, or long. response_style, punctuation_style, humor_style, conflict_style, refusal_style, and intimacy_expression are descriptive strings. Do not manufacture numeric values from unrelated facts. Put source-supported appearance details such as hair, eyes, and body_type in core_persona.life_profile.appearance. When the description includes appearance, preserve its wording in core_persona.life_profile.appearance.description even when individual physical features are also provided. Put family, upbringing, education, work and other social context in social_background, and explicit likes and dislikes in preferences, using descriptive object entries; preserve habits and routines in life_habits and recurring_commitments. Leave any unsupported detail unknown. actor_user.background is an optional owner-approved human background input, distinct from core_persona (the Fluctlight). Allowed keys: name, occupation, background, location_scope, location, timezone, relationship_distance, meeting_confirmed, interests, preferences, full_name, age, gender, personality, habits, relationship_description, shared_information, wants_you_to_know, rules. Emit only explicitly supplied human facts; missing fields are not assertions and null means unknown. Never infer a human location/timezone from the character, device or server. Every actor_user.background field except meeting_confirmed must be a non-empty string of at most 1024 characters or null, including interests, preferences, habits, rules, and shared_information; never emit arrays, objects, or empty strings for those fields. Omit unspecified background fields or use null. meeting_confirmed is boolean or null; timezone must be explicitly supplied IANA or null. For every executable takeover declaration, emit an explicit stable id, kind=turn_takeover, version=turn-takeover.v1, non-empty condition, and target_profile_id that exactly matches a declared profile id. source_profile_id is optional but, when present, must also exactly match a declared profile id. Keep the original forced_activation prose verbatim as migration evidence; a profile display name or a profile mention in condition text cannot substitute for target_profile_id.`

const InitializationDescriptionMaxBytes = 60000

const initializationSemanticCoverageInstruction = `Extract every explicit or directly supported semantic unit from the character card; omission is allowed only when the source is silent. Preserve descriptive prose alongside any derived numeric value. Identity vocabulary: name, nickname, gender, age, occupation, height/height_cm, blood_type, birthplace, residence, timezone, birthday, background_story, biography, core_values, worldview, notes. Life profile vocabulary: long appearance description, current physical_features.hair_length and hair_color, temporary hair_style, existing injuries, daily_outfit_preferences, style_preferences, explicitly held or currently worn wardrobe_items, social background, likes/dislikes/preferences, habits, fixed routines, recurring commitments, character constraints, and media_preferences for moments/selfies/artwork with frequencies and triggers. A preferred hairstyle is a preference, not current hair length. Only explicitly held clothes enter wardrobe_items; a currently worn item with unspecified ownership uses ownership=unknown, and liking or wanting an item never means it is held. Set currently_worn only when the source explicitly says it is worn now; never invent a purchase or ownership source. Initial social relationships may target actor_user only. When the source explicitly defines that relationship, every initial_relationships item must include target_actor_id:"actor_user" and may include profile_id, role, metrics, trend, summary, emotional_association, and evidence_refs; when the source defines no relationship, return an empty array instead of inventing one. Distinct multi-personality cards must preserve personality_system.core_relationship, core_conflict, profiles, switching, forced_activation as original migration evidence, and takeover_rules as the typed executable mechanism, including trigger conditions, per-profile temperament, speech style, body language, behavior loops/habits, cross-profile influence, conflict resolution, integration/fusion, shared memory policy, special rituals/sensitivities/boundaries, and output preferences. Every executable takeover_rules item must include id, kind=turn_takeover, version=turn-takeover.v1, condition, and target_profile_id. target_profile_id and optional source_profile_id must be stable ids from profiles; profile names and names mentioned in condition prose are migration evidence only and cannot authorize a target. Preserve forced_activation prose verbatim even when a typed migration rule is also emitted. Persistent switching.rules are typed by trigger: a time window (for example 18:00-08:00 or "every evening from 9") is kind=persistent_deterministic with schedule.start and schedule.end as 24-hour HH:MM in the character timezone, evaluated by the runtime clock; entering a place or scene, or an atmosphere of the conversation, is kind=persistent_semantic with that situation as condition. A condition that mixes a time window with a scene becomes two rules with distinct ids (one deterministic, one semantic) and the same target_profile_id; never put a clock window only in semantic condition text. Per-turn forced takeovers remain takeover_rules. For every profile, repeated actions, rituals, checks, and habits belong in that profile's behavior_loops.loops with the source wording preserved; do not leave behavior_loops empty while moving those habits only to profile or root extensions. Temporary context-specific reactions belong in scenario_behavior instead. Classify multiple only with explicit distinct profiles plus stable differentiation, switching/takeover evidence, or cross-profile relations; situational contrast, mood changes, hidden facets, and work/private behavior remain one complex single personality. Unknown meaningful semantics go to a bounded namespaced extensions key. Never invent unsupported blood type, birthplace, trauma, relationship, life event, or additional profile. Values derived from prose must keep an adjacent descriptive basis in the owning object or extensions.`

const initializationMediaOwnershipInstruction = `Global or card-level media frequencies and triggers must be preserved in core_persona.life_profile.media_preferences. When the source differentiates media behavior by profile, also preserve those distinctions in each profile's output_preferences; profile-specific values do not justify leaving the global media_preferences object empty.`

const initializationPersonalitySystemOwnershipInstruction = `Within personality_system, core_relationship must preserve how distinct profiles coexist, share memory, collaborate, and affect one another; core_conflict must preserve their long-term disagreement or tension. Do not place a conflict summary in core_relationship, and do not leave source-defined relationship/shared-memory semantics only in influence or extensions. If the source defines fusion or integration, preserve a named limited-fusion state in integration.stage, shared-memory rules in integration.shared_memory_policy, and milestones or restrictions in integration.milestones or extensions; do not leave integration empty merely because the profiles remain distinct.`

const initializationProfileVoiceOwnershipInstruction = `For each profile, preserve source-defined speaking style, characteristic wording, rhythm, and response pattern in voice.tone and voice.speech_patterns; derived numeric speed or volume cannot replace that descriptive wording. A repeated physical habit must remain in behavior_loops.loops even when it is also represented as a body_language gesture.`

const initializationConstraintOwnershipInstruction = `Preserve every explicit always/never rule, professional-impersonation prohibition, fact-invention prohibition, sensory boundary, and fixed behavioral constraint as a separate entry in core_persona.life_profile.character_constraints. Do not collapse several source-defined constraints into one generic safety summary or omit a constraint merely because another boundary was preserved.`

const initializationNameOwnershipInstruction = `Preserve the Owner's explicitly supplied complete character name verbatim in core_persona.identity.name, including all prefixes, hyphens, and other name punctuation. For example, FT-林夏 is the complete name, not name=林夏 with nickname=FT-林夏. Never split or strip a name's prefix or hyphenated parts. Use nickname only for a separately supplied nickname; names of the Owner, other people, or personality profiles do not replace the character's name.`

const initializationArrayInstruction = `Follow the array field reference below: each array field must be a JSON array, each item must have the stated type and required fields, and [] means no supported items. Paths containing [] describe fields inside each array item. A field marked "object or array" may use either of those shapes. Free JSON values may retain source-supported prose, numbers, booleans, objects, or null; do not turn ordinary life facts into relationship objects. Both core_persona.life_profile.relationship_seeds and initial_relationships contain only relationship objects with target_actor_id:"actor_user" for an explicitly described relationship with the Owner. Optional relationship fields include profile_id, role (string or object), metrics (object), trend and summary (strings), and evidence_refs (string array). Prefer initial_relationships; do not duplicate the same relation in both arrays. If no relationship with the Owner is stated, use [] for both. Goals are objects with description; intentions are objects with action and may reference an existing goal using its zero-based goal_index. Profiles and executable takeover rules need explicit unique identifiers, and rule references must match declared profiles; do not invent extra personalities or conditions. Wardrobe entries represent explicitly held items and include category, slot, description, ownership, available and currently_worn. Preserve source wording and leave unsupported arrays empty rather than inventing details.`

func (a *App) AnalyzeDescription(ctx context.Context, actorID, description string) (map[string]any, error) {
	if strings.TrimSpace(actorID) == "" {
		return nil, ErrUnauthorized
	}
	if !validInitializationDescription(description) {
		return nil, errors.New("description_invalid")
	}
	analysisStartedAt := time.Now().UTC()
	correlationID := initializationAnalysisCorrelation()

	var prepared map[string]any
	if standardJSON, isJSON := parseStandardPersonaJSON(description); isJSON {
		var prepErr error
		prepared, prepErr = prepareInitializationResponse(standardJSON)
		if prepErr != nil {
			failure := initializationErrorWithCorrelation(prepErr, correlationID)
			details := failure.PublicDetails()
			validation := mapValue(details["validation_error"])
			slog.Default().Warn("Go Core standard json initialization rejected", "code", failure.Code, "correlation_id", correlationID, "validation_type", validation["type"], "path", validation["path"])
			return nil, failure
		}
	} else {
		providerCtx := WithProviderCorrelation(WithProviderScenario(ctx, "initialization"), correlationID)
		result, err := a.RunInitializationTask(providerCtx, InitializationTaskInput{Description: description})
		if err != nil {
			failure := &initializationAnalysisError{Code: initializationProviderErrorCode(err), CorrelationID: correlationID, ValidationType: "provider", Path: "provider_response", Retryable: true}
			slog.Default().Warn("Go Core initialization analysis failed",
				"code", failure.Code,
				"correlation_id", correlationID,
				"validation_type", failure.ValidationType,
				"path", failure.Path,
				"provider_error_code", initializationProviderCauseCode(err),
				"retryable", failure.Retryable,
				"error_type", fmt.Sprintf("%T", err),
				"safe_cause", boundedLifecycleCause(err.Error()),
			)
			return nil, failure
		}
		var prepErr error
		prepared, prepErr = prepareAnalyzedInitializationResponse(description, result)
		if prepErr != nil {
			failure := initializationErrorWithCorrelation(prepErr, correlationID)
			details := failure.PublicDetails()
			validation := mapValue(details["validation_error"])
			slog.Default().Warn("Go Core initialization analysis rejected", "code", failure.Code, "correlation_id", correlationID, "validation_type", validation["type"], "path", validation["path"])
			return nil, failure
		}
	}

	reviewInitialWornSlots(prepared)
	a.screenInitialGoals(ctx, correlationID, prepared)
	analysisID, err := a.persistInitializationAnalysisSource(ctx, actorID, description, correlationID, analysisStartedAt, prepared)
	if err != nil {
		failure := &initializationAnalysisError{Code: "initialization_source_persistence_failed", CorrelationID: correlationID, ValidationType: "persistence", Path: "initialization_source", Retryable: true}
		slog.Default().Warn("Go Core initialization source persistence failed", "code", failure.Code, "correlation_id", correlationID, "validation_type", failure.ValidationType, "path", failure.Path, "error_type", fmt.Sprintf("%T", err))
		return nil, failure
	}
	response := cloneMap(prepared)
	response["analysis_id"] = analysisID
	response["correlation_id"] = correlationID
	return response, nil
}

func parseStandardPersonaJSON(description string) (map[string]any, bool) {
	trimmed := strings.TrimSpace(description)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil, false
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(trimmed), &data); err != nil || data == nil {
		return nil, false
	}
	if rawCore, hasCore := data["core_persona"]; hasCore {
		if coreMap, ok := rawCore.(map[string]any); ok && len(coreMap) > 0 {
			clean := cloneMap(data)
			delete(clean, "analysis_id")
			delete(clean, "correlation_id")
			delete(clean, "id")
			delete(clean, "provenance")
			delete(clean, "status")
			delete(clean, "current_revision")
			delete(clean, "created_at")
			delete(clean, "updated_at")
			return clean, true
		}
	}
	if _, hasIdentity := data["identity"]; hasIdentity {
		for _, key := range []string{"personality_system", "life_profile", "personality", "behavioral_policy", "initial_goals", "initial_intentions", "initial_relationships", "goals", "intentions", "relationships"} {
			if _, ok := data[key]; ok {
				return wrapStandalonePersonaJSON(data), true
			}
		}
	}
	return nil, false
}

func wrapStandalonePersonaJSON(data map[string]any) map[string]any {
	clean := cloneMap(data)
	delete(clean, "analysis_id")
	delete(clean, "correlation_id")
	delete(clean, "id")
	delete(clean, "provenance")
	delete(clean, "status")
	delete(clean, "current_revision")
	delete(clean, "created_at")
	delete(clean, "updated_at")
	wrapped := map[string]any{
		"schema_version": 2,
	}
	for _, key := range []string{"schema_version", "developing_self", "initial_goals", "initial_intentions", "initial_relationships", "goals", "intentions", "relationships", "relationship_seeds", "actor_user", "extensions"} {
		if val, exists := clean[key]; exists {
			wrapped[key] = val
			delete(clean, key)
		}
	}
	wrapped["core_persona"] = clean
	return wrapped
}

func (a *App) ImportInitializationJSON(ctx context.Context, actorID string, rawJSON map[string]any) (map[string]any, error) {
	bytes, err := json.Marshal(rawJSON)
	if err != nil {
		return nil, errors.New("initialization_persona_invalid")
	}
	return a.AnalyzeDescription(ctx, actorID, string(bytes))
}

func validInitializationDescription(description string) bool {
	return strings.TrimSpace(description) != "" && len([]byte(description)) <= InitializationDescriptionMaxBytes
}

func initializationAnalysisMessages(description string) []map[string]any {
	return []map[string]any{
		{"role": "system", "content": "Analyze the Owner's description as a structured persona analyst. Do not roleplay as actor_self, simulate a conversation, choose a current dominant personality, action, or reply. Return one exhaustive JSON object without markdown. Current State is server-owned and must not be returned. Developing Self claims need category and claim. Goals need description; intentions need action and may reference a zero-based goal_index. " + initializationSemanticCoverageInstruction + " " + initializationMediaOwnershipInstruction + " " + initializationPersonalitySystemOwnershipInstruction + " " + initializationProfileVoiceOwnershipInstruction + " " + initializationConstraintOwnershipInstruction + " " + initializationNameOwnershipInstruction + " " + initializationResponseShapeInstruction + " " + initializationArrayInstruction + " Array field reference: " + jsonString(initializationArraySchemaGuide())},
		{"role": "system", "content": "Canonical visual appearance contract: if the description specifies a chest cup, put only the normalized label A/B/C/D in exactly core_persona.life_profile.appearance.chest_cup (example: {\"life_profile\":{\"appearance\":{\"chest_cup\":\"A\"}}}). Do not put cup labels in identity.body_type, identity.build, identity.chest, life_profile.physical_traits, or free-form visible_text. For male or non-applicable bodies, omit chest_cup; the renderer will mark it not_applicable. Keep other appearance fields under life_profile.appearance."},
		{"role": "user", "content": description},
	}
}

func (a *App) persistInitializationAnalysisSource(ctx context.Context, ownerActorID, description, correlationID string, analysisStartedAt time.Time, prepared map[string]any) (string, error) {
	if a == nil || a.DB == nil || strings.TrimSpace(ownerActorID) == "" || strings.TrimSpace(description) == "" || strings.TrimSpace(correlationID) == "" || analysisStartedAt.IsZero() {
		return "", errors.New("initialization_source_invalid")
	}
	var endpointID, modelID *string
	err := a.DB.Pool().QueryRow(ctx, `SELECT endpoint_id,model_id FROM public.diagnostic_model_runs WHERE correlation_id=$1 ORDER BY created_at DESC LIMIT 1`, correlationID).Scan(&endpointID, &modelID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	sourceID := "initialization_source_" + stableDigest(correlationID)
	err = withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if err := lockInitializationOwnerTx(ctx, tx, ownerActorID); err != nil {
			return err
		}
		classification := firstString(mapValue(mapValue(prepared["core_persona"])["personality_system"])["mode"], "unknown")
		classificationEvidence := map[string]any{"basis": "structured_projection", "profile_count": len(arrayValue(mapValue(mapValue(prepared["core_persona"])["personality_system"])["profiles"]))}
		if source, ok := ctx.Value(initializationTemplateSourceKey{}).(map[string]any); ok {
			classificationEvidence["template_source"] = source
		}
		sourceDigest := stableDigest(description)
		projectionDigest := stableDigest(jsonString(prepared))
		command, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_initialization_sources(id,owner_actor_id,correlation_id,source_text,source_digest,provider_endpoint_id,model_id,prompt_version,schema_version,classification,classification_evidence,field_derivations,coverage,structured_projection,projection_digest,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT(correlation_id) DO NOTHING`, sourceID, ownerActorID, correlationID, description, sourceDigest, endpointID, modelID, providerPromptVersion("initialization"), providerSchemaVersion("initialization"), classification, jsonBytes(classificationEvidence), jsonBytes(map[string]any{"status": "not_reported_by_provider"}), jsonBytes(map[string]any{"extracted_semantic_units": initializationSemanticUnitCount(prepared)}), jsonBytes(prepared), projectionDigest, analysisStartedAt)
		if err != nil {
			return err
		}
		if command.RowsAffected() == 1 {
			return nil
		}
		var existingID, existingOwnerActorID, existingSourceDigest, existingProjectionDigest string
		if err := tx.QueryRow(ctx, `SELECT id,owner_actor_id,source_digest,projection_digest FROM public.fluctlight_initialization_sources WHERE correlation_id=$1 FOR UPDATE`, correlationID).Scan(&existingID, &existingOwnerActorID, &existingSourceDigest, &existingProjectionDigest); err != nil {
			return err
		}
		if existingID != sourceID || existingOwnerActorID != ownerActorID || existingSourceDigest != sourceDigest || existingProjectionDigest != projectionDigest {
			return errors.New("initialization_source_identity_conflict")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return sourceID, nil
}

func initializationProviderErrorCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "initialization_provider_timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "initialization_provider_cancelled"
	}
	if code := initializationStructuredCause(err); code != "" {
		return code
	}
	code := strings.TrimSpace(err.Error())
	if safeInitializationErrorCode(code) {
		return code
	}
	if strings.Contains(strings.ToLower(code), "role") {
		return "initialization_role_unconfigured"
	}
	return "initialization_provider_unavailable"
}

func initializationProviderCauseCode(err error) string {
	code := strings.TrimSpace(err.Error())
	if safeInitializationErrorCode(code) {
		return code
	}
	return providerRunErrorCode(err)
}

func safeInitializationErrorCode(code string) bool {
	if len(code) == 0 || len(code) > 128 || !strings.Contains(code, "_") {
		return false
	}
	for _, character := range code {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
			return false
		}
	}
	for _, prefix := range []string{"initialization_", "provider_", "prompt_", "structured_"} {
		if strings.HasPrefix(code, prefix) {
			return true
		}
	}
	return false
}

func initializationErrorWithCorrelation(err error, correlationID string) *initializationAnalysisError {
	var failure *initializationAnalysisError
	if errors.As(err, &failure) {
		copy := *failure
		copy.CorrelationID = correlationID
		return &copy
	}
	return &initializationAnalysisError{Code: "initialization_persona_invalid", CorrelationID: correlationID, ValidationType: "semantic_invalid", Path: "initialization"}
}

func initializationAnalysisCorrelation() string {
	return randomID("initialization-analysis:")
}

func prepareInitializationResponse(value map[string]any) (map[string]any, error) {
	if initializationSemanticUnitCount(value) == 0 {
		return nil, &initializationAnalysisError{Code: "initialization_response_semantic_empty", ValidationType: "semantic_empty", Path: "provider_response", Retryable: true}
	}
	result := normalizeInitializationResponse(recoverInitializationContainers(value))
	normalizeFoundationCollections(result)
	// Grouped Provider collections are converted after the first alias pass.
	// Re-run candidate normalization so every persisted Intention has one real
	// Goal reference, and discard optional orphan candidates instead of letting
	// activation fail inside the transaction.
	normalizeInitializationAliases(result)
	recoverInitializationProfiles(result)
	normalizeVisualIdentityFoundation(mapValue(result["core_persona"]))
	if !hasInitializationEnvelope(result) || !validInitialization(result) {
		validationType, path := initializationValidationDiagnostic(result)
		return nil, &initializationAnalysisError{Code: "initialization_persona_invalid", ValidationType: validationType, Path: path}
	}
	return result, nil
}

func initializationSemanticUnitCount(value any) int {
	switch typed := value.(type) {
	case map[string]any:
		count := 0
		for key, child := range typed {
			if key == "schema_version" || key == "active_profile_id" || key == "mode" {
				continue
			}
			count += initializationSemanticUnitCount(child)
		}
		return count
	case []any:
		count := 0
		for _, child := range typed {
			count += initializationSemanticUnitCount(child)
		}
		return count
	case string:
		if strings.TrimSpace(typed) != "" {
			return 1
		}
	case nil:
		return 0
	default:
		return 1
	}
	return 0
}

func initializationValidationDiagnostic(value map[string]any) (string, string) {
	if actorUser, exists := value["actor_user"]; exists && validateActorUserSettings(actorUser) != nil {
		return "value_invalid", "actor_user.background"
	}
	if !isObjectValue(value["core_persona"]) {
		return "type_invalid", "core_persona"
	}
	persona := mapValue(value["core_persona"])
	for _, key := range []string{"identity", "personality", "behavioral_policy", "life_profile", "personality_system"} {
		if !isObjectValue(persona[key]) {
			return "type_invalid", "core_persona." + key
		}
	}
	if timezone := stringValue(mapValue(persona["identity"])["timezone"]); timezone != "" {
		if _, err := time.LoadLocation(canonicalTimezone(timezone)); err != nil {
			return "value_invalid", "core_persona.identity.timezone"
		}
	}
	system := mapValue(persona["personality_system"])
	if mode := stringValue(system["mode"]); mode != "single" && mode != "multiple" {
		return "value_invalid", "core_persona.personality_system.mode"
	}
	profiles, ok := system["profiles"].([]any)
	if !ok {
		return "type_invalid", "core_persona.personality_system.profiles"
	}
	mode := stringValue(system["mode"])
	if mode == "multiple" && len(profiles) < 2 {
		return "profile_cardinality_invalid", "core_persona.personality_system.profiles"
	}
	if mode == "single" && len(profiles) > 1 {
		return "profile_cardinality_invalid", "core_persona.personality_system.profiles"
	}
	seen := map[string]struct{}{}
	for index, raw := range profiles {
		profile := mapValue(raw)
		id := stringValue(profile["id"])
		path := fmt.Sprintf("core_persona.personality_system.profiles[%d].id", index)
		if id == "" {
			return "required_value_missing", path
		}
		if _, exists := seen[id]; exists {
			return "duplicate_identity", path
		}
		seen[id] = struct{}{}
	}
	if active := stringValue(system["active_profile_id"]); active != "" && active != "default" {
		if _, exists := seen[active]; !exists {
			return "reference_invalid", "core_persona.personality_system.active_profile_id"
		}
	}
	if validationType, path, ok := initializationTakeoverValidationDiagnostic(system["takeover_rules"], seen); !ok {
		return validationType, path
	}
	for _, key := range []string{"initial_goals", "initial_intentions", "initial_relationships"} {
		if _, ok := value[key].([]any); !ok {
			return "type_invalid", key
		}
	}
	if validationType, path, ok := initializationRelationshipValidationDiagnostic(value); !ok {
		return validationType, path
	}
	for index, raw := range arrayValue(value["initial_goals"]) {
		goal := mapValue(raw)
		if stringValue(goal["description"]) == "" {
			return "required_value_missing", fmt.Sprintf("initial_goals[%d].description", index)
		}
	}
	for index, raw := range arrayValue(value["initial_intentions"]) {
		intention := mapValue(raw)
		if stringValue(intention["action"]) == "" {
			return "required_value_missing", fmt.Sprintf("initial_intentions[%d].action", index)
		}
		if rawGoal, exists := intention["goal_index"]; exists {
			goalIndex := intValue(rawGoal)
			if goalIndex < 0 || goalIndex >= len(arrayValue(value["initial_goals"])) {
				return "reference_invalid", fmt.Sprintf("initial_intentions[%d].goal_index", index)
			}
		}
	}
	for index, raw := range arrayValue(value["initial_relationships"]) {
		relationship := mapValue(raw)
		if stringValue(relationship["target_actor_id"]) == "" {
			return "required_value_missing", fmt.Sprintf("initial_relationships[%d].target_actor_id", index)
		}
		if _, err := normalizeRelationshipRole(relationship["role"]); err != nil {
			return "value_invalid", fmt.Sprintf("initial_relationships[%d].role", index)
		}
		if _, err := validateRelationshipMetrics(relationship["metrics"]); err != nil {
			return "value_invalid", fmt.Sprintf("initial_relationships[%d].metrics", index)
		}
	}
	return "semantic_invalid", "initialization"
}

// validInitializationTakeoverRules enforces the typed migration contract at
// the initialization boundary. Runtime normalization has the same fail-closed
// rule, but rejecting malformed Provider output here gives the owner a precise
// validation path instead of allowing an unusable declaration into persisted
// Core Persona data.
func validInitializationTakeoverRules(raw any, declaredProfiles map[string]struct{}) bool {
	_, _, ok := initializationTakeoverValidationDiagnostic(raw, declaredProfiles)
	return ok
}

func initializationTakeoverValidationDiagnostic(raw any, declaredProfiles map[string]struct{}) (string, string, bool) {
	rules, ok := raw.([]any)
	if !ok {
		return "type_invalid", "core_persona.personality_system.takeover_rules", false
	}
	seenRuleIDs := map[string]struct{}{}
	for index, rawRule := range rules {
		rule := mapValue(rawRule)
		path := fmt.Sprintf("core_persona.personality_system.takeover_rules[%d]", index)
		if len(rule) == 0 {
			return "type_invalid", path, false
		}
		id := strings.TrimSpace(stringValue(rule["id"]))
		if id == "" {
			return "required_value_missing", path + ".id", false
		}
		if _, exists := seenRuleIDs[id]; exists {
			return "duplicate_identity", path + ".id", false
		}
		seenRuleIDs[id] = struct{}{}
		if stringValue(rule["kind"]) != "turn_takeover" {
			return "value_invalid", path + ".kind", false
		}
		if stringValue(rule["version"]) != "turn-takeover.v1" {
			return "value_invalid", path + ".version", false
		}
		if strings.TrimSpace(stringValue(rule["condition"])) == "" {
			return "required_value_missing", path + ".condition", false
		}
		target := strings.TrimSpace(stringValue(rule["target_profile_id"]))
		if target == "" {
			return "required_value_missing", path + ".target_profile_id", false
		}
		if _, exists := declaredProfiles[target]; !exists {
			return "reference_invalid", path + ".target_profile_id", false
		}
		if source, present := rule["source_profile_id"]; present && source != nil {
			sourceID := strings.TrimSpace(stringValue(source))
			if sourceID == "" {
				return "value_invalid", path + ".source_profile_id", false
			}
			if _, exists := declaredProfiles[sourceID]; !exists {
				return "reference_invalid", path + ".source_profile_id", false
			}
		}
		if enabled, present := rule["enabled"]; present {
			if _, ok := enabled.(bool); !ok {
				return "value_invalid", path + ".enabled", false
			}
		}
	}
	return "", "", true
}

func hasInitializationEnvelope(value map[string]any) bool {
	if value == nil {
		return false
	}
	if _, ok := numberFloat(value["schema_version"]); !ok || !isObjectValue(value["core_persona"]) || !isObjectValue(value["developing_self"]) || !isObjectValue(value["extensions"]) {
		return false
	}
	for _, key := range []string{"initial_relationships", "initial_goals", "initial_intentions"} {
		if _, ok := value[key].([]any); !ok {
			return false
		}
	}
	return true
}

func validInitialization(value map[string]any) bool {
	if actorUser, exists := value["actor_user"]; exists && validateActorUserSettings(actorUser) != nil {
		return false
	}
	if _, ok := numberFloat(value["schema_version"]); !ok {
		return false
	}
	for key := range value {
		if _, ok := map[string]struct{}{"schema_version": {}, "core_persona": {}, "developing_self": {}, "initial_goals": {}, "initial_intentions": {}, "initial_relationships": {}, "actor_user": {}, "extensions": {}}[key]; !ok {
			return false
		}
	}
	if extensions, ok := value["extensions"]; ok && !isObjectValue(extensions) {
		return false
	}
	corePersona, ok := value["core_persona"].(map[string]any)
	if !ok || len(corePersona) == 0 {
		return false
	}
	for _, key := range []string{"identity", "personality", "behavioral_policy", "life_profile"} {
		if child, ok := corePersona[key].(map[string]any); !ok || len(child) == 0 {
			return false
		}
	}
	if !hasInitializationKeys(mapValue(corePersona["identity"]), []string{"name", "nickname", "age", "gender", "occupation", "height", "height_cm", "blood_type", "birthplace", "residence", "timezone", "birthday", "background", "biography", "background_story", "core_values", "worldview", "notes"}) ||
		!hasInitializationKeys(mapValue(corePersona["personality"]), []string{"openness", "conscientiousness", "extraversion", "agreeableness", "neuroticism", "curiosity", "independence", "patience", "empathy", "assertiveness", "humor", "sociability", "risk_tolerance", "update_policy"}) ||
		!hasInitializationKeys(mapValue(corePersona["behavioral_policy"]), []string{"response_style", "message_length", "emoji_frequency", "punctuation_style", "humor_style", "sarcasm_tendency", "directness", "initiative", "topic_initiation", "silence_tolerance", "response_delay", "emotional_expression", "conflict_style", "refusal_style", "intimacy_expression"}) ||
		!hasInitializationKeys(mapValue(corePersona["life_profile"]), []string{"appearance", "social_background", "preferences", "life_habits", "recurring_commitments", "relationship_seeds", "character_constraints", "media_preferences"}) {
		return false
	}
	if _, ok := numberFloat(corePersona["schema_version"]); !ok {
		return false
	}
	for key := range corePersona {
		if _, ok := map[string]struct{}{"schema_version": {}, "identity": {}, "personality": {}, "behavioral_policy": {}, "life_profile": {}, "personality_system": {}, "extensions": {}}[key]; !ok {
			return false
		}
	}
	if timezone := stringValue(mapValue(corePersona["identity"])["timezone"]); timezone != "" {
		if _, err := time.LoadLocation(canonicalTimezone(timezone)); err != nil {
			return false
		}
	}
	system, ok := corePersona["personality_system"].(map[string]any)
	if !ok || len(system) == 0 {
		return false
	}
	if mode := stringValue(system["mode"]); mode != "single" && mode != "multiple" {
		return false
	}
	if !hasInitializationKeys(system, []string{"mode", "profiles", "active_profile_id", "switching", "influence", "conflict_resolution", "integration", "behavior_state_machine", "core_relationship", "core_conflict", "forced_activation", "takeover_rules", "extensions"}) {
		return false
	}
	if strings.TrimSpace(stringValue(system["active_profile_id"])) == "" {
		return false
	}
	profiles, ok := system["profiles"].([]any)
	if !ok {
		return false
	}
	mode := stringValue(system["mode"])
	if (mode == "multiple" && len(profiles) < 2) || (mode == "single" && len(profiles) > 1) {
		return false
	}
	seenProfiles := map[string]struct{}{}
	for _, raw := range profiles {
		profile := mapValue(raw)
		profileID := strings.TrimSpace(stringValue(profile["id"]))
		if profileID == "" {
			return false
		}
		if _, exists := seenProfiles[profileID]; exists {
			return false
		}
		seenProfiles[profileID] = struct{}{}
		for _, field := range personalityProfileFieldNames() {
			if _, ok := profile[field]; !ok {
				return false
			}
		}
	}
	if active := stringValue(system["active_profile_id"]); active != "default" {
		if _, exists := seenProfiles[active]; !exists {
			return false
		}
	}
	if !validInitializationTakeoverRules(system["takeover_rules"], seenProfiles) {
		return false
	}
	developingSelf, ok := value["developing_self"].(map[string]any)
	if !ok {
		return false
	}
	claims, ok := developingSelf["claims"].([]any)
	if !ok {
		return false
	}
	for _, raw := range claims {
		claim := mapValue(raw)
		for key := range claim {
			if _, ok := map[string]struct{}{"category": {}, "claim": {}, "value": {}, "confidence": {}, "evidence_refs": {}, "provenance": {}, "status": {}}[key]; !ok {
				return false
			}
		}
		if len(claim) == 0 || stringValue(claim["category"]) == "" || strings.TrimSpace(stringValue(claim["claim"])) == "" || claim["value"] == nil {
			return false
		}
		if confidence, ok := numberFloat(claim["confidence"]); !ok || confidence < 0 || confidence > 1 {
			return false
		}
		if !validateDevelopingSelfCategory(stringValue(claim["category"])) {
			return false
		}
		if provenance := mapValue(claim["provenance"]); stringValue(provenance["source"]) == "" {
			return false
		}
		refs, refsPresent := claim["evidence_refs"]
		if !refsPresent {
			return false
		}
		refValues, ok := refs.([]any)
		if !ok {
			return false
		}
		if len(refValues) > 0 {
			for _, ref := range refValues {
				if strings.TrimSpace(stringValue(ref)) == "" {
					return false
				}
			}
		}
	}
	for _, key := range []string{"initial_goals", "initial_intentions", "initial_relationships"} {
		if raw, exists := value[key]; exists && raw != nil {
			items, ok := raw.([]any)
			if !ok {
				return false
			}
			for index, entry := range items {
				item := mapValue(entry)
				if len(item) == 0 {
					return false
				}
				if key == "initial_goals" {
					if strings.TrimSpace(stringValue(item["description"])) == "" {
						return false
					}
					for _, field := range []string{"importance", "urgency"} {
						if rawValue, present := item[field]; present {
							value, ok := numberFloat(rawValue)
							if !ok || value < 0 || value > 1 {
								return false
							}
						}
					}
				} else if key == "initial_intentions" {
					if strings.TrimSpace(stringValue(item["action"])) == "" {
						return false
					}
					if rawGoal, present := item["goal_index"]; present {
						goalIndex := intValue(rawGoal)
						if goalIndex < 0 || goalIndex >= len(arrayValue(value["initial_goals"])) {
							return false
						}
					} else if index >= len(arrayValue(value["initial_goals"])) && len(arrayValue(value["initial_goals"])) > 0 {
						return false
					}
				}
			}
		}
	}
	if _, _, ok := initializationRelationshipValidationDiagnostic(value); !ok {
		return false
	}
	for _, raw := range arrayValue(value["initial_relationships"]) {
		item := mapValue(raw)
		if strings.TrimSpace(stringValue(item["target_actor_id"])) == "" {
			return false
		}
		if _, err := normalizeRelationshipRole(item["role"]); err != nil {
			return false
		}
		if _, err := validateRelationshipMetrics(item["metrics"]); err != nil {
			return false
		}
		trend := firstString(item["trend"], "stable")
		if trend != "improving" && trend != "stable" && trend != "declining" {
			return false
		}
	}
	return true
}

func hasInitializationKeys(value map[string]any, keys []string) bool {
	for _, key := range keys {
		if _, ok := value[key]; !ok {
			return false
		}
	}
	return true
}

func isObjectValue(value any) bool {
	object, ok := value.(map[string]any)
	return ok && object != nil
}

func normalizeInitializationResponse(value map[string]any) map[string]any {
	result := cloneMap(value)
	if result == nil {
		result = map[string]any{}
	}
	extensions := mapValue(result["extensions"])
	if extensions == nil {
		extensions = map[string]any{}
	}
	if _, ok := result["schema_version"]; !ok {
		result["schema_version"] = 2
	}
	normalizeFoundationCollections(result)
	normalizeInitializationAliases(result)
	if rawPersona, exists := result["core_persona"]; !exists || rawPersona == nil {
		result["core_persona"] = defaultCorePersona("", "")
	} else if persona, ok := rawPersona.(map[string]any); ok {
		normalizeInitializationPersonaStructure(persona)
	}
	if raw, exists := result["developing_self"]; !exists || raw == nil {
		result["developing_self"] = map[string]any{"claims": []any{}}
	} else if developingSelf, ok := raw.(map[string]any); ok && developingSelf["claims"] == nil {
		developingSelf["claims"] = []any{}
	}
	normalizeInitializationClaims(mapValue(result["developing_self"]))
	if _, ok := result["initial_relationships"]; !ok {
		if raw, exists := result["relationships"]; exists {
			result["initial_relationships"] = raw
			delete(result, "relationships")
		} else if raw, exists := result["relationship_seeds"]; exists {
			result["initial_relationships"] = raw
			delete(result, "relationship_seeds")
		} else {
			lifeProfile := mapValue(mapValue(result["core_persona"])["life_profile"])
			result["initial_relationships"] = lifeProfile["relationship_seeds"]
		}
	}
	if result["initial_relationships"] == nil {
		result["initial_relationships"] = []any{}
	}
	if _, ok := result["initial_goals"]; !ok {
		corePersona := mapValue(result["core_persona"])
		lifeProfile := mapValue(corePersona["life_profile"])
		switch {
		case result["goals"] != nil:
			result["initial_goals"] = result["goals"]
			delete(result, "goals")
		case corePersona["initial_goals"] != nil:
			result["initial_goals"] = corePersona["initial_goals"]
			delete(corePersona, "initial_goals")
		case corePersona["goals"] != nil:
			result["initial_goals"] = corePersona["goals"]
			delete(corePersona, "goals")
		case lifeProfile["initial_goals"] != nil:
			result["initial_goals"] = lifeProfile["initial_goals"]
			delete(lifeProfile, "initial_goals")
		case lifeProfile["goals"] != nil:
			result["initial_goals"] = lifeProfile["goals"]
			delete(lifeProfile, "goals")
		}
	}
	if _, ok := result["initial_intentions"]; !ok {
		corePersona := mapValue(result["core_persona"])
		lifeProfile := mapValue(corePersona["life_profile"])
		switch {
		case result["intentions"] != nil:
			result["initial_intentions"] = result["intentions"]
			delete(result, "intentions")
		case corePersona["initial_intentions"] != nil:
			result["initial_intentions"] = corePersona["initial_intentions"]
			delete(corePersona, "initial_intentions")
		case corePersona["intentions"] != nil:
			result["initial_intentions"] = corePersona["intentions"]
			delete(corePersona, "intentions")
		case lifeProfile["initial_intentions"] != nil:
			result["initial_intentions"] = lifeProfile["initial_intentions"]
			delete(lifeProfile, "initial_intentions")
		case lifeProfile["intentions"] != nil:
			result["initial_intentions"] = lifeProfile["intentions"]
			delete(lifeProfile, "intentions")
		}
	}
	if result["initial_goals"] == nil {
		result["initial_goals"] = []any{}
	}
	if result["initial_intentions"] == nil {
		result["initial_intentions"] = []any{}
	}
	// Wrap grouped or flat-string goal/intention collections before alias
	// normalization so string items are not discarded as non-objects.
	normalizeFoundationCollections(result)
	// Root compatibility aliases such as relationships are promoted above.
	// Re-run the mechanical item mapping so newly promoted rows receive the
	// canonical target/action/goal fields before semantic validation.
	normalizeInitializationAliases(result)
	if raw, ok := result["other"]; ok {
		extensions["other"] = raw
		delete(result, "other")
	}
	knownTopLevel := map[string]struct{}{"schema_version": {}, "core_persona": {}, "developing_self": {}, "initial_relationships": {}, "initial_goals": {}, "initial_intentions": {}, "actor_user": {}, "extensions": {}}
	for key, raw := range result {
		if _, ok := knownTopLevel[key]; !ok {
			extensions["top_level."+key] = raw
			delete(result, key)
		}
	}
	persona := mapValue(result["core_persona"])
	knownPersona := map[string]map[string]struct{}{
		"identity":           {"name": {}, "nickname": {}, "age": {}, "gender": {}, "occupation": {}, "height": {}, "height_cm": {}, "blood_type": {}, "birthplace": {}, "residence": {}, "timezone": {}, "birthday": {}, "background": {}, "biography": {}, "background_story": {}, "core_values": {}, "worldview": {}, "notes": {}},
		"personality":        {"openness": {}, "conscientiousness": {}, "extraversion": {}, "agreeableness": {}, "neuroticism": {}, "curiosity": {}, "independence": {}, "patience": {}, "empathy": {}, "assertiveness": {}, "humor": {}, "sociability": {}, "risk_tolerance": {}, "update_policy": {}},
		"behavioral_policy":  {"response_style": {}, "message_length": {}, "emoji_frequency": {}, "punctuation_style": {}, "humor_style": {}, "sarcasm_tendency": {}, "directness": {}, "initiative": {}, "topic_initiation": {}, "silence_tolerance": {}, "response_delay": {}, "emotional_expression": {}, "conflict_style": {}, "refusal_style": {}, "intimacy_expression": {}},
		"life_profile":       {"appearance": {}, "social_background": {}, "preferences": {}, "life_habits": {}, "recurring_commitments": {}, "relationship_seeds": {}, "character_constraints": {}, "media_preferences": {}},
		"personality_system": {"mode": {}, "profiles": {}, "active_profile_id": {}, "switching": {}, "influence": {}, "conflict_resolution": {}, "integration": {}, "behavior_state_machine": {}, "core_relationship": {}, "core_conflict": {}, "forced_activation": {}, "takeover_rules": {}, "extensions": {}},
	}
	for group, allowed := range knownPersona {
		fields := mapValue(persona[group])
		for key, raw := range fields {
			if _, ok := allowed[key]; !ok {
				extensions["core_persona."+group+"."+key] = raw
				delete(fields, key)
			}
		}
	}
	knownCorePersona := map[string]struct{}{"schema_version": {}, "identity": {}, "personality": {}, "behavioral_policy": {}, "life_profile": {}, "personality_system": {}, "extensions": {}}
	for key, raw := range persona {
		if _, ok := knownCorePersona[key]; !ok {
			extensions["core_persona."+key] = raw
			delete(persona, key)
		}
	}
	normalizePersonalityProfiles(mapValue(persona["personality_system"]), extensions)
	result["extensions"] = extensions
	return result
}

func normalizeInitializationAliases(result map[string]any) {
	persona := mapValue(result["core_persona"])
	identity := mapValue(persona["identity"])
	for alias, canonical := range map[string]string{"profession": "occupation", "location": "residence", "values": "core_values"} {
		if raw, exists := identity[alias]; exists {
			if current, present := identity[canonical]; !present || current == nil || stringValue(current) == "" {
				identity[canonical] = raw
			}
			delete(identity, alias)
		}
	}
	// Some initialization models place the already structured wardrobe beside
	// appearance. Move only an actual array into its canonical owner, and keep
	// conflicting values for the existing extensions/review path.
	life := mapValue(persona["life_profile"])
	if items, ok := life["wardrobe_items"].([]any); ok {
		appearance, isObject := life["appearance"].(map[string]any)
		if life["appearance"] == nil {
			appearance, isObject = map[string]any{}, true
			life["appearance"] = appearance
		}
		if isObject && appearance != nil && appearance["wardrobe_items"] == nil {
			appearance["wardrobe_items"] = items
			delete(life, "wardrobe_items")
		}
	}
	goals, goalsReady := result["initial_goals"].([]any)
	goalIndexes := make(map[string]int, len(goals))
	validGoals := make([]any, 0, len(goals))
	for _, raw := range goals {
		goal := mapValue(raw)
		if stringValue(goal["description"]) == "" {
			goal["description"] = firstInitializationString(goal["content"], goal["text"], goal["desired_outcome"], goal["goal"], goal["title"])
		}
		delete(goal, "content")
		delete(goal, "text")
		delete(goal, "goal")
		delete(goal, "title")
		if profileID := firstInitializationString(goal["profile_id"], goal["associated_profile"], goal["profile"]); profileID != "" {
			goal["profile_id"] = profileID
			delete(goal, "associated_profile")
			delete(goal, "profile")
		}
		if strings.TrimSpace(stringValue(goal["description"])) == "" {
			continue
		}
		if id := stringValue(goal["id"]); id != "" {
			goalIndexes[id] = len(validGoals)
		}
		goal["importance"] = initializationUnitValue(goal["importance"], 0.5, true)
		goal["urgency"] = initializationUnitValue(goal["urgency"], 0.5, true)
		validGoals = append(validGoals, goal)
	}
	if goalsReady {
		result["initial_goals"] = validGoals
		goals = validGoals
	}
	if intentions, ok := result["initial_intentions"].([]any); ok {
		normalized := make([]any, 0, len(intentions))
		for index, raw := range intentions {
			intention := mapValue(raw)
			if len(intention) == 0 {
				continue
			}
			if stringValue(intention["action"]) == "" {
				intention["action"] = firstInitializationString(intention["description"], intention["intent"], intention["content"], intention["text"], intention["action_intent"], intention["title"])
			}
			if stringValue(intention["action"]) == "" {
				continue
			}
			if profileID := firstInitializationString(intention["profile_id"], intention["associated_profile"], intention["profile"]); profileID != "" {
				intention["profile_id"] = profileID
				delete(intention, "associated_profile")
				delete(intention, "profile")
			}
			delete(intention, "description")
			delete(intention, "intent")
			delete(intention, "content")
			delete(intention, "text")
			delete(intention, "action_intent")
			delete(intention, "title")
			goalIndex := -1
			_, hasExplicitGoalIndex := intention["goal_index"]
			_, hasExplicitLinkedGoal := intention["linked_goal_id"]
			if hasExplicitGoalIndex {
				if parsed, valid := initializationArrayIndex(intention["goal_index"]); valid {
					goalIndex = parsed
				}
			} else if linked, found := goalIndexes[stringValue(intention["linked_goal_id"])]; found {
				goalIndex = linked
			} else if index < len(goals) {
				goalIndex = index
			} else if len(goals) > 0 {
				goalIndex = 0
			}
			if len(goals) == 0 && !hasExplicitGoalIndex && !hasExplicitLinkedGoal {
				delete(intention, "goal_index")
				intention["confidence"] = initializationUnitValue(intention["confidence"], 0.5, false)
				normalized = append(normalized, intention)
				continue
			}
			if goalIndex < 0 || goalIndex >= len(goals) {
				continue
			}
			intention["goal_index"] = goalIndex
			intention["confidence"] = initializationUnitValue(intention["confidence"], 0.5, false)
			normalized = append(normalized, intention)
		}
		result["initial_intentions"] = normalized
	}
	for _, raw := range arrayValue(result["initial_relationships"]) {
		relationship := mapValue(raw)
		if stringValue(relationship["target_actor_id"]) == "" {
			relationship["target_actor_id"] = firstInitializationString(relationship["target"], relationship["actor"], relationship["actor_id"])
		}
		if strings.TrimSpace(stringValue(relationship["target_actor_id"])) == "" {
			relationship["target_actor_id"] = "owner"
		}
		if profileID := firstInitializationString(relationship["profile_id"], relationship["associated_profile"], relationship["profile"]); profileID != "" {
			relationship["profile_id"] = profileID
			delete(relationship, "associated_profile")
			delete(relationship, "profile")
		}
		if len(mapValue(relationship["role"])) == 0 {
			// A declared string role ("朋友") is itself the label. It must be the
			// first candidate: reading only type/relationship_type/intimacy would
			// replace an accurate declared label with "unknown" for any card that
			// states the role as prose (R11).
			label := firstInitializationString(relationship["role"], relationship["type"], relationship["relationship_type"], relationship["intimacy"])
			if label == "" {
				label = "unknown"
			}
			relationship["role"] = map[string]any{"label": label, "addressing": map[string]any{}}
		}
		if _, err := normalizeRelationshipRole(relationship["role"]); err != nil {
			relationship["role"] = map[string]any{"label": "unknown", "addressing": map[string]any{}}
		}
		if _, err := validateRelationshipMetrics(relationship["metrics"]); err != nil {
			relationship["metrics"] = map[string]any{}
		}
		trend := stringValue(relationship["trend"])
		if trend != "improving" && trend != "stable" && trend != "declining" {
			relationship["trend"] = "stable"
		}
	}
}

func initializationArrayIndex(raw any) (int, bool) {
	switch value := raw.(type) {
	case int:
		return value, true
	case float64:
		index := int(value)
		return index, value == float64(index)
	case json.Number:
		index, err := value.Int64()
		return int(index), err == nil
	default:
		return 0, false
	}
}

func initializationUnitValue(raw any, fallback float64, clamp bool) float64 {
	value, ok := numberFloat(raw)
	if !ok {
		return fallback
	}
	if value < 0 || value > 1 {
		if !clamp {
			return fallback
		}
		if value < 0 {
			return 0
		}
		return 1
	}
	return value
}

func firstInitializationString(values ...any) string {
	for _, value := range values {
		if text := stringValue(value); text != "" {
			return text
		}
	}
	return ""
}

func normalizeInitializationClaims(developingSelf map[string]any) {
	claims := arrayValue(developingSelf["claims"])
	normalized := make([]any, 0, len(claims))
	allowedKeys := map[string]struct{}{"category": {}, "claim": {}, "value": {}, "confidence": {}, "evidence_refs": {}, "provenance": {}, "status": {}}
	for _, raw := range claims {
		claim := mapValue(raw)
		if len(claim) == 0 || !validateDevelopingSelfCategory(stringValue(claim["category"])) || strings.TrimSpace(stringValue(claim["claim"])) == "" {
			continue
		}
		for key := range claim {
			if _, ok := allowedKeys[key]; !ok {
				delete(claim, key)
			}
		}
		if claim["value"] == nil {
			claim["value"] = map[string]any{}
		}
		claim["confidence"] = initializationUnitValue(claim["confidence"], 0.5, false)
		cleanRefs := make([]any, 0)
		for _, ref := range arrayValue(claim["evidence_refs"]) {
			if text := strings.TrimSpace(stringValue(ref)); text != "" {
				cleanRefs = append(cleanRefs, text)
			}
		}
		claim["evidence_refs"] = cleanRefs
		if provenance, exists := claim["provenance"].(map[string]any); !exists || stringValue(provenance["source"]) == "" {
			claim["provenance"] = map[string]any{"source": "owner_defined"}
		}
		normalized = append(normalized, claim)
	}
	developingSelf["claims"] = normalized
}

func normalizeInitializationPersonaStructure(persona map[string]any) {
	if len(persona) == 0 {
		for key, value := range defaultCorePersona("", "") {
			persona[key] = value
		}
		return
	}
	if _, ok := persona["schema_version"]; !ok {
		persona["schema_version"] = 1
	}
	if rawIdentity, exists := persona["identity"]; !exists || rawIdentity == nil {
		persona["identity"] = defaultIdentity("", "")
	} else if identity, ok := rawIdentity.(map[string]any); ok {
		defaults := defaultIdentity("", stringValue(identity["name"]))
		for _, key := range []string{"name", "nickname", "age", "gender", "occupation", "height", "height_cm", "blood_type", "birthplace", "residence", "timezone", "birthday", "background", "biography", "background_story", "core_values", "worldview", "notes"} {
			if _, exists := identity[key]; !exists {
				if key == "timezone" {
					identity[key] = nil
				} else {
					identity[key] = defaults[key]
				}
			}
		}
		if tz := stringValue(identity["timezone"]); tz != "" {
			identity["timezone"] = canonicalTimezone(tz)
		}
	}
	for key, defaults := range map[string]map[string]any{
		"personality":       defaultPersonality(),
		"behavioral_policy": defaultPolicy(),
	} {
		raw, exists := persona[key]
		if !exists || raw == nil {
			persona[key] = defaults
			continue
		}
		if values, ok := raw.(map[string]any); ok {
			for field, value := range defaults {
				if _, exists := values[field]; !exists {
					values[field] = value
				}
			}
		}
	}
	if rawLifeProfile, exists := persona["life_profile"]; !exists || rawLifeProfile == nil {
		persona["life_profile"] = defaultLifeProfile()
	} else if lifeProfile, ok := rawLifeProfile.(map[string]any); ok {
		for key, value := range defaultLifeProfile() {
			if _, exists := lifeProfile[key]; !exists {
				lifeProfile[key] = value
			}
		}
		rawAppearance, appearanceExists := lifeProfile["appearance"]
		appearance, appearanceIsObject := rawAppearance.(map[string]any)
		if !appearanceExists || rawAppearance == nil {
			appearance = map[string]any{}
			lifeProfile["appearance"] = appearance
		}
		if appearanceIsObject || !appearanceExists || rawAppearance == nil {
			for key, value := range mapValue(defaultLifeProfile()["appearance"]) {
				if _, exists := appearance[key]; !exists {
					appearance[key] = value
				}
			}
		}
	}
	rawSystem, systemExists := persona["personality_system"]
	if !systemExists || rawSystem == nil {
		persona["personality_system"] = defaultPersonalitySystem()
		return
	}
	system, systemIsObject := rawSystem.(map[string]any)
	if !systemIsObject {
		return
	}
	if len(system) == 0 {
		persona["personality_system"] = defaultPersonalitySystem()
		return
	}
	profiles := arrayValue(system["profiles"])
	defaults := defaultPersonalitySystem()
	for _, key := range []string{"profiles", "switching", "influence", "conflict_resolution", "integration", "behavior_state_machine", "core_relationship", "core_conflict", "forced_activation", "takeover_rules", "extensions"} {
		if _, exists := system[key]; !exists {
			system[key] = defaults[key]
		}
	}
	if len(profiles) > 1 {
		system["mode"] = "multiple"
	} else {
		system["mode"] = "single"
	}
	if strings.TrimSpace(stringValue(system["active_profile_id"])) == "" {
		system["active_profile_id"] = "default"
	}
}

func normalizePersonalityProfiles(system map[string]any, extensions map[string]any) {
	profiles := arrayValue(system["profiles"])
	seenIDs := map[string]struct{}{}
	if len(profiles) > 0 {
		known := map[string]struct{}{
			"id": {}, "name": {}, "identity": {}, "personality": {}, "behavioral_policy": {},
			"emotional_state": {}, "voice": {}, "body_language": {}, "behavior_state_machine": {},
			"behavior_loops": {}, "scenario_behavior": {}, "secrets": {}, "intimacy_progression": {},
			"output_preferences": {}, "fears": {}, "desires": {}, "extensions": {},
		}
		for index, raw := range profiles {
			profile := mapValue(raw)
			if len(profile) == 0 {
				continue
			}
			id := strings.TrimSpace(stringValue(profile["id"]))
			if id == "" {
				id = fmt.Sprintf("profile_%d", index+1)
			}
			if _, exists := seenIDs[id]; exists {
				id = fmt.Sprintf("%s_%d", id, index+1)
			}
			seenIDs[id] = struct{}{}
			profile["id"] = id

			profExt := mapValue(profile["extensions"])
			if len(profExt) == 0 {
				profExt = map[string]any{}
			}
			for key, value := range profile {
				if _, ok := known[key]; !ok {
					profExt[key] = value
					delete(profile, key)
				}
			}
			for key, value := range map[string]any{
				"name": "", "identity": map[string]any{}, "personality": map[string]any{}, "behavioral_policy": map[string]any{},
				"emotional_state": map[string]any{}, "voice": map[string]any{}, "body_language": map[string]any{}, "behavior_state_machine": map[string]any{},
				"behavior_loops": map[string]any{}, "scenario_behavior": map[string]any{}, "secrets": map[string]any{}, "intimacy_progression": map[string]any{},
				"output_preferences": []any{}, "fears": []any{}, "desires": []any{},
			} {
				if _, exists := profile[key]; !exists {
					profile[key] = value
				}
			}
			profile["extensions"] = profExt
		}
	}
	if len(profiles) > 1 {
		system["mode"] = "multiple"
	} else {
		system["mode"] = "single"
	}
	active := stringValue(system["active_profile_id"])
	if len(profiles) == 0 {
		system["active_profile_id"] = "default"
	} else if active != "default" {
		if _, exists := seenIDs[active]; !exists {
			system["active_profile_id"] = stringValue(mapValue(profiles[0])["id"])
		}
	}
	normalizeInitializationTakeoverRules(system, seenIDs, extensions)
}

func normalizeInitializationTakeoverRules(system map[string]any, declaredProfiles map[string]struct{}, extensions map[string]any) {
	rawRules, exists := system["takeover_rules"]
	if !exists || rawRules == nil {
		system["takeover_rules"] = []any{}
		return
	}
	rulesList, ok := rawRules.([]any)
	if !ok {
		system["takeover_rules"] = []any{}
		return
	}
	if len(declaredProfiles) < 2 {
		if len(rulesList) > 0 && extensions != nil {
			extensions["unmatched_takeover_rules"] = rulesList
		}
		system["takeover_rules"] = []any{}
		return
	}
	normalized := make([]any, 0, len(rulesList))
	seenRuleIDs := map[string]struct{}{}
	for index, raw := range rulesList {
		rule := mapValue(raw)
		if len(rule) == 0 {
			continue
		}
		originalRule := cloneMap(rule)
		id := strings.TrimSpace(stringValue(rule["id"]))
		if id == "" {
			id = fmt.Sprintf("takeover_rule_%d", index+1)
		}
		if _, exists := seenRuleIDs[id]; exists {
			id = fmt.Sprintf("%s_%d", id, index+1)
		}
		seenRuleIDs[id] = struct{}{}
		rule["id"] = id
		rule["kind"] = "turn_takeover"
		rule["version"] = "turn-takeover.v1"

		condition := strings.TrimSpace(stringValue(rule["condition"]))
		if condition == "" {
			condition = firstInitializationString(rule["trigger"], rule["when"], rule["description"])
			if condition == "" {
				condition = "default_takeover_condition"
			}
		}
		rule["condition"] = condition

		target := strings.TrimSpace(stringValue(rule["target_profile_id"]))
		if target == "" {
			target = firstInitializationString(rule["target"], rule["target_profile"], rule["to_profile"])
		}
		if _, exists := declaredProfiles[target]; !exists {
			if extensions != nil {
				extensions["unmatched_takeover_rules"] = append(arrayValue(extensions["unmatched_takeover_rules"]), originalRule)
				extensions["initialization_warnings"] = append(arrayValue(extensions["initialization_warnings"]), map[string]any{"path": fmt.Sprintf("core_persona.personality_system.takeover_rules[%d].target_profile_id", index), "message": "规则引用的人格尚未确定，规则原文已保留，暂不执行；人物初始化可继续"})
			}
			continue
		}
		rule["target_profile_id"] = target

		if source, present := rule["source_profile_id"]; present && source != nil {
			sourceID := strings.TrimSpace(stringValue(source))
			if _, exists := declaredProfiles[sourceID]; !exists {
				delete(rule, "source_profile_id")
			}
		}
		if enabled, present := rule["enabled"]; present {
			if _, isBool := enabled.(bool); !isBool {
				rule["enabled"] = true
			}
		}
		normalized = append(normalized, rule)
	}
	system["takeover_rules"] = normalized
}

// Providers sometimes group goals/intentions by horizon instead of emitting
// the canonical arrays. Convert only the structural shape; every original
// sentence is preserved and no new semantic item is invented.
func normalizeFoundationCollections(foundation map[string]any) {
	hasGoals := len(arrayValue(foundation["initial_goals"])) > 0
	if groupedGoals, ok := foundation["initial_goals"].(map[string]any); ok && len(groupedGoals) > 0 {
		hasGoals = true
	}
	for _, key := range []string{"initial_goals", "initial_intentions"} {
		grouped, ok := foundation[key].(map[string]any)
		if ok {
			groups := make([]string, 0, len(grouped))
			for group := range grouped {
				groups = append(groups, group)
			}
			sort.Strings(groups)
			items := make([]any, 0)
			for _, group := range groups {
				for _, raw := range arrayValue(grouped[group]) {
					if object := mapValue(raw); len(object) > 0 {
						items = append(items, object)
						continue
					}
					text := stringValue(raw)
					if text != "" {
						items = appendFoundationCollectionItem(items, key, text, group, hasGoals)
					}
				}
			}
			foundation[key] = items
			continue
		}
		// A few OpenAI-compatible providers emit a flat string array instead
		// of the typed collection objects. Wrap each sentence without changing
		// its text; the scalar confidence/importance values are required by the
		// persistence contract and match the grouped-shape normalization above.
		flat := arrayValue(foundation[key])
		if len(flat) == 0 {
			continue
		}
		items := make([]any, 0, len(flat))
		for _, raw := range flat {
			if object := mapValue(raw); len(object) > 0 {
				items = append(items, object)
			} else if text := stringValue(raw); text != "" {
				items = appendFoundationCollectionItem(items, key, text, "", hasGoals)
			}
		}
		foundation[key] = items
	}
}

func appendFoundationCollectionItem(items []any, key, text, horizon string, hasGoals bool) []any {
	if key == "initial_goals" {
		item := map[string]any{"description": text, "importance": 0.5, "urgency": 0.5}
		if horizon != "" {
			item["horizon"] = horizon
		}
		return append(items, item)
	}
	item := map[string]any{"action": text, "confidence": 0.5}
	if hasGoals {
		item["goal_index"] = 0
	}
	if horizon != "" {
		item["horizon"] = horizon
	}
	return append(items, item)
}

func defaultIdentity(id, name string) map[string]any {
	return map[string]any{"id": id, "name": name, "nickname": nil, "age": nil, "gender": nil, "occupation": nil, "height": nil, "height_cm": nil, "blood_type": nil, "birthplace": nil, "residence": nil, "timezone": "Asia/Shanghai", "birthday": nil, "background": nil, "biography": nil, "background_story": nil, "core_values": []any{}, "worldview": nil, "notes": nil}
}

func defaultCorePersona(id, name string) map[string]any {
	return map[string]any{
		"schema_version":     1,
		"identity":           defaultIdentity(id, name),
		"personality":        defaultPersonality(),
		"behavioral_policy":  defaultPolicy(),
		"life_profile":       defaultLifeProfile(),
		"personality_system": defaultPersonalitySystem(),
		"extensions":         map[string]any{},
	}
}

func defaultPersonalitySystem() map[string]any {
	return map[string]any{
		"mode": "single", "profiles": []any{}, "active_profile_id": "default",
		"switching": map[string]any{"rules": []any{}}, "influence": map[string]any{"edges": []any{}},
		"conflict_resolution": map[string]any{}, "integration": map[string]any{},
		"behavior_state_machine": map[string]any{}, "core_relationship": nil, "core_conflict": nil,
		"forced_activation": map[string]any{}, "takeover_rules": []any{}, "extensions": map[string]any{},
	}
}

func defaultPersonality() map[string]any {
	return map[string]any{"openness": 0.5, "conscientiousness": 0.5, "extraversion": 0.5, "agreeableness": 0.5, "neuroticism": 0.5, "curiosity": 0.5, "independence": 0.5, "patience": 0.5, "empathy": 0.5, "assertiveness": 0.5, "humor": 0.5, "sociability": 0.5, "risk_tolerance": 0.5, "update_policy": map[string]any{"evidence_window_events": 3, "max_delta": 0.05, "cooldown_seconds": 86400, "minimum_confidence": 0.7}}
}

func defaultPolicy() map[string]any {
	return map[string]any{"response_style": "温和简洁", "message_length": "short", "emoji_frequency": 0.1, "punctuation_style": "自然", "humor_style": "适度", "sarcasm_tendency": 0.1, "directness": 0.6, "initiative": 0.5, "topic_initiation": 0.5, "silence_tolerance": 0.5, "response_delay": 0, "emotional_expression": 0.6, "conflict_style": "direct", "refusal_style": "clear", "intimacy_expression": "自然"}
}

func defaultLifeProfile() map[string]any {
	return map[string]any{"appearance": map[string]any{"description": nil, "physical_features": map[string]any{}, "daily_outfit_preferences": []any{}, "style_preferences": map[string]any{}}, "social_background": map[string]any{}, "preferences": map[string]any{}, "life_habits": []any{}, "recurring_commitments": []any{}, "relationship_seeds": []any{}, "character_constraints": []any{}, "media_preferences": map[string]any{}}
}

func defaultProvenance() map[string]any {
	return map[string]any{"field_sources": map[string]any{}}
}

// defaultFieldSource marks a value that no source declared and that was filled
// from the server default. Keeping the marker lets the runtime tell a real
// derived 0.5 apart from an unfilled placeholder, so an empty source can never
// be presented as a hard personality fact (R11).
const defaultFieldSource = "server_default"

// usesDefaultUnit mirrors the fallback predicate of boundedNumber: a value that
// is absent, non-numeric, or outside [0,1] is replaced by the fallback.
func usesDefaultUnit(value any) bool {
	parsed, ok := numberFloat(value)
	return !ok || parsed < 0 || parsed > 1
}

// recordInitializationDefaultFieldSources records every numeric field the source
// card did not declare, keyed by its durable field path, so a default is
// distinguishable from a user-provided or model-derived value.
func recordInitializationDefaultFieldSources(provenance map[string]any, fluctlightID string, personality, policy, declaredPersonality, declaredPolicy map[string]any, goals, intentions []any) {
	if provenance == nil {
		return
	}
	sources := mapValue(provenance["field_sources"])
	if sources == nil {
		sources = map[string]any{}
		provenance["field_sources"] = sources
	}
	markDeclared := func(group string, stored, declared map[string]any) {
		for key := range stored {
			if _, ok := declared[key]; ok {
				continue
			}
			sources[group+"."+key] = defaultFieldSource
		}
	}
	markDeclared("core_persona.personality", personality, declaredPersonality)
	markDeclared("core_persona.behavioral_policy", policy, declaredPolicy)
	for index, raw := range goals {
		item := mapValue(raw)
		id := fmt.Sprintf("goal_initial_%s_%d", fluctlightID, index)
		if usesDefaultUnit(item["importance"]) {
			sources["fluctlight_goals."+id+".importance"] = defaultFieldSource
		}
		if usesDefaultUnit(item["urgency"]) {
			sources["fluctlight_goals."+id+".urgency"] = defaultFieldSource
		}
	}
	for index, raw := range intentions {
		item := mapValue(raw)
		if usesDefaultUnit(item["confidence"]) {
			sources[fmt.Sprintf("fluctlight_intentions.intention_initial_%s_%d.confidence", fluctlightID, index)] = defaultFieldSource
		}
	}
}

func defaultInnerState() (map[string]any, map[string]any, map[string]any, map[string]any, []any, []any) {
	return map[string]any{"pleasure": 0.0, "arousal": 0.0, "dominance": 0.0}, map[string]any{"label": "平静", "intensity": 0.0, "source": "server_default"}, map[string]any{"value": 0.0, "trend": 0.0}, map[string]any{"stress": 0.0, "stability": 1.0}, []any{}, []any{}
}

func (a *App) createFluctlight(ctx context.Context, actorID, requestedID, name string, mode string, initializationSourceID string, foundation map[string]any, goals, intentions []any, deferredCompilation bool, initializationTimezone ...string) (Fluctlight, error) {
	initializationActivationDigest := ""
	deviceTimezone := ""
	if len(initializationTimezone) > 0 && strings.TrimSpace(initializationTimezone[0]) != "" {
		deviceTimezone = canonicalTimezone(initializationTimezone[0])
		if _, err := time.LoadLocation(deviceTimezone); err != nil {
			return Fluctlight{}, fmt.Errorf("initialization_timezone_invalid: %w", err)
		}
	}
	if mode != "blank_slate" && mode != "llm_defined" {
		return Fluctlight{}, errors.New("initialization_mode_invalid")
	}
	if mode == "blank_slate" && foundation != nil {
		return Fluctlight{}, errors.New("blank_slate_foundation_forbidden")
	}
	if mode == "blank_slate" && strings.TrimSpace(initializationSourceID) != "" {
		return Fluctlight{}, errors.New("blank_slate_analysis_forbidden")
	}
	if mode == "blank_slate" {
		initializationActivationDigest = stableDigest(jsonString(map[string]any{"initialization_mode": mode, "name": name, "initialization_timezone": deviceTimezone}))
	}
	if mode == "llm_defined" {
		if strings.TrimSpace(initializationSourceID) == "" {
			return Fluctlight{}, ErrActivationAnalysisRequired
		}
		if !validInitializationSourceID(initializationSourceID) {
			return Fluctlight{}, ErrActivationAnalysisInvalid
		}
		var err error
		foundation, err = prepareInitializationResponse(foundation)
		if err != nil {
			return Fluctlight{}, err
		}
		if strings.TrimSpace(stringValue(mapValue(mapValue(foundation["core_persona"])["identity"])["timezone"])) != "" {
			// The device zone is only a fallback and cannot change the identity
			// of an activation with an explicit/model-recognized timezone.
			deviceTimezone = ""
		}
		initializationActivationDigest = stableDigest(jsonString(map[string]any{"initialization_mode": mode, "name": name, "foundation": foundation, "initialization_timezone": deviceTimezone}))
	}
	id := requestedID
	if id == "" {
		id = randomID("fluctlight_")
	}
	corePersona := defaultCorePersona(id, name)
	identity := mapValue(corePersona["identity"])
	personality := mapValue(corePersona["personality"])
	policy := mapValue(corePersona["behavioral_policy"])
	lifeProfile := mapValue(corePersona["life_profile"])
	provenance := defaultProvenance()
	if initializationActivationDigest != "" {
		provenance["initialization_activation_digest"] = initializationActivationDigest
	}
	// Declared personality/policy keys are the ones the source card actually
	// stated. Everything else is a server default and must be recorded as such.
	declaredPersonality := map[string]any{}
	declaredPolicy := map[string]any{}
	if foundation != nil {
		if extensions := mapValue(foundation["extensions"]); len(extensions) > 0 {
			provenance["initialization_extensions"] = extensions
		}
		if value, ok := foundation["core_persona"].(map[string]any); ok {
			corePersona = value
		}
		if extensions := mapValue(foundation["extensions"]); len(extensions) > 0 {
			semanticExtensions := cloneMap(mapValue(corePersona["extensions"]))
			if semanticExtensions == nil {
				semanticExtensions = map[string]any{}
			}
			for key, value := range extensions {
				if _, exists := semanticExtensions[key]; !exists {
					semanticExtensions[key] = value
				}
			}
			corePersona["extensions"] = semanticExtensions
		}
		if value, ok := corePersona["identity"].(map[string]any); ok {
			identity = value
			identity["id"] = id
		}
		if value, ok := corePersona["personality"].(map[string]any); ok {
			personality = value
			declaredPersonality = value
		}
		if value, ok := corePersona["behavioral_policy"].(map[string]any); ok {
			policy = value
			declaredPolicy = value
		}
		if value, ok := corePersona["life_profile"].(map[string]any); ok {
			lifeProfile = value
		}
		if _, ok := corePersona["schema_version"]; !ok {
			corePersona["schema_version"] = 1
		}
		if value, ok := foundation["initial_goals"].([]any); ok {
			goals = value
		}
		if value, ok := foundation["initial_intentions"].([]any); ok {
			intentions = value
		}
	}
	identity = creationIdentity(identity, id, name)
	corePersona["identity"] = identity
	creationProfileNames(corePersona, name)
	if strings.TrimSpace(stringValue(identity["timezone"])) == "" {
		if deviceTimezone != "" {
			identity["timezone"] = deviceTimezone
			provenance["initialization_timezone_source"] = "device_at_activation"
		} else {
			identity["timezone"] = "Asia/Shanghai"
			provenance["initialization_timezone_source"] = "default_asia_shanghai"
		}
	} else if mode == "blank_slate" && deviceTimezone != "" {
		// Blank creation has no user/model timezone; its default may be replaced
		// by the device zone captured at activation.
		identity["timezone"] = deviceTimezone
		provenance["initialization_timezone_source"] = "device_at_activation"
	}
	normalizeVisualIdentityFoundation(corePersona)
	// Analyses reviewed before the worn-slot rule reached analysis may still
	// list two worn items on one body slot; apply the same rule here so the
	// reviewed character is created instead of failing every replay.
	if changes := resolveInitialWornSlotConflicts(initialWardrobeItems(corePersona)); len(changes) > 0 {
		provenance["initial_wardrobe_worn_slot_resolutions"] = changes
	}
	recordInitializationDefaultFieldSources(provenance, id, personality, policy, declaredPersonality, declaredPolicy, goals, intentions)
	var compiledWorkingPersonas []CompiledWorkingPersona
	var alreadyCreated bool
	if a != nil && a.DB != nil {
		var existingOwner string
		lookupErr := a.DB.Pool().QueryRow(ctx, `SELECT created_by_actor_id FROM public.fluctlights WHERE id=$1`, id).Scan(&existingOwner)
		if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
			return Fluctlight{}, lookupErr
		}
		if lookupErr == nil && existingOwner != actorID {
			return Fluctlight{}, ErrConflict
		}
		alreadyCreated = lookupErr == nil
	}
	if !alreadyCreated {
		if mode == "llm_defined" {
			if err := a.validateInitializationSourceBeforeCompilation(ctx, actorID, initializationSourceID); err != nil {
				return Fluctlight{}, err
			}
		}
		if !deferredCompilation {
			var compileErr error
			compiledWorkingPersonas, compileErr = a.compileFoundationWorkingPersonas(ctx, id, corePersona, 0, mode, false)
			if compileErr != nil {
				return Fluctlight{}, compileErr
			}
		}
	}
	developingSelfClaims := []any{}
	if foundation != nil {
		developingSelfClaims = arrayValue(mapValue(foundation["developing_self"])["claims"])
	}
	var result Fluctlight
	foundationRevisionID := randomID("foundation_revision_")
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		if err := lockInitializationOwnerTx(ctx, tx, actorID); err != nil {
			return err
		}
		now := time.Now().UTC()
		var exists, existingOwner, existingMode string
		var existingProvenance []byte
		if err := tx.QueryRow(ctx, `SELECT id,created_by_actor_id,initialization_mode,provenance FROM public.fluctlights WHERE id=$1 FOR UPDATE`, id).Scan(&exists, &existingOwner, &existingMode, &existingProvenance); err == nil {
			if existingOwner != actorID || existingMode != mode {
				return ErrConflict
			}
			if existingDigest := stringValue(decodeObject(existingProvenance)["initialization_activation_digest"]); existingDigest != "" && existingDigest != initializationActivationDigest {
				return ErrConflict
			}
			if mode == "llm_defined" {
				if err := validateInitializationSourceReplayTx(ctx, tx, actorID, id, initializationSourceID, initializationActivationDigest, decodeObject(existingProvenance)); err != nil {
					return err
				}
			}
			// A request-id replay is idempotent. The caller will read and return
			// the already committed aggregate after repairing deterministic
			// lifecycle intents in the same transaction.
			if err := a.bindInitialWorldTx(ctx, tx, actorID, id, true); err != nil {
				return err
			}
			return ensureCreationLifecycleIntentsTx(ctx, tx, id, now)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.actors (id,actor_type) VALUES ($1,'fluctlight') ON CONFLICT (id) DO NOTHING`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.fluctlights (id,created_by_actor_id,initialization_mode,status,current_revision,core_persona,identity,personality,behavioral_policy,life_profile,provenance,created_at,updated_at) VALUES ($1,$2,$3,'active',0,$4,$5,$6,$7,$8,$9,$10,$10)`, id, actorID, mode, jsonBytes(corePersona), jsonBytes(identity), jsonBytes(personality), jsonBytes(policy), jsonBytes(lifeProfile), jsonBytes(provenance), now); err != nil {
			return err
		}
		if err := a.bindInitialWorldTx(ctx, tx, actorID, id, false); err != nil {
			return err
		}
		if deferredCompilation {
			if _, err := enqueuePersonaPreparationTx(ctx, tx, actorID, id, 0, "initialization", ""); err != nil {
				return err
			}
		} else {
			if err := insertCompiledWorkingPersonasTx(ctx, tx, id, compiledWorkingPersonas); err != nil {
				return err
			}
		}

		if err := initializeEffectiveLifeTx(ctx, tx, id, corePersona); err != nil {
			return initialWardrobeAdmissionError(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_foundation_revisions (id,fluctlight_id,revision,base_revision,source,status,actor_id,initialization_mode,foundation_status,foundation_created_at,confidence,changes,core_persona,identity,personality,behavioral_policy,life_profile,provenance,evidence_refs,reason,idempotency_key,created_at,accepted_at) VALUES ($1,$2,0,0,'initialization','accepted',$3,$4,'active',$5,$6,'{}',$7,$8,$9,$10,$11,$12,'[]',NULL,$13,$5,$5)`, foundationRevisionID, id, actorID, mode, now, jsonBytes(1.0), jsonBytes(corePersona), jsonBytes(identity), jsonBytes(personality), jsonBytes(policy), jsonBytes(lifeProfile), jsonBytes(provenance), "fluctlight-create:"+id); err != nil {
			return err
		}
		if initializationSourceID != "" {
			if err := linkInitializationSourceTx(ctx, tx, actorID, id, foundationRevisionID, initializationSourceID); err != nil {
				return err
			}
		}
		pad, mood, momentum, regulation, drives, conflicts := defaultInnerState()
		if _, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_inner_states (fluctlight_id,revision,pad,mood,momentum,regulation,drives,conflicts,last_updated_at) VALUES ($1,0,$2,$3,$4,$5,$6,$7,$8)`, id, jsonBytes(pad), jsonBytes(mood), jsonBytes(momentum), jsonBytes(regulation), jsonBytes(drives), jsonBytes(conflicts), now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_affect_profiles(fluctlight_id,updated_at,created_at) VALUES($1,$2,$2)`, id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_personality_runtime(fluctlight_id,active_profile_id,revision,updated_at) VALUES($1,$2,0,$3) ON CONFLICT DO NOTHING`, id, initialPersonalityProfileID(corePersona), now); err != nil {
			return err
		}
		if err := a.insertDevelopingSelfSeeds(ctx, tx, id, developingSelfClaims); err != nil {
			return err
		}
		if err := a.insertDirectConversation(ctx, tx, actorID, id); err != nil {
			return err
		}
		if _, err := a.ensureVisualIdentityInitializationTx(ctx, tx, id, "initialization", "foundation:"+id, corePersona); err != nil {
			return err
		}
		if err := ensureCreationLifecycleIntentsTx(ctx, tx, id, now); err != nil {
			return err
		}
		profileIDs := personalityProfileIDs(corePersona)
		if err := a.insertAgency(ctx, tx, id, actorID, goals, intentions, profileIDs); err != nil {
			return err
		}
		if err := a.insertRelationshipSeeds(ctx, tx, id, actorID, foundation, profileIDs); err != nil {
			return err
		}
		if err := a.initializeActorUserBackgroundTx(ctx, tx, actorID, id, foundation); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Fluctlight{}, err
	}
	result, err = a.DB.GetFluctlight(ctx, id, actorID)
	return result, err
}

// This read-side check avoids paying for a portrait compile when analysis
// ownership, freshness, or one-time use is already invalid. The short publish
// transaction repeats all checks under locks to close the race.
func (a *App) validateInitializationSourceBeforeCompilation(ctx context.Context, ownerActorID, sourceID string) error {
	var sourceOwnerActorID, latestSourceID string
	var evidence []byte
	if err := a.DB.Pool().QueryRow(ctx, `SELECT owner_actor_id,classification_evidence FROM public.fluctlight_initialization_sources WHERE id=$1`, sourceID).Scan(&sourceOwnerActorID, &evidence); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrActivationAnalysisInvalid
		}
		return err
	}
	if sourceOwnerActorID != ownerActorID {
		return ErrActivationAnalysisInvalid
	}
	if err := validateInitializationTemplate(ctx, a.DB.Pool(), ownerActorID, decodeObject(evidence), false); err != nil {
		return err
	}
	if err := a.DB.Pool().QueryRow(ctx, `SELECT id FROM public.fluctlight_initialization_sources WHERE owner_actor_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, ownerActorID).Scan(&latestSourceID); err != nil {
		return err
	}
	if latestSourceID != sourceID {
		return ErrActivationAnalysisStale
	}
	var used bool
	if err := a.DB.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.fluctlight_initialization_source_links WHERE source_id=$1)`, sourceID).Scan(&used); err != nil {
		return err
	}
	if used {
		return ErrActivationAnalysisConflict
	}
	return nil
}

func validInitializationSourceID(sourceID string) bool {
	const prefix = "initialization_source_"
	return strings.HasPrefix(sourceID, prefix) && len(sourceID) == len(prefix)+32
}

func lockInitializationOwnerTx(ctx context.Context, tx pgx.Tx, ownerActorID string) error {
	var lockedOwnerActorID string
	err := tx.QueryRow(ctx, `SELECT human_actor_id FROM public.owner_accounts WHERE human_actor_id=$1 FOR UPDATE`, ownerActorID).Scan(&lockedOwnerActorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthorized
	}
	return err
}

func linkInitializationSourceTx(ctx context.Context, tx pgx.Tx, ownerActorID, fluctlightID, foundationRevisionID, sourceID string) error {
	if err := lockInitializationOwnerTx(ctx, tx, ownerActorID); err != nil {
		return err
	}
	var sourceOwnerActorID string
	var evidence []byte
	err := tx.QueryRow(ctx, `SELECT owner_actor_id,classification_evidence FROM public.fluctlight_initialization_sources WHERE id=$1 FOR UPDATE`, sourceID).Scan(&sourceOwnerActorID, &evidence)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && sourceOwnerActorID != ownerActorID) {
		return ErrActivationAnalysisInvalid
	}
	if err != nil {
		return err
	}
	if err := validateInitializationTemplate(ctx, tx, ownerActorID, decodeObject(evidence), true); err != nil {
		return err
	}
	var latestSourceID string
	if err := tx.QueryRow(ctx, `SELECT id FROM public.fluctlight_initialization_sources WHERE owner_actor_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1 FOR UPDATE`, ownerActorID).Scan(&latestSourceID); err != nil {
		return err
	}
	if latestSourceID != sourceID {
		return ErrActivationAnalysisStale
	}
	command, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_initialization_source_links(source_id,fluctlight_id,foundation_revision_id) VALUES($1,$2,$3) ON CONFLICT(source_id) DO NOTHING`, sourceID, fluctlightID, foundationRevisionID)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrActivationAnalysisConflict
	}
	return nil
}

func validateInitializationSourceReplayTx(ctx context.Context, tx pgx.Tx, ownerActorID, fluctlightID, sourceID, activationDigest string, provenance map[string]any) error {
	if err := lockInitializationOwnerTx(ctx, tx, ownerActorID); err != nil {
		return err
	}
	var sourceOwnerActorID, linkedFluctlightID string
	err := tx.QueryRow(ctx, `SELECT s.owner_actor_id,l.fluctlight_id FROM public.fluctlight_initialization_sources AS s JOIN public.fluctlight_initialization_source_links AS l ON l.source_id=s.id WHERE s.id=$1 FOR UPDATE OF s,l`, sourceID).Scan(&sourceOwnerActorID, &linkedFluctlightID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (sourceOwnerActorID != ownerActorID || linkedFluctlightID != fluctlightID)) {
		return ErrActivationAnalysisConflict
	}
	if err != nil {
		return err
	}
	if existingDigest := stringValue(provenance["initialization_activation_digest"]); existingDigest != "" && existingDigest != activationDigest {
		return ErrConflict
	}
	return nil
}

func ensureCreationLifecycleIntentsTx(ctx context.Context, tx pgx.Tx, fluctlightID string, now time.Time) error {
	if _, err := ensureWardrobePreparationTx(ctx, tx, fluctlightID, "initialization:"+fluctlightID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO public.platform_workflow_intents(
			intent_id,workflow_id,task_queue,intent_type,payload
		) VALUES ($1,$2,'lifecycle','schedule.current_day',$3)
		ON CONFLICT(intent_id) DO NOTHING`,
		"schedule_intent:"+fluctlightID,
		"schedule:"+fluctlightID,
		jsonBytes(map[string]any{"fluctlight_id": fluctlightID}),
	); err != nil {
		return err
	}
	wakeDue := now.UTC().Add(wakeUpFirstIdleDelay)
	command, err := tx.Exec(ctx, `
		INSERT INTO public.platform_workflow_intents(
			intent_id,workflow_id,task_queue,intent_type,payload,status,next_attempt_at
		) VALUES($1,$2,'lifecycle','wake_up.current',$3,'pending',$4)
		ON CONFLICT(intent_id) DO UPDATE SET
			next_attempt_at=COALESCE(public.platform_workflow_intents.next_attempt_at,excluded.next_attempt_at)`,
		"wake_up_intent:"+fluctlightID,
		"wake_up:"+fluctlightID,
		jsonBytes(map[string]any{"fluctlight_id": fluctlightID, "cycle": 0}),
		wakeDue,
	)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return errors.New("wake_up_intent_not_written")
	}
	return nil
}

func initialPersonalityProfileID(corePersona map[string]any) string {
	system := mapValue(corePersonaData(corePersona)["personality_system"])
	if active := strings.TrimSpace(stringValue(system["active_profile_id"])); active != "" {
		return active
	}
	for _, raw := range arrayValue(system["profiles"]) {
		if id := strings.TrimSpace(stringValue(mapValue(raw)["id"])); id != "" {
			return id
		}
	}
	return "default"
}

func (a *App) insertDirectConversation(ctx context.Context, tx pgx.Tx, ownerID, fluctlightID string) error {
	conversationID := randomID("conversation_")
	if _, err := tx.Exec(ctx, `INSERT INTO public.conversations (id,created_by_actor_id,title,revision) VALUES ($1,$2,NULL,0)`, conversationID, ownerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.conversation_heads (conversation_id,next_sequence) VALUES ($1,1)`, conversationID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.conversation_participants (conversation_id,actor_id,role,status) VALUES ($1,$2,'owner','active'),($1,$3,'member','active')`, conversationID, ownerID, fluctlightID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.conversation_read_positions (conversation_id,actor_id) VALUES ($1,$2),($1,$3)`, conversationID, ownerID, fluctlightID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_direct_conversations (owner_actor_id,fluctlight_actor_id,conversation_id) VALUES ($1,$2,$3)`, ownerID, fluctlightID, conversationID)
	return err
}

// EnsureDirectConversation preserves the public get-or-create contract for an
// owner/persona pair. It is safe to call concurrently because the pair is a
// primary key and the conversation projection is created in the same tx.
func (a *App) EnsureDirectConversation(ctx context.Context, ownerID, fluctlightID string) (string, error) {
	if _, err := a.DB.GetFluctlight(ctx, fluctlightID, ownerID); err != nil {
		return "", err
	}
	var id string
	err := withTransaction(ctx, a.DB.Pool(), func(tx pgx.Tx) error {
		// Lock the stable pair authority even when the mapping does not exist yet.
		if _, err := tx.Exec(ctx, `SELECT id FROM public.fluctlights WHERE id=$1 AND created_by_actor_id=$2 FOR UPDATE`, fluctlightID, ownerID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT conversation_id FROM public.fluctlight_direct_conversations WHERE owner_actor_id=$1 AND fluctlight_actor_id=$2`, ownerID, fluctlightID).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := a.insertDirectConversation(ctx, tx, ownerID, fluctlightID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT conversation_id FROM public.fluctlight_direct_conversations WHERE owner_actor_id=$1 AND fluctlight_actor_id=$2`, ownerID, fluctlightID).Scan(&id)
	})
	return id, err
}

func (a *App) insertAgency(ctx context.Context, tx pgx.Tx, fluctlightID, actorID string, goals, intentions []any, profileIDs map[string]struct{}) error {
	if err := ensureGoalSetTx(ctx, tx, fluctlightID); err != nil {
		return err
	}
	permission, err := a.evaluateAutonomyPolicyWithReader(ctx, tx, fluctlightID, "capability", a.now(), "", false)
	if err != nil {
		return err
	}
	goalIDs := make([]string, len(goals))
	goalAuthorities := make([]GoalAuthority, len(goals))
	for index, raw := range goals {
		item := mapValue(raw)
		goalIDs[index] = fmt.Sprintf("goal_initial_%s_%d", fluctlightID, index)
		profileID, err := initializationScopeProfileID(item, "initial_goal_profile_invalid", profileIDs)
		if err != nil {
			return err
		}
		scope := firstString(item["scope"], "general")
		if scope != "general" && scope != "relationship" {
			scope = "general"
		}
		targetActorIDValue := resolveInitializationActorRef(stringValue(item["target_actor_id"]), actorID, fluctlightID)
		if scope == "relationship" && targetActorIDValue == "" {
			targetActorIDValue = actorID
		}
		if targetActorIDValue != "" {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.actors WHERE id=$1 AND status='active')`, targetActorIDValue).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				targetActorIDValue = actorID
			}
		}
		description := strings.TrimSpace(stringValue(item["description"]))
		if description == "" {
			continue
		}
		criteria := decisionServiceRefValues(item["success_criteria"])
		importance := boundedNumber(item["importance"], 0.5)
		urgency := boundedNumber(item["urgency"], 0.5)
		evidence := []string{"foundation:" + fluctlightID}
		goal := GoalAuthority{
			EntityID: goalIDs[index], SchemaVersion: goalAuthoritySchemaVersion, Ref: "goal:ctx_" + stableDigest(goalIDs[index]),
			FluctlightID: fluctlightID, ProfileID: profileID, DesiredOutcome: description, SuccessCriteria: criteria,
			Motivation: firstString(item["motivation"], description), Scope: scope, TargetActorID: targetActorIDValue,
			Importance: importance, Urgency: urgency, Progress: 0, NeedsReflection: len(criteria) == 0,
			Status: GoalActive, Revision: 1, EvidenceRefs: evidence,
		}
		var activeCount, capacity int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.fluctlight_goals WHERE fluctlight_id=$1 AND status='active'),max_active_goals FROM public.goal_set_policies WHERE fluctlight_id=$1`, fluctlightID).Scan(&activeCount, &capacity); err != nil {
			return err
		}
		if !permission.Allowed || activeCount >= capacity {
			goal.Status = GoalCandidate
		}
		sourceID := firstString(item["source_id"], goalIDs[index])
		var importedID string
		if err := tx.QueryRow(ctx, `SELECT goal_id FROM public.goal_initial_imports WHERE fluctlight_id=$1 AND source_id=$2`, fluctlightID, sourceID).Scan(&importedID); err == nil {
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var equivalentID, equivalentStatus string
		equivalentErr := tx.QueryRow(ctx, `SELECT id,status FROM public.fluctlight_goals WHERE fluctlight_id=$1 AND COALESCE(profile_id,'')=$2 AND COALESCE(target_actor_id,'')=$3 AND scope=$4 AND lower(trim(desired_outcome))=lower(trim($5)) ORDER BY created_at,id LIMIT 1`, fluctlightID, profileID, targetActorIDValue, scope, description).Scan(&equivalentID, &equivalentStatus)
		if equivalentErr == nil {
			if _, err := tx.Exec(ctx, `INSERT INTO public.goal_initial_imports(fluctlight_id,source_id,input_version,goal_id,result) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, fluctlightID, sourceID, stableDigest(jsonString(item)), equivalentID, "linked_existing:"+equivalentStatus); err != nil {
				return err
			}
			continue
		}
		if !errors.Is(equivalentErr, pgx.ErrNoRows) {
			return equivalentErr
		}
		created, record, err := CreateGoalAuthority(goal, evidence, a.now().UTC())
		if err != nil {
			return err
		}
		if _, err := persistGoalAuthorityTx(ctx, tx, nil, created, record, "goal:initial:"+goalIDs[index]); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.goal_initial_imports(fluctlight_id,source_id,input_version,goal_id,result) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, fluctlightID, sourceID, stableDigest(jsonString(item)), created.EntityID, string(created.Status)); err != nil {
			return err
		}
		goalAuthorities[index] = created
	}
	for index, raw := range intentions {
		item := mapValue(raw)
		profileID, _ := initializationScopeProfileID(item, "initial_intention_profile_invalid", profileIDs)
		action := strings.TrimSpace(stringValue(item["action"]))
		if action == "" {
			continue
		}
		var goalEntityID, goalRef string
		if len(goalIDs) > 0 {
			goalIndex := intValue(item["goal_index"])
			if goalIndex < 0 || goalIndex >= len(goalIDs) {
				goalIndex = 0
			}
			var goalProfileID string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(profile_id,'') FROM public.fluctlight_goals WHERE id=$1 AND fluctlight_id=$2`, goalIDs[goalIndex], fluctlightID).Scan(&goalProfileID); err == nil {
				if goalProfileID != profileID {
					profileID = goalProfileID
				}
				if goalAuthorities[goalIndex].Status == GoalActive {
					goalEntityID = goalIDs[goalIndex]
					goalRef = goalAuthorities[goalIndex].Ref
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		intentionID := fmt.Sprintf("intention_initial_%s_%d", fluctlightID, index)
		evidence := []string{"foundation:" + fluctlightID}
		intention := IntentionAuthority{
			EntityID: intentionID, GoalEntityID: goalEntityID, SchemaVersion: intentionAuthoritySchemaVersion,
			Ref: "intention:ctx_" + stableDigest(intentionID), FluctlightID: fluctlightID, ProfileID: profileID,
			GoalRef: goalRef, ActionIntent: action, ExpectedOutcome: firstString(item["expected_outcome"], action),
			CapabilityConstraints: decisionServiceRefValues(item["capability_constraints"]), Trigger: TypedIntentionTrigger{Type: IntentionTriggerSemantic},
			Expiration: a.now().UTC().Add(24 * time.Hour), Confidence: boundedNumber(item["confidence"], 0.5),
			Status: IntentionCandidate, Revision: 1, EvidenceRefs: evidence,
		}
		created, record, err := CreateIntentionAuthority(intention, evidence, a.now().UTC())
		if err != nil {
			return err
		}
		if _, err := persistIntentionAuthorityTx(ctx, tx, nil, created, record, "intention:initial:"+intentionID); err != nil {
			return err
		}
	}
	return requestGoalPlanningTx(ctx, tx, fluctlightID, "initialization:"+fluctlightID, "initialization_completed", nil)
}

// initializationScopeProfileID resolves the declared scope of one initialization
// item (goal / intention / relationship).
//
// An absent profile_id means the SHARED scope, not the initial profile. Binding
// it to the initial profile would make a shared declaration invisible after the
// first switch or takeover, even though every reader already treats an empty
// profile_id as shared (`filterActiveProfileRows`, `selectActiveProfileRelationships`,
// `relationship_edit.go`). The returned value is "" for the shared scope and the
// caller persists it as SQL NULL.
func initializationScopeProfileID(item map[string]any, invalidCode string, profileIDs map[string]struct{}) (string, error) {
	profileID := strings.TrimSpace(stringValue(item["profile_id"]))
	if profileID == "" {
		return "", nil
	}
	if _, ok := profileIDs[profileID]; !ok {
		return "", errors.New(invalidCode)
	}
	return profileID, nil
}

func resolveInitializationActorRef(value, humanActorID, fluctlightID string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "actor_user", "user", "player", "master", "owner", "human":
		return humanActorID
	case "actor_self", "self", "fluctlight":
		return fluctlightID
	default:
		return strings.TrimSpace(value)
	}
}

// resolveConversationActorAlias maps provider-facing group aliases back to
// real Actor IDs using the authoritative participant order. The model sees
// actor_user/actor_self/actor_b...; persistence and capability lookup always
// operate on the real IDs.
func (a *App) resolveConversationActorAlias(ctx context.Context, conversationID, humanActorID, fluctlightID, value string) string {
	value = strings.TrimSpace(value)
	if value == "actor_user" {
		return humanActorID
	}
	if value == "actor_self" {
		return fluctlightID
	}
	if !strings.HasPrefix(value, "actor_") || len(value) != len("actor_")+1 {
		return value
	}
	index := int(value[len(value)-1] - 'b')
	if index < 0 {
		return value
	}
	rows, err := a.DB.Pool().Query(ctx, `SELECT actor_id FROM public.conversation_participants WHERE conversation_id=$1 AND status='active' ORDER BY joined_at,actor_id`, conversationID)
	if err != nil {
		return value
	}
	defer rows.Close()
	others := make([]string, 0)
	for rows.Next() {
		var actorID string
		if rows.Scan(&actorID) != nil {
			return value
		}
		if actorID != humanActorID && actorID != fluctlightID {
			others = append(others, actorID)
		}
	}
	if index < len(others) {
		return others[index]
	}
	return value
}

func (a *App) insertRelationshipSeeds(ctx context.Context, tx pgx.Tx, fluctlightID, humanActorID string, foundation map[string]any, profileIDs map[string]struct{}) error {
	seeds := arrayValue(foundation["initial_relationships"])
	if len(seeds) == 0 {
		lifeProfile := mapValue(mapValue(foundation["core_persona"])["life_profile"])
		seeds = arrayValue(lifeProfile["relationship_seeds"])
	}
	for index, raw := range seeds {
		item := mapValue(raw)
		profileID, err := initializationScopeProfileID(item, "initial_relationship_profile_invalid", profileIDs)
		if err != nil {
			return err
		}
		target := resolveInitializationActorRef(stringValue(item["target_actor_id"]), humanActorID, fluctlightID)
		if target == "" {
			return errors.New("initial_relationship_target_required")
		}
		if target != humanActorID {
			return errors.New("initial_relationship_target_not_actor_user")
		}
		var actorType, status string
		if err := tx.QueryRow(ctx, `SELECT actor_type,status FROM public.actors WHERE id=$1`, target).Scan(&actorType, &status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		if status != "active" || (actorType != "human" && actorType != "fluctlight") {
			continue
		}
		role, err := normalizeRelationshipRole(item["role"])
		if err != nil {
			role = map[string]any{"label": "unknown", "addressing": map[string]any{}}
		}
		metrics, err := validateRelationshipMetrics(item["metrics"])
		if err != nil {
			metrics = map[string]any{}
		}
		metrics, _ = withRelationshipBaseline(metrics, actorType)
		trend := firstString(item["trend"], "stable")
		if trend != "improving" && trend != "stable" && trend != "declining" {
			trend = "stable"
		}
		refs := arrayValue(item["evidence_refs"])
		provenance := map[string]any{"source": "initialization", "evidence_refs": refs}
		relationshipID := "relationship_" + stableDigest(fluctlightID+":"+profileID+":"+target)
		if _, err := tx.Exec(ctx, `INSERT INTO public.relationships(id,owner_fluctlight_id,profile_id,target_actor_id,role,metrics,trend,summary,emotional_association,provenance,revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,0) ON CONFLICT (id) DO NOTHING`, relationshipID, fluctlightID, nullableString(profileID), target, jsonBytes(role), jsonBytes(metrics), trend, nullableString(stringValue(item["summary"])), jsonBytes(mapValue(item["emotional_association"])), jsonBytes(provenance)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO public.relationship_revisions(id,relationship_id,revision,base_revision,role,metrics,trend,summary,emotional_association,evidence_refs,actor_id,idempotency_key) VALUES($1,$2,0,0,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, "relationship_revision_"+stableDigest(fluctlightID+":"+profileID+":"+target+":initial"), relationshipID, jsonBytes(role), jsonBytes(metrics), trend, nullableString(stringValue(item["summary"])), jsonBytes(mapValue(item["emotional_association"])), jsonBytes(refs), fluctlightID, "relationship-initialization:"+fluctlightID+":"+profileID+":"+target+":"+fmt.Sprint(index)); err != nil {
			return err
		}
	}
	return nil
}
