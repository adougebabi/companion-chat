package core

import (
	"context"
	"net/http"
	"testing"
)

func TestProviderWirePayloadMatchesConfiguredOutputReserve(t *testing.T) {
	definitions := []CapabilityDefinition{conversationReplyCapabilityDefinition()}
	schema := objectSchema(map[string]any{"result": stringSchema()}, []string{"result"}, false)
	messages := []map[string]any{{"role": "system", "content": "system"}, {"role": "user", "content": "current"}}
	payload := providerChatPayloadWithSchema("model", messages, 4096, true, definitions, "cognitive_assessment", "test_schema", schema, false)
	if payload["max_completion_tokens"] != nil || payload["max_tokens"] != nil {
		t.Fatalf("provider payload output reserve = %#v", payload["max_completion_tokens"])
	}
	tools := arrayValue(payload["tools"])
	responseFormat := mapValue(payload["response_format"])
	if len(tools) != 1 || len(responseFormat) == 0 {
		t.Fatalf("wire components missing: %#v", payload)
	}
	estimatedInput := EstimatePromptTokens(payload["messages"]) + EstimatePromptTokens(payload["tools"]) + EstimatePromptTokens(payload["response_format"])
	if estimatedInput <= 0 {
		t.Fatalf("input estimate missing: payload=%#v", payload)
	}
}

func TestProviderStreamingPayloadMatchesConfiguredOutputReserve(t *testing.T) {
	payload := providerStreamingPayload("model", []map[string]any{{"role": "user", "content": "hello"}}, 4096)
	if streaming, _ := payload["stream"].(bool); !streaming || payload["max_completion_tokens"] != nil || payload["max_tokens"] != nil {
		t.Fatalf("streaming payload = %#v", payload)
	}
}

// PostgreSQL integration gate: intentionally deferred to S12 by implement.md.
func TestPostgresProviderRolePromptBudgetRoundTripAndValidation(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	ownerID := "prompt-budget-owner"
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','revision-1')`, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.provider_endpoints(id,kind,base_url,secret_purpose,capability_status,checked_at) VALUES('prompt-budget-provider','openai_compatible','http://prompt-budget.invalid','prompt-budget-secret','ready',now())`); err != nil {
		t.Fatal(err)
	}
	providerHTTP := &http.Client{Transport: projectHealthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return embeddingHTTPResponse(request, http.StatusOK, `{"data":[{"id":"prompt-budget-model"}]}`), nil
	})}
	app := &App{DB: repository, Provider: &ProviderClient{DB: repository, HTTP: providerHTTP}}
	payload := map[string]any{
		"role": "generic_llm", "endpoint_id": "prompt-budget-provider", "model_id": "prompt-budget-model",
		"token_budget": 4096, "timeout_seconds": 120, "context_window_tokens": 65536,
		"max_input_tokens": 49152, "prompt_budget_policy_version": promptBudgetPolicyVersionV1,
	}
	if err := app.ConfigureProviderRole(ctx, ownerID, payload); err != nil {
		t.Fatal(err)
	}
	assignment, err := app.Provider.assignment(context.Background(), "cognitive_assessment")
	if err != nil {
		t.Fatal(err)
	}
	if assignment.TokenBudget != 4096 || assignment.ContextWindowTokens != defaultContextWindowTokens || assignment.MaxInputTokens != defaultMaxInputTokens || assignment.PromptBudgetPolicyVersion != promptBudgetPolicyVersionV1 {
		t.Fatalf("assignment = %#v", assignment)
	}
	bindings, err := app.ProviderBindings(ctx, ownerID)
	if err != nil || len(bindings) != 1 || intValue(bindings[0]["output_reserve_tokens"]) != 4096 {
		t.Fatalf("bindings = %#v err=%v", bindings, err)
	}
	for _, key := range []string{"context_window_tokens", "max_input_tokens", "prompt_budget_policy_version", "safety_margin_tokens"} {
		if _, exposed := bindings[0][key]; exposed {
			t.Fatalf("binding still exposes input budget %s: %#v", key, bindings[0])
		}
	}
	invalid := cloneMap(payload)
	invalid["context_window_tokens"] = 55000
	if err := app.ConfigureProviderRole(ctx, ownerID, invalid); err != nil {
		t.Fatalf("invalid budget error = %v", err)
	}
	compact := cloneMap(payload)
	compact["context_window_tokens"] = 16384
	compact["max_input_tokens"] = 11776
	compact["prompt_budget_policy_version"] = promptBudgetPolicyVersionV2
	if err := app.ConfigureProviderRole(ctx, ownerID, compact); err != nil {
		t.Fatalf("configure 16K budget failed: %v", err)
	}
	bindings, err = app.ProviderBindings(ctx, ownerID)
	if err != nil || len(bindings) != 1 {
		t.Fatalf("16K bindings = %#v err=%v", bindings, err)
	}

	largeBudgetPayload := map[string]any{
		"role": "generic_llm", "endpoint_id": "prompt-budget-provider", "model_id": "prompt-budget-model",
		"token_budget": 32768, "timeout_seconds": 120, "prompt_budget_policy_version": promptBudgetPolicyVersionV1,
	}
	if err := app.ConfigureProviderRole(ctx, ownerID, largeBudgetPayload); err != nil {
		t.Fatalf("configure large budget failed: %v", err)
	}
	largeAssignment, err := app.Provider.assignment(context.Background(), "generic_llm")
	if err != nil {
		t.Fatal(err)
	}
	if largeAssignment.TokenBudget != defaultOutputReserveTokens || largeAssignment.ContextWindowTokens != defaultContextWindowTokens || largeAssignment.MaxInputTokens != defaultMaxInputTokens {
		t.Fatalf("largeAssignment = %#v", largeAssignment)
	}
}
