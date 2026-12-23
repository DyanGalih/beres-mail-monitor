package domain

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// NewID generates a prefixed random identifier.
func NewID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "_fallback"
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

const redactedValue = "[REDACTED]"

var (
	ErrConflict     = errors.New("conflict")
	ErrNotFound     = errors.New("not found")
	ErrUnsupported  = errors.New("unsupported")
	ErrUnauthorized = errors.New("unauthorized")
	ErrTransient    = errors.New("transient failure")
	ErrInvalidInput = errors.New("invalid input")
	ErrUnavailable  = errors.New("unavailable")
)

// SecretString wraps sensitive credential material so formatting, logging,
// and JSON/text serialization always emit "[REDACTED]".
type SecretString struct {
	value string
}

// NewSecretString creates a SecretString from a raw secret.
func NewSecretString(v string) SecretString {
	return SecretString{value: v}
}

// Expose returns the underlying secret for internal provider authentication only.
func (s SecretString) Expose() string {
	return s.value
}

// IsEmpty reports whether the secret has no value.
func (s SecretString) IsEmpty() bool {
	return s.value == ""
}

// String implements fmt.Stringer and always redacts the secret.
func (s SecretString) String() string {
	return redactedValue
}

// GoString implements fmt.GoStringer and always redacts the secret.
func (s SecretString) GoString() string {
	return redactedValue
}

// MarshalJSON implements json.Marshaler and always emits "[REDACTED]".
func (s SecretString) MarshalJSON() ([]byte, error) {
	return json.Marshal(redactedValue)
}

// UnmarshalJSON implements json.Unmarshaler; redacted placeholders decode as empty.
func (s *SecretString) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw == redactedValue {
		s.value = ""
		return nil
	}
	s.value = raw
	return nil
}

// MarshalText implements encoding.TextMarshaler and always emits "[REDACTED]".
func (s SecretString) MarshalText() ([]byte, error) {
	return []byte(redactedValue), nil
}

// ProviderID identifies a mailbox provider implementation.
type ProviderID string

const (
	ProviderGmail   ProviderID = "gmail"
	ProviderOutlook ProviderID = "outlook"
	ProviderHotmail ProviderID = "hotmail"
	ProviderYahoo   ProviderID = "yahoo"
	ProviderAOL     ProviderID = "aol"
	ProviderIMAP    ProviderID = "imap"
)

// AccountStatus represents the lifecycle and connectivity state of an account.
type AccountStatus string

const (
	AccountStatusActive      AccountStatus = "active"
	AccountStatusPaused      AccountStatus = "paused"
	AccountStatusRevoked     AccountStatus = "revoked"
	AccountStatusNeedsReauth AccountStatus = "needs_reauth"
	AccountStatusError       AccountStatus = "error"
)

// Placement is the canonical normalized folder classification.
type Placement string

const (
	PlacementInbox   Placement = "inbox"
	PlacementSpam    Placement = "spam"
	PlacementOther   Placement = "other"
	PlacementUnknown Placement = "unknown"
)

// FolderStatus represents folder accessibility without conflating it with bounces.
type FolderStatus string

const (
	FolderStatusAvailable   FolderStatus = "available"
	FolderStatusUnavailable FolderStatus = "unavailable"
	FolderStatusUnsupported FolderStatus = "unsupported"
)

// CapabilityStatus reports whether a provider supports a given capability.
type CapabilityStatus string

const (
	CapabilitySupported   CapabilityStatus = "supported"
	CapabilityUnsupported CapabilityStatus = "unsupported"
)

// CredentialRef holds provider authentication references using SecretString.
type CredentialRef struct {
	Method         string       `json:"method"`
	ClientID       string       `json:"client_id,omitempty"`
	ClientSecret   SecretString `json:"client_secret,omitempty"`
	AccessToken    SecretString `json:"access_token,omitempty"`
	RefreshToken   SecretString `json:"refresh_token,omitempty"`
	Password       SecretString `json:"password,omitempty"`
	ReadOnlyScopes []string     `json:"read_only_scopes,omitempty"`
}

// Account represents a monitored mailbox account.
type Account struct {
	ID          string        `json:"id"`
	Provider    ProviderID    `json:"provider"`
	Email       string        `json:"email"`
	Tags        []string      `json:"tags,omitempty"`
	Status      AccountStatus `json:"status"`
	Credentials CredentialRef `json:"credentials"`
	LastError   string        `json:"last_error,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
	ArchivedAt  *time.Time    `json:"archived_at,omitempty"`
}

// Folder represents a discovered mailbox folder and its normalized placement.
type Folder struct {
	ID           string       `json:"id"`
	AccountID    string       `json:"account_id"`
	OriginalName string       `json:"original_name"`
	Placement    Placement    `json:"placement"`
	Status       FolderStatus `json:"status"`
	Reason       string       `json:"reason,omitempty"`
}

// PlacementEvent records when a message was observed in a specific folder/placement.
type PlacementEvent struct {
	Placement      Placement `json:"placement"`
	OriginalFolder string    `json:"original_folder"`
	ObservedAt     time.Time `json:"observed_at"`
}

// MessageObservation is a canonical, deduplicated record of an observed message.
type MessageObservation struct {
	ID                    string              `json:"id"`
	AccountID             string              `json:"account_id"`
	Provider              ProviderID          `json:"provider"`
	ProviderMessageID     string              `json:"provider_message_id"`
	InternetMessageID     string              `json:"internet_message_id,omitempty"`
	Sender                string              `json:"sender"`
	Subject               string              `json:"subject"`
	SendingIP             string              `json:"sending_ip,omitempty"`
	CampaignID            string              `json:"campaign_id,omitempty"`
	Placement             Placement           `json:"placement"`
	OriginalFolder        string              `json:"original_folder"`
	PlacementHistory      []PlacementEvent    `json:"placement_history"`
	UnreadPreserved       bool                `json:"unread_preserved"`
	RemoteResourcesLoaded bool                `json:"remote_resources_loaded"`
	FirstObservedAt       time.Time           `json:"first_observed_at"`
	LastObservedAt        time.Time           `json:"last_observed_at"`
	RawHeaders            map[string][]string `json:"raw_headers,omitempty"`
}

// SearchQuery filters stored message observations.
type SearchQuery struct {
	AccountID  string
	Provider   ProviderID
	Sender     string
	Subject    string
	SendingIP  string
	Placement  Placement
	CampaignID string
	From       *time.Time
	To         *time.Time
	Limit      int
	Offset     int
}

// HealthStatus tracks per-account monitoring health and checkpoints.
type HealthStatus struct {
	AccountID           string        `json:"account_id"`
	Provider            ProviderID    `json:"provider"`
	Status              AccountStatus `json:"status"`
	ConsecutiveFailures int           `json:"consecutive_failures"`
	LastCheckedAt       *time.Time    `json:"last_checked_at,omitempty"`
	LastSuccessAt       *time.Time    `json:"last_success_at,omitempty"`
	LastError           string        `json:"last_error,omitempty"`
}

// Checkpoint stores the last successful poll watermark for an account/folder.
type Checkpoint struct {
	AccountID   string    `json:"account_id"`
	FolderName  string    `json:"folder_name"`
	LastPollAt  time.Time `json:"last_poll_at"`
	LastMsgTime time.Time `json:"last_msg_time,omitempty"`
}
