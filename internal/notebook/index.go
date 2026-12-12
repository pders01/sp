// Package notebook owns the viewer's saved-day index. It does not open files,
// hold keys, render Markdown or track navigation through unsaved dates.
package notebook

import "slices"

// PublicPage is safe to inspect without unlocking. Exists distinguishes an
// empty shared-only record from an absent date.
type PublicPage struct {
	Exists     bool
	HasPrivate bool
	Shared     string
}

// PlaintextPage carries both areas of one revision. The index never stores
// template history or accepts these snapshots after protection.
type PlaintextPage struct {
	PublicPage
	Text    string
	Applied []string
}

// Day is a snapshot, not an editable document. A public inspection and a
// personal load can fail independently. Neither failure means "no note".
type Day struct {
	PublicPage
	SharedError   string
	PersonalError string
}

func (d Day) PreviewError() string {
	if d.SharedError != "" {
		return d.SharedError
	}
	return d.PersonalError
}

// Index belongs to one viewer. Only plaintext stores can populate personal.
// Decrypted documents belong exclusively to the active reader or writer.
type Index struct {
	days     map[string]Day
	personal map[string]string
}

// New seeds known saved dates. Until inspected, assume a personal note may
// exist, including when its text is empty.
func New(dates []string) *Index {
	x := &Index{days: make(map[string]Day, len(dates)), personal: make(map[string]string)}
	for _, date := range dates {
		x.days[date] = Day{PublicPage: PublicPage{Exists: true, HasPrivate: true}}
	}
	return x
}

// Protect permanently disables plaintext storage. Never reinterpret the old
// personal map as shared content, even when no inspector is available.
func (x *Index) Protect() {
	x.personal = nil
}

func (x *Index) Protected() bool { return x.personal == nil }

func (x *Index) Day(date string) Day { return x.days[date] }

// Dates returns an owned, newest-first snapshot for the reader. Its navigation
// list can subsequently include explicitly visited, not-yet-persisted dates.
func (x *Index) Dates() []string {
	dates := make([]string, 0, len(x.days))
	for date, day := range x.days {
		if day.Exists {
			dates = append(dates, date)
		}
	}
	slices.Sort(dates)
	slices.Reverse(dates)
	return dates
}

// Inspect replaces the public snapshot, including fresh absences. A failed
// read invalidates shared text, not the last known presence or personal data.
func (x *Index) Inspect(date string, page PublicPage, err error) {
	d := x.days[date]
	if err != nil {
		d.Shared, d.SharedError = "", err.Error()
		x.days[date] = d
		return
	}
	page.Exists = page.Exists || page.HasPrivate || page.Shared != ""
	if !page.HasPrivate {
		delete(x.personal, date)
		d.PersonalError = ""
	}
	if !page.Exists {
		delete(x.days, date)
		return
	}
	d.PublicPage, d.SharedError = page, ""
	x.days[date] = d
}

// Published records presence without accepting any private text. Publication
// is sufficient, even when directory sync still needs confirmation.
func (x *Index) Published(date string) {
	d := x.days[date]
	d.Exists, d.HasPrivate, d.PersonalError = true, true, ""
	x.days[date] = d
}

// PersonalFailure deliberately does not retain private diagnostics in the
// public index. The active reader can show the full error separately.
func (x *Index) PersonalFailure(date string) {
	d := x.days[date]
	d.PersonalError = "personal note unavailable"
	delete(x.personal, date)
	x.days[date] = d
}

// ReplacePlaintext handles a complete read, including a concurrent deletion
// or a shared-only record. Neither should create a personal document.
func (x *Index) ReplacePlaintext(date string, page PlaintextPage) {
	if x.Protected() {
		return
	}
	x.Inspect(date, page.PublicPage, nil)
	if page.HasPrivate {
		x.SetPlaintext(date, page.Text)
	}
}

func (x *Index) SetPlaintext(date, text string) {
	if x.Protected() {
		return
	}
	x.Published(date)
	x.personal[date] = text
}

func (x *Index) Plaintext(date string) string { return x.personal[date] }

// NeedsPlaintext distinguishes a newly discovered personal note (or a failed
// read) from a saved empty document. A public inspection never reads the body.
func (x *Index) NeedsPlaintext(date string) bool {
	_, loaded := x.personal[date]
	return !x.Protected() && x.days[date].HasPrivate && !loaded
}

// Preview derives the calendar projection instead of keeping a second copy.
// Shared text is never a fallback for an editable personal document.
func (x *Index) Preview(date string) string {
	d := x.days[date]
	if d.PreviewError() != "" {
		return ""
	}
	if body := x.personal[date]; body != "" {
		return body
	}
	return d.Shared
}
