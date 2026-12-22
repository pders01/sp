package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pders01/sp/internal/privateedit"
	"github.com/pders01/sp/internal/terminal"
)

func TestViewerVimCalendarReplay(t *testing.T) {
	a := newTestApp(ModeCalendar)
	defer a.Close()
	const date = "2025-03-15"
	a.cal.SetCursor(date)
	unlocked, saved := true, false
	a.SetPrivacy(PrivacyHooks{
		UseVim: true, IsUnlocked: func() bool { return unlocked }, Lock: func() { unlocked = false },
		Inspect: func(string) (PublicPage, error) { return PublicPage{HasPrivate: saved}, nil },
		Load:    func(string) (PrivatePage, error) { return PrivatePage{Locked: !unlocked, HasPrivate: saved}, nil },
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	segments := 0
	err := a.RunSession(func(view *App) error {
		segments++
		keys := "e"
		if segments == 2 {
			if view.Mode() != ModeCalendar || view.cal.CursorDate() != date || !view.days.Day(date).HasPrivate || !unlocked {
				t.Fatal("cancellation did not preserve the published checkpoint and selection")
			}
			keys = "q"
		} else if segments > 2 {
			t.Fatal("repeated handoff")
		}
		_, err := terminal.Replay(ctx, view, strings.NewReader(keys))
		return err
	}, func(selected string, screen *terminal.Screen) (privateedit.Result, error) {
		if screen == nil || screen != a.screen || selected != date || !unlocked || a.cal.theme.events != nil {
			t.Fatal("editor started before the first viewer relinquished its subscription")
		}
		// An earlier :w survives cancellation of subsequent changes.
		saved = true
		return privateedit.Result{Published: true, Closed: true, Disposition: privateedit.Cancelled}, nil
	})
	if err != nil || segments != 2 || !a.IsQuitting() || a.cal.theme.events == nil {
		t.Fatalf("viewer did not resume and quit normally: %v", err)
	}
}

func TestViewerVimShutdownDoesNotRestartReader(t *testing.T) {
	a := newTestApp(ModeNotebook)
	defer a.Close()
	unlocked := true
	a.SetPrivacy(PrivacyHooks{UseVim: true, IsUnlocked: func() bool { return unlocked }, Load: func(string) (PrivatePage, error) { return PrivatePage{}, nil }})
	err := a.RunSession(func(view *App) error {
		if !unlocked {
			t.Fatal("new reader after editor shutdown")
		}
		view.Update(privacyKey("e"))
		return nil
	}, func(string, *terminal.Screen) (privateedit.Result, error) {
		unlocked = false
		return privateedit.Result{Closed: true, Recoveries: []privateedit.RecoveryArtifact{{Path: "synthetic-recovery", Durable: true}}}, nil
	})
	if err != nil || unlocked || len(a.recoveries) != 1 || !a.recoveries[0].Encrypted {
		t.Fatal("editor shutdown lost recovery information")
	}
}

func TestViewerVimTemplateAndStaleInput(t *testing.T) {
	const text = "synthetic private template"
	stored := ""
	a := templateWorkflowApp(t, ModeNotebook, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
		stored = text
		return TemplateApplyResult{Content: stored, Applied: []string{"one"}}, nil
	})
	date := a.templateChooser.date
	a.SetPrivacy(PrivacyHooks{
		UseVim: true, IsUnlocked: func() bool { return true },
		Inspect: func(string) (PublicPage, error) { return PublicPage{HasPrivate: stored != ""}, nil },
		Load: func(string) (PrivatePage, error) {
			return PrivatePage{Private: stored, HasPrivate: stored != "", Applied: []string{"one"}}, nil
		},
	})
	calls := 0
	err := a.RunSession(func(view *App) error {
		if calls != 0 {
			return nil
		}
		view.Update(privacyKey(" "))
		cmd := templateWorkflowStart(t, view)
		view.Update(cmd())
		if !view.TerminalDone() || view.privacy.editor != nil || view.nb.document.text != "" {
			t.Fatal("template did not hand off to Vim")
		}
		view.Update(privacyKey("q"))
		view.Update(privacyKey("e"))
		return nil
	}, func(selected string, _ *terminal.Screen) (privateedit.Result, error) {
		calls++
		if selected != date || stored != text || calls != 1 {
			t.Fatal("editor received wrong date, ordering or duplicate request")
		}
		return privateedit.Result{Closed: true, Disposition: privateedit.Cancelled}, nil
	})
	if err != nil || calls != 1 || a.nb.document.text != text || !a.templateApplied(date, "one") || a.days.Preview(date) != "" {
		t.Fatal("cancellation lost or exposed the previously saved template")
	}
}

func TestViewerVimNeverStartsAfterInterruptedHandoff(t *testing.T) {
	for _, fail := range []bool{false, true} {
		a := newTestApp(ModeNotebook)
		a.SetPrivacy(PrivacyHooks{UseVim: true, IsUnlocked: func() bool { return true }, Load: func(string) (PrivatePage, error) { return PrivatePage{}, nil }})
		stopped := errors.New("synthetic viewer failure")
		var display strings.Builder
		err := a.RunSession(func(view *App) error {
			out := view.screen.Output(&display, ^uintptr(0), nil)
			if _, err := io.WriteString(out, ansi.SetAltScreenSaveCursorMode); err != nil {
				t.Fatal(err)
			}
			view.Update(privacyKey("i"))
			if fail {
				return stopped
			}
			view.Update(viewerTerminateMsg{})
			return nil
		}, func(string, *terminal.Screen) (privateedit.Result, error) {
			t.Fatal("terminal failure or termination started Vim")
			return privateedit.Result{}, nil
		})
		a.Close()
		if a.screen != nil || !strings.HasSuffix(display.String(), ansi.ResetAltScreenSaveCursorMode+ansi.ShowCursor) {
			t.Fatal("interrupted handoff did not restore the shell and cursor")
		}
		if errors.Is(err, stopped) != fail {
			t.Fatal("wrong termination outcome")
		}
	}
}
