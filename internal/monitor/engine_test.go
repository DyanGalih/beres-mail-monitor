package monitor_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/monitor"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

type mockMonitorProvider struct {
	id         domain.ProviderID
	folders    []domain.Folder
	fetchFn    func(acc domain.Account, opts provider.FetchOptions) ([]provider.RawMessage, error)
	lastOpts   provider.FetchOptions
}

func (m *mockMonitorProvider) ID() domain.ProviderID { return m.id }
func (m *mockMonitorProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{ReadOnlyIMAP: true, PeekSupported: true, SupportsFolderDiscovery: true}
}
func (m *mockMonitorProvider) VerifyConnectivity(context.Context, domain.Account) error { return nil }
func (m *mockMonitorProvider) ListFolders(context.Context, domain.Account) ([]domain.Folder, error) {
	return m.folders, nil
}
func (m *mockMonitorProvider) FetchMessagesReadOnly(_ context.Context, acc domain.Account, opts provider.FetchOptions) ([]provider.RawMessage, error) {
	m.lastOpts = opts
	return m.fetchFn(acc, opts)
}

func TestMonitorReadOnlyDeduplicationRetriesAndIsolation(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	reg := provider.NewRegistry()

	attempts := 0
	placementFolder := "INBOX"
	prov := &mockMonitorProvider{
		id: domain.ProviderGmail,
		folders: []domain.Folder{
			{ID: "f_inbox", OriginalName: "INBOX", Placement: domain.PlacementInbox, Status: domain.FolderStatusAvailable},
		},
		fetchFn: func(acc domain.Account, opts provider.FetchOptions) ([]provider.RawMessage, error) {
			if !opts.ReadOnly || !opts.Peek {
				return nil, fmt.Errorf("read-only and peek options must be true")
			}
			if acc.ID == "acc_bad" {
				return nil, fmt.Errorf("%w: token expired", domain.ErrUnauthorized)
			}
			attempts++
			if attempts == 1 {
				return nil, fmt.Errorf("%w: temporary 429", domain.ErrTransient)
			}
			return []provider.RawMessage{
				{
					ProviderMessageID: "msg-100",
					Sender:            "sender@example.test",
					Subject:           "Campaign Alpha",
					FolderName:        placementFolder,
					Unread:            true,
					ReceivedAt:        time.Now().UTC(),
				},
			}, nil
		},
	}
	_ = reg.Register(prov)

	_ = st.SaveAccount(ctx, domain.Account{
		ID:       "acc_good",
		Provider: domain.ProviderGmail,
		Email:    "good@example.test",
		Status:   domain.AccountStatusActive,
		Credentials: domain.CredentialRef{
			Method:      "oauth2",
			AccessToken: domain.NewSecretString("secret-good-token"),
		},
	})
	_ = st.SaveAccount(ctx, domain.Account{
		ID:       "acc_bad",
		Provider: domain.ProviderGmail,
		Email:    "bad@example.test",
		Status:   domain.AccountStatusActive,
	})

	eng := monitor.NewEngine(st, reg)
	eng.SetRetryPolicy(2, time.Millisecond)

	// First PollAll: acc_good retries once and succeeds; acc_bad fails with needs_reauth without blocking acc_good.
	results := eng.PollAll(ctx)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	goodAcc, _ := st.GetAccount(ctx, "acc_good")
	if goodAcc.Status != domain.AccountStatusActive {
		t.Fatalf("expected acc_good active, got %s", goodAcc.Status)
	}
	badAcc, _ := st.GetAccount(ctx, "acc_bad")
	if badAcc.Status != domain.AccountStatusNeedsReauth {
		t.Fatalf("expected acc_bad needs_reauth, got %s", badAcc.Status)
	}

	// Second PollAccount on acc_good: same message is deduplicated.
	res2 := eng.PollAccount(ctx, "acc_good")
	if res2.Err != nil || res2.Deduplicated != 1 || res2.NewMessages != 0 {
		t.Fatalf("expected 1 deduplicated message, got %+v", res2)
	}

	obs, ok, _ := st.GetObservationByProviderMsgID(ctx, "acc_good", "msg-100")
	if !ok || !obs.UnreadPreserved || obs.RemoteResourcesLoaded {
		t.Fatalf("expected unread preserved and no remote resources loaded, got %+v", obs)
	}

	// Snapshot save & load preserves observations without leaking secrets.
	snapPath := filepath.Join(t.TempDir(), "snapshot.json")
	if err := st.SaveSnapshot(snapPath); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	st2 := store.NewMemoryStore()
	if err := st2.LoadSnapshot(snapPath); err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	obs2, ok, _ := st2.GetObservationByProviderMsgID(ctx, "acc_good", "msg-100")
	if !ok || obs2.Subject != "Campaign Alpha" {
		t.Fatalf("expected restored observation, got %+v", obs2)
	}
	accSnap, _ := st2.GetAccount(ctx, "acc_good")
	if strings.Contains(accSnap.Credentials.AccessToken.Expose(), "secret-good-token") {
		t.Fatalf("snapshot should not persist raw secret")
	}
	_ = errors.New("")
}
