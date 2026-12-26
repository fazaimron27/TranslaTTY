package clipboard

// Tests for the clipboard writer: the bytes the TUI copy path hands the
// writer reach the clipboard backend unchanged, a failing backend surfaces as
// a status-line message instead of a crash, and the translation pane scrolls
// on j/k while it owns the keyboard. The TUI-side checks build a real
// tui.Model so the copy and scroll behaviour is verified end to end, the way
// FluenTUI's clipboard flow works in lib/fluentui/tui.ex.

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
	"github.com/fazaimron27/TranslaTTY/internal/tui"
)

// fakeWriter is a tui.ClipboardWriter that records the bytes it receives and
// returns a configured error, so the copy path can be verified without a
// real clipboard.
type fakeWriter struct {
	written []byte
	writes  int
	err     error
}

func (f *fakeWriter) Write(b []byte) error {
	f.writes++
	f.written = append([]byte(nil), b...)
	return f.err
}

// fakeStore is a translate.StoreIface backed by nothing; these tests never
// run a translation, they only need a service to build a model with.
type fakeStore struct{}

func (s *fakeStore) LookupTranslation(sourceLang, targetLang, sourceText, formality string) (*store.Translation, error) {
	return nil, nil
}

func (s *fakeStore) InsertTranslation(t store.Translation) (*store.Translation, store.InsertStatus, error) {
	return &t, store.InsertInserted, nil
}

func (s *fakeStore) ListHistory(limit int) ([]store.Translation, error) {
	return nil, nil
}

// newTestModel builds a TUI model wired to the given clipboard writer.
func newTestModel(t *testing.T, clip tui.ClipboardWriter) *tui.Model {
	t.Helper()
	cfg, err := config.Parse("deepl_api_key = test-key\n")
	if err != nil {
		t.Fatalf("parsing test config: %v", err)
	}
	return tui.New(cfg, &translate.Service{Config: cfg, Store: &fakeStore{}}, clip)
}

// press sends one key press through the model's Update and returns the
// command it produced.
func press(t *testing.T, m *tui.Model, code rune, text string) tea.Cmd {
	t.Helper()
	updated, cmd := m.Update(tea.KeyPressMsg{Code: code, Text: text})
	if _, ok := updated.(*tui.Model); !ok {
		t.Fatalf("Update returned %T, want *tui.Model", updated)
	}
	return cmd
}

func TestCopyWritesTextViaWriter(t *testing.T) {
	// The writer satisfies the interface the TUI injects.
	var _ tui.ClipboardWriter = (*Writer)(nil)

	// The writer hands the bytes to the underlying clipboard write unchanged.
	var got []byte
	w := newWriter(func(b []byte) error {
		got = append([]byte(nil), b...)
		return nil
	})
	if err := w.Write([]byte("Bonjour le monde")); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	if string(got) != "Bonjour le monde" {
		t.Errorf("clipboard backend received %q, want %q", got, "Bonjour le monde")
	}

	// End to end, the TUI copy path calls the injected writer with the
	// focused pane's text: with the translation pane focused, 'c' copies
	// the current translation.
	clip := &fakeWriter{}
	m := newTestModel(t, clip)
	m.TranslatedText = "Bonjour le monde"
	press(t, m, tea.KeyTab, "") // FocusTarget

	cmd := press(t, m, 'c', "c")
	if cmd == nil {
		t.Fatal("copy key returned nil cmd, want a clipboard command")
	}
	msg := cmd()
	if msg == nil {
		t.Fatal("copy cmd returned nil msg, want the clipboard result")
	}
	if clip.writes != 1 {
		t.Errorf("Write called %d times, want 1", clip.writes)
	}
	if string(clip.written) != "Bonjour le monde" {
		t.Errorf("clipboard received %q, want %q", clip.written, "Bonjour le monde")
	}
}

func TestCopyFailureShowsStatusMessage(t *testing.T) {
	// The real writer surfaces a failing backend instead of panicking.
	failing := newWriter(func([]byte) error { return errors.New("no clipboard") })
	if err := failing.Write([]byte("hello")); err == nil || err.Error() != "no clipboard" {
		t.Errorf("Write error = %v, want the backend failure", err)
	}

	// End to end, a failing writer flashes the error on the status line and
	// the app keeps running.
	clip := &fakeWriter{err: errors.New("no clipboard")}
	m := newTestModel(t, clip)
	m.TranslatedText = "Bonjour le monde"
	press(t, m, tea.KeyTab, "") // FocusTarget

	cmd := press(t, m, 'c', "c")
	if cmd == nil {
		t.Fatal("copy key returned nil cmd, want a clipboard command")
	}
	msg := cmd()
	if msg == nil {
		t.Fatal("copy cmd returned nil msg, want the clipboard result")
	}
	if !strings.Contains(fmt.Sprintf("%T", msg), "clipboardDoneMsg") {
		t.Errorf("copy cmd returned %T, want a clipboardDoneMsg carrying the error", msg)
	}

	// The failure message reaches Update, which reports it on the status
	// line; the model stays alive and renderable (no crash).
	updated, expiry := m.Update(msg)
	got, ok := updated.(*tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want *tui.Model", updated)
	}
	if got.Status != tui.StatusError {
		t.Errorf("Status = %d after a clipboard failure, want StatusError", got.Status)
	}
	if !strings.Contains(got.Message, "no clipboard") {
		t.Errorf("Message = %q, want it to carry the clipboard error", got.Message)
	}
	if expiry == nil {
		t.Error("clipboard failure returned nil cmd, want the message-expiry command")
	}
	if view := got.View().Content; !strings.Contains(view, "no clipboard") {
		t.Errorf("View missing the clipboard error message:\n%s", view)
	}
}

func TestTargetFocusScrollsOnJK(t *testing.T) {
	clip := &fakeWriter{}
	m := newTestModel(t, clip)
	long := strings.Repeat("translation line\n", 30)
	m.TranslatedText = long
	m.TranslationView.SetContent(long)

	press(t, m, tea.KeyTab, "") // FocusTarget

	// With the translation pane focused the copy shortcut still works next
	// to the scroll keys, mirroring FluenTUI's clipboard flow.
	cmd := press(t, m, 'c', "c")
	if cmd == nil {
		t.Fatal("copy key returned nil cmd with target focus, want a clipboard command")
	}
	cmd() // run the clipboard write
	if string(clip.written) != long {
		t.Errorf("clipboard received %q, want the focused translation", clip.written)
	}

	// j scrolls the translation pane down and tracks the offset; the source
	// pane keeps its own offset untouched.
	press(t, m, 'j', "j")
	if m.TargetScroll != 1 {
		t.Errorf("TargetScroll = %d after j with target focus, want 1", m.TargetScroll)
	}
	if m.TranslationView.YOffset() < 1 {
		t.Errorf("YOffset = %d after j with target focus, want > 0", m.TranslationView.YOffset())
	}
	if m.SourceScroll != 0 {
		t.Errorf("SourceScroll = %d after j on the target pane, want 0", m.SourceScroll)
	}

	// k scrolls back up to the top.
	press(t, m, 'k', "k")
	if m.TargetScroll != 0 {
		t.Errorf("TargetScroll = %d after k, want 0", m.TargetScroll)
	}
	if m.TranslationView.YOffset() != 0 {
		t.Errorf("YOffset = %d after k, want 0", m.TranslationView.YOffset())
	}
}
