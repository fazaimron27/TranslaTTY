package tui

import (
	"errors"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// dangerTrueColor is the truecolor SGR sequence lipgloss emits for the
// palette's Danger color, #e06875 = rgb(224, 104, 117). The view tests use it
// to prove an error message is rendered in the danger color rather than in
// the default status color.
const dangerTrueColor = "38;2;224;104;117"

// strippedLines renders the model and returns its ANSI-stripped view split
// into lines, so layout assertions can inspect individual rows.
func strippedLines(m *Model) []string {
	return strings.Split(ansi.Strip(m.View().Content), "\n")
}

// lineContaining returns the first stripped line containing want, or fails
// the test when no line does.
func lineContaining(t *testing.T, lines []string, want string) string {
	t.Helper()
	for _, line := range lines {
		if strings.Contains(line, want) {
			return line
		}
	}
	t.Fatalf("no view line contains %q:\n%s", want, strings.Join(lines, "\n"))
	return ""
}

func TestViewShowsCanvasHeaderPanesAndFooter(t *testing.T) {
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
	for _, want := range []string{
		" translattey ~ ",                 // the canvas title
		" TranslaTTY · DeepL Translator ", // the header title
		"TranslaTTY",                      // the header app name
		"AUTO to FR",                      // the header language route
		"Formal",                          // the header formality label
		"Source editor",                   // the header focus label
		"SOURCE  AUTO",                    // the source pane title
		"TRANSLATION  FR",                 // the translation pane title
		"HISTORY  0",                      // the history pane title
	} {
		if !strings.Contains(view, want) {
			t.Errorf("View content missing %q:\n%s", want, view)
		}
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
	// The detected language shows up in the header route as well.
	if !strings.Contains(ansi.Strip(view), "AUTO (EN) to FR") {
		t.Errorf("View content missing the detected-language route:\n%s", view)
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

	// At 40x10 the canvas fits the header and the top of the source pane;
	// everything below is clipped the way a ratatui frame clips overflow.
	view := m.View().Content
	if view == "" {
		t.Fatal("View content is empty at 40x10, want rendered panes")
	}
	for _, want := range []string{"translattey", "TranslaTTY · DeepL Translator", "SOURCE"} {
		if !strings.Contains(ansi.Strip(view), want) {
			t.Errorf("View content missing %q at 40x10:\n%s", want, view)
		}
	}
}

func TestViewHeaderShowsNameRouteFormalityAndFocus(t *testing.T) {
	m := newKeyModel(t)
	// The test config leaves the defaults: auto source, EN target, default
	// formality, and the source pane focused at startup.
	lines := strippedLines(m)

	// The block title rides on the header's top border.
	lineContaining(t, lines, "TranslaTTY · DeepL Translator")

	line1 := lineContaining(t, lines, "AUTO to EN")
	if !strings.Contains(line1, "TranslaTTY") {
		t.Errorf("route line missing the app name: %q", line1)
	}
	line2 := lineContaining(t, lines, "Source editor")
	if !strings.Contains(line2, "Default") {
		t.Errorf("focus line missing the formality label: %q", line2)
	}
}

func TestViewEditorsSideBySideWhenWide(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// At 120 columns the source and translation panes share a row, the
	// horizontal branch of FluenTUI's editor_areas/2.
	line := lineContaining(t, strippedLines(m), "SOURCE  AUTO")
	if !strings.Contains(line, "TRANSLATION  EN") {
		t.Errorf("source and translation panes are not side by side at 120x30:\n%s", line)
	}
}

func TestViewEditorsStackedWhenNarrow(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// At 80 columns, below the 88-column guard, the panes stack.
	lines := strippedLines(m)
	source := lineContaining(t, lines, "SOURCE  AUTO")
	if strings.Contains(source, "TRANSLATION  EN") {
		t.Errorf("source and translation panes are side by side at 80x24, want stacked:\n%s", source)
	}
	lineContaining(t, lines, "TRANSLATION  EN")
}

func TestViewHistoryColumnsWide(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.History = []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "ID", SourceText: "Fair  question",
			TranslatedText: "Pertanyaan yang wajar", Formality: config.FormalityDefault},
	}

	lines := strippedLines(m)
	header := lineContaining(t, lines, "LANGUAGE")
	if !strings.Contains(header, "TONE") {
		t.Errorf("history header at 120 columns missing the TONE column:\n%s", header)
	}
	row := lineContaining(t, lines, "AUTO to ID")
	if !strings.Contains(row, "Default") {
		t.Errorf("history row at 120 columns missing the tone cell:\n%s", row)
	}
	// one_line/1 collapses the whitespace run in the source text.
	if !strings.Contains(row, "Fair question") {
		t.Errorf("history row did not collapse whitespace:\n%s", row)
	}
}

func TestViewHistoryColumnsNarrow(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.History = []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "ID", SourceText: "Fair question",
			TranslatedText: "Pertanyaan yang wajar", Formality: config.FormalityDefault},
	}

	lines := strippedLines(m)
	header := lineContaining(t, lines, "LANGUAGE")
	// Below the 82-column guard the table drops the TONE column.
	if strings.Contains(header, "TONE") {
		t.Errorf("history header at 80 columns should not carry the TONE column:\n%s", header)
	}
	for _, want := range []string{"LANGUAGE", "SOURCE", "TRANSLATION"} {
		if !strings.Contains(header, want) {
			t.Errorf("history header at 80 columns missing %q:\n%s", want, header)
		}
	}
}

func TestViewFooterHelpHintsWide(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	footer := lineContaining(t, strippedLines(m), "Tab focus")
	for _, want := range []string{
		"Tab focus", "Ctrl+T translate", "Ctrl+L language", "S swap",
		"F tone", "J/K history", "C copy", "Esc quit",
	} {
		if !strings.Contains(footer, want) {
			t.Errorf("wide footer missing hint %q:\n%s", want, footer)
		}
	}
}

func TestViewFooterHelpHintsNarrow(t *testing.T) {
	m := newKeyModel(t)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})

	// Below the 74-column guard the footer drops to the short hint list.
	footer := lineContaining(t, strippedLines(m), "Ctrl+T translate")
	for _, want := range []string{"Ctrl+T translate", "Ctrl+L language", "Esc quit"} {
		if !strings.Contains(footer, want) {
			t.Errorf("narrow footer missing hint %q:\n%s", want, footer)
		}
	}
	if strings.Contains(footer, "Tab focus") {
		t.Errorf("narrow footer should not carry the Tab focus hint:\n%s", footer)
	}
}

func TestViewFooterMessageWithDetectedLanguage(t *testing.T) {
	m := newKeyModel(t)
	m.Message = "Translated via cache"
	m.Status = StatusIdle
	m.DetectedSourceLang = "DE"

	footer := lineContaining(t, strippedLines(m), "Translated via cache")
	if !strings.Contains(footer, "Detected DE") {
		t.Errorf("footer message missing the detected-language detail:\n%s", footer)
	}
}

func TestViewFocusedPaneUsesThickBorder(t *testing.T) {
	m := newKeyModel(t)

	// The source pane owns the keyboard at startup, so it draws with the
	// thick border FluenTUI's panel_block/3 gives the focused pane.
	source := lineContaining(t, strippedLines(m), "SOURCE  AUTO")
	if !strings.Contains(source, "┏") || !strings.Contains(source, "━") {
		t.Errorf("focused source pane does not use the thick border:\n%s", source)
	}

	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	lines := strippedLines(m)
	target := lineContaining(t, lines, "TRANSLATION  EN")
	if !strings.Contains(target, "┏") || !strings.Contains(target, "━") {
		t.Errorf("focused translation pane does not use the thick border:\n%s", target)
	}
	source = lineContaining(t, lines, "SOURCE  AUTO")
	if !strings.Contains(source, "╭") {
		t.Errorf("unfocused source pane does not use the rounded border:\n%s", source)
	}
}
