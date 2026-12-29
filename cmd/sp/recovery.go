package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/pders01/sp/internal/app"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
	"github.com/spf13/cobra"
)

func recordRetainedBuffer(mgr *scratchpad.Manager, date, path string, cause error) error {
	if err := mgr.RecordBufferRecovery(date, path); err != nil {
		return fmt.Errorf("%w; could not index recovery path: %v; keep the reported path", cause, err)
	}
	return cause
}

func newRecoverCommand(factory managerFactory) *cobra.Command {
	var list bool
	var day string
	cmd := &cobra.Command{
		Use:   "recover <file> --date YYYY-MM-DD | --list",
		Short: "List or review recovery before saving",
		Args: func(cmd *cobra.Command, args []string) error {
			if list {
				if cmd.Flags().Changed("date") {
					return errors.New("--list cannot be combined with --date")
				}
				return cobra.NoArgs(cmd, args)
			}
			parsed, err := time.Parse(time.DateOnly, day)
			if err != nil || parsed.Format(time.DateOnly) != day {
				return errors.New("--date must be YYYY-MM-DD")
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := factory()
			if err != nil {
				return err
			}
			if list {
				refs, listErr := mgr.ListRecoveries()
				if len(refs) == 0 && listErr == nil {
					fmt.Fprintln(cmd.OutOrStdout(), "No recorded recovery artifacts.")
				} else if len(refs) > 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "Recorded temporary paths may be stale.")
					tui.WriteRecoveryReport(cmd.OutOrStdout(), refs)
				}
				return listErr
			}
			path, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			cfg, notices := loadUIConfiguration()
			return runApp(mgr, cfg,
				app.ViewerOptions{Recovery: &scratchpad.RecoveryReference{Date: day, Path: path}, Notices: notices})
		},
	}
	cmd.Flags().BoolVar(&list, "list", false, "List recovery paths without reading note text")
	cmd.Flags().StringVar(&day, "date", "", "Review an editor buffer for this date")
	return cmd
}
