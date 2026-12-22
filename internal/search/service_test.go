package search_test

import (
	"context"
	"testing"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/search"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

func TestSearchDistinguishesIdenticalSubjects(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	svc := search.NewService(st)

	t1 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)

	_, _ = st.UpsertObservation(ctx, domain.MessageObservation{
		ID:                "obs_1",
		AccountID:         "acc_1",
		Provider:          domain.ProviderGmail,
		ProviderMessageID: "pmsg_1",
		Sender:            "news@example.test",
		Subject:           "Weekly Update",
		SendingIP:         "192.0.2.10",
		CampaignID:        "camp_1",
		Placement:         domain.PlacementInbox,
		OriginalFolder:    "INBOX",
		FirstObservedAt:   t1,
		LastObservedAt:    t1,
	})
	_, _ = st.UpsertObservation(ctx, domain.MessageObservation{
		ID:                "obs_2",
		AccountID:         "acc_2",
		Provider:          domain.ProviderOutlook,
		ProviderMessageID: "pmsg_2",
		Sender:            "news@example.test",
		Subject:           "Weekly Update",
		SendingIP:         "192.0.2.10",
		CampaignID:        "camp_1",
		Placement:         domain.PlacementSpam,
		OriginalFolder:    "Junk Email",
		FirstObservedAt:   t2,
		LastObservedAt:    t2,
	})

	results, err := svc.Search(ctx, domain.SearchQuery{Subject: "Weekly Update"})
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].ID == results[1].ID || results[0].Placement == results[1].Placement {
		t.Fatalf("expected distinct observations with different placements, got %+v", results)
	}

	spamOnly, err := svc.Search(ctx, domain.SearchQuery{
		Subject:   "Weekly Update",
		Placement: domain.PlacementSpam,
	})
	if err != nil {
		t.Fatalf("filtered search failed: %v", err)
	}
	if len(spamOnly) != 1 || spamOnly[0].AccountID != "acc_2" {
		t.Fatalf("expected acc_2 spam result, got %+v", spamOnly)
	}
}
