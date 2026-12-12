package tui

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
)

func TestRetainedExternalDraftFollowsDateAcrossViewsAndIsNotOverwritten(t *testing.T) {
	const date = "2026-01-01"
	tmp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	oldPath := filepath.Join(tmp, "sp-original-failed.md")
	const draft = "\tdraft\r\n笔记\n"
	if err := os.WriteFile(oldPath, []byte(draft), 0o600); err != nil {
		t.Fatal(err)
	}
	app := workflowApp(t, ModeCalendar, map[string]string{date: "base"})
	current := "concurrent saved"
	load := func(string) (string, error) { return current, nil }
	save := func(string, string, string) error { return scratchpad.ErrConflict }
	app.SetTemplates([]DayTemplate{{ID: "test", Name: "Test"}}, nil, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
		t.Fatal("comparison launched a template action")
		return TemplateApplyResult{}, nil
	})
	app.external.SetEditor(&editor.Editor{}, save, load)
	app.cal.Update(editDoneMsg{date: date, baseline: editstate.Baseline{Text: "base"}, path: oldPath})
	app.drillToNotebook(date)
	if cmd := app.nb.startEdit(date); cmd != nil || app.nb.review == nil {
		t.Fatal("retained calendar draft was not offered in notebook")
	}
	if app.nb.review.current != current || app.nb.review.draft != draft {
		t.Fatal("comparison did not preserve snapshots")
	}
	app.Update(privacyKey("a"))
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	app.Update(privacyKey("d"))
	if app.templateChooser != nil || app.nb.review == nil {
		t.Fatal("review forwarded an underlying action")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.nb.review != nil || app.IsQuitting() {
		t.Fatal("confirmed draft did not resume editor")
	}
	if data, err := os.ReadFile(oldPath); err != nil || string(data) != draft {
		t.Fatal("resuming changed the retained recovery copy")
	}
	if len(app.recoveries) != 2 {
		t.Fatalf("prepared editor buffer was not tracked: %+v", app.recoveries)
	}
	newPath := app.recoveries[1].Path
	if newPath == oldPath {
		t.Fatal("retry reused the only recovery copy")
	}
	if data, err := os.ReadFile(newPath); err != nil || string(data) != draft {
		t.Fatal("retry opened saved text instead of retained draft")
	}
	var baseline string
	app.external.save = func(_ string, original, _ string) error { baseline = original; return nil }
	app.nb.Update(editDoneMsg{date: date, baseline: editstate.Baseline{Text: current}, path: newPath, cleanup: func() { _ = os.Remove(newPath) }})
	if baseline != current || app.cal.days.Preview(date) != draft || len(app.recoveries) != 1 {
		t.Fatal("reviewed save did not use current baseline or sync views")
	}
}

func TestExplicitExternalRecoveryStartsWithReviewAndRefusesPrivateMode(t *testing.T) {
	const date = "2026-01-01"
	path := filepath.Join(t.TempDir(), "sp-old-session.md")
	if err := os.WriteFile(path, []byte("old session draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := workflowApp(t, ModeCalendar, map[string]string{date: "saved"})
	app.external.SetEditor(&editor.Editor{}, func(string, string, string) error { return nil }, func(string) (string, error) { return "saved", nil })
	if err := app.ReviewExternalRecovery(date, path); err != nil || app.nb.review == nil || app.Mode() != ModeNotebook || app.canPop {
		t.Fatalf("explicit recovery did not start a standalone review: %v", err)
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if data, err := os.ReadFile(path); err != nil || string(data) != "old session draft" {
		t.Fatal("closing initial recovery changed the draft")
	}
	app.SetPrivacy(PrivacyHooks{})
	if err := app.ReviewExternalRecovery(date, path); err == nil {
		t.Fatal("private mode accepted an external recovery path")
	}
}

func TestProtectionDropsExternalReviewButKeepsRecovery(t *testing.T) {
	const date, draft = "2026-01-01", "synthetic retained draft"
	app := workflowApp(t, ModeNotebook, map[string]string{date: "saved"})
	app.external.SetEditor(&editor.Editor{}, func(string, string, string) error {
		return scratchpad.ErrConflict
	}, func(string) (string, error) { return "current", nil })
	msg := workflowEdit(t, date, "saved", draft)
	app.Update(msg)
	app.Update(privacyKey("e"))
	if app.nb.review == nil || app.nb.review.draft != draft {
		t.Fatal("expected a retained plaintext comparison")
	}
	app.SetPrivacy(PrivacyHooks{})
	if app.nb.review != nil || len(app.external.drafts) != 0 || strings.Contains(app.View(), draft) {
		t.Fatal("protected viewer retained a plaintext comparison or baseline")
	}
	var report strings.Builder
	app.ReportRecoveries(&report)
	if data, err := os.ReadFile(msg.path); err != nil || string(data) != draft || !strings.Contains(report.String(), strconv.Quote(msg.path)) {
		t.Fatal("protection lost the retained buffer or its recovery path")
	}
}

func TestMissingExternalDraftCanReloadSavedTextWithoutDeletingReference(t *testing.T) {
	const date = "2026-01-01"
	tmp := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tmp)
	}
	app := workflowApp(t, ModeNotebook, map[string]string{date: "saved"})
	app.external.SetEditor(&editor.Editor{}, func(string, string, string) error { return nil }, func(string) (string, error) { return "saved", nil })
	missing := filepath.Join(tmp, "sp-missing.md")
	app.external.drafts[date] = editDoneMsg{date: date, baseline: editstate.Baseline{Text: "base"}, path: missing}
	app.nb.startEdit(date)
	app.Update(privacyKey("d"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.nb.review == nil {
		t.Fatal("missing draft authorized replacement")
	}
	app.Update(privacyKey("r"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.nb.review != nil || len(app.recoveries) != 1 {
		t.Fatal("saved-text reload failed")
	}
	if data, err := os.ReadFile(app.recoveries[0].Path); err != nil || string(data) != "saved" {
		t.Fatal("reload did not start with saved text")
	}
}

func TestExternalReviewDoesNotTransferDurabilityToAnotherRevision(t *testing.T) {
	const date = "2026-01-01"
	pending := workflowEdit(t, date, "base", "published")
	result := pending.complete(func(string, string, string) error {
		return scratchpad.ErrDurabilityUnconfirmed
	})
	if result.outcome != editstate.SavedUnconfirmed {
		t.Fatal("expected a retained publication")
	}
	for _, current := range []string{"published", "concurrent"} {
		r := reviewExternalDraft(pending, current, 80, 24)
		// Reload/edit saved text, returning from a fresh buffer unchanged.
		next := workflowEdit(t, date, current, current)
		next.baseline = r.baseline
		calls := 0
		result := next.complete(func(_, before, after string) error {
			calls++
			if before != current || after != current {
				t.Fatal("unexpected content in durability retry")
			}
			return nil
		})
		wantRetry := current == "published"
		if result.err != nil || result.outcome.Published() != wantRetry || (calls == 1) != wantRetry {
			t.Fatal("review transferred or lost an earlier durability warning")
		}
		if data, err := os.ReadFile(pending.path); err != nil || string(data) != "published" {
			t.Fatal("review consumed the only recovery copy")
		}
	}
}

func TestExternalDurabilityRetryUsesPublishedBaselineAndActuallySaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sp-buffer.md")
	if err := os.WriteFile(path, []byte("published"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := NewNotebook([]string{"2026-01-01"})
	defer n.Close()
	n.external.save = func(string, string, string) error { return scratchpad.ErrDurabilityUnconfirmed }
	n.Update(editDoneMsg{date: "2026-01-01", baseline: editstate.Baseline{Text: "base"}, path: path})
	pending := n.external.drafts["2026-01-01"]
	if pending.baseline.Text != "published" || !pending.baseline.Unconfirmed {
		t.Fatal("retry kept superseded baseline")
	}
	calls := 0
	result := pending.complete(func(_ string, original, content string) error {
		calls++
		if original != "published" || content != "published" {
			t.Fatal("wrong durability baseline")
		}
		return nil
	})
	if calls != 1 || result.err != nil || !result.outcome.Published() {
		t.Fatal("unchanged retry skipped durability confirmation")
	}
}
