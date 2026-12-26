// Package translate orchestrates TranslaTTY's cache-first translation flow.
//
// A translation request first consults the SQLite cache; only on a miss does
// it call the DeepL API and store the result. The behavior mirrors
// FluenTUI's FluenTUI.Translator module, including the two edge cases where
// the cache and the API disagree: another writer beating this request to the
// cache (the cache race), and the cache write failing after a successful API
// call (the cache warning, where the translation is still returned).
package translate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/deepl"
	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// SourceKind identifies where the translation in a Result came from.
type SourceKind int

const (
	// SourceCache means the translation was found in the cache.
	SourceCache SourceKind = iota
	// SourceAPI means the translation came from the DeepL API and was
	// inserted into the cache.
	SourceAPI
	// SourceCacheRace means the API call succeeded but another writer had
	// already inserted the same cache key, so the existing row won.
	SourceCacheRace
)

// String returns a human-readable label for the source kind.
func (k SourceKind) String() string {
	switch k {
	case SourceCache:
		return "cache"
	case SourceAPI:
		return "api"
	case SourceCacheRace:
		return "cache_race"
	}
	return fmt.Sprintf("SourceKind(%d)", int(k))
}

// Result is the outcome of one Translate call.
type Result struct {
	// Translation is the cached or freshly translated row.
	Translation *store.Translation
	// Source says where the translation came from.
	Source SourceKind
	// Warning is non-nil when the API call succeeded but storing the result
	// failed; the translation is still returned in that case. It mirrors
	// FluenTUI's {:api_cache_warning, reason} tuple.
	Warning error
	// DetectedSourceLang is the language DeepL detected for the source
	// text; empty when the source language was explicit or not reported.
	DetectedSourceLang string
}

// StoreIface is the slice of *store.Store this package needs, so tests can
// inject a stand-in.
type StoreIface interface {
	// LookupTranslation returns the most recent translation for the cache
	// key, or (nil, nil) on a miss.
	LookupTranslation(sourceLang, targetLang, sourceText, formality string) (*store.Translation, error)
	// InsertTranslation stores the translation and returns the authoritative
	// row for the cache key.
	InsertTranslation(store.Translation) (*store.Translation, store.InsertStatus, error)
	// ListHistory returns up to limit translations, newest first.
	ListHistory(int) ([]store.Translation, error)
}

// ClientIface is the slice of *deepl.Client this package needs, so tests can
// inject a stand-in.
type ClientIface interface {
	// Translate performs one DeepL translation request.
	Translate(context.Context, deepl.TranslateRequest) (*deepl.TranslateResult, error)
}

// Service translates text cache-first: it checks the store before calling
// the DeepL client, and stores API results under the normalized cache key.
type Service struct {
	// Config is the loaded TranslaTTY configuration.
	Config *config.Config
	// Store is the translation cache.
	Store StoreIface
	// Client is the DeepL API client.
	Client ClientIface
}

// Translate returns the translation for sourceText, from the cache when
// possible and from the DeepL API otherwise.
//
// The source language is normalized ("auto", "AUTO", and "Auto" all become
// "auto") for the cache key, while the API call receives the source language
// as given. On a cache hit the stored row is returned with SourceCache. On a
// miss the API is called and its result inserted; the returned Source is
// SourceAPI when the insert wrote a new row or SourceCacheRace when the
// unique index rejected it because another writer got there first. If the
// insert itself fails, the API translation is still returned with Warning set
// to the store error, mirroring FluenTUI's {:api_cache_warning, reason}.
//
// Store lookup and API errors are wrapped and returned; the insert failure is
// the one store error that does not fail the call.
func (s *Service) Translate(ctx context.Context, sourceText, sourceLang, targetLang, formality string) (*Result, error) {
	cacheSourceLang := normalizeSourceLang(sourceLang)

	cached, err := s.Store.LookupTranslation(cacheSourceLang, targetLang, sourceText, formality)
	if err != nil {
		return nil, fmt.Errorf("translate: cache lookup: %w", err)
	}
	if cached != nil {
		return &Result{
			Translation:        cached,
			Source:             SourceCache,
			DetectedSourceLang: detectedLang(cached.DetectedSourceLang),
		}, nil
	}

	apiResult, err := s.Client.Translate(ctx, deepl.TranslateRequest{
		SourceText: sourceText,
		SourceLang: sourceLang,
		TargetLang: targetLang,
		Formality:  formality,
	})
	if err != nil {
		return nil, fmt.Errorf("translate: API call: %w", err)
	}

	translation := store.Translation{
		SourceLang:     cacheSourceLang,
		TargetLang:     targetLang,
		SourceText:     sourceText,
		TranslatedText: apiResult.TranslatedText,
		Formality:      formality,
		InsertedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	if apiResult.DetectedSourceLanguage != "" {
		detected := apiResult.DetectedSourceLanguage
		translation.DetectedSourceLang = &detected
	}

	stored, status, err := s.Store.InsertTranslation(translation)
	if err != nil {
		return &Result{
			Translation:        &translation,
			Source:             SourceAPI,
			Warning:            fmt.Errorf("translate: cache insert: %w", err),
			DetectedSourceLang: apiResult.DetectedSourceLanguage,
		}, nil
	}

	source := SourceAPI
	if status == store.InsertExisting {
		source = SourceCacheRace
	}
	return &Result{
		Translation:        stored,
		Source:             source,
		DetectedSourceLang: detectedLang(stored.DetectedSourceLang),
	}, nil
}

// History returns up to limit recent translations, newest first. It is a
// pass-through to the store, mirroring FluenTUI.Translator.history/1.
func (s *Service) History(limit int) ([]store.Translation, error) {
	return s.Store.ListHistory(limit)
}

// normalizeSourceLang maps any spelling of "auto" to the canonical "auto"
// cache key, mirroring FluenTUI's normalize_source_lang/1.
func normalizeSourceLang(sourceLang string) string {
	if strings.EqualFold(sourceLang, "auto") {
		return "auto"
	}
	return sourceLang
}

// detectedLang dereferences an optional detected language, mapping nil to
// the empty string.
func detectedLang(lang *string) string {
	if lang == nil {
		return ""
	}
	return *lang
}
