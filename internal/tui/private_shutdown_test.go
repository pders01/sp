package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/scratchpad"
	"golang.org/x/term"
)

func TestPrivateEditorRejectsRedirectedDescriptors(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
		t.Skip("test process owns interactive descriptors")
	}
	e := newPrivateEditor("2026-02-14", "synthetic", nil, nil)
	err := runPrivateEditor(e)
	if err == nil || !strings.Contains(err.Error(), "interactive terminal input and output") || e.signals != nil {
		t.Fatalf("redirected editor entered terminal/signal lifecycle: %v", err)
	}
}

func TestPrivateEditorSignalQuitRecoversBeforeExit(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "changed"}[changed], func(t *testing.T) {
			calls := 0
			e := newPrivateEditor("2026-02-14", "saved", nil, func(date, text string) (string, error) {
				calls++
				if date != "2026-02-14" || text != "unsaved draft" {
					t.Errorf("recovery changed the draft")
				}
				return "synthetic-recovery.age", nil
			})
			if changed {
				e.input.SetValue("unsaved draft")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			p := tea.NewProgram(e, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler(), tea.WithFilter(privateEditorSignalFilter))
			go p.Send(tea.QuitMsg{}) // Exactly the graceful SIGINT/SIGTERM message.
			_, err := p.Run()
			if err != nil {
				t.Fatal(err)
			}
			if !e.done || !errors.Is(e.finishRun(nil), ErrPrivateEditorInterrupted) {
				t.Fatal("signal reported successful completion")
			}
			wantCalls := 0
			if changed {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("recovery calls=%d want=%d", calls, wantCalls)
			}
			if changed && (len(e.recoveries) != 1 || !strings.Contains(e.err.Error(), "synthetic-recovery.age")) {
				t.Fatal("recovery artifact/path missing")
			}
		})
	}
}

func TestPrivateEditorFailedSignalRecoveryRetainsUsableDraft(t *testing.T) {
	for _, layer := range []string{"draft", "help", "find", "review"} {
		t.Run(layer, func(t *testing.T) {
			fail := true
			calls := 0
			e := newPrivateEditor("2026-02-14", "saved", nil, func(_, text string) (string, error) {
				calls++
				if text != "exact\r\ndraft\t\ufffd\n" {
					t.Error("changed recovery bytes")
				}
				if fail {
					return "partial.age", scratchpad.ErrDurabilityUnconfirmed
				}
				return "retained.age", nil
			})
			e.input.SetValue("exact\r\ndraft\t\ufffd\n")
			switch layer {
			case "help":
				e.keyHelp = newKeyHelp("Write", nil, "", 80, 24)
			case "find":
				e.input.findActive = true
			case "review":
				e.review = newDraftReview(e.date, "new saved", e.input.Value(), 80, 24)
			}
			_, cmd := e.Update(privateEditorInterruptedMsg{})
			if e.done || cmd != nil || e.input.Value() != "exact\r\ndraft\t\ufffd\n" || e.baseline.Text != "saved" || !strings.Contains(e.status, "keep it open") {
				t.Fatal("failed signal recovery discarded/closed/changed the draft")
			}
			if e.keyHelp != nil || e.review != nil || e.input.Finding() {
				t.Fatal("shutdown failure remained hidden behind a layer")
			}
			fail = false
			_, cmd = e.Update(privateEditorInterruptedMsg{})
			if !e.done || cmd == nil || calls != 2 || !errors.Is(e.err, ErrPrivateEditorInterrupted) {
				t.Fatal("signal recovery could not be retried")
			}
		})
	}
}

func TestPrivateEditorRearmsSignalWaitAfterFailedRecovery(t *testing.T) {
	calls := 0
	e := newPrivateEditor("2026-02-14", "saved", nil, func(_, _ string) (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("synthetic recovery failure")
		}
		return "retained.age", nil
	})
	e.input.SetValue("exact unsaved draft")
	e.signals, e.signalDone = make(chan os.Signal, 1), make(chan struct{})
	defer close(e.signalDone)
	wait := e.Init()
	for attempt := 0; attempt < 3; attempt++ {
		if wait == nil {
			t.Fatal("signal listener was not armed")
		}
		e.signals <- os.Interrupt
		_, wait = e.Update(wait())
		if attempt < 2 && (e.done || wait == nil || e.input.Value() != "exact unsaved draft") {
			t.Fatal("repeated graceful interruption discarded or stopped owning the draft")
		}
	}
	if !e.done || !errors.Is(e.err, ErrPrivateEditorInterrupted) || calls != 3 {
		t.Fatal("third graceful interruption did not seal and finish")
	}
}

func TestPrivateEditorUnfinishedNilExitIsNotSuccessful(t *testing.T) {
	calls := 0
	e := newPrivateEditor("2026-02-14", "saved", nil, func(_, _ string) (string, error) { calls++; return "retained.age", nil })
	e.input.SetValue("new draft")
	if err := e.finishRun(nil); !errors.Is(err, ErrPrivateEditorInterrupted) || !strings.Contains(err.Error(), "retained.age") || calls != 1 {
		t.Fatalf("unfinished exit: calls=%d err=%v", calls, err)
	}
}

func TestPrivateViewerInterruptRetriesBeforeQuitting(t *testing.T) {
	for _, mode := range []AppMode{ModeCalendar, ModeNotebook} {
		app := newTestApp(mode)
		app.cal.SetCursor("2024-01-15")
		calls := 0
		app.SetPrivacy(PrivacyHooks{
			Load: func(string) (PrivatePage, error) { return PrivatePage{Private: "saved"}, nil },
			Recover: func(_, text string) (string, error) {
				calls++
				if text != "draft saved" {
					t.Error("interrupted viewer changed the draft")
				}
				if calls == 1 {
					return "", errors.New("synthetic recovery failure")
				}
				return "retained.age", nil
			},
		})
		app.Update(privacyKey("e"))
		app.Update(privatePasteMsg("draft "))
		app.Update(tea.KeyMsg{Type: tea.KeyF1})
		// Simulate Tea's SIGTERM then SIGINT messages, without sending OS
		// signals. The second waiter can only run if the first failure rearmed it.
		signals := make(chan tea.Msg, 2)
		signals <- tea.QuitMsg{}
		signals <- tea.InterruptMsg{}
		close(signals)
		app.waitSignal = func() tea.Msg { return <-signals }
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		input := newTerminalInput(nil)
		program := tea.NewProgram(&terminalModel{model: app, input: input}, tea.WithContext(ctx),
			tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(),
			tea.WithoutSignalHandler(), tea.WithFilter(input.filter))
		_, err := program.Run()
		cancel()
		if !errors.Is(err, tea.ErrInterrupted) || calls != 2 || !app.IsQuitting() || app.privacy.editor != nil {
			t.Fatalf("mode %d: recovery calls before Close=%d, exit=%v", mode, calls, err)
		}
		app.Close()
		if calls != 2 || len(app.recoveries) != 1 || app.recoveries[0].Path != "retained.age" {
			t.Fatal("shutdown lost or duplicated the recovery")
		}
	}
}

func TestPrivateEditorMissingRecoveryReceiptRetainsDraft(t *testing.T) {
	e := newPrivateEditor("2026-02-14", "saved", nil, func(_, _ string) (string, error) { return "", nil })
	e.input.SetValue("changed")
	e.Update(tea.KeyMsg{Type: tea.KeyEsc})
	e.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if e.done || !e.needsRecovery() || e.noticeKind != writerRecoveryFailed || len(e.recoveries) != 0 {
		t.Fatal("empty receipt permitted release or claimed a recovery artifact")
	}
	e.Update(privacyKey("!"))
	if e.input.Value() != "changed!" {
		t.Fatal("missing receipt made the live draft unusable")
	}
}

func TestPrivateViewerSealsOnceAcrossReleasePaths(t *testing.T) {
	for _, reason := range []string{"reconfigure", "abnormal shutdown"} {
		t.Run(reason, func(t *testing.T) {
			app := newTestApp(ModeNotebook)
			defer app.Close()
			calls := 0
			app.SetPrivacy(PrivacyHooks{
				Load: func(string) (PrivatePage, error) { return PrivatePage{Private: "saved"}, nil },
				Recover: func(_, text string) (string, error) {
					calls++
					if text != "unsaved" {
						t.Fatal("wrong recovery contents")
					}
					return "retained.age", nil
				},
			})
			app.Update(privacyKey("e"))
			app.privacy.editor.input.SetValue("unsaved")
			if reason == "reconfigure" {
				app.SetPrivacy(PrivacyHooks{})
			} else if err := app.RecoverPrivateEdit(); err == nil || !strings.Contains(err.Error(), "retained.age") {
				t.Fatal("abnormal shutdown did not report the durable path")
			}
			app.Close()
			if calls != 1 || len(app.recoveries) != 1 || app.privacy.editor != nil {
				t.Fatalf("release sealed %d copies, tracked %d paths", calls, len(app.recoveries))
			}
		})
	}
}

func TestPrivateEditorTerminalErrorAfterReleaseDoesNotSealAgain(t *testing.T) {
	calls := 0
	e := newPrivateEditor("2026-02-14", "saved", nil, func(_, _ string) (string, error) {
		calls++
		return "retained.age", nil
	})
	e.input.SetValue("changed")
	e.Update(privateEditorInterruptedMsg{})
	cause := errors.New("synthetic terminal cleanup failure")
	err := e.finishRun(cause)
	if calls != 1 || !errors.Is(err, cause) || !errors.Is(err, ErrPrivateEditorInterrupted) || !strings.Contains(err.Error(), "retained.age") {
		t.Fatalf("release sealed %d copies or lost the interruption/cleanup error: %v", calls, err)
	}
}

func TestPrivateEditorCompletedSaveDoesNotRecoverAgain(t *testing.T) {
	calls := 0
	e := newPrivateEditor("2026-02-14", "saved", func(_, _, _ string) error { return nil }, func(_, _ string) (string, error) { calls++; return "unexpected.age", nil })
	e.input.SetValue("saved draft")
	_, cmd := e.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if cmd == nil || !e.done || e.finishRun(nil) != nil || calls != 0 {
		t.Fatal("normal save became an interruption/recovery")
	}
	if _, ok := privateEditorSignalFilter(e, tea.QuitMsg{}).(tea.QuitMsg); !ok {
		t.Fatal("completed editor exit was intercepted")
	}
}
