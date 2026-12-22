package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

func TestMemoryStoreEdgeCases(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()

	if err := st.UpdateAccount(ctx, domain.Account{ID: "missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	created, err := st.UpsertObservation(ctx, domain.MessageObservation{
		ID:                "obs_1",
		AccountID:         "acc_1",
		Provider:          domain.ProviderGmail,
		ProviderMessageID: "m_1",
		Placement:         domain.PlacementInbox,
		OriginalFolder:    "INBOX",
		FirstObservedAt:   t1,
		LastObservedAt:    t1,
	})
	if err != nil || !created {
		t.Fatalf("expected created=true, got %v, %v", created, err)
	}

	// Placement change appends to PlacementHistory.
	created, err = st.UpsertObservation(ctx, domain.MessageObservation{
		ID:                "obs_1_dup",
		AccountID:         "acc_1",
		Provider:          domain.ProviderGmail,
		ProviderMessageID: "m_1",
		Placement:         domain.PlacementSpam,
		OriginalFolder:    "[Gmail]/Spam",
		FirstObservedAt:   t2,
		LastObservedAt:    t2,
	})
	if err != nil || created {
		t.Fatalf("expected created=false on duplicate, got %v, %v", created, err)
	}

	obs, ok, _ := st.GetObservationByProviderMsgID(ctx, "acc_1", "m_1")
	if !ok || len(obs.PlacementHistory) != 2 {
		t.Fatalf("expected 2 placement history events, got %+v", obs)
	}

	// Offset beyond length returns empty slice.
	res, err := st.SearchObservations(ctx, domain.SearchQuery{Offset: 10, Limit: 5})
	if err != nil || len(res) != 0 {
		t.Fatalf("expected empty slice, got %v, %v", res, err)
	}
}
