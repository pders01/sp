package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

func privateLoader(mgr *scratchpad.Manager) func(string) (string, error) {
	return func(date string) (string, error) {
		sp, err := mgr.GetByDate(date)
		if err != nil {
			return "", err
		}
		return sp.Content, nil
	}
}

func unlockPrivateInteractive(mgr *scratchpad.Manager, input io.Reader, output io.Writer, theme, title string) error {
	prompt, err := newTerminalPrompt(input, output)
	if err != nil {
		return err
	}
	return tui.UnlockNotes(tui.UnlockOptions{
		Input: prompt.input, Output: output.(*os.File), Theme: theme, Title: title,
		IsUnlocked: mgr.IsUnlocked, Unlock: mgr.Unlock, Lock: mgr.Lock,
	})
}

func editPrivateAndSave(mgr *scratchpad.Manager, pickedDate string, preference ...string) error {
	theme := tui.ThemePrefAuto
	if len(preference) > 0 {
		theme = preference[0]
	}
	if !mgr.IsUnlocked() {
		if err := unlockPrivateInteractive(mgr, os.Stdin, os.Stderr, theme, "Unlock notes"); err != nil {
			return err
		}
	}
	var page *scratchpad.Scratchpad
	var err error
	if pickedDate == "" {
		page, err = mgr.GetToday()
	} else {
		page, err = mgr.GetByDate(pickedDate)
	}
	if err != nil {
		return fmt.Errorf("failed to load private scratchpad: %w", err)
	}
	return tui.EditPrivateWithTheme(page.Date, page.Content, page.AppliedTemplates, app.SaveEncrypted.Saver(mgr), mgr.SealRecovery, privateLoader(mgr), theme)
}
