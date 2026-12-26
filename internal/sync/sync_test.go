package sync

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// TestSyncUpsertsLanguages simulates a sync — a mocked DeepL fetch — and
// verifies UpsertLanguages replaces the languages table with the fetched
// catalog, flagging target-only codes and preserving names.
func TestSyncUpsertsLanguages(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "translattey.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open(%q) returned error %v, want nil", dbPath, err)
	}
	defer func() { _ = st.Close() }()

	// Mocked DeepL fetch: targets include codes the sources never list.
	targets := []languages.Language{
		{Code: "EN", Name: "English"},
		{Code: "PT-BR", Name: "Portuguese (Brazilian)"},
		{Code: "ZH-HANS", Name: "Chinese (simplified)"},
		{Code: "FR", Name: "French"},
	}
	sources := []languages.Language{
		{Code: "EN", Name: "English"},
		{Code: "PT", Name: "Portuguese"},
		{Code: "FR", Name: "French"},
	}

	if err := UpsertLanguages(st.DB(), targets, sources); err != nil {
		t.Fatalf("UpsertLanguages() returned error %v, want nil", err)
	}

	rows, err := st.DB().Query(`SELECT code, name, target_only FROM languages ORDER BY rowid`)
	if err != nil {
		t.Fatalf("querying languages table returned error %v, want nil", err)
	}
	defer func() { _ = rows.Close() }()

	type row struct {
		name string
		only int
	}
	got := make(map[string]row)
	var order []string
	for rows.Next() {
		var (
			code string
			r    row
		)
		if err := rows.Scan(&code, &r.name, &r.only); err != nil {
			t.Fatalf("scanning languages row returned error %v, want nil", err)
		}
		got[code] = r
		order = append(order, code)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating languages rows returned error %v, want nil", err)
	}

	// Every target language is present, and nothing else is.
	if len(got) != len(targets) {
		t.Errorf("languages table has %d rows, want %d", len(got), len(targets))
	}

	// Target-only codes (in targets but not sources) are flagged 1; the rest 0.
	wantOnly := map[string]int{"EN": 0, "PT-BR": 1, "ZH-HANS": 1, "FR": 0}
	for code, wantFlag := range wantOnly {
		r, ok := got[code]
		if !ok {
			t.Errorf("languages table is missing code %q", code)
			continue
		}
		if r.only != wantFlag {
			t.Errorf("target_only for %q = %d, want %d", code, r.only, wantFlag)
		}
	}

	// Names are preserved.
	if r := got["EN"]; r.name != "English" {
		t.Errorf("name for EN = %q, want %q", r.name, "English")
	}

	// Rows are written sorted by lowercased name, so the table's row order is
	// deterministic: Chinese (simplified), English, French, Portuguese (Brazilian).
	wantOrder := []string{"ZH-HANS", "EN", "FR", "PT-BR"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Errorf("insert order = %v, want %v", order, wantOrder)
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
