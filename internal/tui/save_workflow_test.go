package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
)

func workflowEdit(t *testing.T, date, original, content string) editDoneMsg {
	t.Helper()
	path := filepath.Join(t.TempDir(), "edit.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return editDoneMsg{date: date, baseline: editstate.Baseline{Text: original}, path: path, cleanup: func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}}
}

func workflowApp(t *testing.T, mode AppMode, contents map[string]string) *App {
	t.Helper()
	dates := make([]string, 0, len(contents))
	for date := range contents {
		dates = append(dates, date)
	}
	app := testViewer(dates, mode)
	t.Cleanup(app.Close)
	app.nb.seedPlaintext(contents)
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	return app
}

func TestSaveWorkflowExternalEditsSynchronizeBothViews(t *testing.T) {
	for _, mode := range []AppMode{ModeCalendar, ModeNotebook} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			const first, second = "2024-01-02", "2024-01-01"
			app := workflowApp(t, mode, map[string]string{first: "old first", second: "old second"})
			saves := 0
			save := func(_, _, _ string) error { saves++; return nil }
			app.external.save = save
			app.nb.SetCurrentDate(first)
			app.Update(workflowEdit(t, first, "old first", "updated first"))
			if mode == ModeNotebook {
				app.Update(tea.KeyMsg{Type: tea.KeyRight})
			}
			app.Update(workflowEdit(t, second, "old second", "updated second"))
			if saves != 2 {
				t.Fatalf("saves = %d", saves)
			}
			for date, want := range map[string]string{first: "updated first", second: "updated second"} {
				if app.nb.days.Plaintext(date) != want || app.cal.days.Plaintext(date) != want || extractPreview(app.cal.days.Plaintext(date)) != want {
					t.Fatalf("views disagree for %s: notebook=%q calendar=%q preview=%q", date,
						app.nb.days.Plaintext(date), app.cal.days.Plaintext(date), extractPreview(app.cal.days.Plaintext(date)))
				}
			}
		})
	}
}

func TestSaveWorkflowCurrentPageRefreshPreservesReadingPosition(t *testing.T) {
	const date = "2024-01-01"
	original := strings.Repeat("line\n\n", 60)
	app := workflowApp(t, ModeNotebook, map[string]string{date: original})
	app.nb.viewport.SetYOffset(10)
	app.external.save = func(_, _, _ string) error { return nil }
	app.Update(workflowEdit(t, date, original, original+"new line\n"))
	if app.nb.viewport.YOffset != 10 {
		t.Fatal("refreshing the current page unexpectedly reset its scroll position")
	}
}

func TestSaveWorkflowCalendarCreationPreservesNotebookFocus(t *testing.T) {
	const oldDate, newDate = "2024-01-01", "2024-01-02"
	app := workflowApp(t, ModeCalendar, map[string]string{oldDate: "existing note"})
	app.cal.SetCursor(newDate)
	app.external.save = func(_, _, _ string) error { return nil }
	app.Update(workflowEdit(t, newDate, "", "new note"))
	if app.nb.GetCurrentPage() != oldDate || !app.cal.HasData(newDate) {
		t.Fatal("new publication changed notebook focus or was not marked in the calendar")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	date, content := app.nb.CurrentContent()
	if date != newDate || content != "new note" {
		t.Fatalf("drill after save = %q, %q", date, content)
	}
}

func TestSaveWorkflowUnchangedAndFailedEditsDoNotCreatePages(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprint(failure), func(t *testing.T) {
			const date = "2024-01-01"
			app := workflowApp(t, ModeCalendar, nil)
			calls := 0
			app.external.save = func(_, _, _ string) error { calls++; return errors.New("disk full") }
			content := ""
			if failure {
				content = "unsaved draft"
			}
			msg := workflowEdit(t, date, "", content)
			app.Update(msg)
			if app.cal.HasData(date) || len(app.nb.pages) != 0 {
				t.Fatal("a non-publication created a phantom page")
			}
			if failure {
				if calls != 1 || !strings.Contains(app.cal.theme.StatusText(), "disk full") {
					t.Fatal("failed write was not reported")
				}
				if _, err := os.Stat(msg.path); err != nil {
					t.Fatal("failed write lost its buffer")
				}
			} else if calls != 0 || app.cal.theme.StatusText() != "No changes." {
				t.Fatal("unchanged edit wrote data or claimed it was saved")
			}
		})
	}
}

func TestSaveWorkflowExternalDurabilityWarningStillRefreshesViews(t *testing.T) {
	for _, mode := range []AppMode{ModeCalendar, ModeNotebook} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			const date = "2024-01-01"
			app := workflowApp(t, mode, map[string]string{date: "old"})
			save := func(_, _, _ string) error { return fmt.Errorf("sync: %w", scratchpad.ErrDurabilityUnconfirmed) }
			app.external.save = save
			msg := workflowEdit(t, date, "old", "published")
			_, cmd := app.Update(msg)
			if app.cal.days.Plaintext(date) != "published" || app.nb.days.Plaintext(date) != "published" {
				t.Fatal("published-but-unconfirmed content was not synchronized")
			}
			status := app.cal.theme.StatusText()
			if mode == ModeNotebook {
				status = app.nb.theme.StatusText()
			}
			if !strings.Contains(status, "Saved, but durability is unconfirmed") || !strings.Contains(status, msg.path) || cmd != nil {
				t.Fatalf("durability outcome = %q, expiration=%v", status, cmd != nil)
			}
			if _, err := os.Stat(msg.path); err != nil {
				t.Fatal("unconfirmed write discarded its recovery buffer")
			}
		})
	}
}

func TestSaveWorkflowVisitingMissingDateDoesNotMarkItSaved(t *testing.T) {
	app := workflowApp(t, ModeCalendar, nil)
	date := app.cal.CursorDate()
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.cal.HasData(date) {
		t.Fatal("visiting and leaving an unsaved page created a calendar entry")
	}
}
