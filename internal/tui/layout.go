package tui

import (
	"image"

	uv "github.com/charmbracelet/ultraviolet"
)

const (
	// canvasMargin is the margin the canvas block keeps around its content,
	// mirroring the margin: 2 of FluenTUI's render/1 canvas split.
	canvasMargin = 2

	// headerHeight is the number of rows the header block owns including its
	// borders, matching the {:length, 4} of FluenTUI's render/1.
	headerHeight = 4

	// footerHeight is the number of rows the footer block owns including its
	// borders, matching the {:length, 3} of FluenTUI's render/1.
	footerHeight = 3

	// historyMinHeight is the minimum rows the history pane keeps, matching
	// the {:min, 5} constraint of FluenTUI's body split.
	historyMinHeight = 5

	// layoutSpacing is the blank row the body and editor splits leave between
	// their blocks, matching the spacing: 1 of FluenTUI's Layout.split calls.
	layoutSpacing = 1

	// wideEditorWidth is the window width at which the source and translation
	// panes split horizontally instead of vertically, mirroring the width
	// guard of FluenTUI's editor_areas/2.
	wideEditorWidth = 88

	// wideHistoryWidth is the window width at which the history table grows
	// its fourth TONE column, mirroring the width guard of
	// FluenTUI's history_table_data/2.
	wideHistoryWidth = 82

	// wideHelpWidth is the window width at which the footer help bar shows
	// the full hint list, mirroring the width guard of
	// FluenTUI's help_content/1.
	wideHelpWidth = 74

	// defaultEditorPercent is the share of the body the editor band takes on
	// a terminal of at least smallTerminalHeight rows.
	defaultEditorPercent = 58

	// smallEditorPercent is the same share on a shorter terminal, where the
	// editor band needs proportionally more room. Mirrors FluenTUI's
	// editor_height/1.
	smallEditorPercent = 68

	// smallTerminalHeight is the row count below which the small share
	// applies, matching FluenTUI's editor_height/1 guard.
	smallTerminalHeight = 24
)

// frameLayout holds every rectangle of the rendered frame: the window, the
// canvas content inset by the canvas margin, the header/body/footer bands,
// and the three panes inside the body. It is the Go counterpart of the
// rectangles FluenTUI's render/1 and pane_regions/2 compute.
type frameLayout struct {
	Window  uv.Rectangle
	Content uv.Rectangle
	Header  uv.Rectangle
	Body    uv.Rectangle
	Footer  uv.Rectangle
	Source  uv.Rectangle
	Target  uv.Rectangle
	History uv.Rectangle
}

// layoutRects computes the frame rectangles for the given window size,
// mirroring FluenTUI's pane_regions/2: a canvas with margin 2, a header of
// headerHeight rows, a body holding the editor band on top and the history
// pane below with layoutSpacing between them, and a footer of footerHeight
// rows. The editor band takes defaultEditorPercent of the body (or
// smallEditorPercent on a terminal shorter than smallTerminalHeight rows),
// and splits the source and translation panes horizontally when the window
// is at least wideEditorWidth columns wide and vertically otherwise.
func layoutRects(width, height int) frameLayout {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}

	content := uv.Rectangle{
		Min: image.Point{X: canvasMargin, Y: canvasMargin},
		Max: image.Point{X: width - canvasMargin, Y: height - canvasMargin},
	}
	contentW := max(content.Dx(), 1)
	bodyH := max(content.Dy()-headerHeight-footerHeight, 0)

	editorPercent := defaultEditorPercent
	if height < smallTerminalHeight {
		editorPercent = smallEditorPercent
	}
	editorH := bodyH * editorPercent / 100
	historyH := bodyH - editorH - layoutSpacing
	if historyH < historyMinHeight {
		// The history pane's minimum wins: shrink the editor band instead.
		editorH = max(bodyH-historyMinHeight-layoutSpacing, 0)
		historyH = bodyH - editorH - layoutSpacing
	}

	headerY := content.Min.Y
	bodyY := headerY + headerHeight
	footerY := bodyY + bodyH

	rect := func(x, y, w, h int) uv.Rectangle {
		return uv.Rectangle{
			Min: image.Point{X: x, Y: y},
			Max: image.Point{X: x + w, Y: y + h},
		}
	}

	var source, target uv.Rectangle
	if width >= wideEditorWidth {
		// Side-by-side editors, the horizontal branch of editor_areas/2.
		sourceW := (contentW - layoutSpacing) / 2
		targetW := contentW - layoutSpacing - sourceW
		source = rect(content.Min.X, bodyY, sourceW, editorH)
		target = rect(content.Min.X+sourceW+layoutSpacing, bodyY, targetW, editorH)
	} else {
		// Stacked editors, the vertical branch of editor_areas/2.
		sourceH := (editorH - layoutSpacing) / 2
		targetH := editorH - layoutSpacing - sourceH
		source = rect(content.Min.X, bodyY, contentW, sourceH)
		target = rect(content.Min.X, bodyY+sourceH+layoutSpacing, contentW, targetH)
	}

	return frameLayout{
		Window:  rect(0, 0, width, height),
		Content: content,
		Header:  rect(content.Min.X, headerY, contentW, headerHeight),
		Body:    rect(content.Min.X, bodyY, contentW, bodyH),
		Footer:  rect(content.Min.X, footerY, contentW, footerHeight),
		Source:  source,
		Target:  target,
		History: rect(content.Min.X, bodyY+editorH+layoutSpacing, contentW, historyH),
	}
}

// computePaneRegions returns the hit-test rectangle of each pane for mouse
// events, the slice of layoutRects FluenTUI stores in pane_regions.
func computePaneRegions(width, height int) map[Focus]uv.Rectangle {
	l := layoutRects(width, height)
	return map[Focus]uv.Rectangle{
		FocusSource:  l.Source,
		FocusTarget:  l.Target,
		FocusHistory: l.History,
	}
}
