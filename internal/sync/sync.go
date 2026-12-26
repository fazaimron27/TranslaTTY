// Package sync regenerates the bundled DeepL language catalog from the DeepL
// API, mirroring FluenTUI's mix fluentui.sync_languages task: target-only
// codes are the target languages DeepL never lists as sources, and the
// rendered catalog file replaces internal/languages/catalog.go wholesale.
package sync

import (
	"fmt"
	"go/format"
	"os"
	"sort"
	"strings"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

// catalogPath is where WriteCatalog expects the rendered catalog when callers
// use the default location; the CLI passes this in so the package stays free
// of repository-layout knowledge beyond the package clause.
const defaultOutput = "internal/languages/catalog.go"

// TargetOnlyCodes returns the target language codes that DeepL does not
// accept as sources, sorted alphabetically. A code qualifies when it appears
// in targets but not in sources.
func TargetOnlyCodes(targets, sources []languages.Language) []string {
	sourceCodes := make(map[string]bool, len(sources))
	for _, l := range sources {
		sourceCodes[l.Code] = true
	}

	var out []string
	for _, l := range targets {
		if !sourceCodes[l.Code] {
			out = append(out, l.Code)
		}
	}
	sort.Strings(out)
	return out
}

// RenderCatalog returns the full contents of the languages package's
// catalog.go: the catalog entries (targets sorted by lowercased name) and the
// target-only code list (TargetOnlyCodes of the two inputs).
func RenderCatalog(targets, sources []languages.Language) string {
	entries := append([]languages.Language(nil), targets...)
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	var b strings.Builder
	b.WriteString("package languages\n\n")
	b.WriteString("// Code mirrored from DeepL's supported-languages list; regional variants are included\n")
	b.WriteString("// because they are valid translation targets.\n")
	b.WriteString("var catalog = []Language{\n")
	for _, l := range entries {
		fmt.Fprintf(&b, "\t{Code: %q, Name: %q},\n", l.Code, l.Name)
	}
	b.WriteString("}\n\n")

	b.WriteString("// Codes that DeepL accepts only as translation targets, never as sources.\n")
	b.WriteString("var targetOnlyCodes = []string{\n")
	for _, code := range TargetOnlyCodes(targets, sources) {
		fmt.Fprintf(&b, "\t%q,\n", code)
	}
	b.WriteString("}\n")

	return b.String()
}

// WriteCatalog renders the catalog with RenderCatalog and writes it to path,
// creating parent directories as needed.
func WriteCatalog(path string, targets, sources []languages.Language) error {
	contents := RenderCatalog(targets, sources)

	source, err := format.Source([]byte(contents))
	if err != nil {
		return fmt.Errorf("sync: format catalog: %w", err)
	}

	if dir := dirOf(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("sync: create directory %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, source, 0o644); err != nil {
		return fmt.Errorf("sync: write %s: %w", path, err)
	}
	return nil
}

// DefaultOutput is the repository-relative path the CLI rewrites when it runs
// the sync.
const DefaultOutput = defaultOutput

// dirOf returns the directory portion of a path, empty when the path is bare.
func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			if i == 0 {
				return "/"
			}
			return path[:i]
		}
	}
	return ""
}
