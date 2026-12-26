package tui

// Async commands for the TUI model. Each command performs its blocking work
// off the update loop and reports back through one of the custom messages
// Update already handles, mirroring FluenTUI's Command.async/2 calls in
// lib/fluentui/tui.ex.

import (
	"context"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/deepl"
	"github.com/fazaimron27/TranslaTTY/internal/translate"
)

// messageExpiredMsg reports that a status-line message reached its expiry.
// Message is the text the expiry was scheduled for, so Update clears only the
// message that has not since been replaced, mirroring FluenTUI's
// {:clear_expired_message} info message guarded by message_expired?/1.
type messageExpiredMsg struct {
	// Message is the status-line message the expiry was scheduled for.
	Message string
}

// loadHistoryCmd fetches up to historyLimit recent translations from the
// service and reports them back through historyLoadedMsg, mirroring
// FluenTUI's Command.async(fn -> Translator.history(100) end, &{:history_loaded, &1}).
func loadHistoryCmd(svc *translate.Service) tea.Cmd {
	return func() tea.Msg {
		history, err := svc.History(historyLimit)
		return historyLoadedMsg{Translations: history, Err: err}
	}
}

// translateCmd performs one cache-first translation for req and reports the
// outcome back through translationResultMsg, stamped with requestID so Update
// can drop results whose request has been superseded. The request id mirrors
// FluenTUI's System.unique_integer([:positive, :monotonic]) token carried on
// {:translation_result, id, result}.
func translateCmd(svc *translate.Service, req deepl.TranslateRequest, requestID int) tea.Cmd {
	return func() tea.Msg {
		result, err := svc.Translate(context.Background(),
			req.SourceText, req.SourceLang, req.TargetLang, req.Formality)
		return translationResultMsg{Result: result, Err: err, RequestID: requestID}
	}
}

// copyCmd writes text to the clipboard and reports the outcome back through
// clipboardDoneMsg; Err is nil on success. It mirrors FluenTUI's
// Command.async(fn -> Clipboard.write(text) end, &{:clipboard_finished, ...}).
func copyCmd(clip ClipboardWriter, text string) tea.Cmd {
	return func() tea.Msg {
		return clipboardDoneMsg{Err: clip.Write([]byte(text))}
	}
}

// expireMessageCmd schedules a tea.Tick that delivers messageExpiredMsg when
// a message set by flash goes stale at expiresAt, mirroring FluenTUI's
// message_expires_at deadline (flash/3 schedules :clear_expired_message 3_000
// ms out). The message text rides on the tick so Update can clear only a
// message that has not been replaced.
func expireMessageCmd(message string, expiresAt time.Time) tea.Cmd {
	delay := time.Until(expiresAt)
	if delay < 0 {
		delay = 0
	}
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return messageExpiredMsg{Message: message}
	})
}
