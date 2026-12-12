package tui

import (
	"fmt"

	"github.com/pders01/sp/internal/notebook"
)

// The app coordinates reads and publication. The index owns saved facts;
// the notebook owns selection, offsets and the active personal document.

// PublicPage contains no personal document, even in an unlocked session.
type PublicPage = notebook.PublicPage

// noteChanged is called only after publication, including uncertain durability.
func (a *App) noteChanged(date, content string) {
	if a.privacy == nil {
		a.nb.SetPageContent(date, content)
		return
	}
	a.nb.AddPage(date)
	a.days.Published(date)
	a.refreshPublicPage(date)
	if a.mode == ModeNotebook && a.nb.GetCurrentPage() == date {
		a.refreshPrivatePage()
	}
}

// A shared-only date already has a record, but loading an empty editor on it
// does not publish an empty personal note.
func (a *App) noteLoaded(date, content string) {
	if a.privacy == nil && (a.days.Day(date).HasPrivate || content != "") {
		a.nb.SetPageContent(date, content)
	}
}

// SetPlaintextSource keeps public navigation independent of personal reads.
func (a *App) SetPlaintextSource(inspect func(string) (PublicPage, error), load func(string) (notebook.PlaintextPage, error)) {
	if !a.days.Protected() {
		a.nb.inspectShared, a.loadPlaintext = inspect, load
	}
}

// A public inspection can discover a new personal note or a previously
// unreadable one. Only the personal reader may request its missing body.
func (a *App) refreshReader() {
	if a.privacy != nil {
		a.refreshPrivatePage()
		return
	}
	date := a.nb.GetCurrentPage()
	if date == "" || !a.days.NeedsPlaintext(date) || a.loadPlaintext == nil {
		return
	}
	page, err := a.loadPlaintext(date)
	if err != nil {
		a.days.PersonalFailure(date)
	} else {
		a.days.ReplacePlaintext(date, page)
		a.setApplied(date, page.Applied)
	}
	a.nb.updateViewportContent()
}

func (a *App) refreshPublicPage(date string) {
	if a.nb.inspectShared == nil || date == "" {
		return
	}
	known := a.days.Day(date).Exists
	page, err := a.nb.inspectShared(date)
	a.days.Inspect(date, page, err)
	day := a.days.Day(date)
	if err == nil && !day.HasPrivate {
		delete(a.appliedTemplates, date)
	}
	if !known && day.Exists {
		a.nb.AddPage(date)
	}
	if date == a.nb.GetCurrentPage() {
		if !day.HasPrivate {
			a.nb.document = readerDocument{}
		}
		a.nb.updateViewportContent()
	}
}

func (a *App) privateLoadFailed(date string, err error) {
	a.days.PersonalFailure(date)
	if a.nb.GetCurrentPage() == date {
		a.nb.document = readerDocument{date: date, loadError: err.Error()}
		a.nb.updateViewportContent()
	}
	a.setPrivacyStatus(fmt.Sprintf("load: %v", err))
}

func (a *App) refreshPrivatePage() {
	if a.privacy == nil || a.mode != ModeNotebook || a.nb.sharedActive() || a.privacy.hooks.Load == nil {
		return
	}
	date := a.nb.GetCurrentPage()
	if date == "" {
		return
	}
	page, err := a.privacy.hooks.Load(date)
	if err != nil {
		// Never leave the previously decrypted page visible after a load error.
		a.privateLoadFailed(date, err)
		return
	}
	a.showPrivatePage(date, page)
}

// The active reader owns decrypted text, not another shared-content cache.
// When there is an inspector its result (including absence or failure) wins.
func (a *App) showPrivatePage(date string, page PrivatePage) {
	page.HasPrivate = page.HasPrivate || page.Private != ""
	if a.nb.inspectShared == nil {
		a.days.Inspect(date, PublicPage{HasPrivate: page.HasPrivate, Shared: page.Shared}, nil)
	}
	if page.HasPrivate {
		a.days.Published(date)
	}
	a.nb.document = readerDocument{}
	if !page.Locked {
		a.nb.document = readerDocument{date: date, text: page.Private, loadError: page.LoadError}
		a.setApplied(date, page.Applied)
	}
	a.nb.updateViewportContent()
}
