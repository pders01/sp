// Package terminal owns the byte stream and Bubble Tea transport, not the
// application shortcuts, authorization or shutdown policy of its consumers.
package terminal

import (
	"reflect"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// PasteMsg carries literal bracketed paste bytes, never shortcut keys.
type PasteMsg string

// LiteralPaste identifies raw pastes and decoded text batches. Callers must
// validate the result as data, never reinterpret it as shortcuts.
// Bubbles 0.18 calls its asynchronous clipboard result pasteMsg; newer versions
// export PasteMsg. Recognize only that package's string message, before its
// sanitizer can turn an invalid secret into a different one. No clipboard
// command is ever invoked by this editor or by the unlock prompt.
func LiteralPaste(msg tea.Msg) (string, bool) {
	// A decoded batch is literal text, never a sequence of shortcut keys.
	// The raw adapter validates bytes before Tea can produce lossy runes;
	// this also preserves ownership for synthetic/async decoded messages.
	if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyRunes && (key.Paste || len(key.Runes) > 1) {
		for _, r := range key.Runes {
			if !utf8.ValidRune(r) {
				// Carry rejection through the literal validators, rather than
				// letting string([]rune) silently normalize an invalid rune to
				// U+FFFD (which is valid, distinct user input).
				return "\xff", true
			}
		}
		return string(key.Runes), true
	}
	if text, ok := msg.(PasteMsg); ok {
		return string(text), true
	}
	v := reflect.ValueOf(msg)
	if !v.IsValid() || v.Kind() != reflect.String {
		return "", false
	}
	t := v.Type()
	if t.PkgPath() == "github.com/charmbracelet/bubbles/textinput" && (t.Name() == "pasteMsg" || t.Name() == "PasteMsg") {
		return v.String(), true
	}
	return "", false
}

// Rejection returns the byte adapter's existing fixed rejection reason.
// It exposes neither rejected input nor parser state.
func Rejection(msg tea.Msg) (string, bool) {
	// Never treat a synthetic paste-marked control key as a physical
	// command. Valid decoded paste arrives as KeyRunes, even for controls.
	if key, ok := msg.(tea.KeyMsg); ok && key.Paste && key.Type != tea.KeyRunes {
		return "Invalid pasted key; re-enter the complete input.", true
	}
	if rejected, ok := msg.(RejectedMsg); ok {
		return rejected.Reason, true
	}
	return "", false
}

// InputObserver optionally observes input termination in
// Run. The underlying startup model receives at most one call
// when input ends or errors, after all queued transport events have been
// consumed by the filter. Ordinary cleanup/cancellation does not notify.
//
// TerminalInputEnded may run on the reader or filter goroutine. It must be a
// notification-only, nonblocking operation: do not update model state or
// synchronously send to the program here. Signal a channel consumed by a Tea
// command instead. The event loop finishes the current Update before handling
// that notification; input termination is not itself a synthetic key or Quit.
// Deferred Escape resolution retains its existing timer semantics.
type InputObserver interface {
	TerminalInputEnded()
}
