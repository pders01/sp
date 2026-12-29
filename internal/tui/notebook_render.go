package tui

import "strings"

func (n *Notebook) renderMarkdown(text string) string {
	// renderDocument owns the two-cell margin; give it the full viewport.
	return renderDocument(text, n.theme.Style(), max(1, n.width))
}

func insetNotebookBody(body string) string {
	return "  " + strings.ReplaceAll(body, "\n", "\n  ")
}
