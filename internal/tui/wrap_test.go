package tui

// Tests for translation-pane word wrapping. FluenTUI wraps translation
// paragraphs (its Paragraph widget is built with wrap: true); the bubbles v2
// viewport renders content lines as-is, so TranslaTTY pre-wraps the
// translation to the pane width before handing it to the viewport.

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

func TestWrapTranslationWrapsLongLines(t *testing.T) {
	long := strings.Repeat("word ", 60)
	got := wrapTranslation(long, 40)
	for _, line := range strings.Split(got, "\n") {
		if lipgloss.Width(line) > 40 {
			t.Errorf("wrapped line %q has width %d, want <= 40", line, lipgloss.Width(line))
		}
	}
	if !strings.Contains(got, "word") {
		t.Errorf("wrap should keep content words, got %q", got)
	}
}

func TestWrapTranslationKeepsParagraphBreaks(t *testing.T) {
	got := wrapTranslation(
		"first para\n\nsecond para that is quite long and needs wrapping across lines",
		30)
	if !strings.Contains(got, "first para") || !strings.Contains(got, "second para") {
		t.Errorf("wrap should keep both paragraphs, got %q", got)
	}
	// The blank line between paragraphs survives, padded to the wrap width
	// by lipgloss, so check for a blank line rather than a raw "\n\n".
	foundBlank := false
	for _, line := range strings.Split(got, "\n") {
		if strings.TrimSpace(line) == "" {
			foundBlank = true
			break
		}
	}
	if !foundBlank {
		t.Errorf("wrap should preserve a blank line between paragraphs, got %q", got)
	}
}

func TestTranslationPaneWrapsInView(t *testing.T) {
	m := probeModel(t)
	m.PendingRequestID = 1
	m.PendingRequest = &requestContext{
		SourceText: "hello", SourceLang: "auto", TargetLang: "EN", Formality: "default",
	}
	tr := store.Translation{
		SourceLang: "auto", TargetLang: "EN",
		SourceText:     "hello",
		TranslatedText: "alpha " + strings.Repeat("beta ", 80) + "omega",
		Formality:      "default",
	}
	m.Update(translationResultMsg{
		RequestID: 1,
		Result: &translate.Result{
			Translation: &tr, Source: translate.SourceAPI, DetectedSourceLang: "EN",
		},
	})

	view := m.View().Content
	if !strings.Contains(view, "omega") {
		t.Errorf("tail of a long translation line should be visible when wrapped; view is missing %q", "omega")
	}
}
