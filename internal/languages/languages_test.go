package languages

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// codes extracts the code field from a slice of languages, for readability in
// test assertions.
func codes(langs []Language) []string {
	out := make([]string, 0, len(langs))
	for _, l := range langs {
		out = append(out, l.Code)
	}
	return out
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestSourcesIncludesAutoAndExcludesTargetOnly(t *testing.T) {
	all := All()
	sources := Sources()

	if got := codes(sources); !contains(got, "auto") {
		t.Errorf("Sources() = %q, want it to include %q", got, "auto")
	}
	if sources[0] != (Language{Code: "auto", Name: "Automatic detection"}) {
		t.Errorf("Sources()[0] = %+v, want {auto Automatic detection}", sources[0])
	}

	if !contains(codes(all), "ZH-HANS") {
		t.Error(`All() should include target-only code "ZH-HANS"`)
	}
	if contains(codes(sources), "ZH-HANS") {
		t.Error(`Sources() should exclude target-only code "ZH-HANS"`)
	}

	// Every target-only code must be reachable as a target but never as a
	// source.
	srcSet := codes(sources)
	allSet := codes(all)
	for _, code := range targetOnlyCodes {
		if !contains(allSet, code) {
			t.Errorf("All() is missing target-only code %q", code)
		}
		if contains(srcSet, code) {
			t.Errorf("Sources() should exclude target-only code %q", code)
		}
	}
}

func TestFilterCaseInsensitiveSubstring(t *testing.T) {
	got := codes(Filter(KindTarget, " port"))

	want := []string{"PT-BR", "PT-PT", "PT"}
	if len(got) != len(want) {
		t.Fatalf("Filter(KindTarget, %q) = %q, want %d matches %q", " port", got, len(want), want)
	}
	for i, code := range want {
		if got[i] != code {
			t.Errorf("Filter(KindTarget, %q)[%d] = %q, want %q", " port", i, got[i], code)
		}
	}
}

func TestFilterMatchesCodeAndName(t *testing.T) {
	// Matches on code only: no catalog name contains "ceb".
	if got := codes(Filter(KindTarget, "CEB")); len(got) != 1 || got[0] != "CEB" {
		t.Errorf(`Filter(KindTarget, "CEB") = %q, want ["CEB"]`, got)
	}

	// Matches on name only.
	if got := codes(Filter(KindTarget, "japanese")); len(got) != 1 || got[0] != "JA" {
		t.Errorf(`Filter(KindTarget, "japanese") = %q, want ["JA"]`, got)
	}

	// An empty query returns the full picker list.
	if got, want := codes(Filter(KindSource, "   ")), codes(Sources()); len(got) != len(want) {
		t.Errorf("Filter(KindSource, %q) returned %d languages, want %d", "   ", len(got), len(want))
	}

	// No match yields an empty (non-nil) result.
	if got := Filter(KindTarget, "zzz-no-such-language"); len(got) != 0 {
		t.Errorf(`Filter(KindTarget, "zzz-no-such-language") = %q, want empty`, got)
	}
}

func TestForPicker(t *testing.T) {
	if got, want := codes(ForPicker(KindSource)), codes(Sources()); len(got) != len(want) {
		t.Errorf("ForPicker(KindSource) returned %d, want %d", len(got), len(want))
	}
	if got, want := codes(ForPicker(KindTarget)), codes(All()); len(got) != len(want) {
		t.Errorf("ForPicker(KindTarget) returned %d, want %d", len(got), len(want))
	}
}

func TestIndexReturnsZeroForUnknownCode(t *testing.T) {
	if got := Index("ZZ-UNKNOWN"); got != 0 {
		t.Errorf(`Index("ZZ-UNKNOWN") = %d, want 0`, got)
	}

	// A known code resolves to its 0-based position in All().
	all := All()
	for i, l := range all {
		if got := Index(l.Code); got != i {
			t.Fatalf("Index(%q) = %d, want %d", l.Code, got, i)
		}
	}
}

func TestAtBounds(t *testing.T) {
	all := All()

	for i, want := range all {
		got, ok := At(i)
		if !ok || got != want {
			t.Errorf("At(%d) = (%+v, %t), want (%+v, true)", i, got, ok, want)
		}
	}

	if got, ok := At(len(all)); ok || got != (Language{}) {
		t.Errorf("At(%d) past the end = (%+v, %t), want ({} , false)", len(all), got, ok)
	}
	if got, ok := At(-1); ok || got != (Language{}) {
		t.Errorf("At(-1) = (%+v, %t), want ({}, false)", got, ok)
	}
}

func TestCountMatchesCatalog(t *testing.T) {
	if got, want := Count(), len(All()); got != want {
		t.Errorf("Count() = %d, want %d", got, want)
	}
}

func TestSourceCodeSplitsRegionalVariant(t *testing.T) {
	cases := []struct{ in, want string }{
		{"PT-BR", "PT"},
		{"ZH-HANS", "ZH"},
		{"ES-419", "ES"},
		{"PT", "PT"},
		{"", ""},
	}
	for _, c := range cases {
		if got := SourceCode(c.in); got != c.want {
			t.Errorf("SourceCode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestValidSourceAndTarget(t *testing.T) {
	t.Run("targets", func(t *testing.T) {
		for _, code := range []string{"EN", "PT", "ZH-HANS", "EN-US", "ES-419"} {
			if !ValidTarget(code) {
				t.Errorf("ValidTarget(%q) = false, want true", code)
			}
		}
		// "auto" is a source sentinel, not a DeepL target code. Codes are
		// matched case-sensitively, as DeepL expects them.
		for _, code := range []string{"", "KL", "auto", "zh-hans", "en-us"} {
			if ValidTarget(code) {
				t.Errorf("ValidTarget(%q) = true, want false", code)
			}
		}
	})

	t.Run("sources", func(t *testing.T) {
		for _, code := range []string{"EN", "PT", "auto", "ZH"} {
			if !ValidSource(code) {
				t.Errorf("ValidSource(%q) = false, want true", code)
			}
		}
		// Target-only codes are valid targets but not valid sources.
		for _, code := range []string{"ZH-HANS", "PT-BR", "EN-US", "ES-419"} {
			if ValidSource(code) {
				t.Errorf("ValidSource(%q) = true for target-only code, want false", code)
			}
		}
		for _, code := range []string{"", "KL", "AUTO"} {
			if ValidSource(code) {
				t.Errorf("ValidSource(%q) = true, want false", code)
			}
		}
	})
}

// TestAllIsNotAliasedToCatalog guards against handing out the package's own
// slice, which a caller could then mutate.
func TestAllIsNotAliasedToCatalog(t *testing.T) {
	all := All()
	all[0] = Language{Code: "MUTATED", Name: "Mutated"}

	if catalog[0].Code == "MUTATED" {
		t.Error("All() returned a slice aliasing the catalog; callers can corrupt package state")
	}
}

// TestLoadCatalogPopulatesPackage covers the DB-backed loader: LoadCatalog
// reads the languages table into the package state, and the pure functions
// report the seeded catalog. The table is seeded from the compiled catalog,
// mirroring what the store migration does.
func TestLoadCatalogPopulatesPackage(t *testing.T) {
	// Preserve the compiled package state so later tests are unaffected.
	origCatalog, origTargetOnly := catalog, targetOnlyCodes
	defer func() {
		catalog, targetOnlyCodes = origCatalog, origTargetOnly
	}()

	seed := Seed()
	wantCount := len(seed)

	dbPath := filepath.Join(t.TempDir(), "translattey.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open(%q) returned error %v, want nil", dbPath, err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`CREATE TABLE languages (
		code TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		target_only INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatalf("creating languages table returned error %v, want nil", err)
	}

	// Seed the table with the compiled catalog, mirroring the migration.
	for _, row := range seed {
		flag := 0
		if row.TargetOnly {
			flag = 1
		}
		if _, err := db.Exec(
			`INSERT OR IGNORE INTO languages (code, name, target_only) VALUES (?, ?, ?)`,
			row.Code, row.Name, flag,
		); err != nil {
			t.Fatalf("seeding language %q returned error %v, want nil", row.Code, err)
		}
	}

	if err := LoadCatalog(db); err != nil {
		t.Fatalf("LoadCatalog() returned error %v, want nil", err)
	}

	// The loaded catalog matches the compiled seed.
	if got := Count(); got != wantCount {
		t.Errorf("Count() after LoadCatalog = %d, want %d", got, wantCount)
	}

	// Spot-check individual languages survived the round trip.
	byCode := make(map[string]Language, len(All()))
	for _, l := range All() {
		byCode[l.Code] = l
	}
	if got := byCode["EN"]; got != (Language{Code: "EN", Name: "English"}) {
		t.Errorf("All()[EN] = %+v, want {EN English}", got)
	}
	if got := byCode["ZH-HANS"]; got != (Language{Code: "ZH-HANS", Name: "Chinese (simplified)"}) {
		t.Errorf("All()[ZH-HANS] = %+v, want {ZH-HANS Chinese (simplified)}", got)
	}

	// The target-only flag round-trips: ZH-HANS is a valid target but not a
	// valid source, while EN is valid as both.
	if !ValidTarget("ZH-HANS") {
		t.Error(`ValidTarget("ZH-HANS") = false, want true`)
	}
	if ValidSource("ZH-HANS") {
		t.Error(`ValidSource("ZH-HANS") = true for target-only code, want false`)
	}
	if !ValidSource("EN") {
		t.Error(`ValidSource("EN") = false, want true`)
	}
}

// TestLoadCatalogErrorsOnEmptyTable covers the loader's guard: a languages
// table that exists but holds no rows is an error, not a silent empty catalog.
func TestLoadCatalogErrorsOnEmptyTable(t *testing.T) {
	origCatalog, origTargetOnly := catalog, targetOnlyCodes
	defer func() {
		catalog, targetOnlyCodes = origCatalog, origTargetOnly
	}()

	dbPath := filepath.Join(t.TempDir(), "empty.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open(%q) returned error %v, want nil", dbPath, err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`CREATE TABLE languages (
		code TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		target_only INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatalf("creating languages table returned error %v, want nil", err)
	}

	if err := LoadCatalog(db); err == nil {
		t.Error("LoadCatalog() = nil for an empty languages table, want an error")
	}
}
