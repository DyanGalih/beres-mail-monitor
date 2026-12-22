package domain_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
)

func TestSecretStringRedaction(t *testing.T) {
	raw := "super-secret-oauth-token-12345"
	sec := domain.NewSecretString(raw)

	if sec.Expose() != raw {
		t.Fatalf("expected Expose() to return raw value")
	}

	checks := []string{
		fmt.Sprintf("%s", sec),
		fmt.Sprintf("%v", sec),
		fmt.Sprintf("%#v", sec),
		fmt.Sprintf("%+v", sec),
	}
	for i, got := range checks {
		if strings.Contains(got, raw) {
			t.Fatalf("check %d leaked secret: %q", i, got)
		}
		if !strings.Contains(got, "[REDACTED]") {
			t.Fatalf("check %d missing [REDACTED]: %q", i, got)
		}
	}

	acc := domain.Account{
		ID:       "acc_1",
		Provider: domain.ProviderGmail,
		Email:    "seed@example.test",
		Credentials: domain.CredentialRef{
			Method:       "oauth2",
			ClientSecret: domain.NewSecretString("client-secret-xyz"),
			AccessToken:  sec,
			RefreshToken: domain.NewSecretString("refresh-secret-abc"),
			Password:     domain.NewSecretString("app-pass-999"),
		},
	}

	encoded, err := json.Marshal(acc)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	js := string(encoded)
	for _, forbidden := range []string{raw, "client-secret-xyz", "refresh-secret-abc", "app-pass-999"} {
		if strings.Contains(js, forbidden) {
			t.Fatalf("JSON output leaked secret %q: %s", forbidden, js)
		}
	}
}
