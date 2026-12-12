package app

import (
	"errors"
	"fmt"

	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// PrivacyHooks supplies only public snapshots until the session is unlocked.
func PrivacyHooks(mgr *scratchpad.Manager) tui.PrivacyHooks {
	inspect := makeSharedInspector(mgr)
	return tui.PrivacyHooks{
		Inspect: inspect, IsUnlocked: mgr.IsUnlocked, Unlock: mgr.Unlock, Lock: mgr.Lock, AsyncUnlock: true,
		Load: func(date string) (tui.PrivatePage, error) {
			shared, err := inspect(date)
			if err != nil {
				return tui.PrivatePage{}, err
			}
			page := tui.PrivatePage{Shared: shared.Shared, HasPrivate: shared.HasPrivate, Locked: !mgr.IsUnlocked()}
			if page.Locked {
				return page, nil
			}
			private, err := mgr.GetByDate(date)
			if errors.Is(err, scratchpad.ErrLocked) {
				page.Locked = true
				return page, nil
			}
			if err != nil {
				return tui.PrivatePage{}, err
			}
			page.Private = private.Content
			page.Applied = append([]string(nil), private.AppliedTemplates...)
			return page, nil
		},
		Save: SaveEncrypted.Saver(mgr), Recover: mgr.SealRecovery,
	}
}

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
