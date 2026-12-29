package tui

import (
	"fmt"
	"io"
	"sort"

	"github.com/pders01/sp/internal/scratchpad"
)

// WriteRecoveryReport is called after the alternate screen is restored. Paths
// are quoted (including controls); note contents never appear.
func WriteRecoveryReport(out io.Writer, refs []scratchpad.RecoveryReference) {
	if len(refs) == 0 {
		return
	}
	fmt.Fprintln(out, "Retained recovery artifacts (may be earlier drafts; not permanent backups):")
	for _, ref := range refs {
		fmt.Fprintf(out, "  %s temporary editor buffer: %q\n", ref.Date, ref.Path)
	}
	fmt.Fprintln(out, "Discover recorded paths later: sp recover --list")
	fmt.Fprintln(out, "Review: sp recover --date <date> <file>")
	fmt.Fprintln(out, "Review before saving; no automatic merge. Temporary buffers may be removed by the OS.")
}

// SetRecoveryRecorder persists only buffer discovery metadata.
func (a *App) SetRecoveryRecorder(record, forget func(date, path string) error) {
	a.recordRecovery, a.forgetRecovery = record, forget
}

func (a *App) trackRecovery(ref scratchpad.RecoveryReference) {
	found := false
	for _, existing := range a.recoveries {
		found = found || existing == ref
	}
	if found && a.recoveryWarnings[ref.Path] == "" {
		return
	}
	if !found {
		a.recoveries = append(a.recoveries, ref)
	}
	if a.recordRecovery != nil {
		if a.recoveryWarnings == nil {
			a.recoveryWarnings = make(map[string]string)
		}
		if err := a.recordRecovery(ref.Date, ref.Path); err != nil {
			a.recoveryWarnings[ref.Path] = fmt.Sprintf("could not index retained buffer %q: %v; keep the reported path", ref.Path, err)
		} else {
			delete(a.recoveryWarnings, ref.Path)
		}
	}
}

func (a *App) consumedRecovery(date, path string) {
	found := false
	for i := len(a.recoveries) - 1; i >= 0; i-- {
		if a.recoveries[i].Date == date && a.recoveries[i].Path == path {
			found = true
			a.recoveries = append(a.recoveries[:i], a.recoveries[i+1:]...)
		}
	}
	delete(a.recoveryWarnings, path)
	if found && a.forgetRecovery != nil {
		if err := a.forgetRecovery(date, path); err != nil {
			if a.recoveryWarnings == nil {
				a.recoveryWarnings = make(map[string]string)
			}
			a.recoveryWarnings[path] = fmt.Sprintf("could not remove stale buffer reference %q: %v", path, err)
		}
	}
}

// ReportRecoveries never depends on the current status banner or active view.
func (a *App) ReportRecoveries(out io.Writer) {
	WriteRecoveryReport(out, a.recoveries)
	paths := make([]string, 0, len(a.recoveryWarnings))
	for path := range a.recoveryWarnings {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		fmt.Fprintln(out, "sp:", a.recoveryWarnings[path])
	}
}
