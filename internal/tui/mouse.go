package tui

// Mouse handling for the TUI model: clicks focus a pane by hit-testing the
// pane rectangles, and wheel events scroll the pane under the cursor. The
// behaviour mirrors the mouse clauses of FluenTUI.TUI in lib/fluentui/tui.ex.

import (
	"charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// mouseOrder is the hit-test order for panes, matching the order of the
// pane_at/2 lookup list in FluenTUI.TUI.
var mouseOrder = []Focus{FocusSource, FocusTarget, FocusHistory}

// handleMouse routes one mouse message through the model. Clicks set focus
// to the pane under the cursor (clicks outside every pane leave focus
// untouched), and wheel events move the history selection or scroll the
// pane under the cursor. Mouse events are ignored while the language
// picker is open, mirroring the %{language_picker: nil} guard on FluenTUI's
// mouse clauses.
func handleMouse(msg tea.Msg, m Model) (Model, tea.Cmd) {
	if m.Picker != nil {
		// The picker overlay owns the terminal; mouse events do not apply.
		return m, nil
	}

	mouse := mouseOf(msg)
	pane := paneAt(m.PaneRegions, mouse.X, mouse.Y)
	if pane == nil {
		// Clicks and wheel events outside every pane change nothing.
		return m, nil
	}

	switch msg.(type) {
	case tea.MouseClickMsg:
		return m.focusPane(*pane), nil

	case tea.MouseWheelMsg:
		direction := wheelDirection(mouse.Button)
		switch *pane {
		case FocusHistory:
			m.Focus = FocusHistory
			m.moveHistory(direction)
		case FocusSource:
			m.scrollSource(direction)
		case FocusTarget:
			m.scrollTarget(direction)
		}
		return m, nil
	}

	return m, nil
}

// mouseOf extracts the underlying mouse event from a mouse message.
func mouseOf(msg tea.Msg) tea.Mouse {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		return msg.Mouse()
	case tea.MouseWheelMsg:
		return msg.Mouse()
	case tea.MouseReleaseMsg:
		return msg.Mouse()
	case tea.MouseMotionMsg:
		return msg.Mouse()
	}
	return tea.Mouse{}
}

// paneAt returns the pane whose rectangle contains the point, or nil when
// the point falls outside every pane. The rectangles were computed by
// computePaneRegions on resize, the way FluenTUI hit-tests pane_regions/2.
func paneAt(regions map[Focus]uv.Rectangle, x, y int) *Focus {
	for _, pane := range mouseOrder {
		rect, ok := regions[pane]
		if !ok {
			continue
		}
		if rect.Min.X <= x && x < rect.Max.X && rect.Min.Y <= y && y < rect.Max.Y {
			found := pane
			return &found
		}
	}
	return nil
}

// focusPane moves focus to the given pane and keeps the source editor's
// focus state in step, the same way cycleFocus does for the Tab key.
func (m *Model) focusPane(pane Focus) Model {
	m.Focus = pane
	if pane == FocusSource {
		m.Source.Focus()
	} else {
		m.Source.Blur()
	}
	return *m
}

// wheelDirection maps a wheel button to a scroll delta: wheel up and left
// scroll back by one row, wheel down and right forward by one row.
func wheelDirection(button tea.MouseButton) int {
	switch button {
	case tea.MouseWheelUp, tea.MouseWheelLeft:
		return -1
	default:
		return 1
	}
}

// scrollSource scrolls the source editor by delta rows and keeps the tracked
// scroll offset in step, mirroring FluenTUI's scroll_pane/3 for :source.
// Bubbles v2's textarea scrolls by moving the cursor line, which repositions
// the view, so the delta is applied one line at a time.
func (m *Model) scrollSource(delta int) {
	for range delta {
		m.Source.CursorDown()
	}
	for range -delta {
		m.Source.CursorUp()
	}
	m.SourceScroll = max(m.SourceScroll+delta, 0)
}
