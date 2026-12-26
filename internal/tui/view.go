package tui

// View rendering for the TUI model. The layout mirrors FluenTUI's TUI module
// in lib/fluentui/tui.ex: a lime plain-bordered canvas with margin 2 holds a
// purple rounded header (render/1, header_widget/1), the source, translation,
// and history panes (panel_block/3, editor_areas/2, history_widget/2), and a
// blue rounded footer (footer_widget/2, help_content/1).

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// The FluenTUI palette, ported from the module attributes at the top of
// lib/fluentui/tui.ex.
const (
	canvasHex  = "#272c33" // pane backgrounds
	surfaceHex = "#2d323a" // the header background
	limeHex    = "#a6e22e" // the canvas border and success status
	purpleHex  = "#ae71c7" // the header, focused pane, and picker
	cyanHex    = "#53a1aa" // table headers and the selected history row
	blueHex    = "#528bd5" // the footer border
	textHex    = "#c4c9cf" // body text
	textDimHex = "#8f959d" // secondary text and unfocused chrome
	borderHex  = "#646a72" // separators and unfocused borders
	warningHex = "#e5c07b" // an in-flight translation
	dangerHex  = "#e06875" // an error
)

const (
	// paneBorderRows is the number of rows a lipgloss border adds above and
	// below the pane content.
	paneBorderRows = 2

	// The pane padding, matching the {1, 1, 0, 0} padding of FluenTUI's
	// panel_block/3 with left and right made symmetric.
	panePaddingTop    = 1
	panePaddingRight  = 1
	panePaddingBottom = 0
	panePaddingLeft   = 1

	// paneChromeHeight and paneChromeWidth are the rows and columns the
	// border and padding take away from a pane region, leaving the room the
	// pane widget itself gets. The block title rides on the border row, the
	// way a ratatui Block title does.
	paneChromeHeight = paneBorderRows + panePaddingTop + panePaddingBottom
	paneChromeWidth  = paneBorderRows + panePaddingLeft + panePaddingRight

	// The fixed history column widths of FluenTUI's history_table_data/2.
	historyLangColumnWidthWide   = 16
	historyLangColumnWidthNarrow = 14
	historyToneColumnWidth       = 10
)

// palette holds the FluenTUI colors resolved once per render pass, the Go
// counterpart of the module attributes in lib/fluentui/tui.ex.
type palette struct {
	canvas  color.Color
	surface color.Color
	lime    color.Color
	purple  color.Color
	cyan    color.Color
	blue    color.Color
	text    color.Color
	textDim color.Color
	border  color.Color
	warning color.Color
	danger  color.Color
}

// newPalette resolves the FluenTUI palette into lipgloss colors.
func newPalette() palette {
	return palette{
		canvas:  lipgloss.Color(canvasHex),
		surface: lipgloss.Color(surfaceHex),
		lime:    lipgloss.Color(limeHex),
		purple:  lipgloss.Color(purpleHex),
		cyan:    lipgloss.Color(cyanHex),
		blue:    lipgloss.Color(blueHex),
		text:    lipgloss.Color(textHex),
		textDim: lipgloss.Color(textDimHex),
		border:  lipgloss.Color(borderHex),
		warning: lipgloss.Color(warningHex),
		danger:  lipgloss.Color(dangerHex),
	}
}

// status picks the color the footer paints a message in, mirroring
// FluenTUI's status_color/1: success is lime, errors danger, an in-flight
// translation warning. TranslaTTY flashes successes as StatusIdle.
func (p palette) status(status StatusKind) color.Color {
	switch status {
	case StatusError:
		return p.danger
	case StatusTranslating:
		return p.warning
	default:
		return p.lime
	}
}

// paint returns a style that paints content in c over the canvas background,
// the style FluenTUI's widgets carry in their %Style{} structs.
func (p palette) paint(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).Background(p.canvas)
}

// paneInnerSize returns the columns and rows a pane region leaves for its
// widget once the border and padding are taken out.
func paneInnerSize(region uv.Rectangle) (width, height int) {
	width = region.Dx() - paneChromeWidth
	height = region.Dy() - paneChromeHeight
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	return width, height
}

// View renders the canvas with its header, panes, and footer, on the
// alternate screen with cell-motion mouse reporting so the panes can be
// clicked.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// boxSpec describes a bordered box: its border style and color, the
// pre-styled title that rides on the top border, its content padding, and
// the background of its content area. It is the Go stand-in for a ratatui
// Block plus the %Style{} of the widget inside it, which lipgloss v2 does
// not provide natively.
type boxSpec struct {
	border    lipgloss.Border
	borderFG  color.Color
	title     string
	bg        color.Color
	padTop    int
	padRight  int
	padBottom int
	padLeft   int
}

// renderBox draws content inside a titled border at the given width and
// height. The title is placed on the top border row between the corners,
// the way a ratatui Block title sits; content lines are truncated or padded
// to fit the padded content area, and short content is padded with blank
// rows so the box keeps the size its region describes.
func renderBox(spec boxSpec, content string, width, height int) string {
	innerW := max(width-2, 1)

	borderStyle := lipgloss.NewStyle().
		Foreground(spec.borderFG).
		Background(spec.bg)
	contentStyle := lipgloss.NewStyle().Background(spec.bg)

	// The top border with its title, truncated when it cannot fit.
	title := spec.title
	if lipgloss.Width(title) > innerW-2 {
		title = truncate(title, max(innerW-2, 1))
	}
	fill := max(innerW-2-lipgloss.Width(title), 0)
	top := borderStyle.Render(spec.border.TopLeft+spec.border.Top) +
		title +
		borderStyle.Render(spec.border.Top+strings.Repeat(spec.border.Top, fill)+spec.border.TopRight)

	if height < 2 {
		// A degenerate box collapses to its titled top border row, the way
		// a ratatui block squeezed to one row renders.
		return top
	}
	innerH := height - 2

	bottom := borderStyle.Render(
		spec.border.BottomLeft +
			strings.Repeat(spec.border.Bottom, innerW) +
			spec.border.BottomRight)

	contentW := max(innerW-spec.padLeft-spec.padRight, 1)
	contentH := max(innerH-spec.padTop-spec.padBottom, 0)

	lines := strings.Split(content, "\n")
	if len(lines) > contentH {
		lines = lines[:contentH]
	}
	for len(lines) < contentH {
		lines = append(lines, "")
	}

	blank := contentStyle.Render(strings.Repeat(" ", innerW))
	rows := make([]string, 0, innerH)
	for range spec.padTop {
		rows = append(rows, blank)
	}
	for _, line := range lines {
		row := strings.Repeat(" ", spec.padLeft) +
			ansi.Truncate(line, contentW, "") +
			strings.Repeat(" ", spec.padRight)
		if pad := innerW - lipgloss.Width(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		rows = append(rows, contentStyle.Render(row))
	}
	for range spec.padBottom {
		rows = append(rows, blank)
	}
	if len(rows) > innerH {
		rows = rows[:innerH]
	}
	for len(rows) < innerH {
		rows = append(rows, blank)
	}

	middle := make([]string, len(rows))
	side := borderStyle.Render(string(spec.border.Left))
	sideR := borderStyle.Render(string(spec.border.Right))
	for i, row := range rows {
		middle[i] = side + row + sideR
	}

	return strings.Join(append([]string{top}, append(middle, bottom)...), "\n")
}

// render draws the canvas, its header, the panes, and the footer, tiling the
// window the way computePaneRegions describes. While the language picker is
// open the picker replaces the panes, the way FluenTUI's render/1 keeps the
// header and footer around language_picker_widget/1.
func (m *Model) render() string {
	w, h := m.width, m.height
	if w < 1 {
		w = defaultWidth
	}
	if h < 1 {
		h = defaultHeight
	}
	l := layoutRects(w, h)
	p := newPalette()

	var body string
	if m.Picker != nil {
		body = m.renderPicker(p, l.Body)
	} else {
		body = m.renderBody(p, l)
	}

	inner := lipgloss.JoinVertical(lipgloss.Left,
		m.renderHeader(p, l.Header),
		body,
		m.renderFooter(p, l.Footer),
	)
	return m.renderCanvas(p, inner)
}

// renderCanvas draws the outer lime plain-bordered block titled
// " translattey ~ ", the canvas_widget/0 of FluenTUI, with its content
// inset by the canvas margin.
func (m *Model) renderCanvas(p palette, inner string) string {
	// The border row counts as one of the two inset rows of the canvas
	// margin, so the content padding is canvasMargin - 1: the content area
	// lands at the margin-2 rect layoutRects computes.
	pad := canvasMargin - 1
	spec := boxSpec{
		border:    lipgloss.NormalBorder(),
		borderFG:  p.lime,
		title:     p.paint(p.lime).Bold(true).Render(" translattey ~ "),
		bg:        p.canvas,
		padTop:    pad,
		padRight:  pad,
		padBottom: pad,
		padLeft:   pad,
	}
	return renderBox(spec, inner, m.width, m.height)
}

// renderHeader draws the 4-row purple rounded header: the app name and
// language route on the first content row, the formality and the focused
// pane on the second, both centered on the surface background, mirroring
// FluenTUI's header_widget/1.
func (m *Model) renderHeader(p palette, rect uv.Rectangle) string {
	route := p.paint(p.textDim).Render("  ·  " + m.languageRoute())
	line1 := p.paint(p.purple).Bold(true).Render("TranslaTTY") + route
	line2 := p.paint(p.textDim).Render(formalityLabel(m.Formality)+"  ·  ") +
		p.paint(p.purple).Bold(true).Render(m.focusLabel())

	innerW := max(rect.Dx()-2, 1)
	content := centerStyled(line1, innerW) + "\n" + centerStyled(line2, innerW)

	spec := boxSpec{
		border:   lipgloss.RoundedBorder(),
		borderFG: p.purple,
		title:    p.paint(p.purple).Bold(true).Render(" TranslaTTY · DeepL Translator "),
		bg:       p.surface,
	}
	return renderBox(spec, content, rect.Dx(), headerHeight)
}

// renderBody draws the editor band (source and translation, side by side
// when the window is wide and stacked when it is narrow) above the history
// pane, mirroring FluenTUI's render/1 body split.
func (m *Model) renderBody(p palette, l frameLayout) string {
	source := m.pane(p, FocusSource, l.Source, "SOURCE  "+m.sourceLabel(),
		m.sourceNote(), m.renderSourceContent(p, l.Source))
	target := m.pane(p, FocusTarget, l.Target, "TRANSLATION  "+m.TargetLang,
		m.translationNote(), m.renderTranslationContent(p, l.Target))
	history := m.pane(p, FocusHistory, l.History, fmt.Sprintf("HISTORY  %d", len(m.History)),
		m.historyNote(), m.renderHistoryContent(p, l.History))

	var editor string
	if l.Window.Dx() >= wideEditorWidth {
		// The horizontal split leaves a spacing column between the editors,
		// the spacing: 1 of FluenTUI's editor_areas/2.
		editor = lipgloss.JoinHorizontal(lipgloss.Left, source, " ", target)
	} else {
		// The vertical split leaves a spacing row between the editors, the
		// spacing: 1 of FluenTUI's editor_areas/2.
		editor = source + "\n" + target
	}
	// The spacing row between the editor band and the history pane, the
	// spacing: 1 of FluenTUI's body split.
	return editor + "\n" + history
}

// pane draws one bordered block: a thick purple border with a purple bold
// title when the pane owns the keyboard, a rounded gray border with a dim
// title otherwise, with the pane's note right-aligned on the title row, the
// way FluenTUI's panel_block/3 does.
func (m *Model) pane(p palette, focus Focus, rect uv.Rectangle, title, note, content string) string {
	border := lipgloss.RoundedBorder()
	borderFG := p.border
	titleFG := p.textDim
	if m.Focus == focus {
		border = lipgloss.ThickBorder()
		borderFG = p.purple
		titleFG = p.purple
	}

	titleStyle := p.paint(titleFG)
	if m.Focus == focus {
		titleStyle = titleStyle.Bold(true)
	}

	// The title rides between the two border corners, so it has the inner
	// width minus the two corner cells to work with.
	innerW := max(rect.Dx()-2, 1)
	left := titleStyle.Render(" " + title + " ")
	right := p.paint(p.textDim).Render(" " + note + " ")
	gap := max(innerW-2-lipgloss.Width(left)-lipgloss.Width(right), 0)
	titleLine := left + strings.Repeat(" ", gap) + right

	spec := boxSpec{
		border:    border,
		borderFG:  borderFG,
		title:     titleLine,
		bg:        p.canvas,
		padTop:    panePaddingTop,
		padRight:  panePaddingRight,
		padBottom: panePaddingBottom,
		padLeft:   panePaddingLeft,
	}
	return renderBox(spec, content, rect.Dx(), rect.Dy())
}

// renderSourceContent draws the source editor, or a dim placeholder while
// it is empty, mirroring FluenTUI's source_content/1.
func (m *Model) renderSourceContent(p palette, _ uv.Rectangle) string {
	if m.Source.Value() == "" {
		return p.paint(p.textDim).Render("Start typing here...")
	}
	return m.Source.View()
}

// renderTranslationContent draws the translation viewport, with the
// placeholders FluenTUI's target_content/1 uses for an in-flight request
// and for no translation yet.
func (m *Model) renderTranslationContent(p palette, _ uv.Rectangle) string {
	if m.PendingRequestID != 0 {
		return p.paint(p.warning).Render("Translating...")
	}
	if m.TranslatedText == "" {
		return p.paint(p.textDim).Render("Translation appears here.")
	}
	return m.TranslationView.View()
}

// renderHistoryContent draws the history table: a cyan bold header row, one
// dim row per cached translation, and the selected row inverted with the
// "▌ " highlight symbol, mirroring FluenTUI's history_widget/2. At
// wideHistoryWidth columns or more the table carries the fourth TONE
// column, the way history_table_data/2 does.
func (m *Model) renderHistoryContent(p palette, rect uv.Rectangle) string {
	innerW := max(rect.Dx()-2, 1)
	fourColumns := m.width >= wideHistoryWidth

	var widths []int
	var headers []string
	if fourColumns {
		fill := max((innerW-2-historyLangColumnWidthWide-historyToneColumnWidth-6)/2, 1)
		widths = []int{historyLangColumnWidthWide, fill, fill, historyToneColumnWidth}
		headers = []string{"LANGUAGE", "SOURCE", "TRANSLATION", "TONE"}
	} else {
		fill := max((innerW-2-historyLangColumnWidthNarrow-4)/2, 1)
		widths = []int{historyLangColumnWidthNarrow, fill, fill}
		headers = []string{"LANGUAGE", "SOURCE", "TRANSLATION"}
	}

	headerStyle := p.paint(p.cyan).Bold(true)
	headerCells := make([]string, len(headers))
	for i, header := range headers {
		headerCells[i] = headerStyle.Render(truncate(header, widths[i]))
	}

	lines := []string{truncate("  "+strings.Join(headerCells, "  "), innerW)}

	buildRow := func(cells []string) string {
		padded := make([]string, len(cells))
		for i, cell := range cells {
			padded[i] = truncate(cell, widths[i])
		}
		return strings.Join(padded, "  ")
	}

	if len(m.History) == 0 {
		cells := []string{"", "No saved translations yet", ""}
		if fourColumns {
			cells = append(cells, "")
		}
		lines = append(lines, p.paint(p.textDim).Render("  "+buildRow(cells)))
	}

	selectedStyle := lipgloss.NewStyle().
		Foreground(p.canvas).
		Background(p.cyan).
		Bold(true)

	for i, t := range m.History {
		cells := historyCells(t, fourColumns)
		row := buildRow(cells)
		if i == m.HistoryIndex {
			lines = append(lines, selectedStyle.Render("▌ "+row))
		} else {
			lines = append(lines, p.paint(p.textDim).Render("  "+row))
		}
	}

	for i, line := range lines {
		lines[i] = truncate(line, innerW)
	}
	return strings.Join(lines, "\n")
}

// historyCells lays one cached translation out as history table cells,
// mirroring the rows of FluenTUI's history_table_data/2.
func historyCells(t store.Translation, fourColumns bool) []string {
	cells := []string{
		strings.ToUpper(t.SourceLang) + " to " + t.TargetLang,
		oneLine(t.SourceText),
		oneLine(t.TranslatedText),
	}
	if fourColumns {
		cells = append(cells, formalityLabel(t.Formality))
	}
	return cells
}

// renderFooter draws the 3-row blue rounded footer: the help hints when
// there is no message, or the message with its status detail painted in the
// status color, both centered on the canvas background, mirroring
// FluenTUI's footer_widget/2.
func (m *Model) renderFooter(p palette, rect uv.Rectangle) string {
	innerW := max(rect.Dx()-2, 1)
	content := centerStyled(m.footerLine(p), innerW)

	spec := boxSpec{
		border:   lipgloss.RoundedBorder(),
		borderFG: p.blue,
		bg:       p.canvas,
	}
	return renderBox(spec, content, rect.Dx(), footerHeight)
}

// footerLine builds the footer's single content row: the picker hints while
// the language picker is open, the help hints when there is no message, or
// the message with its status detail otherwise, mirroring
// FluenTUI's footer_content/2.
func (m *Model) footerLine(p palette) string {
	if m.Picker != nil {
		return p.paint(p.textDim).Render(
			"type: filter  |  arrows: move  |  Backspace: edit  |  Enter: select  |  Esc: cancel")
	}
	if m.Message == "" {
		return m.helpLine(p)
	}
	return p.paint(p.status(m.Status)).Render(m.Message + m.statusDetail())
}

// helpLine builds the centered hint bar: each key in cyan bold, its action
// in dim, separated by "  |  " in the border gray, the hint_line/1 of
// FluenTUI. The full hint list shows at wideHelpWidth columns or more.
func (m *Model) helpLine(p palette) string {
	hints := []string{"Tab focus", "Ctrl+T translate", "Ctrl+L language",
		"S swap", "F tone", "J/K history", "C copy", "Esc quit"}
	if m.width < wideHelpWidth {
		hints = []string{"Ctrl+T translate", "Ctrl+L language", "Esc quit"}
	}

	segments := make([]string, 0, len(hints)*2)
	for i, hint := range hints {
		key, action, _ := strings.Cut(hint, " ")
		if i > 0 {
			segments = append(segments, p.paint(p.border).Render("  |  "))
		}
		segments = append(segments,
			p.paint(p.cyan).Bold(true).Render(key)+
				p.paint(p.textDim).Render(" "+action))
	}
	return strings.Join(segments, "")
}

// statusDetail is the detail appended to a footer message, mirroring
// FluenTUI's status_detail/1: the detected source language when a
// translation succeeded.
func (m *Model) statusDetail() string {
	if m.Status == StatusIdle && m.DetectedSourceLang != "" {
		return "   Detected " + m.DetectedSourceLang
	}
	return ""
}

// languageRoute is the "AUTO to EN" route the header reports, built the way
// FluenTUI's language_route/1 and source_label/1 do.
func (m *Model) languageRoute() string {
	return m.sourceLabel() + " to " + m.TargetLang
}

// sourceLabel is the source language, showing what DeepL detected when the
// source language was left to auto-detection, mirroring FluenTUI's
// source_label/1.
func (m *Model) sourceLabel() string {
	if (m.SourceLang == "auto" || m.SourceLang == "AUTO") && m.DetectedSourceLang != "" {
		return "AUTO (" + strings.ToUpper(m.DetectedSourceLang) + ")"
	}
	return strings.ToUpper(m.SourceLang)
}

// focusLabel is the focused pane's name in the header, mirroring
// FluenTUI's focus_label/1.
func (m *Model) focusLabel() string {
	switch m.Focus {
	case FocusTarget:
		return "Translation"
	case FocusHistory:
		return "History"
	default:
		return "Source editor"
	}
}

// sourceNote is the right-hand note of the source pane, matching
// FluenTUI's panel_block note for the source pane.
func (m *Model) sourceNote() string { return "Enter translates" }

// translationNote is the right-hand note of the translation pane, mirroring
// FluenTUI's target_note/1.
func (m *Model) translationNote() string {
	if m.PendingRequestID != 0 {
		return "Request in progress"
	}
	if m.TranslatedText == "" {
		return "Read only"
	}
	return fmt.Sprintf("%d characters", len([]rune(m.TranslatedText)))
}

// historyNote is the right-hand note of the history pane, mirroring
// FluenTUI's history_note/1.
func (m *Model) historyNote() string {
	if len(m.History) == 0 {
		return "Saved translations"
	}
	return fmt.Sprintf("Selected %d", m.HistoryIndex+1)
}

// formalityLabel capitalizes a formality code the way FluenTUI's
// formality_label/1 does.
func formalityLabel(formality string) string {
	if formality == "" {
		return "Default"
	}
	return strings.ToUpper(formality[:1]) + formality[1:]
}

// oneLine flattens a multi-line string onto a single history row, collapsing
// the runs of whitespace the way FluenTUI's one_line/1 does.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
}

// centerStyled centers a pre-styled string on a row of width display cells,
// the alignment: :center of FluenTUI's header and footer widgets.
func centerStyled(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return ansi.Truncate(s, width, "")
	}
	left := (width - w) / 2
	right := width - w - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}

// truncate cuts s to at most width display cells, appending an ellipsis when
// it had to cut.
// truncate cuts s to at most width display cells, appending an ellipsis when
// it had to cut. It delegates to x/ansi's single-pass Truncate: the previous
// shrinking loop recomputed the display width of every remaining prefix,
// making truncation quadratic in string length — long history rows (the
// normal case after translating a long text) made every frame take seconds.
func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}
