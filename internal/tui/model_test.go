package tui

import (
	"io"
	"strings"
	"sync"
	"testing"

	"charm.land/bubbletea/v2"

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
		tea.WithWindowSize(80, 24),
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

	var covered int
	for _, focus := range []Focus{FocusSource, FocusTarget, FocusHistory} {
		r, ok := model.PaneRegions[focus]
		if !ok {
			t.Fatalf("PaneRegions missing a rect for focus %d", focus)
		}
		if r.Dx() != width {
			t.Errorf("pane %d width = %d, want %d", focus, r.Dx(), width)
		}
		if r.Dy() <= 0 {
			t.Errorf("pane %d height = %d, want > 0", focus, r.Dy())
		}
		covered += r.Dy()
	}
	// The three panes tile the window minus the one-row status bar.
	if covered != height-1 {
		t.Errorf("panes cover %d rows, want %d (window minus status bar)", covered, height-1)
	}

	source := model.PaneRegions[FocusSource]
	target := model.PaneRegions[FocusTarget]
	history := model.PaneRegions[FocusHistory]
	if source.Min.Y != 0 {
		t.Errorf("source pane starts at y = %d, want 0", source.Min.Y)
	}
	if target.Min.Y != source.Max.Y {
		t.Errorf("target pane starts at y = %d, want %d (end of source)", target.Min.Y, source.Max.Y)
	}
	if history.Min.Y != target.Max.Y {
		t.Errorf("history pane starts at y = %d, want %d (end of target)", history.Min.Y, target.Max.Y)
	}
	if history.Max.Y != height-1 {
		t.Errorf("history pane ends at y = %d, want %d", history.Max.Y, height-1)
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
