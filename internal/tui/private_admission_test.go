package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPrivateEditorRefusesRejectedInitialDocuments(t *testing.T) {
	const date = "2026-03-26"
	save := func(_, _, _ string) error {
		t.Fatal("rejected initial document became an editable empty note")
		return nil
	}
	for _, text := range []string{strings.Repeat("a", privateInputLimit+1), strings.Repeat("&", 2<<20), "bad\xff"} {
		for _, e := range []*privateEditor{
			newPrivateEditor(date, text, save, nil),
			recoveredPrivateEditor(date, "saved", text, save, nil, nil, "Saving encrypted"),
		} {
			if !e.done || e.err == nil || runPrivateEditor(e) != e.err {
				t.Fatal("standalone editor did not refuse initial text before terminal setup")
			}
			e.Update(privacyKey("x"))
			e.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
		}
		app := newTestApp(ModeCalendar)
		app.cal.SetCursor(date)
		app.SetPrivacy(PrivacyHooks{Load: func(string) (PrivatePage, error) {
			return PrivatePage{Private: text, HasPrivate: true}, nil
		}, Save: save})
		app.Update(privacyKey("e"))
		if app.privacy.editor != nil || !strings.Contains(app.cal.theme.StatusText(), "cannot open private editor") {
			t.Fatal("viewer installed an editor with an invalid baseline")
		}
		app.Update(privacyKey("x"))
		app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
		app.Close()
	}
}

func TestPrivateEditorRejectsUnrecoverablePasteBeforeMutation(t *testing.T) {
	e := newPrivateEditor("2026-03-26", "original", nil, nil)
	e.Update(privacyKey("X"))
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	e.Update(privatePasteMsg(strings.Repeat("&", 2<<20)))
	if e.input.Value() != "original" || e.input.pos != 0 || !strings.Contains(e.input.err, "8 MiB") {
		t.Fatal("an accepted raw paste exceeded the serialized recovery limit")
	}
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if e.done || !strings.Contains(e.status, "8 MiB") {
		t.Fatal("rejection was silently saved")
	}
	e.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	if e.input.Value() != "Xoriginal" || e.input.err != "" {
		t.Fatal("rejection lost the redo branch")
	}
}
