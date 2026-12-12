package tui

import (
	"fmt"

	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
)

type editOutcome uint8

const (
	editUnchanged editOutcome = iota
	editSaved
	editCancelled
)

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
