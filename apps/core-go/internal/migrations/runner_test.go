package migrations

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestReleasedProjectHealthMigrationIsImmutable(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(projectHealthEvolutionMigrationSQL)))
	const expected = "09bfe3f6d1f7113fd8f298bef421c86ba54afd56ed533dff2929e880a23703e5"
	if digest != expected {
		t.Fatalf("0027_project_health_evolution was rewritten: digest=%s", digest)
	}
}

func TestReleasedAffectCanonicalMigrationIsImmutable(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(affectCanonicalMigrationSQL)))
	const expected = "df5c7c8d6be6739920e535018efdf00e4182ce77a9771932884a58356b523b83"
	if digest != expected {
		t.Fatalf("0028_affect_canonical was rewritten: digest=%s", digest)
	}
}

func TestReleasedMemoryLifecycleMigrationIsImmutable(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(memoryLifecycleMigrationSQL)))
	const expected = "b5f66b3c0e4b331b7c3ffe2f91f050237aa4b8ecc9243fc309fca548ea8e8219"
	if digest != expected {
		t.Fatalf("0029_memory_lifecycle was rewritten: digest=%s", digest)
	}
}

func TestReleasedLifeContextRevisionMigrationIsImmutable(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(lifeContextRevisionMigrationSQL)))
	const expected = "168cbb86b84bfaf76dc7a13d654d7e964d80214a3984571be767e5c5fc27270b"
	if digest != expected {
		t.Fatalf("0030_life_context_revision was rewritten: digest=%s", digest)
	}
}

func TestReleasedEvolutionAuthorityMigrationIsImmutable(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(evolutionAuthorityMigrationSQL)))
	const expected = "0ded302af878cd0c5b5c4d544b61b9c1f976b1004061ac9ecd55655e900bb4b5"
	if digest != expected {
		t.Fatalf("0031_evolution_authority was rewritten: digest=%s", digest)
	}
}

func TestCompatibilitySQLDoesNotWriteGeneratedSearchDocument(t *testing.T) {
	if strings.Contains(compatibilitySQL, "UPDATE public.memories SET search_document") {
		t.Fatal("compatibility SQL must not update the generated memories.search_document column")
	}
}

func TestPersonalityGrowthSchemaIncludesTypedSlotsAndCapabilityRequests(t *testing.T) {
	for _, table := range []string{"cognition_appraisals", "cognition_internal_dynamics", "cognition_action_outcomes", "fluctlight_drive_slots", "fluctlight_preference_slots", "fluctlight_trigger_preferences", "fluctlight_visual_identities", "fluctlight_visual_identity_revisions", "fluctlight_visual_identity_sessions", "fluctlight_visual_identity_attempts", "fluctlight_visual_identity_timeline", "fluctlight_developing_self_claims", "fluctlight_developing_self_revisions", "capability_requests"} {
		if !strings.Contains(schemaSQL, "public."+table) {
			t.Fatalf("schemaSQL is missing %s", table)
		}
	}
	assertCurrentAdditiveChain(t)
	if LifePlacePreviousHead != "0065_world_catalog" || WorldCatalogPreviousHead != "0064_world_runtime" || WorldRuntimePreviousHead != "0063_goal_agent_cadence" || GoalAgentCadencePreviousHead != "0062_reply_media" || ReplyMediaPreviousHead != "0061_fact_only_reply" || FactOnlyReplyPreviousHead != "0060_media_kev" || MediaSystemOnePreviousHead != "0059_fact_generation_provenance" || FactGenerationProvenancePreviousHead != "0058_semantic_fact_generation" || SemanticFactGenerationPreviousHead != "0057_logical_agent_leases" || LogicalAgentLeasesPreviousHead != "0056_kev_decisions" || SystemOneDecisionsPreviousHead != "0055_goal_planner_cadence" || GoalPlannerCadencePreviousHead != "0054_goal_planner" || GoalPlannerPreviousHead != "0053_goal_reconciliation" || GoalReconciliationPreviousHead != "0052_goal_governance" || GoalGovernancePreviousHead != "0051_goal_closure" || GoalClosurePreviousHead != "0050_goal_execution" || GoalExecutionPreviousHead != "0049_actor_user_background" || ActorUserBackgroundPreviousHead != "0048_proactive_topics" || ProactiveTopicsPreviousHead != "0047_history_repair" || HistoryRepairPreviousHead != "0046_diagnostic_pagination" || DiagnosticPaginationPreviousHead != "0045_runtime_summary" || RuntimeSummaryPreviousHead != "0044_inventory_usage" || InventoryUsagePreviousHead != "0043_actor_facts" || ActorFactsPreviousHead != "0042_conversation_daily_memory" || ConversationDailyMemoryPreviousHead != "0041_agent_run_diagnostics" || AgentRunDiagnosticsPreviousHead != "0040_activity_authority" || ActivityAuthorityPreviousHead != "0039_message_time" || MessageTimePreviousHead != "0038_scheduled_actions" || ScheduledActionPreviousHead != MemoryProvenanceHead || PreviousHead != EffectiveLifeHead || EffectiveLifeHead != "0036_effective_life" || WorkingPersonaHead != "0035_working_persona" {
		t.Fatalf("Head = %q", Head)
	}
}

func TestPostgresAgentRunDiagnosticsUpgrades0040Additively(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES('agent-upgrade-owner','human','active'),('agent-upgrade-fluctlight','fluctlight','active'); INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES('agent-upgrade-fluctlight','agent-upgrade-owner','blank_slate','active','{}','{}','{}','{}','{}','{}'); INSERT INTO public.agent_runs(fluctlight_id,agent_id,run_id,input_digest,status,error_detail,result) VALUES('agent-upgrade-fluctlight','conversation_cognition','old-run','old-digest','failed','old failure','{"old":true}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE public.agent_runs DROP COLUMN correlation_id,DROP COLUMN failure_stage,DROP COLUMN failure_code`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1`, AgentRunDiagnosticsPreviousHead); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='agent_runs' AND column_name IN ('correlation_id','failure_stage','failure_code')`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("Agent diagnostics columns = %d: %v", count, err)
	}
	var head string
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&head); err != nil || head != Head {
		t.Fatalf("migration head = %q: %v", head, err)
	}
	var status, digest, detail, correlation, stage, code string
	var result []byte
	if err := pool.QueryRow(ctx, `SELECT status,input_digest,error_detail,result,correlation_id,failure_stage,failure_code FROM public.agent_runs WHERE run_id='old-run'`).Scan(&status, &digest, &detail, &result, &correlation, &stage, &code); err != nil || status != "failed" || digest != "old-digest" || detail != "old failure" || string(result) != `{"old": true}` || correlation != "" || stage != "" || code != "" {
		t.Fatalf("legacy Agent run changed during migration: status=%q digest=%q detail=%q result=%s correlation=%q stage=%q code=%q err=%v", status, digest, detail, result, correlation, stage, code, err)
	}
}

func TestWorkingPersonaMigrationKeepsSourceAndRulesVersions(t *testing.T) {
	for _, fragment := range []string{"fluctlight_working_personas", "source_revision", "source_hash", "overlay_revision", "rules_version", "budget_runes", "compiled_json", "PRIMARY KEY(fluctlight_id,profile_id)"} {
		if !strings.Contains(workingPersonaSchemaSQL, fragment) {
			t.Fatalf("Working Persona migration missing %q", fragment)
		}
	}
}

func TestEffectiveLifeMigrationDeclaresSharedStateAndEventProvenance(t *testing.T) {
	for _, fragment := range []string{
		"fluctlight_appearance_states", "fluctlight_appearance_revisions", "fluctlight_wardrobe_states",
		"fluctlight_wardrobe_items", "fluctlight_wardrobe_outfits", "fluctlight_wardrobe_outfit_items",
		"fluctlight_worn_items", "fluctlight_profile_habits", "fluctlight_profile_habit_revisions",
		"fluctlight_life_activity_runs", "source_kind", "source_ref", "not_before", "context_stale_at_completion",
		"'start','retry'",
	} {
		if !strings.Contains(effectiveLifeSchemaSQL, fragment) {
			t.Fatalf("effective life migration missing %q", fragment)
		}
	}
}

func TestPostgresEffectiveLifeMigrationUpgrades0035WithoutChangingFoundation(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	applyReleasedMigrationFixture(t, ctx, pool, "0035_working_persona")
	if _, err := pool.Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES('effective-upgrade-owner','human','active'),('effective-upgrade-fluctlight','fluctlight','active');
INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES('effective-upgrade-fluctlight','effective-upgrade-owner','blank_slate','active','{"identity":{"name":"旧实例"}}','{"name":"旧实例"}','{}','{}','{}','{}');`); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatalf("0035→0036: %v", err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatalf("0036 rerun: %v", err)
	}
	var head, name string
	var tables int
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&head); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT core_persona->'identity'->>'name' FROM public.fluctlights WHERE id='effective-upgrade-fluctlight'`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_class WHERE oid IN (to_regclass('public.fluctlight_appearance_states'),to_regclass('public.fluctlight_wardrobe_items'),to_regclass('public.fluctlight_life_activity_runs'))`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if head != Head || name != "旧实例" || tables != 3 {
		t.Fatalf("upgrade lost Foundation or tables: head=%s name=%s tables=%d", head, name, tables)
	}
}

func TestInitializationSourceMigrationIsAppendOnlyAndOwnerScoped(t *testing.T) {
	if InitializationSourceHead != "0033_initialization_source" || ToolExecutionSourceHead != "0034_tool_execution_source" {
		t.Fatalf("initialization source migration chain tool=%q initialization=%q", ToolExecutionSourceHead, InitializationSourceHead)
	}
	for _, fragment := range []string{
		"fluctlight_initialization_sources", "fluctlight_initialization_source_links",
		"owner_actor_id", "source_text", "source_digest", "correlation_id",
		"provider_endpoint_id", "model_id", "prompt_version", "schema_version",
		"classification_evidence", "field_derivations", "coverage", "structured_projection",
		"foundation_revision_id", "projection_digest", "linked_at",
		"trg_initialization_source_immutable", "trg_initialization_source_link_immutable", "BEFORE UPDATE OR DELETE",
	} {
		if !strings.Contains(initializationSourceSchemaSQL, fragment) {
			t.Fatalf("initialization source schema missing %q", fragment)
		}
	}
	for _, forbidden := range []string{"UPDATE public.fluctlight_initialization_sources", "DELETE FROM public.fluctlight_initialization_sources"} {
		if strings.Contains(initializationSourceSchemaSQL, forbidden) {
			t.Fatalf("immutable initialization source schema contains %q", forbidden)
		}
	}
}

func TestPostgresInitializationSourceMigrationFromPreviousHead(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	applyEvolutionHeadPromptContextFixture(t, ctx, pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, promptContextMemoryMigrationSQL); err != nil {
		t.Fatal(err)
	}
	if command, err := tx.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1 WHERE version_num=$2`, PromptContextMemoryHead, EvolutionAuthorityHead); err != nil || command.RowsAffected() != 1 {
		t.Fatalf("prepare previous migration head rows=%d err=%v", command.RowsAffected(), err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var beforeSources *string
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.fluctlight_initialization_sources')::text`).Scan(&beforeSources); err != nil || beforeSources != nil {
		t.Fatalf("previous head unexpectedly contains initialization source table: table=%v err=%v", beforeSources, err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatalf("current-head rerun: %v", err)
	}
	var head string
	var sources, links *string
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&head); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.fluctlight_initialization_sources')::text,to_regclass('public.fluctlight_initialization_source_links')::text`).Scan(&sources, &links); err != nil {
		t.Fatal(err)
	}
	if head != Head || sources == nil || links == nil {
		t.Fatalf("initialization source migration head=%q sources=%v links=%v", head, sources, links)
	}
}

func TestPostgresToolExecutionSourceMigrationFromPreviousHeadPreservesInitializationSource(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	applyEvolutionHeadPromptContextFixture(t, ctx, pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, promptContextMemoryMigrationSQL); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, initializationSourceSchemaSQL); err != nil {
		t.Fatal(err)
	}
	if command, err := tx.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1 WHERE version_num=$2`, InitializationSourceHead, EvolutionAuthorityHead); err != nil || command.RowsAffected() != 1 {
		t.Fatalf("prepare 0033 migration head rows=%d err=%v", command.RowsAffected(), err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO public.actors(id,actor_type,status) VALUES('migration-source-owner','human','active');
INSERT INTO public.fluctlight_initialization_sources(
  id,owner_actor_id,correlation_id,source_text,source_digest,prompt_version,
  schema_version,classification,structured_projection,projection_digest
) VALUES(
  'migration-source','migration-source-owner','migration-source-correlation',
  'immutable initialization source','source-digest','initialization.v1',
  'initialization.schema.v2','single','{"identity":{"name":"摇光"}}','projection-digest'
);`); err != nil {
		t.Fatal(err)
	}

	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatalf("0034 current-head rerun: %v", err)
	}

	var head, sourceText, sourceDigest, projectionDigest, projection string
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&head); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT source_text,source_digest,projection_digest,structured_projection::text FROM public.fluctlight_initialization_sources WHERE id='migration-source'`).Scan(&sourceText, &sourceDigest, &projectionDigest, &projection); err != nil {
		t.Fatal(err)
	}
	var toolExecutions, agentRuns, reservations *string
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.tool_executions')::text,to_regclass('public.agent_runs')::text,to_regclass('public.tool_policy_reservations')::text`).Scan(&toolExecutions, &agentRuns, &reservations); err != nil {
		t.Fatal(err)
	}
	if head != Head || sourceText != "immutable initialization source" || sourceDigest != "source-digest" || projectionDigest != "projection-digest" || projection != `{"identity": {"name": "摇光"}}` {
		t.Fatalf("0033→0034 changed initialization source: head=%q text=%q source_digest=%q projection_digest=%q projection=%s", head, sourceText, sourceDigest, projectionDigest, projection)
	}
	if toolExecutions == nil || agentRuns == nil || reservations == nil {
		t.Fatalf("0033→0034 missing Tool execution schema: tool_executions=%v agent_runs=%v reservations=%v", toolExecutions, agentRuns, reservations)
	}
}

func TestPromptContextMemoryMigrationAddsRawHistorySourceContract(t *testing.T) {
	if PromptContextMemoryHead != "0032_prompt_context_memory" || EvolutionAuthorityHead != "0031_evolution_authority" {
		t.Fatalf("prompt context migration chain is invalid: previous=%q head=%q", EvolutionAuthorityHead, PromptContextMemoryHead)
	}
	for _, fragment := range []string{
		"conversation_messages ADD COLUMN IF NOT EXISTS turn_id",
		"conversation_messages ADD COLUMN IF NOT EXISTS source_fact_id",
		"conversation_messages ADD COLUMN IF NOT EXISTS correlation_id",
		"GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, text)) STORED",
		"uq_conversation_messages_sequence",
		"uq_cognition_inbox_sequence",
		"uq_conversation_messages_turn_kind",
		"ix_conversation_messages_source_fact",
		"ix_conversation_messages_search_document",
		"fk_conversation_messages_source_fact",
		"DEFERRABLE INITIALLY DEFERRED",
		"duplicate Conversation message sequence",
		"duplicate Cognition fact sequence",
	} {
		if !strings.Contains(promptContextMemoryMigrationSQL, fragment) {
			t.Fatalf("0032 Prompt Context migration missing %q", fragment)
		}
	}
	for _, forbidden := range []string{"DELETE FROM public.conversation_messages", "UPDATE public.conversation_messages SET text", "CREATE TABLE IF NOT EXISTS public.raw_history"} {
		if strings.Contains(promptContextMemoryMigrationSQL, forbidden) {
			t.Fatalf("0032 Prompt Context migration contains forbidden Raw History rewrite %q", forbidden)
		}
	}
}

func TestPromptContextMemoryMigrationAddsIndependentActiveMemoryAuthority(t *testing.T) {
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS public.active_memories",
		"CREATE TABLE IF NOT EXISTS public.active_memory_revisions",
		"CREATE TABLE IF NOT EXISTS public.active_memory_commands",
		"ck_active_memories_kind",
		"'future_event','commitment','temporary_context'",
		"ck_active_memories_status",
		"'active','completed','expired','superseded'",
		"ck_active_memories_time_precision",
		"'exact','part_of_day','date','range','unknown'",
		"ck_active_memories_unknown_time",
		"ck_active_memories_closed_state",
		"uq_active_memories_active_canonical",
		"uq_active_memory_revisions_revision",
		"uq_active_memory_commands_owner_idempotency",
		"fk_active_memories_source_fact",
		"fk_active_memory_commands_source_fact",
		"fk_active_memories_superseded_by",
		"DEFERRABLE INITIALLY DEFERRED",
		"ix_active_memories_owner_current",
		"ix_active_memories_conversation_current",
		"ix_active_memory_revisions_memory",
		"policy_version varchar(64) NOT NULL",
		"command jsonb NOT NULL",
	} {
		if !strings.Contains(promptContextMemorySchemaSQL, fragment) {
			t.Fatalf("0032 Prompt Context migration missing Active Memory contract %q", fragment)
		}
	}
	for _, forbidden := range []string{
		"ALTER TABLE public.memories ADD COLUMN active_memory",
		"CREATE TYPE active_memory",
		"DELETE FROM public.memories",
	} {
		if strings.Contains(promptContextMemorySchemaSQL, forbidden) {
			t.Fatalf("0032 Prompt Context migration conflates durable and Active Memory via %q", forbidden)
		}
	}
}

func TestPromptContextMemoryMigrationAddsSourceBoundedConversationSummaryProjection(t *testing.T) {
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS public.conversation_summaries",
		"owner_fluctlight_id varchar(128) NOT NULL",
		"conversation_id varchar(128) NOT NULL",
		"from_sequence integer NOT NULL",
		"to_sequence integer NOT NULL",
		"source_message_refs jsonb NOT NULL",
		"source_digest varchar(128) NOT NULL",
		"status IN ('active','superseded')",
		"supersedes_summary_id varchar(128)",
		"provider_endpoint_id varchar(128) NOT NULL",
		"provider_request_id varchar(128) NOT NULL",
		"prompt_version varchar(64) NOT NULL",
		"schema_version varchar(64) NOT NULL",
		"policy_version varchar(64) NOT NULL",
		"request_digest varchar(128) NOT NULL",
		"ck_conversation_summaries_window",
		"fk_conversation_summaries_conversation",
		"fk_conversation_summaries_supersedes",
		"DEFERRABLE INITIALLY DEFERRED",
		"uq_conversation_summaries_active_window",
		"ix_conversation_summaries_current",
		"ix_conversation_summaries_source_digest",
	} {
		if !strings.Contains(promptContextMemorySchemaSQL, fragment) {
			t.Fatalf("0032 Prompt Context migration missing Conversation Summary contract %q", fragment)
		}
	}
	for _, forbidden := range []string{
		"UPDATE public.conversation_messages SET text",
		"DELETE FROM public.conversation_messages",
		"CREATE TABLE IF NOT EXISTS public.summary_raw_history",
	} {
		if strings.Contains(promptContextMemorySchemaSQL, forbidden) {
			t.Fatalf("0032 Conversation Summary migration rewrites Raw History via %q", forbidden)
		}
	}
}

func TestPromptContextMemoryMigrationAddsValidatedModelPromptBudgets(t *testing.T) {
	for _, fragment := range []string{
		"context_window_tokens integer NOT NULL DEFAULT 65536",
		"max_input_tokens integer NOT NULL DEFAULT 49152",
		"prompt_budget_policy_version varchar(64) NOT NULL DEFAULT 'prompt-budget.v1'",
	} {
		if !strings.Contains(schemaSQL, fragment) && !strings.Contains(promptContextMemorySchemaSQL, fragment) {
			t.Fatalf("model prompt budget migration missing %q", fragment)
		}
	}
	if !strings.Contains(promptContextMemorySchemaSQL, "ALTER TABLE public.model_roles ADD COLUMN IF NOT EXISTS context_window_tokens") || !strings.Contains(promptContextMemorySchemaSQL, "ALTER TABLE public.model_roles ADD COLUMN IF NOT EXISTS max_input_tokens") || !strings.Contains(promptContextMemorySchemaSQL, "ALTER TABLE public.model_roles ADD COLUMN IF NOT EXISTS prompt_budget_policy_version") {
		t.Fatalf("0032 model prompt budget ALTER contract is incomplete: %s", promptContextMemorySchemaSQL)
	}
	if strings.Contains(schemaSQL, "ck_model_roles_prompt_budget") || strings.Contains(promptContextMemorySchemaSQL, "ck_model_roles_prompt_budget") {
		t.Fatal("self-repair schemaSQL / promptContextMemorySchemaSQL must not recreate ck_model_roles_prompt_budget")
	}
	if !strings.Contains(dropModelRolesPromptBudgetSQL, "ALTER TABLE public.model_roles DROP CONSTRAINT IF EXISTS ck_model_roles_prompt_budget") {
		t.Fatal("0122 migration does not drop ck_model_roles_prompt_budget")
	}
}

func TestLifecycleDiagnosticSchemaAddsCorrelationLookupIndexes(t *testing.T) {
	for _, fragment := range []string{
		"ix_diagnostic_events_fluctlight_created",
		"ix_diagnostic_events_correlation_created",
		"ix_diagnostic_events_lifecycle_intent",
		"ix_diagnostic_events_lifecycle_workflow",
		"ix_diagnostic_events_lifecycle_run",
		"ix_diagnostic_workflow_links_intent",
		"ix_diagnostic_workflow_links_workflow",
	} {
		if !strings.Contains(schemaSQL, fragment) {
			t.Fatalf("diagnostic schema missing lookup index %q", fragment)
		}
	}
}

func TestPromptContextMemoryMigrationAddsPromptDiagnosticsMetrics(t *testing.T) {
	for _, fragment := range []string{
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS fluctlight_id",
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS metrics jsonb NOT NULL DEFAULT '{}'",
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS estimated_input_tokens",
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS actual_prompt_tokens",
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS actual_completion_tokens",
		"diagnostic_model_runs ADD COLUMN IF NOT EXISTS latency_ms",
		"ix_diagnostic_model_runs_fluctlight_created",
		"ck_diagnostic_model_runs_prompt_metrics",
		"jsonb_typeof(metrics)='object'",
	} {
		if !strings.Contains(promptContextMemorySchemaSQL, fragment) {
			t.Fatalf("0032 prompt diagnostics migration missing %q", fragment)
		}
	}
}

func TestEvolutionAuthorityMigrationHasIndependentSchema(t *testing.T) {
	for _, fragment := range []string{
		"0031_evolution_authority is a clean-start cutover",
		"desired_outcome text",
		"success_criteria jsonb",
		"fluctlight_intention_attempts",
		"cognition_reflection_candidate_dispositions",
		"fluctlight_evolution_states",
		"fluctlight_evolution_overlays",
		"ck_reflection_proposal_authority_v2",
		"ck_evolution_overlay_authority_v1",
	} {
		if !strings.Contains(evolutionAuthorityMigrationSQL, fragment) {
			t.Fatalf("0031 evolution authority migration missing %q", fragment)
		}
	}
}

func TestLifeContextRevisionSchemaIncludesOwnerCommandReplayAuthority(t *testing.T) {
	for _, fragment := range []string{
		"public.life_context_commands",
		"command_type varchar(64) NOT NULL",
		"UNIQUE(fluctlight_id,idempotency_key)",
		"public.life_schedules ADD COLUMN IF NOT EXISTS result",
		"clean-start cutover",
		"ALTER COLUMN idempotency_key SET NOT NULL",
		"ALTER COLUMN request_digest SET NOT NULL",
		"ck_life_schedules_active_authority_v1",
		"ck_life_context_commands_v1",
		"fluctlight_life_authority_replay_ready_v1",
		"DEFERRABLE INITIALLY DEFERRED",
	} {
		if !strings.Contains(schemaSQL+lifeContextRevisionMigrationSQL, fragment) {
			t.Fatalf("Life Context schema is missing %q", fragment)
		}
	}
	if strings.Contains(lifeContextRevisionMigrationSQL, "life_context_repairs") {
		t.Fatal("clean-start Life Context migration must not retain a repair compatibility authority")
	}
}

func TestFreshSchemaDoesNotCreateLegacyActionResultAuthority(t *testing.T) {
	if strings.Contains(schemaSQL, "CREATE TABLE IF NOT EXISTS public.cognition_action_results") {
		t.Fatal("fresh schema must not create the legacy action-result authority")
	}
}

func TestCompositeActionSchemaIncludesMessageMediaTarget(t *testing.T) {
	if !strings.Contains(schemaSQL, "message_id varchar(128)") {
		t.Fatal("media_intents must persist a concrete conversation message target")
	}
	if !strings.Contains(compatibilitySQL, "ADD COLUMN IF NOT EXISTS message_id") {
		t.Fatal("compatibility SQL must add message_id for existing databases")
	}
	if !strings.Contains(compatibilitySQL, "ix_media_intents_message") {
		t.Fatal("compatibility SQL must index message targets")
	}
}

func TestMediaIntentSchemaIncludesQualityGateState(t *testing.T) {
	for _, fragment := range []string{
		"provider_prompt text",
		"quality_retry_count integer",
		"quality_retry_guidance text",
		"quality_retry_feedback jsonb NOT NULL DEFAULT '{}'::jsonb",
		"quality_verdict varchar(16)",
		"quality_candidate_sha256 varchar(128)",
		"quality_checked_at timestamptz",
	} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("media intent schema missing %q", fragment)
		}
	}
}

func TestPersonaLayerSchemaIncludesCanonicalStores(t *testing.T) {
	for _, fragment := range []string{
		"core_persona jsonb",
		"fluctlight_developing_self_claims",
		"fluctlight_developing_self_revisions",
		"ix_developing_self_claims_active",
	} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("persona layer schema missing %q", fragment)
		}
	}
}

func TestRelationshipGovernanceSchemaIncludesActorRoleAndGoalScope(t *testing.T) {
	for _, fragment := range []string{
		"role jsonb NOT NULL DEFAULT '{}'",
		"provenance jsonb NOT NULL DEFAULT '{}'",
		"scope varchar(32) NOT NULL DEFAULT 'general'",
		"target_actor_id varchar(128)",
	} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("relationship schema missing %q", fragment)
		}
	}
}

func TestPersonalityRuntimeSchemaExists(t *testing.T) {
	if !strings.Contains(schemaSQL, "fluctlight_personality_runtime") {
		t.Fatal("personality runtime table is missing")
	}
}

func TestPersonalityScopedAgencyRelationshipAndMemorySchema(t *testing.T) {
	for _, fragment := range []string{
		"fluctlight_goals (id varchar(128) PRIMARY KEY, fluctlight_id varchar(128) NOT NULL, profile_id varchar(128)",
		"fluctlight_intentions (id varchar(128) PRIMARY KEY, fluctlight_id varchar(128) NOT NULL, profile_id varchar(128)",
		"relationships (id varchar(128) PRIMARY KEY, owner_fluctlight_id varchar(128) NOT NULL, profile_id varchar(128)",
		"personality_perspectives jsonb NOT NULL DEFAULT '[]'",
		"ALTER TABLE public.memory_revisions ADD COLUMN IF NOT EXISTS personality_perspectives",
	} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("personality-scoped schema is missing %q", fragment)
		}
	}
}

func TestLLMQueueSchemaIncludesGenericBindingAndLifecycleFields(t *testing.T) {
	if CapabilityRuntimePreviousHead != "0025_llm_queue" {
		t.Fatalf("CapabilityRuntimePreviousHead = %q, want 0025_llm_queue", CapabilityRuntimePreviousHead)
	}
	for _, fragment := range []string{
		"binding_role varchar(64)",
		"scenario varchar(128)",
		"queued_at timestamptz",
		"started_at timestamptz",
		"completed_at timestamptz",
		"llm.queue",
		`"generated_concurrency":1`,
		"'generic_llm'",
	} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("LLM queue migration is missing %q", fragment)
		}
	}
}

func TestCapabilityRuntimeMigrationEnrichesOnlyExecutablePayloads(t *testing.T) {
	for _, fragment := range []string{"capability_runtime_version", "capability_invocations", "capability_context_snapshot", "cognition_frozen_actions", "autonomy_actions"} {
		if !strings.Contains(capabilityRuntimeMigrationSQL, fragment) {
			t.Fatalf("capability runtime migration is missing %q", fragment)
		}
	}
	if strings.Contains(compatibilitySQL, "Capability Runtime cutover") {
		t.Fatal("capability cutover must not run as compatibility SQL on every startup")
	}
	if !strings.Contains(capabilityRuntimeMigrationSQL, "status IN ('frozen','pending','claimed','started','running')") {
		t.Fatal("capability runtime migration must be active-row scoped")
	}
	for _, fragment := range []string{"RAISE EXCEPTION", "IS DISTINCT FROM 'object'", "jsonb_agg", "call_id", "capability_name", "- 'tool_calls'", "capability_results", "pg_temp.fluctlight_capability_snapshot", "pg_temp.fluctlight_capability_thin_arguments", "pg_temp.fluctlight_capability_required_arguments_present", "pg_temp.fluctlight_capability_context_complete", "pg_temp.fluctlight_capability_prepared_complete", "active workflow intent(s) without v2 action authority", "prepared_payload", "tool_results"} {
		if !strings.Contains(capabilityRuntimeMigrationSQL, fragment) {
			t.Fatalf("capability runtime migration missing strict fragment %q", fragment)
		}
	}
	for _, fragment := range []string{"f.payload ? 'capability_invocations' AND f.payload ? 'tool_calls'", "a.payload ? 'capability_invocations' AND a.payload ? 'tool_calls'", "f.provider_request_id", "a.provider_request_id", "(f.payload->'decision') - 'tool_calls'", "(a.payload->'decision') - 'tool_calls'"} {
		if !strings.Contains(capabilityRuntimeMigrationSQL, fragment) {
			t.Fatalf("capability runtime migration missing authority/provenance guard %q", fragment)
		}
	}
}

func TestScheduleCapabilitySchemaHasDatabaseIdempotencyBoundary(t *testing.T) {
	for _, fragment := range []string{"idempotency_key varchar(256)", "request_digest varchar(128)", "uq_life_schedules_idempotency"} {
		if !strings.Contains(schemaSQL+compatibilitySQL, fragment) {
			t.Fatalf("schedule capability idempotency schema missing %q", fragment)
		}
	}
}

func TestProjectHealthMigrationHasIndependentOutcomeAndDrainBoundary(t *testing.T) {
	for _, fragment := range []string{
		"cognition_action_outcomes",
		"UNIQUE(action_id,call_id)",
		"context_reference_version",
		"context_reference_index",
		"influences",
		"goal_refs",
		"intention_refs",
		"requires draining",
		"status IN ('frozen','pending','claimed','started','running')",
	} {
		if !strings.Contains(schemaSQL+projectHealthEvolutionMigrationSQL, fragment) {
			t.Fatalf("project health migration missing %q", fragment)
		}
	}
	if strings.Contains(compatibilitySQL, "project health evolution cutover") {
		t.Fatal("project health cutover must not run as recurring compatibility SQL")
	}
}

func TestAffectReconciliationUsesIndependentCanonicalRevision(t *testing.T) {
	for _, fragment := range []string{
		"fluctlight_affect_profiles",
		"fluctlight_affect_reconciliations",
		"preserve_numeric_subset_no_semantic_inference",
		"ck_fluctlight_inner_state_affect_ranges_v2",
		"uq_fluctlight_state_revisions_source",
		"drive_half_life_seconds",
		"canonical affect migration",
	} {
		if !strings.Contains(schemaSQL+projectHealthEvolutionMigrationSQL+affectCanonicalMigrationSQL, fragment) {
			t.Fatalf("canonical Affect migration missing %q", fragment)
		}
	}
	if strings.Contains(capabilityRuntimeMigrationSQL, "fluctlight_affect_profiles") || strings.Contains(capabilityRuntimeMigrationSQL, "project health affect reconciliation") {
		t.Fatal("Capability Runtime migration must not own Project Health affect state")
	}
}

func TestMigrationBridgeAcceptsOnlyReleasedHead(t *testing.T) {
	if ReleasedHead != "0020_media_provider_job" {
		t.Fatalf("ReleasedHead = %q", ReleasedHead)
	}
	if Head == ReleasedHead {
		t.Fatal("bridge head must differ from current Go head")
	}
	if PreviousHead != EffectiveLifeHead || EffectiveLifeHead == WorkingPersonaHead || WorkingPersonaHead == ToolExecutionSourceHead || ToolExecutionSourceHead == InitializationSourceHead || PreviousHead == Head || PromptContextMemoryHead == EvolutionAuthorityHead || EvolutionAuthorityHead == LifeContextRevisionHead || LifeContextRevisionHead == MemoryLifecycleHead || MemoryLifecycleHead == AffectCanonicalHead || AffectCanonicalHead == ProjectHealthHead || ProjectHealthHead == CapabilityRuntimeHead {
		t.Fatalf("Initialization/Prompt/Evolution/Life/Memory/Affect/Project Health migration chain is invalid: previous=%q prompt=%q evolution=%q life=%q memory=%q affect=%q project_health=%q head=%q", PreviousHead, PromptContextMemoryHead, EvolutionAuthorityHead, LifeContextRevisionHead, MemoryLifecycleHead, AffectCanonicalHead, ProjectHealthHead, Head)
	}
	if CapabilityRuntimePreviousHead != "0025_llm_queue" || CapabilityRuntimeHead != "0026_capability_runtime" {
		t.Fatalf("capability migration chain is invalid: previous=%q head=%q", CapabilityRuntimePreviousHead, CapabilityRuntimeHead)
	}
}

func TestLifeContextRevisionMigrationHasIndependentAuthority(t *testing.T) {
	for _, fragment := range []string{
		"life_events ADD COLUMN IF NOT EXISTS revision", "life_presence_overlays ADD COLUMN IF NOT EXISTS revision",
		"uq_life_presence_active", "uq_life_presence_idempotency", "ck_life_events_revision_v1",
		"ck_life_presence_revision_v1", "request_digest", "result jsonb",
	} {
		if !strings.Contains(schemaSQL+lifeContextRevisionMigrationSQL, fragment) {
			t.Fatalf("Life Context migration missing %q", fragment)
		}
	}
	if strings.Contains(memoryLifecycleMigrationSQL, "ck_life_events_revision_v1") || strings.Contains(affectCanonicalMigrationSQL, "ck_life_events_revision_v1") {
		t.Fatal("released 0028/0029 migrations must not own Life Context revision")
	}
}

func TestMemoryLifecycleMigrationHasGovernanceAndFailClosedCutover(t *testing.T) {
	for _, fragment := range []string{
		"memory_governance", "memory_lifecycle_repairs", "memory.lifecycle.repair.v1", "verifiable audited repair", "canonical_key", "request_digest", "superseded_by_memory_id",
		"uq_memories_active_canonical", "uq_memory_revisions_identity", "uq_memory_embeddings_current_tuple",
		"Memory lifecycle cutover requires audited repair", "memory.lifecycle.v2",
	} {
		if !strings.Contains(schemaSQL+memoryLifecycleMigrationSQL, fragment) {
			t.Fatalf("Memory lifecycle migration missing %q", fragment)
		}
	}
	if strings.Contains(affectCanonicalMigrationSQL, "memory_governance") || strings.Contains(projectHealthEvolutionMigrationSQL, "memory_governance") {
		t.Fatal("released 0027/0028 migrations must not own Memory lifecycle")
	}
}

func TestReplyMediaMigrationIsAdditiveAndIsolatedFromLegacyDispatcher(t *testing.T) {
	for _, required := range []string{"conversation_reply_drafts", "conversation_reply_actions", "conversation_reply_continuations", "expires_at", "execution_scope"} {
		if !strings.Contains(replyMediaSchemaSQL, required) {
			t.Fatalf("missing %s", required)
		}
	}
	for _, unsafe := range []string{"DROP TABLE", "DELETE FROM", "platform_workflow_intents", "ALTER COLUMN status"} {
		if strings.Contains(replyMediaSchemaSQL, unsafe) {
			t.Fatalf("unsafe/shared protocol migration %s", unsafe)
		}
	}
}

func TestMigrationHeadsFitAlembicVersionLimit(t *testing.T) {
	heads := []string{
		Head, DropModelRolesPromptBudgetPreviousHead, SystemOneNamingPreviousHead, MemoryRecallPreviousHead,
		MediaPublicationTimePreviousHead, ClaimEvidencePreviousHead, MediaSubmissionGuardPreviousHead,
		RuntimeSummarySnapshotPreviousHead, EmbeddingModelSnapshotPreviousHead, SegmentModelSnapshotPreviousHead,
		DailyModelSnapshotPreviousHead, GoalModelSnapshotPreviousHead, PersonaModelSnapshotPreviousHead,
		VisualModelSnapshotPreviousHead, MediaModelSnapshotPreviousHead, WardrobeModelSnapshotPreviousHead,
		ExpressionLearningPreviousHead, SummaryCorrectionPreviousHead, AgentModelSamplingPreviousHead,
		SystemOneOneMinutePreviousHead, WorldEventStartersPreviousHead, SharedWorldsPreviousHead,
		SerialLLMQueuePreviousHead, SystemOneTimeoutPreviousHead, DurableTurnDiagnosticsPreviousHead,
		GenericModelBudgetPreviousHead, OwnerSchedulesPreviousHead, WardrobeWorldStructurePreviousHead,
		PlaceDefaultsPreviousHead, BusinessBackupsPreviousHead, WorkflowControlsPreviousHead,
		DiagnosticOperationsPreviousHead, ConfigurationCommandsPreviousHead, MomentNPCInteractionsPreviousHead,
		MomentFeedPreviousHead, MediaLifecyclePreviousHead, RoleMediaReferencesPreviousHead,
		OwnerMediaRequestsPreviousHead, MediaReferenceGrantsPreviousHead, OwnerMediaPreviousHead,
		StudioOutfitsPreviousHead, WorldItemsPreviousHead, StudioFoundationPreviousHead,
		StudioVisualStylePreviousHead, StudioMediaPreviousHead, StudioJobsPreviousHead,
		WorldEventsPreviousHead, WorldEncounterRuntimePreviousHead, PromiseLifecyclePreviousHead,
		OutfitHistoryPreviousHead, InventoryManagementPreviousHead, VisualBriefPreviousHead,
		PersonaGovernancePreviousHead, SelfGovernancePreviousHead, DiaryPreviousHead,
		RoleAutonomyPreviousHead, NotificationCenterPreviousHead, LifePlacePreviousHead,
		WorldCatalogPreviousHead, WorldRuntimePreviousHead, GoalAgentCadencePreviousHead,
		GoalPlannerCadencePreviousHead, GoalPlannerPreviousHead, GoalReconciliationPreviousHead,
		GoalGovernancePreviousHead, GoalClosurePreviousHead, GoalExecutionPreviousHead,
		ActorUserBackgroundPreviousHead, ProactiveTopicsPreviousHead, HistoryRepairPreviousHead,
		DiagnosticPaginationPreviousHead, RuntimeSummaryPreviousHead, InventoryUsagePreviousHead,
		ActorFactsPreviousHead, ConversationDailyMemoryPreviousHead, AgentRunDiagnosticsPreviousHead,
		ActivityAuthorityPreviousHead, MessageTimePreviousHead, PreviousHead, MemoryProvenanceHead,
		EffectiveLifeHead, WorkingPersonaHead, ToolExecutionSourceHead, InitializationSourceHead,
		PromptContextMemoryHead, EvolutionAuthorityHead, LifeContextRevisionHead, MemoryLifecycleHead,
		AffectCanonicalHead, ProjectHealthHead, CapabilityRuntimeHead, CapabilityRuntimePreviousHead,
		ReleasedHead,
	}
	for _, head := range heads {
		if len(head) == 0 || len(head) > 32 {
			t.Fatalf("migration version %q has length %d (must be 1..32 for alembic_version.version_num)", head, len(head))
		}
	}
}
