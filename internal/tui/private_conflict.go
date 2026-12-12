package tui

func (e *privateEditor) openConflictReview() {
	if e.load == nil {
		e.setNotice(writerMessage, "Conflict review is unavailable; keep the draft or leave with encrypted recovery, then reopen the saved note.")
		return
	}
	current, err := e.load(e.date)
	if err != nil {
		e.setNotice(writerMessage, "Cannot load current note for review: "+err.Error()+"; draft retained in this editor.")
		return
	}
	probe := newPrivateInput()
	probe.validateDraft = e.input.validateDraft
	probe.SetValue(current)
	if probe.err != "" {
		e.setNotice(writerMessage, "Cannot reload current note: "+probe.err+" Draft retained in this editor.")
		return
	}
	e.review = newDraftReview(e.date, current, e.input.Value(), e.width, e.height)
}
