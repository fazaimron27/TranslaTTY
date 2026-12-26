package deepl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

func TestTranslateSendsAuthHeaderAndMappedFormality(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/translate" {
			t.Errorf("path = %q, want /v2/translate", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		gotAuth = r.Header.Get("authorization")

		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}

		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"translations":[{"text":"Guten Morgen","detected_source_language":"EN"}]}`)
	}))
	defer server.Close()

	client := &Client{
		APIKey:  "test-key",
		Tier:    config.TierPro,
		BaseURL: server.URL,
	}
	result, err := client.Translate(context.Background(), TranslateRequest{
		SourceText: "Good morning",
		SourceLang: "EN",
		TargetLang: "DE",
		Formality:  "formal",
	})
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}

	if want := "DeepL-Auth-Key test-key"; gotAuth != want {
		t.Errorf("authorization header = %q, want %q", gotAuth, want)
	}
	if gotBody["formality"] != "prefer_more" {
		t.Errorf("formality = %v, want prefer_more", gotBody["formality"])
	}
	if gotBody["target_lang"] != "DE" {
		t.Errorf("target_lang = %v, want DE", gotBody["target_lang"])
	}
	if gotBody["source_lang"] != "EN" {
		t.Errorf("source_lang = %v, want EN", gotBody["source_lang"])
	}
	texts, ok := gotBody["text"].([]any)
	if !ok || len(texts) != 1 || texts[0] != "Good morning" {
		t.Errorf("text = %v, want [\"Good morning\"]", gotBody["text"])
	}

	if result.TranslatedText != "Guten Morgen" {
		t.Errorf("TranslatedText = %q, want %q", result.TranslatedText, "Guten Morgen")
	}
	if result.DetectedSourceLanguage != "EN" {
		t.Errorf("DetectedSourceLanguage = %q, want EN", result.DetectedSourceLanguage)
	}
}

func TestTranslateOmitsSourceLangWhenAuto(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		io.WriteString(w, `{"translations":[{"text":"Bonjour","detected_source_language":"EN"}]}`)
	}))
	defer server.Close()

	client := &Client{APIKey: "k", Tier: config.TierFree, BaseURL: server.URL}
	_, err := client.Translate(context.Background(), TranslateRequest{
		SourceText: "Hello",
		SourceLang: "auto",
		TargetLang: "FR",
		Formality:  "default",
	})
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}

	if _, present := gotBody["source_lang"]; present {
		t.Errorf("source_lang should be omitted when SourceLang is auto, got %v", gotBody["source_lang"])
	}
	if gotBody["formality"] != "default" {
		t.Errorf("formality = %v, want default", gotBody["formality"])
	}
}

func TestTranslateMapsKnownAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"message":"Usage limit exceeded"}`)
	}))
	defer server.Close()

	client := &Client{APIKey: "k", Tier: config.TierFree, BaseURL: server.URL}
	_, err := client.Translate(context.Background(), TranslateRequest{
		SourceText: "Hello",
		TargetLang: "DE",
	})
	if err == nil {
		t.Fatal("Translate returned no error for 429")
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %T %v, want *APIError", err, err)
	}
	if apiErr.Status != 429 {
		t.Errorf("Status = %d, want 429", apiErr.Status)
	}
	if apiErr.Message != "Usage limit exceeded" {
		t.Errorf("Message = %q, want %q", apiErr.Message, "Usage limit exceeded")
	}
}

func TestTranslateUnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `upstream busy`)
	}))
	defer server.Close()

	client := &Client{APIKey: "k", Tier: config.TierFree, BaseURL: server.URL}
	_, err := client.Translate(context.Background(), TranslateRequest{
		SourceText: "Hello",
		TargetLang: "DE",
	})
	if err == nil {
		t.Fatal("Translate returned no error for 503")
	}

	var unexpected *UnexpectedStatusError
	if !errors.As(err, &unexpected) {
		t.Fatalf("error = %T %v, want *UnexpectedStatusError", err, err)
	}
	if unexpected.Status != 503 {
		t.Errorf("Status = %d, want 503", unexpected.Status)
	}
}

func TestFetchLanguagesSourceAndTarget(t *testing.T) {
	tests := []struct {
		kind languages.Kind
		want string
	}{
		{languages.KindSource, "source"},
		{languages.KindTarget, "target"},
	}

	for _, tt := range tests {
		var gotType string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v2/languages" {
				t.Errorf("path = %q, want /v2/languages", r.URL.Path)
			}
			if r.Method != http.MethodGet {
				t.Errorf("method = %q, want GET", r.Method)
			}
			if gotAuth := r.Header.Get("authorization"); gotAuth != "DeepL-Auth-Key k" {
				t.Errorf("authorization = %q, want %q", gotAuth, "DeepL-Auth-Key k")
			}
			gotType = r.URL.Query().Get("type")

			io.WriteString(w, `[{"language":"EN","name":"English"},{"language":"DE","name":"German"}]`)
		}))

		client := &Client{APIKey: "k", Tier: config.TierFree, BaseURL: server.URL}
		got, err := client.FetchLanguages(context.Background(), tt.kind)
		server.Close()

		if err != nil {
			t.Fatalf("FetchLanguages(%v): %v", tt.kind, err)
		}
		if gotType != tt.want {
			t.Errorf("type query = %q, want %q", gotType, tt.want)
		}
		if len(got) != 2 {
			t.Fatalf("languages = %+v, want 2 entries", got)
		}
		if got[0].Code != "EN" || got[0].Name != "English" {
			t.Errorf("first language = %+v, want {EN English}", got[0])
		}
		if got[1].Code != "DE" || got[1].Name != "German" {
			t.Errorf("second language = %+v, want {DE German}", got[1])
		}
	}
}

func TestTranslateNetworkErrorWrapped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := server.URL
	server.Close() // guarantee a connection failure

	client := &Client{APIKey: "k", Tier: config.TierFree, BaseURL: baseURL}
	_, err := client.Translate(context.Background(), TranslateRequest{
		SourceText: "Hello",
		TargetLang: "DE",
	})
	if err == nil {
		t.Fatal("Translate returned no error after server close")
	}
	if !strings.Contains(err.Error(), "deepl") {
		t.Errorf("error %q should be wrapped with deepl context", err)
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		t.Errorf("network error should not be an *APIError: %v", err)
	}
}
