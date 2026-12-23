package monitor

import (
	"context"
	"errors"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/folder"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
	"github.com/tahuberes/beres-mail-monitor/internal/store"
)

const (
	defaultMaxRetries  = 3
	defaultBaseBackoff = 10 * time.Millisecond
	defaultFetchLimit  = 100
	defaultMaxPages    = 10
)

// AccountResult summarizes a single account poll without conflating monitoring
// errors with email bounces or delivery failures.
type AccountResult struct {
	AccountID    string
	Provider     domain.ProviderID
	NewMessages  int
	Deduplicated int
	Skipped      bool
	Err          error
}

// Engine executes strictly read-only, failure-isolated mailbox polling.
type Engine struct {
	store           store.Store
	registry        *provider.Registry
	maxRetries      int
	baseBackoff     time.Duration
	customFolderMap map[string]domain.Placement
	now             func() time.Time
}

// NewEngine creates a monitoring Engine with bounded retry defaults.
func NewEngine(st store.Store, reg *provider.Registry) *Engine {
	return &Engine{
		store:       st,
		registry:    reg,
		maxRetries:  defaultMaxRetries,
		baseBackoff: defaultBaseBackoff,
		now:         func() time.Time { return time.Now().UTC() },
	}
}

// SetRetryPolicy configures bounded retries and backoff duration.
func (e *Engine) SetRetryPolicy(maxRetries int, baseBackoff time.Duration) {
	if maxRetries >= 0 {
		e.maxRetries = maxRetries
	}
	if baseBackoff > 0 {
		e.baseBackoff = baseBackoff
	}
}

// SetCustomFolderMap configures custom folder-to-placement mappings.
func (e *Engine) SetCustomFolderMap(m map[string]domain.Placement) {
	e.customFolderMap = m
}

// PollAll polls every active account independently so one account's failure never
// blocks or corrupts healthy accounts.
func (e *Engine) PollAll(ctx context.Context) []AccountResult {
	accounts, err := e.store.ListAccounts(ctx)
	if err != nil {
		return []AccountResult{{Err: err}}
	}
	results := make([]AccountResult, 0, len(accounts))
	for _, acc := range accounts {
		if ctx.Err() != nil {
			break
		}
		results = append(results, e.PollAccount(ctx, acc.ID))
	}
	return results
}

// PollAccount performs a read-only observation pass for one account.
func (e *Engine) PollAccount(ctx context.Context, accountID string) AccountResult {
	acc, err := e.store.GetAccount(ctx, accountID)
	if err != nil {
		return AccountResult{AccountID: accountID, Err: err}
	}
	res := AccountResult{AccountID: acc.ID, Provider: acc.Provider}
	if acc.Status == domain.AccountStatusPaused || acc.Status == domain.AccountStatusRevoked || acc.Status == domain.AccountStatusNeedsReauth {
		res.Skipped = true
		return res
	}

	prov, err := e.registry.Get(acc.Provider)
	if err != nil {
		e.recordFailure(ctx, acc, err)
		res.Err = err
		return res
	}

	folders, err := folder.Discover(ctx, prov, acc, e.customFolderMap)
	if err != nil {
		e.recordFailure(ctx, acc, err)
		res.Err = err
		return res
	}

	seenMsgs := make(map[string]domain.MessageObservation)
	pendingCheckpoints := make([]domain.Checkpoint, 0, len(folders))

	for _, f := range folders {
		if f.Status != domain.FolderStatusAvailable {
			continue
		}
		var since *time.Time
		var prevMsgTime time.Time
		if cp, ok, _ := e.store.GetCheckpoint(ctx, acc.ID, f.OriginalName); ok && !cp.LastMsgTime.IsZero() {
			prevMsgTime = cp.LastMsgTime
			t := cp.LastMsgTime
			since = &t
		}

		latestMsgTime := prevMsgTime
		folderSeen := make(map[string]struct{})
		completed := false

		for page, offset := 0, 0; page < defaultMaxPages; page++ {
			msgs, fetchErr := e.fetchWithRetry(ctx, prov, acc, provider.FetchOptions{
				FolderName: f.OriginalName,
				Since:      since,
				Limit:      defaultFetchLimit,
				Offset:     offset,
				ReadOnly:   true,
				Peek:       true,
			})
			if fetchErr != nil {
				if errors.Is(fetchErr, domain.ErrUnavailable) || errors.Is(fetchErr, domain.ErrUnsupported) {
					break
				}
				e.recordFailure(ctx, acc, fetchErr)
				res.Err = fetchErr
				return res
			}

			newInPage := 0
			for _, raw := range msgs {
				if _, dup := folderSeen[raw.ProviderMessageID]; !dup {
					folderSeen[raw.ProviderMessageID] = struct{}{}
					newInPage++
				}
				if raw.ReceivedAt.After(latestMsgTime) {
					latestMsgTime = raw.ReceivedAt
				}
				now := e.now()
				if existing, exists := seenMsgs[raw.ProviderMessageID]; exists {
					if placementRank(f.Placement) > placementRank(existing.Placement) {
						existing.Placement = f.Placement
						existing.OriginalFolder = f.OriginalName
						seenMsgs[raw.ProviderMessageID] = existing
					}
					continue
				}
				seenMsgs[raw.ProviderMessageID] = domain.MessageObservation{
					ID:                    domain.NewID("obs"),
					AccountID:             acc.ID,
					Provider:              acc.Provider,
					ProviderMessageID:     raw.ProviderMessageID,
					InternetMessageID:     raw.InternetMessageID,
					Sender:                raw.Sender,
					Subject:               raw.Subject,
					SendingIP:             raw.SendingIP,
					CampaignID:            raw.CampaignID,
					Placement:             f.Placement,
					OriginalFolder:        f.OriginalName,
					UnreadPreserved:       raw.Unread,
					RemoteResourcesLoaded: false,
					FirstObservedAt:       now,
					LastObservedAt:        now,
					RawHeaders:            raw.Headers,
				}
			}

			if len(msgs) < defaultFetchLimit {
				completed = true
				break
			}
			if newInPage == 0 {
				break
			}
			offset += len(msgs)
		}

		checkpointMsgTime := prevMsgTime
		if completed {
			checkpointMsgTime = latestMsgTime
		}
		pendingCheckpoints = append(pendingCheckpoints, domain.Checkpoint{
			AccountID:   acc.ID,
			FolderName:  f.OriginalName,
			LastPollAt:  e.now(),
			LastMsgTime: checkpointMsgTime,
		})
	}

	for _, obs := range seenMsgs {
		created, upsertErr := e.store.UpsertObservation(ctx, obs)
		if upsertErr != nil {
			e.recordFailure(ctx, acc, upsertErr)
			res.Err = upsertErr
			return res
		}
		if created {
			res.NewMessages++
		} else {
			res.Deduplicated++
		}
	}
	for _, cp := range pendingCheckpoints {
		_ = e.store.SaveCheckpoint(ctx, cp)
	}

	e.recordSuccess(ctx, acc)
	return res
}

func (e *Engine) fetchWithRetry(ctx context.Context, prov provider.MailboxProvider, acc domain.Account, opts provider.FetchOptions) ([]provider.RawMessage, error) {
	var lastErr error
	for attempt := 0; attempt <= e.maxRetries; attempt++ {
		msgs, err := prov.FetchMessagesReadOnly(ctx, acc, opts)
		if err == nil {
			return msgs, nil
		}
		lastErr = err
		if !errors.Is(err, domain.ErrTransient) || attempt == e.maxRetries {
			return nil, err
		}
		backoff := e.baseBackoff << attempt
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
	}
	return nil, lastErr
}

func (e *Engine) recordFailure(ctx context.Context, acc domain.Account, err error) {
	now := e.now()
	h, _, _ := e.store.GetHealth(ctx, acc.ID)
	h.AccountID = acc.ID
	h.Provider = acc.Provider
	h.ConsecutiveFailures++
	h.LastCheckedAt = &now
	h.LastError = err.Error()

	if errors.Is(err, domain.ErrUnauthorized) {
		h.Status = domain.AccountStatusNeedsReauth
		acc.Status = domain.AccountStatusNeedsReauth
	} else {
		h.Status = domain.AccountStatusError
		acc.Status = domain.AccountStatusError
	}
	acc.LastError = err.Error()
	acc.UpdatedAt = now
	_ = e.store.UpdateAccount(ctx, acc)
	_ = e.store.SaveHealth(ctx, h)
}

func placementRank(p domain.Placement) int {
	switch p {
	case domain.PlacementInbox:
		return 4
	case domain.PlacementSpam:
		return 3
	case domain.PlacementOther:
		return 2
	default:
		return 1
	}
}

func (e *Engine) recordSuccess(ctx context.Context, acc domain.Account) {
	now := e.now()
	h, _, _ := e.store.GetHealth(ctx, acc.ID)
	h.AccountID = acc.ID
	h.Provider = acc.Provider
	h.Status = domain.AccountStatusActive
	h.ConsecutiveFailures = 0
	h.LastCheckedAt = &now
	h.LastSuccessAt = &now
	h.LastError = ""
	acc.Status = domain.AccountStatusActive
	acc.LastError = ""
	acc.UpdatedAt = now
	_ = e.store.UpdateAccount(ctx, acc)
	_ = e.store.SaveHealth(ctx, h)
}
