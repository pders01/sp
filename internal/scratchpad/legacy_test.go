package scratchpad

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyDataNeverOverwrittenOrPublished(t *testing.T) {
	const date = "2026-03-26"
	for _, tc := range []struct{ name, marker, page string }{
		{"active", `{"version":1}`, ""},
		{"incomplete", `{"version":2,"state":"decrypting"}`, ""},
		{"broken marker", `{`, ""},
		{"missing marker", "", `{"version":2,"date":"2026-03-26","private":{"payload":"opaque"},"agent":{"content":"update"}}`},
		{"disabled but ciphertext remains", `{"version":2,"state":"disabled"}`, `{"version":2,"date":"2026-03-26","private":{},"agent":{"content":"update"}}`},
		{"unknown field", "", `{"date":"2026-03-26","content":"original","future":1}`},
		{"duplicate field", "", `{"date":"2026-03-26","content":"original","content":"replacement"}`},
		{"unknown version", "", `{"version":4,"date":"2026-03-26","content":"original"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mgr := setupTestManager(t)
			note, err := mgr.GetByDate(date)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"privacy.json": tc.marker, date + ".json": tc.page}
			for name, data := range files {
				if data != "" {
					if err = os.WriteFile(filepath.Join(mgr.storageDir, name), []byte(data), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err = mgr.GetByDate(date); err == nil {
				t.Fatal("read succeeded")
			}
			if _, err = mgr.ReadShared(date); err == nil {
				t.Fatal("agent read succeeded")
			}
			if mgr.Save(note) == nil || mgr.Append(date, "Work", "bot", []string{"new"}) == nil || mgr.Migrate(date) == nil || mgr.Delete(date) == nil {
				t.Fatal("write succeeded")
			}
			for name, want := range files {
				data, err := os.ReadFile(filepath.Join(mgr.storageDir, name))
				if want == "" && errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil || string(data) != want {
					t.Fatalf("changed %s", name)
				}
			}
		})
	}
}

func TestAgentOnlyPageCanBeEditedWithoutMigration(t *testing.T) {
	mgr := setupTestManager(t)
	const date = "2026-03-26"
	file := filepath.Join(mgr.storageDir, date+".json")
	const original = `{"version":2,"date":"2026-03-26","agent":{"content":"### Work\n\n- update\n","modified":"2026-03-26T01:00:00Z"}}`
	if err := os.WriteFile(file, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	note, err := mgr.GetByDate(date)
	if err != nil || note.Content != "### Work\n\n- update\n" {
		t.Fatal(note, err)
	}
	if data, readErr := os.ReadFile(file); readErr != nil || string(data) != original {
		t.Fatal("read rewrote old page")
	}
	note.Content += "- human\n"
	if err = mgr.Save(note); err != nil {
		t.Fatal(err)
	}
	got, err := mgr.ReadShared(date)
	if err != nil || got.Content != note.Content {
		t.Fatal(got, err)
	}
}
