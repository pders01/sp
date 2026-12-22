package terminal

import (
	"bytes"
	"io"

	"github.com/charmbracelet/x/ansi"
)

// Screen keeps the alternate screen across successive full-screen Tea programs.
// Each program still owns its reader, raw mode, paste handling and renderer.
// Only one program may run at a time. No document or rendered frame is cached.
type Screen struct {
	active io.Writer
}

// Restore must run after the last program, before any shell or recovery output.
func (s *Screen) Restore() error {
	if s.active == nil {
		return nil
	}
	out := s.active
	s.active = nil
	const restore = ansi.ResetSynchronizedOutputMode + ansi.EraseEntireScreen + ansi.ResetAltScreenSaveCursorMode + ansi.ShowCursor
	n, err := io.WriteString(out, restore)
	if n != len(restore) && err == nil {
		return io.ErrShortWrite
	}
	return err
}

// Output returns a fresh renderer target for one program. Keep the actual tty
// descriptor visible for Bubble Tea's initial size and SIGWINCH handling.
// Tea ignores renderer write errors. Supply onError to stop a program that
// does not already monitor its own output. It must not block the renderer.
func (s *Screen) Output(out io.Writer, fd uintptr, onError func(error)) io.Writer {
	return &screenOutput{screen: s, out: out, fd: fd, first: true, onError: onError}
}

type screenOutput struct {
	screen  *Screen
	out     io.Writer
	fd      uintptr
	first   bool
	onError func(error)
}

func (w *screenOutput) Fd() uintptr              { return w.fd }
func (w *screenOutput) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (w *screenOutput) Close() error             { return nil } // Caller owns the tty.

// Bubble Tea v1 sends renderer controls via io.WriteString and complete frames
// via Write. Only intercept individual lifecycle controls, never draft bytes.
func (w *screenOutput) WriteString(seq string) (int, error) {
	switch seq {
	case ansi.SetAltScreenSaveCursorMode:
		if w.screen.active != nil {
			return len(seq), nil
		}
		n, err := w.write([]byte(seq))
		if n == len(seq) {
			w.screen.active = w.out
		}
		return n, err
	case ansi.ResetAltScreenSaveCursorMode, ansi.EraseEntireLine:
		return len(seq), nil
	case ansi.ShowCursor:
		if w.screen.active != nil {
			return len(seq), nil
		}
	case ansi.EraseEntireScreen:
		if w.first {
			return len(seq), nil // Clear with the first real frame instead.
		}
	}
	return w.write([]byte(seq))
}

func (w *screenOutput) write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil && w.onError != nil {
		w.onError(err)
	}
	return n, err
}

func (w *screenOutput) Write(frame []byte) (int, error) {
	if w.screen.active == nil {
		// Never paint private text into shell scrollback after failed entry.
		return 0, io.ErrClosedPipe
	}
	// Tea renders an empty View as a single space, with optional line/screen
	// erasure. These are the outgoing and loading frames, not a document.
	if len(frame) < 64 && emptyTeaFrame(frame) {
		return len(frame), nil
	}
	if !w.first {
		return w.write(frame)
	}
	// Bundle clear and paint in one write even on terminals without DEC 2026.
	// Never hold synchronized output open while waiting for the editor to load.
	const prefix = ansi.SetSynchronizedOutputMode + ansi.EraseEntireScreen
	paint := make([]byte, 0, len(prefix)+len(frame)+len(ansi.ResetSynchronizedOutputMode))
	paint = append(paint, prefix...)
	paint = append(paint, frame...)
	paint = append(paint, ansi.ResetSynchronizedOutputMode...)
	n, err := w.write(paint)
	w.first = err != nil
	return min(len(frame), max(0, n-len(prefix))), err
}

func emptyTeaFrame(frame []byte) bool {
	body := bytes.TrimPrefix(frame, []byte(ansi.CursorHomePosition))
	body = bytes.TrimPrefix(body, []byte("\r"))
	body = bytes.TrimSuffix(body, []byte(ansi.CursorPosition(0, 1)))
	body = bytes.TrimSuffix(body, []byte(ansi.EraseScreenBelow))
	body = bytes.TrimSuffix(body, []byte(ansi.EraseLineRight))
	return bytes.Equal(body, []byte(" "))
}
