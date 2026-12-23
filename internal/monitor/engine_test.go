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

func TestMonitorPaginationOverlappingLabelsAndRecovery(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	reg := provider.NewRegistry()

	allInbox := make([]provider.RawMessage, 105)
	baseTime := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 105; i++ {
		allInbox[i] = provider.RawMessage{
			ProviderMessageID: fmt.Sprintf("msg-%03d", i),
			Sender:            "sender@example.test",
			Subject:           "Paginated",
			FolderName:        "INBOX",
			Unread:            true,
			ReceivedAt:        baseTime.Add(time.Duration(i) * time.Second),
		}
	}

	failOnce := true
	prov := &mockMonitorProvider{
		id: domain.ProviderGmail,
		folders: []domain.Folder{
			{ID: "f_all", OriginalName: "[Gmail]/All Mail", Placement: domain.PlacementOther, Status: domain.FolderStatusAvailable},
			{ID: "f_inbox", OriginalName: "INBOX", Placement: domain.PlacementInbox, Status: domain.FolderStatusAvailable},
		},
		fetchFn: func(acc domain.Account, opts provider.FetchOptions) ([]provider.RawMessage, error) {
			if failOnce {
				return nil, fmt.Errorf("%w: transient 503", domain.ErrTransient)
			}
			if opts.FolderName == "[Gmail]/All Mail" {
				if opts.Offset > 0 {
					return nil, nil
				}
				return []provider.RawMessage{allInbox[0]}, nil
			}
			if opts.Offset >= len(allInbox) {
				return nil, nil
			}
			end := opts.Offset + opts.Limit
			if end > len(allInbox) {
				end = len(allInbox)
			}
			return allInbox[opts.Offset:end], nil
		},
	}
	_ = reg.Register(prov)

	_ = st.SaveAccount(ctx, domain.Account{
		ID:       "acc_1",
		Provider: domain.ProviderGmail,
		Email:    "seed@example.test",
		Status:   domain.AccountStatusActive,
	})

	eng := monitor.NewEngine(st, reg)
	eng.SetRetryPolicy(0, time.Millisecond)

	// First poll fails transiently -> account marked error.
	res1 := eng.PollAccount(ctx, "acc_1")
	if res1.Err == nil {
		t.Fatalf("expected transient error on first poll")
	}
	accAfterFail, _ := st.GetAccount(ctx, "acc_1")
	if accAfterFail.Status != domain.AccountStatusError || accAfterFail.LastError == "" {
		t.Fatalf("expected AccountStatusError and LastError, got %+v", accAfterFail)
	}

	// Second poll succeeds -> recovers Account.Status, paginates all 105 messages,
	// and reconciles [Gmail]/All Mail + INBOX so msg-000 keeps inbox placement.
	failOnce = false
	res2 := eng.PollAccount(ctx, "acc_1")
	if res2.Err != nil || res2.NewMessages != 105 {
		t.Fatalf("expected 105 new messages, got %+v", res2)
	}
	accRecovered, _ := st.GetAccount(ctx, "acc_1")
	if accRecovered.Status != domain.AccountStatusActive || accRecovered.LastError != "" {
		t.Fatalf("expected recovered active account with cleared LastError, got %+v", accRecovered)
	}

	obs0, ok, _ := st.GetObservationByProviderMsgID(ctx, "acc_1", "msg-000")
	if !ok || obs0.Placement != domain.PlacementInbox || len(obs0.PlacementHistory) != 1 {
		t.Fatalf("expected msg-000 to stay in inbox with 1 history event, got %+v", obs0)
	}
}
