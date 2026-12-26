// Package tui implements TranslaTTY's terminal interface as a Bubble Tea
// model. The structure ports FluenTUI's FluenTUI.TUI module to Go: a source
// editor on top, the translation in the middle, a history pane at the
// bottom, and a status line along the very bottom edge.
package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	"charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// Focus identifies which pane currently owns the keyboard.
type Focus int

const (
	// FocusSource is the source-text editor pane.
	FocusSource Focus = iota
	// FocusTarget is the translation pane.
	FocusTarget
	// FocusHistory is the translation-history pane.
	FocusHistory
)

// StatusKind is the state the status line reports.
type StatusKind int

const (
	// StatusIdle means no translation is in flight and nothing is wrong.
	StatusIdle StatusKind = iota
	// StatusTranslating means a translation request is in flight.
	StatusTranslating
	// StatusError means the last operation failed.
	StatusError
)

const (
	// historyLimit is how many recent translations the history pane loads,
	// mirroring FluenTUI's Translator.history(100).
	historyLimit = 100

	// messageTTL is how long a status-line message stays before expiring,
	// mirroring FluenTUI's flash/3 (3_000 ms).
	messageTTL = 3 * time.Second

	// defaultWidth and defaultHeight size the model before the program
	// reports the real window size.
	defaultWidth  = 80
	defaultHeight = 24
)

// ClipboardWriter is the slice of clipboard behaviour the TUI needs; Task 15
// supplies the real implementation.
type ClipboardWriter interface {
	// Write places the bytes on the clipboard.
	Write([]byte) error
}

// historyLoadedMsg carries the result of the history load Init kicks off.
type historyLoadedMsg struct {
	// Translations are the cached translations, newest first.
	Translations []store.Translation
	// Err is the load error, if any.
	Err error
}

// translationResultMsg carries the result of one translation request, tagged
// with the request id it answered so stale results can be dropped.
type translationResultMsg struct {
	// Result is the translation outcome, nil when Err is set.
	Result *translate.Result
	// Err is the translation error, if any.
	Err error
	// RequestID is the id of the request this message answers.
	RequestID int
}

// clipboardDoneMsg carries the result of an asynchronous clipboard write.
type clipboardDoneMsg struct {
	// Err is the write error, if any.
	Err error
}

// Model is the TranslaTTY TUI state, the Go port of FluenTUI's %Model{}.
type Model struct {
	// Config is the loaded TranslaTTY configuration.
	Config *config.Config
	// Service performs cache-first translations.
	Service *translate.Service
	// Clipboard receives copied translations.
	Clipboard ClipboardWriter

	// Source is the source-text editor.
	Source textarea.Model
	// TranslationView displays the translation.
	TranslationView viewport.Model

	// Focus is the pane that currently owns the keyboard.
	Focus Focus
	// PaneRegions holds the hit-test rectangle of each pane, recomputed on
	// every resize.
	PaneRegions map[Focus]uv.Rectangle

	// SourceLang and TargetLang are the language codes for the next
	// translation.
	SourceLang string
	// TargetLang is the target language code.
	TargetLang string
	// Formality is the formality requested for the next translation.
	Formality string

	// LanguagePickerOpen reports whether the language picker overlay is
	// showing. The picker itself lands in a later task; for now the Ctrl+L
	// shortcut only toggles this flag.
	LanguagePickerOpen bool

	// History holds recent translations, newest first.
	History []store.Translation
	// HistoryIndex is the selected row of the history pane.
	HistoryIndex int

	// TranslatedText is the translation currently shown.
	TranslatedText string
	// SourceScroll is the scroll offset of the source pane.
	SourceScroll int
	// TargetScroll is the scroll offset of the translation pane.
	TargetScroll int

	// Status is what the status line reports.
	Status StatusKind
	// Message is the status-line message, empty when there is none.
	Message string
	// MessageExpiresAt is when Message goes stale; the zero time means no
	// expiry.
	MessageExpiresAt time.Time

	// PendingRequestID is the id of the in-flight translation request, or 0
	// when none is.
	PendingRequestID int
	// DetectedSourceLang is the language DeepL detected for the last
	// translation, empty when the source language was explicit.
	DetectedSourceLang string

	// width and height are the last known window size.
	width, height int
}

// New builds the TUI model from the configuration, translation service, and
// clipboard writer. The window size defaults until the program reports the
// real one.
func New(cfg *config.Config, svc *translate.Service, clip ClipboardWriter) *Model {
	m := &Model{
		Config:     cfg,
		Service:    svc,
		Clipboard:  clip,
		Focus:      FocusSource,
		SourceLang: cfg.DefaultSource,
		TargetLang: cfg.DefaultTarget,
		Formality:  cfg.Formality,
		Status:     StatusIdle,
		width:      defaultWidth,
		height:     defaultHeight,
	}

	m.Source = textarea.New()
	m.Source.SetValue("")
	// The source pane owns the keyboard at startup, so focus the editor
	// right away. The cursor-blink command Focus returns is cosmetic and is
	// left to the view pass.
	m.Source.Focus()

	m.TranslationView = viewport.New(
		viewport.WithWidth(defaultWidth),
		viewport.WithHeight(defaultHeight-statusBarHeight),
	)

	m.PaneRegions = computePaneRegions(m.width, m.height)
	m.resizePanes()
	return m
}

// Init returns the startup command batch, which loads the translation
// history from the cache.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadHistoryCmd())
}

// loadHistoryCmd fetches the recent translation history from the service.
func (m *Model) loadHistoryCmd() tea.Cmd {
	return func() tea.Msg {
		history, err := m.Service.History(historyLimit)
		return historyLoadedMsg{Translations: history, Err: err}
	}
}

// Update routes messages to the panes and model state. Keyboard handling
// lives in handleKey (keys.go); mouse hit-testing lands in a later task.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.PaneRegions = computePaneRegions(msg.Width, msg.Height)
		m.resizePanes()

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case historyLoadedMsg:
		if msg.Err != nil {
			m.flash(fmt.Sprintf("History error: %v", msg.Err), StatusError)
			break
		}
		m.History = mergeHistory(m.History, msg.Translations)
		m.HistoryIndex = clampHistoryIndex(m.HistoryIndex, m.History)

	case translationResultMsg:
		if msg.RequestID != m.PendingRequestID {
			// Stale result from an older request; ignore it.
			break
		}
		m.PendingRequestID = 0
		if msg.Err != nil {
			m.flash(msg.Err.Error(), StatusError)
			break
		}
		if msg.Result != nil {
			m.DetectedSourceLang = msg.Result.DetectedSourceLang
			if msg.Result.Translation != nil {
				m.TranslatedText = msg.Result.Translation.TranslatedText
				m.TranslationView.SetContent(m.TranslatedText)
				m.History = mergeHistory(
					[]store.Translation{*msg.Result.Translation}, m.History)
				m.HistoryIndex = 0
			}
			if msg.Result.Warning != nil {
				m.flash(msg.Result.Warning.Error(), StatusError)
			} else {
				m.Status = StatusIdle
				m.Message = ""
				m.MessageExpiresAt = time.Time{}
			}
		}

	case clipboardDoneMsg:
		if msg.Err != nil {
			m.flash(fmt.Sprintf("Clipboard error: %v", msg.Err), StatusError)
		} else {
			m.flash("Copied to clipboard", StatusIdle)
		}
	}

	return m, cmd
}

// View renders the panes and the status line. The styled, border-drawn view
// lands in a later task; this pass keeps the structure the hit-tested layout
// describes.
func (m *Model) View() tea.View {
	var b strings.Builder

	fmt.Fprintf(&b, "Source (%s)\n", m.SourceLang)
	b.WriteString(m.Source.View())
	b.WriteString("\n")

	fmt.Fprintf(&b, "Translation (%s)\n", m.TargetLang)
	content := m.TranslatedText
	if content == "" && m.Status == StatusTranslating {
		content = "Translating..."
	}
	b.WriteString(content)
	b.WriteString("\n")

	fmt.Fprintf(&b, "History (%d)\n", len(m.History))
	for _, t := range m.History {
		fmt.Fprintf(&b, "  %s -> %s\n", t.SourceText, t.TranslatedText)
	}

	b.WriteString(m.statusLine())

	return tea.NewView(b.String())
}

// statusLine renders the one-row status line: the current message when set,
// otherwise the bare status.
func (m *Model) statusLine() string {
	if m.Message != "" {
		return m.Message + "\n"
	}
	status := "idle"
	switch m.Status {
	case StatusTranslating:
		status = "translating"
	case StatusError:
		status = "error"
	}
	return status + "\n"
}

// resizePanes sizes the source editor and translation viewport to their pane
// regions.
func (m *Model) resizePanes() {
	if r, ok := m.PaneRegions[FocusSource]; ok {
		m.Source.SetWidth(r.Dx())
		m.Source.SetHeight(r.Dy())
	}
	if r, ok := m.PaneRegions[FocusTarget]; ok {
		m.TranslationView.SetWidth(r.Dx())
		m.TranslationView.SetHeight(r.Dy())
	}
}

// flash sets a status-line message that expires after messageTTL, mirroring
// FluenTUI's flash/3.
func (m *Model) flash(message string, status StatusKind) {
	m.Message = message
	m.Status = status
	m.MessageExpiresAt = time.Now().Add(messageTTL)
}

// mergeHistory concatenates the existing and loaded history, dropping
// duplicates by cache key and capping at historyLimit, mirroring FluenTUI's
// merge_history/2.
func mergeHistory(current, loaded []store.Translation) []store.Translation {
	merged := make([]store.Translation, 0, len(current)+len(loaded))
	seen := make(map[string]bool, len(current)+len(loaded))
	for _, list := range [][]store.Translation{current, loaded} {
		for _, t := range list {
			key := translationKey(t)
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, t)
		}
	}
	if len(merged) > historyLimit {
		merged = merged[:historyLimit]
	}
	return merged
}

// translationKey is the dedup identity of a cached translation, matching the
// store's unique cache index.
func translationKey(t store.Translation) string {
	return strings.Join([]string{
		t.SourceLang, t.TargetLang, t.SourceText, t.Formality,
	}, "\x00")
}

// clampHistoryIndex keeps the history selection inside the loaded list, the
// way FluenTUI clamps with max(length - 1, 0).
func clampHistoryIndex(index int, history []store.Translation) int {
	maxIndex := max(len(history)-1, 0)
	return min(max(index, 0), maxIndex)
}
