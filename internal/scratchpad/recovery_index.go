package scratchpad

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxRecoveryReferenceSize = 16 << 10

// RecoveryReference contains public discovery metadata, never recovered text.
// A reference is not proof of a valid recovery or an existing temporary buffer.
// Listed external paths are never opened, followed, or executed automatically.
type RecoveryReference struct {
	Date string `json:"date"`
	Path string `json:"path"`
}

func recoveryIndexName(date, path string) string {
	id := sha256.Sum256([]byte(date + "\x00" + path))
	return fmt.Sprintf(".sp-buffer-recovery-%x.json", id)
}

func validBufferReference(ref RecoveryReference) bool {
	return validateDate(ref.Date) == nil && filepath.IsAbs(ref.Path) && utf8.ValidString(ref.Path) &&
		strings.IndexByte(ref.Path, 0) < 0 && len(ref.Path) <= 8192
}

// RecordBufferRecovery records only where an editor buffer was
// retained. It does not copy its contents or turn a temporary file into a backup.
func (m *Manager) RecordBufferRecovery(date, path string) error {
	if err := validateDate(date); err != nil {
		return err
	}
	if !validBufferReference(RecoveryReference{Date: date, Path: path}) {
		return errors.New("invalid retained buffer path")
	}
	data, err := json.Marshal(RecoveryReference{Date: date, Path: path})
	if err != nil {
		return err
	}
	if len(data) > maxRecoveryReferenceSize {
		return errors.New("retained buffer metadata exceeds discovery size limit")
	}
	lock, err := lockNote(m.storageDir, "recovery-index")
	if err != nil {
		return err
	}
	defer lock.Close()
	err = publish(filepath.Join(m.storageDir, recoveryIndexName(date, path)), data, syncDirectory)
	return err
}

// ForgetBufferRecovery removes discovery metadata, never the referenced file.
func (m *Manager) ForgetBufferRecovery(date, path string) error {
	lock, err := lockNote(m.storageDir, "recovery-index")
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := os.Remove(filepath.Join(m.storageDir, recoveryIndexName(date, path))); err != nil && !os.IsNotExist(err) {
		return err
	}
	return syncDirectory(m.storageDir)
}

// ListRecoveries returns temporary file references, which may be stale.
func (m *Manager) ListRecoveries() ([]RecoveryReference, error) {
	entries, err := os.ReadDir(m.storageDir)
	if err != nil {
		return nil, err
	}
	var refs []RecoveryReference
	var problems []error
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, ".sp-buffer-recovery-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		// Old buffer references explicitly included encrypted:false.
		var record struct {
			RecoveryReference
			Encrypted bool `json:"encrypted"`
		}
		data, readErr := readBounded(filepath.Join(m.storageDir, name), maxRecoveryReferenceSize)
		if readErr == nil {
			readErr = strictJSON(data, &record)
		}
		ref := record.RecoveryReference
		if readErr == nil && (record.Encrypted || !validBufferReference(ref) || name != recoveryIndexName(ref.Date, ref.Path)) {
			readErr = errors.New("invalid recovery reference")
		}
		if readErr != nil {
			problems = append(problems, fmt.Errorf("recovery reference %q: %w", name, readErr))
			continue
		}
		refs = append(refs, ref)
	}
	return refs, errors.Join(problems...)
}
