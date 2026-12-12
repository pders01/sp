package app

import (
	"errors"
	"fmt"

	"github.com/pders01/sp/internal/notebook"
	"github.com/pders01/sp/internal/scratchpad"
)

func publicPage(shared scratchpad.SharedPage) notebook.PublicPage {
	return notebook.PublicPage{Exists: shared.Exists, HasPrivate: shared.HasPrivate, Shared: shared.Content}
}

func makeSharedInspector(mgr *scratchpad.Manager) func(string) (notebook.PublicPage, error) {
	return func(date string) (notebook.PublicPage, error) {
		shared, err := mgr.ReadShared(date)
		if err != nil {
			return notebook.PublicPage{}, err
		}
		return publicPage(*shared), nil
	}
}

func makePlaintextLoader(mgr *scratchpad.Manager) func(string) (notebook.PlaintextPage, error) {
	return func(date string) (notebook.PlaintextPage, error) {
		note, err := mgr.GetByDate(date)
		if err != nil {
			return notebook.PlaintextPage{}, err
		}
		shared := note.SharedSnapshot()
		if shared.HasPrivate && !shared.Legacy {
			// Never project an encrypted revision into a plaintext viewer,
			// even if the manager happens to have an unlocked key.
			return notebook.PlaintextPage{}, scratchpad.ErrPrivacyPolicyChanged
		}
		return notebook.PlaintextPage{
			PublicPage: publicPage(shared), Text: note.Content, Applied: note.AppliedTemplates,
		}, nil
	}
}

// LoadArchive builds one saved-day snapshot. Never open personal documents
// for protected archive previews, even when the session is unlocked.
func LoadArchive(mgr *scratchpad.Manager) (*notebook.Index, map[string][]string, error) {
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return nil, nil, err
	}
	dates, err := mgr.ListDates()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list dates: %w", err)
	}
	days := notebook.New(dates)
	applied := make(map[string][]string)
	if private {
		days.Protect()
		inspect := makeSharedInspector(mgr)
		for _, date := range dates {
			page, inspectErr := inspect(date)
			if inspectErr != nil {
				return nil, nil, fmt.Errorf("failed to load shared page %s: %w", date, inspectErr)
			}
			days.Inspect(date, page, nil)
		}
		return days, applied, nil
	}
	load := makePlaintextLoader(mgr)
	for _, date := range dates {
		page, loadErr := load(date)
		if loadErr != nil {
			if errors.Is(loadErr, scratchpad.ErrPrivacyPolicyChanged) {
				return nil, nil, loadErr
			}
			// A diagnostic is neither preview Markdown nor an editor baseline.
			days.PersonalFailure(date)
			days.Inspect(date, notebook.PublicPage{}, loadErr)
			continue
		}
		days.ReplacePlaintext(date, page)
		if len(page.Applied) != 0 {
			applied[date] = page.Applied
		}
	}
	return days, applied, nil
}
