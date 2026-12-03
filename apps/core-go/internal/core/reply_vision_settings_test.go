package core

import (
	"context"
	"testing"
)

func persistConversationReplyMode(t *testing.T, ctx context.Context, repository *PostgresRepository, mode string) {
	t.Helper()
	settings := defaultConversationReplySettings()
	settings.Mode = mode
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.runtime_settings(key,value_json) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value_json=EXCLUDED.value_json`, conversationReplySettingKey, jsonString(settings)); err != nil {
		t.Fatal(err)
	}
}

func TestReplyVisionSettingsAreIndependentAndDirectByDefault(t *testing.T) {
	if got := defaultConversationReplySettings(); got.Mode != "direct" {
		t.Fatalf("default mode = %q", got.Mode)
	}
	unset, _, err := (&App{}).conversationReplySettings(context.Background())
	if err != nil || unset.Mode != "direct" {
		t.Fatalf("missing reply settings: %#v %v", unset, err)
	}
	reply, err := decodeConversationReplySettings([]byte(`{}`))
	if err != nil || reply.Mode != "direct" || reply.Concurrency != 1 || reply.FailurePolicy != "error" {
		t.Fatalf("unset reply mode: %#v %v", reply, err)
	}
	omitted, err := decodeConversationReplySettings([]byte(`{"temperature":0.2}`))
	if err != nil || omitted.Mode != "direct" || omitted.Temperature != 0.2 {
		t.Fatalf("omitted mode was not the default: %#v %v", omitted, err)
	}
	legacy, err := decodeConversationReplySettings([]byte(`{"mode":"legacy"}`))
	if err != nil || legacy.Mode != "legacy" || legacy.FailurePolicy != "error" {
		t.Fatalf("explicit legacy was overwritten: %#v %v", legacy, err)
	}
	vision, err := decodeVisionUnderstandingSettings([]byte(`{}`))
	if err != nil || vision.Enabled {
		t.Fatalf("vision enabled by default: %#v %v", vision, err)
	}
	reply, err = decodeConversationReplySettings([]byte(`{"mode":"fact_only","temperature":0,"retry_limit":0}`))
	if err != nil || reply.Mode != "fact_only" || reply.Temperature != 0 || reply.RetryLimit != 0 || vision.Enabled {
		t.Fatalf("explicit zero/default separation lost: %#v %v", reply, err)
	}
	for _, raw := range []string{`null`, `[]`, `{"direction":"wait"}`, `{"mode":"guided"}`, `{"top_p":0}`, `{"retry_limit":99}`, `{} {}`} {
		if _, err := decodeConversationReplySettings([]byte(raw)); err == nil {
			t.Errorf("accepted invalid reply config %s", raw)
		}
	}
	for _, raw := range []string{`null`, `{"enabled":true,"image_generation":false}`, `{"model_ref":"generic_llm"}`, `{"enabled":"false"}`} {
		if _, err := decodeVisionUnderstandingSettings([]byte(raw)); err == nil {
			t.Errorf("accepted invalid vision config %s", raw)
		}
	}
}

// The cross-model reply fallback is retired: stored settings still read (as
// "error") so old rows and draft snapshots stay usable, but writes reject it.
func TestRetiredReplyFallbackPolicyReadsAsErrorAndRejectsWrites(t *testing.T) {
	raw := []byte(`{"mode":"fact_only","failure_policy":"legacy_fallback"}`)
	stored, err := decodeConversationReplySettings(raw)
	if err != nil || stored.FailurePolicy != "error" || stored.Mode != "fact_only" {
		t.Fatalf("stored retired policy unreadable: %#v %v", stored, err)
	}
	if _, err := decodeConversationReplySettingsUpdate(raw); err == nil {
		t.Fatal("retired legacy_fallback policy accepted on write")
	}
	if got, err := decodeConversationReplySettingsUpdate([]byte(`{"failure_policy":"error"}`)); err != nil || got.FailurePolicy != "error" {
		t.Fatalf("valid policy rejected: %#v %v", got, err)
	}
	if _, err := decodeConversationReplySettings([]byte(`{"failure_policy":"other"}`)); err == nil {
		t.Fatal("unknown failure policy accepted")
	}
}

func TestIndependentBindingsKeepSharedGeneratedQueue(t *testing.T) {
	for _, role := range []string{conversationReplyModelRole, visionUnderstandingModelRole} {
		if providerBindingRole(role) != role || providerQueueBindingRole(role) != "generic_llm" || !validProviderRole(role) {
			t.Errorf("binding/capacity conflated for %s", role)
		}
	}
	if providerBindingRole("cognitive_assessment") != "generic_llm" || providerQueueBindingRole("embedding") != "embedding" {
		t.Fatal("existing roles changed")
	}
}

func TestFrozenProviderAssignmentDoesNotResolveNewSettings(t *testing.T) {
	original := providerAssignment{Role: conversationReplyModelRole, ModelID: "cydonia-snapshot", EndpointID: "reply-local"}
	ctx := withFrozenProviderAssignment(context.Background(), conversationReplyModelRole, original)
	original.ModelID = "changed"
	// A nil database proves the frozen path performs no role lookup.
	got, err := (&ProviderClient{}).assignment(ctx, conversationReplyModelRole)
	if err != nil || got.ModelID != "cydonia-snapshot" {
		t.Fatalf("snapshot drifted: %#v %v", got, err)
	}
	if _, ok := providerAssignmentSnapshot(ctx, "cognitive_assessment"); ok {
		t.Fatal("reply snapshot overrode parent Qwen")
	}
}
