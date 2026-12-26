package tui

import (
	"io"
	"strings"
	"sync"
	"testing"

	"charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Parse("deepl_api_key = test-key\n")
	if err != nil {
		t.Fatalf("parsing test config: %v", err)
	}
	return cfg
}

// fakeStore is a translate.StoreIface backed by a fixed slice of
// translations. It only needs to serve the history load the TUI model
// performs on Init.
type fakeStore struct {
	translations []store.Translation
}

func (s *fakeStore) LookupTranslation(sourceLang, targetLang, sourceText, formality string) (*store.Translation, error) {
	return nil, nil
}

func (s *fakeStore) InsertTranslation(t store.Translation) (*store.Translation, store.InsertStatus, error) {
	return &t, store.InsertInserted, nil
}

func (s *fakeStore) ListHistory(limit int) ([]store.Translation, error) {
	if limit > 0 && len(s.translations) > limit {
		return s.translations[:limit], nil
	}
	return s.translations, nil
}

// gatedInput holds its input back until the gate channel closes, so the
// history-load command is guaranteed to have been processed before the quit
// key reaches the model.
type gatedInput struct {
	gate   <-chan struct{}
	reader *strings.Reader
}

func (g gatedInput) Read(p []byte) (int, error) {
	<-g.gate
	return g.reader.Read(p)
}

// historyModel records when a historyLoadedMsg reaches Update so the test can
// release the gated input afterwards.
type historyModel struct {
	*Model
	seen chan struct{}
	once *sync.Once
}

func (h historyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := h.Model.Update(msg)
	if _, ok := msg.(historyLoadedMsg); ok {
		h.once.Do(func() { close(h.seen) })
	}
	return h, cmd
}

func TestInitLoadsHistory(t *testing.T) {
	cfg := testConfig(t)
	st := &fakeStore{translations: []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "FR", SourceText: "Hello world", TranslatedText: "Bonjour le monde", Formality: config.FormalityDefault},
		{ID: 2, SourceLang: "EN", TargetLang: "DE", SourceText: "Good morning", TranslatedText: "Guten Morgen", Formality: config.FormalityDefault},
	}}
	svc := &translate.Service{Config: cfg, Store: st}

	seen := make(chan struct{})
	m := &historyModel{Model: New(cfg, svc, nil), seen: seen, once: &sync.Once{}}

	p := tea.NewProgram(m,
		tea.WithInput(gatedInput{gate: seen, reader: strings.NewReader("\x03")}),
		tea.WithWindowSize(80, 30),
		tea.WithOutput(io.Discard),
	)
	final, err := p.Run()
	if err != nil {
		t.Fatalf("running program: %v", err)
	}

	model, ok := final.(historyModel)
	if !ok {
		t.Fatalf("final model is %T, want historyModel", final)
	}
	if len(model.History) != 2 {
		t.Errorf("History has %d entries, want 2", len(model.History))
	}
	view := model.View().Content
	for _, want := range []string{"Hello world", "Good morning"} {
		if !strings.Contains(view, want) {
			t.Errorf("View content missing %q:\n%s", want, view)
		}
	}
}

func TestResizeComputesPaneRegions(t *testing.T) {
	cfg := testConfig(t)
	m := New(cfg, &translate.Service{Config: cfg, Store: &fakeStore{}}, nil)

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}

	const width, height = 80, 24
	if len(model.PaneRegions) != 3 {
		t.Fatalf("PaneRegions has %d panes, want 3", len(model.PaneRegions))
	}

	// The canvas insets every pane by the canvas margin on each side.
	paneWidth := width - 2*canvasMargin
	source := model.PaneRegions[FocusSource]
	target := model.PaneRegions[FocusTarget]
	history := model.PaneRegions[FocusHistory]
	for _, pane := range []struct {
		name string
		rect uv.Rectangle
	}{{"source", source}, {"target", target}, {"history", history}} {
		if pane.rect.Dx() != paneWidth {
			t.Errorf("%s pane width = %d, want %d", pane.name, pane.rect.Dx(), paneWidth)
		}
		if pane.rect.Dy() <= 0 {
			t.Errorf("%s pane height = %d, want > 0", pane.name, pane.rect.Dy())
		}
		if pane.rect.Min.X != canvasMargin {
			t.Errorf("%s pane starts at x = %d, want %d", pane.name, pane.rect.Min.X, canvasMargin)
		}
	}

	// Below the 4-row header and above the 3-row footer, with the one-row
	// spacing the body split leaves between the editor band and history.
	if source.Min.Y != canvasMargin+headerHeight {
		t.Errorf("source pane starts at y = %d, want %d (canvas margin + header)",
			source.Min.Y, canvasMargin+headerHeight)
	}
	if target.Min.Y != source.Max.Y+layoutSpacing {
		t.Errorf("target pane starts at y = %d, want %d (end of source + spacing)",
			target.Min.Y, source.Max.Y+layoutSpacing)
	}
	if history.Min.Y != target.Max.Y+layoutSpacing {
		t.Errorf("history pane starts at y = %d, want %d (end of target + spacing)",
			history.Min.Y, target.Max.Y+layoutSpacing)
	}
	if history.Max.Y != height-canvasMargin-footerHeight {
		t.Errorf("history pane ends at y = %d, want %d (window minus footer and margin)",
			history.Max.Y, height-canvasMargin-footerHeight)
	}
}

func TestPasteMsgInsertsIntoSourceAndInvalidates(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Hello")
	m.TranslatedText = "Bonjour"
	m.TargetScroll = 2
	m.SourceScroll = 3
	m.DetectedSourceLang = "EN"
	m.CompletedRequest = &requestContext{
		SourceText: "Hello",
		SourceLang: "auto",
		TargetLang: "EN",
		Formality:  config.FormalityDefault,
	}

	updated, _ := m.Update(tea.PasteMsg{Content: " world"})
	if _, ok := updated.(*Model); !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}

	if got := m.Source.Value(); !strings.Contains(got, " world") {
		t.Errorf("Source.Value() = %q after paste, want it to contain %q", got, " world")
	}
	if m.SourceScroll != 0 {
		t.Errorf("SourceScroll = %d after paste, want 0", m.SourceScroll)
	}
	// The pasted text changes the request context, so the completed
	// translation is invalidated the way FluenTUI's paste clause does.
	if m.TranslatedText != "" {
		t.Errorf("TranslatedText = %q after paste, want it invalidated to empty", m.TranslatedText)
	}
	if m.TargetScroll != 0 {
		t.Errorf("TargetScroll = %d after paste, want 0", m.TargetScroll)
	}
	if m.DetectedSourceLang != "" {
		t.Errorf("DetectedSourceLang = %q after paste, want it cleared", m.DetectedSourceLang)
	}
	if m.CompletedRequest != nil {
		t.Errorf("CompletedRequest = %+v after paste, want nil", *m.CompletedRequest)
	}
}

func TestInvalidateCompletedTranslationKeepsCurrentResult(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Hello")
	m.TranslatedText = "Bonjour"
	m.DetectedSourceLang = "EN"
	m.CompletedRequest = &requestContext{
		SourceText: "Hello",
		SourceLang: "auto",
		TargetLang: "EN",
		Formality:  config.FormalityDefault,
	}

	// The context still matches, so the translation survives.
	m.invalidateCompletedTranslation()
	if m.TranslatedText != "Bonjour" {
		t.Errorf("TranslatedText = %q with a matching context, want it kept", m.TranslatedText)
	}

	// Editing the source changes the context, so it is cleared.
	m.Source.SetValue("Hello again")
	m.invalidateCompletedTranslation()
	if m.TranslatedText != "" {
		t.Errorf("TranslatedText = %q after the context changed, want it cleared", m.TranslatedText)
	}
	if m.CompletedRequest != nil {
		t.Errorf("CompletedRequest = %+v after invalidation, want nil", *m.CompletedRequest)
	}
	if m.DetectedSourceLang != "" {
		t.Errorf("DetectedSourceLang = %q after invalidation, want it cleared", m.DetectedSourceLang)
	}
}

func TestSourceKeyInvalidatesCompletedTranslation(t *testing.T) {
	m := newKeyModel(t)
	m.Source.SetValue("Hello")
	m.TranslatedText = "Bonjour"
	m.CompletedRequest = &requestContext{
		SourceText: "Hello",
		SourceLang: "auto",
		TargetLang: "EN",
		Formality:  config.FormalityDefault,
	}

	// Typing into the source pane changes the context, the way
	// FluenTUI's handle_focused_key(:source) invalidates.
	pressKey(t, m, printKey("!"))
	if got := m.Source.Value(); got != "Hello!" {
		t.Errorf("Source.Value() = %q after typing, want %q", got, "Hello!")
	}
	if m.TranslatedText != "" {
		t.Errorf("TranslatedText = %q after typing into the source, want it invalidated", m.TranslatedText)
	}
}

func TestHistoryLoadedMsgPopulatesHistory(t *testing.T) {
	cfg := testConfig(t)
	m := New(cfg, &translate.Service{Config: cfg, Store: &fakeStore{}}, nil)

	msg := historyLoadedMsg{Translations: []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "FR", SourceText: "Hello world", TranslatedText: "Bonjour le monde", Formality: config.FormalityDefault},
		{ID: 2, SourceLang: "EN", TargetLang: "DE", SourceText: "Good morning", TranslatedText: "Guten Morgen", Formality: config.FormalityDefault},
	}}

	updated, _ := m.Update(msg)
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	if len(model.History) != 2 {
		t.Fatalf("History has %d entries, want 2", len(model.History))
	}
	if model.HistoryIndex != 0 {
		t.Errorf("HistoryIndex = %d, want 0", model.HistoryIndex)
	}
	if model.History[0].SourceText != "Hello world" || model.History[1].SourceText != "Good morning" {
		t.Errorf("History not populated in load order: %+v", model.History)
	}
}
