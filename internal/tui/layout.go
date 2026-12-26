package tui

import (
	"image"

	uv "github.com/charmbracelet/ultraviolet"
)

const (
	// statusBarHeight is the number of rows the status line owns along the
	// bottom edge of the window. The three panes tile everything above it.
	statusBarHeight = 1

	// defaultEditorPercent is the share of the pane area the source and
	// translation panes split between themselves on a terminal of at least
	// defaultHeight rows.
	defaultEditorPercent = 58

	// smallEditorPercent is the same share on a shorter terminal, where the
	// translation panes need proportionally more room. Mirrors FluenTUI's
	// editor_height/1.
	smallEditorPercent = 68

	// smallTerminalHeight is the row count below which the small share
	// applies, matching FluenTUI's editor_height/1 guard.
	smallTerminalHeight = 24
)

// computePaneRegions lays the window out as a source pane on top, a
// translation pane in the middle, and a history pane at the bottom, tiling
// every row above the status line. It is the Go port of FluenTUI's
// pane_regions/2, with the header and footer blocks of the Elixir layout
// folded into the panes and status line themselves.
//
// The source and translation panes together take editorPercent of the pane
// area, split evenly between them; the history pane takes the remainder.
func computePaneRegions(width, height int) map[Focus]uv.Rectangle {
	if width < 1 {
		width = 1
	}
	contentHeight := height - statusBarHeight
	if contentHeight < 1 {
		contentHeight = 1
	}

	editorPercent := defaultEditorPercent
	if height < smallTerminalHeight {
		editorPercent = smallEditorPercent
	}

	editorHeight := contentHeight * editorPercent / 100
	if editorHeight < 1 {
		editorHeight = 1
	}
	historyHeight := contentHeight - editorHeight

	// Source and target split the editor band; an odd row goes to the target.
	sourceHeight := editorHeight / 2
	targetHeight := editorHeight - sourceHeight

	rect := func(y, h int) uv.Rectangle {
		return uv.Rectangle{
			Min: image.Point{X: 0, Y: y},
			Max: image.Point{X: width, Y: y + h},
		}
	}

	return map[Focus]uv.Rectangle{
		FocusSource:  rect(0, sourceHeight),
		FocusTarget:  rect(sourceHeight, targetHeight),
		FocusHistory: rect(sourceHeight+targetHeight, historyHeight),
	}
}
