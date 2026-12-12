package tui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
)

// EditPrivate opens a standalone in-memory editor for the bare sp flow.
func EditPrivate(date, original string, save Saver, sealRecovery func(date, content string) (string, error), load ...func(string) (string, error)) error {
	model := newPrivateEditor(date, original, save, sealRecovery)
	if len(load) > 0 {
		model.load = load[0]
	}
	return runPrivateEditor(model)
}

// EditPrivateWithTheme uses the same configured appearance as the viewers. The
// caller still supplies the encryption-pinned saver; this is presentation only.
func EditPrivateWithTheme(date, original string, applied []string, save Saver, sealRecovery func(string, string) (string, error), load func(string) (string, error), preference string) error {
	model := newPrivateEditor(date, original, save, sealRecovery, applied...)
	model.load = load
	model.theme.SetPref(preference)
	return runPrivateEditor(model)
}

// EditRecoveredPrivate keeps the current note as the conflict baseline while
// presenting recovered text for deliberate review and replacement.
func EditRecoveredPrivate(date, current, recovered string, save Saver, sealRecovery func(string, string) (string, error), load ...func(string) (string, error)) error {
	var loader func(string) (string, error)
	if len(load) > 0 {
		loader = load[0]
	}
	return EditRecoveredPrivateWithPolicy(date, current, recovered, nil, save, sealRecovery, loader, "Saving follows the store's current policy")
}

// ErrPrivateEditorInterrupted distinguishes an unexpected program/signal exit
// from a completed save or deliberately confirmed cancellation.
var ErrPrivateEditorInterrupted = errors.New("private editor interrupted before completion")

type privateEditorInterruptedMsg struct{}

func privateEditorSignalFilter(model tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.QuitMsg, tea.InterruptMsg:
		editor, _ := model.(*privateEditor)
		if app, ok := model.(*App); ok && app.privacy != nil {
			editor = app.privacy.editor
		}
		if editor != nil && !editor.done {
			return privateEditorInterruptedMsg{}
		}
	}
	return msg
}

func runPrivateEditor(model *privateEditor) error {
	if model.done {
		return model.err
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("private editor requires interactive terminal input and output")
	}
	// Tea's default signal handler stops after the first signal. A failed
	// recovery deliberately keeps this editor running, so retain ownership
	// until the editor actually exits instead of exposing the draft to the
	// default action of a second SIGINT/SIGTERM.
	model.signals = make(chan os.Signal, 2)
	model.signalDone = make(chan struct{})
	signal.Notify(model.signals, os.Interrupt, syscall.SIGTERM)
	defer func() {
		signal.Stop(model.signals)
		close(model.signalDone)
	}()
	_, err := RunTerminalProgram(model, os.Stdin, tea.WithAltScreen(), tea.WithoutSignalHandler())
	err = model.finishRun(err)
	WriteRecoveryReport(os.Stderr, model.recoveries)
	return err
}

func (e *privateEditor) finishRun(runErr error) error {
	if e.done {
		// Terminal cleanup can fail after a completed save or sealed exit.
		// Report both facts without treating the released draft as live.
		if runErr != nil {
			return errors.Join(e.err, runErr)
		}
		return e.err
	}
	if runErr == nil {
		// Only the editor can authorize completion.
		runErr = ErrPrivateEditorInterrupted
	}
	return e.recoverStopped(runErr)
}

func (e *privateEditor) recoverStopped(err error) error {
	if e.needsRecovery() {
		path, recoveryErr := e.recovery()
		if recoveryErr != nil {
			return fmt.Errorf("editor stopped: %w; %w", err, privateRecoveryError(path, recoveryErr))
		}
		return fmt.Errorf("editor stopped: %w; encrypted recovery: %s", err, path)
	}
	return err
}
