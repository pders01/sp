package main

import (
	"fmt"
	"io"

	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

type appStartup struct {
	mode     tui.AppMode
	recovery *scratchpad.RecoveryReference
	notices  []string
}

func loadConfiguration(path string) (configuration *config.Config, diagnostics []string) {
	cfg, warnings, err := config.LoadWithDiagnostics(path)
	if err != nil {
		return config.Default(), []string{fmt.Sprintf("Configuration ignored: %v; using safe defaults.", err)}
	}
	notices := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		notices = append(notices, warning.Message)
	}
	return cfg, notices
}

func loadUIConfiguration() (configuration *config.Config, diagnostics []string) {
	path, err := config.DefaultPath()
	if err != nil {
		return config.Default(), []string{fmt.Sprintf("Configuration path unavailable: %v; using safe defaults.", err)}
	}
	return loadConfiguration(path)
}

func printConfigurationNotices(out io.Writer, notices []string) {
	for _, notice := range notices {
		fmt.Fprintln(out, "sp:", notice)
	}
}
