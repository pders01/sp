package scratchpad

import (
	"fmt"
	"path/filepath"
)

// Archive is a read-only viewer snapshot, not authorization to save. Each day
// comes from a single revision; other writers can still update individual days.
type Archive struct {
	Protected           bool
	IncompleteMigration bool
	Days                []ArchiveDay
}

// ArchiveDay never contains ciphertext, keys or editable revision handles.
// Protected archives omit personal text and history even for legacy records.
type ArchiveDay struct {
	Shared           SharedPage
	Plaintext        string
	AppliedTemplates []string
	Unavailable      bool
}

// ReadArchive checks policy and builds the viewer projection in one pass.
// Unlike an explicit unlocked PrivacyStatus, it never opens encrypted notes.
func (m *Manager) ReadArchive() (*Archive, error) {
	return m.readArchive(readBounded)
}

func (m *Manager) readArchive(read func(string, int) ([]byte, error)) (*Archive, error) {
	protected, fingerprint, err := m.readPolicy()
	if err != nil {
		return nil, err
	}
	dates, err := m.privacyDates()
	if err != nil {
		return nil, err
	}
	archive := &Archive{Protected: protected, Days: make([]ArchiveDay, 0, len(dates))}
	for _, date := range dates {
		data, readErr := read(filepath.Join(m.storageDir, date+".json"), maxDocumentSize)
		if readErr != nil {
			return nil, fmt.Errorf("inspect %s: %w", date, readErr)
		}
		day, decodeErr := archiveDay(data, date, protected)
		if decodeErr != nil {
			return nil, fmt.Errorf("inspect %s: %w", date, decodeErr)
		}
		if protected && day.Shared.Legacy {
			archive.IncompleteMigration = true
		}
		archive.Days = append(archive.Days, day)
	}

	// Do not expose a partial snapshot or a plaintext projection built across
	// an observed policy change. This is not a lock or a publication check.
	_, current, err := m.readPolicy()
	if err != nil {
		return nil, err
	}
	if current != fingerprint {
		return nil, ErrPrivacyPolicyChanged
	}
	return archive, nil
}

func archiveDay(data []byte, date string, protected bool) (ArchiveDay, error) {
	header, err := inspectRecord(data)
	if err != nil {
		return ArchiveDay{}, err
	}
	if protected {
		record, decodeErr := header.decode(date)
		if decodeErr != nil {
			return ArchiveDay{}, decodeErr
		}
		return ArchiveDay{Shared: record.sharedPage()}, nil
	}
	record, err := header.checkPlaintext(date)
	if err != nil {
		return ArchiveDay{}, err
	}
	if record != nil {
		// A fully validated shared-only record.
		return ArchiveDay{Shared: record.sharedPage()}, nil
	}
	record, err = header.decode(date)
	if err != nil {
		// Only a legacy schema error can be isolated to one day. Never
		// publish a decoder diagnostic as a preview or an editor baseline.
		return ArchiveDay{Shared: SharedPage{Date: date, Exists: true}, Unavailable: true}, nil
	}
	return ArchiveDay{
		Shared:           record.sharedPage(),
		Plaintext:        record.legacy.Content,
		AppliedTemplates: record.legacy.AppliedTemplates,
	}, nil
}
