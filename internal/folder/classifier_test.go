package folder_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/folder"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
)

type folderStubProvider struct {
	folders []domain.Folder
	err     error
}

func (f *folderStubProvider) ID() domain.ProviderID { return domain.ProviderGmail }
func (f *folderStubProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{SupportsFolderDiscovery: true}
}
func (f *folderStubProvider) VerifyConnectivity(context.Context, domain.Account) error { return nil }
func (f *folderStubProvider) ListFolders(context.Context, domain.Account) ([]domain.Folder, error) {
	return f.folders, f.err
}
func (f *folderStubProvider) FetchMessagesReadOnly(context.Context, domain.Account, provider.FetchOptions) ([]provider.RawMessage, error) {
	return nil, nil
}

func TestFolderClassifyAndDiscover(t *testing.T) {
	ctx := context.Background()
	acc := domain.Account{ID: "acc_1", Provider: domain.ProviderGmail}

	prov := &folderStubProvider{
		folders: []domain.Folder{
			{ID: "f1", OriginalName: "INBOX"},
			{ID: "f2", OriginalName: "[Gmail]/Spam"},
			{ID: "f3", OriginalName: "Bulk Mail"},
			{ID: "f4", OriginalName: "Promotions"},
		},
	}

	custom := map[string]domain.Placement{
		"Promotions": domain.PlacementOther,
	}
	got, err := folder.Discover(ctx, prov, acc, custom)
	if err != nil {
		t.Fatalf("discover failed: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("expected 4 folders, got %d", len(got))
	}
	if got[1].OriginalName != "[Gmail]/Spam" || got[1].Placement != domain.PlacementSpam {
		t.Fatalf("expected original name preserved and spam placement, got %+v", got[1])
	}
	if got[3].Placement != domain.PlacementOther {
		t.Fatalf("expected custom mapping to other, got %+v", got[3])
	}

	// Missing/inaccessible folder reported as unavailable, not delivery failure.
	unavailProv := &folderStubProvider{err: fmt.Errorf("%w: folder locked", domain.ErrUnavailable)}
	unavail, err := folder.Discover(ctx, unavailProv, acc, nil)
	if err != nil {
		t.Fatalf("expected unavailable folder status without error, got %v", err)
	}
	if len(unavail) != 1 || unavail[0].Status != domain.FolderStatusUnavailable {
		t.Fatalf("expected FolderStatusUnavailable, got %+v", unavail)
	}
}
