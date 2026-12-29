package scratchpad

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrEncrypted = errors.New("encrypted or unfinished legacy store: use sp v0.26.1 to recover notes separately; this version only supports shared plaintext pages")
var ErrLegacy = errors.New("legacy personal note")

// A completed downgrade left a disabled marker for recovery. Never change it
// or create plaintext pages alongside an active/incomplete encrypted store.
func (m *Manager) checkStore() error {
	data, err := readBounded(filepath.Join(m.storageDir, "privacy.json"), 64<<10)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var marker struct {
		Version   int             `json:"version"`
		State     string          `json:"state"`
		Recipient json.RawMessage `json:"recipient"`
		Wrapped   json.RawMessage `json:"wrapped_identity"`
	}
	if strictJSON(data, &marker) != nil || marker.Version != 2 || marker.State != "disabled" {
		return ErrEncrypted
	}
	return nil
}

type legacyUpdates struct {
	Content       *string        `json:"content"`
	Modified      time.Time      `json:"modified"`
	Contributions []Contribution `json:"contributions"`
}

// Only v3 is written. Earlier plaintext personal notes were not readable by
// agents, so require explicit consent even when there were no updates.
func decodePage(data []byte, date string, migrate bool) (*Scratchpad, error) {
	var fields map[string]json.RawMessage
	if err := strictJSON(data, &fields); err != nil {
		return nil, fmt.Errorf("invalid scratchpad: %w", err)
	}
	if _, ok := fields["private"]; ok {
		return nil, ErrEncrypted
	}
	var version int
	if raw, ok := fields["version"]; ok && (string(raw) == "null" || json.Unmarshal(raw, &version) != nil) {
		return nil, errors.New("invalid scratchpad version")
	}
	var note Scratchpad
	switch version {
	case pageVersion:
		if err := decodeValidatedJSON(data, &note); err != nil {
			return nil, err
		}
	case 0, 1, 2:
		var old struct {
			Version  int            `json:"version"`
			Date     string         `json:"date"`
			Content  string         `json:"content"`
			Applied  []string       `json:"applied_templates"`
			Created  time.Time      `json:"created"`
			Modified time.Time      `json:"modified"`
			Agent    *legacyUpdates `json:"agent"`
		}
		if err := decodeValidatedJSON(data, &old); err != nil {
			return nil, err
		}
		note = Scratchpad{Date: old.Date, Version: version, Content: old.Content, Created: old.Created, Modified: old.Modified, AppliedTemplates: old.Applied}
		if version == 2 {
			// v2 without an envelope contained only agent updates.
			if old.Agent == nil || len(fields) != 3 {
				return nil, errors.New("invalid legacy updates page")
			}
			note.Created = old.Agent.Modified
		}
		if updates := old.Agent; updates != nil {
			if updates.Content == nil {
				return nil, errors.New("missing legacy updates content")
			}
			if note.Content != "" && *updates.Content != "" {
				trailing := len(note.Content) - len(strings.TrimRight(note.Content, "\n"))
				note.Content += strings.Repeat("\n", max(0, 2-trailing))
			}
			note.Content += *updates.Content
			note.Contributions = updates.Contributions
			if updates.Modified.After(note.Modified) {
				note.Modified = updates.Modified
			}
		}
	default:
		return nil, fmt.Errorf("unsupported scratchpad version %d", version)
	}
	if note.Date != date {
		return nil, errors.New("scratchpad date does not match filename")
	}
	if version != 2 && (fields["content"] == nil || string(fields["content"]) == "null") {
		return nil, errors.New("missing scratchpad content")
	}
	if err := validateContributions(note.Contributions, date); err != nil {
		return nil, err
	}
	if version < 2 && !migrate {
		return nil, fmt.Errorf("%w: review first, then run sp migrate %s --share to make the entire day agent-readable", ErrLegacy, date)
	}
	return &note, nil
}

// Migrate explicitly combines one reviewed plaintext day. Repeated calls do
// not rewrite the page or append a second copy of the old updates.
func (m *Manager) Migrate(date string) error {
	return m.withWriteLock(date, func() error {
		note, err := m.load(date, true)
		if err != nil {
			return err
		}
		if !note.exists {
			return os.ErrNotExist
		}
		if note.Version == pageVersion {
			return nil
		}
		return m.publishPage(note, syncDirectory)
	})
}
