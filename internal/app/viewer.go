package app

import (
	"errors"
	"fmt"
	"io"

	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

type ViewerOptions struct {
	Mode     tui.AppMode
	Notices  []string
	Recovery *scratchpad.RecoveryReference // Explicit plaintext review only.
}

// NewViewer builds a fully wired viewer without opening a terminal, resolving
// an editor or executing templates. The caller must Close the returned model.
func NewViewer(mgr *scratchpad.Manager, cfg *config.Config, mode tui.AppMode) (*tui.App, error) {
	days, applied, err := LoadArchive(mgr)
	if err != nil {
		return nil, err
	}
	view := tui.NewApp(days, mode)
	cal, nb := view.Views()
	icons := tui.NewIconSet(cfg.UI.Icons)
	cal.SetIcons(icons)
	nb.SetIcons(icons)
	cal.SetThemePref(cfg.UI.Theme)
	nb.SetThemePref(cfg.UI.Theme)
	if days.Protected() {
		view.SetPrivacy(PrivacyHooks(mgr))
	} else {
		// Editing must use the same plaintext-only admission as the reader.
		// Never seed an external buffer from an unlocked encrypted revision.
		load := makePlaintextLoader(mgr)
		text := func(date string) (string, error) {
			page, err := load(date)
			return page.Text, err
		}
		save := makeExternalSaver(mgr)
		cal.SetEditorProvider(editor.NewEditor, save, text)
		nb.SetEditorProvider(editor.NewEditor, save, text)
		view.SetPlaintextSource(makeSharedInspector(mgr), load)
	}
	view.SetTemplateHistory(applied)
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
	view, err := NewViewer(mgr, cfg, options.Mode)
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
	if err = run(view); err != nil {
		if recoveryErr := view.RecoverPrivateEdit(); recoveryErr != nil {
			return fmt.Errorf("failed to run TUI: %w; %w", err, recoveryErr)
		}
		return fmt.Errorf("failed to run TUI: %w", err)
	}
	return nil
}
