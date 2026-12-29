package app

import (
	"fmt"
	"io"

	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/notebook"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

type ViewerOptions struct {
	Mode     tui.AppMode
	Notices  []string
	Recovery *scratchpad.RecoveryReference
}

// NewViewer builds a fully wired viewer without opening a terminal, resolving
// an editor or executing templates. The caller must Close the returned model.
func NewViewer(mgr *scratchpad.Manager, cfg *config.Config, mode tui.AppMode) (*tui.App, error) {
	dates, err := mgr.ListDates()
	if err != nil {
		return nil, err
	}
	days := notebook.New(dates)
	history := make(map[string][]string)
	load := func(date string) notebook.Day { return loadDay(mgr, date) }
	for _, date := range dates {
		day := load(date)
		days.Replace(date, day)
		if len(day.Applied) > 0 {
			history[date] = day.Applied
		}
	}
	view := tui.NewApp(days, mode)
	cal, nb := view.Views()
	icons := tui.NewIconSet(cfg.UI.Icons)
	cal.SetIcons(icons)
	nb.SetIcons(icons)
	cal.SetThemePref(cfg.UI.Theme)
	nb.SetThemePref(cfg.UI.Theme)
	view.SetPageSource(load)
	view.SetEditorProvider(editor.NewEditor, makeExternalSaver(mgr), func(date string) (string, error) {
		day, err := mgr.GetByDate(date)
		if err != nil {
			return "", err
		}
		return day.Content, nil
	})
	view.SetTemplateHistory(history)
	configureTemplates(view, mgr, cfg)
	view.SetRecoveryRecorder(mgr.RecordBufferRecovery, mgr.ForgetBufferRecovery)
	return view, nil
}

// RunViewer owns one interactive session. The caller supplies terminal I/O;
// reporting happens only after the terminal returns and cleanup settles.
func RunViewer(mgr *scratchpad.Manager, cfg *config.Config, options ViewerOptions, report io.Writer, run func(*tui.App) error) error {
	if options.Recovery != nil {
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
		return fmt.Errorf("failed to run TUI: %w", err)
	}
	return nil
}
