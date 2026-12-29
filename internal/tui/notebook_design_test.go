package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestNotebookBodyUsesOneTwoCellInset(t *testing.T) {
	for _, pref := range []string{ThemePrefDark, ThemePrefLight} {
		n := newNotebookAt([]string{"2026-10-31"}, "2026-10-31")
		t.Cleanup(n.Close)
		n.SetThemePref(pref)
		n.seedPlaintext(map[string]string{"2026-10-31": "BODYCANARY"})
		found := false
		for _, line := range strings.Split(ansi.Strip(n.View()), "\n") {
			if idx := strings.Index(line, "BODYCANARY"); idx >= 0 {
				found = true
				if idx != 2 {
					t.Fatalf("%s: body starts at cell %d, want two-cell inset", pref, idx)
				}
			}
		}
		if !found {
			t.Fatal("note body missing")
		}
	}
}

func TestNotebookChronologyStripAndBounds(t *testing.T) {
	n := newNotebookAt([]string{"2026-10-31", "2026-10-27", "2026-11-02", "2026-10-29"}, "2026-10-31")
	t.Cleanup(n.Close)
	n.width = 100
	n.seedPlaintext(map[string]string{"2026-10-31": "Today"})
	for _, key := range []tea.KeyMsg{testKey("h"), {Type: tea.KeyLeft}, {Type: tea.KeyLeft}} {
		n.Update(key)
	}
	if n.GetCurrentPage() != "2026-10-27" {
		t.Fatal("earlier navigation did not stop at the earliest saved date")
	}
	for _, key := range []tea.KeyMsg{testKey("l"), {Type: tea.KeyRight}, {Type: tea.KeyRight}, {Type: tea.KeyRight}} {
		n.Update(key)
	}
	if n.GetCurrentPage() != "2026-11-02" {
		t.Fatal("later navigation did not stop at the latest saved date")
	}
	strip := strings.Split(ansi.Strip(n.renderFooter()), "\n")[0]
	prev := -1
	for _, date := range []string{"2026-10-27", "2026-10-29", "2026-10-31", "2026-11-02"} {
		idx := strings.Index(strip, date)
		if idx <= prev {
			t.Fatalf("date strip is not chronological: %q", strip)
		}
		prev = idx
	}
	for _, width := range []int{24, 40, 56, 80, 100} {
		n.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		for _, date := range n.pages {
			n.SetCurrentDate(date)
			footer := ansi.Strip(n.renderFooter())
			if !strings.Contains(footer, date) {
				t.Fatalf("width %d: selected date absent from pager: %q", width, footer)
			}
			assertFrameFits(t, n.View(), tea.WindowSizeMsg{Width: width, Height: 24})
		}
	}
}
