package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/pders01/sp/internal/scratchpad"
)

func TestExternalSaverChecksOriginalContent(t *testing.T) {
	mgr, managerErr := scratchpad.NewManagerAt(t.TempDir())
	if managerErr != nil {
		t.Fatal(managerErr)
	}
	note := &scratchpad.Scratchpad{Date: "2024-01-01", Content: "original"}
	if err := mgr.Save(note); err != nil {
		t.Fatal(err)
	}
	note.Content = "newer content"
	if err := mgr.Save(note); err != nil {
		t.Fatal(err)
	}
	save := makeExternalSaver(mgr)
	if err := save(note.Date, "original", "stale edits"); !errors.Is(err, scratchpad.ErrConflict) {
		t.Fatalf("stale save = %v, want ErrConflict", err)
	}
	got, err := mgr.GetByDate(note.Date)
	if err != nil || got.Content != "newer content" {
		t.Fatalf("stale edit overwrote current content: %+v, %v", got, err)
	}
	if err = mgr.Append(note.Date, "Updates", "synthetic", []string{"concurrent"}); err != nil {
		t.Fatal(err)
	}
	if err = save(note.Date, "newer content", "stale edits"); !errors.Is(err, scratchpad.ErrConflict) {
		t.Fatalf("concurrent append not detected: %v", err)
	}
	got, err = mgr.GetByDate(note.Date)
	if err != nil || !strings.Contains(got.Content, "concurrent") {
		t.Fatal("agent update lost")
	}
	if err = save(note.Date, got.Content, "human revision"); err != nil {
		t.Fatal(err)
	}
	page, err := mgr.ReadShared(note.Date)
	if err != nil || page.Content != "human revision" {
		t.Fatal("agent did not see human edit")
	}
}
