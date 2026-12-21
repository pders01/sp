package app

import (
	"errors"
	"fmt"
	"io"

	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/privateedit"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

const MigrationWarning = "sp: WARNING: plaintext pages remain; stop old sp instances and run sp privacy enable to finish migration. See sp privacy status."

type ViewerOptions struct {
	Mode     tui.AppMode
	Notices  []string
	Recovery *scratchpad.RecoveryReference                 // Explicit plaintext review only.
	Vim      func(date string) (privateedit.Result, error) // In-process, already unlocked.
}

// NewViewer builds a fully wired viewer without opening a terminal, resolving
// an editor or executing templates. The caller must Close the returned model.
func NewViewer(mgr *scratchpad.Manager, cfg *config.Config, mode tui.AppMode, report io.Writer) (*tui.App, error) {
	archive, err := LoadArchive(mgr)
	if err != nil {
		return nil, err
	}
	if archive.IncompleteMigration {
		fmt.Fprintln(report, MigrationWarning)
	}
	days := archive.Days
	view := tui.NewApp(days, mode)
	cal, nb := view.Views()
	icons := tui.NewIconSet(cfg.UI.Icons)
	cal.SetIcons(icons)
	nb.SetIcons(icons)
	cal.SetThemePref(cfg.UI.Theme)
	nb.SetThemePref(cfg.UI.Theme)
	if days.Protected() {
		hooks := PrivacyHooks(mgr)
		hooks.UseVim = cfg.Editor.Private == "vim"
		view.SetPrivacy(hooks)
	} else {
		// Editing must use the same plaintext-only admission as the reader.
		// Never seed an external buffer from an unlocked encrypted revision.
		load := makePlaintextLoader(mgr)
		text := func(date string) (string, error) {
			page, err := load(date)
			return page.Text, err
		}
		view.SetEditorProvider(editor.NewEditor, makeExternalSaver(mgr), text)
		view.SetPlaintextSource(makeSharedInspector(mgr), load)
	}
	view.SetTemplateHistory(archive.Applied)
	configureTemplates(view, mgr, cfg, days.Protected())
	view.SetRecoveryRecorder(mgr.RecordBufferRecovery, mgr.ForgetBufferRecovery)
	return view, nil
}

// RunViewer owns one interactive session. The caller supplies terminal I/O;
// reporting happens only after the terminal returns and cleanup settles.
func RunViewer(mgr *scratchpad.Manager, cfg *config.Config, options ViewerOptions, report io.Writer, run func(*tui.App) error) error {
	if options.Recovery != nil {
		if options.Recovery.Encrypted {
			return errors.New("encrypted recovery requires the private writer")
		}
		options.Mode = tui.ModeNotebook
	}
	view, err := NewViewer(mgr, cfg, options.Mode, report)
	if err != nil {
		return err
	}
	defer func() {
		view.Close()
		view.ReportRecoveries(report)
	}()
	view.SetConfigurationNotices(options.Notices)
	if ref := options.Recovery; ref != nil {
		if reviewErr := view.ReviewExternalRecovery(ref.Date, ref.Path); reviewErr != nil {
			return reviewErr
		}
	}
	if err = view.RunSession(run, options.Vim); err != nil {
		if recoveryErr := view.RecoverPrivateEdit(); recoveryErr != nil {
			return fmt.Errorf("failed to run TUI: %w; %w", err, recoveryErr)
		}
		return fmt.Errorf("failed to run TUI: %w", err)
	}
	return nil
}
