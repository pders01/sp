package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func privacyKey(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestRenderPrivatePageOmitsEmptySharedSection(t *testing.T) {
	for _, private := range []struct {
		name string
		page PrivatePage
		want string
	}{
		{"unlocked", PrivatePage{Private: "private text"}, "private text"},
		{"locked", PrivatePage{Locked: true, HasPrivate: true}, "Note locked. Press u to unlock."},
		{"empty", PrivatePage{HasPrivate: true}, "This note is empty"},
	} {
		for _, shared := range []struct {
			name    string
			content string
		}{
			{"absent", ""},
			{"whitespace", " \t\r\n"},
			{"present", "### Updates\n\n- shared contribution\n"},
		} {
			t.Run(private.name+"/"+shared.name, func(t *testing.T) {
				page := private.page
				page.Shared = shared.content
				n := NewNotebook(nil)
				defer n.Close()
				n.privacyEnabled = true
				got := ansi.Strip(n.renderPrivateAreas(page))
				if !strings.Contains(got, private.want) {
					t.Fatalf("private area = %q, want %q", got, private.want)
				}
				if strings.Contains(got, "Agent contributions") || strings.Contains(got, "shared contribution") {
					t.Fatal("primary note renderer mixed in the secondary shared document")
				}
			})
		}
	}
}

func TestPrivacyNotebookOmitsEmptySharedSection(t *testing.T) {
	app := newTestApp(ModeNotebook)
	defer app.Close()
	app.SetPrivacy(PrivacyHooks{Load: func(string) (PrivatePage, error) {
		return PrivatePage{Private: "private text"}, nil
	}})
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	view := app.View()
	if !strings.Contains(view, "private text") {
		t.Fatal("notebook did not display private content")
	}
	if strings.Contains(view, "Agent contributions") || strings.Contains(view, "No shared contributions") {
		t.Fatal("notebook displayed an empty agent section")
	}
}

func TestPrivacyCalendarDoesNotLoadPrivateArchive(t *testing.T) {
	app := newTestApp(ModeCalendar)
	defer app.Close()
	calls := 0
	app.SetPrivacy(PrivacyHooks{Load: func(string) (PrivatePage, error) {
		calls++
		return PrivatePage{Private: "PRIVATE CANARY", Shared: "shared"}, nil
	}})
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if calls != 0 || strings.Contains(app.View(), "PRIVATE CANARY") {
		t.Fatal("calendar loaded or displayed private content")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if calls != 1 || !strings.Contains(app.View(), "PRIVATE CANARY") {
		t.Fatal("opening notebook should load just the active private page")
	}
	if strings.Contains(app.nb.days.Plaintext(app.nb.GetCurrentPage()), "PRIVATE CANARY") {
		t.Fatal("private projection was copied into shared contents")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assertIndexExcludes(t, app, "PRIVATE CANARY")
}

func TestPrivacyUnlockIsMaskedAndFailedAttemptCleared(t *testing.T) {
	app := newTestApp(ModeNotebook)
	defer app.Close()
	unlocked := false
	app.SetPrivacy(PrivacyHooks{
		IsUnlocked: func() bool { return unlocked },
		Load: func(string) (PrivatePage, error) {
			return PrivatePage{Locked: !unlocked, HasPrivate: true}, nil
		},
		Unlock: func(secret []byte) error {
			if string(secret) != "test passphrase" {
				return errors.New("incorrect passphrase")
			}
			unlocked = true
			return nil
		},
	})
	app.Update(privacyKey("u"))
	app.Update(privacyKey("wrong secret"))
	if strings.Contains(app.View(), "wrong secret") {
		t.Fatal("unlock prompt echoed the secret")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.privacy.prompt == nil || app.privacy.prompt.Value() != "" {
		t.Fatal("failed unlock should keep an empty prompt")
	}
	app.Update(privacyKey("test passphrase"))
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !unlocked || app.privacy.prompt != nil {
		t.Fatal("successful unlock did not dismiss prompt")
	}
}

func TestPrivacyEditingUsesOnlyPrivateTextAndNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	app := newTestApp(ModeNotebook)
	defer app.Close()
	var original, saved string
	app.SetPrivacy(PrivacyHooks{
		Load: func(string) (PrivatePage, error) {
			return PrivatePage{Private: "private original", Shared: "PUBLIC BULLET"}, nil
		},
		Save: func(_, before, after string) error {
			original, saved = before, after
			return nil
		},
	})
	app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.privacy.editor == nil || app.privacy.editor.input.Value() != "private original" {
		t.Fatal("private editor was not seeded with private-only content")
	}
	app.privacy.editor.input.SetValue("private edited")
	app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if original != "private original" || saved != "private edited" || app.privacy.editor != nil {
		t.Fatalf("save baseline/content = %q, %q", original, saved)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("private editing created temporary files: %v, %v", files, err)
	}
}

func TestPrivateEditorFailedRecoveryRetainsUnsavedText(t *testing.T) {
	e := newPrivateEditor("2026-10-30", "original", func(_, _, _ string) error {
		return errors.New("conflict")
	}, func(_, _ string) (string, error) {
		return "", errors.New("disk full")
	})
	e.input.SetValue("unsaved private")
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if e.done || e.input.Value() != "unsaved private" || !strings.Contains(e.status, "recovery failed") {
		t.Fatal("failed save/recovery discarded unsaved content")
	}
	e.Update(tea.KeyMsg{Type: tea.KeyEsc})
	e.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if e.done || !strings.Contains(e.status, "Text remains") {
		t.Fatal("cancellation discarded content after failed recovery")
	}
}

func TestPrivateEditorCancelUsesEncryptedRecovery(t *testing.T) {
	recovered := ""
	e := newPrivateEditor("2026-10-30", "original", nil, func(date, content string) (string, error) {
		if date != "2026-10-30" {
			t.Fatal("wrong recovery date")
		}
		recovered = content
		return "/synthetic/recovery.age", nil
	})
	e.input.SetValue("unsaved private")
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if e.done {
		t.Fatal("first cancellation should require confirmation")
	}
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !e.done || recovered != "unsaved private" || e.err == nil || !strings.Contains(e.err.Error(), "recovery.age") {
		t.Fatal("confirmed cancellation did not preserve encrypted recovery")
	}
}

func TestPrivacyTemplateDoesNotPopulateSharedCaches(t *testing.T) {
	app := newTestApp(ModeNotebook)
	defer app.Close()
	page := PrivatePage{HasPrivate: true, Shared: "shared"}
	app.SetPrivacy(PrivacyHooks{
		IsUnlocked: func() bool { return true },
		Load:       func(string) (PrivatePage, error) { return page, nil },
	})
	app.SetTemplates([]DayTemplate{{ID: "test", Name: "Test"}}, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
		page.Private, page.Applied = "PRIVATE TEMPLATE", []string{"test"}
		return TemplateApplyResult{Content: page.Private, Applied: page.Applied}, nil
	})
	app.Update(privacyKey("a"))
	app.Update(privacyKey(" "))
	app.Update(templateWorkflowStart(t, app)())
	if !app.templateApplied(app.nb.GetCurrentPage(), "test") {
		t.Fatal("private template completion was not accepted")
	}
	if strings.Contains(app.nb.days.Plaintext(app.nb.GetCurrentPage()), "PRIVATE TEMPLATE") {
		t.Fatal("private template copied to shared notebook cache")
	}
	assertIndexExcludes(t, app, "PRIVATE TEMPLATE")
}

func TestLegacyNotebookOmitsEmptySharedSection(t *testing.T) {
	for _, shared := range []string{"", " \t\r\n"} {
		t.Run("shared="+shared, func(t *testing.T) {
			app := newTestApp(ModeNotebook)
			defer app.Close()
			date := app.nb.GetCurrentPage()
			app.nb.seedPlaintext(map[string]string{date: "legacy private text"})
			app.nb.seedShared(date, shared)
			app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			view := app.View()
			if !strings.Contains(view, "legacy private text") {
				t.Fatal("notebook did not display private content")
			}
			if strings.Contains(view, "Private notes") || strings.Contains(view, "Agent contributions") {
				t.Fatal("empty shared content added section headings to legacy notes")
			}
		})
	}
}

func TestLegacySharedProjectionDoesNotChangeEditablePrivateText(t *testing.T) {
	app := newTestApp(ModeNotebook)
	defer app.Close()
	date := app.nb.GetCurrentPage()
	app.nb.seedPlaintext(map[string]string{date: "legacy private text"})
	app.nb.seedShared(date, "shared contribution")
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if strings.Contains(app.View(), "shared contribution") || !strings.Contains(app.View(), "legacy private text") || !strings.Contains(app.View(), "Shared updates available") {
		t.Fatal("legacy notebook did not keep the note primary with a shared affordance")
	}
	app.Update(privacyKey("c"))
	if !strings.Contains(app.View(), "shared contribution") || strings.Contains(app.View(), "legacy private text") || !strings.Contains(app.View(), "Not encrypted") {
		t.Fatal("secondary shared view mixed documents or hid its policy")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if _, content := app.nb.CurrentContent(); content != "legacy private text" {
		t.Fatal("shared projection changed private editing baseline")
	}
}

func TestPrivacyLoadFailureDoesNotShowPriorPage(t *testing.T) {
	app := newTestApp(ModeNotebook)
	defer app.Close()
	fail := false
	app.SetPrivacy(PrivacyHooks{Load: func(string) (PrivatePage, error) {
		if fail {
			return PrivatePage{}, errors.New("damaged file")
		}
		return PrivatePage{Private: "PRIVATE CANARY"}, nil
	}})
	fail = true
	app.refreshPrivatePage()
	if strings.Contains(app.View(), "PRIVATE CANARY") {
		t.Fatal("load failure retained decrypted projection")
	}
}
