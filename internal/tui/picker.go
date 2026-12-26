package tui

// The filterable language picker: a Ctrl+L overlay for choosing the source
// and target languages. It ports FluenTUI's open_language_picker/1,
// select_language/1, and language_picker_widget/1 from lib/fluentui/tui.ex:
// typing filters the list by code or name, the arrow keys move the selection,
// Enter selects, and Esc closes without changing anything.

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/TranslaTTY/internal/languages"
)

const (
	// pickerCodeColumnWidth is the display width of the picker's code
	// column, matching the {:length, 12} column of FluenTUI's
	// language_picker_widget/1.
	pickerCodeColumnWidth = 12

	// pickerSelectedMarker prefixes the selected picker row, matching the
	// highlight_symbol of FluenTUI's picker table. Unselected rows carry a
	// matching two-space marker so the columns stay aligned, the way the
	// table's highlight_spacing: :always reserves the symbol column.
	pickerSelectedMarker = "▌ "
	pickerRowMarker      = "  "
)

// PickerModel is the open language picker. It holds the kind of language
// being chosen, the filter input the user types into, the filtered language
// list, and the index of the selected row.
type PickerModel struct {
	// Kind is which end of the translation is being picked: KindSource or
	// KindTarget.
	Kind languages.Kind

	// Filter is the text input the user types to narrow the list; its
	// value is matched case-insensitively against each language's code and
	// name by languages.Filter.
	Filter textinput.Model

	// Items is the filtered language list, recomputed from Filter on every
	// edit.
	Items []languages.Language

	// Index is the selected row of Items.
	Index int
}

// NewPicker builds a picker for the given kind, seeded with the full list
// for that kind and the selection set to currentCode so the language in
// effect starts highlighted, mirroring FluenTUI's open_language_picker/1.
func NewPicker(kind languages.Kind, currentCode string) *PickerModel {
	filter := textinput.New()
	filter.Placeholder = "type to filter"
	filter.SetWidth(32)
	filter.Focus()

	items := languages.ForPicker(kind)
	index := 0
	for i, l := range items {
		if strings.EqualFold(l.Code, currentCode) {
			index = i
			break
		}
	}

	return &PickerModel{
		Kind:   kind,
		Filter: filter,
		Items:  items,
		Index:  index,
	}
}

// label is the picker's kind as the title FluenTUI's widget shows: "Source"
// or "Target".
func (p *PickerModel) label() string {
	if p.Kind == languages.KindSource {
		return "Source"
	}
	return "Target"
}

// refilter recomputes Items from the filter text and returns the selection
// to the first row, the way FluenTUI resets language_index on every filter
// edit.
func (p *PickerModel) refilter() {
	p.Items = languages.Filter(p.Kind, p.Filter.Value())
	p.Index = 0
}

// openPicker opens the picker for the focused pane: the source pane picks
// the source language, the target and history panes pick the target
// language, mirroring FluenTUI's open_language_picker/1.
func (m *Model) openPicker() {
	kind := languages.KindTarget
	code := m.TargetLang
	if m.Focus == FocusSource {
		kind = languages.KindSource
		code = m.SourceLang
	}
	m.Picker = NewPicker(kind, code)
	m.LanguagePickerOpen = true
}

// closePicker discards the picker and lowers the open flag.
func (m *Model) closePicker() {
	m.Picker = nil
	m.LanguagePickerOpen = false
}

// handlePickerKey routes one key press while the picker is open, mirroring
// the language_picker clauses of FluenTUI.TUI: Esc closes without changing
// anything, Enter selects, the arrows move the selection clamped to the
// filtered list, and every other key types into the filter input.
func (m *Model) handlePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.Picker
	switch msg.String() {
	case "esc":
		m.closePicker()
		return m, nil

	case "ctrl+c":
		return m, tea.Quit

	case "enter":
		return m.selectPickerItem()

	case "up":
		p.Index = max(p.Index-1, 0)
		return m, nil

	case "down":
		p.Index = min(p.Index+1, max(len(p.Items)-1, 0))
		return m, nil
	}

	// Everything else goes to the filter input. When the text changed the
	// list is refiltered and the selection returns to the top.
	before := p.Filter.Value()
	var cmd tea.Cmd
	p.Filter, cmd = p.Filter.Update(msg)
	if p.Filter.Value() != before {
		p.refilter()
	}
	return m, cmd
}

// selectPickerItem applies the selected row to the language the picker
// picks for, closes the picker, and flashes the change, mirroring
// FluenTUI's select_language/1. When no row is selected the picker stays
// open, the way the nil branch of select_language/1 does.
func (m *Model) selectPickerItem() (tea.Model, tea.Cmd) {
	p := m.Picker
	if p.Index < 0 || p.Index >= len(p.Items) {
		return m, nil
	}

	sel := p.Items[p.Index]
	if p.Kind == languages.KindSource {
		m.SourceLang = sel.Code
	} else {
		m.TargetLang = sel.Code
	}

	cmd := m.flash(fmt.Sprintf("%s changed to %s (%s)",
		p.label(), sel.Name, strings.ToUpper(sel.Code)), StatusIdle)
	m.closePicker()
	return m, cmd
}

// highlightMatch wraps the case-insensitive occurrences of query in content
// with style, mirroring FluenTUI's highlight_filter_match/2, which styles
// the regex matches in @warning bold.
func highlightMatch(content, query string, style lipgloss.Style) string {
	if query == "" || content == "" {
		return content
	}
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(query))
	var b strings.Builder
	last := 0
	for _, match := range re.FindAllStringIndex(content, -1) {
		b.WriteString(content[last:match[0]])
		b.WriteString(style.Render(content[match[0]:match[1]]))
		last = match[1]
	}
	b.WriteString(content[last:])
	return b.String()
}

// fillBetween joins left and right onto one row of width display cells,
// the way a block title with right-aligned titles lays out.
func fillBetween(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

// renderPicker draws the picker overlay that replaces the three panes while
// the picker is open, mirroring FluenTUI's language_picker_widget/1: a
// purple rounded panel titled with the picker's kind and the number of
// matches, the filter shown on the right of the title row, CODE and TARGET
// LANGUAGE column headers, and one row per language with the filter matches
// highlighted and the selected row inverted.
func (m *Model) renderPicker(p palette) string {
	picker := m.Picker
	if picker == nil {
		return ""
	}

	width := m.width
	if width < 1 {
		width = defaultWidth
	}
	height := m.height - statusBarHeight
	if height < 1 {
		height = defaultHeight - statusBarHeight
	}

	innerWidth := max(width-paneChromeWidth, 1)
	maxLines := max(height-paneBorderRows-panePaddingTop-panePaddingBottom, 1)

	query := strings.TrimSpace(picker.Filter.Value())
	matchStyle := p.paint(p.warning).Bold(true)
	rowStyle := p.paint(p.textDim)
	selectedStyle := lipgloss.NewStyle().
		Background(p.cyan).
		Foreground(p.canvas).
		Bold(true)

	lines := make([]string, 0, maxLines+1)

	// The title row: the kind and the match count on the left, the current
	// filter on the right, mirroring the widget's block title and titles.
	title := fmt.Sprintf(" %s language · %d shown ", picker.label(), len(picker.Items))
	filterLabel := "type to filter"
	if query != "" {
		filterLabel = query
	}
	lines = append(lines, fillBetween(
		p.paint(p.purple).Bold(true).Render(title),
		p.paint(p.textDim).Render("Filter: "+filterLabel),
		innerWidth))

	// The column headers, mirroring the CODE / TARGET LANGUAGE header of
	// FluenTUI's picker table.
	lines = append(lines, p.paint(p.cyan).Bold(true).Render(
		fmt.Sprintf("%-*s  %s", pickerCodeColumnWidth, "CODE", "TARGET LANGUAGE")))

	if len(picker.Items) == 0 {
		lines = append(lines, rowStyle.Render("No matching languages"))
	} else {
		for i, l := range picker.Items {
			marker, rowStyle := pickerRowMarker, rowStyle
			if i == picker.Index {
				marker, rowStyle = pickerSelectedMarker, selectedStyle
			}
			code := fmt.Sprintf("%-*s", pickerCodeColumnWidth, strings.ToUpper(l.Code))
			row := highlightMatch(code, query, matchStyle) + "  " +
				highlightMatch(l.Name, query, matchStyle)
			lines = append(lines, truncate(marker+rowStyle.Render(row), innerWidth))
		}
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.purple).
		Foreground(p.text).
		Background(p.canvas).
		Padding(panePaddingTop, panePaddingRight, panePaddingBottom, panePaddingLeft).
		Width(width).
		Height(height)

	return box.Render(strings.Join(lines[:min(len(lines), maxLines)], "\n"))
}
