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
						daysIndex, _, err := loadAll(mgr)
						if err != nil {
							b.Fatal(err)
						}
						if got := len(daysIndex.Dates()); got != days {
							b.Fatalf("loaded %d of %d days", got, days)
						}
					}
				})
				b.Run("CalendarStep", func(b *testing.B) {
					index, _, err := loadAll(mgr)
					if err != nil {
						b.Fatal(err)
					}
					app := tui.NewApp(index, tui.ModeCalendar)
					defer app.Close()
					cal, nb := app.Views()
					cal.SetThemePref(tui.ThemePrefDark)
					nb.SetThemePref(tui.ThemePrefDark)
					if locked {
						app.SetPrivacy(makePrivacyHooks(mgr))
					} else {
						app.SetPlaintextSource(makeSharedInspector(mgr), makePlaintextLoader(mgr))
					}
					// Use two known, populated dates, independent of today's date.
					pair := [...]string{"2000-01-15", "2000-01-16"}
					for _, date := range pair {
						if index.Preview(date) == "" {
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
