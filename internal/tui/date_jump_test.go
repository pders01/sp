package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func jumpToDate(t *testing.T, app *App, date string) {
	t.Helper()
	app.Update(testKey("d"))
	if app.dateJump == nil {
		t.Fatal("date prompt did not open")
	}
	app.Update(testPasteMsg(date))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

func TestDateJumpRejectedTransportCannotSubmitPriorDate(t *testing.T) {
	app := workflowApp(t, ModeCalendar, map[string]string{"2026-01-01": "saved"})
	before := app.cal.CursorDate()
	runTerminalBytes(t, app, "d"+bracket("2024-02-29")+bracket("\xff")+"\r", 1)
	if app.dateJump == nil || !app.dateJump.rejected || app.cal.CursorDate() != before {
		t.Fatal("Enter after a malformed paste submitted the older date")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	app.Update(testPasteMsg("2024-02-29"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.dateJump != nil || app.cal.CursorDate() != "2024-02-29" {
		t.Fatal("clearing rejected input did not restore date entry")
	}
}

func TestDateJumpRejectsInvalidAndNoncanonicalInputWithoutNavigation(t *testing.T) {
	for _, value := range []string{"2025-02-29", "2026-02-30", "2026-2-03", "2026/02/03", " 2026-02-03", "2026-02-03\n", "２０２６-02-03", "enter", "q", strings.Repeat("1", 100000)} {
		app := workflowApp(t, ModeCalendar, map[string]string{"2026-01-01": "saved"})
		before := app.cal.CursorDate()
		jumpToDate(t, app, value)
		if app.dateJump == nil || app.dateJump.err == "" || app.cal.CursorDate() != before || app.IsQuitting() || len(app.days.Dates()) != 1 {
			t.Fatalf("invalid date %q changed state or lacked feedback", value[:min(len(value), 40)])
		}
	}
}

func TestDateJumpCalendarSelectsExactDateAndResetsPeriodPreference(t *testing.T) {
	app := workflowApp(t, ModeCalendar, nil)
	app.cal.SetCursor("2026-01-31")
	app.cal.preferredDay = 31
	app.Update(testKey("y"))
	jumpToDate(t, app, "2024-02-29")
	if app.dateJump != nil || app.Mode() != ModeCalendar || app.cal.CursorDate() != "2024-02-29" || app.cal.view != ViewMonth || app.cal.preferredDay != 0 || len(app.days.Dates()) != 0 || len(app.nb.pages) != 0 {
		t.Fatal("calendar jump did not focus exact date or manufactured an entry")
	}
}

func TestDateJumpNotebookRestoresPositionAndAllowsUnsavedDates(t *testing.T) {
	const first, second = "2026-02-02", "2026-02-01"
	app := workflowApp(t, ModeNotebook, map[string]string{first: strings.Repeat("first\n\n", 120), second: strings.Repeat("second\n\n", 120)})
	app.nb.viewport.SetYOffset(12)
	jumpToDate(t, app, second)
	app.nb.viewport.SetYOffset(22)
	jumpToDate(t, app, first)
	if app.nb.viewport.YOffset != 12 {
		t.Fatal("date jump lost the first page's reading position")
	}
	jumpToDate(t, app, second)
	if app.nb.viewport.YOffset != 22 {
		t.Fatal("date jump lost the second page's reading position")
	}
	jumpToDate(t, app, "2099-12-31")
	if app.nb.GetCurrentPage() != "2099-12-31" || app.cal.HasData("2099-12-31") || app.IsQuitting() {
		t.Fatal("unsaved date could not be selected or appeared saved")
	}
}

func TestDatePromptOwnsActionsAndRequiresPhysicalConfirmation(t *testing.T) {
	app := workflowApp(t, ModeNotebook, map[string]string{"2026-01-01": "saved"})
	app.SetTemplates([]DayTemplate{{ID: "one", Name: "One"}}, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
		t.Fatal("date prompt applied a template")
		return TemplateApplyResult{}, nil
	})
	got := recordEditDate(app.external)
	app.Update(testKey("d"))
	for _, text := range []string{"a", "e", "u", "q", "ctrl+c", "enter"} {
		app.Update(testKey(text))
	}
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if app.dateJump == nil || app.templateChooser != nil || app.IsQuitting() || *got != "" {
		t.Fatal("date prompt forwarded an underlying action")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	app.Update(testPasteMsg("2024-02-29"))
	app.Update(testPasteMsg("\n"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.dateJump == nil || app.dateJump.input.text != "2024-02-29" {
		t.Fatal("rejected paste authorized an older candidate")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyF1})
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app.Update(testPasteMsg("2026-01-01"))
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.dateJump == nil || app.dateJump.input.text != "2024-02-29" {
		t.Fatal("help forwarded Enter/paste or discarded input")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	app.Update(testPasteMsg("2024-02-29"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.dateJump != nil || app.nb.GetCurrentPage() != "2024-02-29" {
		t.Fatal("valid deliberate submission did not navigate")
	}
}

func TestDatePromptEditingResizeAndCancelPreserveUnderlyingPosition(t *testing.T) {
	app := workflowApp(t, ModeNotebook, map[string]string{"2026-01-01": strings.Repeat("line\n\n", 120)})
	app.nb.viewport.SetYOffset(15)
	app.Update(testKey("d"))
	app.Update(testPasteMsg("2024-02-28"))
	app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	app.Update(testKey("9"))
	for _, size := range layoutSizes {
		app.Update(size)
		assertFrameFits(t, app.View(), size)
		if app.dateJump.input.text != "2024-02-29" {
			t.Fatal("resize changed entered date")
		}
	}
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if app.dateJump != nil || app.IsQuitting() || app.nb.GetCurrentPage() != "2026-01-01" || app.nb.viewport.YOffset != 15 {
		t.Fatal("cancel changed view/position or quit the app")
	}
}

func TestDateJumpDoesNotStealTemplateOrRecoveryReviewKeys(t *testing.T) {
	app := workflowApp(t, ModeNotebook, map[string]string{"2026-01-01": "saved"})
	app.SetTemplates([]DayTemplate{{ID: "one", Name: "One"}}, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
		return TemplateApplyResult{}, nil
	})
	app.Update(testKey("a"))
	app.Update(testKey("d"))
	if app.dateJump != nil || app.templateChooser == nil {
		t.Fatal("date shortcut stole a chooser key")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	app.nb.review = &externalDraftReview{draftReview: newDraftReview("2026-01-01", "saved", "draft", 80, 24)}
	app.Update(testKey("d"))
	if app.dateJump != nil || app.nb.review.selected != 'd' {
		t.Fatal("date shortcut stole a recovery selection")
	}
}

func TestDateJumpCancelPreservesYearLayer(t *testing.T) {
	app := newTestApp(ModeCalendar)
	defer app.Close()
	app.Update(testKey("y"))
	app.Update(testKey("d"))
	app.Update(tea.KeyMsg{Type: tea.KeyF1})
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.dateJump == nil || app.dateJump.keyHelp != nil || app.cal.view != ViewYear {
		t.Fatal("help Escape closed the date prompt or year layer")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.dateJump != nil || app.cal.view != ViewYear || app.IsQuitting() {
		t.Fatal("date cancellation navigated out of year view")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.cal.view != ViewMonth || app.IsQuitting() {
		t.Fatal("year back navigation failed after date cancellation")
	}
}

func TestDateJumpOpensAndCancelsWithoutChangingView(t *testing.T) {
	for _, mode := range []AppMode{ModeCalendar, ModeNotebook} {
		app := workflowApp(t, mode, map[string]string{"2026-02-14": "saved"})
		before := app.selectedDate()
		app.Update(testKey("d"))
		if !strings.Contains(app.View(), "Jump to date") {
			t.Fatal("viewer has no direct date prompt")
		}
		app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.selectedDate() != before || app.Mode() != mode || app.IsQuitting() {
			t.Fatal("cancelling date prompt changed navigation")
		}
	}
}
