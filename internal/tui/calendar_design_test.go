package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestCalendarDesignPreviewPrioritizesProseBeforeGrowingCells(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 100, Height: 30}, {Width: 80, Height: 24}} {
		cal := NewCalendar([]string{"2026-10-31"})
		cal.SetCursor("2026-10-31")
		cal.seedPlaintext(map[string]string{"2026-10-31": "# A note title\n\nA useful paragraph, not just its heading.\n\n## More\n\nDetails follow.\n"})
		cal.Update(size)
		if !strings.Contains(ansi.Strip(cal.View()), "A useful paragraph") {
			t.Fatalf("%dx%d excerpt spent its budget on headings/empty cells", size.Width, size.Height)
		}
		cal.Close()
	}
}

func TestCalendarDesignQuietYearTiles(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	for _, theme := range []string{ThemePrefDark, ThemePrefLight} {
		t.Run(theme, func(t *testing.T) {
			cal := NewCalendar([]string{"2026-03-31"})
			defer cal.Close()
			cal.SetThemePref(theme)
			cal.SetCursor("2026-01-31")
			p := cal.theme.Palette()
			for _, tile := range []struct {
				month time.Month
				title string
			}{
				{time.January, p.SelectedDate.Render("▌ January ▐")},
				{time.February, p.MutedText.Render("February")},
				{time.March, p.Header.Render("March")},
			} {
				view := cal.renderMonthTile(2026, tile.month, 20, 6)
				if !strings.Contains(view, tile.title) {
					t.Fatalf("month %d lost semantic theme styling: %q", tile.month, view)
				}
				plain := ansi.Strip(view)
				if tile.month != time.March && (strings.Contains(plain, "no entries") || strings.ContainsAny(plain, "·■")) {
					t.Fatalf("empty month has competing activity chrome: %q", plain)
				}
				if tile.month == time.March && (!strings.Contains(plain, "1 entry") || !strings.Contains(plain, "■")) {
					t.Fatal("quiet styling lost end-of-month activity")
				}
			}
		})
	}
}

func TestCalendarDesignBrandedPreviewAndWarmSelection(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	for _, theme := range []string{ThemePrefDark, ThemePrefLight} {
		t.Run(theme, func(t *testing.T) {
			cal := NewCalendar(nil)
			defer cal.Close()
			cal.SetThemePref(theme)
			cal.SetCursor("2020-08-31")
			cal.seedPlaintext(map[string]string{"2020-08-31": "# Public heading\n\nUseful public sentence."})
			p := cal.theme.Palette()
			preview := cal.renderDocumentPreview(80, 8)
			if !strings.Contains(preview, p.Header.Render("Preview · 2020-08-31 · Monday")) {
				t.Fatal("preview label does not use the semantic teal heading")
			}
			// The shared renderer owns Markdown safety, width and the two-cell
			// inset. Compare its visible excerpt, not standard Glamour styles.
			document := renderDocument(cal.days.Plaintext("2020-08-31"), cal.theme.Style(), 80)
			for _, line := range strings.Split(document, "\n") {
				if strings.TrimSpace(ansi.Strip(line)) != "" && !strings.Contains(preview, line) {
					t.Fatalf("preview does not use branded Markdown: %q", line)
				}
			}
			teal := regexp.MustCompile(`38;2;\d+;\d+;\d+`).FindString(p.Header.Render("heading"))
			if teal == "" {
				t.Fatal("semantic heading style has no true-color foreground")
			}
			headingFound := false
			for _, line := range strings.Split(preview, "\n") {
				if strings.Contains(ansi.Strip(line), "Public heading") {
					headingFound = strings.Contains(line, teal)
				}
			}
			if !headingFound {
				t.Fatalf("Markdown heading does not use the active semantic teal %q", teal)
			}
			if strings.Contains(preview, "48;") || strings.Contains(preview, "Enter: full note") {
				t.Fatal("ordinary heading excerpt has a colored block or duplicate open action")
			}
			for _, line := range strings.Split(ansi.Strip(preview), "\n") {
				if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "  ") {
					t.Fatalf("preview lost the common body inset: %q", line)
				}
			}
			cell := cal.renderDayCell(cal.cursor, cal.cursor.Month(), 10, 2)
			warm := lipgloss.NewStyle().Foreground(p.Highlight).Bold(true).Underline(true).Render("31")
			if !strings.Contains(cell, warm) || !strings.Contains(ansi.Strip(cell), "▌31•") {
				t.Fatal("selected date lost warm styling or non-color presence marker")
			}
		})
	}
}

func TestCalendarDesignChromeAndResizeMatrix(t *testing.T) {
	for _, theme := range []string{ThemePrefDark, ThemePrefLight} {
		for _, date := range []string{"2021-02-28", "2024-03-31", "2020-08-31"} {
			for _, year := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/year=%v", theme, date, year), func(t *testing.T) {
					cal := NewCalendar([]string{date})
					defer cal.Close()
					cal.SetThemePref(theme)
					cal.SetCursor(date)
					cal.templatesAvailable, cal.dateJumpAvailable = true, true
					cal.seedPlaintext(map[string]string{date: "Public title\nUseful public sentence."})
					if year {
						cal.view = ViewYear
					}
					for _, size := range []tea.WindowSizeMsg{
						{Width: 42, Height: 19}, {Width: 56, Height: 20},
						{Width: 80, Height: 24}, {Width: 100, Height: 30}, {Width: 120, Height: 50},
					} {
						cal.Update(size)
						view := cal.View()
						assertFrameFits(t, view, size)
						plain := ansi.Strip(view)
						if year && size.Width < 56 {
							if !strings.Contains(plain, "Resize terminal") {
								t.Fatal("four-column year grid has no resize guidance")
							}
							continue
						}
						for _, want := range []string{"sp / Calendar", "m/y: view", "?/F1: help", "q: quit"} {
							if !strings.Contains(plain, want) {
								t.Fatalf("%dx%d lost %q:\n%s", size.Width, size.Height, want, plain)
							}
						}
						if strings.Contains(plain, "Focus:") || strings.Contains(plain, "no entries") {
							t.Fatal("default view repeats focus/empty-entry diagnostics")
						}
						if year {
							for month := time.January; month <= time.December; month++ {
								if !strings.Contains(plain, month.String()) {
									t.Fatalf("year grid lost %s", month)
								}
							}
							if !strings.Contains(plain, "full month: ■ active range · none") {
								t.Fatal("quiet year view lost full-month legend")
							}
						} else if size.Width >= 80 && size.Height >= 24 {
							if !strings.Contains(plain, "Preview · "+date) || !strings.Contains(plain, "Useful public sentence.") {
								t.Fatal("ordinary frame lost a labelled useful preview")
							}
						}
					}
					cal.Update(tea.KeyMsg{Type: tea.KeyF1})
					if cal.keyHelp == nil || !strings.Contains(cal.keyHelp.content, cal.focusLine()) {
						t.Fatal("quieter view lost truthful focus details in F1")
					}
					for _, key := range []string{"m/y", "t/T", "Ctrl+T", "d"} {
						if !strings.Contains(cal.keyHelp.content, key) {
							t.Fatalf("secondary action %q is no longer discoverable through F1", key)
						}
					}
					if !year && (!strings.Contains(cal.keyHelp.content, "e/i") || !strings.Contains(cal.keyHelp.content, "choose template")) {
						t.Fatal("month actions removed from footer are absent from F1")
					}
				})
			}
		}
	}
}
