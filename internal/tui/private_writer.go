package tui

import (
	"errors"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/terminal"
)

// editOutcome describes why the writer finished, not a save attempt.
type editOutcome uint8

const (
	editUnchanged editOutcome = iota
	editSaved
	editCancelled
)

// privateEditor never creates plaintext files. Unsaved cancellation and save
// failures use the caller's encrypted recovery mechanism; failed recovery keeps
// the text in the running editor rather than discarding the only copy.
type privateEditor struct {
	date          string
	baseline      editstate.Baseline
	input         privateInput
	save          Saver
	recover       func(string, string) (string, error)
	status        string // Full notice details for F1, never parsed for state.
	noticeKind    writerNoticeKind
	confirm       bool
	done          bool
	outcome       editOutcome
	published     bool // This Update published a save, even if durability is uncertain.
	err           error
	width, height int
	keyHelp       *keyHelp
	recoveries    []scratchpad.RecoveryReference
	onRecovery    func(scratchpad.RecoveryReference)
	load          func(string) (string, error)
	canRelock     bool
	saveCaption   string
	theme         *themeWatcher  // Shared appearance only; the writer starts no watchers.
	signals       chan os.Signal // Standalone only; graceful shutdown may need a retry.
	signalDone    chan struct{}
	conflicted    bool
	review        *draftReview
}

func newPrivateEditor(date, original string, save Saver, sealRecovery func(string, string) (string, error), applied ...string) *privateEditor {
	input := newPrivateInput()
	input.validateDraft = scratchpad.PrivateDraftValidator(applied)
	input.Focus()
	input.SetWidth(80)
	input.SetHeight(18)
	e := &privateEditor{
		date: date, baseline: editstate.Baseline{Text: original}, input: input,
		save: save, recover: sealRecovery,
		theme: newThemeWatcher(ThemePrefAuto), saveCaption: "Saving encrypted",
	}
	e.openDraft(original)
	e.resize(80, 24)
	return e
}

// Rejected initial text is not an empty editable note. Never let a subsequent
// keystroke clear the rejection and replace the saved baseline.
func (e *privateEditor) openDraft(text string) {
	if e.done {
		return
	}
	e.input.OpenValue(text)
	if e.input.err != "" {
		e.err = fmt.Errorf("cannot open private editor: %s", e.input.err)
		e.done = true
	}
}

func (e *privateEditor) Init() tea.Cmd { return e.waitSignal() }

func (e *privateEditor) waitSignal() tea.Cmd {
	if e.signals == nil || e.signalDone == nil {
		return nil
	}
	input, done := e.signals, e.signalDone
	return func() tea.Msg {
		select {
		case <-input:
			return privateEditorInterruptedMsg{}
		case <-done:
			return nil
		}
	}
}

func (e *privateEditor) needsRecovery() bool {
	return e.baseline.Pending(e.input.Value())
}

// A recovery can be published even when its directory sync fails. Never hide
// that path, and preserve the wrapped error for callers using errors.Is.
func privateRecoveryError(path string, err error) error {
	if path != "" {
		return fmt.Errorf("encrypted recovery: %s; recovery failed: %w", path, err)
	}
	return fmt.Errorf("encrypted recovery failed: %w", err)
}

func (e *privateEditor) resize(width, height int) {
	e.width, e.height = max(0, width), max(0, height)
	e.input.SetWidth(max(width-4, 1))
	e.input.SetHeight(max(height-6, 1))
	if e.keyHelp != nil {
		e.keyHelp.resize(width, height)
	}
	if e.review != nil {
		e.review.viewer.resize(width, height)
	}
}

func (e *privateEditor) recovery() (string, error) {
	if e.recover == nil {
		return "", errors.New("encrypted recovery is unavailable; keep this editor open")
	}
	receipt, err := editstate.Recovery(e.recover(e.date, e.input.Value()))
	if receipt.Path != "" {
		ref := scratchpad.RecoveryReference{Date: e.date, Path: receipt.Path, Encrypted: true}
		found := false
		for _, existing := range e.recoveries {
			found = found || existing == ref
		}
		if !found {
			e.recoveries = append(e.recoveries, ref)
		}
		if e.onRecovery != nil {
			e.onRecovery(ref)
		}
	}
	return receipt.Path, err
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

func (e *privateEditor) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if e.done {
		return e, nil
	}
	e.published = false
	if e.rejectTerminalInput(msg) {
		return e, nil
	}
	// Standalone writing has no App router to isolate decoded paste from
	// help and review keys. Normalize it before any key handler sees it.
	text, pasted := terminal.LiteralPaste(msg)
	if pasted {
		msg = terminal.PasteMsg(text)
	}
	if _, interrupted := msg.(privateEditorInterruptedMsg); interrupted {
		// Signals own shutdown even while help/find/review owns ordinary keys.
		// Failed recovery must leave the live editor available for a retry.
		e.keyHelp, e.review = nil, nil
		e.input.findActive, e.confirm = false, false
		if e.needsRecovery() {
			path, err := e.recovery()
			if err != nil {
				e.setNotice(writerRecoveryFailed, fmt.Sprintf("Shutdown recovery failed: %v. Text remains in this editor; keep it open and retry.", privateRecoveryError(path, err)))
				wait := e.waitSignal()
				return e, wait
			}
			e.err = fmt.Errorf("%w; encrypted recovery: %s", ErrPrivateEditorInterrupted, path)
		} else {
			e.err = ErrPrivateEditorInterrupted
		}
		e.done, e.outcome = true, editCancelled
		return e, tea.Quit
	}
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		e.resize(size.Width, size.Height)
	}
	if e.review != nil {
		if key, ok := msg.(tea.KeyMsg); ok {
			switch e.review.choice(key) {
			case 'x':
				e.review = nil
			case 'd':
				e.baseline = e.baseline.Reviewed(e.review.current)
				e.conflicted = false
				e.review = nil
				e.setNotice(writerMessage, "Draft selected as replacement. Ctrl+S replaces the reviewed private Markdown; shared contributions are retained.")
			case 'r':
				path, err := e.recovery()
				if err != nil {
					e.review.failure(privateRecoveryError(path, err).Error())
					return e, nil
				}
				e.baseline = e.baseline.Reviewed(e.review.current)
				e.input.SetValue(e.baseline.Text)
				e.conflicted = false
				e.review = nil
				e.setNotice(writerReloaded, "Reloaded saved text; previous draft retained in encrypted recovery: "+path)
			}
		}
		return e, nil
	}
	if e.keyHelp != nil {
		if key, ok := msg.(tea.KeyMsg); ok && e.keyHelp.update(key) {
			e.keyHelp = nil
		}
		return e, nil
	}
	if e.input.Finding() {
		if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyF1 {
			e.keyHelp = newKeyHelp("Find in current draft", privateFindBindings(), e.input.Status(), e.width, e.height)
			return e, nil
		}
		var cmd tea.Cmd
		e.input, cmd = e.input.Update(msg)
		return e, cmd
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		if helpRequested(key, false) {
			e.confirm = false
			details := e.input.Status() + "\n" + e.status + "\n" + e.saveCaption + "\nNo plaintext temporary editor file is created. Saving follows the store's current privacy policy."
			e.keyHelp = newKeyHelp("Write · "+e.date, privateEditorBindings(e.canRelock), details, e.width, e.height)
			if e.status != "" {
				e.keyHelp.viewport.GotoBottom()
			}
			return e, nil
		}
		switch key.Type {
		case tea.KeyCtrlT:
			if e.theme != nil {
				e.theme.SetPref(nextThemePref(e.theme.Pref()))
			}
			return e, nil
		case tea.KeyF2:
			e.confirm = false
			if e.conflicted {
				e.openConflictReview()
			}
			return e, nil
		case tea.KeyCtrlS:
			e.confirm = false
			if e.conflicted {
				e.setNotice(writerMessage, "Conflict remains. Press F2 to compare saved text and the retained draft before retrying.")
				return e, nil
			}
			if e.input.err != "" {
				e.setNotice(writerMessage, e.input.err)
				return e, nil
			}
			outcome, err := e.baseline.Save(e.input.Value(), e.save.forDate(e.date))
			e.published = outcome.Published()
			if err == nil {
				e.done = true
				if e.published {
					e.outcome = editSaved
				}
				return e, tea.Quit
			}
			e.conflicted = outcome == editstate.Conflict
			path, recoveryErr := e.recovery()
			e.recordSaveFailure(err, path, recoveryErr)
			return e, nil
		case tea.KeyEsc, tea.KeyCtrlC:
			if !e.needsRecovery() {
				e.done, e.outcome = true, editCancelled
				return e, tea.Quit
			}
			if !e.confirm {
				e.confirm = true
				detail := "Unsaved changes. Press Esc/Ctrl+C again to leave with encrypted recovery, or Ctrl+S to save."
				if e.baseline.Unconfirmed {
					detail = "Save durability is unconfirmed. Press Esc/Ctrl+C again to leave with encrypted recovery, or Ctrl+S to retry."
				}
				e.setNotice(writerMessage, detail)
				return e, nil
			}
			path, err := e.recovery()
			if err != nil {
				e.setNotice(writerRecoveryFailed, fmt.Sprintf("%v. Text remains in this editor.", privateRecoveryError(path, err)))
				return e, nil
			}
			e.err = fmt.Errorf("edit cancelled; encrypted recovery: %s", path)
			if e.baseline.Unconfirmed {
				e.err = fmt.Errorf("editor closed with save durability unconfirmed; encrypted recovery: %s", path)
			}
			e.done, e.outcome = true, editCancelled
			return e, tea.Quit
		default:
			e.confirm = false
		}
	}
	if pasted {
		e.confirm = false
	}
	var cmd tea.Cmd
	e.input, cmd = e.input.Update(msg)
	return e, cmd
}

func (e *privateEditor) View() string { return e.writerView() }
