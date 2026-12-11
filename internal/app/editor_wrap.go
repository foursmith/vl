package app

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/highlight"
)

type editorWrapSegment struct {
	byteStart, byteEnd     int
	columnStart, columnEnd int // Source rune columns.
	cellStart, cellEnd     int // Terminal columns before wrapping.
	left                   int // Can skip Markdown table padding wider than the editor.
}

type editorWrappedLine struct {
	visible, first int // Row after folding, and first display row before images.
	segments       []editorWrapSegment
}

// Only lines with a soft break or clipped table padding need an entry.
type editorWrapLayout struct {
	text       string
	source     []string
	width      int
	firstFold  *int
	withTables bool
	lines      []editorWrappedLine
}

func (m *Model) setEditorWordWrap(enabled bool) {
	if m.editorWordWrap == enabled {
		return
	}
	preserveTop := m.editorViewportDetached()
	m.editorWordWrap = enabled
	if !enabled {
		for i := range m.tabs {
			t := &m.tabs[i]
			t.wrap = nil
			t.topWrapColumn = 0
			t.verticalGoal = editorVerticalGoal{}
			t.renderKey.wrap = nil
			t.renderedRows = nil
		}
	}
	m.cancelFlash()
	m.resizeLayout(preserveTop)
}

func (m *Model) syncEditorRows(t *tab) {
	if m.editorWordWrap {
		t.syncWrap(max(1, m.editorWidth()-editorGutterWidth))
		t.left = 0
	}
	m.syncMarkdownImageRows(t)
}

func (t *tab) syncWrap(width int) {
	t.syncCodeScopes()
	var firstFold *int
	if len(t.foldRows) > 0 {
		firstFold = &t.foldRows[0]
	}
	previous := t.wrap
	if previous != nil && previous.width == width && previous.text == t.doc.Text && previous.firstFold == firstFold {
		return
	}
	source, tables := t.doc.Lines(), t.tableRows()
	layout := &editorWrapLayout{text: t.doc.Text, source: source, width: width, firstFold: firstFold, withTables: len(tables) > 0}
	prefix, suffix := 0, 0
	if previous != nil && previous.width == width && previous.firstFold == nil && firstFold == nil && !previous.withTables && !layout.withTables {
		prefix, suffix = highlight.UnchangedEdges(previous.source, source)
	}
	count := len(source)
	if firstFold != nil {
		count = len(t.foldRows)
	}
	extra := 0
	for visible := range count {
		line := visible
		if firstFold != nil {
			line = t.foldRows[visible]
		}
		var segments []editorWrapSegment
		switch {
		case line < prefix:
			_, segments = previous.displayLine(line)
		case suffix > 0 && line >= len(source)-suffix:
			_, segments = previous.displayLine(line + len(previous.source) - len(source))
		case len(tables[line]) > 0:
			segments = wrapEditorLine(source[line], width, tables[line])
		case len(source[line]) > width/4:
			if t.doc.PlainASCII(line) {
				segments = wrapASCIIEditorLine(source[line], width)
			} else {
				segments = wrapEditorLine(source[line], width, nil)
			}
		}
		if len(segments) != 0 {
			layout.lines = append(layout.lines, editorWrappedLine{visible, visible + extra, segments})
			extra += len(segments) - 1
		}
	}
	t.wrap = layout
}

func wrapASCIIEditorLine(text string, width int) []editorWrapSegment {
	if len(text) <= width {
		return nil
	}
	segments := make([]editorWrapSegment, 0, (len(text)-1)/width+1)
	for start := 0; start < len(text); {
		end := min(start+width, len(text))
		if end < len(text) && text[end] != ' ' {
			window := text[start:end]
			if boundary := max(strings.LastIndexByte(window, ' '), strings.LastIndexByte(window, '-')) + 1; boundary > 0 && strings.TrimLeft(window[:boundary], " ") != "" {
				end = start + boundary
			}
		}
		segments = append(segments, editorWrapSegment{start, end, start, end, start, end, start})
		start = end
	}
	return segments
}

type editorWrapPoint struct{ offset, column, cell int }

func wrapEditorLine(text string, width int, padding tablePadding) []editorWrapSegment {
	var segments []editorWrapSegment
	var start, current, preferred editorWrapPoint
	left := 0
	seenWord := false
	var previous rune
	finish := func(end editorWrapPoint) {
		segments = append(segments, editorWrapSegment{start.offset, end.offset, start.column, end.column, start.cell, end.cell, left})
		start, left = end, end.cell
	}
	iter := graphemes.FromString(text)
	for iter.Next() {
		cluster := iter.Value()
		glyph := current.cell + padding[iter.Start()]
		end := editorWrapPoint{iter.End(), current.column + utf8.RuneCountInString(cluster), glyph + editorClusterWidth(cluster, glyph)}
		r, _ := utf8.DecodeRuneInString(cluster)
		space := unicode.IsSpace(r) && r != '\u00a0' && r != '\u202f'
		if seenWord && editorWrapIdeographicBreak(previous, r) {
			preferred = current
		}
		if end.cell-left > width && current.offset > start.offset {
			if !space && preferred.offset > start.offset && end.cell-preferred.cell <= width {
				finish(preferred)
			} else {
				finish(current)
			}
		}
		if current == start && end.cell-left > width {
			left = glyph
		}
		current = end
		if space || r == '-' {
			if seenWord {
				preferred = end
			}
		} else {
			seenWord = true
		}
		previous = r
	}
	if len(segments) == 0 && left == 0 {
		return nil
	}
	finish(current)
	return segments
}

func editorWrapIdeographicBreak(previous, current rune) bool {
	if unicode.IsSpace(current) || previous == '\u00a0' || previous == '\u202f' {
		return false
	}
	return editorWrapIdeograph(previous) && !unicode.In(current, unicode.Pe, unicode.Pf, unicode.Po) ||
		editorWrapIdeograph(current) && !unicode.In(previous, unicode.Ps, unicode.Pi)
}

func editorWrapIdeograph(r rune) bool {
	return r >= 0x3040 && r <= 0x30ff || r >= 0x3400 && r <= 0x4dbf || r >= 0x4e00 && r <= 0x9fff
}

func editorClusterWidth(cluster string, cell int) int {
	if len(cluster) == 1 && cluster[0] >= 32 && cluster[0] < 127 {
		return 1
	}
	if cluster == "\t" {
		return 4 - cell%4
	}
	return ansi.StringWidth(displayCluster(cluster, cell))
}

func (w *editorWrapLayout) displayLine(visible int) (first int, segments []editorWrapSegment) {
	if w == nil {
		return visible, nil
	}
	i := sort.Search(len(w.lines), func(i int) bool { return w.lines[i].visible >= visible })
	if i < len(w.lines) && w.lines[i].visible == visible {
		line := w.lines[i]
		return line.first, line.segments
	}
	if i > 0 {
		prev := w.lines[i-1]
		return visible + prev.first - prev.visible + len(prev.segments) - 1, nil
	}
	return visible, nil
}

func (w *editorWrapLayout) visibleRow(row int) (visible, segment int) {
	if w != nil {
		i := sort.Search(len(w.lines), func(i int) bool { return w.lines[i].first > row })
		if i > 0 {
			prev := w.lines[i-1]
			if offset := row - prev.first; offset < len(prev.segments) {
				return prev.visible, offset
			}
			return row - (prev.first - prev.visible + len(prev.segments) - 1), 0
		}
	}
	return row, 0
}

func (t *tab) editorSegments(line int) []editorWrapSegment {
	if t.wrap == nil {
		return nil
	}
	_, segments := t.wrap.displayLine(t.visibleRow(line))
	return segments
}

func (t *tab) editorSegmentAt(line, index int) *editorWrapSegment {
	segments := t.editorSegments(line)
	if index < 0 || index >= len(segments) {
		return nil
	}
	return &segments[index]
}

func (t *tab) editorTextRows(line int) int { return max(1, len(t.editorSegments(line))) }

func (t *tab) editorSegmentIndex(line, column int) int {
	return wrapSegmentIndex(t.editorSegments(line), column)
}

func wrapSegmentIndex(segments []editorWrapSegment, column int) int {
	return max(0, sort.Search(len(segments), func(i int) bool { return segments[i].columnStart > column })-1)
}

func (t *tab) editorCaret(line, column int) (row, cell int) {
	row, segments := t.editorDisplayLine(line)
	if len(segments) > 0 {
		index := wrapSegmentIndex(segments, column)
		row += index
		cell = segments[index].caretCell(t.doc.Lines()[line], column, t.tableRows()[line])
	} else {
		cell = t.editorColumn(line, column) - t.left
	}
	if t.wrap != nil {
		cell = max(0, min(t.wrap.width-1, cell))
	}
	return row, cell
}

func (s editorWrapSegment) singleCellASCII() bool {
	columns := s.columnEnd - s.columnStart
	return s.byteEnd-s.byteStart == columns && s.cellEnd-s.left == columns
}

func (s editorWrapSegment) caretCell(text string, column int, padding tablePadding) int {
	if len(padding) == 0 && s.singleCellASCII() {
		return column - s.columnStart
	}
	visual, position := s.cellStart, s.columnStart
	iter := graphemes.FromString(text[s.byteStart:s.byteEnd])
	for iter.Next() {
		visual += padding[s.byteStart+iter.Start()]
		if position >= column {
			break
		}
		visual += editorClusterWidth(iter.Value(), visual)
		position += utf8.RuneCountInString(iter.Value())
	}
	return visual - s.left
}

func (t *tab) editorColumnAt(line, index, cell int) int {
	text, padding := t.doc.Lines()[line], t.tableRows()[line]
	segment := t.editorSegmentAt(line, index)
	if segment == nil {
		return textColumn(text, cell+t.left, padding)
	}
	return segment.columnAt(text, cell, padding)
}

func (s editorWrapSegment) columnAt(text string, cell int, padding tablePadding) int {
	// A soft boundary is displayed at the start of its following segment.
	last := s.byteEnd == len(text)
	if len(padding) == 0 && s.singleCellASCII() {
		end := s.columnEnd
		if !last {
			end--
		}
		return min(end, s.columnStart+max(0, cell))
	}
	goal := s.left + max(0, cell)
	visual, column, previous := s.cellStart, s.columnStart, s.columnStart
	iter := graphemes.FromString(text[s.byteStart:s.byteEnd])
	for iter.Next() {
		visual += padding[s.byteStart+iter.Start()]
		visual += editorClusterWidth(iter.Value(), visual)
		if visual > goal {
			return column
		}
		previous, column = column, column+utf8.RuneCountInString(iter.Value())
	}
	if !last {
		return previous
	}
	return column
}
