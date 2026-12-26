package tui

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// fakeClipboard records the bytes written through the ClipboardWriter
// interface so the copy shortcut can be verified without a real clipboard.
type fakeClipboard struct {
	written []byte
}

func (c *fakeClipboard) Write(b []byte) error {
	c.written = append([]byte(nil), b...)
	return nil
}

// newKeyModel builds a TUI model wired to the fake store and clipboard the
// keyboard tests share. The test config leaves the defaults in place: source
// "auto", target "EN", formality "default".
func newKeyModel(t *testing.T) *Model {
	t.Helper()
	cfg := testConfig(t)
	return New(cfg, &translate.Service{Config: cfg, Store: &fakeStore{}}, &fakeClipboard{})
}

// printKey builds a printable-key press such as 's' or 'S'.
func printKey(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: rune(text[0]), Text: text}
}

// specialKey builds a press for a named special key such as tea.KeyTab.
func specialKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

// ctrlKey builds a ctrl-modified letter press such as Ctrl+T.
func ctrlKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}
}

// pressKey delivers msg to the model and returns the command Update produced.
func pressKey(t *testing.T, m *Model, msg tea.KeyPressMsg) tea.Cmd {
	t.Helper()
	updated, cmd := m.Update(msg)
	if _, ok := updated.(*Model); !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	return cmd
}

func TestTabCyclesFocus(t *testing.T) {
	m := newKeyModel(t)
	if m.Focus != FocusSource {
		t.Fatalf("initial Focus = %d, want FocusSource", m.Focus)
	}

	for i, want := range []Focus{FocusTarget, FocusHistory, FocusSource} {
		pressKey(t, m, specialKey(tea.KeyTab))
		if m.Focus != want {
			t.Fatalf("Focus after Tab #%d = %d, want %d", i+1, m.Focus, want)
		}
		if want == FocusSource && !m.Source.Focused() {
			t.Error("Source editor not focused after cycling back to it")
		}
		if want != FocusSource && m.Source.Focused() {
			t.Errorf("Source editor still focused while Focus = %d", want)
		}
	}
}

func TestCtrlTStartsTranslateCommand(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Hello world")

	cmd := pressKey(t, m, ctrlKey('t'))
	if cmd == nil {
		t.Fatal("Ctrl+T returned nil cmd, want a translate command")
	}
	if m.PendingRequestID == 0 {
		t.Error("PendingRequestID = 0 after Ctrl+T, want a request id set")
	}
	if m.Status != StatusTranslating {
		t.Errorf("Status = %d after Ctrl+T, want StatusTranslating", m.Status)
	}

	// An empty editor flashes instead of starting a request, mirroring
	// FluenTUI's start_translation/1. The flash returns the message-expiry
	// command, so a non-nil cmd is expected.
	empty := newKeyModel(t)
	if cmd := pressKey(t, empty, ctrlKey('t')); cmd == nil {
		t.Error("Ctrl+T with empty source returned nil cmd, want the message-expiry command")
	}
	if empty.Message != "Source text is empty" {
		t.Errorf("Message = %q after empty Ctrl+T, want %q", empty.Message, "Source text is empty")
	}
	if empty.Status != StatusError {
		t.Errorf("Status = %d after empty Ctrl+T, want StatusError", empty.Status)
	}
}

func TestEnterTranslatesWhenSourceFocused(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Good morning")

	cmd := pressKey(t, m, specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("Enter with source focused returned nil cmd, want a translate command")
	}
	if m.PendingRequestID == 0 {
		t.Error("PendingRequestID = 0 after Enter, want a request id set")
	}

	// Enter outside the source pane does not translate.
	other := newKeyModel(t)
	other.Source.SetValue("Good morning")
	pressKey(t, other, specialKey(tea.KeyTab)) // FocusTarget
	if cmd := pressKey(t, other, specialKey(tea.KeyEnter)); cmd != nil {
		t.Errorf("Enter with target focused returned cmd, want nil")
	}
	if other.PendingRequestID != 0 {
		t.Errorf("PendingRequestID = %d after Enter with target focused, want 0", other.PendingRequestID)
	}
}

func TestSecondCtrlTWhilePendingIsIgnored(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Hello")

	pressKey(t, m, ctrlKey('t'))
	first := m.PendingRequestID
	if first == 0 {
		t.Fatal("PendingRequestID = 0 after first Ctrl+T, want a request id set")
	}

	cmd := pressKey(t, m, ctrlKey('t'))
	if cmd != nil {
		t.Errorf("second Ctrl+T returned cmd, want nil while a request is pending")
	}
	if m.PendingRequestID != first {
		t.Errorf("PendingRequestID = %d after second Ctrl+T, want %d (unchanged)",
			m.PendingRequestID, first)
	}
}

func TestSSwapsLanguages(t *testing.T) {
	m := newKeyModel(t)
	// The swap shortcut acts while a non-source pane has focus, so the
	// letter is a shortcut rather than typed text.
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	if m.SourceLang != "auto" || m.TargetLang != "EN" {
		t.Fatalf("test setup: SourceLang = %q, TargetLang = %q, want auto/EN",
			m.SourceLang, m.TargetLang)
	}

	pressKey(t, m, printKey("S"))
	if m.SourceLang != "EN" || m.TargetLang != "auto" {
		t.Errorf("after S: SourceLang = %q, TargetLang = %q, want EN/auto",
			m.SourceLang, m.TargetLang)
	}
}

func TestFCyclesFormality(t *testing.T) {
	m := newKeyModel(t)
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	if m.Formality != config.FormalityDefault {
		t.Fatalf("test setup: Formality = %q, want %q", m.Formality, config.FormalityDefault)
	}

	for _, want := range []string{config.FormalityFormal, config.FormalityInformal, config.FormalityDefault} {
		pressKey(t, m, printKey("F"))
		if m.Formality != want {
			t.Fatalf("Formality = %q, want %q", m.Formality, want)
		}
	}
}

func TestJKMovesHistoryIndexClamped(t *testing.T) {
	m := newKeyModel(t)
	m.History = []store.Translation{
		{ID: 1, SourceText: "one", TranslatedText: "uno"},
		{ID: 2, SourceText: "two", TranslatedText: "dos"},
		{ID: 3, SourceText: "three", TranslatedText: "tres"},
	}
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusHistory

	pressKey(t, m, printKey("j"))
	if m.HistoryIndex != 1 {
		t.Errorf("HistoryIndex = %d after j, want 1", m.HistoryIndex)
	}
	pressKey(t, m, specialKey(tea.KeyDown))
	if m.HistoryIndex != 2 {
		t.Errorf("HistoryIndex = %d after down, want 2", m.HistoryIndex)
	}
	pressKey(t, m, specialKey(tea.KeyDown)) // clamped at the last row
	if m.HistoryIndex != 2 {
		t.Errorf("HistoryIndex = %d past the end, want clamped to 2", m.HistoryIndex)
	}
	pressKey(t, m, printKey("k"))
	if m.HistoryIndex != 1 {
		t.Errorf("HistoryIndex = %d after k, want 1", m.HistoryIndex)
	}
	pressKey(t, m, specialKey(tea.KeyUp))
	if m.HistoryIndex != 0 {
		t.Errorf("HistoryIndex = %d after up, want 0", m.HistoryIndex)
	}
	pressKey(t, m, specialKey(tea.KeyUp)) // clamped at the first row
	if m.HistoryIndex != 0 {
		t.Errorf("HistoryIndex = %d before the start, want clamped to 0", m.HistoryIndex)
	}

	// An empty history keeps the index at zero.
	m.History = nil
	pressKey(t, m, printKey("j"))
	if m.HistoryIndex != 0 {
		t.Errorf("HistoryIndex = %d with empty history, want 0", m.HistoryIndex)
	}
}

func TestTargetFocusScrollsTranslationViewport(t *testing.T) {
	m := newKeyModel(t)
	m.History = []store.Translation{
		{ID: 1, SourceText: "one", TranslatedText: "uno"},
		{ID: 2, SourceText: "two", TranslatedText: "dos"},
	}
	m.TranslationView.SetContent(strings.Repeat("translation line\n", 30))
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget

	pressKey(t, m, printKey("j"))
	if m.TranslationView.YOffset() < 1 {
		t.Errorf("YOffset = %d after j with target focus, want > 0", m.TranslationView.YOffset())
	}
	if m.TargetScroll < 1 {
		t.Errorf("TargetScroll = %d after j with target focus, want > 0", m.TargetScroll)
	}
	if m.HistoryIndex != 1 {
		t.Errorf("HistoryIndex = %d after j with target focus, want 1", m.HistoryIndex)
	}

	pressKey(t, m, printKey("k"))
	if m.TranslationView.YOffset() != 0 {
		t.Errorf("YOffset = %d after k, want 0", m.TranslationView.YOffset())
	}
	if m.TargetScroll != 0 {
		t.Errorf("TargetScroll = %d after k, want 0", m.TargetScroll)
	}
}

func TestCopyFiresClipboardCommand(t *testing.T) {
	m := newKeyModel(t)
	m.TranslatedText = "Bonjour le monde"
	pressKey(t, m, specialKey(tea.KeyTab)) // FocusTarget

	cmd := pressKey(t, m, printKey("c"))
	if cmd == nil {
		t.Fatal("c returned nil cmd, want a clipboard command")
	}
	msg := cmd()
	done, ok := msg.(clipboardDoneMsg)
	if !ok {
		t.Fatalf("copy cmd returned %T, want clipboardDoneMsg", msg)
	}
	if done.Err != nil {
		t.Errorf("clipboard write error: %v", done.Err)
	}
	clip, ok := m.Clipboard.(*fakeClipboard)
	if !ok {
		t.Fatalf("Clipboard is %T, want *fakeClipboard", m.Clipboard)
	}
	if string(clip.written) != "Bonjour le monde" {
		t.Errorf("clipboard received %q, want %q", clip.written, "Bonjour le monde")
	}

	// An empty pane has nothing to copy; the flash returns the
	// message-expiry command rather than nil.
	m.TranslatedText = ""
	if cmd := pressKey(t, m, printKey("c")); cmd == nil {
		t.Error("c with an empty translation returned nil cmd, want the message-expiry command")
	}
	if m.Message != "Nothing to copy" {
		t.Errorf("Message = %q after empty copy, want %q", m.Message, "Nothing to copy")
	}
}

func TestEscQuits(t *testing.T) {
	m := newKeyModel(t)

	cmd := pressKey(t, m, specialKey(tea.KeyEsc))
	if cmd == nil {
		t.Fatal("Esc returned nil cmd, want tea.Quit")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("Esc cmd returned %T, want tea.QuitMsg", msg)
	}
}

func TestEscClosesPickerBeforeQuitting(t *testing.T) {
	m := newKeyModel(t)
	m.LanguagePickerOpen = true

	cmd := pressKey(t, m, specialKey(tea.KeyEsc))
	if cmd != nil {
		t.Errorf("Esc with the picker open returned a cmd, want nil (close the picker)")
	}
	if m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen still true after Esc closed the picker")
	}

	cmd = pressKey(t, m, specialKey(tea.KeyEsc))
	if cmd == nil {
		t.Fatal("second Esc returned nil cmd, want tea.Quit")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("Esc cmd returned %T, want tea.QuitMsg", msg)
	}
}

func TestCtrlLOpensLanguagePicker(t *testing.T) {
	m := newKeyModel(t)

	pressKey(t, m, ctrlKey('l'))
	if !m.LanguagePickerOpen {
		t.Error("LanguagePickerOpen = false after Ctrl+L, want true")
	}
}

func TestTypingInSourceDoesNotTriggerShortcuts(t *testing.T) {
	m := newKeyModel(t)
	if m.Focus != FocusSource {
		t.Fatalf("test setup: Focus = %d, want FocusSource", m.Focus)
	}

	pressKey(t, m, printKey("s"))
	pressKey(t, m, printKey("f"))

	if got := m.Source.Value(); got != "sf" {
		t.Errorf("Source.Value() = %q after typing s and f, want %q", got, "sf")
	}
	if m.SourceLang != "auto" || m.TargetLang != "EN" {
		t.Errorf("typing s changed languages: SourceLang = %q, TargetLang = %q, want auto/EN",
			m.SourceLang, m.TargetLang)
	}
	if m.Formality != config.FormalityDefault {
		t.Errorf("Formality = %q after typing f, want %q", m.Formality, config.FormalityDefault)
	}
}
