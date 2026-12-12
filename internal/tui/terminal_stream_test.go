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
	"github.com/pders01/sp/internal/terminal"
)

func runTerminalPipe(t *testing.T, model tea.Model, write func(context.Context, *os.File)) tea.Model {
	t.Helper()
	if err := terminal.Supported(); err != nil {
		t.Skip(err)
	}
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); defer output.Close(); write(ctx, output) }()
	result, err := terminal.Run(model, input, tea.WithContext(ctx), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	cancel()
	output.Close()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestTerminalStreamEscapeClosesHelpBeforeImmediateRelock(t *testing.T) {
	const date = "2026-01-01"
	a := testViewer([]string{date}, ModeNotebook)
	defer a.Close()
	locked := false
	a.SetPrivacy(PrivacyHooks{
		IsUnlocked: func() bool { return !locked },
		Load: func(string) (PrivatePage, error) {
			return PrivatePage{Private: "synthetic", HasPrivate: true, Locked: locked}, nil
		},
		Lock:    func() { locked = true },
		Recover: func(_, _ string) (string, error) { return "synthetic.age", nil },
	})
	a.startPrivateEdit(date)
	a.privacy.editor.keyHelp = newKeyHelp("Write", nil, "", 80, 24)
	runTerminalPipe(t, a, func(_ context.Context, out *os.File) {
		out.WriteString("\x1b\x0cq")
	})
	if !locked || a.privacy.editor != nil {
		t.Fatal("Escape followed immediately by Ctrl+L did not close help and relock")
	}
}

func TestTerminalStreamProductionEditorAndUnlock(t *testing.T) {
	var saved string
	e := newPrivateEditor("2026-01-01", "", func(_, _, text string) error { saved = text; return nil }, nil)
	payload := "a\r\n\t\ufffd日\x13"
	result := runTerminalPipe(t, e, func(_ context.Context, out *os.File) { out.WriteString(bracket(payload) + "\x13") })
	if result != e || !e.done || saved != payload {
		t.Fatalf("production editor: saved=%q done=%v", saved, e.done)
	}
	// Standalone unlock must cancel on ONE physical Escape, not a test hook.
	s := newUnlockScreen(UnlockOptions{IsUnlocked: func() bool { return false }, Unlock: func([]byte) error { t.Error("Escape authenticated"); return nil }, Lock: func() {}})
	defer s.app.Close()
	result = runTerminalPipe(t, s, func(_ context.Context, out *os.File) { out.WriteString("\x1b") })
	if result != s || !s.done || s.accepted || !errors.Is(s.err, ErrUnlockCancelled) {
		t.Fatal("single Escape did not cancel production unlock")
	}
}

type interruptedWriter struct{ *privateEditor }

func (w interruptedWriter) Init() tea.Cmd { return tea.Quit }

func TestTerminalStreamFilterUnwrapsAndInterruptsWriter(t *testing.T) {
	e := newPrivateEditor("2026-01-01", "base", nil, nil)
	e.keyHelp = newKeyHelp("Synthetic", nil, "", 80, 24)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := terminal.Replay(ctx, interruptedWriter{e}, strings.NewReader(""))
	if err != nil || !e.done || !errors.Is(e.err, ErrPrivateEditorInterrupted) || e.keyHelp != nil {
		t.Fatalf("shutdown lost: done=%v err=%v run=%v", e.done, e.err, err)
	}
}

func TestTerminalBatchedInvalidRunesDoNotAuthenticate(t *testing.T) {
	a := testViewer(nil, ModeNotebook)
	defer a.Close()
	calls := 0
	a.SetPrivacy(PrivacyHooks{Unlock: func([]byte) error { calls++; return nil }})
	a.startUnlock()
	a.Update(privatePasteMsg("prefix"))
	a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x', -1}})
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if calls != 0 {
		t.Fatal("invalid decoded runes normalized into an authenticating secret")
	}
}

func TestTerminalBatchedRunesAreLiteralOwnership(t *testing.T) {
	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("d\r\x13\ufffd")},
		{Type: tea.KeyRunes, Runes: []rune("d"), Paste: true},
	} {
		e := newPrivateEditor("2026-01-01", "base", func(_, _, _ string) error { t.Error("batch saved"); return nil }, nil)
		e.conflicted = true
		e.review = newDraftReview(e.date, "saved", "draft", 80, 24)
		e.Update(key)
		if e.review == nil || !e.conflicted || e.input.Value() != "base" {
			t.Fatal("batch authorized conflict replacement")
		}
		e.review = nil
		e.input.SetValue("")
		e.Update(key)
		if e.input.Value() != string(key.Runes) {
			t.Fatalf("batch normalized: %q", e.input.Value())
		}
		a := testViewer(nil, ModeNotebook)
		a.SetPrivacy(PrivacyHooks{Unlock: func([]byte) error { t.Error("batch authenticated"); return nil }})
		a.startUnlock()
		a.privacy.keyHelp = newKeyHelp("Synthetic", nil, "", 80, 24)
		a.Update(key)
		if a.privacy.keyHelp == nil || a.privacy.prompt.Value() != "" {
			t.Fatal("batch escaped help ownership")
		}
		a.Close()
	}
}
