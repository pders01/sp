package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

// routeTerminalInput must be the FIRST input routing in App.Update. Literal
// paste is owned by the visible text context, never a shortcut/modal key router.
// Read-only/help/confirmation/template contexts consume it without action.
func (a *App) routeTerminalInput(msg tea.Msg) (bool, tea.Cmd) {
	text, paste := terminal.LiteralPaste(msg)
	rejected, bad := terminal.Rejection(msg)
	if !paste && !bad {
		return false, nil
	}
	if a.templateChooser != nil {
		return true, nil
	}
	if a.dateJump != nil {
		if a.dateJump.keyHelp != nil {
			return true, nil
		}
		if bad {
			a.dateJump.err, a.dateJump.rejected = rejected, true
			return true, nil
		}
		_, cmd := a.updateDateJump(terminal.PasteMsg(text))
		return true, cmd
	}
	p := a.privacy
	if p == nil || p.closed {
		return true, nil
	}
	if p.editor != nil {
		e := p.editor
		if bad {
			e.rejectTerminalInput(msg)
			return true, nil
		}
		_, cmd := e.Update(terminal.PasteMsg(text))
		return true, cmd
	}
	if p.prompt != nil && p.job == nil && p.keyHelp == nil {
		if bad {
			p.promptInvalid = true
			p.promptErr = "Input rejected: " + rejected
		} else {
			p.insertPassphrase(text)
		}
	}
	return true, nil
}

// rejectTerminalInput must precede the writer's key dispatch. Like paste,
// rejections in a read-only help/review context do not mutate the hidden draft.
func (e *privateEditor) rejectTerminalInput(msg tea.Msg) bool {
	rejected, ok := terminal.Rejection(msg)
	if !ok {
		return false
	}
	if e.keyHelp == nil && e.review == nil {
		e.input.err = rejected
		e.setNotice(writerMessage, rejected)
		e.confirm = false
	}
	return true
}
