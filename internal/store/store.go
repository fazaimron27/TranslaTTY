// Package store provides the SQLite-backed translation cache TranslaTTY keeps
// in its config directory.
//
// The schema, the migration steps, and the file guard mirror FluenTUI's
// FluenTUI.Database module so a database written by either application opens
// cleanly in the other: one translations table, a unique index over the cache
// key, and upgrades driven by PRAGMA user_version.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

// schemaVersion is the PRAGMA user_version this package migrates databases to.
// Version 3 adds the languages table, which holds the DeepL language catalog.
const schemaVersion = 3

// driverName is the database/sql name the modernc.org/sqlite driver
// registers itself under.
const driverName = "sqlite"

// sqliteHeaderMagic is the 16-byte prefix every SQLite database file starts
// with. A file that does not begin with it is not ours to migrate.
const sqliteHeaderMagic = "SQLite format 3\x00"

// dirPerm is the mode used when creating the database's parent directory,
// matching paths.EnsureConfigDir.
const dirPerm = os.FileMode(0o755)

// The statements below are the migration body, kept as constants so the SQL is
// readable in one place. They match FluenTUI's @create_table_sql,
// @create_index_sql, and deduplicate/1.
const (
	createTableSQL = `CREATE TABLE IF NOT EXISTS translations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_lang TEXT NOT NULL,
	target_lang TEXT NOT NULL,
	source_text TEXT NOT NULL,
	translated_text TEXT NOT NULL,
	detected_source_lang TEXT,
	formality TEXT NOT NULL,
	inserted_at TEXT NOT NULL
)`

	createIndexSQL = `CREATE UNIQUE INDEX IF NOT EXISTS translations_cache_idx
	ON translations (source_lang, target_lang, source_text, formality)`

	dropIndexSQL = "DROP INDEX IF EXISTS translations_cache_idx"

	dedupeSQL = `DELETE FROM translations
	WHERE id NOT IN (
		SELECT MAX(id)
		FROM translations
		GROUP BY source_lang, target_lang, source_text, formality
	)`

	tableInfoSQL = "PRAGMA table_info(translations)"

	userVersionSQL = "PRAGMA user_version"

	// translationColumns is the shared projection for reads: the full row in
	// the column order the scan helpers below expect.
	translationColumns = `id, source_lang, target_lang, source_text, translated_text,
		detected_source_lang, formality, inserted_at`

	// lookupSQL finds the most recent translation for a cache key, mirroring
	// FluenTUI's lookup which orders by recency so a re-inserted key wins.
	lookupSQL = `SELECT ` + translationColumns + ` FROM translations
	WHERE source_lang = ? AND target_lang = ? AND source_text = ? AND formality = ?
	ORDER BY inserted_at DESC, id DESC LIMIT 1`

	insertSQL = `INSERT OR IGNORE INTO translations (
		source_lang, target_lang, source_text, translated_text,
		detected_source_lang, formality, inserted_at
	) VALUES (?, ?, ?, ?, ?, ?, ?)`

	changesSQL = "SELECT changes()"

	listHistorySQL = `SELECT ` + translationColumns + ` FROM translations
	ORDER BY inserted_at DESC, id DESC LIMIT ?`

	// createLanguagesTableSQL is the v3 addition: the DeepL language catalog
	// lives in the database rather than a compiled Go file.
	createLanguagesTableSQL = `CREATE TABLE IF NOT EXISTS languages (
	code TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	target_only INTEGER NOT NULL DEFAULT 0
)`

	// seedLanguageSQL inserts one catalog row, ignoring a row that is already
	// present so re-running the migration is a no-op rather than an error.
	seedLanguageSQL = `INSERT OR IGNORE INTO languages (code, name, target_only) VALUES (?, ?, ?)`
)

// columnMigrations names the columns added after the original schema, paired
// with the ALTER TABLE that adds them. They are applied in this order, and
// only when PRAGMA table_info reports the column missing.
var columnMigrations = []struct {
	name string
	ddl  string
}{
	{"detected_source_lang", "ALTER TABLE translations ADD COLUMN detected_source_lang TEXT"},
	{"formality", "ALTER TABLE translations ADD COLUMN formality TEXT NOT NULL DEFAULT 'default'"},
	{"inserted_at", "ALTER TABLE translations ADD COLUMN inserted_at TEXT NOT NULL DEFAULT ''"},
}

// ErrInvalidSQLiteFile is the sentinel behind *InvalidSQLiteFileError, so
// callers can test for it with errors.Is without naming the type.
var ErrInvalidSQLiteFile = errors.New("not a SQLite database file")

// InvalidSQLiteFileError reports that the path exists and is non-empty but
// does not start with the SQLite header, so migrating it would corrupt
// whatever lives there.
type InvalidSQLiteFileError struct {
	// Path is the rejected file.
	Path string
	// Header holds the bytes actually read from the start of the file, which
	// is what made the file unacceptable.
	Header string
}

func (e *InvalidSQLiteFileError) Error() string {
	return fmt.Sprintf("invalid SQLite file %s: header is %q, want %q", e.Path, e.Header, sqliteHeaderMagic)
}

// Unwrap reports ErrInvalidSQLiteFile for errors.Is.
func (e *InvalidSQLiteFileError) Unwrap() error { return ErrInvalidSQLiteFile }

// DirError reports that the directory holding the database could not be
// created.
type DirError struct {
	// Path is the directory that could not be created.
	Path string
	// Err is the underlying filesystem error.
	Err error
}

func (e *DirError) Error() string {
	return fmt.Sprintf("unable to create database directory %s: %v", e.Path, e.Err)
}

// Unwrap exposes the underlying filesystem error to errors.Is/As.
func (e *DirError) Unwrap() error { return e.Err }

// OpenError reports that the database could not be opened, connected to, or
// migrated.
type OpenError struct {
	// Path is the database file.
	Path string
	// Err is the underlying error, which may itself be a *MigrateError.
	Err error
}

func (e *OpenError) Error() string {
	return fmt.Sprintf("unable to open database %s: %v", e.Path, e.Err)
}

// Unwrap exposes the underlying error to errors.Is/As.
func (e *OpenError) Unwrap() error { return e.Err }

// MigrateError reports a failed migration step.
type MigrateError struct {
	// Step describes the statement or read that failed.
	Step string
	// Err is the underlying database error.
	Err error
}

func (e *MigrateError) Error() string {
	return fmt.Sprintf("migrate %s: %v", e.Step, e.Err)
}

// Unwrap exposes the underlying database error to errors.Is/As.
func (e *MigrateError) Unwrap() error { return e.Err }

// UnsupportedSchemaVersionError reports a database whose user_version is
// newer than this package knows how to read.
type UnsupportedSchemaVersionError struct {
	// Version is the user_version found in the file.
	Version int
	// Supported is the highest version this package understands.
	Supported int
}

func (e *UnsupportedSchemaVersionError) Error() string {
	return fmt.Sprintf("unsupported schema version %d, this build supports up to %d", e.Version, e.Supported)
}

// Translation is one cached translation, shaped like the rows of the
// translations table and FluenTUI's FluenTUI.Translation struct.
type Translation struct {
	// ID is the row id.
	ID int64
	// SourceLang is the language the original text was written in, or "auto".
	SourceLang string
	// TargetLang is the language the translation is written in.
	TargetLang string
	// SourceText is the original text.
	SourceText string
	// TranslatedText is the translation.
	TranslatedText string
	// DetectedSourceLang is the language DeepL actually detected, and is nil
	// when the source language was given explicitly.
	DetectedSourceLang *string
	// Formality is the formality the translation was requested with.
	Formality string
	// InsertedAt is the timestamp the row was stored at.
	InsertedAt string
}

// Store is an open SQLite translation cache.
type Store struct {
	// db is the pooled database handle.
	db *sql.DB
	// path is the file the database lives in.
	path string
}

// Open opens the SQLite database at path and migrates it to the current
// schema version.
//
// It creates the parent directory if needed, rejects an existing non-empty
// file that does not start with the SQLite header, and then either stamps the
// version or runs the migration in a single transaction. A path that does not
// exist yet is fine: the database is created on first use.
//
// The path is passed to the modernc.org/sqlite driver as a DSN, so a path
// containing a "?" is read as the start of driver options.
func Open(path string) (*Store, error) {
	if err := ensureDir(path); err != nil {
		return nil, err
	}
	if err := validateDatabaseFile(path); err != nil {
		return nil, err
	}

	db, err := sql.Open(driverName, path)
	if err != nil {
		return nil, &OpenError{Path: path, Err: err}
	}

	// sql.Open is lazy, so Ping forces the connection and turns a bad path or
	// an unreadable file into an error here rather than at the first query.
	if err := db.PingContext(context.Background()); err != nil {
		db.Close()
		return nil, &OpenError{Path: path, Err: err}
	}

	if err := migrate(db); err != nil {
		db.Close()
		return nil, &OpenError{Path: path, Err: err}
	}

	return &Store{db: db, path: path}, nil
}

// Path returns the file the database lives in.
func (s *Store) Path() string { return s.path }

// Close releases the database handle. Closing twice returns the error
// database/sql reports for the second call.
func (s *Store) Close() error { return s.db.Close() }

// DB returns the underlying database handle. Callers use it for queries that
// live outside the translation-cache API, such as loading the language
// catalog via languages.LoadCatalog or refreshing it via sync.UpsertLanguages.
func (s *Store) DB() *sql.DB { return s.db }

// InsertStatus says whether InsertTranslation wrote a new row or found one
// already there.
type InsertStatus int

const (
	// InsertInserted means the INSERT wrote a new row (changes() == 1).
	InsertInserted InsertStatus = iota
	// InsertExisting means the unique index rejected the insert because the
	// cache key was already present.
	InsertExisting
)

// LookupTranslation returns the most recent translation matching the cache
// key, or (nil, nil) when no row matches — the cache-miss case mirrors
// FluenTUI's :not_found reply rather than an error.
func (s *Store) LookupTranslation(sourceLang, targetLang, sourceText, formality string) (*Translation, error) {
	var t Translation
	var detected sql.NullString
	err := s.db.QueryRow(
		lookupSQL, sourceLang, targetLang, sourceText, formality,
	).Scan(&t.ID, &t.SourceLang, &t.TargetLang, &t.SourceText, &t.TranslatedText,
		&detected, &t.Formality, &t.InsertedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	t.DetectedSourceLang = nullStringPtr(detected)
	return &t, nil
}

// InsertTranslation stores t unless its cache key already exists, then
// returns the authoritative row for that key — freshly inserted or already
// present — along with which of the two happened.
//
// The insert, the changes() read, and the re-fetch run in one transaction so
// they share a single SQLite connection: changes() is per-connection, so
// issuing them on pooled connections separately could report another
// statement's change count.
func (s *Store) InsertTranslation(t Translation) (*Translation, InsertStatus, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		insertSQL, t.SourceLang, t.TargetLang, t.SourceText, t.TranslatedText,
		t.DetectedSourceLang, t.Formality, t.InsertedAt,
	); err != nil {
		return nil, 0, err
	}

	var changes int
	if err := tx.QueryRow(changesSQL).Scan(&changes); err != nil {
		return nil, 0, err
	}
	status := InsertExisting
	if changes == 1 {
		status = InsertInserted
	}

	stored, err := scanTranslation(tx.QueryRow(
		lookupSQL, t.SourceLang, t.TargetLang, t.SourceText, t.Formality,
	))
	if err != nil {
		return nil, 0, err
	}
	if stored == nil {
		// Unreachable: INSERT OR IGNORE either wrote the row or the key
		// already existed, and both leave a row for the lookup to find.
		return nil, 0, fmt.Errorf("inserted row for %s/%s %q (%s) not found after insert",
			t.SourceLang, t.TargetLang, t.SourceText, t.Formality)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return stored, status, nil
}

// ListHistory returns up to limit translations, newest first by inserted_at,
// breaking ties on id descending.
func (s *Store) ListHistory(limit int) ([]Translation, error) {
	rows, err := s.db.Query(listHistorySQL, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Translation
	for rows.Next() {
		t, err := scanTranslation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// rowScanner is the subset of *sql.Row and *sql.DB the row scanners share.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanTranslation scans one row of the shared translation projection,
// turning a NULL detected_source_lang into a nil pointer. It returns
// (nil, nil) when the query matched no rows.
func scanTranslation(row rowScanner) (*Translation, error) {
	var (
		t        Translation
		detected sql.NullString
	)
	err := row.Scan(&t.ID, &t.SourceLang, &t.TargetLang, &t.SourceText, &t.TranslatedText,
		&detected, &t.Formality, &t.InsertedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	t.DetectedSourceLang = nullStringPtr(detected)
	return &t, nil
}

// nullStringPtr converts a sql.NullString into a *string, preserving the
// distinction between NULL and the empty string.
func nullStringPtr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	s := n.String
	return &s
}

// ensureDir creates the directory holding the database, mirroring the
// File.mkdir_p step of FluenTUI's init.
func ensureDir(path string) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return &DirError{Path: dir, Err: err}
	}
	return nil
}

// validateDatabaseFile accepts a missing or empty file and rejects a file
// whose first bytes are not the SQLite header. A missing file is the common
// case on a first run, and an empty one is what SQLite leaves behind before
// the first write.
func validateDatabaseFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return &OpenError{Path: path, Err: err}
	}
	if info.Size() == 0 {
		return nil
	}

	f, err := os.Open(path)
	if err != nil {
		return &OpenError{Path: path, Err: err}
	}
	defer f.Close()

	buf := make([]byte, len(sqliteHeaderMagic))
	n, err := io.ReadFull(f, buf)
	// A file shorter than the header is short-read rather than an I/O failure;
	// the comparison below still rejects it.
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return &OpenError{Path: path, Err: err}
	}
	if header := string(buf[:n]); header != sqliteHeaderMagic {
		return &InvalidSQLiteFileError{Path: path, Header: header}
	}
	return nil
}

// migrate brings a database up to schemaVersion. Databases already at the
// current version are left untouched; anything older is migrated inside one
// transaction so a failure part-way through cannot leave a half-migrated file.
func migrate(db *sql.DB) error {
	version, err := schemaVersionOf(db)
	if err != nil {
		return err
	}
	if err := validateSchemaVersion(version); err != nil {
		return err
	}
	if version == schemaVersion {
		return nil
	}

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return &MigrateError{Step: "begin transaction", Err: err}
	}
	if err := migrateSteps(tx); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return &MigrateError{Step: "commit transaction", Err: err}
	}
	return nil
}

// migrateSteps runs the migration body in order: create the translations
// table, add any columns the older schema lacks, create and seed the languages
// table, drop the old index so the deduplicated table can be re-indexed,
// collapse duplicate cache entries, recreate the index, and stamp the version.
func migrateSteps(tx *sql.Tx) error {
	if _, err := tx.Exec(createTableSQL); err != nil {
		return &MigrateError{Step: "create translations table", Err: err}
	}

	if err := addMissingColumns(tx); err != nil {
		return err
	}

	if _, err := tx.Exec(createLanguagesTableSQL); err != nil {
		return &MigrateError{Step: "create languages table", Err: err}
	}

	if err := seedLanguages(tx); err != nil {
		return err
	}

	steps := []struct {
		step string
		stmt string
	}{
		{"drop stale cache index", dropIndexSQL},
		{"deduplicate translations", dedupeSQL},
		{"create cache index", createIndexSQL},
		{"stamp schema version", fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)},
	}
	for _, s := range steps {
		if _, err := tx.Exec(s.stmt); err != nil {
			return &MigrateError{Step: s.step, Err: err}
		}
	}
	return nil
}

// seedLanguages inserts the compiled catalog seed rows into the languages
// table. Each row uses INSERT OR IGNORE, so a database that already holds the
// rows (a re-run of the migration) neither duplicates nor errors.
func seedLanguages(tx *sql.Tx) error {
	for _, row := range languages.Seed() {
		flag := 0
		if row.TargetOnly {
			flag = 1
		}
		if _, err := tx.Exec(seedLanguageSQL, row.Code, row.Name, flag); err != nil {
			return &MigrateError{Step: "seed languages", Err: err}
		}
	}
	return nil
}

// schemaVersionOf reads PRAGMA user_version.
func schemaVersionOf(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow(userVersionSQL).Scan(&version); err != nil {
		return 0, &MigrateError{Step: userVersionSQL, Err: err}
	}
	return version, nil
}

// validateSchemaVersion rejects a database written by a newer TranslaTTY than
// this one, where the schema may hold columns this build does not know about.
func validateSchemaVersion(version int) error {
	if version <= schemaVersion {
		return nil
	}
	return &UnsupportedSchemaVersionError{Version: version, Supported: schemaVersion}
}

// addMissingColumns runs each ALTER TABLE whose column PRAGMA table_info does
// not already report, so the migration is idempotent against a partially
// migrated database.
func addMissingColumns(tx *sql.Tx) error {
	existing, err := tableColumns(tx)
	if err != nil {
		return err
	}

	for _, m := range columnMigrations {
		if existing[m.name] {
			continue
		}
		if _, err := tx.Exec(m.ddl); err != nil {
			return &MigrateError{Step: m.ddl, Err: err}
		}
	}
	return nil
}

// tableColumns returns the set of column names of the translations table,
// read from the second column of PRAGMA table_info.
func tableColumns(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query(tableInfoSQL)
	if err != nil {
		return nil, &MigrateError{Step: tableInfoSQL, Err: err}
	}
	defer rows.Close()

	columns := make(map[string]bool)
	for rows.Next() {
		// dflt_value is NULL for columns without a default, hence the
		// NullString.
		var (
			cid     int
			name    string
			typ     string
			notNull int
			dflt    sql.NullString
			primary int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &primary); err != nil {
			return nil, &MigrateError{Step: tableInfoSQL, Err: err}
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, &MigrateError{Step: tableInfoSQL, Err: err}
	}
	return columns, nil
}
