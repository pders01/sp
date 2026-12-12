package tui

import (
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
)

// externalEdits belongs to one viewer. Failed drafts follow their date across
// views, but the active comparison and its layout belong to the visible view.
type externalEdits struct {
	editor         *editor.Editor
	editorProvider EditorProvider
	save           Saver
	loader         func(string) (string, error)
	drafts         map[string]editDoneMsg
	onChange       func(date, content string)
	onLoad         func(date, content string)
	onRecovery     func(scratchpad.RecoveryReference)
	onConsumed     func(date, path string)
}

type EditorProvider func() (*editor.Editor, error)

// SetEditorProvider installs lazy external editing only for a plaintext viewer.
func (a *App) SetEditorProvider(resolve EditorProvider, save Saver, load func(string) (string, error)) {
	if !a.days.Protected() {
		a.external.editor, a.external.editorProvider = nil, resolve
		a.external.save, a.external.loader = save, load
	}
}

func (e *externalEdits) configured() bool {
	return e.save != nil && e.loader != nil && (e.editor != nil || e.editorProvider != nil)
}

func (e *externalEdits) resolveEditor() error {
	if e.editor == nil && e.editorProvider != nil {
		ed, err := e.editorProvider()
		if err != nil {
			return err
		}
		e.editor = ed
	}
	if e.editor == nil {
		return errors.New("external editor is unavailable")
	}
	return nil
}

// Always load the current personal revision. Neither a cached preview nor the
// shared fallback can serve as an editable baseline.
func (e *externalEdits) start(date string, theme *themeWatcher, width, height int) (*externalDraftReview, tea.Cmd) {
	if !e.configured() {
		theme.SetStatus("Editor unavailable; browsing remains available.", 0)
		return nil, nil
	}
	if err := e.resolveEditor(); err != nil {
		theme.SetStatus(fmt.Sprintf("Editor unavailable: %v; browsing remains available. Correct EDITOR/VISUAL and retry.", err), 0)
		return nil, nil
	}
	content, err := e.loader(date)
	if err != nil {
		theme.SetStatus(fmt.Sprintf("load: %v", err), 2*time.Second)
		return nil, theme.expireStatusCmd(2 * time.Second)
	}
	e.onLoad(date, content)
	if draft, ok := e.drafts[date]; ok {
		return reviewExternalDraft(draft, content, width, height), nil
	}
	cmd, err := prepareExternalDraft(e.editor, date, editstate.Baseline{Text: content}, content, e.onRecovery)
	if err != nil {
		theme.SetStatus(fmt.Sprintf("editor prepare: %v", err), 2*time.Second)
		return nil, theme.expireStatusCmd(2 * time.Second)
	}
	return nil, cmd
}

func (e *externalEdits) finish(msg editDoneMsg, theme *themeWatcher) tea.Cmd {
	result := msg.complete(e.save)
	if result.outcome.Published() {
		e.onChange(msg.date, msg.baseline.Text)
	}
	if result.err != nil {
		e.drafts[msg.date] = msg
		result.status += "; e: review/retry retained draft"
		if msg.path != "" && e.onRecovery != nil {
			e.onRecovery(scratchpad.RecoveryReference{Date: msg.date, Path: msg.path})
		}
		theme.SetStatus(result.status, 0)
		return nil
	}
	delete(e.drafts, msg.date)
	if e.onConsumed != nil {
		e.onConsumed(msg.date, msg.path)
	}
	theme.SetStatus(result.status, 1500*time.Millisecond)
	return theme.expireStatusCmd(1500 * time.Millisecond)
}
