package tui

import (
	"strings"
	"testing"
	"time"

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
