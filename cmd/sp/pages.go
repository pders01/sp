package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/pders01/sp/internal/scratchpad"
	"github.com/spf13/cobra"
)

type managerFactory func() (*scratchpad.Manager, error)

func newMigrateCommand(factory managerFactory) *cobra.Command {
	var share bool
	cmd := &cobra.Command{
		Use:   "migrate <date> --share",
		Short: "Combine a reviewed legacy plaintext note and updates into one agent-readable page",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if !share {
				return errors.New("review the old note and remove secrets first; --share makes the entire day readable by agents")
			}
			if err := scratchpad.ValidateSharedDate(args[0]); err != nil {
				return err
			}
			mgr, err := factory()
			if err != nil {
				return err
			}
			return mgr.Migrate(args[0])
		},
	}
	cmd.Flags().BoolVar(&share, "share", false, "Allow agents to read the entire day")
	return cmd
}

func newAppendCommand(factory managerFactory) *cobra.Command {
	var section, source string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "append <date> --section <name> [--source <name>] -- '- bullet'...",
		Short: "Append bullets to a section of the daily page",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := scratchpad.ValidateAppend(args[0], section, source, args[1:]); err != nil {
				return err
			}
			mgr, err := factory()
			if err != nil {
				return err
			}
			result, err := mgr.AppendDetailed(args[0], section, source, args[1:])
			if err != nil {
				return err
			}
			if jsonOutput {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Report added and duplicate shared bullets as JSON")
	cmd.Flags().StringVar(&section, "section", "", "Section name")
	cmd.Flags().StringVar(&source, "source", "sp", "Self-reported contribution source (not authenticated)")
	_ = cmd.MarkFlagRequired("section")
	return cmd
}

func newReadCommand(factory managerFactory) *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use: "read <date>", Aliases: []string{"shared"}, Short: "Read the entire daily page",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			return scratchpad.ValidateSharedDate(args[0])
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			mgr, err := factory()
			if err != nil {
				return err
			}
			page, err := mgr.ReadShared(args[0])
			if err != nil {
				return err
			}
			if jsonOutput {
				state := "ok"
				if !page.Exists {
					state = "missing"
				} else if strings.TrimSpace(page.Content) == "" {
					state = "no_shared"
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
					Date    string `json:"date"`
					Status  string `json:"status"`
					Content string `json:"content"`
				}{page.Date, state, page.Content})
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), page.Content)
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Report page text and missing/empty state as JSON")
	return cmd
}
