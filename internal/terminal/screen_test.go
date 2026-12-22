package terminal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Exercise the pinned Tea renderer, including its initial/final empty frames,
// without opening a terminal or using an interactive input descriptor.
type screenFixture struct {
	text    string
	painted chan struct{}
}

func (m *screenFixture) Init() tea.Cmd {
	return func() tea.Msg {
		if m.text != "" {
			<-m.painted
		}
		return tea.WindowSizeMsg{Width: 80, Height: 24}
	}
}
func (m *screenFixture) View() string { return m.text }
func (m *screenFixture) Update(tea.Msg) (tea.Model, tea.Cmd) {
	m.text = ""
	return m, tea.Quit
}

type captureScreen struct {
	buf     bytes.Buffer
	painted chan struct{}
}

func (out *captureScreen) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("fixture")) && out.painted != nil {
		close(out.painted)
		out.painted = nil
	}
	return out.buf.Write(p)
}

func TestScreenSharesAlternateBufferAcrossTeaPrograms(t *testing.T) {
	var screen Screen
	var out captureScreen
	for _, text := range []string{"reader fixture\nline two", "", "editor fixture\nNORMAL", "reader fixture"} {
		out.painted = make(chan struct{})
		m := &screenFixture{text, out.painted}
		before := out.buf.Len()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		_, err := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(screen.Output(&out, ^uintptr(0), nil)),
			tea.WithAltScreen(), tea.WithoutSignalHandler(), tea.WithContext(ctx)).Run()
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		chunk := out.buf.String()[before:]
		if strings.Contains(chunk, ansi.ResetAltScreenSaveCursorMode) || strings.Contains(chunk, ansi.ShowCursor) || strings.Contains(chunk, ansi.EraseEntireLine) {
			t.Fatalf("intermediate program exposed the shell or erased a line: %q", chunk)
		}
		if text == "" {
			if strings.Contains(chunk, ansi.EraseEntireScreen) || strings.Contains(chunk, ansi.SetSynchronizedOutputMode) {
				t.Fatalf("loading cleared the previous frame: %q", chunk)
			}
			continue
		}
		if !strings.Contains(chunk, ansi.SetSynchronizedOutputMode+ansi.EraseEntireScreen) || !strings.Contains(chunk, strings.Split(text, "\n")[0]) {
			t.Fatalf("missing full first paint: %q", chunk)
		}
		_, after, ok := strings.Cut(chunk, ansi.ResetSynchronizedOutputMode)
		if !ok || strings.Contains(after, ansi.EraseScreenBelow) || strings.Contains(after, ansi.CursorHomePosition) {
			t.Fatalf("outgoing empty frame replaced the last paint: %q", chunk)
		}
	}
	for range 2 {
		if err := screen.Restore(); err != nil {
			t.Fatal(err)
		}
	}
	all := out.buf.String()
	if strings.Count(all, ansi.SetAltScreenSaveCursorMode) != 1 || strings.Count(all, ansi.ResetAltScreenSaveCursorMode) != 1 || !strings.HasSuffix(all, ansi.ShowCursor) {
		t.Fatalf("expected a single alternate screen with cursor restored: %q", all)
	}
}

func TestScreenDoesNotHideWriteErrors(t *testing.T) {
	var s Screen
	var reported error
	w := &shortScreenWriter{fail: true}
	out := s.Output(w, 0, func(err error) { reported = err })
	if _, err := io.WriteString(out, ansi.SetAltScreenSaveCursorMode); !errors.Is(err, io.ErrShortWrite) || !errors.Is(reported, io.ErrShortWrite) {
		t.Fatal("short alternate-screen entry was treated as successful")
	}
	w.fail = false
	if _, err := out.Write([]byte("fixture")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("paint allowed after alternate-screen entry failed")
	}
	if _, err := io.WriteString(out, ansi.SetAltScreenSaveCursorMode); err != nil {
		t.Fatal(err)
	}
	reported = nil
	w.fail = true
	if _, err := out.Write([]byte("fixture")); !errors.Is(err, io.ErrShortWrite) || !errors.Is(reported, io.ErrShortWrite) {
		t.Fatal("short frame write was not reported")
	}
	if !errors.Is(s.Restore(), io.ErrShortWrite) {
		t.Fatal("short restoration write was not reported")
	}
}

type shortScreenWriter struct{ fail bool }

func (w *shortScreenWriter) Write(p []byte) (int, error) {
	if w.fail {
		return 0, nil
	}
	return len(p), nil
}
