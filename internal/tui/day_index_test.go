package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/notebook"
)

func testViewer(dates []string, mode AppMode) *App {
	return NewApp(notebook.New(dates), mode)
}

func testViewerAt(dates []string, mode AppMode, today string) *App {
	return newAppAt(notebook.New(dates), mode, today)
}

// Standalone rendering fixtures use the same constructors as App.
func NewCalendar(dates []string) *Calendar {
	days := notebook.New(dates)
	return newCalendar(days, &externalEdits{drafts: make(map[string]editDoneMsg), onLoad: days.SetPlaintext, onChange: days.SetPlaintext})
}

func NewNotebook(dates []string) *Notebook {
	return newNotebookAt(dates, time.Now().Format(time.DateOnly))
}

func newNotebookAt(dates []string, today string) *Notebook {
	edits := &externalEdits{drafts: make(map[string]editDoneMsg)}
	n := newNotebook(notebook.New(dates), today, edits)
	edits.onLoad, edits.onChange = n.SetPageContent, n.SetPageContent
	return n
}

func (n *Notebook) CurrentContent() (date, content string) {
	date = n.GetCurrentPage()
	return date, n.days.Plaintext(date)
}

func (c *Calendar) seedPlaintext(contents map[string]string) {
	for date, body := range contents {
		c.days.SetPlaintext(date, body)
	}
}

func (n *Notebook) seedPlaintext(contents map[string]string) {
	for date, body := range contents {
		n.days.SetPlaintext(date, body)
	}
	n.updateViewportContent()
}

func (n *Notebook) seedShared(date, shared string) {
	page := n.days.Day(date).PublicPage
	page.Shared = shared
	n.days.Inspect(date, page, nil)
	n.updateViewportContent()
}

func TestReaderDropsDecryptedDocumentOnExitAndRestoresPosition(t *testing.T) {
	const date = "2026-03-01"
	app := workflowApp(t, ModeCalendar, map[string]string{date: ""})
	app.cal.SetCursor(date)
	store := &workflowPrivateStore{
		private: map[string]string{date: strings.Repeat("PRIVATE_CANARY\n\n", 100)},
		shared:  map[string]string{date: "public update"},
	}
	app.SetPrivacy(store.hooks())
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app.nb.viewport.SetYOffset(17)
	for _, key := range []tea.KeyMsg{privacyKey("c"), {Type: tea.KeyEsc}} {
		app.Update(key)
		if app.nb.document != (readerDocument{}) || strings.Contains(app.nb.viewport.View(), "PRIVATE_CANARY") || app.nb.positions[date] != 17 {
			t.Fatal("leaving the personal reader retained a decrypted projection or lost its offset")
		}
		assertIndexExcludes(t, app, "PRIVATE_CANARY")
		if app.nb.sharedActive() {
			app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		} else {
			app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		}
		if !strings.Contains(app.View(), "PRIVATE_CANARY") || app.nb.viewport.YOffset != 17 {
			t.Fatal("return did not restore the personal document and its position")
		}
	}
	if len(store.loads) != 3 {
		t.Fatalf("expected one load per entry, got %v", store.loads)
	}
}

func TestProtectDoesNotReinterpretPlaintextAsShared(t *testing.T) {
	const date = "2026-03-01"
	app := workflowApp(t, ModeNotebook, map[string]string{date: "PRIVATE_PLAINTEXT"})
	app.SetPrivacy(PrivacyHooks{}) // No inspector or loader to overwrite a stale preview.
	app.Update(privacyKey("c"))
	if app.nb.sharedActive() || strings.Contains(app.View(), "PRIVATE_PLAINTEXT") || !strings.Contains(app.View(), "Note locked") {
		t.Fatal("switching modes reused plaintext as shared or personal display text")
	}
	assertIndexExcludes(t, app, "PRIVATE_PLAINTEXT")
}

func TestPublicDiscoveryLoadsPersonalTextOnlyOnReaderEntry(t *testing.T) {
	const date, earlier = "2026-03-01", "2026-02-28"
	app := workflowApp(t, ModeCalendar, map[string]string{earlier: "older"})
	app.cal.SetCursor(earlier)
	public := PublicPage{HasPrivate: true, Shared: "shared update"}
	loads := 0
	app.SetPlaintextSource(func(d string) (PublicPage, error) {
		if d == earlier {
			return PublicPage{HasPrivate: true}, nil
		}
		return public, nil
	}, func(d string) (notebook.PlaintextPage, error) {
		loads++
		if d != date || app.mode != ModeNotebook || app.nb.sharedActive() {
			t.Fatal("personal read outside the selected notebook page")
		}
		if loads == 1 {
			return notebook.PlaintextPage{}, errors.New("synthetic load failure")
		}
		return notebook.PlaintextPage{PublicPage: public, Text: "new personal note", Applied: []string{"work"}}, nil
	})
	app.Update(tea.KeyMsg{Type: tea.KeyRight})
	if loads != 0 || !app.cal.HasData(date) || app.nb.GetCurrentPage() != earlier || len(app.nb.pages) != 2 {
		t.Fatal("discovery opened a note, moved the reader or missed the new date")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if loads != 1 || !strings.Contains(app.View(), "Personal note unavailable") || app.nb.viewportReady {
		t.Fatal("failed personal read was mistaken for a saved empty note")
	}
	app.Update(privacyKey("c"))
	if loads != 1 || !strings.Contains(app.View(), "shared update") {
		t.Fatal("personal failure prevented independent public inspection")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if loads != 2 || !strings.Contains(app.View(), "new personal note") || !app.templateApplied(date, "work") {
		t.Fatal("explicit return did not recover the personal snapshot")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	public = PublicPage{}
	app.Update(tea.KeyMsg{Type: tea.KeyLeft})
	app.Update(tea.KeyMsg{Type: tea.KeyRight})
	if app.cal.HasData(date) || app.templateApplied(date, "work") || app.days.Plaintext(date) != "" || app.nb.sharedText(date) != "" || strings.Contains(app.View(), "new personal note") {
		t.Fatal("deleted record left stale text or a saved marker")
	}
}

func TestSharedOnlyEditorLoadAndConcurrentRemovalDoNotPublish(t *testing.T) {
	const date = "2026-03-01"
	app := testViewer([]string{date}, ModeNotebook)
	defer app.Close()
	app.days.Inspect(date, PublicPage{Shared: "public only"}, nil)
	app.noteLoaded(date, "")
	if app.days.Day(date).HasPrivate || app.days.Preview(date) != "public only" {
		t.Fatal("an unchanged empty editor manufactured a personal note")
	}
	app.SetPlaintextSource(func(string) (PublicPage, error) {
		return PublicPage{HasPrivate: true}, nil
	}, func(string) (notebook.PlaintextPage, error) {
		return notebook.PlaintextPage{}, nil // Removed between inspection and read.
	})
	app.drillToNotebook(date)
	if app.cal.HasData(date) || !strings.Contains(app.View(), "No personal note") {
		t.Fatal("a missing personal snapshot became an empty saved day")
	}
}

func assertIndexExcludes(t *testing.T, app *App, canary string) {
	t.Helper()
	if app.nb.days != app.days || app.cal.days != app.days || !app.days.Protected() {
		t.Fatal("views do not share one protected day index")
	}
	for _, date := range append(app.days.Dates(), app.nb.pages...) {
		day := app.days.Day(date)
		if app.days.Plaintext(date) != "" || strings.Contains(day.Shared, canary) || strings.Contains(app.days.Preview(date), canary) {
			t.Fatalf("private text entered index for %s", date)
		}
	}
}
