package tui

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

// Distinguish a termination request from the ordinary Tea quit used to yield
// the terminal to a pending editor.
type viewerTerminateMsg struct{}

// Run owns the viewer's signal subscription for exactly one terminal session.
func (a *App) Run(input *os.File) error {
	options := []tea.ProgramOption{tea.WithAltScreen()}
	ctx := context.Background()
	if a.screen != nil {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		options = append(options, tea.WithContext(ctx), tea.WithOutput(a.screen.Output(os.Stdout, os.Stdout.Fd(), cancel)))
	}
	if a.privacy != nil {
		// Tea's own handler stops on the first signal. A failed draft
		// recovery keeps this viewer alive and must allow another attempt.
		signals := make(chan os.Signal, 2)
		done := make(chan struct{})
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer func() {
			signal.Stop(signals)
			close(done)
			a.waitSignal = nil
		}()
		handoff := a.privacy.hooks.UseVim
		a.waitSignal = func() tea.Msg {
			select {
			case sig := <-signals:
				if sig == os.Interrupt {
					return tea.InterruptMsg{}
				}
				if handoff {
					return viewerTerminateMsg{}
				}
				return tea.QuitMsg{}
			case <-done:
				return nil
			}
		}
		options = append(options, tea.WithoutSignalHandler())
	}
	_, err := terminal.Run(a, input, options...)
	// Include errors from the final flush, even if Tea already quit normally.
	return errors.Join(err, context.Cause(ctx))
}

func (a *App) TerminalDone() bool {
	return a.quitting || (a.privacy != nil && a.privacy.vimDate != "")
}

func (a *App) TerminalSignal(msg tea.Msg) tea.Msg {
	if a.privacy != nil && a.privacy.editor != nil {
		return a.privacy.editor.TerminalSignal(msg)
	}
	return msg
}
