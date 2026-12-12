package tui

import "fmt"

// The last notice is independent of persistent facts such as a conflict
// or an unconfirmed publication. A diagnostic may contain arbitrary text.
type writerNoticeKind uint8

const (
	writerMessage writerNoticeKind = iota
	writerSaveFailed
	writerRecoveryFailed
	writerRecoveryReview
	writerReloaded
)

func (e *privateEditor) setNotice(kind writerNoticeKind, detail string) {
	e.noticeKind, e.status = kind, detail
}

// A failed save can still publish a new baseline. Recovery is a separate
// operation whose failure needs to remain visible even after publication.
func (e *privateEditor) recordSaveFailure(err error, path string, recoveryErr error) {
	kind := writerSaveFailed
	detail := fmt.Sprintf("Save failed: %v", err)
	if e.published {
		kind = writerMessage // The unconfirmed baseline owns the warning.
		detail = fmt.Sprintf("Saved, but durability is unconfirmed: %v", err)
	}
	if recoveryErr == nil {
		detail += "; encrypted recovery: " + path
	} else {
		kind = writerRecoveryFailed
		detail += fmt.Sprintf("; %v. Keep this editor open.", privateRecoveryError(path, recoveryErr))
	}
	if e.conflicted {
		detail += "; F2: compare/reload before retrying"
	}
	e.setNotice(kind, detail)
}
