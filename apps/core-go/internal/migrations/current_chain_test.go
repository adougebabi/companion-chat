package migrations

import "testing"

// New additive heads must retain every released predecessor and its immutable SQL.
func assertCurrentAdditiveChain(t *testing.T) {
	t.Helper()
	got := []string{Head, SerialLLMQueuePreviousHead, SystemOneTimeoutPreviousHead, DurableTurnDiagnosticsPreviousHead, GenericModelBudgetPreviousHead, OwnerSchedulesPreviousHead, WardrobeWorldStructurePreviousHead, PlaceDefaultsPreviousHead, BusinessBackupsPreviousHead, WorkflowControlsPreviousHead, DiagnosticOperationsPreviousHead, ConfigurationCommandsPreviousHead, MomentNPCInteractionsPreviousHead, MomentFeedPreviousHead, MediaLifecyclePreviousHead, RoleMediaReferencesPreviousHead, OwnerMediaRequestsPreviousHead, MediaReferenceGrantsPreviousHead, OwnerMediaPreviousHead, StudioOutfitsPreviousHead, WorldItemsPreviousHead, StudioFoundationPreviousHead, StudioVisualStylePreviousHead, StudioMediaPreviousHead, StudioJobsPreviousHead, WorldEventsPreviousHead, WorldEncounterRuntimePreviousHead, PromiseLifecyclePreviousHead, OutfitHistoryPreviousHead, InventoryManagementPreviousHead, VisualBriefPreviousHead, PersonaGovernancePreviousHead, SelfGovernancePreviousHead, DiaryPreviousHead, RoleAutonomyPreviousHead, NotificationCenterPreviousHead}
	want := []string{"0101_serial_llm_queue", "0100_kev_timeout", "0099_durable_turn_diagnostics", "0098_generic_model_budget", "0097_owner_schedules", "0096_wardrobe_world_structure", "0095_place_defaults", "0094_business_backups", "0093_workflow_controls", "0092_diagnostic_operations", "0091_configuration_commands", "0090_moment_npc_interactions", "0089_moment_feed", "0088_media_lifecycle", "0087_role_media_references", "0086_owner_media_requests", "0085_media_reference_grants", "0084_owner_media", "0083_studio_outfits", "0082_world_items", "0081_studio_foundation", "0080_studio_visual_style", "0079_studio_media", "0078_studio_jobs", "0077_world_events", "0076_world_encounter_runtime", "0075_promise_lifecycle", "0074_outfit_history", "0073_inventory_management", "0072_visual_brief", "0071_persona_governance", "0070_self_governance", "0069_diary", "0068_role_autonomy", "0067_notification_center", "0066_life_place"}
	got = append(got[:1], append([]string{SharedWorldsPreviousHead}, got[1:]...)...)
	got = append(got[:1], append([]string{WorldEventStartersPreviousHead}, got[1:]...)...)
	got = append(got[:1], append([]string{SystemOneOneMinutePreviousHead}, got[1:]...)...)
	got = append(got[:1], append([]string{AgentModelSamplingPreviousHead}, got[1:]...)...)
	want = append([]string{"0105_agent_model_sampling", "0104_kev_one_minute", "0103_world_event_starters", "0102_shared_worlds"}, want...)
	got = append(got[:1], append([]string{SummaryCorrectionPreviousHead}, got[1:]...)...)
	want = append([]string{"0106_summary_correction_guard"}, want...)
	got = append(got[:1], append([]string{ExpressionLearningPreviousHead}, got[1:]...)...)
	want = append([]string{"0107_expression_learning"}, want...)
	got = append(got[:1], append([]string{WardrobeModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0108_wardrobe_model_snapshot"}, want...)
	got = append(got[:1], append([]string{MediaModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0109_media_model_snapshot"}, want...)
	got = append(got[:1], append([]string{VisualModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0110_visual_model_snapshot"}, want...)
	got = append(got[:1], append([]string{PersonaModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0111_persona_model_snapshot"}, want...)
	got = append(got[:1], append([]string{GoalModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0112_goal_model_snapshot"}, want...)
	got = append(got[:1], append([]string{DailyModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0113_daily_model_snapshot"}, want...)
	got = append(got[:1], append([]string{SegmentModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0114_segment_model_snapshot"}, want...)
	got = append(got[:1], append([]string{EmbeddingModelSnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0115_embedding_model_snapshot"}, want...)
	got = append(got[:1], append([]string{RuntimeSummarySnapshotPreviousHead}, got[1:]...)...)
	want = append([]string{"0116_runtime_summary_snapshot"}, want...)
	got = append(got[:1], append([]string{MediaSubmissionGuardPreviousHead}, got[1:]...)...)
	want = append([]string{"0117_media_submission_guard"}, want...)
	got = append(got[:1], append([]string{ClaimEvidencePreviousHead}, got[1:]...)...)
	want = append([]string{"0118_claim_evidence_versions"}, want...)
	got = append(got[:1], append([]string{MediaPublicationTimePreviousHead}, got[1:]...)...)
	want = append([]string{"0119_media_publication_time"}, want...)
	got = append(got[:1], append([]string{MemoryRecallPreviousHead}, got[1:]...)...)
	want = append([]string{"0120_memory_recall_repair"}, want...)
	got = append(got[:1], append([]string{SystemOneNamingPreviousHead}, got[1:]...)...)
	want = append([]string{"0121_system_one"}, want...)
	got = append(got[:1], append([]string{DropModelRolesPromptBudgetPreviousHead}, got[1:]...)...)
	want = append([]string{"0122_drop_prompt_budget"}, want...)
	for i := range want {
		if len(got[i]) > 32 {
			t.Fatalf("additive chain[%d]=%q exceeds 32-char alembic_version limit (%d)", i, got[i], len(got[i]))
		}
		if got[i] != want[i] {
			t.Fatalf("additive chain[%d]=%q, want %q", i, got[i], want[i])
		}
	}
}
