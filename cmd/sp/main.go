package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/scratchpad"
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

type viewFlags struct {
	calendar, notebook bool
}

func main() {
	Execute()
}

var rootCmd = newRootCommand(scratchpad.NewManager)

func newRootCommand(factory managerFactory) *cobra.Command {
	var view viewFlags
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
			if view.calendar && view.notebook {
				return errors.New("--calendar and --notebook cannot be enabled together; choose one view")
			}
			return nil
		},
		RunE: func(*cobra.Command, []string) error { return runScratchpad(factory, view) },
	}
	cmd.Flags().BoolVarP(&view.calendar, "calendar", "c", false, "Browse dates")
	cmd.Flags().BoolVarP(&view.notebook, "notebook", "n", false, "Browse notes")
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

func runScratchpad(factory managerFactory, view viewFlags) error {
	mgr, err := factory()
	if err != nil {
		return fmt.Errorf("failed to initialize scratchpad manager: %w", err)
	}
	defer mgr.Lock()
	// Viewers check policy and migration state while building the index.
	if view.calendar || view.notebook {
		cfg, notices := loadUIConfiguration()
		mode := tui.ModeCalendar
		if view.notebook {
			mode = tui.ModeNotebook
		}
		return runApp(mgr, cfg, app.ViewerOptions{Mode: mode, Notices: notices})
	}
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return fmt.Errorf("failed to inspect privacy settings: %w", err)
	}
	if private {
		status, statusErr := mgr.PrivacyStatus()
		if statusErr != nil {
			return fmt.Errorf("failed to inspect privacy status: %w", statusErr)
		}
		if len(status.PlaintextDates) > 0 {
			fmt.Fprintln(os.Stderr, app.MigrationWarning)
		}
	}

	cfg, notices := loadUIConfiguration()
	printConfigurationNotices(os.Stderr, notices)
	// Never resolve an external editor for an encrypted store.
	if private {
		if cfg.Editor.Private == "vim" {
			return editPrivateVim(mgr, "")
		}
		return editPrivateAndSave(mgr, "", cfg.UI.Theme)
	}
	ed, err := editor.NewEditor()
	if err != nil {
		return fmt.Errorf("failed to initialize editor: %w", err)
	}
	return editAndSave(mgr, ed, "")
}

func runApp(mgr *scratchpad.Manager, cfg *config.Config, options app.ViewerOptions) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("notebook and calendar require interactive terminal input and output")
	}
	options.Vim = viewerVim(mgr, defaultMemoryDeps())
	return app.RunViewer(mgr, cfg, options, os.Stderr, func(view *tui.App) error {
		return view.Run(os.Stdin)
	})
}
