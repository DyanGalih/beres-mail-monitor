package provider

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
)

// Capabilities describes what a provider adapter supports.
type Capabilities struct {
	ReadOnlyIMAP            bool     `json:"read_only_imap"`
	PeekSupported           bool     `json:"peek_supported"`
	ReadOnlyScopes          []string `json:"read_only_scopes,omitempty"`
	SupportsLabels          bool     `json:"supports_labels"`
	SupportsFolderDiscovery bool     `json:"supports_folder_discovery"`
}

// FetchOptions configures strictly read-only message observation.
type FetchOptions struct {
	FolderName string
	Since      *time.Time
	Limit      int
	Offset     int
	ReadOnly   bool
	Peek       bool
}

// RawMessage is an untrusted message payload returned by a provider adapter.
type RawMessage struct {
	ProviderMessageID string
	InternetMessageID string
	FolderName        string
	Sender            string
	Subject           string
	SendingIP         string
	CampaignID        string
	Headers           map[string][]string
	ReceivedAt        time.Time
	Unread            bool
}

// MailboxProvider defines the provider-independent read-only contract.
type MailboxProvider interface {
	ID() domain.ProviderID
	Capabilities() Capabilities
	VerifyConnectivity(ctx context.Context, account domain.Account) error
	ListFolders(ctx context.Context, account domain.Account) ([]domain.Folder, error)
	FetchMessagesReadOnly(ctx context.Context, account domain.Account, opts FetchOptions) ([]RawMessage, error)
}

// Descriptor summarizes built-in provider read-only constraints.
type Descriptor struct {
	ID           domain.ProviderID
	Capabilities Capabilities
}

// DefaultDescriptors returns the canonical read-only descriptors for initial providers.
func DefaultDescriptors() []Descriptor {
	return []Descriptor{
		{
			ID: domain.ProviderGmail,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				ReadOnlyScopes:          []string{"https://www.googleapis.com/auth/gmail.readonly"},
				SupportsLabels:          true,
				SupportsFolderDiscovery: true,
			},
		},
		{
			ID: domain.ProviderOutlook,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				ReadOnlyScopes:          []string{"Mail.Read"},
				SupportsFolderDiscovery: true,
			},
		},
		{
			ID: domain.ProviderHotmail,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				ReadOnlyScopes:          []string{"Mail.Read"},
				SupportsFolderDiscovery: true,
			},
		},
		{
			ID: domain.ProviderYahoo,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				SupportsFolderDiscovery: true,
			},
		},
		{
			ID: domain.ProviderAOL,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				SupportsFolderDiscovery: true,
			},
		},
		{
			ID: domain.ProviderIMAP,
			Capabilities: Capabilities{
				ReadOnlyIMAP:            true,
				PeekSupported:           true,
				SupportsFolderDiscovery: true,
			},
		},
	}
}

// Registry manages registered MailboxProvider implementations.
type Registry struct {
	mu        sync.RWMutex
	providers map[domain.ProviderID]MailboxProvider
}

// NewRegistry creates an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[domain.ProviderID]MailboxProvider),
	}
}

// Register adds or replaces a provider adapter in the registry.
func (r *Registry) Register(p MailboxProvider) error {
	if p == nil || p.ID() == "" {
		return fmt.Errorf("%w: provider and provider ID are required", domain.ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.ID()] = p
	return nil
}

// Get returns a registered provider or ErrUnsupported if absent.
func (r *Registry) Get(id domain.ProviderID) (MailboxProvider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[id]
	if !ok {
		return nil, fmt.Errorf("%w: provider %q is not registered", domain.ErrUnsupported, id)
	}
	return p, nil
}

// CheckCapability reports whether a provider supports a named capability without
// conflating unsupported features with operational failures.
func (r *Registry) CheckCapability(id domain.ProviderID, capability string) (domain.CapabilityStatus, error) {
	p, err := r.Get(id)
	if err != nil {
		return domain.CapabilityUnsupported, err
	}
	caps := p.Capabilities()
	switch capability {
	case "read_only_imap":
		if caps.ReadOnlyIMAP {
			return domain.CapabilitySupported, nil
		}
	case "peek":
		if caps.PeekSupported {
			return domain.CapabilitySupported, nil
		}
	case "labels":
		if caps.SupportsLabels {
			return domain.CapabilitySupported, nil
		}
	case "folder_discovery":
		if caps.SupportsFolderDiscovery {
			return domain.CapabilitySupported, nil
		}
	default:
		return domain.CapabilityUnsupported, nil
	}
	return domain.CapabilityUnsupported, nil
}
