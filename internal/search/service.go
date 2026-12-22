package search

import (
	"context"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

// Service provides structured search over observed messages without exposing credentials.
type Service struct {
	store store.Store
}

// NewService creates a search Service.
func NewService(st store.Store) *Service {
	return &Service{store: st}
}

// Search queries observations by account, provider, sender, subject, sending IP,
// placement, date range, or campaign ID.
func (s *Service) Search(ctx context.Context, query domain.SearchQuery) ([]domain.MessageObservation, error) {
	return s.store.SearchObservations(ctx, query)
}
