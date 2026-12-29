package scratchpad

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pders01/sp/internal/templates"
)

const pageVersion = 3

// Scratchpad is the one editable Markdown document for a date.
type Scratchpad struct {
	Version          int            `json:"version"`
	Date             string         `json:"date"`
	Content          string         `json:"content"`
	AppliedTemplates []string       `json:"applied_templates,omitempty"`
	Created          time.Time      `json:"created"`
	Modified         time.Time      `json:"modified"`
	Contributions    []Contribution `json:"contributions,omitempty"`
	revision         [sha256.Size]byte
	exists           bool
}

func (s *Scratchpad) Exists() bool { return s.exists }

// ErrDurabilityUnconfirmed means the replacement succeeded, but syncing its
// directory failed. The new note is visible; it has not been rolled back.
var ErrDurabilityUnconfirmed = errors.New("scratchpad replaced, but crash durability could not be confirmed")

// ErrConflict means a note changed or disappeared since it was loaded.
// Callers must retain unsaved edits and reload rather than overwrite it.
var ErrConflict = errors.New("scratchpad changed since it was loaded")

// Manager handles scratchpad operations
type Manager struct {
	storageDir string
}

// NewManager creates a new scratchpad manager
func NewManager() (*Manager, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	return NewManagerAt(filepath.Join(homeDir, ".sp"))
}

// NewManagerAt opens a store without migrating any notes.
func NewManagerAt(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create storage directory: %w", err)
	}
	return &Manager{storageDir: dir}, nil
}

// GetToday returns today's scratchpad, or a new unsaved page if none exists.
func (m *Manager) GetToday() (*Scratchpad, error) {
	today := time.Now().Format("2006-01-02")
	return m.GetByDate(today)
}

// GetByDate returns a scratchpad for a specific date
func (m *Manager) GetByDate(date string) (*Scratchpad, error) {
	if err := validateDate(date); err != nil {
		return nil, err
	}
	if err := m.checkStore(); err != nil {
		return nil, err
	}
	return m.load(date, false)
}

func (m *Manager) load(date string, migrate bool) (*Scratchpad, error) {
	data, err := readBounded(filepath.Join(m.storageDir, date+".json"), maxDocumentSize)
	if os.IsNotExist(err) {
		now := time.Now()
		return &Scratchpad{Date: date, Version: pageVersion, Created: now, Modified: now}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read scratchpad: %w", err)
	}
	note, err := decodePage(data, date, migrate)
	if err != nil {
		return nil, err
	}
	note.revision = sha256.Sum256(data)
	note.exists = true
	return note, nil
}

// Coordinate with older installations as well as other editors and appenders.
func (m *Manager) withWriteLock(date string, change func() error) error {
	if err := validateDate(date); err != nil {
		return err
	}
	store, lockErr := lockNote(m.storageDir, "privacy")
	if lockErr != nil {
		return lockErr
	}
	defer store.Close()
	if err := m.checkStore(); err != nil {
		return err
	}
	lock, err := lockNote(m.storageDir, date)
	if err != nil {
		return err
	}
	defer lock.Close()
	return change()
}

func (m *Manager) Save(note *Scratchpad) error { return m.save(note, syncDirectory) }

func (m *Manager) save(note *Scratchpad, syncDir func(string) error) error {
	if note == nil {
		return errors.New("cannot save a nil scratchpad")
	}
	return m.withWriteLock(note.Date, func() error {
		current, err := m.load(note.Date, false)
		if err != nil {
			return err
		}
		if current.exists != note.exists || current.revision != note.revision {
			return fmt.Errorf("%w: %s", ErrConflict, note.Date)
		}
		return m.publishPage(note, syncDir)
	})
}

// Caller holds the write lock and has checked the revision or loaded it under lock.
func (m *Manager) publishPage(note *Scratchpad, syncDir func(string) error) error {
	if !utf8.ValidString(note.Content) {
		return errors.New("invalid UTF-8 in scratchpad")
	}
	if err := validateContributions(note.Contributions, note.Date); err != nil {
		return err
	}
	pending := *note
	pending.Version = pageVersion
	pending.Modified = time.Now()
	data, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxDocumentSize {
		return errors.New("scratchpad too large")
	}
	return publish(filepath.Join(m.storageDir, note.Date+".json"), data, func(dir string) error {
		pending.exists = true
		pending.revision = sha256.Sum256(data)
		*note = pending
		return syncDir(dir)
	})
}

// ApplyTemplateSections appends previously unused template sections to date.
// Applied IDs live in JSON metadata, keeping implementation markers out of the
// user's Markdown. Existing content is never replaced. A published replacement
// with unconfirmed durability returns the updated note alongside its error.
func (m *Manager) ApplyTemplateSections(date string, sections []templates.Section) (*Scratchpad, error) {
	return m.applyTemplateSections(date, sections, syncDirectory)
}

func (m *Manager) applyTemplateSections(date string, sections []templates.Section, syncDir func(string) error) (*Scratchpad, error) {
	scratchpad, err := m.GetByDate(date)
	if err != nil {
		return nil, err
	}

	applied := make(map[string]bool, len(scratchpad.AppliedTemplates))
	for _, id := range scratchpad.AppliedTemplates {
		applied[id] = true
	}

	content := scratchpad.Content
	changed := false
	for _, section := range sections {
		alreadyApplied := applied[section.ID]
		if section.ID == "" || (alreadyApplied && !section.Force) {
			continue
		}
		if content != "" {
			trailingNewlines := len(content) - len(strings.TrimRight(content, "\n"))
			if trailingNewlines < 2 {
				content += strings.Repeat("\n", 2-trailingNewlines)
			}
		}
		content += "## " + strings.TrimSpace(section.Title) + "\n\n" + strings.TrimSpace(section.Body) + "\n"
		if !alreadyApplied {
			scratchpad.AppliedTemplates = append(scratchpad.AppliedTemplates, section.ID)
			applied[section.ID] = true
		}
		changed = true
	}
	if !changed {
		return scratchpad, nil
	}
	scratchpad.Content = content
	if err := m.save(scratchpad, syncDir); err != nil {
		if errors.Is(err, ErrDurabilityUnconfirmed) {
			return scratchpad, err
		}
		return nil, err
	}
	return scratchpad, nil
}

// ListDates returns all available scratchpad dates
func (m *Manager) ListDates() ([]string, error) {
	if err := m.checkStore(); err != nil {
		return nil, err
	}
	files, err := os.ReadDir(m.storageDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read storage directory: %w", err)
	}

	var dates []string
	for _, file := range files {
		if !file.Type().IsRegular() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		date := strings.TrimSuffix(file.Name(), ".json")
		if validateDate(date) == nil {
			dates = append(dates, date)
		}
	}

	return dates, nil
}

// Delete removes a scratchpad for a specific date
func (m *Manager) Delete(date string) error {
	return m.withWriteLock(date, func() error {
		if _, err := m.load(date, false); err != nil {
			return err
		}
		return os.Remove(filepath.Join(m.storageDir, date+".json"))
	})
}

func validateDate(date string) error {
	parsed, err := time.Parse(time.DateOnly, date)
	if err != nil || parsed.Format(time.DateOnly) != date {
		return fmt.Errorf("invalid scratchpad date %q: expected a valid YYYY-MM-DD date", date)
	}
	return nil
}
