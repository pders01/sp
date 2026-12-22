package tui

import (
	"errors"

	"github.com/pders01/sp/internal/privateedit"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/terminal"
)

// VimRunner borrows the viewer's display, not its input reader or rendered text.
type VimRunner func(date string, screen *terminal.Screen) (privateedit.Result, error)

// RunSession keeps the same viewer and unlock session across terminal programs.
// A handoff is synchronous: the old reader and signal subscription are gone
// before Vim starts. The runner must settle any retained input/draft before
// returning. Only the application closes the viewer, after the last segment.
func (a *App) RunSession(run func(*App) error, vim VimRunner) (runErr error) {
	if a.privacy != nil && a.privacy.hooks.UseVim {
		a.screen = &terminal.Screen{}
		defer func() {
			runErr = errors.Join(runErr, a.screen.Restore())
			a.screen = nil
		}()
	}
	for {
		if err := run(a); err != nil {
			return err
		}
		p := a.privacy
		if a.quitting || p == nil || p.closed || p.vimDate == "" {
			return nil
		}
		date := p.vimDate
		p.vimDate = ""
		a.cal.theme.stop() // Release the previous program's appearance waiter.
		if vim == nil || !p.hooks.IsUnlocked() {
			return errors.New("private Vim editor unavailable; no fallback editor was opened")
		}
		result, err := vim(date, a.screen)
		for _, artifact := range result.Recoveries {
			a.trackRecovery(scratchpad.RecoveryReference{Date: date, Path: artifact.Path, Encrypted: true})
		}
		if result.MayHaveLostEdits {
			if a.recoveryWarnings == nil {
				a.recoveryWarnings = make(map[string]string)
			}
			a.recoveryWarnings[date] = date + ": recovered the available text. Your latest edits may be missing."
		}
		// Vim relocks on shutdown (including EOF, signals and Ctrl+Q/Z).
		// Never start another reader after terminal loss or a shutdown request.
		if err != nil || !p.hooks.IsUnlocked() {
			return err
		}
		a.finishVim(date, result)
	}
}

func (a *App) finishVim(date string, result privateedit.Result) {
	switch {
	case result.MayHaveLostEdits:
		a.setPrivacyStatus("Recovered the available text. Your latest edits may be missing.")
	case result.DurabilityUnconfirmed:
		a.setPrivacyStatus("Note written; disk sync unconfirmed. Check storage and recovery.")
	case len(result.Recoveries) != 0:
		a.setPrivacyStatus("Encrypted draft saved. See sp privacy recover --list.")
	case result.Published:
		a.setPrivacyStatus("Private note saved.")
	default:
		a.setPrivacyStatus("No changes saved.")
	}
	// A checkpoint remains published even after a later cancellation. Re-read
	// the store rather than putting the editor's last draft in the notebook.
	if result.Published {
		a.noteChanged(date, "")
	} else {
		a.refreshPublicPage(date)
		a.refreshPrivatePage()
	}
}
