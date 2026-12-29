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
	days     *notebook.Index
	external *externalEdits
	loadPage func(string) notebook.Day
	cal      *Calendar
	nb       *Notebook
	mode     AppMode
	canPop   bool
	quitting bool

	templates        []DayTemplate
	appliedTemplates map[string]map[string]bool
	applyTemplates   TemplateApplier
	templateResolver func() error
	templateChooser  *templateChooser

	dateJump         *dateJumpPrompt
	recoveries       []scratchpad.RecoveryReference
	recoveryWarnings map[string]string
	recordRecovery   func(date, path string) error
	forgetRecovery   func(date, path string) error
}

// NewApp gives both views the same saved-day index. Only the reader owns
// navigation through unsaved dates and the selected page.
func NewApp(days *notebook.Index, mode AppMode) *App {
	return newAppAt(days, mode, time.Now().Format(time.DateOnly))
}

func newAppAt(days *notebook.Index, mode AppMode, today string) *App {
	external := &externalEdits{drafts: make(map[string]editDoneMsg)}
	cal, nb := newCalendar(days, external), newNotebook(days, today, external)
	app := &App{
		days:             days,
		external:         external,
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
	external.onChange, external.onLoad = app.noteChanged, app.noteLoaded
	external.onRecovery, external.onConsumed = app.trackRecovery, app.consumedRecovery
	if mode == ModeNotebook {
		nb.updateViewportContent()
	}
	return app
}

// Views exposes the configured models for terminal wiring and selection.
func (a *App) Views() (*Calendar, *Notebook) { return a.cal, a.nb }

// Init starts the one application-wide appearance subscription. Both views
// share its preference/resolution without sharing transient status banners.
func (a *App) Init() tea.Cmd {
	return a.cal.Init()
}

// Close releases resources held by the sub-views. Safe to call after
// the program exits.
func (a *App) Close() {
	a.closeTemplateWork()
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
	if c := a.templateChooser; c != nil && c.keyHelp != nil {
		c.keyHelp.resize(width, height)
	}
}

func (a *App) updateCalendar(msg tea.Msg) (tea.Model, tea.Cmd) {
	previous := a.cal.CursorDate()
	_, cmd := a.cal.Update(msg)
	if date := a.cal.CursorDate(); date != "" && date != previous {
		a.refreshPage(date)
	}

	if a.cal.quitting {
		a.quitting = true
		return a, tea.Quit
	}
	if d := a.cal.GetSelectedDate(); d != "" {
		a.cal.selected = ""
		a.drillToNotebook(d)
		return a, nil
	}
	return a, cmd
}

func (a *App) drillToNotebook(date string) {
	a.nb.AddPage(date)
	a.nb.SetCurrentDate(date)
	a.refreshPage(date)
	a.mode = ModeNotebook
}

func (a *App) updateNotebook(msg tea.Msg) (tea.Model, tea.Cmd) {
	previousDate := a.nb.GetCurrentPage()
	_, cmd := a.nb.Update(msg)
	if a.nb.GetCurrentPage() != previousDate {
		a.refreshPage(a.nb.GetCurrentPage())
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
	if a.TerminalDone() {
		return ""
	}
	switch a.focus().owner {
	case dateOwner:
		palette := a.cal.theme.Palette()
		if a.mode == ModeNotebook {
			palette = a.nb.theme.Palette()
		}
		return a.dateJump.view(palette)
	case templatesOwner:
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
