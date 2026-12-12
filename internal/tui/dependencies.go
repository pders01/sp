package tui

import (
	"fmt"
	"strings"
)

// SetTemplateResolver defers normalization/trust validation until application is
// requested. The resolver configures SetTemplates on success and may be retried
// after failure. It must not execute template commands while resolving.
func (a *App) SetTemplateResolver(resolve func() error) {
	a.templateResolver = resolve
	a.cal.templatesAvailable, a.nb.templatesAvailable = resolve != nil, resolve != nil
}

func (a *App) openTemplateChooser(date string) bool {
	if a.templateResolver != nil {
		if err := a.templateResolver(); err != nil {
			a.SetNotice(fmt.Sprintf("Templates unavailable: %v; browsing and ordinary editing remain available.", err))
			return true
		}
		a.templateResolver = nil
	}
	return a.startTemplateChooser(date)
}

func (a *App) SetConfigurationNotices(notices []string) {
	text := strings.Join(notices, "\n")
	a.cal.diagnostics, a.nb.diagnostics = text, text
	if text != "" {
		a.SetNotice(text)
	}
}

func diagnosticDetails(status, diagnostics string) string {
	if diagnostics == "" || strings.Contains(status, diagnostics) {
		return status
	}
	return status + "\nConfiguration warnings (still in effect):\n" + diagnostics
}

// SetNotice keeps configuration/action diagnostics available in both views and
// their expanded help instead of losing a warning behind the alternate screen.
func (a *App) SetNotice(message string) {
	a.cal.theme.SetStatus(message, 0)
	a.nb.theme.SetStatus(message, 0)
}
