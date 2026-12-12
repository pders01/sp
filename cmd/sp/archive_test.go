package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

func TestArchiveDistinguishesPersonalSharedOnlyAndUnavailable(t *testing.T) {
	dir := t.TempDir()
	mgr, err := scratchpad.NewManagerAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	const personal, empty, shared, broken = "2000-01-01", "2000-01-02", "2000-01-03", "2000-01-04"
	for _, date := range []string{personal, empty, shared} {
		if date != shared {
			note := &scratchpad.Scratchpad{Date: date}
			if date == personal {
				note.Content = "personal writing"
				note.AppliedTemplates = []string{"work"}
			}
			if err = mgr.Save(note); err != nil {
				t.Fatal(err)
			}
		}
		if err = mgr.Append(date, "Updates", "synthetic", []string{"shared update"}); err != nil {
			t.Fatal(err)
		}
	}
	// Valid outer JSON passes the policy scan but fails record validation.
	if err = os.WriteFile(filepath.Join(dir, broken+".json"), []byte(`{"date":"2000-01-04","content":42}`), 0o600); err != nil {
		t.Fatal(err)
	}
	archive, err := app.LoadArchive(mgr)
	if err != nil {
		t.Fatal(err)
	}
	days, applied := archive.Days, archive.Applied
	if days.Protected() || !slices.Equal(days.Dates(), []string{broken, shared, empty, personal}) {
		t.Fatalf("unexpected archive: %v", days.Dates())
	}
	if days.Preview(personal) != "personal writing" || !strings.Contains(days.Day(personal).Shared, "shared update") || !slices.Equal(applied[personal], []string{"work"}) {
		t.Fatal("personal and shared projections did not reflect the saved revision")
	}
	for _, date := range []string{empty, shared} {
		if days.Day(date).HasPrivate != (date == empty) || days.Plaintext(date) != "" || !strings.Contains(days.Preview(date), "shared update") {
			t.Fatalf("incorrect presence or shared fallback for %s", date)
		}
	}
	if days.Day(broken).PreviewError() == "" || days.Plaintext(broken) != "" || days.Preview(broken) != "" {
		t.Fatal("load failure became note text or disappeared")
	}
}

func TestProtectedArchiveIsNotRescannedWhenAttachingViews(t *testing.T) {
	mgr := memoryFixture(t)
	if err := mgr.Append(memoryDate, "Updates", "synthetic", []string{"public preview"}); err != nil {
		t.Fatal(err)
	}
	archive, err := app.LoadArchive(mgr)
	if err != nil {
		t.Fatal(err)
	}
	view := tui.NewApp(archive.Days, tui.ModeCalendar)
	defer view.Close()
	cal, _ := view.Views()
	cal.SetCursor(memoryDate)
	hooks := app.PrivacyHooks(mgr)
	inspect := hooks.Inspect
	calls := 0
	hooks.Inspect = func(date string) (tui.PublicPage, error) {
		calls++
		return inspect(date)
	}
	hooks.Load = func(string) (tui.PrivatePage, error) {
		t.Fatal("calendar requested a decrypted document")
		return tui.PrivatePage{}, nil
	}
	view.SetPrivacy(hooks)
	view.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	if calls != 0 || !strings.Contains(view.View(), "public preview") || strings.Contains(view.View(), "synthetic original") {
		t.Fatal("startup rescanned the index or displayed the wrong projection")
	}
	view.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if calls != 1 || cal.HasData(cal.CursorDate()) {
		t.Fatal("cursor navigation did not inspect exactly one absent day")
	}
}
