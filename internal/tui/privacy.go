package tui

import (
	"errors"
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/terminal"
)

// PrivatePage separates display-only shared content from editable private text.
// Locked pages must never contain private plaintext.
type PrivatePage struct {
	Private    string
	Shared     string
	Locked     bool
	HasPrivate bool
	LoadError  string   // A failed load is neither an empty note nor a locked note.
	Applied    []string // Private template metadata, populated only after unlock.
}

// PrivacyHooks keeps key handling and persistence outside the UI. Inspect can
// populate public projections; Load reads only the active private page.
type PrivacyHooks struct {
	Inspect    func(string) (PublicPage, error)
	IsUnlocked func() bool
	Unlock     func([]byte) error
	Lock       func()
	// AsyncUnlock runs the expensive KDF off the UI thread. Hooks that rely
	// on synchronous updates can leave this false.
	AsyncUnlock bool
	Load        func(string) (PrivatePage, error)
	Save        Saver
	Recover     func(date, content string) (string, error)
}

type privacyState struct {
	hooks            PrivacyHooks
	prompt           *privatePassphraseInput
	promptErr        string // Input validation or configuration error.
	unlockFailure    string // Authentication diagnostic, shown only in F1.
	unlockTitle      string // Optional standalone context; never contains a secret.
	standaloneUnlock bool
	promptInvalid    bool // Sticky until submission/cancellation; never sanitize a secret.
	editAfter        string
	templateAfter    string
	job              *privateUnlockJob
	closed           bool
	editor           *privateEditor
	keyHelp          *keyHelp
}

// SetPrivacy switches editing to the in-memory editor. No external editor or
// plaintext temporary Markdown is involved in this mode.
func (a *App) SetPrivacy(hooks PrivacyHooks) {
	// A failed reconfiguration must leave the running editor usable, not turn
	// it into a closed session with the only unsealed copy trapped in memory.
	if a.privacy != nil && !a.privacy.closed {
		if _, err := a.releasePrivateDraft(); err != nil {
			a.setPrivacyStatus(err.Error())
			return
		}
	}
	if err := a.closePrivacy(); err != nil {
		a.setPrivacyStatus(err.Error())
		return
	}
	preloaded := a.privacy == nil && a.days.Protected()
	a.days.Protect()
	clear(a.appliedTemplates)
	a.privacy = &privacyState{hooks: hooks}
	a.nb.inspectShared, a.loadPlaintext = hooks.Inspect, nil
	a.installPrivacyIndicators()
	a.nb.privacyEnabled = true
	a.cal.privacyEnabled = true
	// Defense in depth: do not leave an external editing path wired.
	a.nb.editor, a.nb.save, a.nb.loader = nil, nil, nil
	a.cal.editor, a.cal.save, a.cal.loader = nil, nil, nil
	a.nb.editorProvider, a.cal.editorProvider = nil, nil
	// An archive loaded in protected mode already has public snapshots.
	// Switching modes or replacing hooks requires fresh inspection.
	if !preloaded && hooks.Inspect != nil {
		for _, date := range a.days.Dates() {
			page, err := hooks.Inspect(date)
			a.days.Inspect(date, page, err)
		}
	}
	a.nb.updateViewportContent()
	if a.mode == ModeNotebook {
		a.refreshPrivatePage()
	}
}

// RecoverPrivateEdit preserves changed text after an abnormal TUI shutdown. The
// returned message includes the encrypted path; nil means no unsaved private text.
func (a *App) RecoverPrivateEdit() error {
	path, err := a.releasePrivateDraft()
	if err != nil || path == "" {
		return err
	}
	return fmt.Errorf("unsaved private edit preserved in encrypted recovery: %s", path)
}

func (a *App) privateDate() string {
	if a.mode == ModeCalendar {
		return a.cal.CursorDate()
	}
	return a.nb.GetCurrentPage()
}

func (a *App) startPrivateEdit(date string) tea.Cmd {
	if a.privacy.closed || a.privacy.job != nil || date == "" || a.privacy.hooks.Load == nil {
		return nil
	}
	page, err := a.privacy.hooks.Load(date)
	if err != nil {
		a.privateLoadFailed(date, err)
		return nil
	}
	if a.mode == ModeNotebook && a.nb.GetCurrentPage() == date {
		a.showPrivatePage(date, page)
	}
	if page.Locked {
		a.privacy.editAfter = date
		return a.startUnlock()
	}
	editor := newPrivateEditor(date, page.Private, a.privacy.hooks.Save, a.privacy.hooks.Recover, page.Applied...)
	if editor.err != nil {
		a.setPrivacyStatus(editor.err.Error())
		return nil
	}
	a.privacy.editor = editor
	a.privacy.editor.onRecovery = a.trackRecovery
	a.privacy.editor.theme = a.nb.theme
	a.privacy.editor.canRelock = a.privacy.hooks.Lock != nil
	a.privacy.editor.load = func(date string) (string, error) {
		page, err := a.privacy.hooks.Load(date)
		if err != nil {
			return "", err
		}
		if page.Locked {
			return "", scratchpad.ErrLocked
		}
		return page.Private, nil
	}
	a.privacy.editor.resize(a.nb.width, a.nb.height)
	return a.privacy.editor.Init()
}

func (a *App) startUnlock() tea.Cmd {
	if a.privacy.closed || a.privacy.job != nil {
		return nil
	}
	if a.privacy.hooks.IsUnlocked != nil && a.privacy.hooks.IsUnlocked() {
		a.setPrivacyStatus("Private notes are unlocked for this SP process.")
		return nil
	}
	input := newPrivatePassphraseInput()
	input.Prompt = "Passphrase: "
	input.EchoMode = textinput.EchoPassword
	input.EchoCharacter = '•'
	// Raw input is validated and byte-bounded before reaching textinput's
	// sanitizer. Clipboard commands are deliberately disabled (bracketed
	// terminal paste still arrives as literal runes).
	input.CharLimit = 4097
	input.KeyMap.Paste.SetEnabled(false)
	input.Width = max(1, a.nb.width-lipgloss.Width(input.Prompt)-1)
	input.Focus()
	a.privacy.prompt = &input
	a.privacy.keyHelp = nil
	a.privacy.promptErr, a.privacy.unlockFailure = "", ""
	a.privacy.promptInvalid = false
	return textinput.Blink
}

func validPrivatePassphrase(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}

// Insert literal text ourselves: Bubbles' string-based key bindings and rune
// sanitizer must never reinterpret batched runes or rewrite a passphrase.
func (p *privacyState) insertPassphrase(text string) {
	p.prompt.EchoMode = textinput.EchoPassword
	if len(text) > 4096 || !validPrivatePassphrase(text) || len(p.prompt.Value())+len(text) > 4096 {
		p.promptInvalid = true
		p.promptErr = "Input rejected: Passphrase must contain 1 to 4096 bytes of single-line UTF-8 without controls; press Enter to clear invalid input."
		return
	}
	value := []rune(p.prompt.Value())
	pos := p.prompt.Position()
	p.prompt.SetValue(string(value[:pos]) + text + string(value[pos:]))
	p.prompt.SetCursor(pos + utf8.RuneCountInString(text))
}

func (a *App) setPrivacyStatus(text string) {
	a.cal.theme.SetStatus(text, 0)
	a.nb.theme.SetStatus(text, 0)
}

// A job is owned from acceptance, not from execution of a returned tea.Cmd.
// result is buffered so shutdown can wait without running a command or draining
// the UI message queue. Only the UI goroutine accesses cancellation/frame state.
type privateUnlockJob struct {
	result          chan privateUnlockedMsg
	done            chan struct{}
	cancelRequested bool
	frame           int
}

type privateUnlockedMsg struct {
	job *privateUnlockJob
	err error
}

type privateUnlockTickMsg struct{ job *privateUnlockJob }

func privateUnlockTick(job *privateUnlockJob) tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg {
		return privateUnlockTickMsg{job: job}
	})
}

func (p *privacyState) clearIntent() {
	p.editAfter, p.templateAfter = "", ""
}

func (a *App) launchPrivateUnlock(secret []byte) tea.Cmd {
	p := a.privacy
	job := &privateUnlockJob{result: make(chan privateUnlockedMsg, 1), done: make(chan struct{})}
	p.job, p.promptErr, p.unlockFailure = job, "", ""
	unlock := p.hooks.Unlock
	go func() {
		err := unlock(secret)
		clear(secret)
		job.result <- privateUnlockedMsg{job: job, err: err}
		close(job.done)
	}()
	wait := func() tea.Msg {
		<-job.done
		return <-job.result
	}
	return tea.Batch(wait, privateUnlockTick(job))
}

func (a *App) finishPrivateUnlock(err error) tea.Cmd {
	p := a.privacy
	if err != nil {
		p.promptErr, p.unlockFailure = "", fmt.Sprintf("Unlock failed: %v", err)
		return nil
	}
	p.prompt, p.keyHelp = nil, nil
	p.promptErr, p.unlockFailure, p.promptInvalid = "", "", false
	a.refreshPrivatePage()
	date, templateDate := p.editAfter, p.templateAfter
	p.clearIntent()
	if date != "" {
		return a.startPrivateEdit(date)
	}
	if templateDate != "" {
		if p.hooks.Load == nil {
			a.setPrivacyStatus("Private template metadata is unavailable; retry templates after reloading.")
			return nil
		}
		page, err := p.hooks.Load(templateDate)
		if err != nil {
			a.setPrivacyStatus("Cannot load private template metadata: " + err.Error())
			return nil
		}
		if page.Locked {
			a.setPrivacyStatus("Private template metadata is locked; unlock and retry templates.")
			return nil
		}
		a.setApplied(templateDate, page.Applied)
		// Resolution stays lazy, but the date belongs to the original action,
		// not whichever page may now be active.
		a.openTemplateChooser()
		if a.templateChooser != nil {
			a.templateChooser.date = templateDate
		}
		return nil
	}
	a.setPrivacyStatus("Private notes unlocked for this SP process.")
	return nil
}

// App routes session events once, before chooser and editor shortcuts.
// Read-only help/review and the editor's find field own their keys.
func (a *App) updatePrivacySession(msg tea.Msg) (bool, tea.Cmd) {
	p := a.privacy
	if p == nil {
		return false, nil
	}
	if result, ok := msg.(privateUnlockedMsg); ok {
		if p.closed || p.job != result.job || result.job == nil {
			return true, nil
		}
		cancelled := p.job.cancelRequested
		p.job = nil
		if cancelled {
			return true, a.lockPrivacy()
		}
		return true, a.finishPrivateUnlock(result.err)
	}
	if tick, ok := msg.(privateUnlockTickMsg); ok {
		if !p.closed && p.job != nil && p.job == tick.job {
			p.job.frame++
			return true, privateUnlockTick(p.job)
		}
		return true, nil
	}
	if p.closed {
		return true, nil
	}
	if p.job != nil {
		if key, ok := msg.(tea.KeyMsg); ok && (key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC || key.Type == tea.KeyCtrlL) {
			p.job.cancelRequested = true
			p.clearIntent()
		}
		return true, nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok || key.Type != tea.KeyCtrlL || key.Alt {
		return false, nil
	}
	if p.keyHelp != nil || (p.editor != nil && (p.editor.keyHelp != nil || p.editor.review != nil || p.editor.input.Finding())) ||
		a.cal.keyHelp != nil || a.cal.review != nil || a.nb.keyHelp != nil || a.nb.review != nil ||
		(a.nb.sharedActive() && a.nb.shared.help != nil) ||
		(a.templateChooser != nil && a.templateChooser.keyHelp != nil) {
		return false, nil
	}
	return true, a.lockPrivacy()
}

// releasePrivateDraft is only for terminal transitions (lock, replacement
// or shutdown). Once released, a later Close must not seal a second copy.
// A missing or unconfirmed receipt leaves the editor owned for another try.
func (a *App) releasePrivateDraft() (string, error) {
	p := a.privacy
	if p == nil || p.editor == nil {
		return "", nil
	}
	var path string
	if !p.editor.done && p.editor.needsRecovery() {
		var err error
		path, err = p.editor.recovery()
		if err != nil {
			return path, privateRecoveryError(path, err)
		}
	}
	p.editor = nil
	return path, nil
}

// clearPrivateProjections drops references; it does not promise secure erasure
// of Go strings, terminal scrollback, or memory previously held by callers.
func (a *App) clearPrivateProjections() {
	p := a.privacy
	if p.prompt != nil {
		p.prompt.SetValue("")
	}
	p.prompt, p.keyHelp = nil, nil
	p.promptErr, p.unlockFailure, p.promptInvalid = "", "", false
	p.clearIntent()
	a.appliedTemplates = make(map[string]map[string]bool)
	a.templateChooser = nil
	a.cal.keyHelp, a.cal.review = nil, nil
	a.nb.keyHelp, a.nb.review = nil, nil
	a.nb.dropDocument()
}

func (a *App) lockPrivacy() tea.Cmd {
	p := a.privacy
	if p.job != nil {
		p.job.cancelRequested = true
		p.clearIntent()
		return nil
	}
	if a.templateChooser != nil && a.templateChooser.applying {
		message := "Wait for template application to finish or cancel it before locking."
		a.templateChooser.feedback = message
		a.setPrivacyStatus(message)
		return nil
	}
	if p.hooks.Lock == nil {
		a.setPrivacyStatus("Locking is unavailable for this session.")
		return nil
	}
	if _, err := a.releasePrivateDraft(); err != nil {
		message := fmt.Sprintf("Cannot lock: %v. Draft retained in the editor.", err)
		p.editor.setNotice(writerRecoveryFailed, message)
		a.setPrivacyStatus(message)
		return nil
	}
	p.hooks.Lock()
	a.clearPrivateProjections()
	a.setPrivacyStatus("Private notes locked. Press u to unlock.")
	return nil
}

// closePrivacy waits even if the returned unlock command was never started.
// Failed recovery retains the editor object for the caller's recovery/reporting
// path, but keys are always locked before shutdown can complete.
func (a *App) closePrivacy() error {
	p := a.privacy
	if p == nil || p.closed && p.job == nil && p.editor == nil {
		return nil
	}
	p.closed = true
	p.clearIntent()
	if p.job != nil {
		p.job.cancelRequested = true
		<-p.job.done
		p.job = nil
	}
	_, err := a.releasePrivateDraft()
	if p.hooks.Lock != nil {
		p.hooks.Lock()
	}
	a.clearPrivateProjections()
	return err
}

func (p *privacyState) resize(width, height int) {
	if p.editor != nil {
		p.editor.resize(width, height)
	}
	if p.prompt != nil {
		p.prompt.Width = max(1, width-lipgloss.Width(p.prompt.Prompt)-1)
		p.prompt.SetCursor(p.prompt.Position())
	}
	if p.keyHelp != nil {
		p.keyHelp.resize(width, height)
	}
}

// updatePrivacy handles only privacy-specific keys and modal UI. Returning
// handled=false delegates normal navigation to the existing router.
func (a *App) updatePrivacy(msg tea.Msg) (handled bool, cmd tea.Cmd) {
	p := a.privacy
	if p == nil {
		return false, nil
	}
	if p.editor != nil {
		e := p.editor
		_, cmd = e.Update(msg)
		if _, interrupted := msg.(privateEditorInterruptedMsg); interrupted && !e.done {
			return true, a.waitSignal
		}
		if e.published {
			a.noteChanged(e.date, "")
		}
		if e.done {
			if errors.Is(e.err, ErrPrivateEditorInterrupted) {
				// The editor has already sealed any changed draft. Do not
				// resume browsing or try to seal it again during Close.
				p.editor = nil
				a.quitting = true
				return true, tea.Interrupt
			}
			switch {
			case e.err != nil:
				a.setPrivacyStatus(e.err.Error())
			case e.outcome == editSaved:
				a.setPrivacyStatus("Private note saved.")
			case e.outcome == editCancelled:
				a.setPrivacyStatus("Edit cancelled. No changes.")
			default:
				a.setPrivacyStatus("No changes to save.")
			}
			p.editor = nil
			if !e.published {
				a.refreshPrivatePage()
			}
			return true, nil
		}
		return true, cmd
	}
	if p.prompt != nil {
		if p.keyHelp != nil {
			if key, ok := msg.(tea.KeyMsg); ok && p.keyHelp.update(key) {
				p.keyHelp = nil
				return true, textinput.Blink
			}
			return true, nil
		}
		if key, ok := msg.(tea.KeyMsg); ok {
			switch key.Type {
			case tea.KeyF1:
				details := p.promptErr
				if details == "" {
					details = p.unlockFailure
				}
				details += "\nUnlock lasts for this process. Do not enter the passphrase into an agent chat."
				if p.standaloneUnlock {
					details += "\nEscape or an empty submission cancels this operation without loading a note."
				}
				p.keyHelp = newKeyHelp(a.unlockTitle(), unlockBindings(), details, a.nb.width, a.nb.height)
				return true, nil
			case tea.KeyEsc, tea.KeyCtrlC:
				p.prompt.SetValue("")
				p.prompt = nil
				p.clearIntent()
				p.promptErr, p.unlockFailure, p.promptInvalid = "", "", false
				return true, nil
			case tea.KeySpace:
				p.insertPassphrase(" ")
				return true, nil
			case tea.KeyEnter:
				_, _, minimum := a.unlockLayout()
				if a.nb.width < 24 || a.nb.height < minimum {
					return true, nil
				}
				secret := []byte(p.prompt.Value())
				p.prompt.SetValue("")
				invalid := p.promptInvalid
				p.promptInvalid = false
				if invalid || len(secret) == 0 || len(secret) > 4096 || !validPrivatePassphrase(string(secret)) {
					clear(secret)
					p.promptErr = "Passphrase must contain 1 to 4096 bytes of single-line UTF-8 without controls; invalid input cleared."
					return true, nil
				}
				if p.hooks.Unlock == nil {
					clear(secret)
					p.promptErr = "Unlock is unavailable."
					return true, nil
				}
				if p.hooks.AsyncUnlock {
					if p.hooks.Lock == nil {
						clear(secret)
						p.promptErr = "Async unlock requires a session lock hook."
						return true, nil
					}
					return true, a.launchPrivateUnlock(secret)
				}
				err := p.hooks.Unlock(secret)
				clear(secret)
				return true, a.finishPrivateUnlock(err)
			}
			if key.Type == tea.KeyRunes {
				for _, r := range key.Runes {
					if !utf8.ValidRune(r) {
						p.promptInvalid = true
						return true, nil
					}
				}
				p.insertPassphrase(string(key.Runes))
				return true, nil
			}
		}
		if text, ok := terminal.LiteralPaste(msg); ok {
			p.insertPassphrase(text)
			return true, nil
		}
		// Editing keys must never change password echo mode.
		p.prompt.EchoMode = textinput.EchoPassword
		*p.prompt, cmd = p.prompt.Update(msg)
		p.prompt.EchoMode = textinput.EchoPassword
		return true, cmd
	}
	if key, ok := msg.(tea.KeyMsg); ok {
		// Only single-rune navigation shortcuts and a physical Enter belong
		// to this router; batched text spelling a key name is not a key.
		shortcut := ""
		if key.Type == tea.KeyEnter {
			shortcut = "enter"
		} else if key.Type == tea.KeyRunes && len(key.Runes) == 1 && !key.Alt {
			shortcut = string(key.Runes)
		}
		switch shortcut {
		case "u":
			return true, a.startUnlock()
		case "enter", "e", "i":
			if a.mode == ModeNotebook || (shortcut != "enter" && a.cal.view == ViewMonth) {
				date := a.privateDate()
				if a.mode == ModeNotebook {
					date = a.nb.editDate()
				}
				return true, a.startPrivateEdit(date)
			}
		case "a":
			if p.hooks.IsUnlocked == nil || !p.hooks.IsUnlocked() {
				p.templateAfter = a.privateDate()
				return true, a.startUnlock()
			}
			if p.hooks.Load != nil {
				page, err := p.hooks.Load(a.privateDate())
				if err != nil {
					a.setPrivacyStatus("Cannot load private template metadata: " + err.Error())
					return true, nil
				}
				if page.Locked {
					a.setPrivacyStatus("Private template metadata is locked; unlock and retry templates.")
					return true, nil
				}
				a.setApplied(a.privateDate(), page.Applied)
			}
		}
	}
	return false, nil
}

func (a *App) privacyView() (string, bool) {
	if a.privacy == nil {
		return "", false
	}
	if a.privacy.closed {
		p := a.nb.theme.Palette()
		footer := p.MutedText.Render("Keep recovery information before closing this terminal.")
		return screenView("Session closed", "Decrypted views are hidden.", "\n  Review reported recovery errors before terminating the process.", footer, p, a.nb.width, a.nb.height), true
	}
	if a.privacy.editor != nil {
		return a.privacy.editor.View(), true
	}
	if a.privacy.prompt != nil {
		return a.unlockView(), true
	}
	return "", false
}
