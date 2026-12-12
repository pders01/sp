package tui

import (
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

// Run owns the viewer's signal subscription for exactly one terminal session.
func (a *App) Run(input *os.File) error {
	options := []tea.ProgramOption{tea.WithAltScreen()}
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
		a.waitSignal = func() tea.Msg {
			select {
			case sig := <-signals:
				if sig == os.Interrupt {
					return tea.InterruptMsg{}
				}
				return tea.QuitMsg{}
			case <-done:
				return nil
			}
		}
		options = append(options, tea.WithoutSignalHandler())
	}
	_, err := terminal.Run(a, input, options...)
	return err
}

func (a *App) TerminalDone() bool { return a.quitting }

func (a *App) TerminalSignal(msg tea.Msg) tea.Msg {
	if a.privacy != nil && a.privacy.editor != nil {
		return a.privacy.editor.TerminalSignal(msg)
	}
	return msg
}
