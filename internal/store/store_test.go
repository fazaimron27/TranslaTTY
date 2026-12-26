package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

// v1Schema is the pre-v2 translations table FluenTUI wrote before the
// detected_source_lang, formality, and inserted_at columns existed.
const v1Schema = `CREATE TABLE translations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_lang TEXT NOT NULL,
	target_lang TEXT NOT NULL,
	source_text TEXT NOT NULL,
	translated_text TEXT NOT NULL
)`

// seedV1 writes a pre-v2 database at path: the old table plus whatever rows
// the caller wants in it. The schema version is left at 0 so Open treats the
// file as needing a migration.
func seedV1(t *testing.T, path string, rows []string) {
	t.Helper()

	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatalf("sql.Open(%q) returned error %v, want nil", path, err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing seed database returned error %v, want nil", err)
		}
	}()

	if _, err := db.Exec(v1Schema); err != nil {
		t.Fatalf("seeding v1 schema returned error %v, want nil", err)
	}
	for _, row := range rows {
		if _, err := db.Exec(row); err != nil {
			t.Errorf("seeding row %q returned error %v, want nil", row, err)
		}
	}
}

// userVersion reads PRAGMA user_version from an open store.
func userVersion(t *testing.T, db *sql.DB) int {
	t.Helper()

	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("PRAGMA user_version returned error %v, want nil", err)
	}
	return version
}

// columnNames returns the column names of an open table, in the order SQLite
// reports them from PRAGMA table_info.
func columnNames(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()

	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatalf("PRAGMA table_info(%s) returned error %v, want nil", table, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("closing table_info rows returned error %v, want nil", err)
		}
	}()

	var names []string
	for rows.Next() {
		var (
			cid     int
			name    string
			typ     string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scanning table_info row returned error %v, want nil", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating table_info rows returned error %v, want nil", err)
	}
	return names
}

// countRows returns the number of rows in a table.
func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatalf("counting rows in %s returned error %v, want nil", table, err)
	}
	return count
}

// closeStore closes a store and fails the test when Close reports an error.
func closeStore(t *testing.T, s *Store) {
	t.Helper()

	if err := s.Close(); err != nil {
		t.Errorf("Close() returned error %v, want nil", err)
	}
}

// TestOpenCreatesMigratedSchema covers the happy path: a database path that
// does not exist yet comes out migrated to the current schema version with
// all eight translations columns.
func TestOpenCreatesMigratedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	if got := userVersion(t, s.db); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}

	want := []string{
		"id",
		"source_lang",
		"target_lang",
		"source_text",
		"translated_text",
		"detected_source_lang",
		"formality",
		"inserted_at",
	}
	got := columnNames(t, s.db, "translations")
	if len(got) != len(want) {
		t.Fatalf("translations has %d columns %v, want %d %v", len(got), got, len(want), want)
	}
	for i, name := range want {
		if got[i] != name {
			t.Errorf("column %d = %q, want %q", i, got[i], name)
		}
	}

	// The cache key is enforced by a unique index; verify it survived creation.
	var name string
	err = s.db.QueryRow(
		"SELECT name FROM sqlite_master WHERE type = 'index' AND name = 'translations_cache_idx'",
	).Scan(&name)
	if err != nil {
		t.Errorf("translations_cache_idx missing: %v", err)
	}
}

// TestMigrationSeedsLanguagesTable covers the v3 migration on a fresh
// database: the languages table is created with the expected columns and
// seeded from the compiled catalog.
func TestMigrationSeedsLanguagesTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	// The languages table exists with the expected columns.
	want := []string{"code", "name", "target_only"}
	got := columnNames(t, s.db, "languages")
	if len(got) != len(want) {
		t.Fatalf("languages has %d columns %v, want %d %v", len(got), got, len(want), want)
	}
	for i, name := range want {
		if got[i] != name {
			t.Errorf("column %d = %q, want %q", i, got[i], name)
		}
	}

	// The table is seeded with the compiled catalog.
	if got, want := countRows(t, s.db, "languages"), len(languages.Seed()); got != want {
		t.Errorf("languages row count = %d, want %d", got, want)
	}

	// Spot-check a source language and a target-only language.
	var (
		name string
		only int
	)
	err = s.db.QueryRow(`SELECT name, target_only FROM languages WHERE code = 'EN'`).Scan(&name, &only)
	if err != nil {
		t.Fatalf("reading EN row returned error %v, want nil", err)
	}
	if name != "English" || only != 0 {
		t.Errorf("EN row = (%q, %d), want (English, 0)", name, only)
	}

	err = s.db.QueryRow(`SELECT name, target_only FROM languages WHERE code = 'ZH-HANS'`).Scan(&name, &only)
	if err != nil {
		t.Fatalf("reading ZH-HANS row returned error %v, want nil", err)
	}
	if name != "Chinese (simplified)" || only != 1 {
		t.Errorf("ZH-HANS row = (%q, %d), want (Chinese (simplified), 1)", name, only)
	}
}

// TestMigrationSeedsLanguagesTableFromV2 covers the upgrade path the design
// calls out: a v2 database (translations table, user_version 2, no languages
// table) is migrated to v3 with the languages table created and seeded, and
// re-running the migration is idempotent.
func TestMigrationSeedsLanguagesTableFromV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	// Build a v2 database: the full translations table, user_version = 2, and
	// deliberately no languages table.
	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatalf("sql.Open(%q) returned error %v, want nil", path, err)
	}
	if _, err := db.Exec(createTableSQL); err != nil {
		t.Fatalf("creating v2 translations table returned error %v, want nil", err)
	}
	if _, err := db.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatalf("setting user_version returned error %v, want nil", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("closing seed database returned error %v, want nil", err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	if got := userVersion(t, s.db); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}

	// The migration created and seeded the languages table.
	if got, want := countRows(t, s.db, "languages"), len(languages.Seed()); got != want {
		t.Errorf("languages row count = %d, want %d", got, want)
	}

	// Re-opening is idempotent: the seed uses INSERT OR IGNORE, so the rows
	// are neither duplicated nor errored on a second pass.
	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopening %q returned error %v, want nil", path, err)
	}
	defer closeStore(t, second)
	if got, want := countRows(t, second.db, "languages"), len(languages.Seed()); got != want {
		t.Errorf("languages row count after reopen = %d, want %d", got, want)
	}
}

// TestOpenMigratesOldSchema covers the upgrade path: a v1 table is left
// alone apart from the columns the newer schema adds, and the version is
// stamped to 2.
func TestOpenMigratesOldSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")
	seedV1(t, path, []string{
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'FR', 'hello', 'bonjour')`,
	})

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	if got := userVersion(t, s.db); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}

	for _, name := range []string{"detected_source_lang", "formality", "inserted_at"} {
		found := false
		for _, column := range columnNames(t, s.db, "translations") {
			if column == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("column %q was not added by the migration", name)
		}
	}

	// The pre-existing row keeps its values and picks up the new defaults.
	var (
		formality  string
		insertedAt string
		detected   sql.NullString
	)
	err = s.db.QueryRow(
		`SELECT formality, inserted_at, detected_source_lang FROM translations WHERE source_text = 'hello'`,
	).Scan(&formality, &insertedAt, &detected)
	if err != nil {
		t.Fatalf("reading migrated row returned error %v, want nil", err)
	}
	if formality != "default" {
		t.Errorf("formality = %q, want %q", formality, "default")
	}
	if insertedAt != "" {
		t.Errorf("inserted_at = %q, want empty string", insertedAt)
	}
	if detected.Valid {
		t.Errorf("detected_source_lang = %q, want NULL", detected.String)
	}
}

// TestOpenRejectsNonSQLiteFile covers the guard that stops TranslaTTY from
// happily creating tables in a file that belongs to something else.
func TestOpenRejectsNonSQLiteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")
	if err := os.WriteFile(path, []byte("not a database"), 0o644); err != nil {
		t.Fatalf("writing fixture returned error %v, want nil", err)
	}

	_, err := Open(path)
	if err == nil {
		t.Fatal("Open succeeded on a non-SQLite file, want InvalidSQLiteFile error")
	}

	var ife *InvalidSQLiteFileError
	if !errors.As(err, &ife) {
		t.Fatalf("error is %T (%v), want *InvalidSQLiteFileError", err, err)
	}
	if !errors.Is(err, ErrInvalidSQLiteFile) {
		t.Errorf("error %v does not match ErrInvalidSQLiteFile", err)
	}
	if ife.Path != path {
		t.Errorf("Path = %q, want %q", ife.Path, path)
	}
	if ife.Header != "not a database" {
		t.Errorf("Header = %q, want %q", ife.Header, "not a database")
	}
}

// TestOpenDeduplicatesRows covers the migration step that collapses repeated
// cache entries: only the highest id per cache key survives.
func TestOpenDeduplicatesRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")
	seedV1(t, path, []string{
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'FR', 'hello', 'bonjour')`,
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'FR', 'hello', 'salut')`,
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'FR', 'hello', 'coucou')`,
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'DE', 'hello', 'hallo')`,
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text) VALUES ('EN', 'FR', 'world', 'monde')`,
	})

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	if got, want := countRows(t, s.db, "translations"), 3; got != want {
		t.Errorf("row count = %d, want %d", got, want)
	}

	// The surviving row per key is the one with the highest id.
	var text string
	err = s.db.QueryRow(
		`SELECT translated_text FROM translations WHERE source_text = 'hello' AND target_lang = 'FR'`,
	).Scan(&text)
	if err != nil {
		t.Fatalf("reading surviving row returned error %v, want nil", err)
	}
	if text != "coucou" {
		t.Errorf("translated_text = %q, want %q", text, "coucou")
	}
}

// TestOpenIsIdempotentReopen covers the everyday path: a database this
// package already migrated is reopened without being migrated again, and its
// rows survive.
func TestOpenIsIdempotentReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	if _, err := first.db.Exec(
		`INSERT INTO translations (source_lang, target_lang, source_text, translated_text, formality, inserted_at)
		 VALUES ('EN', 'FR', 'hi', 'salut', 'formal', '2026-01-01T00:00:00Z')`,
	); err != nil {
		t.Fatalf("inserting row returned error %v, want nil", err)
	}
	closeStore(t, first)

	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopening %q returned error %v, want nil", path, err)
	}
	defer closeStore(t, second)

	if got := userVersion(t, second.db); got != schemaVersion {
		t.Errorf("user_version = %d, want %d", got, schemaVersion)
	}
	if got, want := countRows(t, second.db, "translations"), 1; got != want {
		t.Errorf("row count = %d, want %d", got, want)
	}
}

// TestLookupMissReturnsNil covers the cache-miss path: looking up a cache
// key that was never inserted reports (nil, nil), mirroring FluenTUI's
// :not_found reply, rather than an error.
func TestLookupMissReturnsNil(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	got, err := s.LookupTranslation("EN", "FR", "hello", "default")
	if err != nil {
		t.Fatalf("LookupTranslation returned error %v, want nil", err)
	}
	if got != nil {
		t.Errorf("LookupTranslation = %+v, want nil for a missing key", *got)
	}
}

// TestInsertThenLookupRoundTrip covers the happy path: a translation goes in
// and comes back out with every field intact, including the nullable
// DetectedSourceLang pointer.
func TestInsertThenLookupRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	detected := "EN"
	want := Translation{
		SourceLang:         "EN",
		TargetLang:         "FR",
		SourceText:         "hello",
		TranslatedText:     "bonjour",
		DetectedSourceLang: &detected,
		Formality:          "formal",
		InsertedAt:         "2026-01-01T00:00:00Z",
	}

	inserted, status, err := s.InsertTranslation(want)
	if err != nil {
		t.Fatalf("InsertTranslation returned error %v, want nil", err)
	}
	if status != InsertInserted {
		t.Errorf("InsertStatus = %v, want InsertInserted", status)
	}
	if inserted == nil {
		t.Fatal("InsertTranslation returned nil row, want the inserted row")
	}
	if inserted.ID == 0 {
		t.Errorf("ID = %d, want a row id", inserted.ID)
	}

	got, err := s.LookupTranslation(want.SourceLang, want.TargetLang, want.SourceText, want.Formality)
	if err != nil {
		t.Fatalf("LookupTranslation returned error %v, want nil", err)
	}
	if got == nil {
		t.Fatal("LookupTranslation returned nil, want the inserted row")
	}
	if got.ID != inserted.ID {
		t.Errorf("ID = %d, want %d (as inserted)", got.ID, inserted.ID)
	}
	if got.DetectedSourceLang != nil && inserted.DetectedSourceLang != nil &&
		*got.DetectedSourceLang != *inserted.DetectedSourceLang {
		t.Errorf("DetectedSourceLang = %q, want %q (as inserted)", *got.DetectedSourceLang, *inserted.DetectedSourceLang)
	}
	if got.SourceLang != want.SourceLang {
		t.Errorf("SourceLang = %q, want %q", got.SourceLang, want.SourceLang)
	}
	if got.TargetLang != want.TargetLang {
		t.Errorf("TargetLang = %q, want %q", got.TargetLang, want.TargetLang)
	}
	if got.SourceText != want.SourceText {
		t.Errorf("SourceText = %q, want %q", got.SourceText, want.SourceText)
	}
	if got.TranslatedText != want.TranslatedText {
		t.Errorf("TranslatedText = %q, want %q", got.TranslatedText, want.TranslatedText)
	}
	if got.DetectedSourceLang == nil {
		t.Errorf("DetectedSourceLang = nil, want a pointer to %q", detected)
	}
	if *got.DetectedSourceLang != detected {
		t.Errorf("DetectedSourceLang = %q, want %q", *got.DetectedSourceLang, detected)
	}
	if got.Formality != want.Formality {
		t.Errorf("Formality = %q, want %q", got.Formality, want.Formality)
	}
	if got.InsertedAt != want.InsertedAt {
		t.Errorf("InsertedAt = %q, want %q", got.InsertedAt, want.InsertedAt)
	}
}

// TestInsertDuplicateReturnsExistingWithOneRow covers the duplicate-safe
// insert: re-inserting the same cache key reports InsertExisting and leaves
// exactly one row, with the authoritative row returned both times.
func TestInsertDuplicateReturnsExistingWithOneRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	row := Translation{
		SourceLang:     "EN",
		TargetLang:     "FR",
		SourceText:     "hello",
		TranslatedText: "bonjour",
		Formality:      "default",
		InsertedAt:     "2026-01-01T00:00:00Z",
	}

	first, status, err := s.InsertTranslation(row)
	if err != nil {
		t.Fatalf("first InsertTranslation returned error %v, want nil", err)
	}
	if status != InsertInserted {
		t.Errorf("first insert status = %v, want InsertInserted", status)
	}

	second, status, err := s.InsertTranslation(row)
	if err != nil {
		t.Fatalf("second InsertTranslation returned error %v, want nil", err)
	}
	if status != InsertExisting {
		t.Errorf("second insert status = %v, want InsertExisting", status)
	}
	if second == nil || first == nil {
		t.Fatal("InsertTranslation returned a nil row, want the authoritative row")
	}
	if *second != *first {
		t.Errorf("second insert returned %+v, want the same row %+v", *second, *first)
	}

	if got, want := countRows(t, s.db, "translations"), 1; got != want {
		t.Errorf("row count = %d, want %d", got, want)
	}
}

// TestListHistoryNewestFirst covers the history query: rows come back newest
// first by inserted_at, breaking ties on id descending.
func TestListHistoryNewestFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) returned error %v, want nil", path, err)
	}
	defer closeStore(t, s)

	// Inserted oldest to newest; ListHistory must reverse that.
	inserted := []struct {
		text string
		ts   string
	}{
		{"three", "2026-01-01T00:00:00Z"},
		{"two", "2026-01-02T00:00:00Z"},
		{"one", "2026-01-03T00:00:00Z"},
	}
	wantTexts := []string{"one", "two", "three"}
	for _, row := range inserted {
		_, _, err := s.InsertTranslation(Translation{
			SourceLang:     "EN",
			TargetLang:     "FR",
			SourceText:     row.text,
			TranslatedText: "row " + row.text,
			Formality:      "default",
			InsertedAt:     row.ts,
		})
		if err != nil {
			t.Fatalf("inserting %q returned error %v, want nil", row.text, err)
		}
	}

	got, err := s.ListHistory(10)
	if err != nil {
		t.Fatalf("ListHistory returned error %v, want nil", err)
	}
	if len(got) != len(wantTexts) {
		t.Fatalf("ListHistory returned %d rows, want %d", len(got), len(wantTexts))
	}
	for i, want := range wantTexts {
		if got[i].SourceText != want {
			t.Errorf("row %d SourceText = %q, want %q", i, got[i].SourceText, want)
		}
	}
	if got[0].InsertedAt != "2026-01-03T00:00:00Z" {
		t.Errorf("newest row InsertedAt = %q, want 2026-01-03T00:00:00Z", got[0].InsertedAt)
	}

	// The limit is honored.
	limited, err := s.ListHistory(2)
	if err != nil {
		t.Fatalf("ListHistory(2) returned error %v, want nil", err)
	}
	if len(limited) != 2 {
		t.Errorf("ListHistory(2) returned %d rows, want 2", len(limited))
	}
}

// TestOpenRejectsUnsupportedSchemaVersion covers a database written by a
// newer build: this one should refuse it rather than risk writing over a
// schema it does not understand.
func TestOpenRejectsUnsupportedSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "translattey.db")
	seedV1(t, path, nil)

	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatalf("sql.Open(%q) returned error %v, want nil", path, err)
	}
	// schemaVersion is 3, so a version-4 database is from a newer build.
	if _, err := db.Exec("PRAGMA user_version = 4"); err != nil {
		t.Fatalf("setting user_version returned error %v, want nil", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("closing seed database returned error %v, want nil", err)
	}

	_, err = Open(path)
	if err == nil {
		t.Fatal("Open succeeded on a version-4 database, want unsupported-version error")
	}

	var uve *UnsupportedSchemaVersionError
	if !errors.As(err, &uve) {
		t.Fatalf("error is %T (%v), want *UnsupportedSchemaVersionError", err, err)
	}
	if uve.Version != 4 {
		t.Errorf("Version = %d, want 4", uve.Version)
	}
	if uve.Supported != schemaVersion {
		t.Errorf("Supported = %d, want %d", uve.Supported, schemaVersion)
	}
}
