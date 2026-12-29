package tui

import (
	"context"
	"io"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/terminal"
)

// The harness only observes rejections and terminates synthetic streams. All
// routing belongs to the production target.Update, through Tea's real reader.
type terminalHarness struct {
	target   tea.Model
	rejected int
	end      chan struct{}
	ctx      context.Context
}

func (m *terminalHarness) TerminalInputEnded() {
	if m.end != nil {
		close(m.end)
	}
}

func (m *terminalHarness) Init() tea.Cmd {
	if m.end == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case <-m.end:
			return tea.Quit()
		case <-m.ctx.Done():
			return nil
		}
	}
}
func (m *terminalHarness) View() string { return "" }
func (m *terminalHarness) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyCtrlG {
		return m, tea.Quit
	}
	if _, ok := terminal.Rejection(msg); ok {
		m.rejected++
	}
	_, cmd := m.target.Update(msg)
	return m, cmd
}

type fragmentedTerminalReader struct {
	data []byte
	size int
}

func (r *fragmentedTerminalReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := min(len(p), len(r.data), r.size)
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}
func runTerminalBytes(t *testing.T, target tea.Model, input string, fragment int) *terminalHarness {
	t.Helper()
	return runTerminalReader(t, target, &fragmentedTerminalReader{[]byte(input + "\x07"), fragment}, false)
}
func runTerminalReader(t *testing.T, target tea.Model, source io.Reader, quitOnEOF bool) *terminalHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m := &terminalHarness{target: target, ctx: ctx}
	if quitOnEOF {
		m.end = make(chan struct{})
	}
	_, err := terminal.Replay(ctx, m, source)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Raw fixtures intentionally include the wire framing rather than building
// events from the decoder's private constants.
const pasteStart = "\x1b[200~"
const pasteEnd = "\x1b[201~"

type testPasteMsg = terminal.PasteMsg

func bracket(text string) string { return pasteStart + text + pasteEnd }

func TestTerminalReaderViewerContextsOwnPaste(t *testing.T) {
	for _, which := range []string{"template", "date-help", "viewer-help"} {
		t.Run(which, func(t *testing.T) {
			a := testViewer([]string{"2026-01-01"}, ModeNotebook)
			defer a.Close()
			switch which {
			case "template":
				a.SetTemplates([]DayTemplate{{ID: "synthetic", Name: "Synthetic"}}, func(context.Context, string, []TemplateSelection) (TemplateApplyResult, error) {
					t.Error("paste invoked template")
					return TemplateApplyResult{}, nil
				})
				if !a.openTemplateChooser(a.selectedDate()) || a.templateChooser == nil {
					t.Fatal("synthetic template chooser did not open")
				}
			case "date-help":
				a.dateJump = newDateJumpPrompt("2026-01-01", 80, 24)
				a.dateJump.keyHelp = newKeyHelp("Jump", dateJumpBindings(), "", 80, 24)
			case "viewer-help":
				a.nb.keyHelp = newKeyHelp("View", nil, "", 80, 24)
			}
			runTerminalBytes(t, a, bracket(" uade\r\x13"), 1)
			switch which {
			case "template":
				if a.templateChooser == nil || a.templateChooser.applying {
					t.Fatal("paste accepted template")
				}
			case "date-help":
				if a.dateJump == nil || a.dateJump.keyHelp == nil {
					t.Fatal("paste closed jump help")
				}
			case "viewer-help":
				if a.nb.keyHelp == nil {
					t.Fatal("paste closed viewer help")
				}
			}
		})
	}
}
