package provider_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
)

type testProv struct {
	id   domain.ProviderID
	caps provider.Capabilities
}

func (p *testProv) ID() domain.ProviderID                               { return p.id }
func (p *testProv) Capabilities() provider.Capabilities                 { return p.caps }
func (p *testProv) VerifyConnectivity(context.Context, domain.Account) error { return nil }
func (p *testProv) ListFolders(context.Context, domain.Account) ([]domain.Folder, error) {
	return nil, nil
}
func (p *testProv) FetchMessagesReadOnly(context.Context, domain.Account, provider.FetchOptions) ([]provider.RawMessage, error) {
	return nil, nil
}

func TestRegistryAndCapabilities(t *testing.T) {
	reg := provider.NewRegistry()
	if err := reg.Register(nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for nil provider, got %v", err)
	}
	if _, err := reg.Get(domain.ProviderGmail); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported for unregistered provider, got %v", err)
	}

	_ = reg.Register(&testProv{
		id: domain.ProviderGmail,
		caps: provider.Capabilities{
			ReadOnlyIMAP:            true,
			PeekSupported:           true,
			SupportsLabels:          true,
			SupportsFolderDiscovery: true,
		},
	})

	if status, err := reg.CheckCapability(domain.ProviderGmail, "labels"); err != nil || status != domain.CapabilitySupported {
		t.Fatalf("expected supported labels, got %s, %v", status, err)
	}
	if status, err := reg.CheckCapability(domain.ProviderGmail, "unknown_cap"); err != nil || status != domain.CapabilityUnsupported {
		t.Fatalf("expected unsupported unknown_cap, got %s, %v", status, err)
	}

	descs := provider.DefaultDescriptors()
	if len(descs) < 5 {
		t.Fatalf("expected at least 5 default descriptors, got %d", len(descs))
	}
}
