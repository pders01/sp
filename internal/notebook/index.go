// Package notebook owns the viewer's saved-day index.
package notebook

import "slices"

type Day struct {
	Exists    bool
	Text      string
	LoadError string
	Applied   []string
}

type Index struct{ days map[string]Day }

func New(dates []string) *Index {
	x := &Index{days: make(map[string]Day, len(dates))}
	for _, date := range dates {
		x.days[date] = Day{Exists: true}
	}
	return x
}

func (x *Index) Day(date string) Day { return x.days[date] }
func (x *Index) Replace(date string, day Day) {
	if !day.Exists && day.LoadError == "" {
		delete(x.days, date)
		return
	}
	x.days[date] = day
}
func (x *Index) SetPlaintext(date, text string) {
	day := x.Day(date)
	day.Exists, day.Text, day.LoadError = true, text, ""
	x.Replace(date, day)
}
func (x *Index) Plaintext(date string) string { return x.days[date].Text }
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
