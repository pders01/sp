package tui

import (
	"os"
	"testing"
	"time"
)

func TestLifecycleMessagesSettleBehindFocusedPrompt(t *testing.T) {
	const date = "2026-01-01"
	a := workflowApp(t, ModeNotebook, map[string]string{date: "before"})
	a.external.save = func(string, string, string) error { return nil }
	a.cal.theme.SetStatus("expired", time.Hour)
	a.cal.theme.statusExpiry = time.Now().Add(-time.Hour)
	a.nb.theme.SetStatus("persistent", 0)
	a.Update(testKey("d"))
	a.Update(testPasteMsg("2024-02"))
	a.Update(statusExpireMsg{})
	if a.cal.theme.StatusText() != "" || a.nb.theme.StatusText() != "persistent" {
		t.Fatal("overlay stranded an expiry or cleared a persistent notice")
	}
	result := workflowEdit(t, date, "before", "after")
	a.Update(result)
	if _, err := os.Stat(result.path); !os.IsNotExist(err) || a.days.Plaintext(date) != "after" {
		t.Fatal("focused date prompt swallowed the external result")
	}
	if a.dateJump == nil || a.dateJump.input.text != "2024-02" {
		t.Fatal("editor completion stole focus")
	}
}
