package editorcore

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Check direct first-party imports in every production file, including files
// for other platforms. Only the CLI and integration tests wire concrete editors.
func TestEditorPackageBoundaries(t *testing.T) {
	const module = "github.com/pders01/sp/"
	allowed := map[string][]string{
		"editstate":     {"internal/scratchpad"},
		"editorcore":    nil,
		"editorsandbox": nil,
		"embeddedvim":   {"internal/editorcore"},
		"privateedit":   {"internal/editorcore", "internal/editorsandbox", "internal/editstate", "internal/scratchpad"},
		"editorterminal": {
			"internal/editorcore", "internal/editorsandbox", "internal/privateedit",
			"internal/scratchpad", "internal/tui", // Shared terminal transport.
		},
	}
	for pkg, imports := range allowed {
		dir := filepath.Join("..", pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, parseErr := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			for _, spec := range file.Imports {
				path, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					t.Fatal(unquoteErr)
				}
				if dep, local := strings.CutPrefix(path, module); local && !slices.Contains(imports, dep) {
					t.Errorf("unexpected production dependency in %s: %s", filepath.Join(dir, name), dep)
				}
			}
		}
	}
}
