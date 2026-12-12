package main

import (
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// The reviewed policy is a store constraint. Its caption is display-only.
type savePolicy bool

const (
	savePlaintext savePolicy = false
	saveEncrypted savePolicy = true
)

func (p savePolicy) caption() string {
	if p == saveEncrypted {
		return "Saving encrypted"
	}
	return "Saving as plaintext"
}

func makePolicySaver(mgr *scratchpad.Manager, policy savePolicy) tui.Saver {
	return func(date, original, content string) error {
		return mgr.SaveContentWithPrivacyPolicy(date, original, content, policy == saveEncrypted)
	}
}

func recoverySavePolicy(mgr *scratchpad.Manager) (savePolicy, error) {
	enabled, err := mgr.PrivacyEnabled()
	return savePolicy(enabled), err
}
