// Package languages exposes the DeepL language catalog together with the
// filtering rules the pickers and validators rely on.
//
// The bundled catalog is ported from FluenTUI's FluenTUI.Languages module.
// Regional variants are included because they are valid translation targets.
package languages

import (
	"strings"
)

// Language is a single DeepL translation language.
type Language struct {
	Code string
	Name string
}

// Kind distinguishes the two ends of a translation.
type Kind int

const (
	// KindSource is the language text is translated from.
	KindSource Kind = iota
	// KindTarget is the language text is translated into.
	KindTarget
)

// autoLanguage is the sentinel source DeepL uses to detect the source language.
var autoLanguage = Language{Code: "auto", Name: "Automatic detection"}

// targetOnly reports whether a code is valid as a target but not as a source.
func targetOnly(code string) bool {
	for _, c := range targetOnlyCodes {
		if c == code {
			return true
		}
	}
	return false
}

// clone copies a slice so callers cannot mutate package-owned catalog data.
func clone(langs []Language) []Language {
	out := make([]Language, len(langs))
	copy(out, langs)
	return out
}

// All returns every language in the catalog.
func All() []Language { return clone(catalog) }

// Sources returns auto followed by every catalog language that is not
// target-only.
func Sources() []Language {
	out := make([]Language, 0, len(catalog)+1)
	out = append(out, autoLanguage)
	for _, l := range catalog {
		if !targetOnly(l.Code) {
			out = append(out, l)
		}
	}
	return out
}

// ForPicker returns the language list appropriate to a translation kind.
func ForPicker(kind Kind) []Language {
	if kind == KindSource {
		return Sources()
	}
	return All()
}

// Filter narrows a picker's language list by a case-insensitive substring
// matched against either the code or the name. Surrounding whitespace in the
// query is ignored; a blank query returns the whole list.
func Filter(kind Kind, query string) []Language {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ForPicker(kind)
	}

	var out []Language
	for _, l := range ForPicker(kind) {
		if strings.Contains(strings.ToLower(l.Code), q) ||
			strings.Contains(strings.ToLower(l.Name), q) {
			out = append(out, l)
		}
	}
	return out
}

// Index returns the 0-based position of code in All, or 0 when the code is not
// in the catalog.
func Index(code string) int {
	for i, l := range catalog {
		if l.Code == code {
			return i
		}
	}
	return 0
}

// At returns the language at index i in All, reporting false when i is out of
// bounds.
func At(i int) (Language, bool) {
	if i < 0 || i >= len(catalog) {
		return Language{}, false
	}
	return catalog[i], true
}

// Count returns the number of languages in the catalog.
func Count() int { return len(catalog) }

// ValidTarget reports whether code is a catalog language code.
func ValidTarget(code string) bool {
	for _, l := range catalog {
		if l.Code == code {
			return true
		}
	}
	return false
}

// ValidSource reports whether code is an acceptable source, meaning auto or
// any catalog language that is not target-only.
func ValidSource(code string) bool {
	if code == autoLanguage.Code {
		return true
	}
	for _, l := range catalog {
		if l.Code == code && !targetOnly(l.Code) {
			return true
		}
	}
	return false
}

// SourceCode maps a target code onto its base language by dropping any
// regional suffix, so "PT-BR" yields "PT".
func SourceCode(target string) string {
	code, _, _ := strings.Cut(target, "-")
	return code
}
