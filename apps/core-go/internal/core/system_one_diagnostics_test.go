package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

func TestSystemOneConnectionTestSendsSavedTokenAndNamesAuthorizationFailure(t *testing.T) {
	const token = "saved-system-one-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var request decision.Request
		_ = json.NewDecoder(r.Body).Decode(&request)
		answers := map[string]any{}
		for id := range request.Questions {
			answers[id] = map[string]any{"type": "choice", "choice": "yes", "confidence": 0.9, "probabilities": map[string]float64{"yes": 0.9, "no": 0.05, "unclear": 0.05}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": answers})
	}))
	defer server.Close()
	run := func(secret string) decision.Record {
		config := decision.DefaultConfig()
		config.Enabled = true
		config.Endpoint = server.URL
		config.Points["tools.select"] = true
		ids := 0
		service := &decision.Service{Settings: explicitSystemOneSettings{config, 1, secret}, Store: &systemOneMemoryStore{}, HTTP: server.Client(), ID: func() string { ids++; return fmt.Sprint(ids) }}
		results, err := service.Decide(context.Background(), "tools.select", decision.Scope{Agent: "admin_connection_test"}, "protocol test", []decision.Candidate{{ID: "protocol_test", Question: decision.Choice("Is this a protocol test?")}})
		if err != nil || len(results) != 1 {
			t.Fatalf("results=%v err=%v", results, err)
		}
		return results[0].Record
	}
	for _, secret := range []string{"", "wrong-token"} {
		record := run(secret)
		if record.HTTPStatus != http.StatusUnauthorized || record.Reason != "http_error" {
			t.Fatalf("secret %q: status=%d reason=%q", secret, record.HTTPStatus, record.Reason)
		}
		if code := systemOneConnectionErrorCode(record.Reason, record.HTTPStatus); code != "authorization_invalid" {
			t.Fatalf("secret %q: error code %q", secret, code)
		}
	}
	record := run(token)
	if record.CallStatus != "ok" || systemOneConnectionErrorCode(record.Reason, record.HTTPStatus) != "" {
		t.Fatalf("authorized call: status=%q reason=%q http=%d", record.CallStatus, record.Reason, record.HTTPStatus)
	}
	if code := systemOneConnectionErrorCode("http_error", http.StatusForbidden); code != "authorization_invalid" {
		t.Fatalf("403 code %q", code)
	}
	if code := systemOneConnectionErrorCode("http_error", http.StatusInternalServerError); code != "http_error" {
		t.Fatalf("500 code %q", code)
	}
}

func TestSystemOneLegacySettingsRetryKeepsCASAndSecretPurpose(t *testing.T) {
	f := v3OwnerFixture(t, "system-one-compat")
	f.app.SettingsKey = []byte("0123456789abcdef0123456789abcdef")
	config := decision.DefaultConfig()
	config.Enabled = true
	config.Model = "provider-model-unchanged"
	payload := map[string]any{"values": map[string]any{"kev": config}, "secrets": map[string]any{"kev:systemone": "compat-token"}, "expected_versions": map[string]any{"kev": 0, "secret:kev:systemone": 0}, "idempotency_key": "legacy-system-one-settings"}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.app.UpdateSettings(f.ctx, f.ownerID, cloneMap(payload)); err != nil {
			t.Fatal(err)
		}
	}
	value, revision, secret, err := (systemOneSettingsReader{f.app}).Read(f.ctx)
	if err != nil || revision != 1 || value.Model != config.Model || secret != "compat-token" {
		t.Fatalf("legacy retry changed config, credential or CAS: revision=%d err=%v", revision, err)
	}
}
