package app

import (
	"errors"

	"github.com/pders01/sp/internal/notebook"
	"github.com/pders01/sp/internal/scratchpad"
)

func loadDay(mgr *scratchpad.Manager, date string) notebook.Day {
	page, err := mgr.GetByDate(date)
	if err != nil {
		message := "invalid or unreadable scratchpad"
		if errors.Is(err, scratchpad.ErrLegacy) || errors.Is(err, scratchpad.ErrEncrypted) {
			message = err.Error()
		}
		return notebook.Day{Exists: true, LoadError: message}
	}
	return notebook.Day{Exists: page.Exists(), Text: page.Content, Applied: page.AppliedTemplates}
}
