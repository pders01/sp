package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

type inputOwner uint8

const (
	baseOwner inputOwner = iota
	sharedOwner
	templatesOwner
	writerOwner
	unlockOwner
	dateOwner
	closedOwner
)

// Derive focus from the live models, never a second mutable modal stack.
// Exclusive layers own even session shortcuts (help, review, find, busy work).
type interaction struct {
	owner     inputOwner
	exclusive bool
}

func (a *App) focus() interaction {
	p := a.privacy
	switch {
	case p != nil && p.closed:
		return interaction{closedOwner, true}
	case a.dateJump != nil:
		return interaction{dateOwner, true}
	case p != nil && p.editor != nil:
		e := p.editor
		return interaction{writerOwner, e.keyHelp != nil || e.review != nil || e.input.Finding()}
	case p != nil && (p.prompt != nil || p.job != nil):
		return interaction{unlockOwner, p.keyHelp != nil || p.job != nil}
	case a.templateChooser != nil:
		return interaction{templatesOwner, a.templateChooser.keyHelp != nil}
	case a.mode == ModeNotebook && a.nb.sharedActive():
		return interaction{sharedOwner, a.nb.shared.help != nil}
	case a.mode == ModeNotebook:
		return interaction{baseOwner, a.nb.keyHelp != nil || a.nb.review != nil}
	default:
		return interaction{baseOwner, a.cal.keyHelp != nil || a.cal.review != nil}
	}
}

// Update handles lifecycle events independently of focus. Normalize literal
// input before any shortcut dispatch, then deliver to just the visible owner.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(viewerTerminateMsg); ok {
		a.quitting = true
		return a, tea.Quit
	}
	if a.TerminalDone() {
		// Don't replay keys across terminal programs. A queued lock request
		// cancels the handoff and lets the pending quit close the session.
		if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyCtrlL && !key.Alt {
			a.quitting = true
		}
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
		// Editor return is not a keystroke. Settle the buffer even when
		// an overlay has taken focus, but never read it in private mode.
		if a.privacy != nil {
			return a, nil
		}
		return a.updateBase(event)
	case privateUnlockedMsg, privateUnlockTickMsg:
		cmd := a.updatePrivacySession(event)
		return a, cmd
	}
	focus := a.focus()
	if focus.owner == closedOwner {
		return a, nil
	}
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
		if key.Type == tea.KeyCtrlL && !key.Alt && a.privacy != nil {
			cmd := a.lockPrivacy()
			return a, cmd
		}
		if key.Type == tea.KeyCtrlT && (focus.owner == baseOwner || focus.owner == sharedOwner || focus.owner == writerOwner) {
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
	case writerOwner:
		cmd := a.updateWriter(msg)
		return a, cmd
	case unlockOwner:
		cmd := a.updateUnlock(msg)
		return a, cmd
	case templatesOwner:
		return a.updateTemplateChooser(msg)
	case sharedOwner, baseOwner:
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
	p := a.privacy
	if key.Type == tea.KeyEnter && p != nil && a.mode == ModeNotebook {
		return true, a.startPrivateEdit(a.nb.editDate())
	}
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
	case 'u':
		if p != nil {
			return true, a.startUnlock()
		}
	case 'e', 'i':
		if p != nil && a.mode == ModeNotebook {
			return true, a.startPrivateEdit(a.nb.editDate())
		}
		if p != nil && a.cal.view == ViewMonth {
			return true, a.startPrivateEdit(a.cal.CursorDate())
		}
	case 'a':
		date := a.selectedDate()
		if date == "" {
			return true, nil
		}
		if p == nil {
			return a.openTemplateChooser(date), nil
		}
		if p.hooks.IsUnlocked == nil || !p.hooks.IsUnlocked() {
			return true, a.unlockFor(unlockIntent{action: unlockForTemplates, date: date})
		}
		a.openPrivateTemplates(date)
		return true, nil
	}
	return false, nil
}
