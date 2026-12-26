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
	"charm.land/lipgloss/v2"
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

// requestContext is the snapshot of the state a translation request was
// started with, mirroring FluenTUI's pending_request and completed_request
// maps. A completed translation is only current while the context it was
// produced for still matches the model, the way
// FluenTUI's completed_request_current?/1 does.
type requestContext struct {
	// SourceText is the trimmed source text the request translated.
	SourceText string
	// SourceLang is the source language the request used.
	SourceLang string
	// TargetLang is the target language the request used.
	TargetLang string
	// Formality is the formality the request used.
	Formality string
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
	// showing; Picker holds the picker itself while it is open.
	LanguagePickerOpen bool
	// Picker is the open language picker, nil when the picker is closed.
	Picker *PickerModel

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
	// PendingRequest is the context snapshot of the in-flight request, nil
	// when none is.
	PendingRequest *requestContext
	// CompletedRequest is the context snapshot of the request the current
	// translation was produced for, nil when there is no current
	// translation.
	CompletedRequest *requestContext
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
	m.Source.ShowLineNumbers = false
	m.Source.SetValue("")
	// The source pane owns the keyboard at startup, so focus the editor
	// right away. The cursor-blink command Focus returns is cosmetic and is
	// left to the view pass.
	m.Source.Focus()

	m.TranslationView = viewport.New(
		viewport.WithWidth(defaultWidth),
		viewport.WithHeight(defaultHeight-footerHeight),
	)

	m.PaneRegions = computePaneRegions(m.width, m.height)
	m.resizePanes()
	return m
}

// Init returns the startup command batch, which loads the translation
// history from the cache.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(loadHistoryCmd(m.Service))
}

// Update routes messages to the panes and model state. Keyboard handling
// lives in handleKey (keys.go) and mouse hit-testing in handleMouse
// (mouse.go).
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.PaneRegions = computePaneRegions(msg.Width, msg.Height)
		m.resizePanes()

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case tea.PasteMsg:
		// Terminal paste goes to the source editor, the way FluenTUI's
		// %Event.Paste{} clause inserts it with textarea_insert_str/2; the
		// scroll resets and the completed translation invalidates the way
		// that clause does.
		m.Source, cmd = m.Source.Update(msg)
		m.SourceScroll = 0
		m.invalidateCompletedTranslation()
		return m, cmd

	case tea.MouseClickMsg, tea.MouseWheelMsg:
		updated, cmd := handleMouse(msg, *m)
		return &updated, cmd

	case historyLoadedMsg:
		if msg.Err != nil {
			return m, m.flash(fmt.Sprintf("History error: %v", msg.Err), StatusError)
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
			m.PendingRequest = nil
			return m, m.flash(msg.Err.Error(), StatusError)
		}
		if msg.Result != nil {
			m.DetectedSourceLang = msg.Result.DetectedSourceLang
			if msg.Result.Translation != nil {
				m.TranslatedText = msg.Result.Translation.TranslatedText
				m.refreshTranslationContent()
				m.History = mergeHistory(
					[]store.Translation{*msg.Result.Translation}, m.History)
				m.HistoryIndex = 0
			}
			// The completed request is the context the result was produced
			// for, mirroring FluenTUI's finish_translation/4.
			m.CompletedRequest = m.PendingRequest
			m.PendingRequest = nil
			if msg.Result.Warning != nil {
				return m, m.flash(msg.Result.Warning.Error(), StatusError)
			}
			m.Status = StatusIdle
			m.Message = ""
			m.MessageExpiresAt = time.Time{}
		}

	case clipboardDoneMsg:
		if msg.Err != nil {
			return m, m.flash(fmt.Sprintf("Clipboard error: %v", msg.Err), StatusError)
		}
		return m, m.flash("Copied to clipboard", StatusIdle)

	case messageExpiredMsg:
		// Clear the message only if it has not been replaced since the
		// expiry was scheduled, mirroring FluenTUI's guarded
		// :clear_expired_message clause.
		if msg.Message == m.Message {
			m.Message = ""
			m.MessageExpiresAt = time.Time{}
			m.Status = StatusIdle
		}
	}

	return m, cmd
}

// resizePanes sizes the source editor and translation viewport to the room
// their pane region leaves once the view's border and padding are taken out.
func (m *Model) resizePanes() {
	if r, ok := m.PaneRegions[FocusSource]; ok {
		w, h := paneInnerSize(r)
		m.Source.SetWidth(w)
		m.Source.SetHeight(h)
	}
	if r, ok := m.PaneRegions[FocusTarget]; ok {
		w, h := paneInnerSize(r)
		m.TranslationView.SetWidth(w)
		m.TranslationView.SetHeight(h)
	}
	// The viewport renders content lines as-is, so the translation is
	// re-wrapped at the new pane width on every resize.
	m.refreshTranslationContent()
}

// wrapTranslation word-wraps translation text to width display cells, the way
// FluenTUI's Paragraph widget wraps (wrap: true): the bubbles v2 viewport
// renders lines as-is, so long lines would otherwise clip at the pane edge
// while the source editor wraps.
func wrapTranslation(text string, width int) string {
	if text == "" || width <= 0 {
		return text
	}
	return lipgloss.NewStyle().Width(width).Render(text)
}

// refreshTranslationContent re-wraps the current translation at the pane's
// inner width and pushes it into the viewport. Called when a translation
// result arrives and on every resize.
func (m *Model) refreshTranslationContent() {
	w, _ := paneInnerSize(m.PaneRegions[FocusTarget])
	m.TranslationView.SetContent(wrapTranslation(m.TranslatedText, w))
}

// currentRequestContext snapshots the state a new translation request would
// be started with, mirroring FluenTUI's request_context/1.
func (m *Model) currentRequestContext() requestContext {
	return requestContext{
		SourceText: strings.TrimSpace(m.Source.Value()),
		SourceLang: m.SourceLang,
		TargetLang: m.TargetLang,
		Formality:  m.Formality,
	}
}

// invalidateCompletedTranslation clears the shown translation when the
// request context it was produced for no longer matches the model, the way
// FluenTUI's invalidate_completed_translation/1 does: editing the source,
// changing the formality, or pasting text all call it.
func (m *Model) invalidateCompletedTranslation() {
	if m.CompletedRequest != nil && *m.CompletedRequest == m.currentRequestContext() {
		return
	}
	m.TranslatedText = ""
	m.TargetScroll = 0
	m.DetectedSourceLang = ""
	m.CompletedRequest = nil
	m.TranslationView.SetContent("")
}

// flash sets a status-line message that expires after messageTTL, mirroring
// FluenTUI's flash/3. It returns the expiry command scheduling
// messageExpiredMsg so the caller can hand it back to the runtime; Update
// clears the message only if it has not been replaced by then.
func (m *Model) flash(message string, status StatusKind) tea.Cmd {
	m.Message = message
	m.Status = status
	m.MessageExpiresAt = time.Now().Add(messageTTL)
	return expireMessageCmd(message, m.MessageExpiresAt)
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
