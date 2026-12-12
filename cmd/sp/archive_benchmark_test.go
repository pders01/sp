package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// Measure individual operations, not wall-clock process startup. All cases use
// disposable stores. Setup, encryption, key derivation and initial layout are
// outside the timed loops; the OS file cache is not flushed.
func BenchmarkArchive(b *testing.B) {
	for _, locked := range []bool{false, true} {
		mode := "plaintext"
		if locked {
			mode = "locked"
		}
		for _, days := range []int{100, 1000, 5000} {
			b.Run(fmt.Sprintf("%s/%d", mode, days), func(b *testing.B) {
				mgr := archiveFixture(b, days, locked)
				b.Run("PrivacyStatus", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if _, err := mgr.PrivacyStatus(); err != nil {
							b.Fatal(err)
						}
					}
				})
				b.Run("LoadAll", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if dates, _, _, err := loadAll(mgr); err != nil || len(dates) != days {
							b.Fatalf("loaded %d of %d days: %v", len(dates), days, err)
						}
					}
				})
				b.Run("CalendarStep", func(b *testing.B) {
					dates, contents, _, err := loadAll(mgr)
					if err != nil {
						b.Fatal(err)
					}
					cal, nb := tui.NewCalendar(dates), tui.NewNotebook(dates)
					cal.SetThemePref(tui.ThemePrefDark)
					cal.SetContents(contents)
					nb.SetContents(contents)
					app := tui.NewApp(cal, nb, tui.ModeCalendar)
					defer app.Close()
					if locked {
						app.SetPrivacy(makePrivacyHooks(mgr))
					} else {
						app.SetSharedInspector(makeSharedInspector(mgr))
					}
					// Use two known, populated dates, independent of today's date.
					pair := [...]string{"2000-01-15", "2000-01-16"}
					for _, date := range pair {
						if contents[date] == "" || strings.HasPrefix(contents[date], "Error loading:") {
							b.Fatalf("missing calendar preview on %s", date)
						}
					}
					cal.SetCursor(pair[0])
					app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
					keys := [...]tea.KeyMsg{{Type: tea.KeyRight}, {Type: tea.KeyLeft}}
					i := 0
					b.ReportAllocs()
					for b.Loop() {
						app.Update(keys[i%2])
						_ = app.View()
						i++
					}
					if cal.CursorDate() != pair[i%2] {
						b.Fatal("calendar did not navigate between fixture dates")
					}
				})
			})
		}
	}
}

func archiveFixture(b *testing.B, days int, locked bool) *scratchpad.Manager {
	b.Helper()
	var mgr *scratchpad.Manager
	var dir string
	if locked {
		mgr = memoryFixture(b) // Includes the first day; replace it below.
	} else {
		dir = b.TempDir()
		var err error
		mgr, err = scratchpad.NewManagerAt(dir)
		if err != nil {
			b.Fatal(err)
		}
	}
	start, err := time.Parse(time.DateOnly, memoryDate)
	if err != nil {
		b.Fatal(err)
	}
	body := "# Daily note\n\n" + strings.Repeat("Synthetic notebook paragraph. ", 32)
	for i := range days {
		day := start.AddDate(0, 0, i)
		date := day.Format(time.DateOnly)
		note, err := mgr.GetByDate(date)
		if err != nil {
			b.Fatal(err)
		}
		note.Content = body
		note.Agent.Content = "### Updates\n\n- Synthetic update for " + date + "\n"
		if locked {
			if saveErr := mgr.SaveWithPrivacyPolicy(note, true); saveErr != nil {
				b.Fatal(saveErr)
			}
			continue
		}
		// Write the legacy JSON fixture directly to avoid an archive-wide
		// policy scan on every setup write. Timed reads use the real manager.
		data, err := json.Marshal(note)
		if err != nil {
			b.Fatal(err)
		}
		if writeErr := os.WriteFile(filepath.Join(dir, date+".json"), data, 0o600); writeErr != nil {
			b.Fatal(writeErr)
		}
	}
	mgr.Lock()
	return mgr
}
