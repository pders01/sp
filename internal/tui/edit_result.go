package tui

import (
	"fmt"

	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
)

// Saver persists an edited scratchpad after checking the text originally handed
// to the editor. Returning an error keeps the buffer and does not exit the view.
type Saver func(date, original, content string) error

func (s Saver) forDate(date string) func(string, string) error {
	if s == nil {
		return nil
	}
	return func(original, content string) error { return s(date, original, content) }
}

// editDoneMsg is dispatched after tea.ExecProcess has handed control
// back from the external editor.
type editDoneMsg struct {
	date     string
	baseline editstate.Baseline
	path     string
	cleanup  func()
	err      error
}

// externalEditResult distinguishes publication from confirmation of durability.
// A published replacement must refresh views even when its buffer is retained.
type externalEditResult struct {
	outcome editstate.Outcome
	status  string
	err     error
}

func (msg *editDoneMsg) complete(save Saver) externalEditResult {
	fail := func(outcome editstate.Outcome, stage string, err error) externalEditResult {
		status := fmt.Sprintf("%s: %v", stage, err)
		if msg.path != "" {
			status += "; buffer path: " + msg.path
		}
		return externalEditResult{outcome: outcome, status: status, err: err}
	}
	if msg.err != nil {
		return fail(editstate.Rejected, "editor", msg.err)
	}
	content, err := editor.ReadEdited(msg.path)
	if err != nil {
		return fail(editstate.Rejected, "read", err)
	}
	outcome, err := msg.baseline.Save(content, save.forDate(msg.date))
	if err != nil {
		stage := "save"
		if outcome.Published() {
			stage = "Saved, but durability is unconfirmed"
		}
		return fail(outcome, stage, err)
	}
	result := externalEditResult{outcome: outcome, status: "No changes."}
	if outcome.Published() {
		result.status = "Saved"
	}
	if msg.cleanup != nil {
		msg.cleanup()
	}
	return result
}
