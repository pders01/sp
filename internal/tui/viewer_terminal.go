package tui

import (
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

func (a *App) Run(input *os.File) error {
	_, err := terminal.Run(a, input, tea.WithAltScreen())
	return err
}
func (a *App) TerminalDone() bool                 { return a.quitting }
func (a *App) TerminalSignal(msg tea.Msg) tea.Msg { return msg }
