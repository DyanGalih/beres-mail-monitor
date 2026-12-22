package folder

import (
	"context"
	"errors"
	"strings"

	"github.com/tahuberes/beres-mail-monitor/internal/domain"
	"github.com/tahuberes/beres-mail-monitor/internal/provider"
)

// Classify maps a provider-specific folder name to a canonical Placement while
// allowing explicit custom overrides.
func Classify(originalName string, customMap map[string]domain.Placement) domain.Placement {
	trimmed := strings.TrimSpace(originalName)
	if customMap != nil {
		if p, ok := customMap[trimmed]; ok {
			return p
		}
		if p, ok := customMap[strings.ToLower(trimmed)]; ok {
			return p
		}
	}

	norm := strings.ToLower(trimmed)
	switch norm {
	case "inbox":
		return domain.PlacementInbox
	case "spam", "[gmail]/spam", "junk", "junk email", "bulk", "bulk mail":
		return domain.PlacementSpam
	case "sent", "[gmail]/sent mail", "sent items", "drafts", "[gmail]/drafts",
		"archive", "all mail", "[gmail]/all mail", "trash", "[gmail]/trash", "deleted items":
		return domain.PlacementOther
	default:
		return domain.PlacementUnknown
	}
}

// Discover lists folders for an account, preserving original names and distinguishing
// unsupported or unavailable folders from delivery failures.
func Discover(ctx context.Context, prov provider.MailboxProvider, acc domain.Account, customMap map[string]domain.Placement) ([]domain.Folder, error) {
	folders, err := prov.ListFolders(ctx, acc)
	if err != nil {
		if errors.Is(err, domain.ErrUnsupported) {
			return []domain.Folder{{
				ID:           acc.ID + ":unsupported",
				AccountID:    acc.ID,
				OriginalName: "",
				Placement:    domain.PlacementUnknown,
				Status:       domain.FolderStatusUnsupported,
				Reason:       err.Error(),
			}}, nil
		}
		if errors.Is(err, domain.ErrUnavailable) {
			return []domain.Folder{{
				ID:           acc.ID + ":unavailable",
				AccountID:    acc.ID,
				OriginalName: "",
				Placement:    domain.PlacementUnknown,
				Status:       domain.FolderStatusUnavailable,
				Reason:       err.Error(),
			}}, nil
		}
		return nil, err
	}

	out := make([]domain.Folder, 0, len(folders))
	for _, f := range folders {
		if f.Status == "" {
			f.Status = domain.FolderStatusAvailable
		}
		if f.Placement == "" {
			f.Placement = Classify(f.OriginalName, customMap)
		}
		if f.AccountID == "" {
			f.AccountID = acc.ID
		}
		out = append(out, f)
	}
	return out, nil
}
