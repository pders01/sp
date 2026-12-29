// Package app composes the interactive notebook with its storage and editor
// dependencies. It does not interpret CLI flags or terminal input events.
package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/pders01/sp/internal/config"
	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/templates"
	"github.com/pders01/sp/internal/tui"
)

// configureTemplates defers validation until the user asks for templates.
func configureTemplates(view *tui.App, mgr *scratchpad.Manager, cfg *config.Config) {
	view.SetTemplateResolver(func() error {
		definitions, err := templateDefinitions(cfg)
		if err != nil {
			return err
		}
		options := make([]tui.DayTemplate, 0, len(definitions))
		for _, definition := range definitions {
			options = append(options, tui.DayTemplate{ID: definition.ID, Name: definition.Name})
		}
		view.SetTemplates(options, TemplateApplier(mgr, definitions))
		return nil
	})
}

func templateDefinitions(cfg *config.Config) ([]templates.Definition, error) {
	definitions := templates.Builtins()
	for _, configured := range cfg.Templates.Items {
		if len(configured.Command) > 0 && !cfg.Templates.AllowCommands {
			return nil, fmt.Errorf(
				"command template %q requires templates.allow_commands = true",
				configured.Name,
			)
		}
		definitions = append(definitions, templates.Definition{
			ID:      configured.ID,
			Name:    configured.Name,
			File:    configured.File,
			Command: configured.Command,
		})
	}
	return templates.Normalize(definitions)
}

func TemplateApplier(mgr *scratchpad.Manager, definitions []templates.Definition) tui.TemplateApplier {
	byID := make(map[string]templates.Definition, len(definitions))
	for _, definition := range definitions {
		byID[definition.ID] = definition
	}
	return func(ctx context.Context, date string, selections []tui.TemplateSelection) (tui.TemplateApplyResult, error) {
		if _, err := mgr.GetByDate(date); err != nil {
			return tui.TemplateApplyResult{}, err
		}
		sections := make([]templates.Section, 0, len(selections))
		for _, selection := range selections {
			definition, ok := byID[selection.ID]
			if !ok {
				return tui.TemplateApplyResult{}, fmt.Errorf("unknown template %q", selection.ID)
			}
			section, renderErr := templates.RenderContext(ctx, definition, date)
			if renderErr != nil {
				return tui.TemplateApplyResult{}, renderErr
			}
			section.Force = selection.Force
			sections = append(sections, section)
		}
		if contextErr := ctx.Err(); contextErr != nil {
			return tui.TemplateApplyResult{}, contextErr
		}
		sp, err := mgr.ApplyTemplateSections(date, sections)
		if err != nil && (!errors.Is(err, scratchpad.ErrDurabilityUnconfirmed) || sp == nil) {
			return tui.TemplateApplyResult{}, err
		}
		return tui.TemplateApplyResult{Content: sp.Content, Applied: sp.AppliedTemplates, Published: err != nil}, err
	}
}
