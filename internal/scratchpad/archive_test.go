package scratchpad

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestArchiveUsesOneRevisionPerDay(t *testing.T) {
	m := setupTestManager(t)
	const date = "2001-02-03"
	note := &Scratchpad{Date: date, Content: "personal", AppliedTemplates: []string{"work"}}
	note.Agent.Content = "original update"
	if err := m.Save(note); err != nil {
		t.Fatal(err)
	}
	if err := m.Append("2001-02-04", "Updates", "test", []string{"shared only"}); err != nil {
		t.Fatal(err)
	}
	reads := 0
	archive, err := m.readArchive(func(path string, limit int) ([]byte, error) {
		reads++
		data, err := readBounded(path, limit)
		if reads == 1 {
			note.Content, note.Agent.Content, note.AppliedTemplates = "new", "new update", nil
			if saveErr := m.Save(note); saveErr != nil {
				t.Fatal(saveErr)
			}
		}
		return data, err
	})
	if err != nil || reads != 2 || archive.Protected || archive.IncompleteMigration || len(archive.Days) != 2 {
		t.Fatalf("unexpected plaintext scan: reads=%d err=%v", reads, err)
	}
	first, second := archive.Days[0], archive.Days[1]
	if first.Plaintext != "personal" || first.Shared.Content != "original update" || !slices.Equal(first.AppliedTemplates, []string{"work"}) ||
		second.Shared.HasPrivate || !second.Shared.Exists || second.Shared.Content == "" {
		t.Fatal("snapshot mixed revisions or misclassified a shared-only page")
	}
}

func TestArchiveRejectsPolicyChangeDuringScan(t *testing.T) {
	m := setupTestManager(t)
	if err := m.Save(&Scratchpad{Date: "2001-02-03", Content: "never return"}); err != nil {
		t.Fatal(err)
	}
	private := privateTestManager(t)
	metadata := readTestFile(t, filepath.Join(private.storageDir, "privacy.json"))
	archive, err := m.readArchive(func(path string, limit int) ([]byte, error) {
		data, err := readBounded(path, limit)
		if writeErr := os.WriteFile(filepath.Join(m.storageDir, "privacy.json"), metadata, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
		return data, err
	})
	if archive != nil || !errors.Is(err, ErrPrivacyPolicyChanged) {
		t.Fatal("metadata appeared during inspection but a plaintext snapshot escaped")
	}
}

func TestArchiveNeverOpensProtectedBodies(t *testing.T) {
	m := privateTestManager(t)
	// A structurally valid envelope under another key cannot be decrypted
	// by this unlocked manager. Explicit status authenticates it; previews must not.
	other := privateTestManager(t)
	const date = "2001-02-03"
	if err := other.Save(&Scratchpad{Date: date, Content: "protected"}); err != nil {
		t.Fatal(err)
	}
	ciphertext := readTestFile(t, filepath.Join(other.storageDir, date+".json"))
	if err := os.WriteFile(filepath.Join(m.storageDir, date+".json"), ciphertext, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PrivacyStatus(); err == nil || !m.IsUnlocked() {
		t.Fatal("fixture must fail authentication under this unlocked identity")
	}
	const legacy = "2001-02-04"
	writeJSON(t, filepath.Join(m.storageDir, legacy+".json"), legacyDocument{
		Date: legacy, Content: "legacy", AppliedTemplates: []string{"sensitive"}, Agent: &AgentArea{Content: "public"},
	})
	for range 2 {
		archive, err := m.ReadArchive()
		if err != nil || !archive.Protected || !archive.IncompleteMigration || len(archive.Days) != 2 || archive.Days[1].Shared.Content != "public" {
			t.Fatalf("wrong protected archive or migration status: %v", err)
		}
		for _, day := range archive.Days {
			if !day.Shared.HasPrivate || day.Plaintext != "" || day.AppliedTemplates != nil {
				t.Fatal("personal data entered protected projection")
			}
		}
		m.Lock()
	}
}

func TestArchiveFailsClosedOnAmbiguousStore(t *testing.T) {
	const date = "2001-02-03"
	m := privateTestManager(t)
	if err := m.Save(&Scratchpad{Date: date, Content: "orphan"}); err != nil {
		t.Fatal(err)
	}
	ciphertext := readTestFile(t, filepath.Join(m.storageDir, date+".json"))
	for _, state := range []string{"missing", "disabled", "decrypting"} {
		t.Run(state, func(t *testing.T) {
			store := setupTestManager(t)
			if state != "missing" {
				metadata, _, err := m.readMetadata()
				if err != nil {
					t.Fatal(err)
				}
				metadata.State, metadata.Version = state, 2
				writeJSON(t, filepath.Join(store.storageDir, "privacy.json"), metadata)
			}
			if err := os.WriteFile(filepath.Join(store.storageDir, date+".json"), ciphertext, 0o600); err != nil {
				t.Fatal(err)
			}
			archive, err := store.ReadArchive()
			if archive != nil || err == nil || (state == "decrypting" && !errors.Is(err, ErrPrivacyDecrypting)) {
				t.Fatal("viewer ignored interrupted reversal or orphan ciphertext")
			}
		})
	}
	for _, store := range []*Manager{m, setupTestManager(t)} {
		path := filepath.Join(store.storageDir, "2001-02-05.json")
		for _, invalid := range []string{
			`{"date":"2001-02-05","version":99}`,
			`{"date":"2001-02-05","private":null}`,
			`{"date":"2001-02-05","Private":null}`,
			`{"date":"2001-02-05","version":2,"agent":{}}`,
			`{"date":"2001-02-05","agent":{"content":"","content":"duplicate"}}`,
		} {
			if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
				t.Fatal(err)
			}
			if archive, err := store.ReadArchive(); err == nil || archive != nil {
				t.Fatalf("invalid record admitted: %s", invalid)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if archive, err := store.ReadArchive(); err == nil || archive != nil {
			t.Fatal("viewer ignored a non-regular date path")
		}
	}
}
