package notebook

import (
	"slices"
	"testing"
)

func TestIndexTracksEmptyMissingAndUnavailablePages(t *testing.T) {
	x := New([]string{"2026-03-01"})
	x.SetPlaintext("2026-03-02", "")
	x.Replace("2026-03-03", Day{Exists: true, LoadError: "unavailable"})
	if !slices.Equal(x.Dates(), []string{"2026-03-03", "2026-03-02", "2026-03-01"}) {
		t.Fatal(x.Dates())
	}
	x.Replace("2026-03-02", Day{})
	x.SetPlaintext("2026-03-03", "reloaded")
	if x.Day("2026-03-02").Exists || x.Day("2026-03-03").LoadError != "" {
		t.Fatal(x.Dates())
	}
}
