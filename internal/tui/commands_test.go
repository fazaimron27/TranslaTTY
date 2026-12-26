package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/deepl"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// fakeClient is a translate.ClientIface that returns a fixed result or error
// and records the last request it received, so command tests can verify the
// request translateCmd builds without calling the real DeepL API.
type fakeClient struct {
	result *deepl.TranslateResult
	err    error

	lastRequest deepl.TranslateRequest
}

func (c *fakeClient) Translate(_ context.Context, req deepl.TranslateRequest) (*deepl.TranslateResult, error) {
	c.lastRequest = req
	return c.result, c.err
}

func TestTranslateCmdReturnsResultMsg(t *testing.T) {
	cfg := testConfig(t)
	client := &fakeClient{result: &deepl.TranslateResult{
		TranslatedText:         "Bonjour le monde",
		DetectedSourceLanguage: "EN",
	}}
	// Every store lookup misses, so the command exercises the API path.
	st := &fakeStore{}
	svc := &translate.Service{Config: cfg, Store: st, Client: client}

	cmd := translateCmd(svc, deepl.TranslateRequest{
		SourceText: "Hello world",
		SourceLang: "auto",
		TargetLang: "FR",
		Formality:  config.FormalityDefault,
	}, 7)
	if cmd == nil {
		t.Fatal("translateCmd returned nil cmd, want a command")
	}
	msg := cmd()
	result, ok := msg.(translationResultMsg)
	if !ok {
		t.Fatalf("translate cmd returned %T, want translationResultMsg", msg)
	}
	if result.RequestID != 7 {
		t.Errorf("RequestID = %d, want 7", result.RequestID)
	}
	if result.Err != nil {
		t.Fatalf("translate cmd error: %v", result.Err)
	}
	if result.Result == nil || result.Result.Translation == nil {
		t.Fatal("Result or Translation is nil, want a translation")
	}
	if got := result.Result.Translation.TranslatedText; got != "Bonjour le monde" {
		t.Errorf("TranslatedText = %q, want %q", got, "Bonjour le monde")
	}
	if client.lastRequest.SourceText != "Hello world" || client.lastRequest.TargetLang != "FR" {
		t.Errorf("client received %+v, want the request translateCmd built", client.lastRequest)
	}

	// Update stores the result and clears the pending request id.
	m := New(cfg, svc, nil)
	m.PendingRequestID = 7
	updated, _ := m.Update(result)
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if model.TranslatedText != "Bonjour le monde" {
		t.Errorf("TranslatedText = %q, want %q", model.TranslatedText, "Bonjour le monde")
	}
	if model.PendingRequestID != 0 {
		t.Errorf("PendingRequestID = %d after completion, want 0 (cleared)", model.PendingRequestID)
	}
	if model.Status != StatusIdle {
		t.Errorf("Status = %d after a clean result, want StatusIdle", model.Status)
	}
}

func TestTranslateCmdErrorBecomesStatusError(t *testing.T) {
	cfg := testConfig(t)
	client := &fakeClient{err: errors.New("api boom")}
	svc := &translate.Service{Config: cfg, Store: &fakeStore{}, Client: client}

	cmd := translateCmd(svc, deepl.TranslateRequest{
		SourceText: "Hello world",
		SourceLang: "auto",
		TargetLang: "FR",
		Formality:  config.FormalityDefault,
	}, 3)
	msg := cmd()
	result, ok := msg.(translationResultMsg)
	if !ok {
		t.Fatalf("translate cmd returned %T, want translationResultMsg", msg)
	}
	if result.Err == nil {
		t.Fatal("Err is nil, want the client error on the message")
	}
	if result.RequestID != 3 {
		t.Errorf("RequestID = %d, want 3", result.RequestID)
	}

	m := New(cfg, svc, nil)
	m.PendingRequestID = 3
	m.Status = StatusTranslating
	updated, _ := m.Update(result)
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if model.Status != StatusError {
		t.Errorf("Status = %d after an error result, want StatusError", model.Status)
	}
	if model.Message == "" {
		t.Error("Message is empty, want the error flashed on the status line")
	}
	if model.PendingRequestID != 0 {
		t.Errorf("PendingRequestID = %d after completion, want 0 (cleared)", model.PendingRequestID)
	}
}

func TestStaleRequestIDIgnored(t *testing.T) {
	cfg := testConfig(t)
	svc := &translate.Service{Config: cfg, Store: &fakeStore{}, Client: &fakeClient{}}
	m := New(cfg, svc, nil)
	m.PendingRequestID = 2
	m.TranslatedText = "Current translation"
	m.Status = StatusIdle

	stale := translationResultMsg{
		RequestID: 1, // an older request
		Result: &translate.Result{
			Translation: &store.Translation{TranslatedText: "Stale result"},
		},
	}
	updated, cmd := m.Update(stale)
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if model.TranslatedText != "Current translation" {
		t.Errorf("TranslatedText = %q, want %q (stale result dropped)",
			model.TranslatedText, "Current translation")
	}
	if model.PendingRequestID != 2 {
		t.Errorf("PendingRequestID = %d, want 2 (stale result must not clear it)",
			model.PendingRequestID)
	}
	if model.Status != StatusIdle {
		t.Errorf("Status = %d, want StatusIdle (unchanged)", model.Status)
	}
	if cmd != nil {
		t.Errorf("stale result returned cmd %v, want nil", cmd)
	}
}

func TestHistoryCmdLoads(t *testing.T) {
	cfg := testConfig(t)
	st := &fakeStore{translations: []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "FR", SourceText: "Hello world", TranslatedText: "Bonjour le monde", Formality: config.FormalityDefault},
		{ID: 2, SourceLang: "EN", TargetLang: "DE", SourceText: "Good morning", TranslatedText: "Guten Morgen", Formality: config.FormalityDefault},
	}}
	svc := &translate.Service{Config: cfg, Store: st}

	cmd := loadHistoryCmd(svc)
	if cmd == nil {
		t.Fatal("loadHistoryCmd returned nil cmd, want a command")
	}
	msg := cmd()
	loaded, ok := msg.(historyLoadedMsg)
	if !ok {
		t.Fatalf("history cmd returned %T, want historyLoadedMsg", msg)
	}
	if loaded.Err != nil {
		t.Fatalf("history load error: %v", loaded.Err)
	}
	if len(loaded.Translations) != 2 {
		t.Fatalf("loaded %d translations, want 2", len(loaded.Translations))
	}
	if loaded.Translations[0].SourceText != "Hello world" ||
		loaded.Translations[1].SourceText != "Good morning" {
		t.Errorf("translations not in load order: %+v", loaded.Translations)
	}

	// The command loads up to the history limit the pane keeps.
	many := make([]store.Translation, historyLimit+10)
	for i := range many {
		many[i].ID = int64(i + 1)
	}
	bigSvc := &translate.Service{Config: cfg, Store: &fakeStore{translations: many}}
	msg = loadHistoryCmd(bigSvc)()
	loadedBig, ok := msg.(historyLoadedMsg)
	if !ok {
		t.Fatalf("history cmd returned %T, want historyLoadedMsg", msg)
	}
	if loadedBig.Err != nil {
		t.Fatalf("history load error: %v", loadedBig.Err)
	}
	if len(loadedBig.Translations) != historyLimit {
		t.Errorf("loaded %d translations, want %d (historyLimit)",
			len(loadedBig.Translations), historyLimit)
	}
}

func TestMessageExpiryClearsMessage(t *testing.T) {
	cfg := testConfig(t)
	svc := &translate.Service{Config: cfg, Store: &fakeStore{}}
	m := New(cfg, svc, nil)

	// The expiry command delivers a messageExpiredMsg carrying the message
	// it was scheduled for.
	cmd := expireMessageCmd("Copied to clipboard", time.Now().Add(20*time.Millisecond))
	if cmd == nil {
		t.Fatal("expireMessageCmd returned nil cmd, want a command")
	}
	msg := cmd()
	expired, ok := msg.(messageExpiredMsg)
	if !ok {
		t.Fatalf("expiry cmd returned %T, want messageExpiredMsg", msg)
	}
	if expired.Message != "Copied to clipboard" {
		t.Errorf("messageExpiredMsg.Message = %q, want %q", expired.Message, "Copied to clipboard")
	}

	m.Message = "Copied to clipboard"
	m.Status = StatusIdle
	m.MessageExpiresAt = time.Now().Add(messageTTL)
	updated, _ := m.Update(expired)
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if model.Message != "" {
		t.Errorf("Message = %q after expiry, want cleared", model.Message)
	}
	if !model.MessageExpiresAt.IsZero() {
		t.Errorf("MessageExpiresAt = %v after expiry, want zero time", model.MessageExpiresAt)
	}
	if model.Status != StatusIdle {
		t.Errorf("Status = %d after expiry, want StatusIdle", model.Status)
	}

	// An expiry scheduled for a message that has since been replaced leaves
	// the newer message alone.
	m.Message = "Newer message"
	m.MessageExpiresAt = time.Now().Add(messageTTL)
	updated, _ = m.Update(messageExpiredMsg{Message: "Older message"})
	model, ok = updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if model.Message != "Newer message" {
		t.Errorf("Message = %q, want %q (unchanged)", model.Message, "Newer message")
	}
}
