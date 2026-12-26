package translate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/deepl"
	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// lookupCall records the arguments of one LookupTranslation call.
type lookupCall struct {
	sourceLang string
	targetLang string
	sourceText string
	formality  string
}

// fakeStore is a StoreIface stand-in that records calls and replays canned
// results.
type fakeStore struct {
	lookupTranslation *store.Translation
	lookupErr         error
	insertTranslation *store.Translation
	insertStatus      store.InsertStatus
	insertErr         error
	listHistory       []store.Translation
	listErr           error

	lookupCalls []lookupCall
	insertCalls []store.Translation
	listCalls   []int
}

func (f *fakeStore) LookupTranslation(sourceLang, targetLang, sourceText, formality string) (*store.Translation, error) {
	f.lookupCalls = append(f.lookupCalls, lookupCall{sourceLang, targetLang, sourceText, formality})
	return f.lookupTranslation, f.lookupErr
}

func (f *fakeStore) InsertTranslation(t store.Translation) (*store.Translation, store.InsertStatus, error) {
	f.insertCalls = append(f.insertCalls, t)
	return f.insertTranslation, f.insertStatus, f.insertErr
}

func (f *fakeStore) ListHistory(limit int) ([]store.Translation, error) {
	f.listCalls = append(f.listCalls, limit)
	return f.listHistory, f.listErr
}

// fakeClient is a ClientIface stand-in that records calls and replays a
// canned result.
type fakeClient struct {
	result *deepl.TranslateResult
	err    error
	calls  []deepl.TranslateRequest
}

func (f *fakeClient) Translate(_ context.Context, req deepl.TranslateRequest) (*deepl.TranslateResult, error) {
	f.calls = append(f.calls, req)
	return f.result, f.err
}

// newService wires a Service around the given fakes with a minimal config.
func newService(s StoreIface, c ClientIface) *Service {
	return &Service{
		Config: &config.Config{
			DeepLAPIKey:   "test-key",
			Tier:          config.TierFree,
			DefaultSource: "auto",
			DefaultTarget: "EN",
			Formality:     config.FormalityDefault,
		},
		Store:  s,
		Client: c,
	}
}

// strPtr is a small helper for building *string literals in tests.
func strPtr(s string) *string { return &s }

func TestTranslateCacheHitSkipsClient(t *testing.T) {
	cached := &store.Translation{
		ID:                 7,
		SourceLang:         "EN",
		TargetLang:         "DE",
		SourceText:         "hello",
		TranslatedText:     "Hallo",
		DetectedSourceLang: strPtr("EN"),
		Formality:          "default",
		InsertedAt:         "2026-01-01T00:00:00Z",
	}
	fake := &fakeStore{lookupTranslation: cached}
	client := &fakeClient{}
	svc := newService(fake, client)

	got, err := svc.Translate(context.Background(), "hello", "EN", "DE", "default")
	if err != nil {
		t.Fatalf("Translate returned error: %v", err)
	}
	if got.Source != SourceCache {
		t.Errorf("Source = %v, want SourceCache", got.Source)
	}
	if got.Translation != cached {
		t.Errorf("Translation = %+v, want the cached row %+v", got.Translation, cached)
	}
	if got.Warning != nil {
		t.Errorf("Warning = %v, want nil", got.Warning)
	}
	if got.DetectedSourceLang != "EN" {
		t.Errorf("DetectedSourceLang = %q, want %q", got.DetectedSourceLang, "EN")
	}
	if len(client.calls) != 0 {
		t.Errorf("client called %d times, want 0 on a cache hit", len(client.calls))
	}
	if len(fake.insertCalls) != 0 {
		t.Errorf("store insert called %d times, want 0 on a cache hit", len(fake.insertCalls))
	}
	if len(fake.lookupCalls) != 1 {
		t.Fatalf("store lookup called %d times, want 1", len(fake.lookupCalls))
	}
	if call := fake.lookupCalls[0]; call.sourceLang != "EN" || call.targetLang != "DE" ||
		call.sourceText != "hello" || call.formality != "default" {
		t.Errorf("lookup called with %+v, want EN/DE/hello/default", call)
	}
}

func TestTranslateMissCallsClientAndInserts(t *testing.T) {
	stored := &store.Translation{
		ID:                 42,
		SourceLang:         "EN",
		TargetLang:         "DE",
		SourceText:         "hello",
		TranslatedText:     "Hallo",
		DetectedSourceLang: strPtr("EN"),
		Formality:          "default",
		InsertedAt:         "2026-01-01T00:00:00Z",
	}
	fake := &fakeStore{
		insertTranslation: stored,
		insertStatus:      store.InsertInserted,
	}
	client := &fakeClient{
		result: &deepl.TranslateResult{TranslatedText: "Hallo", DetectedSourceLanguage: "EN"},
	}
	svc := newService(fake, client)

	before := time.Now().UTC()
	got, err := svc.Translate(context.Background(), "hello", "EN", "DE", "default")
	after := time.Now().UTC()
	if err != nil {
		t.Fatalf("Translate returned error: %v", err)
	}
	if got.Source != SourceAPI {
		t.Errorf("Source = %v, want SourceAPI", got.Source)
	}
	if got.Translation != stored {
		t.Errorf("Translation = %+v, want the row InsertTranslation returned %+v", got.Translation, stored)
	}
	if got.Warning != nil {
		t.Errorf("Warning = %v, want nil", got.Warning)
	}
	if len(client.calls) != 1 {
		t.Fatalf("client called %d times, want 1", len(client.calls))
	}
	if req := client.calls[0]; req.SourceText != "hello" || req.SourceLang != "EN" ||
		req.TargetLang != "DE" || req.Formality != "default" {
		t.Errorf("client called with %+v, want hello/EN/DE/default", req)
	}
	if len(fake.insertCalls) != 1 {
		t.Fatalf("store insert called %d times, want 1", len(fake.insertCalls))
	}
	inserted := fake.insertCalls[0]
	if inserted.SourceLang != "EN" || inserted.TargetLang != "DE" ||
		inserted.SourceText != "hello" || inserted.TranslatedText != "Hallo" ||
		inserted.Formality != "default" {
		t.Errorf("inserted translation = %+v, want EN/DE/hello/Hallo/default", inserted)
	}
	if inserted.DetectedSourceLang == nil || *inserted.DetectedSourceLang != "EN" {
		t.Errorf("inserted DetectedSourceLang = %v, want pointer to %q", inserted.DetectedSourceLang, "EN")
	}
	insertedAt, err := time.Parse(time.RFC3339, inserted.InsertedAt)
	if err != nil {
		t.Errorf("InsertedAt %q does not parse as RFC3339: %v", inserted.InsertedAt, err)
	} else if insertedAt.Before(before.Add(-time.Second)) || insertedAt.After(after.Add(time.Second)) {
		t.Errorf("InsertedAt %v not within [%v, %v]", insertedAt, before, after)
	}
}

func TestTranslateInsertRaceReturnsExisting(t *testing.T) {
	stored := &store.Translation{
		ID:             99,
		SourceLang:     "EN",
		TargetLang:     "DE",
		SourceText:     "hello",
		TranslatedText: "Hallo",
		Formality:      "default",
		InsertedAt:     "2026-01-01T00:00:00Z",
	}
	fake := &fakeStore{
		insertTranslation: stored,
		insertStatus:      store.InsertExisting,
	}
	client := &fakeClient{
		result: &deepl.TranslateResult{TranslatedText: "Hallo"},
	}
	svc := newService(fake, client)

	got, err := svc.Translate(context.Background(), "hello", "EN", "DE", "default")
	if err != nil {
		t.Fatalf("Translate returned error: %v", err)
	}
	if got.Source != SourceCacheRace {
		t.Errorf("Source = %v, want SourceCacheRace", got.Source)
	}
	if got.Translation != stored {
		t.Errorf("Translation = %+v, want the existing row %+v", got.Translation, stored)
	}
	if got.Warning != nil {
		t.Errorf("Warning = %v, want nil", got.Warning)
	}
}

func TestTranslateInsertFailureReturnsTranslationWithWarning(t *testing.T) {
	insertErr := errors.New("database is locked")
	fake := &fakeStore{insertErr: insertErr}
	client := &fakeClient{
		result: &deepl.TranslateResult{TranslatedText: "Hallo", DetectedSourceLanguage: "EN"},
	}
	svc := newService(fake, client)

	got, err := svc.Translate(context.Background(), "hello", "EN", "DE", "default")
	if err != nil {
		t.Fatalf("Translate returned error: %v, want the translation despite the insert failure", err)
	}
	if got.Warning == nil {
		t.Fatal("Warning is nil, want the insert failure reported as a warning")
	}
	if !errors.Is(got.Warning, insertErr) {
		t.Errorf("Warning = %v, want it to wrap %v", got.Warning, insertErr)
	}
	if got.Translation == nil {
		t.Fatal("Translation is nil, want the API result still returned")
	}
	if got.Translation.TranslatedText != "Hallo" || got.Translation.SourceLang != "EN" {
		t.Errorf("Translation = %+v, want the API result with SourceLang EN", got.Translation)
	}
	if got.Source != SourceAPI {
		t.Errorf("Source = %v, want SourceAPI", got.Source)
	}
	if got.DetectedSourceLang != "EN" {
		t.Errorf("DetectedSourceLang = %q, want %q from the API result", got.DetectedSourceLang, "EN")
	}
}

func TestTranslateNormalizesAutoSource(t *testing.T) {
	stored := &store.Translation{
		ID:                 1,
		SourceLang:         "auto",
		TargetLang:         "DE",
		SourceText:         "hello",
		TranslatedText:     "Hallo",
		DetectedSourceLang: strPtr("EN"),
		Formality:          "default",
		InsertedAt:         "2026-01-01T00:00:00Z",
	}
	fake := &fakeStore{insertTranslation: stored, insertStatus: store.InsertInserted}
	client := &fakeClient{
		result: &deepl.TranslateResult{TranslatedText: "Hallo", DetectedSourceLanguage: "EN"},
	}
	svc := newService(fake, client)

	_, err := svc.Translate(context.Background(), "hello", "AUTO", "DE", "default")
	if err != nil {
		t.Fatalf("Translate returned error: %v", err)
	}
	if len(fake.lookupCalls) != 1 {
		t.Fatalf("store lookup called %d times, want 1", len(fake.lookupCalls))
	}
	if call := fake.lookupCalls[0]; call.sourceLang != "auto" {
		t.Errorf("lookup sourceLang = %q, want normalized %q", call.sourceLang, "auto")
	}
	if len(fake.insertCalls) != 1 {
		t.Fatalf("store insert called %d times, want 1", len(fake.insertCalls))
	}
	if inserted := fake.insertCalls[0]; inserted.SourceLang != "auto" {
		t.Errorf("inserted SourceLang = %q, want %q", inserted.SourceLang, "auto")
	}
	if len(client.calls) != 1 {
		t.Fatalf("client called %d times, want 1", len(client.calls))
	}
	if req := client.calls[0]; req.SourceLang != "AUTO" {
		t.Errorf("client request SourceLang = %q, want the original %q", req.SourceLang, "AUTO")
	}
}

func TestTranslatePropagatesClientError(t *testing.T) {
	clientErr := errors.New("network unreachable")
	fake := &fakeStore{}
	client := &fakeClient{err: clientErr}
	svc := newService(fake, client)

	got, err := svc.Translate(context.Background(), "hello", "EN", "DE", "default")
	if err == nil {
		t.Fatal("Translate returned nil error, want the client error propagated")
	}
	if got != nil {
		t.Errorf("Result = %+v, want nil when the client fails", got)
	}
	if !errors.Is(err, clientErr) {
		t.Errorf("error = %v, want it to wrap %v", err, clientErr)
	}
	if len(fake.insertCalls) != 0 {
		t.Errorf("store insert called %d times, want 0 when the client fails", len(fake.insertCalls))
	}
}

func TestHistoryPassesThrough(t *testing.T) {
	rows := []store.Translation{
		{ID: 2, SourceText: "second", TranslatedText: "zweite"},
		{ID: 1, SourceText: "first", TranslatedText: "erste"},
	}
	fake := &fakeStore{listHistory: rows}
	svc := newService(fake, &fakeClient{})

	got, err := svc.History(5)
	if err != nil {
		t.Fatalf("History returned error: %v", err)
	}
	if len(got) != len(rows) {
		t.Fatalf("History returned %d rows, want %d", len(got), len(rows))
	}
	for i := range rows {
		if got[i] != rows[i] {
			t.Errorf("History row %d = %+v, want %+v", i, got[i], rows[i])
		}
	}
	if len(fake.listCalls) != 1 || fake.listCalls[0] != 5 {
		t.Errorf("ListHistory called with %v, want [5]", fake.listCalls)
	}
}
