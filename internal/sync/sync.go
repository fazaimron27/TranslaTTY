// Package sync refreshes the DeepL language catalog stored in the database.
// It mirrors FluenTUI's mix fluentui.sync_languages task: target-only codes
// are the target languages DeepL never lists as sources, and UpsertLanguages
// replaces the languages table with the fetched catalog. The compiled
// internal/languages/catalog.go is only the migration seed; sync no longer
// rewrites it.
package sync

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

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

const (
	deleteLanguagesSQL = "DELETE FROM languages"

	upsertLanguageSQL = `INSERT OR REPLACE INTO languages (code, name, target_only)
	VALUES (?, ?, ?)`
)

// UpsertLanguages replaces the contents of the database's languages table
// with the fetched catalogs: every target language becomes a row, and a row
// is target-only when its code appears among the targets but never among the
// sources.
//
// Rows are written sorted by lowercased name so the table's row order matches
// the compiled catalog's, and the whole replacement runs in one transaction so
// a failure part-way through cannot leave a half-written catalog.
func UpsertLanguages(db *sql.DB, targets, sources []languages.Language) error {
	targetOnly := make(map[string]bool)
	for _, code := range TargetOnlyCodes(targets, sources) {
		targetOnly[code] = true
	}

	entries := append([]languages.Language(nil), targets...)
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("sync: begin transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(deleteLanguagesSQL); err != nil {
		return fmt.Errorf("sync: clear languages table: %w", err)
	}
	for _, l := range entries {
		flag := 0
		if targetOnly[l.Code] {
			flag = 1
		}
		if _, err := tx.Exec(upsertLanguageSQL, l.Code, l.Name, flag); err != nil {
			return fmt.Errorf("sync: upsert language %s: %w", l.Code, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sync: commit transaction: %w", err)
	}
	return nil
}
