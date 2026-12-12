package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestOnlyVisibleHelpCapturesSessionShortcuts(t *testing.T) {
	f := newPrivacySessionFixture(t)
	f.unlocked.Store(true)
	a := f.app
	a.cal.keyHelp = newKeyHelp("Inactive", nil, "", 90, 25)
	a.Update(tea.KeyMsg{Type: tea.KeyF1})
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if f.locks.Load() != 0 || a.nb.keyHelp == nil {
		t.Fatal("visible notebook help leaked a lock shortcut")
	}
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if f.locks.Load() != 1 || f.unlocked.Load() {
		t.Fatal("hidden calendar help prevented relock")
	}
}

func TestClosedSessionOwnsDisplayAndInputOverDatePrompt(t *testing.T) {
	f := newPrivacySessionFixture(t)
	a := f.app
	a.Update(privacyKey("d"))
	a.Update(privatePasteMsg("2024-02-29"))
	if a.dateJump == nil {
		t.Fatal("missing date prompt")
	}
	before := a.nb.GetCurrentPage()
	a.Close()
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if a.nb.GetCurrentPage() != before || !strings.Contains(a.View(), "Session closed") {
		t.Fatal("date prompt displayed or navigated after session close")
	}
}

func TestLifecycleMessagesSettleBehindFocusedPrompt(t *testing.T) {
	const date = "2026-01-01"
	a := workflowApp(t, ModeNotebook, map[string]string{date: "before"})
	a.external.save = func(string, string, string) error { return nil }
	a.cal.theme.SetStatus("expired", time.Hour)
	a.cal.theme.statusExpiry = time.Now().Add(-time.Hour)
	a.nb.theme.SetStatus("persistent", 0)
	a.Update(privacyKey("d"))
	a.Update(privatePasteMsg("2024-02"))
	a.Update(statusExpireMsg{})
	if a.cal.theme.StatusText() != "" || a.nb.theme.StatusText() != "persistent" {
		t.Fatal("overlay stranded an expiry or cleared a persistent notice")
	}
	result := workflowEdit(t, date, "before", "after")
	a.Update(result)
	if _, err := os.Stat(result.path); !os.IsNotExist(err) || a.days.Plaintext(date) != "after" {
		t.Fatal("focused date prompt swallowed the external result")
	}
	if a.dateJump == nil || a.dateJump.input.Value() != "2024-02" {
		t.Fatal("editor completion stole focus")
	}
}

func TestPrivateSessionDoesNotConsumeStaleExternalResult(t *testing.T) {
	f := newPrivacySessionFixture(t)
	a := f.app
	msg := workflowEdit(t, a.nb.GetCurrentPage(), "base", "external")
	a.Update(msg)
	if _, err := os.Stat(msg.path); err != nil || len(a.external.drafts) != 0 || len(a.recoveries) != 0 {
		t.Fatal("private session processed an old external editor buffer")
	}
}
