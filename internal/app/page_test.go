package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

func TestCalendarAndNotebookRefreshTheSameDay(t *testing.T) {
	mgr, err := scratchpad.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	note, err := mgr.GetToday()
	if err != nil {
		t.Fatal(err)
	}
	note.Content = "Human plan"
	if err = mgr.Save(note); err != nil {
		t.Fatal(err)
	}
	view, err := NewViewer(mgr, config.Default(), tui.ModeCalendar)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	view.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
	if err = mgr.Append(note.Date, "Work", "bot", []string{"Agent update"}); err != nil {
		t.Fatal(err)
	}
	view.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'c'}}, {Type: tea.KeyEsc}} {
		view.Update(key)
		frame := ansi.Strip(view.View())
		if !strings.Contains(frame, "Human plan") || !strings.Contains(frame, "Agent update") || strings.Contains(frame, "Shared updates available") {
			t.Fatalf("page not visible in %v: %s", view.Mode(), frame)
		}
	}
	if view.Mode() != tui.ModeCalendar {
		t.Fatal("unexpected secondary view")
	}
}
