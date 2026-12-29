package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

type inputOwner uint8

const (
	baseOwner inputOwner = iota
	templatesOwner
	dateOwner
)

// Derive focus from the live models, never a second mutable modal stack.
// Exclusive layers own even session shortcuts (help, review, busy work).
type interaction struct {
	owner     inputOwner
	exclusive bool
}

func (a *App) focus() interaction {
	switch {
	case a.dateJump != nil:
		return interaction{dateOwner, true}
	case a.templateChooser != nil:
		return interaction{templatesOwner, a.templateChooser.keyHelp != nil}
	case a.mode == ModeNotebook:
		return interaction{baseOwner, a.nb.keyHelp != nil || a.nb.review != nil}
	default:
		return interaction{baseOwner, a.cal.keyHelp != nil || a.cal.review != nil}
	}
}

// Update handles lifecycle events independently of focus. Normalize literal
// input before any shortcut dispatch, then deliver to just the visible owner.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.TerminalDone() {
		return a, nil
	}
	switch event := msg.(type) {
	case themeChangedMsg:
		return a.appearanceChanged()
	case tea.WindowSizeMsg:
		a.resize(event)
		return a, nil
	case statusExpireMsg:
		// Each banner checks its own deadline. A modal or a view change
		// must not strand the other view's timer.
		a.cal.theme.HandleStatusExpire()
		a.nb.theme.HandleStatusExpire()
		return a, nil
	case editDoneMsg:
		model, cmd := a.updateBase(event)
		// Another writer may have appended while the editor was open,
		// even if the human made no changes or their save conflicted.
		a.refreshPage(event.date)
		return model, cmd
	}
	focus := a.focus()
	if applied, ok := msg.(templateAppliedMsg); ok {
		if focus.owner == templatesOwner {
			return a.finishTemplateApply(applied)
		}
		return a, nil
	}
	if text, paste := terminal.LiteralPaste(msg); paste {
		msg = terminal.PasteMsg(text)
	} else if reason, rejected := terminal.Rejection(msg); rejected {
		msg = terminal.RejectedMsg{Reason: reason}
	}
	if key, ok := msg.(tea.KeyMsg); ok && !focus.exclusive {
		if key.Type == tea.KeyCtrlT && focus.owner == baseOwner {
			a.cycleAppearance()
			return a, nil
		}
		if focus.owner == baseOwner {
			if handled, cmd := a.viewerShortcut(key); handled {
				return a, cmd
			}
		}
	}
	switch focus.owner {
	case dateOwner:
		return a.updateDateJump(msg)
	case templatesOwner:
		return a.updateTemplateChooser(msg)
	case baseOwner:
		return a.updateBase(msg)
	default:
		return a, nil
	}
}

func (a *App) updateBase(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.mode == ModeNotebook {
		return a.updateNotebook(msg)
	}
	return a.updateCalendar(msg)
}

func (a *App) selectedDate() string {
	if a.mode == ModeCalendar {
		return a.cal.CursorDate()
	}
	return a.nb.GetCurrentPage()
}

func (a *App) viewerShortcut(key tea.KeyMsg) (bool, tea.Cmd) {
	if key.Type != tea.KeyRunes || key.Alt || len(key.Runes) != 1 {
		return false, nil
	}
	switch key.Runes[0] {
	case 't', 'T':
		if a.mode == ModeNotebook {
			// A notebook may stay open past midnight. Never move a draft automatically.
			a.nb.today = time.Now().Format(time.DateOnly)
			a.nb.theme.SetStatus("Today. Enter/e: edit or create.", 0)
			a.drillToNotebook(a.nb.today)
			return true, nil
		}
	case 'd':
		current := a.selectedDate()
		if current == "" {
			current = a.nb.today
		}
		a.dateJump = newDateJumpPrompt(current, a.cal.width, a.cal.height)
		return true, nil
	case 'a':
		date := a.selectedDate()
		if date == "" {
			return true, nil
		}
		return a.openTemplateChooser(date), nil
	}
	return false, nil
}
