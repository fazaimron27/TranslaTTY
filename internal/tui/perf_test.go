package tui

// Performance regression tests for the TUI render path. The post-translation
// scroll lag (seconds per frame) traced back to quadratic truncation in the
// history table: these tests pin the truncate contract and guard the render
// cost of long history rows.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/TranslaTTY/internal/config"
	"github.com/fazaimron27/TranslaTTY/internal/store"
)

// probeLongText builds a body of `lines` lines with `wordsPerLine` words.
func probeLongText(lines, wordsPerLine int) string {
	out := make([]string, 0, lines)
	for i := range lines {
		row := make([]string, 0, wordsPerLine)
		for w := range wordsPerLine {
			row = append(row, fmt.Sprintf("word%d-%d", i, w))
		}
		out = append(out, strings.Join(row, " "))
	}
	return strings.Join(out, "\n")
}

func ptrProbe(s string) *string { return &s }

func probeModel(t *testing.T) *Model {
	t.Helper()
	cfg := &config.Config{
		DeepLAPIKey:   "perf-test",
		DefaultSource: "auto",
		DefaultTarget: "EN",
		Formality:     config.FormalityDefault,
	}
	m := New(cfg, nil, fakeClipboardForPerf{})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return m
}

type fakeClipboardForPerf struct{}

func (fakeClipboardForPerf) Write(b []byte) error { return nil }

// TestTruncateBoundsWidth pins the truncate contract: display width at most
// width, an ellipsis when truncated, empty for a non-positive width.
func TestTruncateBoundsWidth(t *testing.T) {
	got := truncate(strings.Repeat("a", 5000), 40)
	if lipgloss.Width(got) > 40 {
		t.Errorf("truncate width = %d, want <= 40", lipgloss.Width(got))
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("truncated string should end with an ellipsis, got %q", got)
	}
	if truncate("hello", 40) != "hello" {
		t.Errorf("short string should pass through unchanged")
	}
	if truncate("hello", 0) != "" {
		t.Errorf("zero width should yield empty string")
	}
}

// TestHistoryRenderLongRowsFast guards the render cost of long history rows:
// one row holding long source and translation text must render in well under
// a second. Before the linear-time truncate fix this took ~2.6s per call.
func TestHistoryRenderLongRowsFast(t *testing.T) {
	m := probeModel(t)
	m.History = []store.Translation{{
		SourceLang:     "auto",
		TargetLang:     "EN",
		SourceText:     probeLongText(200, 8),
		TranslatedText: probeLongText(120, 8),
		Formality:      "default",
	}}

	l := layoutRects(m.width, m.height)
	start := time.Now()
	out := m.renderHistoryContent(newPalette(), l.History)
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Errorf("renderHistoryContent took %v for one long row; want < 250ms", d)
	}
	if !strings.Contains(out, "AUTO to EN") {
		t.Errorf("history row should contain the language route, got %q", out)
	}
}
