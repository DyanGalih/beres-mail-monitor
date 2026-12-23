package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

// RegisterInput contains parameters for registering a monitored mailbox account.
type RegisterInput struct {
	Provider    domain.ProviderID
	Email       string
	Tags        []string
	Credentials domain.CredentialRef
}

// Service manages account registration, lifecycle, and connectivity verification.
type Service struct {
	store    store.Store
	registry *provider.Registry
	now      func() time.Time
}

// NewService creates an account Service.
func NewService(st store.Store, reg *provider.Registry) *Service {
	return &Service{
		store:    st,
		registry: reg,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// Register validates and stores a new account, rejecting duplicate (provider, email) pairs.
func (s *Service) Register(ctx context.Context, in RegisterInput) (domain.Account, error) {
	email := strings.TrimSpace(strings.ToLower(in.Email))
	if in.Provider == "" || email == "" {
		return domain.Account{}, fmt.Errorf("%w: provider and email are required", domain.ErrInvalidInput)
	}
	prov, err := s.registry.Get(in.Provider)
	if err != nil {
		return domain.Account{}, err
	}
	if err := validateReadOnlyScopes(in.Credentials.ReadOnlyScopes, prov.Capabilities().ReadOnlyScopes); err != nil {
		return domain.Account{}, err
	}
	if _, exists, err := s.store.FindAccountByProviderEmail(ctx, in.Provider, email); err != nil {
		return domain.Account{}, err
	} else if exists {
		return domain.Account{}, fmt.Errorf("%w: account %s on %s already exists", domain.ErrConflict, email, in.Provider)
	}

	now := s.now()
	acc := domain.Account{
		ID:          domain.NewID("acc"),
		Provider:    in.Provider,
		Email:       email,
		Tags:        append([]string(nil), in.Tags...),
		Status:      domain.AccountStatusActive,
		Credentials: in.Credentials,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.SaveAccount(ctx, acc); err != nil {
		return domain.Account{}, err
	}
	return acc, nil
}

// VerifyConnectivity checks provider connectivity and updates account health without leaking secrets.
func (s *Service) VerifyConnectivity(ctx context.Context, accountID string) error {
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.Status == domain.AccountStatusRevoked {
		return fmt.Errorf("%w: account is revoked", domain.ErrUnauthorized)
	}
	prov, err := s.registry.Get(acc.Provider)
	if err != nil {
		return err
	}
	if err := prov.VerifyConnectivity(ctx, acc); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			acc.Status = domain.AccountStatusNeedsReauth
		} else {
			acc.Status = domain.AccountStatusError
		}
		acc.LastError = err.Error()
		acc.UpdatedAt = s.now()
		_ = s.store.UpdateAccount(ctx, acc)
		return err
	}
	acc.Status = domain.AccountStatusActive
	acc.LastError = ""
	acc.UpdatedAt = s.now()
	return s.store.UpdateAccount(ctx, acc)
}

// Pause suspends polling for an account without deleting history.
func (s *Service) Pause(ctx context.Context, accountID string) error {
	return s.setStatus(ctx, accountID, domain.AccountStatusPaused)
}

// Resume reactivates a paused account.
func (s *Service) Resume(ctx context.Context, accountID string) error {
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.Status == domain.AccountStatusRevoked {
		return fmt.Errorf("%w: revoked account cannot be resumed", domain.ErrInvalidInput)
	}
	acc.Status = domain.AccountStatusActive
	acc.UpdatedAt = s.now()
	return s.store.UpdateAccount(ctx, acc)
}

// RevokeAndArchive clears active credentials and stops polling while preserving historical observations.
func (s *Service) RevokeAndArchive(ctx context.Context, accountID string) error {
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	now := s.now()
	acc.Status = domain.AccountStatusRevoked
	acc.Credentials = domain.CredentialRef{Method: acc.Credentials.Method}
	acc.ArchivedAt = &now
	acc.UpdatedAt = now
	return s.store.UpdateAccount(ctx, acc)
}

// Get returns an account by ID.
func (s *Service) Get(ctx context.Context, accountID string) (domain.Account, error) {
	return s.store.GetAccount(ctx, accountID)
}

// List returns all registered accounts.
func (s *Service) List(ctx context.Context) ([]domain.Account, error) {
	return s.store.ListAccounts(ctx)
}

// ListByTag returns accounts matching the given tag.
func (s *Service) ListByTag(ctx context.Context, tag string) ([]domain.Account, error) {
	all, err := s.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.Account
	for _, acc := range all {
		for _, t := range acc.Tags {
			if t == tag {
				out = append(out, acc)
				break
			}
		}
	}
	return out, nil
}

func (s *Service) setStatus(ctx context.Context, accountID string, status domain.AccountStatus) error {
	acc, err := s.store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.Status == domain.AccountStatusRevoked {
		return fmt.Errorf("%w: revoked account status cannot be changed", domain.ErrInvalidInput)
	}
	acc.Status = status
	acc.UpdatedAt = s.now()
	return s.store.UpdateAccount(ctx, acc)
}

func validateReadOnlyScopes(requested, allowed []string) error {
	if len(requested) == 0 || len(allowed) == 0 {
		return nil
	}
	allowSet := make(map[string]struct{}, len(allowed))
	for _, s := range allowed {
		allowSet[s] = struct{}{}
	}
	for _, req := range requested {
		if _, ok := allowSet[req]; !ok {
			return fmt.Errorf("%w: scope %q is not in provider read-only allowlist", domain.ErrInvalidInput, req)
		}
	}
	return nil
}
