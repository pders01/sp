package main

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editorcore"
	"github.com/pders01/sp/internal/editorterminal"
	"github.com/pders01/sp/internal/privateedit"
	"github.com/pders01/sp/internal/tui"
)

// Only the two terminal transports are simulated. Exercise real async unlock,
// bundled Vim, generation-bound saves, recovery and the viewer's close path.
func TestViewerVimUnlockOnceAndReturn(t *testing.T) {
	mgr := memoryFixture(t)
	mgr.Lock()
	cfg := config.Default()
	cfg.Editor.Private = "vim"
	d := memoryDeps(t)
	var report bytes.Buffer
	var original *tui.App
	segments, edits := 0, 0
	d.run = func(ctx context.Context, o editorterminal.Options) (editorterminal.Report, error) {
		edits++
		if edits != segments || o.Manager != mgr || !mgr.IsUnlocked() || o.DocumentID != memoryDate || o.Driver != nil || !o.ForwardEditorControls {
			t.Fatal("Vim did not inherit the selected date and unlocked manager")
		}
		e, err := privateedit.OpenInMemory(ctx, mgr, editorcore.Options{DocumentID: memoryDate, Width: 80, Height: 20}, o.InMemory)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.Type(ctx, "AX"); err != nil {
			t.Fatal(err)
		}
		if _, err = e.Key(ctx, "Escape"); err != nil {
			t.Fatal(err)
		}
		var result privateedit.Result
		if edits == 1 {
			memoryEx(t, e, "wq")
			result, err = e.Finish(ctx)
		} else {
			memoryEx(t, e, "q!")
			result, err = e.Cancel(ctx, true)
		}
		if err != nil || !result.Closed {
			t.Fatal("Vim did not settle the edit")
		}
		return editorterminal.Report{Editor: e, Outcome: result}, nil
	}
	options := app.ViewerOptions{Mode: tui.ModeNotebook, Vim: viewerVim(mgr, d)}
	err := app.RunViewer(mgr, cfg, options, &report, func(view *tui.App) error {
		segments++
		view.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		_, nb := view.Views()
		if nb.GetCurrentPage() != memoryDate || view.Mode() != tui.ModeNotebook {
			t.Fatal("selection changed across handoff")
		}
		var cmd tea.Cmd
		switch segments {
		case 1:
			original = view
			view.Update(tea.KeyMsg{Type: tea.KeyEnter})
			view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(memoryPassword), Paste: true})
			_, submit := view.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if submit == nil {
				t.Fatal("expected an asynchronous unlock")
			}
			batch := submit().(tea.BatchMsg)
			_, cmd = view.Update(batch[0]())
		case 2, 3:
			if view != original || !mgr.IsUnlocked() || !strings.Contains(view.View(), "originalX") || strings.Contains(view.View(), "originalXX") {
				t.Fatal("reader did not return to the saved revision in the same session")
			}
			if segments == 3 {
				view.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
				if mgr.IsUnlocked() || strings.Contains(view.View(), "originalX") {
					t.Fatal("relock left private text visible")
				}
				return nil
			}
			_, cmd = view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
		default:
			t.Fatal("unexpected extra terminal program")
		}
		if cmd == nil || !view.TerminalDone() || view.IsQuitting() || view.View() != "" {
			t.Fatal("handoff did not yield the terminal and hide the private view")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("viewer terminal would not stop")
		}
		return nil
	})
	if err != nil || edits != 2 || segments != 3 || mgr.IsUnlocked() {
		t.Fatalf("session failed: %v; edits=%d segments=%d", err, edits, segments)
	}
	refs, err := mgr.ListRecoveries()
	if err != nil || len(refs) != 1 || !refs[0].Encrypted {
		t.Fatal("expected exactly one encrypted recovery on disk")
	}
	// WriteRecoveryReport uses %q, including escaped Windows path separators.
	if strings.Count(report.String(), strconv.Quote(refs[0].Path)) != 1 {
		t.Fatal("expected the quoted recovery path exactly once in the exit report")
	}
	if strings.Contains(report.String(), "originalX") {
		t.Fatal("exit report exposed private note text")
	}
}

func TestViewerVimAdmissionFailureClosesWithoutFallback(t *testing.T) {
	mgr := memoryFixture(t)
	cfg := config.Default()
	cfg.Editor.Private = "vim"
	d := memoryDeps(t)
	unavailable := errors.New("synthetic assets unavailable")
	d.assets = func() error { return unavailable }
	var report bytes.Buffer
	options := app.ViewerOptions{Mode: tui.ModeCalendar, Vim: viewerVim(mgr, d)}
	err := app.RunViewer(mgr, cfg, options, &report, func(view *tui.App) error {
		view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
		return nil
	})
	if !errors.Is(err, unavailable) || mgr.IsUnlocked() || report.Len() != 0 {
		t.Fatal("failed Vim setup did not close the session cleanly")
	}
}
