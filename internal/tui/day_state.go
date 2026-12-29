package tui

import "github.com/pders01/sp/internal/notebook"

func (a *App) SetPageSource(load func(string) notebook.Day) { a.loadPage = load }

func (a *App) noteChanged(date, content string) { a.nb.SetPageContent(date, content) }
func (a *App) noteLoaded(date, content string) {
	if a.days.Day(date).Exists || content != "" {
		a.nb.SetPageContent(date, content)
	}
}

// Refresh on selection so agent appends are visible without restarting.
func (a *App) refreshPage(date string) {
	if date == "" || a.loadPage == nil {
		return
	}
	day := a.loadPage(date)
	a.days.Replace(date, day)
	a.setApplied(date, day.Applied)
	if day.Exists {
		a.nb.AddPage(date)
	}
	if date == a.nb.GetCurrentPage() {
		a.nb.updateViewportContent()
	}
}
