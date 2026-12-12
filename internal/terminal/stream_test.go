package terminal

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Observes real transport events; deliberately contains no application routing.
type terminalStreamModel struct {
	msgs         []tea.Msg
	escaped      chan struct{}
	stopOnReject bool
}

func (m *terminalStreamModel) Init() tea.Cmd { return nil }
func (m *terminalStreamModel) View() string  { return "" }
func (m *terminalStreamModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.msgs = append(m.msgs, msg)
	if key, ok := msg.(tea.KeyMsg); ok {
		if key.Type == tea.KeyEsc && m.escaped != nil {
			close(m.escaped)
			m.escaped = nil
		}
		if key.Type == tea.KeyCtrlG {
			return m, tea.Quit
		}
	}
	if _, ok := msg.(RejectedMsg); ok && m.stopOnReject {
		return m, tea.Quit
	}
	return m, nil
}

func requireTerminalStreamPlatform(t *testing.T) {
	t.Helper()
	if err := Supported(); err != nil {
		t.Skipf("interactive byte input explicitly fail-closed: %v", err)
	}
}

func TestTerminalStreamPlatformGuard(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	if Supported() == nil {
		t.Fatal("Windows must not bypass the byte adapter")
	}
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer output.Close()
	m := &terminalStreamModel{}
	result, err := Run(m, input)
	if err == nil || result != m || len(m.msgs) != 0 {
		t.Fatal("unsupported platform did not fail before starting Tea")
	}
}

func runTerminalPipe(t *testing.T, model tea.Model, write func(context.Context, *os.File)) tea.Model {
	t.Helper()
	requireTerminalStreamPlatform(t)
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); defer output.Close(); write(ctx, output) }()
	result, err := Run(model, input, tea.WithContext(ctx), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	cancel()
	output.Close()
	<-done
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestTerminalStreamSingleEscapeAndLateOwnership(t *testing.T) {
	for _, prefix := range []string{"\x1b", "\x1b[", "\x1b[2", "\x1b[200"} {
		t.Run(strings.ReplaceAll(prefix, "\x1b", "ESC"), func(t *testing.T) {
			escaped := make(chan struct{})
			m := &terminalStreamModel{escaped: escaped}
			payload := "literal\r\x13\x03\x00\x1b[A\ufffd日"
			result := runTerminalPipe(t, m, func(ctx context.Context, out *os.File) {
				out.WriteString("before" + prefix)
				if prefix == "\x1b" {
					select {
					case <-escaped:
					case <-ctx.Done():
						return
					}
				} else {
					select {
					case <-time.After(2 * terminalEscapeDelay):
					case <-ctx.Done():
						return
					}
				}
				// A lone Escape resolves; a partial protocol prefix never does.
				// Finish the delayed marker without releasing its literal controls.
				for _, b := range []byte(pasteStart[len(prefix):] + payload + pasteEnd + "x\x07") {
					out.Write([]byte{b})
				}
			})
			if result != m {
				t.Fatal("runner returned transport wrapper")
			}
			escapes, pastes := 0, 0
			var text strings.Builder
			for _, msg := range m.msgs {
				switch event := msg.(type) {
				case tea.KeyMsg:
					switch event.Type {
					case tea.KeyEsc:
						escapes++
					case tea.KeyRunes:
						text.WriteString(string(event.Runes))
					case tea.KeyCtrlG:
					default:
						t.Fatalf("literal control escaped: %#v", event)
					}
				case PasteMsg:
					pastes++
					if string(event) != payload {
						t.Fatalf("paste changed: %q", event)
					}
				case RejectedMsg:
					t.Fatalf("valid delayed paste rejected: %s", event.Reason)
				case terminalEscapeStartMsg, terminalEscapeTimeoutMsg:
					t.Fatal("internal event leaked")
				}
			}
			wantEscapes := 0
			if prefix == "\x1b" {
				wantEscapes = 1
			}
			if escapes != wantEscapes || pastes != 1 || text.String() != "beforex" {
				t.Fatalf("escape=%d want=%d paste=%d text=%q", escapes, wantEscapes, pastes, text.String())
			}
		})
	}
}

func TestTerminalStreamResolvedEscapeNotRepeatedOnNextKey(t *testing.T) {
	escaped := make(chan struct{})
	m := &terminalStreamModel{escaped: escaped}
	runTerminalPipe(t, m, func(ctx context.Context, out *os.File) {
		out.WriteString("\x1b")
		select {
		case <-escaped:
		case <-ctx.Done():
			return
		}
		out.WriteString("x\r\x07")
	})
	var keys []tea.KeyType
	for _, msg := range m.msgs {
		if k, ok := msg.(tea.KeyMsg); ok {
			keys = append(keys, k.Type)
		}
	}
	if len(keys) != 4 || keys[0] != tea.KeyEsc || keys[1] != tea.KeyRunes || keys[2] != tea.KeyEnter || keys[3] != tea.KeyCtrlG {
		t.Fatalf("keys: %v", keys)
	}
}

func TestTerminalStreamEscapeThenPhysicalControlIsOrdered(t *testing.T) {
	m := &terminalStreamModel{}
	runTerminalPipe(t, m, func(_ context.Context, out *os.File) {
		out.WriteString("\x1b\x0c\x07")
	})
	var keys []tea.KeyType
	for _, msg := range m.msgs {
		switch event := msg.(type) {
		case tea.KeyMsg:
			keys = append(keys, event.Type)
		case RejectedMsg:
			t.Fatal("physical control after Escape was discarded as Alt input")
		}
	}
	if len(keys) != 3 || keys[0] != tea.KeyEsc || keys[1] != tea.KeyCtrlL || keys[2] != tea.KeyCtrlG {
		t.Fatalf("physical keys reordered: %v", keys)
	}
}

type escapeExit struct{ terminalStreamModel }

func (m *escapeExit) TerminalDone() bool { return len(m.msgs) != 0 }
func (m *escapeExit) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.msgs = append(m.msgs, msg)
	return m, tea.Quit
}

func TestTerminalEscapeStopsBeforeFollowingControlOnExit(t *testing.T) {
	m := &escapeExit{}
	wrapped := &terminalModel{model: m}
	_, cmd := wrapped.Update(terminalEscapeControlMsg{key: tea.KeyMsg{Type: tea.KeyCtrlS}})
	if cmd == nil || len(m.msgs) != 1 || m.msgs[0].(tea.KeyMsg).Type != tea.KeyEsc {
		t.Fatal("terminal delivered control input after the owner exited")
	}
}

func TestTerminalStreamQueueBoundedAndEOF(t *testing.T) {
	r := newTerminalInput(strings.NewReader(strings.Repeat("a", 10000)))
	defer r.clear()
	buf := make([]byte, 1<<20)
	count := 0
	for {
		n, err := r.Read(buf)
		if n > 256 || len(r.queue) > 256 {
			t.Fatal("unbounded event queue")
		}
		for range n {
			r.filter(nil, tea.KeyMsg{Type: tea.KeyCtrlAt})
			count++
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if count != 10000 || len(r.queue) != 0 {
		t.Fatalf("lost bytes: %d", count)
	}
	for _, raw := range []string{"\xc3", "\xf0\x9f", pasteStart + "prefix", pasteStart + "prefix\x1b[201"} {
		m := &terminalStreamModel{stopOnReject: true}
		runTerminalPipe(t, m, func(_ context.Context, out *os.File) { out.WriteString(raw) })
		if len(m.msgs) == 0 {
			t.Fatal("EOF rejection missing")
		}
		rejected := 0
		for _, msg := range m.msgs {
			if _, ok := msg.(RejectedMsg); ok {
				rejected++
			}
		}
		if rejected != 1 {
			t.Fatalf("EOF %q: rejected=%d", raw, rejected)
		}
	}
}

func TestTerminalStreamCancellationRetainsCallerFile(t *testing.T) {
	requireTerminalStreamPlatform(t)
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer output.Close()
	ctx, cancel := context.WithCancel(context.Background())
	m := &terminalStreamModel{}
	if _, writeErr := output.WriteString(pasteStart + "synthetic pending"); writeErr != nil {
		t.Fatal(writeErr)
	}
	// Cancel with an incomplete literal paste while the real fd-backed reader
	// is blocked, not after EOF. No pending payload may become physical keys.
	timer := time.AfterFunc(30*time.Millisecond, cancel)
	defer timer.Stop()
	_, err = Run(m, input, tea.WithContext(ctx), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	if !errors.Is(err, tea.ErrProgramKilled) {
		t.Fatalf("cancellation: %v", err)
	}
	for _, msg := range m.msgs {
		switch msg.(type) {
		case tea.KeyMsg, PasteMsg:
			t.Fatal("incomplete paste escaped during cancellation")
		}
	}
	if err := input.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := output.Write([]byte{'x'}); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := input.Read(b[:]); err != nil || b[0] != 'x' {
		t.Fatalf("caller fd closed or lingering input consumer: %q %v", b, err)
	}
}

func TestTerminalExecProcessUsesRealFile(t *testing.T) {
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer output.Close()
	cmd := exec.Command("synthetic-never-executed")
	_ = ExecProcess(cmd, input, nil)
	if cmd.Stdin != input {
		t.Fatal("child stdin is not the caller's actual file")
	}
}

type terminalExecDoneMsg struct{ err error }
type terminalExecModel struct {
	terminalStreamModel
	input   *os.File
	resumed chan struct{}
	err     error
}

func (m *terminalExecModel) Init() tea.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestTerminalExecSyntheticChild$")
	cmd.Env = append(os.Environ(), "SP_TERMINAL_SYNTHETIC_CHILD=1")
	return ExecProcess(cmd, m.input, func(err error) tea.Msg { return terminalExecDoneMsg{err} })
}
func (m *terminalExecModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if done, ok := msg.(terminalExecDoneMsg); ok {
		m.err = done.err
		close(m.resumed)
		return m, nil
	}
	_, cmd := m.terminalStreamModel.Update(msg)
	return m, cmd
}
func TestTerminalExecSyntheticChild(_ *testing.T) {
	if os.Getenv("SP_TERMINAL_SYNTHETIC_CHILD") == "1" {
		os.Exit(0)
	}
}
func TestTerminalStreamExecProcessResumesWithoutStdinCopy(t *testing.T) {
	requireTerminalStreamPlatform(t)
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m := &terminalExecModel{input: input, resumed: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer output.Close()
		select {
		case <-m.resumed:
			output.WriteString("x\x07")
		case <-ctx.Done():
		}
	}()
	result, err := Run(m, input, tea.WithContext(ctx), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	cancel()
	output.Close()
	<-done
	if err != nil || m.err != nil || result != m {
		t.Fatalf("ExecProcess resume: run=%v child=%v", err, m.err)
	}
	var keys []tea.KeyMsg
	for _, msg := range m.msgs {
		if key, ok := msg.(tea.KeyMsg); ok {
			keys = append(keys, key)
		}
	}
	if len(keys) != 2 || keys[0].Type != tea.KeyRunes || string(keys[0].Runes) != "x" || keys[1].Type != tea.KeyCtrlG {
		t.Fatalf("resumed reader lost or stole keys: %#v", keys)
	}
}

type terminalFinalReader struct{ data []byte }

func (r *terminalFinalReader) Read(p []byte) (int, error) {
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, io.EOF
}
func TestTerminalStreamReadDataWithEOF(t *testing.T) {
	for _, raw := range []string{"abc", "abc\xc3", pasteStart + "suffix"} {
		r := newTerminalInput(&terminalFinalReader{data: []byte(raw)})
		buf := make([]byte, 256)
		n, err := r.Read(buf)
		if err != nil || n == 0 {
			t.Fatalf("discarded data returned with EOF: %q %d %v", raw, n, err)
		}
		rejects := 0
		for range n {
			if _, ok := r.filter(nil, tea.KeyMsg{Type: tea.KeyCtrlAt}).(RejectedMsg); ok {
				rejects++
			}
		}
		want := 0
		if raw != "abc" {
			want = 1
		}
		if rejects != want {
			t.Fatalf("EOF %q rejects=%d", raw, rejects)
		}
		if n, err = r.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("EOF not deferred once: %d %v", n, err)
		}
		r.clear()
	}
}

func TestTerminalReaderPasteLimitBoundaries(t *testing.T) {
	for _, length := range []int{pasteLimit - 1, pasteLimit, pasteLimit + 1} {
		payload := strings.Repeat("x", length)
		r := newTerminalInput(strings.NewReader(pasteStart + payload + pasteEnd))
		buffer := make([]byte, 256)
		pastes, rejected := 0, 0
		for {
			n, err := r.Read(buffer)
			if len(r.paste) > pasteLimit {
				t.Fatal("paste buffer exceeded its bound")
			}
			for range n {
				switch msg := r.filter(nil, tea.KeyMsg{Type: tea.KeyCtrlAt}).(type) {
				case PasteMsg:
					pastes++
					if string(msg) != payload {
						t.Fatal("bounded chunk collection changed accepted bytes")
					}
				case RejectedMsg:
					rejected++
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		r.clear()
		if length > pasteLimit && (pastes != 0 || rejected != 1) || length <= pasteLimit && (pastes != 1 || rejected != 0) {
			t.Fatalf("limit boundary %d: paste=%d rejected=%d", length, pastes, rejected)
		}
	}
}
