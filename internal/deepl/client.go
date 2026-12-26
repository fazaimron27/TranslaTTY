// Package deepl provides an HTTP client for the DeepL translation API.
//
// The behavior mirrors FluenTUI's FluenTUI.DeepL module: the same auth
// header, the same formality mapping, the same source-language omission for
// "auto", and typed errors for the statuses DeepL documents.
package deepl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

// Doer is the slice of net/http.Client this package needs, so tests can
// inject a stand-in.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Client talks to the DeepL API. A zero-value Client is usable: HTTP
// defaults to http.DefaultClient and BaseURL to the tier's endpoint.
type Client struct {
	// APIKey is the DeepL API key sent as the authorization header.
	APIKey string
	// Tier selects the default BaseURL.
	Tier config.Tier
	// BaseURL overrides the tier default (e.g. for tests).
	BaseURL string
	// HTTP performs the requests; nil means http.DefaultClient.
	HTTP Doer
}

// TranslateRequest is a single translation request.
type TranslateRequest struct {
	// SourceText is the text to translate.
	SourceText string
	// SourceLang is the ISO language code, or "auto" to let DeepL detect it.
	SourceLang string
	// TargetLang is the ISO language code to translate into.
	TargetLang string
	// Formality is one of "default", "formal", or "informal".
	Formality string
}

// TranslateResult is a single translation response.
type TranslateResult struct {
	// TranslatedText is the translated text.
	TranslatedText string
	// DetectedSourceLanguage is the language DeepL detected when the source
	// was "auto"; empty otherwise.
	DetectedSourceLanguage string
}

// APIError is an error response DeepL documents with a known status code.
type APIError struct {
	// Status is the HTTP status code.
	Status int
	// Message is the "message" field from the response body, when present.
	Message string
}

// Error implements the error interface.
func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("deepl: API error %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("deepl: API error %d", e.Status)
}

// UnexpectedStatusError is a response with a status DeepL does not document.
type UnexpectedStatusError struct {
	// Status is the HTTP status code.
	Status int
	// Body is the raw response body.
	Body string
}

// Error implements the error interface.
func (e *UnexpectedStatusError) Error() string {
	return fmt.Sprintf("deepl: unexpected status %d: %s", e.Status, e.Body)
}

// translateRequest is the JSON body DeepL expects.
type translateRequest struct {
	Text       []string `json:"text"`
	SourceLang string   `json:"source_lang,omitempty"`
	TargetLang string   `json:"target_lang"`
	Formality  string   `json:"formality"`
}

// translateResponse is the JSON body DeepL returns.
type translateResponse struct {
	Translations []struct {
		Text                   string `json:"text"`
		DetectedSourceLanguage string `json:"detected_source_language"`
	} `json:"translations"`
}

// Translate posts a translation request and returns the first translation.
func (c *Client) Translate(ctx context.Context, req TranslateRequest) (*TranslateResult, error) {
	body := translateRequest{
		Text:       []string{req.SourceText},
		SourceLang: req.SourceLang,
		TargetLang: req.TargetLang,
		Formality:  mapFormality(req.Formality),
	}
	if strings.EqualFold(req.SourceLang, "auto") {
		body.SourceLang = ""
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("deepl: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL()+"/v2/translate", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("deepl: build request: %w", err)
	}
	c.authorize(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.doer().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("deepl: translate: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("deepl: read response: %w", err)
	}

	if err := checkStatus(resp.StatusCode, raw); err != nil {
		return nil, err
	}

	var parsed translateResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("deepl: decode response: %w", err)
	}
	if len(parsed.Translations) == 0 {
		return nil, fmt.Errorf("deepl: response contained no translations")
	}

	first := parsed.Translations[0]
	return &TranslateResult{
		TranslatedText:         first.Text,
		DetectedSourceLanguage: first.DetectedSourceLanguage,
	}, nil
}

// FetchLanguages lists the languages DeepL supports for the given kind.
func (c *Client) FetchLanguages(ctx context.Context, kind languages.Kind) ([]languages.Language, error) {
	kindName := "target"
	if kind == languages.KindSource {
		kindName = "source"
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL()+"/v2/languages?type="+kindName, nil)
	if err != nil {
		return nil, fmt.Errorf("deepl: build request: %w", err)
	}
	c.authorize(httpReq)

	resp, err := c.doer().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("deepl: fetch languages: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("deepl: read response: %w", err)
	}

	if err := checkStatus(resp.StatusCode, raw); err != nil {
		return nil, err
	}

	var entries []struct {
		Language string `json:"language"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("deepl: decode languages: %w", err)
	}

	result := make([]languages.Language, 0, len(entries))
	for _, entry := range entries {
		result = append(result, languages.Language{
			Code: entry.Language,
			Name: entry.Name,
		})
	}
	return result, nil
}

// baseURL resolves the configured base URL or the tier default.
func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	if c.Tier == config.TierPro {
		return "https://api.deepl.com"
	}
	return "https://api-free.deepl.com"
}

// authorize sets the DeepL auth header on a request.
func (c *Client) authorize(req *http.Request) {
	req.Header.Set("authorization", "DeepL-Auth-Key "+c.APIKey)
}

// doer returns the configured HTTP client or the default one.
func (c *Client) doer() Doer {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// mapFormality converts TranslaTTY formality names to DeepL's values.
func mapFormality(formality string) string {
	switch formality {
	case "formal":
		return "prefer_more"
	case "informal":
		return "prefer_less"
	default:
		return formality
	}
}

// checkStatus maps a response status to a typed error, or nil on success.
func checkStatus(status int, body []byte) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusBadRequest, http.StatusForbidden, http.StatusRequestEntityTooLarge,
		http.StatusTooManyRequests, http.StatusPaymentRequired,
		http.StatusInternalServerError, http.StatusGatewayTimeout,
		529: // DeepL "Site is almost overloaded"; no net/http constant exists.
		return &APIError{Status: status, Message: extractMessage(body)}
	default:
		return &UnexpectedStatusError{Status: status, Body: string(body)}
	}
}

// extractMessage pulls the "message" field out of a DeepL error body,
// falling back to the raw body.
func extractMessage(body []byte) string {
	var parsed struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Message != "" {
		return parsed.Message
	}
	return string(body)
}
