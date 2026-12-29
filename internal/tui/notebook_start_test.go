package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestNotebookStartupPrefersTodayOverFuturePage(t *testing.T) {
	today := "2026-02-14"
	n := newNotebookAt([]string{"2026-02-13", today, "2026-02-15"}, today)
	defer n.Close()
	if n.GetCurrentPage() != today {
		t.Fatalf("notebook opened %s instead of today %s", n.GetCurrentPage(), today)
	}
}

func TestNotebookStartupFallbacksAreExplicitAndDoNotInsertToday(t *testing.T) {
	for _, tc := range []struct {
		pages        []string
		want, status string
	}{
		{[]string{"2026-02-13", "2026-03-01", "2026-02-12"}, "2026-02-13", "newest earlier"},
		{[]string{"2026-03-01", "2026-02-15"}, "2026-02-15", "nearest future"},
		{[]string{"2026-02-14", "2026-03-01"}, "2026-02-14", ""},
	} {
		app := testViewerAt(tc.pages, ModeNotebook, "2026-02-14")
		n := app.nb
		if n.GetCurrentPage() != tc.want || len(n.pages) != len(tc.pages) || !strings.Contains(n.theme.StatusText(), tc.status) {
			t.Fatalf("startup selected %s, status %q", n.GetCurrentPage(), n.theme.StatusText())
		}
		app.Close()
	}
}

func TestNotebookTodayShortcutDoesNotPublish(t *testing.T) {
	a := testViewerAt([]string{"2001-02-03"}, ModeNotebook, "2001-02-04")
	defer a.Close()
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}, Paste: true})
	if a.nb.GetCurrentPage() != "2001-02-03" {
		t.Fatal("paste moved the selection")
	}
	a.Update(testKey("t"))
	if a.nb.GetCurrentPage() != time.Now().Format(time.DateOnly) || len(a.days.Dates()) != 1 {
		t.Fatal("today shortcut used stale startup date or published an empty record")
	}
}

func TestEmptyNotebookLiteralEnterTextDoesNotCreate(t *testing.T) {
	app := workflowApp(t, ModeNotebook, nil)
	app.Update(testKey("enter"))
	if len(app.nb.pages) != 0 || app.IsQuitting() {
		t.Fatal("literal key-name text triggered an empty-state creation")
	}
}

func TestNotebookEmptyViewIsBoundedAndClosingDoesNotCreate(t *testing.T) {
	app := workflowApp(t, ModeNotebook, nil)
	for _, size := range layoutSizes {
		app.Update(size)
		assertFrameFits(t, app.View(), size)
	}
	app.Update(testKey("q"))
	if len(app.nb.pages) != 0 || len(app.days.Dates()) != 0 {
		t.Fatal("closing the empty notebook created a note")
	}
}

func TestNotebookEmptyStateOffersCreationWithoutSavingOnOpen(t *testing.T) {
	app := workflowApp(t, ModeNotebook, nil)
	if app.nb.GetCurrentPage() != "" || len(app.days.Dates()) != 0 {
		t.Fatal("opening empty notebook created an entry")
	}
	if !strings.Contains(app.View(), "create today") {
		t.Fatal("empty notebook does not offer creation")
	}
	got := recordEditDate(app.external)
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if *got != app.nb.today || app.IsQuitting() {
		t.Fatal("creation did not request today's note in place")
	}
	if len(app.days.Dates()) != 0 {
		t.Fatal("creation intent was represented as a saved entry")
	}
}
