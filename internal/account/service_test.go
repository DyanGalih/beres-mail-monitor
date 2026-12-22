package account_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tahuberes/beres-mail-monitor/internal/account"
	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

type stubProvider struct {
	id         domain.ProviderID
	caps       provider.Capabilities
	verifyErr  error
}

func (s *stubProvider) ID() domain.ProviderID { return s.id }
func (s *stubProvider) Capabilities() provider.Capabilities { return s.caps }
func (s *stubProvider) VerifyConnectivity(context.Context, domain.Account) error {
	return s.verifyErr
}
func (s *stubProvider) ListFolders(context.Context, domain.Account) ([]domain.Folder, error) {
	return nil, nil
}
func (s *stubProvider) FetchMessagesReadOnly(context.Context, domain.Account, provider.FetchOptions) ([]provider.RawMessage, error) {
	return nil, nil
}

func TestAccountRegistrationAndLifecycle(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	reg := provider.NewRegistry()
	_ = reg.Register(&stubProvider{
		id: domain.ProviderGmail,
		caps: provider.Capabilities{
			ReadOnlyIMAP:   true,
			PeekSupported:  true,
			SupportsLabels: true,
			ReadOnlyScopes: []string{"https://www.googleapis.com/auth/gmail.readonly"},
		},
	})
	_ = reg.Register(&stubProvider{
		id:   domain.ProviderOutlook,
		caps: provider.Capabilities{ReadOnlyIMAP: true, PeekSupported: true, SupportsLabels: false},
	})

	svc := account.NewService(st, reg)

	// Multiple accounts on the same provider and across providers.
	a1, err := svc.Register(ctx, account.RegisterInput{
		Provider: domain.ProviderGmail,
		Email:    "Seed1@Example.test",
		Tags:     []string{"seed-pool"},
		Credentials: domain.CredentialRef{
			Method:      "oauth2",
			AccessToken: domain.NewSecretString("tok-1"),
		},
	})
	if err != nil {
		t.Fatalf("register a1: %v", err)
	}
	a2, err := svc.Register(ctx, account.RegisterInput{
		Provider: domain.ProviderGmail,
		Email:    "seed2@example.test",
		Credentials: domain.CredentialRef{
			Method:      "oauth2",
			AccessToken: domain.NewSecretString("tok-2"),
		},
	})
	if err != nil {
		t.Fatalf("register a2: %v", err)
	}
	if a1.ID == a2.ID {
		t.Fatalf("expected unique IDs for distinct accounts")
	}

	// Duplicate registration rejected with conflict.
	_, err = svc.Register(ctx, account.RegisterInput{
		Provider: domain.ProviderGmail,
		Email:    "seed1@example.test",
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Unsupported capability reported as unsupported, not failed.
	capStatus, err := reg.CheckCapability(domain.ProviderOutlook, "labels")
	if err != nil {
		t.Fatalf("unexpected error checking capability: %v", err)
	}
	if capStatus != domain.CapabilityUnsupported {
		t.Fatalf("expected unsupported, got %s", capStatus)
	}

	// RevokeAndArchive clears credentials while preserving account record.
	if err := svc.RevokeAndArchive(ctx, a1.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revoked, err := svc.Get(ctx, a1.ID)
	if err != nil {
		t.Fatalf("get revoked: %v", err)
	}
	if revoked.Status != domain.AccountStatusRevoked || !revoked.Credentials.AccessToken.IsEmpty() {
		t.Fatalf("expected revoked status and cleared credentials, got %+v", revoked)
	}
	if err := svc.Pause(ctx, a1.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when pausing revoked account, got %v", err)
	}
	if _, err := svc.Register(ctx, account.RegisterInput{
		Provider: domain.ProviderGmail,
		Email:    "seed3@example.test",
		Credentials: domain.CredentialRef{
			Method:         "oauth2",
			ReadOnlyScopes: []string{"https://www.googleapis.com/auth/gmail.send"},
		},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for non-read-only scope, got %v", err)
	}
}
