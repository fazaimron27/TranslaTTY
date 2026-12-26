package tui

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

// typeIntoFilter sends each rune of s as a printable key press, the way a
// user typing into the open picker's filter would.
func typeIntoFilter(t *testing.T, m *Model, s string) {
	t.Helper()
	for _, r := range s {
		pressKey(t, m, printKey(string(r)))
	}
}

func TestCtrlLOpensPickerForFocusedPane(t *testing.T) {
	m := newKeyModel(t)
	if m.Picker != nil {
		t.Fatalf("Picker = %v before Ctrl+L, want nil", m.Picker)
	}

	// The source pane owns the keyboard at startup, so Ctrl+L opens the
	// source picker.
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}
	if m.Picker.Kind != languages.KindSource {
		t.Errorf("Picker.Kind = %d with source focus, want KindSource", m.Picker.Kind)
	}
	if !m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen = false after Ctrl+L, want true")
	}

	// Esc closes it again, clearing both the picker and the flag.
	pressKey(t, m, specialKey(tea.KeyEsc))
	if m.Picker != nil {
		t.Error("Picker still set after Esc, want nil")
	}
	if m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen still true after Esc, want false")
	}

	// The target pane opens a target picker.
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L with target focus, want a picker")
	}
	if m.Picker.Kind != languages.KindTarget {
		t.Errorf("Picker.Kind = %d with target focus, want KindTarget", m.Picker.Kind)
	}
	pressKey(t, m, specialKey(tea.KeyEsc))

	// The history pane opens a target picker too, the way FluenTUI's
	// open_language_picker/1 maps anything but :source onto :target.
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusHistory
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L with history focus, want a picker")
	}
	if m.Picker.Kind != languages.KindTarget {
		t.Errorf("Picker.Kind = %d with history focus, want KindTarget", m.Picker.Kind)
	}
}

func TestPickerFiltersByQuery(t *testing.T) {
	m := newKeyModel(t)
	// A target picker's list includes the regional Portuguese variants,
	// which the source list leaves out.
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}

	typeIntoFilter(t, m, "port")

	if got := m.Picker.Filter.Value(); got != "port" {
		t.Errorf("Filter.Value() = %q after typing \"port\", want \"port\"", got)
	}
	codes := make(map[string]bool, len(m.Picker.Items))
	for _, l := range m.Picker.Items {
		codes[l.Code] = true
	}
	for _, want := range []string{"PT", "PT-BR", "PT-PT"} {
		if !codes[want] {
			t.Errorf("Items missing %q after filtering by \"port\": %+v", want, m.Picker.Items)
		}
	}
	if len(m.Picker.Items) != 3 {
		t.Errorf("Items has %d entries after filtering by \"port\", want 3: %+v",
			len(m.Picker.Items), m.Picker.Items)
	}
	if m.Picker.Index != 0 {
		t.Errorf("Index = %d after refiltering, want 0 (selection resets to the top)", m.Picker.Index)
	}

	// Backspace edits the filter and refilters the list, the way
	// FluenTUI's backspace clause does.
	pressKey(t, m, specialKey(tea.KeyBackspace))
	if got := m.Picker.Filter.Value(); got != "por" {
		t.Errorf("Filter.Value() = %q after backspace, want \"por\"", got)
	}
	if len(m.Picker.Items) != 3 {
		t.Errorf("Items has %d entries after backspace to \"por\", want 3", len(m.Picker.Items))
	}
}

func TestPickerEnterSelectsTargetLanguage(t *testing.T) {
	m := newKeyModel(t)
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}

	typeIntoFilter(t, m, "spanish")
	if len(m.Picker.Items) == 0 {
		t.Fatal("Items is empty after filtering by \"spanish\", want the Spanish languages")
	}
	if m.Picker.Items[0].Code != "ES" {
		t.Errorf("first match = %q after filtering by \"spanish\", want %q", m.Picker.Items[0].Code, "ES")
	}

	cmd := pressKey(t, m, specialKey(tea.KeyEnter))
	if m.TargetLang != "ES" {
		t.Errorf("TargetLang = %q after Enter on Spanish, want %q", m.TargetLang, "ES")
	}
	if m.SourceLang != "auto" {
		t.Errorf("SourceLang = %q after selecting a target, want it unchanged at %q", m.SourceLang, "auto")
	}
	if m.Picker != nil {
		t.Error("Picker still set after Enter, want nil (closed)")
	}
	if m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen still true after Enter, want false")
	}
	// The selection flashes the change, the way FluenTUI's
	// select_language/1 does, so the expiry command comes back with it.
	if cmd == nil {
		t.Error("Enter returned nil cmd, want the message-expiry command for the flash")
	}
	if m.Message != "Target changed to Spanish (ES)" {
		t.Errorf("Message = %q after selecting Spanish, want %q", m.Message, "Target changed to Spanish (ES)")
	}
}

func TestPickerEscClosesWithoutChange(t *testing.T) {
	m := newKeyModel(t)
	srcBefore, tgtBefore := m.SourceLang, m.TargetLang

	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}

	// Give the picker state to discard.
	typeIntoFilter(t, m, "ger")
	if m.Picker.Filter.Value() != "ger" {
		t.Fatalf("test setup: Filter.Value() = %q, want \"ger\"", m.Picker.Filter.Value())
	}

	pressKey(t, m, specialKey(tea.KeyEsc))
	if m.Picker != nil {
		t.Error("Picker still set after Esc, want nil")
	}
	if m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen still true after Esc, want false")
	}
	if m.SourceLang != srcBefore || m.TargetLang != tgtBefore {
		t.Errorf("Esc changed the languages: source %q -> %q, target %q -> %q; want both unchanged",
			srcBefore, m.SourceLang, tgtBefore, m.TargetLang)
	}

	// With the picker closed, Esc quits again, the existing behavior.
	cmd := pressKey(t, m, specialKey(tea.KeyEsc))
	if cmd == nil {
		t.Fatal("second Esc returned nil cmd, want tea.Quit")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("Esc cmd returned %T, want tea.QuitMsg", msg)
	}
}

func TestPickerArrowsMoveIndexClamped(t *testing.T) {
	m := newKeyModel(t)
	pressKey(t, m, ctrlKey('l')) // source focus, so a source picker
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}

	// The source picker starts on the current source language ("auto",
	// the first entry of the source list).
	if m.Picker.Index != 0 {
		t.Errorf("initial Index = %d, want 0 (the current source language)", m.Picker.Index)
	}

	pressKey(t, m, specialKey(tea.KeyDown))
	if m.Picker.Index != 1 {
		t.Errorf("Index = %d after Down, want 1", m.Picker.Index)
	}
	pressKey(t, m, specialKey(tea.KeyDown))
	if m.Picker.Index != 2 {
		t.Errorf("Index = %d after two Downs, want 2", m.Picker.Index)
	}
	pressKey(t, m, specialKey(tea.KeyUp))
	if m.Picker.Index != 1 {
		t.Errorf("Index = %d after Up, want 1", m.Picker.Index)
	}

	// Clamped at the top.
	pressKey(t, m, specialKey(tea.KeyUp))
	if m.Picker.Index != 0 {
		t.Errorf("Index = %d after Up at the top, want 0", m.Picker.Index)
	}
	pressKey(t, m, specialKey(tea.KeyUp))
	if m.Picker.Index != 0 {
		t.Errorf("Index = %d after Up past the top, want clamped to 0", m.Picker.Index)
	}

	// Clamped at the bottom.
	for i := 0; i < len(m.Picker.Items)+3; i++ {
		pressKey(t, m, specialKey(tea.KeyDown))
	}
	if want := len(m.Picker.Items) - 1; m.Picker.Index != want {
		t.Errorf("Index = %d past the bottom, want clamped to %d", m.Picker.Index, want)
	}
}

func TestPickerOverlayKeepsHeaderAndFooter(t *testing.T) {
	m := newKeyModel(t)
	pressKey(t, m, ctrlKey('l'))
	if m.Picker == nil {
		t.Fatal("Picker = nil after Ctrl+L, want a picker")
	}

	view := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"translattey ~ ",                  // the canvas keeps its border
		" TranslaTTY · DeepL Translator ", // render/1 keeps the header
		" Source language · ",             // the picker block title
		"Filter: type to filter",          // the picker filter note
		"CODE", "TARGET LANGUAGE",         // the picker table headers
		"type: filter  |  arrows: move", // the picker footer hints
	} {
		if !strings.Contains(view, want) {
			t.Errorf("picker overlay missing %q:\n%s", want, view)
		}
	}
}

func TestPickerHighlightMatchesFilter(t *testing.T) {
	m := newKeyModel(t)
	pressKey(t, m, ctrlKey('l'))
	typeIntoFilter(t, m, "port")

	view := m.View().Content
	// The highlight wraps the matched substring in styling, so the name is
	// checked on the stripped view and the color on the raw one.
	if !strings.Contains(ansi.Strip(view), "Portuguese") {
		t.Errorf("View missing the filtered language name:\n%s", view)
	}
	// The match is painted in the palette's warning color, the color
	// FluenTUI's highlight_filter_match/2 styles matches in. #e5c07b is
	// rgb(229, 192, 123), so the truecolor SGR prefix is asserted.
	const warningTrueColor = "38;2;229;192;123"
	if !strings.Contains(view, warningTrueColor) {
		t.Errorf("View missing the highlight color %s:\n%s", warningTrueColor, view)
	}
}
