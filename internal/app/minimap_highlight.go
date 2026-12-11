package app

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/highlight"
)

type minimapHighlightRequest struct {
	projection minimapProjection
	cancel     context.CancelFunc
}

type minimapHighlightResult struct {
	request *minimapHighlightRequest
	source  []string
	spans   map[int][]highlight.Span
}

func (c *minimapState) stopHighlight() {
	if c.pending != nil {
		c.pending.cancel()
		c.pending = nil
	}
}

// Run the overview pass after visible rows and brackets have been highlighted.
// Reuse the existing tokenizer and request only the source rows we sample.
func (m *Model) scheduleMinimapHighlight(t *tab, source []string, language highlight.LanguageInfo) tea.Cmd {
	if m.editorWidth() == m.mainWidth() || t.highlighter == nil {
		t.minimap.stopHighlight()
		return nil
	}
	projection := m.minimapKey(t).projection
	if t.minimap.pending != nil && t.minimap.pending.projection == projection ||
		t.minimap.syntax != nil && t.minimap.syntax.request.projection == projection {
		return nil
	}
	t.minimap.stopHighlight()
	rows := make([]int, 0, min(len(source), projection.samples))
	for sample := range projection.sampleRows(t) {
		rows = append(rows, sample.line)
	}
	rows = slices.Compact(rows)
	if len(rows) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	request := &minimapHighlightRequest{projection: projection, cancel: cancel}
	t.minimap.pending = request
	session, colors := t.highlighter, m.colorTheme
	var delay time.Duration
	if t.doc.Dirty() {
		delay = 100 * time.Millisecond
	}
	return delayedMessage(ctx, delay, func(time.Time) tea.Msg {
		defer cancel()
		spans := session.Rows(ctx, language, source, colors, rows)
		if ctx.Err() != nil {
			return nil
		}
		return minimapHighlightResult{request: request, source: source, spans: spans}
	})
}

func (m *Model) finishMinimapHighlight(result minimapHighlightResult) {
	for i := range m.tabs {
		cache := &m.tabs[i].minimap
		if cache.pending == result.request {
			cache.pending = nil
			cache.syntax = &result
			return
		}
	}
}
