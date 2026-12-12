package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestCalendarMonthSharedNavigationDoesNotScrollGrid(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })

	// June starts on Monday. Two full weeks share a heading; the 15th is private only.
	var dates []string
	for day := 1; day <= 15; day++ {
		dates = append(dates, fmt.Sprintf("2026-06-%02d", day))
	}
	cal := NewCalendar(dates)
	cal.SetThemePref(ThemePrefDark)
	app := NewApp(cal, NewNotebook(dates), ModeCalendar)
	defer app.Close()
	app.SetPrivacy(PrivacyHooks{Inspect: func(date string) (PublicPage, error) {
		if date == dates[14] {
			return PublicPage{HasPrivate: true}, nil
		}
		return PublicPage{Shared: "## 👩‍💻 Updates\n\n- Daily sync for " + date, HasPrivate: date == dates[3]}, nil
	}})

	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 126, Height: 40}} {
		app.Update(size)
		cal.SetCursor(dates[0])
		for _, date := range dates {
			frame := app.View()
			assertRenderedTerminalOutput(t, frame)
			plain := ansi.Strip(frame)
			if !strings.Contains(plain, "Preview · "+date) || strings.Count(plain, "▌") != 1 {
				t.Fatalf("lost focus on %s:\n%s", date, plain)
			}
			if date == dates[14] {
				if !strings.Contains(plain, "Private note hidden.") {
					t.Fatalf("lost private-only placeholder:\n%s", plain)
				}
			} else if !strings.Contains(plain, "👩‍💻 Updates") || !strings.Contains(plain, "Daily sync for "+date) {
				t.Fatalf("lost shared preview on %s:\n%s", date, plain)
			}
			// Simulate a terminal that paints the two emoji separately. Even
			// one wrapped preview row scrolls the grid before the next diff.
			for _, line := range strings.Split(plain, "\n") {
				if cells := ansi.StringWidth(strings.ReplaceAll(line, "👩‍💻", "👩💻")); cells > size.Width {
					t.Fatalf("%s: %d cells wrap at %d: %q", date, cells, size.Width, line)
				}
			}
			app.Update(tea.KeyMsg{Type: tea.KeyRight})
		}
	}
}
