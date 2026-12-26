package tui

// View rendering for the TUI model. The three panes are drawn as bordered
// blocks with the pane that owns the keyboard highlighted, above a one-row
// status line. The layout, palette, and wording mirror FluenTUI's TUI module
// in lib/fluentui/tui.ex: the panel blocks come from panel_block/3, the
// pane notes from source_label/1, target_note/1 and history_note/1, and the
// status line from footer_widget/2.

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
	surfaceHex = "#2d323a" // the status line
	limeHex    = "#a6e22e" // the app name in the status line
	purpleHex  = "#ae71c7" // the focused pane
	cyanHex    = "#53a1aa" // history column headers
	blueHex    = "#528bd5" // the detected language
	textHex    = "#c4c9cf" // body text
	textDimHex = "#8f959d" // secondary text and unfocused chrome
	borderHex  = "#646a72" // separators and unfocused borders
	warningHex = "#e5c07b" // an in-flight translation
	dangerHex  = "#e06875" // an error
)

const (
	// paneBorderRows is the number of rows a lipgloss rounded border adds
	// above and below the pane content.
	paneBorderRows = 2

	// The pane padding, matching the {1, 1, 0, 0} padding of FluenTUI's
	// panel_block/3 with left and right made symmetric.
	panePaddingTop    = 1
	panePaddingRight  = 1
	panePaddingBottom = 0
	panePaddingLeft   = 1

	// paneHeaderRows is the row the pane title and its note occupy above the
	// pane content.
	paneHeaderRows = 1

	// paneChromeHeight and paneChromeWidth are the rows and columns the
	// border, padding, and title take away from a pane region, leaving the
	// room the pane widget itself gets.
	paneChromeHeight = paneBorderRows + panePaddingTop + panePaddingBottom + paneHeaderRows
	paneChromeWidth  = paneBorderRows + panePaddingLeft + panePaddingRight

	// historyLangColumnWidth is the display width of the language column of
	// a history row, the fixed column of FluenTUI's history_table_data/2.
	historyLangColumnWidth = 12

	// statusSeparator joins the segments of the status line, matching the
	// "  ·  " separators of FluenTUI's header and footer widgets.
	statusSeparator = "  ·  "

	// narrowStatusWidth is the window width below which the status line drops
	// the app name to leave room for the language route, mirroring the
	// width-guarded help_content/1 of FluenTUI.
	narrowStatusWidth = 50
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

// status picks the color the status line paints a message in, mirroring
// FluenTUI's status_color/1.
func (p palette) status(status StatusKind) color.Color {
	switch status {
	case StatusError:
		return p.danger
	case StatusTranslating:
		return p.warning
	default:
		return p.textDim
	}
}

// paint returns a style that paints content in c over the canvas background,
// the style FluenTUI's widgets carry in their %Style{} structs.
func (p palette) paint(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).Background(p.canvas)
}

// statusPaint returns a style for the status line, which sits on the surface
// color rather than the canvas.
func (p palette) statusPaint(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c).Background(p.surface)
}

// paneInnerSize returns the columns and rows a pane region leaves for its
// widget once the border, padding, and title row are taken out.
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

// View renders the three panes and the status line, on the alternate screen
// with cell-motion mouse reporting so the panes can be clicked.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// render draws the source, translation, and history panes top to bottom above
// the status line, tiling the window the way computePaneRegions describes.
// While the language picker is open it replaces the three panes, the way
// FluenTUI's render swaps the body for language_picker_widget/1.
func (m *Model) render() string {
	regions := m.PaneRegions
	if len(regions) != 3 || regions[FocusSource].Dy() < 1 {
		regions = computePaneRegions(m.width, m.height)
	}

	p := newPalette()

	if m.Picker != nil {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.renderPicker(p),
			m.renderStatus(p),
		)
	}

	sourceWidth, sourceHeight := paneInnerSize(regions[FocusSource])
	translationWidth, translationHeight := paneInnerSize(regions[FocusTarget])
	historyWidth, historyHeight := paneInnerSize(regions[FocusHistory])

	body := lipgloss.JoinVertical(lipgloss.Left,
		m.pane(p, FocusSource, regions[FocusSource], "Source", m.sourceNote(),
			m.renderSource(p, sourceWidth, sourceHeight)),
		m.pane(p, FocusTarget, regions[FocusTarget], "Translation", m.translationNote(),
			m.renderTranslation(p, translationWidth, translationHeight)),
		m.pane(p, FocusHistory, regions[FocusHistory], "History", m.historyNote(),
			m.renderHistory(p, historyWidth, historyHeight)),
	)
	return lipgloss.JoinVertical(lipgloss.Left, body, m.renderStatus(p))
}

// pane draws one bordered block: a rounded border in the palette's border
// color, or purple when the pane owns the keyboard, with the title and its
// note above the pane content. It is the Go port of FluenTUI's
// panel_block/3, whose title support lipgloss v2 does not provide, so the
// title rides on the first content row instead of the border.
func (m *Model) pane(p palette, focus Focus, region uv.Rectangle, title, note, content string) string {
	border, titleStyle := p.border, p.paint(p.textDim)
	if m.Focus == focus {
		border = p.purple
		titleStyle = p.paint(p.purple).Bold(true)
	}

	header := titleStyle.Render(title)
	if note != "" {
		header += "  " + p.paint(p.textDim).Render(note)
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Foreground(p.text).
		Background(p.canvas).
		Padding(panePaddingTop, panePaddingRight, panePaddingBottom, panePaddingLeft).
		Width(region.Dx()).
		Height(region.Dy())

	body := header + "\n" + content

	// lipgloss treats Height as a floor, so cap the body at the rows the
	// border and padding leave to keep every pane inside its region.
	maxLines := region.Dy() - paneBorderRows - panePaddingTop - panePaddingBottom
	if maxLines < 1 {
		maxLines = 1
	}
	if lines := strings.Split(body, "\n"); len(lines) > maxLines {
		body = strings.Join(lines[:maxLines], "\n")
	}

	return box.Render(body)
}

// renderSource draws the source editor, or a dim placeholder while it is
// empty, mirroring FluenTUI's source_content/1.
func (m *Model) renderSource(p palette, width, height int) string {
	if strings.TrimSpace(m.Source.Value()) != "" {
		return m.Source.View()
	}
	return fit(p.paint(p.textDim).Render("Start typing here..."), width, height)
}

// renderTranslation draws the translation viewport, with the placeholders
// FluenTUI's target_content/1 uses for an in-flight request and for no
// translation yet.
func (m *Model) renderTranslation(p palette, width, height int) string {
	if m.TranslatedText == "" {
		if m.PendingRequestID != 0 || m.Status == StatusTranslating {
			return fit(p.paint(p.warning).Render("Translating..."), width, height)
		}
		return fit(p.paint(p.textDim).Render("Translation appears here."), width, height)
	}
	return m.TranslationView.View()
}

// renderHistory draws the history rows, highlighting the selected one the way
// FluenTUI's history table does with highlight_style.
func (m *Model) renderHistory(p palette, width, height int) string {
	if len(m.History) == 0 {
		return fit(p.paint(p.textDim).Render("No saved translations yet"), width, height)
	}

	lines := []string{
		p.paint(p.cyan).Bold(true).Render(historyHeaderRow(width)),
	}

	limit := max(height, 1)
	for i, t := range m.History {
		if i >= limit {
			break
		}
		row := historyRowText(t, width)
		if i == m.HistoryIndex {
			// The selected row inverts onto the highlight color, the way
			// FluenTUI's history table uses highlight_style.
			row = lipgloss.NewStyle().
				Background(p.cyan).
				Foreground(p.canvas).
				Bold(true).
				Render(row)
		} else {
			row = p.paint(p.textDim).Render(row)
		}
		lines = append(lines, row)
	}
	return fit(strings.Join(lines, "\n"), width, height)
}

// historyHeaderRow lays the history column headings out over the same columns
// as the rows, mirroring the header of FluenTUI's history_table_data/2.
func historyHeaderRow(width int) string {
	return historyColumns("LANG", "SOURCE", "TRANSLATION", width)
}

// historyRowText lays one history row out as the language, source, and
// translation columns, mirroring the rows of FluenTUI's history_table_data/2.
func historyRowText(t store.Translation, width int) string {
	lang := strings.ToUpper(t.SourceLang) + " → " + strings.ToUpper(t.TargetLang)
	return historyColumns(lang, oneLine(t.SourceText), oneLine(t.TranslatedText), width)
}

// historyColumns lays the three history columns out across width, giving the
// language a fixed column and splitting what is left between source and
// translation the way the {:length, 14}, {:fill, 2}, {:fill, 2} widths of
// FluenTUI's history_table_data/2 do.
func historyColumns(lang, source, translation string, width int) string {
	lang = truncate(lang, historyLangColumnWidth)

	rest := width - historyLangColumnWidth - 2
	if rest < 4 {
		rest = 4
	}
	half := max(rest/2, 1)

	row := fmt.Sprintf("%-*s  %s  %s",
		historyLangColumnWidth, lang,
		truncate(source, half),
		truncate(translation, half),
	)
	return truncate(row, width)
}

// renderStatus draws the one-row status line: the app name, the language
// route, the formality, the detected language when one was reported, and the
// current message in the color its status calls for. It stands in for
// FluenTUI's footer_widget/2, which shows the help hints instead of the
// language route; the route is kept here because the panes above carry only
// their own language.
func (m *Model) renderStatus(p palette) string {
	width := m.width
	if width < 1 {
		width = defaultWidth
	}

	segments := []string{
		p.statusPaint(p.text).Render(m.languageRoute()),
		p.statusPaint(p.textDim).Render(formalityLabel(m.Formality)),
	}
	if width >= narrowStatusWidth {
		segments = append([]string{
			p.statusPaint(p.lime).Bold(true).Render("TranslaTTY"),
		}, segments...)
	}
	if m.DetectedSourceLang != "" {
		segments = append(segments,
			p.statusPaint(p.blue).Bold(true).Render("detected "+strings.ToUpper(m.DetectedSourceLang)))
	}

	line := strings.Join(segments, statusSeparator)
	if m.Message != "" {
		budget := width - lipgloss.Width(line) - lipgloss.Width(statusSeparator)
		message := truncate(m.Message, max(budget, 1))
		line += statusSeparator + p.statusPaint(p.status(m.Status)).Render(message)
	}

	return lipgloss.NewStyle().
		Background(p.surface).
		Foreground(p.textDim).
		Width(width).
		Height(statusBarHeight).
		Render(ansi.Truncate(line, width, ""))
}

// languageRoute is the "AUTO → EN" route the status line reports, built the
// way FluenTUI's language_route/1 and source_label/1 do.
func (m *Model) languageRoute() string {
	return m.sourceLabel() + " → " + strings.ToUpper(m.TargetLang)
}

// sourceLabel is the source pane's language, showing what DeepL detected when
// the source language was left to auto-detection, mirroring
// FluenTUI's source_label/1.
func (m *Model) sourceLabel() string {
	lang := strings.ToUpper(m.SourceLang)
	if (m.SourceLang == "auto" || m.SourceLang == "AUTO") && m.DetectedSourceLang != "" {
		return "AUTO (" + strings.ToUpper(m.DetectedSourceLang) + ")"
	}
	return lang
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

// truncate cuts s to at most width display cells, appending an ellipsis when
// it had to cut.
func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	for lipgloss.Width(string(runes)) > width-1 && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// fit pads content out to width and height display cells so a pane's box
// keeps the shape its region describes even when the content is short.
func fit(content string, width, height int) string {
	return lipgloss.NewStyle().Width(width).Height(height).Render(content)
}
