package tui

// Mouse-handling tests for the TUI model: clicks focus panes by hit-testing
// PaneRegions, and wheel events scroll the panes, mirroring the mouse
// clauses of FluenTUI.TUI in lib/fluentui/tui.ex.

import (
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// newMouseModel builds a model with a couple of history rows so the wheel
// tests have something to select.
func newMouseModel(t *testing.T) *Model {
	t.Helper()
	m := newKeyModel(t)
	m.History = []store.Translation{
		{ID: 1, SourceLang: "auto", TargetLang: "FR", SourceText: "Hello", TranslatedText: "Bonjour", Formality: ""},
		{ID: 2, SourceLang: "auto", TargetLang: "DE", SourceText: "World", TranslatedText: "Welt", Formality: ""},
	}
	m.HistoryIndex = 0
	return m
}

// sendMouse dispatches a mouse message through Update, mirroring how the
// runtime delivers it, and returns the updated model.
func sendMouse(t *testing.T, m *Model, msg tea.Msg) *Model {
	t.Helper()
	updated, _ := m.Update(msg)
	got, ok := updated.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", updated)
	}
	return got
}

func TestClickSourcePaneFocusesSource(t *testing.T) {
	m := newMouseModel(t)
	m.Focus = FocusHistory

	// With the 80x24 default window the canvas margin and 4-row header put
	// the source pane at rows 6-8.
	m = sendMouse(t, m, tea.MouseClickMsg{X: 5, Y: 7, Button: tea.MouseLeft})

	if m.Focus != FocusSource {
		t.Errorf("Focus = %v after clicking source pane, want FocusSource", m.Focus)
	}
}

func TestClickTargetPaneFocusesTarget(t *testing.T) {
	m := newMouseModel(t)
	m.Focus = FocusHistory

	// The target pane occupies rows 10-12, below the source pane and the
	// spacing row between the stacked editors.
	m = sendMouse(t, m, tea.MouseClickMsg{X: 5, Y: 11, Button: tea.MouseLeft})

	if m.Focus != FocusTarget {
		t.Errorf("Focus = %v after clicking target pane, want FocusTarget", m.Focus)
	}
}

func TestClickOutsidePanesKeepsFocus(t *testing.T) {
	m := newMouseModel(t)
	m.Focus = FocusTarget

	// Row 22 is the canvas padding below the 3-row footer, outside every
	// pane rectangle.
	m = sendMouse(t, m, tea.MouseClickMsg{X: 5, Y: 22, Button: tea.MouseLeft})

	if m.Focus != FocusTarget {
		t.Errorf("Focus = %v after clicking outside panes, want FocusTarget unchanged", m.Focus)
	}
}

func TestWheelOverHistoryMovesSelection(t *testing.T) {
	m := newMouseModel(t)
	m.HistoryIndex = 0

	// The history pane occupies rows 14-18.
	m = sendMouse(t, m, tea.MouseWheelMsg{X: 5, Y: 15, Button: tea.MouseWheelDown})

	if m.HistoryIndex != 1 {
		t.Errorf("HistoryIndex = %d after wheel down over history, want 1", m.HistoryIndex)
	}
	if m.Focus != FocusHistory {
		t.Errorf("Focus = %v after wheel over history, want FocusHistory", m.Focus)
	}

	m = sendMouse(t, m, tea.MouseWheelMsg{X: 5, Y: 15, Button: tea.MouseWheelUp})
	if m.HistoryIndex != 0 {
		t.Errorf("HistoryIndex = %d after wheel up over history, want 0", m.HistoryIndex)
	}
}

func TestWheelOverTranslationScrollsPane(t *testing.T) {
	m := newMouseModel(t)
	m.TargetScroll = 0

	// The target pane occupies rows 10-12.
	m = sendMouse(t, m, tea.MouseWheelMsg{X: 5, Y: 11, Button: tea.MouseWheelDown})

	if m.TargetScroll != 1 {
		t.Errorf("TargetScroll = %d after wheel down over translation, want 1", m.TargetScroll)
	}

	m = sendMouse(t, m, tea.MouseWheelMsg{X: 5, Y: 11, Button: tea.MouseWheelUp})
	if m.TargetScroll != 0 {
		t.Errorf("TargetScroll = %d after wheel up over translation, want 0", m.TargetScroll)
	}
}

func TestWheelOverSourceScrollsPane(t *testing.T) {
	m := newMouseModel(t)
	m.SourceScroll = 0

	// The source pane occupies rows 6-8.
	m = sendMouse(t, m, tea.MouseWheelMsg{X: 5, Y: 7, Button: tea.MouseWheelDown})

	if m.SourceScroll != 1 {
		t.Errorf("SourceScroll = %d after wheel down over source, want 1", m.SourceScroll)
	}
}
