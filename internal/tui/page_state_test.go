package tui

import (
	"strings"
	"testing"
)

func TestCalendarDistinguishesEmptySavedPageFromMissingDate(t *testing.T) {
	app := workflowApp(t, ModeCalendar, map[string]string{"2024-01-01": ""})
	app.cal.SetCursor("2024-01-01")
	if view := app.View(); !strings.Contains(view, "Entry is empty.") || strings.Contains(view, "No entry for this day") {
		t.Fatal("empty saved page was described as absent")
	}
	app.cal.SetCursor("2024-01-02")
	if view := app.View(); !strings.Contains(view, "No entry for this day") || strings.Contains(view, "Entry is empty.") {
		t.Fatal("missing date was described as a saved empty page")
	}
}
