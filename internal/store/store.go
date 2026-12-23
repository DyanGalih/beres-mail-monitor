package store

import (
	"context"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
)

// Store defines the persistence boundary for accounts, observations, health, and checkpoints.
type Store interface {
	SaveAccount(ctx context.Context, acc domain.Account) error
	UpdateAccount(ctx context.Context, acc domain.Account) error
	GetAccount(ctx context.Context, id string) (domain.Account, error)
	FindAccountByProviderEmail(ctx context.Context, provider domain.ProviderID, email string) (domain.Account, bool, error)
	ListAccounts(ctx context.Context) ([]domain.Account, error)

	UpsertObservation(ctx context.Context, obs domain.MessageObservation) (created bool, err error)
	GetObservationByProviderMsgID(ctx context.Context, accountID, providerMsgID string) (domain.MessageObservation, bool, error)
	SearchObservations(ctx context.Context, query domain.SearchQuery) ([]domain.MessageObservation, error)

	SaveHealth(ctx context.Context, health domain.HealthStatus) error
	GetHealth(ctx context.Context, accountID string) (domain.HealthStatus, bool, error)

	SaveCheckpoint(ctx context.Context, cp domain.Checkpoint) error
	GetCheckpoint(ctx context.Context, accountID, folderName string) (domain.Checkpoint, bool, error)
}
