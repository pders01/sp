package tui

import (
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

func testKey(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func rawPhysical(key tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: key} }
