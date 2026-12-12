package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/tui"
)

func TestViewerRunnerRecoversBeforeLockAndReport(t *testing.T) {
	mgr := memoryFixture(t)
	t.Setenv("EDITOR", "synthetic-editor-must-not-be-resolved")
	const draft = "unsaved synthetic draft"
	stopped := errors.New("synthetic terminal failure")
	var report bytes.Buffer
	err := app.RunViewer(mgr, config.Default(), app.ViewerOptions{Mode: tui.ModeNotebook}, &report, func(view *tui.App) error {
		view.Update(tea.WindowSizeMsg{Width: 100, Height: 35})
		view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
		view.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})
		view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(draft), Paste: true})
		return stopped
	})
	if !errors.Is(err, stopped) || mgr.IsUnlocked() || strings.Contains(err.Error()+report.String(), draft) {
		t.Fatal("terminal error, private diagnostics or relock were mishandled")
	}
	refs, listErr := mgr.ListRecoveries()
	if listErr != nil || len(refs) != 1 || !refs[0].Encrypted ||
		!strings.Contains(err.Error(), refs[0].Path) || !strings.Contains(report.String(), strconv.Quote(refs[0].Path)) {
		t.Fatal("shutdown did not seal and report exactly one encrypted artifact")
	}
	if unlockErr := mgr.Unlock([]byte(memoryPassword)); unlockErr != nil {
		t.Fatal(unlockErr)
	}
	recovered, readErr := mgr.ReadRecovery(refs[0].Path)
	if readErr != nil || recovered.Content != "synthetic original"+draft {
		t.Fatal("recovery did not preserve the exact draft")
	}
}

func TestViewerRefreshesAppendsAfterArchiveScan(t *testing.T) {
	for _, protected := range []bool{false, true} {
		mgr := memoryFixture(t)
		if !protected {
			if err := mgr.DisablePrivacy([]byte(memoryPassword)); err != nil {
				t.Fatal(err)
			}
		}
		mgr.Lock()
		var report bytes.Buffer
		err := app.RunViewer(mgr, config.Default(), app.ViewerOptions{Mode: tui.ModeNotebook}, &report, func(view *tui.App) error {
			view.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			if appendErr := mgr.Append(memoryDate, "Updates", "synthetic", []string{"fresh append"}); appendErr != nil {
				return appendErr
			}
			view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
			frame := view.View()
			if !strings.Contains(frame, "fresh append") || strings.Contains(frame, "synthetic original") {
				t.Fatalf("shared reader reused a stale projection (protected=%v)", protected)
			}
			return nil
		})
		if err != nil || report.Len() != 0 {
			t.Fatalf("unexpected viewer failure or migration warning: %v", err)
		}
	}
}

func TestPlaintextViewerCannotSeedEditorFromEncryptedRevision(t *testing.T) {
	mgr := memoryFixture(t)
	if err := mgr.DisablePrivacy([]byte(memoryPassword)); err != nil {
		t.Fatal(err)
	}
	view, err := app.NewViewer(mgr, config.Default(), tui.ModeNotebook, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if err = mgr.EnablePrivacy([]byte(memoryPassword)); err != nil || !mgr.IsUnlocked() {
		t.Fatal("test requires a changed policy and an unlocked key")
	}
	tmp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	t.Setenv("EDITOR", strconv.Quote(os.Args[0]))
	view.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	buffers, err := filepath.Glob(filepath.Join(tmp, "sp-*.md"))
	if err != nil || len(buffers) != 0 || !strings.Contains(view.View(), "store save policy changed") {
		t.Fatal("stale viewer did not reject an encrypted external editor baseline")
	}
}
