package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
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

// TestOpenCreatesSchemaVersion2 covers the happy path: a database path that
// does not exist yet comes out migrated to version 2 with all eight columns.
func TestOpenCreatesSchemaVersion2(t *testing.T) {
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

// TestOpenIsIdempotentForVersion2 covers the everyday path: a database this
// package already migrated is reopened without being migrated again, and its
// rows survive.
func TestOpenIsIdempotentForVersion2(t *testing.T) {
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
	if _, err := db.Exec("PRAGMA user_version = 3"); err != nil {
		t.Fatalf("setting user_version returned error %v, want nil", err)
	}
	if err := db.Close(); err != nil {
		t.Errorf("closing seed database returned error %v, want nil", err)
	}

	_, err = Open(path)
	if err == nil {
		t.Fatal("Open succeeded on a version-3 database, want unsupported-version error")
	}

	var uve *UnsupportedSchemaVersionError
	if !errors.As(err, &uve) {
		t.Fatalf("error is %T (%v), want *UnsupportedSchemaVersionError", err, err)
	}
	if uve.Version != 3 {
		t.Errorf("Version = %d, want 3", uve.Version)
	}
	if uve.Supported != schemaVersion {
		t.Errorf("Supported = %d, want %d", uve.Supported, schemaVersion)
	}
}
