// Package editstate shares publication and recovery rules across editors.
// Callers own authorization, draft storage, synchronization, retries and release.
package editstate

import (
	"errors"

	"github.com/pders01/sp/internal/scratchpad"
)

// Baseline contains potentially private text. Never include it in diagnostics.
// Unconfirmed belongs to this exact published text, not to subsequent edits.
type Baseline struct {
	Text        string
	Unconfirmed bool
}

// Pending means an explicit save must write, or cancellation must preserve
// the draft. An unchanged retry can still be necessary after publication.
func (b Baseline) Pending(draft string) bool {
	return b.Unconfirmed || draft != b.Text
}

// Reviewed adopts an explicitly reviewed replacement baseline. Seeing the
// same bytes on disk does not confirm their durability; seeing different bytes
// does not authorize rewriting them just to retry an earlier directory sync.
func (b Baseline) Reviewed(current string) Baseline {
	return Baseline{Text: current, Unconfirmed: b.Unconfirmed && current == b.Text}
}

// Outcome describes one attempt, not the history of the editor session.
type Outcome uint8

const (
	Unchanged Outcome = iota
	Rejected
	Conflict
	Saved
	SavedUnconfirmed
)

func (o Outcome) Published() bool { return o == Saved || o == SavedUnconfirmed }

// Save calls the owner's checked publisher at most once. Only a store receipt
// advances the baseline. In particular, a failed retry must not erase the
// uncertainty of an earlier publication. A non-nil error always needs handling,
// even when Published is true.
func (b *Baseline) Save(draft string, publish func(original, content string) error) (Outcome, error) {
	if !b.Pending(draft) {
		return Unchanged, nil
	}
	if publish == nil {
		return Rejected, errors.New("saving is unavailable")
	}
	err := publish(b.Text, draft)
	switch {
	case err == nil:
		*b = Baseline{Text: draft}
		return Saved, nil
	case errors.Is(err, scratchpad.ErrDurabilityUnconfirmed):
		*b = Baseline{Text: draft, Unconfirmed: true}
		return SavedUnconfirmed, err
	case errors.Is(err, scratchpad.ErrConflict):
		return Conflict, err
	default:
		return Rejected, err
	}
}

var ErrRecoveryReceipt = errors.New("recovery returned no artifact path")

// Receipt is independent of the daily note's publication. A path can be
// reportable even when the editor must remain open for another attempt.
type Receipt struct {
	Path    string
	Durable bool
}

// Recovery validates the result of an encrypted sealer. A nil error without
// a publication path must never authorize releasing the only known draft.
func Recovery(path string, err error) (Receipt, error) {
	if path == "" && err == nil {
		err = ErrRecoveryReceipt
	}
	return Receipt{Path: path, Durable: err == nil}, err
}
