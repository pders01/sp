package tui

import (
	"errors"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/terminal"
)

func (n *Notebook) editLabel() string {
	if _, pending := n.external.drafts[n.GetCurrentPage()]; pending {
		return "review/retry"
	}
	return "edit"
}

func (c *Calendar) editLabel() string {
	if _, pending := c.external.drafts[c.CursorDate()]; pending {
		return "review/retry"
	}
	return "edit"
}

type externalDraftReview struct {
	*draftReview
	draft    string
	baseline editstate.Baseline
	readErr  error
}

func reviewExternalDraft(msg editDoneMsg, current string, width, height int) *externalDraftReview {
	draft, err := editor.ReadEdited(msg.path)
	r := newDraftReview(msg.date, current, draft, width, height)
	if err != nil {
		r.failure("Retained draft is unavailable; replacement is disabled: " + err.Error())
	}
	return &externalDraftReview{draftReview: r, draft: draft, baseline: msg.baseline.Reviewed(current), readErr: err}
}

func prepareExternalDraft(ed *editor.Editor, date string, baseline editstate.Baseline, initial string, track func(scratchpad.RecoveryReference)) (tea.Cmd, error) {
	if ed == nil {
		return nil, errors.New("external editor is unavailable")
	}
	cmd, path, cleanup, err := ed.Prepare(initial)
	if err != nil {
		return nil, err
	}
	if track != nil {
		track(scratchpad.RecoveryReference{Date: date, Path: path})
	}
	return terminal.ExecProcess(cmd, os.Stdin, func(execErr error) tea.Msg {
		return editDoneMsg{date: date, baseline: baseline, path: path, cleanup: cleanup, err: execErr}
	}), nil
}
