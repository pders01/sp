package main

import (
	"fmt"
	"os"

	"github.com/pders01/sp/internal/editor"
	"github.com/pders01/sp/internal/editstate"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// Inline editing compares the reviewed Markdown, preserving newer shared
// updates. The store checks this loaded revision and plaintext policy together
// at publication, without a second archive-wide policy scan.
func makeExternalSaver(mgr *scratchpad.Manager) tui.Saver {
	return func(date, original, content string) error {
		sp, err := mgr.GetByDate(date)
		if err != nil {
			return err
		}
		if sp.Content != original {
			return fmt.Errorf("%w: %s; reload before retrying", scratchpad.ErrConflict, date)
		}
		sp.Content = content
		return mgr.SaveWithPrivacyPolicy(sp, false)
	}
}

// editAndSave opens the picked date (or today, when empty) in $EDITOR
// and persists changes when the user actually edited something. Used
// for the bare `sp` flow and as a fallback when the TUI couldn't wire
// the editor inline.
func editAndSave(mgr *scratchpad.Manager, ed *editor.Editor, pickedDate string) error {
	private, err := mgr.PrivacyEnabled()
	if err != nil {
		return err
	}
	if private {
		return fmt.Errorf("private notes require the built-in in-memory editor")
	}
	var sp *scratchpad.Scratchpad
	if pickedDate == "" {
		sp, err = mgr.GetToday()
	} else {
		sp, err = mgr.GetByDate(pickedDate)
	}
	if err != nil {
		return fmt.Errorf("failed to load scratchpad: %w", err)
	}

	cmd, path, cleanup, err := ed.Prepare(sp.Content)
	if err != nil {
		return fmt.Errorf("failed to prepare editor: %w", err)
	}
	if indexErr := mgr.RecordBufferRecovery(sp.Date, path); indexErr != nil {
		fmt.Fprintf(os.Stderr, "sp: could not index active editor buffer %q: %v; keep this path if interrupted\n", path, indexErr)
	}
	newContent, err := ed.RunPrepared(cmd, path)
	if err != nil {
		return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("failed to edit scratchpad: %w; buffer path: %s", err, path))
	}

	// Unlike inline review, this one-shot edit owns the original record.
	// Keep its exact revision, even if only shared updates changed.
	baseline := editstate.Baseline{Text: sp.Content}
	outcome, err := baseline.Save(newContent, func(_, draft string) error {
		sp.Content = draft
		return mgr.SaveWithPrivacyPolicy(sp, false)
	})
	if err != nil {
		if outcome.Published() {
			return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("scratchpad saved, but durability is unconfirmed: %w; buffer path: %s", err, path))
		}
		return recordRetainedBuffer(mgr, sp.Date, path, fmt.Errorf("failed to save scratchpad: %w; buffer path: %s", err, path))
	}
	if outcome.Published() {
		fmt.Println("Scratchpad saved!")
	}
	cleanup()
	if indexErr := mgr.ForgetBufferRecovery(sp.Date, path); indexErr != nil {
		fmt.Fprintf(os.Stderr, "sp: could not remove stale editor buffer reference %q: %v\n", path, indexErr)
	}
	return nil
}
