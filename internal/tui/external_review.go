package tui

import (
	"errors"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/scratchpad"
)

// ReviewExternalRecovery requires an explicit caller-supplied path. Discovery
// records alone never cause SP to open an external file or launch an editor.
func (a *App) ReviewExternalRecovery(date, path string) error {
	if a.privacy != nil || a.days.Protected() || !a.external.configured() {
		return errors.New("plaintext recovery requires a plaintext store and an external editor")
	}
	if err := a.external.resolveEditor(); err != nil {
		return err
	}
	a.nb.AddPage(date)
	a.nb.SetCurrentDate(date)
	a.mode, a.canPop, a.nb.canPop = ModeNotebook, false, false
	a.external.drafts[date] = editDoneMsg{date: date, path: path}
	a.trackRecovery(scratchpad.RecoveryReference{Date: date, Path: path})
	a.nb.startEdit(date)
	if a.nb.review == nil {
		return errors.New("could not load current note for recovery review; retained buffer was not changed")
	}
	return nil
}

func prepareReviewedDraft(r *externalDraftReview, choice byte, ed *editor.Editor, track func(scratchpad.RecoveryReference)) (tea.Cmd, error) {
	initial := r.current
	if choice == 'd' {
		if r.readErr != nil {
			return nil, r.readErr
		}
		initial = r.draft
	}
	// Use a fresh editing buffer, leaving the failed one unchanged for recovery.
	return prepareExternalDraft(ed, r.date, r.baseline, initial, track)
}

func (e *externalEdits) updateReview(r *externalDraftReview, key tea.KeyMsg) (*externalDraftReview, tea.Cmd) {
	switch choice := r.choice(key); choice {
	case 'x':
		return nil, nil
	case 'r', 'd':
		cmd, err := prepareReviewedDraft(r, choice, e.editor, e.onRecovery)
		if err != nil {
			r.failure(err.Error())
			return r, nil
		}
		delete(e.drafts, r.date)
		return nil, cmd
	}
	return r, nil
}
