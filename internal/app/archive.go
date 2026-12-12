package app

import (
	"errors"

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

// Archive groups the initial day index with session metadata from the same
// inspection. No separate privacy status scan is needed to warn the user.
type Archive struct {
	Days                *notebook.Index
	Applied             map[string][]string
	IncompleteMigration bool
}

func LoadArchive(mgr *scratchpad.Manager) (*Archive, error) {
	snapshot, err := mgr.ReadArchive()
	if err != nil {
		return nil, err
	}
	dates := make([]string, len(snapshot.Days))
	for i, day := range snapshot.Days {
		dates[i] = day.Shared.Date
	}
	days := notebook.New(dates)
	if snapshot.Protected {
		days.Protect()
	}
	applied := make(map[string][]string)
	for _, day := range snapshot.Days {
		date := day.Shared.Date
		switch {
		case day.Unavailable:
			days.PersonalFailure(date)
			days.Inspect(date, notebook.PublicPage{}, errors.New("invalid scratchpad"))
		case snapshot.Protected:
			days.Inspect(date, publicPage(day.Shared), nil)
		default:
			days.ReplacePlaintext(date, notebook.PlaintextPage{
				PublicPage: publicPage(day.Shared), Text: day.Plaintext,
			})
			if len(day.AppliedTemplates) != 0 {
				applied[date] = day.AppliedTemplates
			}
		}
	}
	return &Archive{Days: days, Applied: applied, IncompleteMigration: snapshot.IncompleteMigration}, nil
}
