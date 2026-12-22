package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
)

const (
	defaultSearchLimit = 100
	maxSearchLimit     = 1000
)

type snapshotData struct {
	Accounts     map[string]domain.Account            `json:"accounts"`
	Observations map[string]domain.MessageObservation `json:"observations"`
	Health       map[string]domain.HealthStatus       `json:"health"`
	Checkpoints  map[string]domain.Checkpoint         `json:"checkpoints"`
}

// MemoryStore is a thread-safe in-memory Store with optional JSON snapshot persistence.
type MemoryStore struct {
	mu           sync.RWMutex
	accounts     map[string]domain.Account
	observations map[string]domain.MessageObservation
	health       map[string]domain.HealthStatus
	checkpoints  map[string]domain.Checkpoint
}

// NewMemoryStore creates an initialized MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		accounts:     make(map[string]domain.Account),
		observations: make(map[string]domain.MessageObservation),
		health:       make(map[string]domain.HealthStatus),
		checkpoints:  make(map[string]domain.Checkpoint),
	}
}

func obsKey(accountID, providerMsgID string) string {
	return accountID + "\x00" + providerMsgID
}

func cpKey(accountID, folderName string) string {
	return accountID + "\x00" + folderName
}

// SaveAccount stores a new account or returns ErrConflict if its ID already exists.
func (m *MemoryStore) SaveAccount(_ context.Context, acc domain.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.accounts[acc.ID]; exists {
		return fmt.Errorf("%w: account %s already exists", domain.ErrConflict, acc.ID)
	}
	m.accounts[acc.ID] = acc
	return nil
}

// UpdateAccount replaces an existing account record.
func (m *MemoryStore) UpdateAccount(_ context.Context, acc domain.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.accounts[acc.ID]; !exists {
		return fmt.Errorf("%w: account %s", domain.ErrNotFound, acc.ID)
	}
	m.accounts[acc.ID] = acc
	return nil
}

// GetAccount retrieves an account by ID.
func (m *MemoryStore) GetAccount(_ context.Context, id string) (domain.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	acc, ok := m.accounts[id]
	if !ok {
		return domain.Account{}, fmt.Errorf("%w: account %s", domain.ErrNotFound, id)
	}
	return acc, nil
}

// FindAccountByProviderEmail looks up an account by provider and normalized email.
func (m *MemoryStore) FindAccountByProviderEmail(_ context.Context, prov domain.ProviderID, email string) (domain.Account, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	norm := strings.TrimSpace(strings.ToLower(email))
	for _, acc := range m.accounts {
		if acc.Provider == prov && acc.Email == norm {
			return acc, true, nil
		}
	}
	return domain.Account{}, false, nil
}

// ListAccounts returns all stored accounts sorted by CreatedAt then ID.
func (m *MemoryStore) ListAccounts(_ context.Context) ([]domain.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Account, 0, len(m.accounts))
	for _, acc := range m.accounts {
		out = append(out, acc)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// UpsertObservation stores a canonical message observation and deduplicates by (AccountID, ProviderMessageID).
func (m *MemoryStore) UpsertObservation(_ context.Context, obs domain.MessageObservation) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := obsKey(obs.AccountID, obs.ProviderMessageID)
	existing, exists := m.observations[key]
	if !exists {
		if len(obs.PlacementHistory) == 0 {
			obs.PlacementHistory = []domain.PlacementEvent{{
				Placement:      obs.Placement,
				OriginalFolder: obs.OriginalFolder,
				ObservedAt:     obs.LastObservedAt,
			}}
		}
		m.observations[key] = obs
		return true, nil
	}

	if obs.LastObservedAt.After(existing.LastObservedAt) {
		existing.LastObservedAt = obs.LastObservedAt
	}
	if existing.Placement != obs.Placement || existing.OriginalFolder != obs.OriginalFolder {
		existing.Placement = obs.Placement
		existing.OriginalFolder = obs.OriginalFolder
		existing.PlacementHistory = append(existing.PlacementHistory, domain.PlacementEvent{
			Placement:      obs.Placement,
			OriginalFolder: obs.OriginalFolder,
			ObservedAt:     obs.LastObservedAt,
		})
	}
	m.observations[key] = existing
	return false, nil
}

// GetObservationByProviderMsgID retrieves an observation by (AccountID, ProviderMessageID).
func (m *MemoryStore) GetObservationByProviderMsgID(_ context.Context, accountID, providerMsgID string) (domain.MessageObservation, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	obs, ok := m.observations[obsKey(accountID, providerMsgID)]
	return obs, ok, nil
}

// SearchObservations returns observations matching query filters with bounded pagination.
func (m *MemoryStore) SearchObservations(_ context.Context, q domain.SearchQuery) ([]domain.MessageObservation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	senderFilter := strings.ToLower(strings.TrimSpace(q.Sender))
	subjectFilter := strings.ToLower(strings.TrimSpace(q.Subject))

	var matched []domain.MessageObservation
	for _, obs := range m.observations {
		if q.AccountID != "" && obs.AccountID != q.AccountID {
			continue
		}
		if q.Provider != "" && obs.Provider != q.Provider {
			continue
		}
		if q.Placement != "" && obs.Placement != q.Placement {
			continue
		}
		if q.SendingIP != "" && obs.SendingIP != q.SendingIP {
			continue
		}
		if q.CampaignID != "" && obs.CampaignID != q.CampaignID {
			continue
		}
		if senderFilter != "" && !strings.Contains(strings.ToLower(obs.Sender), senderFilter) {
			continue
		}
		if subjectFilter != "" && !strings.Contains(strings.ToLower(obs.Subject), subjectFilter) {
			continue
		}
		if q.From != nil && obs.FirstObservedAt.Before(*q.From) {
			continue
		}
		if q.To != nil && obs.FirstObservedAt.After(*q.To) {
			continue
		}
		matched = append(matched, obs)
	}

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].FirstObservedAt.Equal(matched[j].FirstObservedAt) {
			return matched[i].FirstObservedAt.After(matched[j].FirstObservedAt)
		}
		return matched[i].ID < matched[j].ID
	})

	limit := q.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	} else if limit > maxSearchLimit {
		limit = maxSearchLimit
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(matched) {
		return []domain.MessageObservation{}, nil
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[offset:end], nil
}

// SaveHealth persists per-account health status.
func (m *MemoryStore) SaveHealth(_ context.Context, health domain.HealthStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.health[health.AccountID] = health
	return nil
}

// GetHealth retrieves per-account health status.
func (m *MemoryStore) GetHealth(_ context.Context, accountID string) (domain.HealthStatus, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	h, ok := m.health[accountID]
	return h, ok, nil
}

// SaveCheckpoint persists a polling checkpoint.
func (m *MemoryStore) SaveCheckpoint(_ context.Context, cp domain.Checkpoint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkpoints[cpKey(cp.AccountID, cp.FolderName)] = cp
	return nil
}

// GetCheckpoint retrieves a polling checkpoint.
func (m *MemoryStore) GetCheckpoint(_ context.Context, accountID, folderName string) (domain.Checkpoint, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp, ok := m.checkpoints[cpKey(accountID, folderName)]
	return cp, ok, nil
}

// SaveSnapshot writes the store state to a JSON file; credentials are automatically redacted.
func (m *MemoryStore) SaveSnapshot(path string) error {
	m.mu.RLock()
	data := snapshotData{
		Accounts:     m.accounts,
		Observations: m.observations,
		Health:       m.health,
		Checkpoints:  m.checkpoints,
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	m.mu.RUnlock()
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o600)
}

// LoadSnapshot restores store state from a JSON snapshot file.
func (m *MemoryStore) LoadSnapshot(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var data snapshotData
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if data.Accounts != nil {
		m.accounts = data.Accounts
	}
	if data.Observations != nil {
		m.observations = data.Observations
	}
	if data.Health != nil {
		m.health = data.Health
	}
	if data.Checkpoints != nil {
		m.checkpoints = data.Checkpoints
	}
	return nil
}
