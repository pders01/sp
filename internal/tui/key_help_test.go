package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestKeyHelpIsContextualAndLabelsHalfPageScrolling(t *testing.T) {
	cal := NewCalendar(nil)
	defer cal.Close()
	cal.Update(testKey("?"))
	if strings.Contains(cal.keyHelp.content, "unlock private") || strings.Contains(cal.keyHelp.content, "choose template") {
		t.Fatal("unavailable capabilities appeared in help")
	}
	cal.Update(rawPhysical(tea.KeyEsc))
	cal.templatesAvailable = true
	cal.Update(testKey("y"))
	cal.Update(rawPhysical(tea.KeyF1))
	if !strings.Contains(cal.keyHelp.content, "open selected month") || strings.Contains(cal.keyHelp.content, "edit selected day") || strings.Contains(cal.keyHelp.content, "choose template") {
		t.Fatal("year help describes month-only actions")
	}
	nb := NewNotebook([]string{"2026-01-01"})
	defer nb.Close()
	nb.Update(rawPhysical(tea.KeyF1))
	for _, want := range []string{"half a page", "full page", "g/G", "earlier/later", "no parent view"} {
		if !strings.Contains(nb.keyHelp.content, want) {
			t.Fatalf("notebook help missing %q", want)
		}
	}
}

func TestKeyHelpResizesScrollsAndRetainsFullStatus(t *testing.T) {
	app := workflowApp(t, ModeNotebook, map[string]string{"2026-01-01": strings.Repeat("note\n\n", 60)})
	app.nb.viewport.SetYOffset(5)
	status := strings.Repeat("recovery/path/", 50) + " RECOVERY_END"
	app.nb.theme.SetStatus(status, 0)
	app.Update(rawPhysical(tea.KeyF1))
	if !strings.Contains(app.nb.keyHelp.content, status) {
		t.Fatal("expanded help lost the full status/recovery path")
	}
	for _, size := range layoutSizes {
		app.Update(size)
		assertFrameFits(t, app.View(), size)
	}
	app.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	app.Update(testKey("G"))
	if !strings.Contains(ansi.Strip(app.View()), "RECOVERY_END") || app.nb.keyHelp.viewport.YOffset == 0 {
		t.Fatal("expanded details cannot be reached by scrolling")
	}
	app.Update(rawPhysical(tea.KeyEsc))
	if app.nb.viewport.YOffset != 5 || app.nb.theme.StatusText() != status {
		t.Fatal("help changed reading position or discarded status details")
	}
}

func TestTemplateHelpPreservesSelectionsAndDescribesPendingActions(t *testing.T) {
	app := workflowApp(t, ModeCalendar, map[string]string{"2026-01-01": ""})
	app.SetTemplates([]DayTemplate{{ID: "one", Name: "One"}},
		func(ctx context.Context, _ string, _ []TemplateSelection) (TemplateApplyResult, error) {
			<-ctx.Done()
			return TemplateApplyResult{}, ctx.Err()
		})
	app.Update(testKey("a"))
	app.Update(rawPhysical(tea.KeySpace))
	app.Update(rawPhysical(tea.KeyF1))
	app.Update(rawPhysical(tea.KeyEnter))
	if !app.templateChooser.selected["one"] || app.templateChooser.applying {
		t.Fatal("template help changed selection or started application")
	}
	app.Update(rawPhysical(tea.KeyEsc))
	_, applyCmd := app.Update(rawPhysical(tea.KeyEnter))
	if applyCmd == nil || !app.templateChooser.applying {
		t.Fatal("fixture did not enter pending state")
	}
	app.Update(rawPhysical(tea.KeyF1))
	if app.templateChooser.keyHelp == nil || strings.Contains(app.templateChooser.keyHelp.content, "cancel chooser") {
		t.Fatal("pending help describes a cancellation action that is currently unavailable")
	}
	app.Update(rawPhysical(tea.KeyEsc))
	app.Update(testKey("q")) // Cancel the owned operation; Close waits for it.
}
