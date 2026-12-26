package tui

import (
	"errors"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// dangerTrueColor is the truecolor SGR sequence lipgloss emits for the
// palette's Danger color, #e06875 = rgb(224, 104, 117). The view tests use it
// to prove an error message is rendered in the danger color rather than in
// the default status color.
const dangerTrueColor = "38;2;224;104;117"

func TestViewShowsThreePanesAndStatusBar(t *testing.T) {
	m := newKeyModel(t)
	m.SourceLang = "auto"
	m.TargetLang = "FR"
	m.Formality = config.FormalityFormal

	v := m.View()

	if !v.AltScreen {
		t.Error("View.AltScreen = false, want true")
	}
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Errorf("View.MouseMode = %d, want tea.MouseModeCellMotion", v.MouseMode)
	}

	view := v.Content
	if view == "" {
		t.Fatal("View content is empty, want rendered panes")
	}
	for _, want := range []string{"Source", "Translation", "History", "FR"} {
		if !strings.Contains(view, want) {
			t.Errorf("View content missing %q:\n%s", want, view)
		}
	}
	// The status line reports the formality, the way FluenTUI's footer does.
	if !strings.Contains(view, "Formal") {
		t.Errorf("View content missing the formality label:\n%s", view)
	}
}

func TestViewShowsTranslationResult(t *testing.T) {
	m := newKeyModel(t)
	m.SourceLang = "auto"
	m.TargetLang = "FR"
	m.PendingRequestID = 1

	_, _ = m.Update(translationResultMsg{
		Result: &translate.Result{
			Translation: &store.Translation{
				ID:             1,
				SourceLang:     "auto",
				TargetLang:     "FR",
				SourceText:     "Hello world",
				TranslatedText: "Bonjour le monde",
				Formality:      config.FormalityDefault,
			},
			DetectedSourceLang: "EN",
		},
		RequestID: 1,
	})

	view := m.View().Content
	for _, want := range []string{"Bonjour le monde", "EN"} {
		if !strings.Contains(view, want) {
			t.Errorf("View content missing %q after a translation result:\n%s", want, view)
		}
	}
}

func TestViewShowsErrorStatus(t *testing.T) {
	m := newKeyModel(t)
	m.PendingRequestID = 1

	_, _ = m.Update(translationResultMsg{
		Err:       errors.New("network unreachable"),
		RequestID: 1,
	})

	if m.Status != StatusError {
		t.Fatalf("Status = %d after an error result, want StatusError", m.Status)
	}

	view := m.View().Content
	if !strings.Contains(view, "network unreachable") {
		t.Errorf("View content missing the error message:\n%s", view)
	}
	if !strings.Contains(view, dangerTrueColor) {
		t.Errorf("View content missing the Danger color %s:\n%s", dangerTrueColor, view)
	}
}

func TestViewRendersAtTinyWindowSize(t *testing.T) {
	m := newKeyModel(t)

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if _, ok := updated.(*Model); !ok {
		t.Fatalf("Update returned %T for a resize, want *Model", updated)
	}

	view := m.View().Content
	if view == "" {
		t.Fatal("View content is empty at 40x10, want rendered panes")
	}
	for _, want := range []string{"Source", "Translation", "History"} {
		if !strings.Contains(view, want) {
			t.Errorf("View content missing pane title %q at 40x10:\n%s", want, view)
		}
	}
}
