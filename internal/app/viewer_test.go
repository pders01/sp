package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

func TestViewerDefersEditorAndTemplateDependencies(t *testing.T) {
	mgr, err := scratchpad.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Templates.Items = []config.TemplateConfig{{Name: "Untrusted", Command: []string{"must-not-run"}}}
	t.Setenv("EDITOR", "synthetic-editor-not-available")
	var report bytes.Buffer
	options := ViewerOptions{Mode: tui.ModeCalendar, Notices: []string{"configuration notice"}}
	err = RunViewer(mgr, cfg, options, &report, func(view *tui.App) error {
		view.Update(tea.WindowSizeMsg{Width: 130, Height: 45})
		if view.Mode() != tui.ModeCalendar || !strings.Contains(view.View(), "configuration notice") {
			t.Fatal("startup lost the requested mode or notices")
		}
		for key, want := range map[rune]string{'e': "Editor unavailable", 'a': "Templates unavailable"} {
			view.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if view.IsQuitting() || !strings.Contains(view.View(), want) {
				t.Fatalf("missing dependency failed outside its action: %c", key)
			}
		}
		return nil
	})
	if err != nil || report.Len() != 0 {
		t.Fatalf("read-only startup or shutdown failed: %v", err)
	}
}

func TestViewerExplicitRecoveryReportsAfterReturn(t *testing.T) {
	mgr, err := scratchpad.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sp-retained.md")
	if err = os.WriteFile(path, []byte("retained synthetic text"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Only resolve an executable. Review does not authorize launching it.
	t.Setenv("EDITOR", strconv.Quote(os.Args[0]))
	var report bytes.Buffer
	ref := scratchpad.RecoveryReference{Date: "2026-03-01", Path: path}
	err = RunViewer(mgr, config.Default(), ViewerOptions{Recovery: &ref}, &report, func(view *tui.App) error {
		view.Update(tea.WindowSizeMsg{Width: 130, Height: 45})
		if view.Mode() != tui.ModeNotebook || !strings.Contains(view.View(), "retained synthetic text") || report.Len() != 0 {
			t.Fatal("recovery did not open a standalone review before reporting")
		}
		view.Update(tea.KeyMsg{Type: tea.KeyEsc})
		return nil
	})
	if err != nil || !strings.Contains(report.String(), strconv.Quote(path)) || strings.Contains(report.String(), "retained synthetic text") {
		t.Fatalf("recovery reporting failed: %v", err)
	}
	if data, readErr := os.ReadFile(path); readErr != nil || string(data) != "retained synthetic text" {
		t.Fatal("closing the viewer consumed the original buffer")
	}
}
