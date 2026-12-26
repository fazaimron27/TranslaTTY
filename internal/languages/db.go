package languages

import (
	"database/sql"
	"errors"
	"fmt"
)

// loadCatalogSQL reads every languages row in insertion order, so the loaded
// catalog keeps the same order the compiled seed (and a name-sorted sync)
// wrote.
const loadCatalogSQL = `SELECT code, name, target_only FROM languages ORDER BY rowid`

// SeedRow is one compiled seed language, shaped like a row of the languages
// table.
type SeedRow struct {
	// Code is the DeepL language code.
	Code string
	// Name is the human-readable language name.
	Name string
	// TargetOnly marks codes DeepL accepts only as translation targets, never
	// as sources.
	TargetOnly bool
}

// Seed returns the compiled catalog as seed rows for the languages table:
// every catalog language, flagged target-only when its code appears in
// targetOnlyCodes. The store package uses it to seed the table during
// migration; after LoadCatalog runs it reflects the loaded catalog instead.
func Seed() []SeedRow {
	rows := make([]SeedRow, 0, len(catalog))
	for _, l := range catalog {
		rows = append(rows, SeedRow{
			Code:       l.Code,
			Name:       l.Name,
			TargetOnly: targetOnly(l.Code),
		})
	}
	return rows
}

// LoadCatalog populates the package's catalog from the database.
// Call it after opening the database and before using the languages package.
//
// It reads the languages table into the package's catalog and target-only
// state, replacing the compiled seed. The pure functions (All, Sources,
// Filter, ValidSource, ValidTarget, and the rest) then read from that loaded
// state. It returns an error when the table is empty or unreadable.
func LoadCatalog(db *sql.DB) error {
	rows, err := db.Query(loadCatalogSQL)
	if err != nil {
		return fmt.Errorf("languages: read languages table: %w", err)
	}
	defer rows.Close()

	var (
		langs     []Language
		onlyCodes []string
	)
	for rows.Next() {
		var (
			code string
			name string
			only int
		)
		if err := rows.Scan(&code, &name, &only); err != nil {
			return fmt.Errorf("languages: scan languages row: %w", err)
		}
		langs = append(langs, Language{Code: code, Name: name})
		if only != 0 {
			onlyCodes = append(onlyCodes, code)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("languages: iterate languages rows: %w", err)
	}
	if len(langs) == 0 {
		return errors.New("languages: languages table is empty; run store.Open to seed it")
	}

	catalog = langs
	targetOnlyCodes = onlyCodes
	return nil
}
