package tui

import (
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
func NewCalendar(dates []string) *Calendar { return newCalendar(notebook.New(dates)) }

func NewNotebook(dates []string) *Notebook {
	return newNotebookAt(dates, time.Now().Format(time.DateOnly))
}

func newNotebookAt(dates []string, today string) *Notebook {
	return newNotebook(notebook.New(dates), today)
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
