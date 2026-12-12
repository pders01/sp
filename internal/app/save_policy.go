package app

import (
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// The reviewed policy is a store constraint. Its caption is display-only.
type SavePolicy bool

const (
	SavePlaintext SavePolicy = false
	SaveEncrypted SavePolicy = true
)

func (policy SavePolicy) Caption() string {
	if policy == SaveEncrypted {
		return "Saving encrypted"
	}
	return "Saving as plaintext"
}

func (policy SavePolicy) Saver(mgr *scratchpad.Manager) tui.Saver {
	return func(date, original, content string) error {
		return mgr.SaveContentWithPrivacyPolicy(date, original, content, policy == SaveEncrypted)
	}
}

func RecoverySavePolicy(mgr *scratchpad.Manager) (SavePolicy, error) {
	enabled, err := mgr.PrivacyEnabled()
	return SavePolicy(enabled), err
}
