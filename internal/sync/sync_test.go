package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

func TestSyncRenderCatalogContainsSortedEntries(t *testing.T) {
	targets := []languages.Language{
		{Code: "PT-BR", Name: "Portuguese (Brazil)"},
		{Code: "EN", Name: "English"},
		{Code: "DE", Name: "German"},
	}
	sources := []languages.Language{
		{Code: "PT", Name: "Portuguese"},
		{Code: "EN", Name: "English"},
		{Code: "DE", Name: "German"},
	}

	got := RenderCatalog(targets, sources)

	if !strings.Contains(got, `package languages`) {
		t.Errorf("catalog missing package clause:\n%s", got)
	}
	if !strings.Contains(got, `var catalog = []Language{`) {
		t.Errorf("catalog missing catalog var:\n%s", got)
	}
	if !strings.Contains(got, `var targetOnlyCodes = []string{`) {
		t.Errorf("catalog missing targetOnlyCodes var:\n%s", got)
	}
	if !strings.Contains(got, `{Code: "PT-BR", Name: "Portuguese (Brazil)"}`) {
		t.Errorf("catalog missing PT-BR entry:\n%s", got)
	}

	// Entries must appear sorted by lowercased name: English, German,
	// Portuguese (Brazil).
	enIdx := strings.Index(got, `{Code: "EN"`)
	deIdx := strings.Index(got, `{Code: "DE"`)
	ptIdx := strings.Index(got, `{Code: "PT-BR"`)
	if !(enIdx >= 0 && enIdx < deIdx && deIdx < ptIdx) {
		t.Errorf("catalog entries not sorted by name (English=%d German=%d PT-BR=%d):\n%s",
			enIdx, deIdx, ptIdx, got)
	}
}

func TestSyncTargetOnlyCodes(t *testing.T) {
	targets := []languages.Language{
		{Code: "EN", Name: "English"},
		{Code: "PT-BR", Name: "Portuguese (Brazil)"},
		{Code: "ZH-HANS", Name: "Chinese (simplified)"},
		{Code: "PT", Name: "Portuguese"},
	}
	sources := []languages.Language{
		{Code: "EN", Name: "English"},
		{Code: "PT", Name: "Portuguese"},
		{Code: "FR", Name: "French"}, // present in sources but not targets
	}

	got := TargetOnlyCodes(targets, sources)
	want := []string{"PT-BR", "ZH-HANS"}
	if len(got) != len(want) {
		t.Fatalf("TargetOnlyCodes() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("TargetOnlyCodes() = %v, want %v (index %d)", got, want, i)
		}
	}
}

func TestSyncWritesCatalogFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.go")

	targets := []languages.Language{
		{Code: "EN", Name: "English"},
		{Code: "PT-BR", Name: "Portuguese (Brazil)"},
	}
	sources := []languages.Language{
		{Code: "EN", Name: "English"},
	}

	if err := WriteCatalog(path, targets, sources); err != nil {
		t.Fatalf("WriteCatalog() error = %v", err)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading written catalog: %v", err)
	}
	if string(contents) != RenderCatalog(targets, sources) {
		t.Errorf("written file does not match RenderCatalog output:\n%s", contents)
	}
	if !strings.Contains(string(contents), `{Code: "PT-BR"`) {
		t.Errorf("written catalog missing PT-BR entry:\n%s", contents)
	}
}
