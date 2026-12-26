package tui

// Keyboard handling for the TUI model: quit, focus cycling, translation
// triggers, the language-picker flag, language swap, formality cycling,
// history navigation, and copy. The shortcuts mirror the key clauses of
// FluenTUI.TUI in lib/fluentui/tui.ex.

import (
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/deepl"
)

// requestIDSeq issues the ids stamped on translation requests so results can
// be matched to the request that started them, mirroring FluenTUI's
// System.unique_integer([:positive, :monotonic]).
var requestIDSeq atomic.Int64

// handleKey routes one key press through the model's shortcuts. While the
// language picker is open every key routes to it; otherwise the global keys
// — quit, focus cycling, translate, and the picker toggle — are handled
// first, and when the source pane owns the keyboard every other key goes to
// the textarea so letters type into the editor. The remaining shortcuts
// (swap, formality, history navigation, copy) act on the target and history
// panes, the way FluenTUI's handle_focused_key/3 does.
func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// While the picker is open it owns the keyboard: typing filters the
	// list, the arrows move the selection, Enter selects, and Esc closes
	// without changing anything, mirroring the language_picker clauses of
	// FluenTUI.TUI.
	if m.Picker != nil {
		return m.handlePickerKey(msg)
	}

	switch msg.String() {
	case "esc":
		// Esc closes the picker when it is open and quits otherwise,
		// mirroring FluenTUI's two esc clauses.
		if m.LanguagePickerOpen {
			m.closePicker()
			return m, nil
		}
		return m, tea.Quit

	case "ctrl+c":
		return m, tea.Quit

	case "tab":
		return m, m.cycleFocus()

	case "ctrl+t":
		return m, m.requestTranslation()

	case "enter":
		if m.Focus == FocusSource {
			return m, m.requestTranslation()
		}

	case "ctrl+l":
		// Open the filterable language picker for the focused pane.
		m.openPicker()
		return m, nil
	}

	// With the source pane focused the textarea owns every remaining key,
	// so letters like 's' and 'f' type into the editor instead of triggering
	// the shortcuts below. The scroll resets and the completed translation
	// invalidates the way FluenTUI's handle_focused_key(:source) does.
	if m.Focus == FocusSource {
		var cmd tea.Cmd
		m.Source, cmd = m.Source.Update(msg)
		m.SourceScroll = 0
		m.invalidateCompletedTranslation()
		return m, cmd
	}

	var cmd tea.Cmd
	switch msg.String() {
	case "s", "S":
		cmd = m.swapLanguages()

	case "f", "F":
		cmd = m.cycleFormality()

	case "j", "down":
		m.moveHistory(1)
		if m.Focus == FocusTarget {
			m.scrollTarget(1)
		}

	case "k", "up":
		m.moveHistory(-1)
		if m.Focus == FocusTarget {
			m.scrollTarget(-1)
		}

	case "c", "C":
		return m, m.copyFocused()
	}

	// Anything else goes to the focused pane.
	if m.Focus == FocusTarget {
		var paneCmd tea.Cmd
		m.TranslationView, paneCmd = m.TranslationView.Update(msg)
		return m, tea.Batch(cmd, paneCmd)
	}
	return m, cmd
}

// cycleFocus advances focus source -> target -> history -> source, mirroring
// FluenTUI's next_focus/1, and keeps the source editor's focus state in step
// with the pane focus. It returns the focus command for the newly focused
// pane, if any.
func (m *Model) cycleFocus() tea.Cmd {
	switch m.Focus {
	case FocusSource:
		m.Focus = FocusTarget
	case FocusTarget:
		m.Focus = FocusHistory
	default:
		m.Focus = FocusSource
	}

	if m.Focus == FocusSource {
		return m.Source.Focus()
	}
	m.Source.Blur()
	return nil
}

// requestTranslation starts a translation request when none is in flight and
// the source editor holds text, mirroring FluenTUI's request_translation/1
// and start_translation/1. The returned command carries the request id on
// its result message so Update can drop stale replies.
func (m *Model) requestTranslation() tea.Cmd {
	if m.PendingRequestID != 0 {
		// A request is already in flight; ignore the trigger.
		return nil
	}
	sourceText := strings.TrimSpace(m.Source.Value())
	if sourceText == "" {
		return m.flash("Source text is empty", StatusError)
	}

	requestID := int(requestIDSeq.Add(1))
	m.PendingRequestID = requestID
	m.PendingRequest = &requestContext{
		SourceText: sourceText,
		SourceLang: m.SourceLang,
		TargetLang: m.TargetLang,
		Formality:  m.Formality,
	}
	m.Status = StatusTranslating
	m.Message = "Translating..."
	m.MessageExpiresAt = time.Time{}

	return translateCmd(m.Service, deepl.TranslateRequest{
		SourceText: sourceText,
		SourceLang: m.SourceLang,
		TargetLang: m.TargetLang,
		Formality:  m.Formality,
	}, requestID)
}

// swapLanguages exchanges the source and target language codes, mirroring
// FluenTUI's swap_languages/1. It returns the message-expiry command for the
// flash it sets.
func (m *Model) swapLanguages() tea.Cmd {
	m.SourceLang, m.TargetLang = m.TargetLang, m.SourceLang
	// The swap leaves the completed translation behind a context change,
	// mirroring the completed_request: nil of FluenTUI's do_swap_languages/2.
	m.CompletedRequest = nil
	return m.flash("Languages swapped", StatusIdle)
}

// cycleFormality advances the requested formality default -> formal ->
// informal -> default, mirroring FluenTUI's next_formality/1. It returns the
// message-expiry command for the flash it sets.
func (m *Model) cycleFormality() tea.Cmd {
	// The formality change invalidates the completed translation, the way
	// FluenTUI's handle_focused_key F clause does.
	m.invalidateCompletedTranslation()
	switch m.Formality {
	case config.FormalityDefault:
		m.Formality = config.FormalityFormal
	case config.FormalityFormal:
		m.Formality = config.FormalityInformal
	default:
		m.Formality = config.FormalityDefault
	}
	return m.flash("Formality changed", StatusIdle)
}

// moveHistory shifts the history selection by delta, clamped to the loaded
// list the way FluenTUI clamps with max/min.
func (m *Model) moveHistory(delta int) {
	m.HistoryIndex = clampHistoryIndex(m.HistoryIndex+delta, m.History)
}

// scrollTarget scrolls the translation viewport by delta rows and keeps the
// tracked scroll offset in step, mirroring FluenTUI's scroll_pane/3.
func (m *Model) scrollTarget(delta int) {
	if delta >= 0 {
		m.TranslationView.ScrollDown(delta)
	} else {
		m.TranslationView.ScrollUp(-delta)
	}
	m.TargetScroll = max(m.TargetScroll+delta, 0)
}

// copyFocused fires the clipboard write for the focused pane's text,
// mirroring the copy branch of FluenTUI's handle_focused_key/3. The command
// reports back through clipboardDoneMsg, which Update flashes on the status
// line.
func (m *Model) copyFocused() tea.Cmd {
	text := m.focusedText()
	if text == "" {
		return m.flash("Nothing to copy", StatusError)
	}
	if m.Clipboard == nil {
		// No clipboard wired yet; report success so the status line still
		// moves.
		return func() tea.Msg { return clipboardDoneMsg{} }
	}
	return copyCmd(m.Clipboard, text)
}

// focusedText returns the text the copy shortcut acts on: the editor content
// when the source pane is focused, the current translation when the
// translation pane is, and the selected history row otherwise.
func (m *Model) focusedText() string {
	switch m.Focus {
	case FocusSource:
		return m.Source.Value()
	case FocusTarget:
		return m.TranslatedText
	default:
		if m.HistoryIndex >= 0 && m.HistoryIndex < len(m.History) {
			return m.History[m.HistoryIndex].TranslatedText
		}
		return ""
	}
}
