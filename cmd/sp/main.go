package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/notebook"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/templates"
	"github.com/pders01/sp/internal/tui"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Version information - set during build via -ldflags. commit and date
// are surfaced through VersionInfo so they don't get flagged as unused;
// goreleaser populates them on every release.
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

// VersionInfo formats the build metadata for display. Pure helper; the
// underlying vars are kept package-level so the linker can patch them.
func VersionInfo() string {
	return fmt.Sprintf("sp %s (commit %s, built %s)", version, commit, date)
}

var (
	calendarFlag bool
	notebookFlag bool
)

func main() {
	Execute()
}

var rootCmd = newRootCommand(scratchpad.NewManager)

func newRootCommand(factory managerFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "sp",
		SilenceErrors: true, // Execute owns the single diagnostic and exit code.
		SilenceUsage:  true, // Help is explicit; failures should not dump the command tree.
		Version:       VersionInfo(),
		Short:         "A daily scratchpad for notes and todos",
		Example: `  sp      # Edit today
  sp -n   # Notebook (Enter/e: edit)
  sp -c   # Calendar (Enter: notebook; e: edit directly)`,
		Args: cobra.NoArgs,
		PreRunE: func(*cobra.Command, []string) error {
			// Check enabled values, not mere flag presence: explicit false
			// values remain useful to callers assembling boolean options.
			if calendarFlag && notebookFlag {
				return errors.New("--calendar and --notebook cannot be enabled together; choose one view")
			}
			return nil
		},
		RunE: runScratchpad,
	}
	cmd.Flags().BoolVarP(&calendarFlag, "calendar", "c", false, "Browse dates")
	cmd.Flags().BoolVarP(&notebookFlag, "notebook", "n", false, "Browse notes")
	cmd.AddGroup(
		&cobra.Group{ID: "shared", Title: "Shared notes:"},
		&cobra.Group{ID: "privacy", Title: "Privacy:"},
		&cobra.Group{ID: "utilities", Title: "Utilities:"},
	)
	appendCmd, sharedCmd, privacyCmd := newAppendCommand(factory), newSharedCommand(factory), newPrivacyCommand(factory)
	appendCmd.GroupID, sharedCmd.GroupID, privacyCmd.GroupID = "shared", "shared", "privacy"
	editCmd := newEditCommand(factory)
	editCmd.GroupID = "privacy"
	cmd.AddCommand(appendCmd, sharedCmd, privacyCmd, editCmd)
	cmd.SetHelpCommandGroupID("utilities")
	cmd.SetCompletionCommandGroupID("utilities")
	return cmd
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runScratchpad(_ *cobra.Command, _ []string) error {
	mgr, err := scratchpad.NewManager()
	if err != nil {
		return fmt.Errorf("failed to initialize scratchpad manager: %w", err)
	}
	defer mgr.Lock()
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return fmt.Errorf("failed to inspect privacy settings: %w", err)
	}
	if private {
		status, err := mgr.PrivacyStatus()
		if err != nil {
			return fmt.Errorf("failed to inspect privacy status: %w", err)
		}
		if len(status.PlaintextDates) > 0 {
			fmt.Fprintln(os.Stderr, "sp: WARNING: plaintext pages remain; stop old sp instances and run sp privacy enable to finish migration. See sp privacy status.")
		}
	}

	cfg, notices := loadUIConfiguration()
	icons := tui.NewIconSet(cfg.UI.Icons)

	// Encrypted pages must never pass through an external editor or its
	// plaintext temporary files, including during editor resolution.
	if private {
		if !calendarFlag && !notebookFlag {
			printConfigurationNotices(os.Stderr, notices)
			if cfg.Editor.Private == "vim" {
				return editPrivateVim(mgr, "")
			}
			return editPrivateAndSave(mgr, "", cfg.UI.Theme)
		}
		return runApp(mgr, nil, icons, cfg, appStartup{notices: notices})
	}
	if calendarFlag || notebookFlag {
		return runApp(mgr, nil, icons, cfg, appStartup{notices: notices})
	}
	printConfigurationNotices(os.Stderr, notices)
	ed, eerr := editor.NewEditor()
	if eerr != nil {
		return fmt.Errorf("failed to initialize editor: %w", eerr)
	}

	if !calendarFlag && !notebookFlag {
		return editAndSave(mgr, ed, "")
	}
	return runApp(mgr, ed, icons, cfg)
}

func runApp(mgr *scratchpad.Manager, ed *editor.Editor, icons tui.IconSet, cfg *config.Config, startup ...appStartup) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("notebook and calendar require interactive terminal input and output")
	}
	var options appStartup
	if len(startup) > 0 {
		options = startup[0]
	}
	days, applied, err := loadAll(mgr)
	if err != nil {
		return err
	}
	private := days.Protected()
	mode := tui.ModeCalendar
	if notebookFlag && !calendarFlag || options.recovery != nil {
		mode = tui.ModeNotebook
	}
	app := tui.NewApp(days, mode)
	cal, nb := app.Views()
	cal.SetIcons(icons)
	nb.SetIcons(icons)
	cal.SetThemePref(cfg.UI.Theme)
	nb.SetThemePref(cfg.UI.Theme)
	if private {
		app.SetPrivacy(makePrivacyHooks(mgr))
	} else {
		save, load := makeSaver(mgr), makeLoader(mgr)
		if ed == nil {
			cal.SetEditorProvider(editor.NewEditor, save, load)
			nb.SetEditorProvider(editor.NewEditor, save, load)
		} else {
			cal.SetEditor(ed, save, load)
			nb.SetEditor(ed, save, load)
		}
		app.SetPlaintextSource(makeSharedInspector(mgr), makePlaintextLoader(mgr))
	}
	app.SetTemplateHistory(applied)
	app.SetTemplateResolver(func() error {
		definitions, err := templateDefinitions(cfg)
		if err != nil {
			return err
		}
		options := make([]tui.DayTemplate, 0, len(definitions))
		for _, definition := range definitions {
			options = append(options, tui.DayTemplate{ID: definition.ID, Name: definition.Name})
		}
		app.SetTemplates(options, nil, makeTemplateApplier(mgr, definitions, private))
		return nil
	})
	app.SetRecoveryRecorder(mgr.RecordBufferRecovery, mgr.ForgetBufferRecovery)
	defer func() {
		app.Close()
		app.ReportRecoveries(os.Stderr)
	}()
	app.SetConfigurationNotices(options.notices)
	if options.recovery != nil {
		if err := app.ReviewExternalRecovery(options.recovery.Date, options.recovery.Path); err != nil {
			return err
		}
	}

	if _, rerr := tui.RunTerminalProgram(app, os.Stdin, tea.WithAltScreen()); rerr != nil {
		if recoveryErr := app.RecoverPrivateEdit(); recoveryErr != nil {
			return fmt.Errorf("failed to run TUI: %w; %v", rerr, recoveryErr)
		}
		return fmt.Errorf("failed to run TUI: %w", rerr)
	}

	if private {
		// The private TUI owns its in-memory editor and recovery flow. Never
		// fall back to an external editor, even if it exits with a selection.
		return nil
	}

	// Fallback path for unwired editor: app exits with calendar's
	// directEdit/selected set or notebook's selected set, expecting
	// main to run the editor.
	if cal.GetSelectedDate() != "" && cal.IsDirectEdit() {
		return editAndSave(mgr, ed, cal.GetSelectedDate())
	}
	if d := nb.GetSelectedDate(); d != "" {
		return editAndSave(mgr, ed, d)
	}
	return nil
}

func makeSaver(mgr *scratchpad.Manager) tui.Saver {
	return func(date, original, content string) error {
		sp, err := mgr.GetByDate(date)
		if err != nil {
			return err
		}
		if sp.Content != original {
			return fmt.Errorf("%w: %s; reload before retrying", scratchpad.ErrConflict, date)
		}
		sp.Content = content
		return mgr.Save(sp)
	}
}

func makeLoader(mgr *scratchpad.Manager) func(string) (string, error) {
	return func(date string) (string, error) {
		sp, err := mgr.GetByDate(date)
		if err != nil {
			return "", err
		}
		return sp.Content, nil
	}
}

func templateDefinitions(cfg *config.Config) ([]templates.Definition, error) {
	definitions := templates.Builtins()
	for _, configured := range cfg.Templates.Items {
		if len(configured.Command) > 0 && !cfg.Templates.AllowCommands {
			return nil, fmt.Errorf(
				"command template %q requires templates.allow_commands = true",
				configured.Name,
			)
		}
		definitions = append(definitions, templates.Definition{
			ID:      configured.ID,
			Name:    configured.Name,
			File:    configured.File,
			Command: configured.Command,
		})
	}
	return templates.Normalize(definitions)
}

func makeTemplateApplier(mgr *scratchpad.Manager, definitions []templates.Definition, expectedPolicy ...bool) tui.TemplateApplier {
	byID := make(map[string]templates.Definition, len(definitions))
	for _, definition := range definitions {
		byID[definition.ID] = definition
	}
	return func(ctx context.Context, date string, selections []tui.TemplateSelection) (tui.TemplateApplyResult, error) {
		private, err := mgr.PrivacyEnabled()
		if err != nil {
			return tui.TemplateApplyResult{}, err
		}
		wantPrivate := private
		if len(expectedPolicy) > 0 {
			wantPrivate = expectedPolicy[0]
		}
		if private != wantPrivate {
			return tui.TemplateApplyResult{}, scratchpad.ErrPrivacyPolicyChanged
		}
		if private && !mgr.IsUnlocked() {
			// Check before rendering: command templates must not run while
			// private notes are locked, even if command execution is trusted.
			return tui.TemplateApplyResult{}, scratchpad.ErrLocked
		}
		sections := make([]templates.Section, 0, len(selections))
		for _, selection := range selections {
			definition, ok := byID[selection.ID]
			if !ok {
				return tui.TemplateApplyResult{}, fmt.Errorf("unknown template %q", selection.ID)
			}
			section, renderErr := templates.RenderContext(ctx, definition, date)
			if renderErr != nil {
				return tui.TemplateApplyResult{}, renderErr
			}
			section.Force = selection.Force
			sections = append(sections, section)
		}
		if contextErr := ctx.Err(); contextErr != nil {
			return tui.TemplateApplyResult{}, contextErr
		}
		sp, err := mgr.ApplyTemplateSectionsWithPrivacyPolicy(date, sections, wantPrivate)
		if err != nil && (!errors.Is(err, scratchpad.ErrDurabilityUnconfirmed) || sp == nil) {
			return tui.TemplateApplyResult{}, err
		}
		return tui.TemplateApplyResult{Content: sp.Content, Applied: sp.AppliedTemplates, Published: err != nil}, err
	}
}

func makePlaintextLoader(mgr *scratchpad.Manager) func(string) (notebook.PlaintextPage, error) {
	return func(date string) (notebook.PlaintextPage, error) {
		note, err := mgr.GetByDate(date)
		if err != nil {
			return notebook.PlaintextPage{}, err
		}
		shared := note.SharedSnapshot()
		if shared.HasPrivate && !shared.Legacy {
			// Never project an encrypted revision into a plaintext viewer,
			// even if the manager happens to have an unlocked key.
			return notebook.PlaintextPage{}, scratchpad.ErrPrivacyPolicyChanged
		}
		return notebook.PlaintextPage{
			PublicPage: publicPage(shared), Text: note.Content, Applied: note.AppliedTemplates,
		}, nil
	}
}

// loadAll builds one saved-day snapshot. Never open personal documents
// for protected archive previews, even when the session is unlocked.
func loadAll(mgr *scratchpad.Manager) (*notebook.Index, map[string][]string, error) {
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return nil, nil, err
	}
	dates, err := mgr.ListDates()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list dates: %w", err)
	}
	days := notebook.New(dates)
	applied := make(map[string][]string)
	if private {
		days.Protect()
		inspect := makeSharedInspector(mgr)
		for _, date := range dates {
			page, inspectErr := inspect(date)
			if inspectErr != nil {
				return nil, nil, fmt.Errorf("failed to load shared page %s: %w", date, inspectErr)
			}
			days.Inspect(date, page, nil)
		}
		return days, applied, nil
	}
	load := makePlaintextLoader(mgr)
	for _, date := range dates {
		page, loadErr := load(date)
		if loadErr != nil {
			if errors.Is(loadErr, scratchpad.ErrPrivacyPolicyChanged) {
				return nil, nil, loadErr
			}
			// A diagnostic is neither preview Markdown nor an editor baseline.
			days.PersonalFailure(date)
			days.Inspect(date, tui.PublicPage{}, loadErr)
			continue
		}
		days.ReplacePlaintext(date, page)
		if len(page.Applied) != 0 {
			applied[date] = page.Applied
		}
	}
	return days, applied, nil
}

// editAndSave opens the picked date (or today, when empty) in $EDITOR
// and persists changes when the user actually edited something. Used
// for the bare `sp` flow and as a fallback when the TUI couldn't wire
// the editor inline.
func editAndSave(mgr *scratchpad.Manager, ed *editor.Editor, pickedDate string) error {
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return err
	}
	if private {
		return fmt.Errorf("private notes require the built-in in-memory editor")
	}
	var sp *scratchpad.Scratchpad
	if pickedDate == "" {
		sp, err = mgr.GetToday()
	} else {
		sp, err = mgr.GetByDate(pickedDate)
	}
	if err != nil {
		return fmt.Errorf("failed to load scratchpad: %w", err)
	}

	cmd, path, cleanup, err := ed.Prepare(sp.Content)
	if err != nil {
		return fmt.Errorf("failed to prepare editor: %w", err)
	}
	if indexErr := mgr.RecordBufferRecovery(sp.Date, path); indexErr != nil {
		fmt.Fprintf(os.Stderr, "sp: could not index active editor buffer %q: %v; keep this path if interrupted\n", path, indexErr)
	}
	newContent, err := ed.RunPrepared(cmd, path)
	if err != nil {
		return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("failed to edit scratchpad: %w; buffer path: %s", err, path))
	}

	if newContent != sp.Content {
		sp.Content = newContent
		if err := mgr.Save(sp); err != nil {
			if errors.Is(err, scratchpad.ErrDurabilityUnconfirmed) {
				return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("scratchpad saved, but durability is unconfirmed: %w; buffer path: %s", err, path))
			}
			return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("failed to save scratchpad: %w; buffer path: %s", err, path))
		}
		fmt.Println("Scratchpad saved!")
	}
	cleanup()
	if indexErr := mgr.ForgetBufferRecovery(sp.Date, path); indexErr != nil {
		fmt.Fprintf(os.Stderr, "sp: could not remove stale editor buffer reference %q: %v\n", path, indexErr)
	}
	return nil
}
