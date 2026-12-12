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
	if err = save(note.Date, "newer content", "fresh edits"); err != nil {
		t.Fatalf("save after reloading = %v", err)
	}
	got, err = mgr.GetByDate(note.Date)
	if err != nil || got.Content != "fresh edits" || !strings.Contains(got.SharedSnapshot().Content, "concurrent") {
		t.Fatal("inline edit lost the concurrent shared update or did not publish")
	}
}
