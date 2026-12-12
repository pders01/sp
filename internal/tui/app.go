package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/notebook"
	"github.com/pders01/sp/internal/scratchpad"
)

// AppMode picks the initial view the router renders. ModeCalendar is
// the only mode that supports back-navigation from the notebook; in
// ModeNotebook the notebook quits the program when popped.
type AppMode int

const (
	// ModeCalendar opens on the calendar; Enter on a day drills into
	// the notebook, and pressing Esc/Backspace in the notebook pops back.
	ModeCalendar AppMode = iota
	// ModeNotebook opens directly on the notebook with no calendar
	// behind it; Esc/q quits.
	ModeNotebook
)

// App wraps the calendar and notebook into a single tea.Model so the
// two views can share one terminal session. Drilling and popping are
// just internal mode flips — no nested tea programs, no terminal
// re-init flicker between views.
type App struct {
	days             *notebook.Index
	loadPlaintext    func(string) (notebook.PlaintextPage, error)
	cal              *Calendar
	nb               *Notebook
	mode             AppMode
	canPop           bool
	quitting         bool
	waitSignal       tea.Cmd // Private viewer only; rearmed after failed recovery.
	templates        []DayTemplate
	appliedTemplates map[string]map[string]bool
	applyTemplates   TemplateApplier
	templateResolver func() error
	templateChooser  *templateChooser
	privacy          *privacyState
	dateJump         *dateJumpPrompt
	recoveries       []scratchpad.RecoveryReference
	recoveryWarnings map[string]string
	recordRecovery   func(date, path string) error
	forgetRecovery   func(date, path string) error
}

// NewApp gives both views the same saved-day index. Only the reader owns
// navigation through unsaved dates and the selected decrypted document.
func NewApp(days *notebook.Index, mode AppMode) *App {
	return newAppAt(days, mode, time.Now().Format(time.DateOnly))
}

func newAppAt(days *notebook.Index, mode AppMode, today string) *App {
	cal, nb := newCalendar(days), newNotebook(days, today)
	app := &App{
		days:             days,
		cal:              cal,
		nb:               nb,
		mode:             mode,
		canPop:           mode == ModeCalendar,
		appliedTemplates: make(map[string]map[string]bool),
	}
	nb.canPop = app.canPop
	cal.dateJumpAvailable, nb.dateJumpAvailable = true, true
	if mode == ModeNotebook {
		nb.announceStart()
	}
	nb.drafts = cal.drafts // A failed draft follows its date across both views.
	cal.onChange, nb.onChange = app.noteChanged, app.noteChanged
	cal.onLoad, nb.onLoad = app.noteLoaded, app.noteLoaded
	cal.onRecovery, nb.onRecovery = app.trackRecovery, app.trackRecovery
	cal.onConsumed, nb.onConsumed = app.consumedRecovery, app.consumedRecovery
	if !days.Protected() && mode == ModeNotebook {
		nb.updateViewportContent()
	}
	return app
}

// Views exposes the configured models for terminal wiring and selection.
func (a *App) Views() (*Calendar, *Notebook) { return a.cal, a.nb }

// noteChanged is called only after publication, including uncertain durability.
func (a *App) noteChanged(date, content string) {
	if a.privacy == nil {
		a.nb.SetPageContent(date, content)
		return
	}
	a.nb.AddPage(date)
	a.days.Published(date)
	a.refreshPublicPage(date)
	if a.mode == ModeNotebook && a.nb.GetCurrentPage() == date {
		a.refreshPrivatePage()
	}
}

// A shared-only date already has a record, but loading an empty editor on it
// does not publish an empty personal note.
func (a *App) noteLoaded(date, content string) {
	if a.privacy == nil && (a.days.Day(date).HasPrivate || content != "") {
		a.nb.SetPageContent(date, content)
	}
}

// SetPlaintextSource keeps public navigation independent of personal reads.
func (a *App) SetPlaintextSource(inspect func(string) (PublicPage, error), load func(string) (notebook.PlaintextPage, error)) {
	if !a.days.Protected() {
		a.nb.inspectShared, a.loadPlaintext = inspect, load
	}
}

// Init starts the one application-wide appearance subscription. Both views
// share its preference/resolution without sharing transient status banners.
func (a *App) Init() tea.Cmd {
	return tea.Batch(a.cal.Init(), a.waitSignal)
}

// Close releases resources held by the sub-views. Safe to call after
// the program exits.
func (a *App) Close() {
	a.closeTemplateWork()
	if err := a.closePrivacy(); err != nil {
		if a.recoveryWarnings == nil {
			a.recoveryWarnings = make(map[string]string)
		}
		a.recoveryWarnings["privacy-session"] = "Private draft recovery failed during shutdown: " + err.Error()
	}
	a.cal.Close()
	a.nb.Close()
}

// Resize both base views exactly once, including the inactive one. Each
// base view owns its help/review layout; App owns the overlays below.
func (a *App) resize(size tea.WindowSizeMsg) {
	a.cal.Update(size)
	a.nb.Update(size)
	width, height := a.cal.width, a.cal.height
	if a.dateJump != nil {
		a.dateJump.resize(width, height)
	}
	if a.privacy != nil {
		a.privacy.resize(width, height)
	}
	if c := a.templateChooser; c != nil && c.keyHelp != nil {
		c.keyHelp.resize(width, height)
	}
}

// Update routes the message to the active view, then inspects the
// view's state machine for drill / pop / quit signals and reacts.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.quitting {
		return a, nil
	}
	if handled, cmd := a.routeTerminalInput(msg); handled {
		return a, cmd
	}
	switch event := msg.(type) {
	case themeChangedMsg:
		return a.appearanceChanged()
	case tea.WindowSizeMsg:
		a.resize(event)
		return a, nil
	}
	if _, key := msg.(tea.KeyMsg); key && a.dateJump != nil {
		return a.updateDateJump(msg)
	}
	if handled, cmd := a.updatePrivacySession(msg); handled {
		return a, cmd
	}
	if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyCtrlT && a.privacy != nil && a.privacy.editor != nil {
		e := a.privacy.editor
		if e.keyHelp == nil && e.review == nil && !e.input.Finding() {
			a.cycleAppearance()
			return a, nil
		}
	}
	// Shared updates are a read-only secondary context, not an editing route.
	// Give it keys before unlock/edit/template/date shortcuts can see them.
	if a.mode == ModeNotebook && a.nb.sharedActive() {
		if key, ok := msg.(tea.KeyMsg); ok {
			if key.Type == tea.KeyCtrlT && a.nb.keyHelp == nil && a.nb.shared.help == nil {
				a.cycleAppearance()
				return a, nil
			}
			return a.updateNotebook(msg)
		}
	}
	// Read-only help must own its keys before privacy shortcuts or the
	// application-level template shortcut can act on the underlying view.
	if _, key := msg.(tea.KeyMsg); key && a.templateChooser == nil &&
		(a.privacy == nil || (a.privacy.editor == nil && a.privacy.prompt == nil)) {
		if a.mode == ModeCalendar && (a.cal.keyHelp != nil || a.cal.review != nil) {
			return a.updateCalendar(msg)
		}
		if a.mode == ModeNotebook && (a.nb.keyHelp != nil || a.nb.review != nil) {
			return a.updateNotebook(msg)
		}
	}
	if a.privacy != nil && a.templateChooser == nil {
		if handled, cmd := a.updatePrivacy(msg); handled {
			return a, cmd
		}
	}
	if applied, ok := msg.(templateAppliedMsg); ok {
		return a.finishTemplateApply(applied)
	}
	if a.templateChooser != nil {
		return a.updateTemplateChooser(msg)
	}
	if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyCtrlT {
		a.cycleAppearance()
		return a, nil
	}
	if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyRunes && !key.Alt && len(key.Runes) == 1 && key.Runes[0] == 'd' {
		current := a.privateDate()
		if current == "" {
			current = a.nb.today
		}
		a.dateJump = newDateJumpPrompt(current, a.cal.width, a.cal.height)
		return a, nil
	}
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "a" && a.openTemplateChooser() {
		return a, nil
	}

	switch a.mode {
	case ModeCalendar:
		return a.updateCalendar(msg)
	case ModeNotebook:
		return a.updateNotebook(msg)
	}
	return a, nil
}

func (a *App) updateCalendar(msg tea.Msg) (tea.Model, tea.Cmd) {
	previous := a.cal.CursorDate()
	_, cmd := a.cal.Update(msg)
	if date := a.cal.CursorDate(); date != "" && date != previous {
		a.refreshPublicPage(date)
	}

	if a.cal.quitting {
		a.quitting = true
		return a, tea.Quit
	}
	if d := a.cal.GetSelectedDate(); d != "" {
		// Direct-edit (e key) is handled inline by the calendar via
		// tea.ExecProcess; the editor wiring runs the saver and clears
		// state on done. If we still see a directEdit selection here,
		// no editor was wired — fall through to quit so the bare-flow
		// orchestrator can run the editor itself.
		if a.cal.IsDirectEdit() {
			a.quitting = true
			return a, tea.Quit
		}
		a.drillToNotebook(d)
		a.cal.ClearSelection()
		return a, nil
	}
	return a, cmd
}

func (a *App) drillToNotebook(date string) {
	a.nb.AddPage(date)
	a.nb.SetCurrentDate(date)
	a.refreshPublicPage(date)
	a.mode = ModeNotebook
	a.refreshReader()
}

// A public inspection can discover a new personal note or a previously
// unreadable one. Only the personal reader may request its missing body.
func (a *App) refreshReader() {
	if a.privacy != nil {
		a.refreshPrivatePage()
		return
	}
	date := a.nb.GetCurrentPage()
	if date == "" || !a.days.NeedsPlaintext(date) || a.loadPlaintext == nil {
		return
	}
	page, err := a.loadPlaintext(date)
	if err != nil {
		a.days.PersonalFailure(date)
	} else {
		a.days.ReplacePlaintext(date, page)
		a.setApplied(date, page.Applied)
	}
	a.nb.updateViewportContent()
}

func (a *App) updateNotebook(msg tea.Msg) (tea.Model, tea.Cmd) {
	previousDate, wasShared := a.nb.GetCurrentPage(), a.nb.sharedActive()
	_, cmd := a.nb.Update(msg)
	dateChanged := a.nb.GetCurrentPage() != previousDate
	if dateChanged || (a.nb.sharedActive() && !wasShared) {
		// Refresh on selection and on explicit entry, even without a cached hint.
		a.refreshPublicPage(a.nb.GetCurrentPage())
	}
	if !a.nb.sharedActive() && (dateChanged || (wasShared && !a.nb.IsQuitting())) {
		// Explicit return loads the selected personal day, including same-date
		// returns where the public data may have changed while reading.
		a.refreshReader()
	}

	switch {
	case a.nb.IsPopping():
		// Saved state is already synchronized at publication. Back navigation
		// only moves focus; visiting a date must not manufacture a saved entry.
		date := a.nb.GetCurrentPage()
		if date != "" {
			a.cal.SetCursor(date)
		}
		a.nb.ClearState()
		if a.privacy != nil {
			a.nb.dropDocument()
		}
		if a.canPop {
			a.mode = ModeCalendar
			return a, nil
		}
		a.quitting = true
		return a, tea.Quit
	case a.nb.IsQuitting():
		// q / Ctrl+C: hard quit regardless of mode.
		a.quitting = true
		return a, tea.Quit
	}
	return a, cmd
}

// View renders whichever sub-view is in focus.
func (a *App) View() string {
	if a.quitting {
		return ""
	}
	if a.dateJump != nil {
		palette := a.cal.theme.Palette()
		if a.mode == ModeNotebook {
			palette = a.nb.theme.Palette()
		}
		return a.dateJump.view(palette)
	}
	if view, active := a.privacyView(); active {
		return view
	}
	if a.templateChooser != nil {
		return a.renderTemplateChooser()
	}
	switch a.mode {
	case ModeNotebook:
		return a.nb.View()
	default:
		return a.cal.View()
	}
}

// Mode returns the active sub-view. Useful for tests.
func (a *App) Mode() AppMode { return a.mode }

// IsQuitting reports whether the program is exiting.
func (a *App) IsQuitting() bool { return a.quitting }
