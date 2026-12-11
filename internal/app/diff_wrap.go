package app

import (
	"sort"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/diff"
)

type diffScreenLine struct {
	row, first int
	segments   []editorWrapSegment
}

type diffScreenLayout struct {
	leftWidth, rightWidth int
	count                 int
	left, right           []diffScreenLine
}

type diffAlignedBlock struct {
	first, end  int
	left, right []int
	ranges      []diff.ViewAlignmentRange
}

func wrapDiffLine(line *diff.Line, width int) []editorWrapSegment {
	text := codeLine(line)
	if width == 0 || len(text) <= width/4 {
		return nil
	}
	for i := range len(text) {
		if text[i] < ' ' || text[i] >= 127 {
			return wrapEditorLine(text, width, nil)
		}
	}
	return wrapASCIIEditorLine(text, width)
}

func (m *Model) diffTextWidth(right bool) int {
	_, width := m.diffPane(right)
	return max(1, width-m.diffGutter)
}

func diffChangePair(p diff.Pair) bool {
	return p.Left != nil && p.Left.Kind == diff.Deleted || p.Right != nil && p.Right.Kind == diff.Added
}

// Analyze changes in source order. The logical pairs are also used for
// selections and Git operations, so visual alignment must leave them intact.
func alignDiffBlocks(rows []diff.Pair) []diffAlignedBlock {
	aligner := diff.NewViewAligner()
	var blocks []diffAlignedBlock
	for i := 0; i < len(rows); {
		if !diffChangePair(rows[i]) {
			i++
			continue
		}
		block := diffAlignedBlock{first: i}
		var left, right []*diff.Line
		for hunk := rows[i].Hunk; i < len(rows) && rows[i].Hunk == hunk && diffChangePair(rows[i]); i++ {
			if line := rows[i].Left; line != nil {
				left = append(left, line)
				block.left = append(block.left, i)
			}
			if line := rows[i].Right; line != nil {
				right = append(right, line)
				block.right = append(block.right, i)
			}
		}
		block.end = i
		if len(left) != 0 && len(right) != 0 {
			block.ranges = aligner.Align(left, right)
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func appendDiffScreenLine(pane []diffScreenLine, row, screen int, source *diff.Line, width int) ([]diffScreenLine, int) {
	if source == nil {
		return pane, screen
	}
	segments := wrapDiffLine(source, width)
	return append(pane, diffScreenLine{row, screen, segments}), screen + max(1, len(segments))
}

// Fill the shorter pane after each aligned range. Within a range both
// sequences flow independently, including their wrapped continuations.
func (m *Model) syncDiffLayout() bool {
	wrap := m.editorWordWrap
	if len(m.diffRows) == 0 || !wrap && !m.diffLayout.split {
		changed := m.diffScreenLayout != nil
		m.diffScreenLayout = nil
		return changed
	}
	leftWidth, rightWidth := 0, 0
	if wrap {
		leftWidth, rightWidth = m.diffTextWidth(false), m.diffTextWidth(true)
	}
	previous := m.diffScreenLayout
	if previous != nil && previous.leftWidth == leftWidth && previous.rightWidth == rightWidth {
		return false
	}
	layout := &diffScreenLayout{leftWidth: leftWidth, rightWidth: rightWidth}
	blocks := m.diffAlignedBlocks
	for row := 0; row < len(m.diffRows); {
		if len(blocks) != 0 && blocks[0].first == row {
			block := blocks[0]
			blocks = blocks[1:]
			leftStart, rightStart := 0, 0
			for _, end := range block.ranges {
				leftEnd, rightEnd := layout.count, layout.count
				for _, i := range block.left[leftStart:end.Left] {
					layout.left, leftEnd = appendDiffScreenLine(layout.left, i, leftEnd, m.diffRows[i].Left, leftWidth)
				}
				for _, i := range block.right[rightStart:end.Right] {
					layout.right, rightEnd = appendDiffScreenLine(layout.right, i, rightEnd, m.diffRows[i].Right, rightWidth)
				}
				layout.count = max(leftEnd, rightEnd)
				leftStart, rightStart = end.Left, end.Right
			}
			row = block.end
			continue
		}
		pair := m.diffRows[row]
		leftEnd, rightEnd := layout.count, layout.count
		layout.left, leftEnd = appendDiffScreenLine(layout.left, row, leftEnd, pair.Left, leftWidth)
		if m.diffLayout.split && !fullWidthDiffRow(pair.Left) {
			layout.right, rightEnd = appendDiffScreenLine(layout.right, row, rightEnd, pair.Right, rightWidth)
		}
		layout.count = max(layout.count+1, leftEnd, rightEnd)
		row++
	}
	m.diffScreenLayout = layout
	return true
}

func (m *Model) diffWrapping() bool {
	return m.diffScreenLayout != nil && m.diffScreenLayout.leftWidth > 0
}

func (m *Model) diffScreenCount() int {
	if m.diffScreenLayout == nil {
		return len(m.diffRows)
	}
	return m.diffScreenLayout.count
}

func (m *Model) diffPaneLines(right bool) []diffScreenLine {
	layout := m.diffScreenLayout
	if layout == nil {
		return nil
	}
	if right {
		return layout.right
	}
	return layout.left
}

func (m *Model) diffPaneLine(row int, right bool) *diffScreenLine {
	lines := m.diffPaneLines(right)
	index := sort.Search(len(lines), func(i int) bool { return lines[i].row >= row })
	if index < len(lines) && lines[index].row == row {
		return &lines[index]
	}
	return nil
}

func (m *Model) diffScreenRow(row int) int {
	if m.diffScreenLayout == nil || row < 0 {
		return row
	}
	if row >= len(m.diffRows) {
		return m.diffScreenCount() + row - len(m.diffRows)
	}
	left, right := m.diffPaneLine(row, false), m.diffPaneLine(row, true)
	switch {
	case left != nil && right != nil:
		return min(left.first, right.first)
	case left != nil:
		return left.first
	case right != nil:
		return right.first
	}
	return row
}

func (m *Model) diffScreenPaneRow(row int, right bool) int {
	if line := m.diffPaneLine(row, right); line != nil {
		return line.first
	}
	return m.diffScreenRow(row)
}

func (m *Model) diffNearestPaneAt(screen int, right, forward bool) (row, subrow int) {
	direction := -1
	if forward {
		direction = 1
	}
	row, subrow, _ = m.diffPanePosition(screen, right, direction)
	return row, subrow
}

func (m *Model) diffScreenPaneAt(screen int, right bool) (row, subrow int) {
	row, subrow, _ = m.diffPanePosition(screen, right, 0)
	return row, subrow
}

// A nonzero direction permits snapping across padding to the preceding or
// following line.
func (m *Model) diffPanePosition(screen int, right bool, direction int) (row, subrow int, segment *editorWrapSegment) {
	if m.diffScreenLayout == nil {
		if len(m.diffRows) == 0 || (screen < 0 && direction <= 0) || (screen >= len(m.diffRows) && direction >= 0) {
			return -1, 0, nil
		}
		return min(max(0, screen), len(m.diffRows)-1), 0, nil
	}
	lines := m.diffPaneLines(right)
	next := sort.Search(len(lines), func(i int) bool { return lines[i].first > screen })
	if next > 0 {
		line := &lines[next-1]
		count := max(1, len(line.segments))
		if subrow := screen - line.first; subrow < count || direction < 0 {
			return line.position(min(subrow, count-1))
		}
	}
	if direction > 0 && next < len(lines) {
		return lines[next].position(0)
	}
	return -1, 0, nil
}

func (l *diffScreenLine) position(subrow int) (row, part int, segment *editorWrapSegment) {
	if len(l.segments) > 0 {
		segment = &l.segments[subrow]
	}
	return l.row, subrow, segment
}

func (m *Model) diffScreenAt(screen int) (row, subrow int) {
	row, subrow, _, _ = m.diffScreenPosition(screen)
	return row, subrow
}

// The review pane represents a screen row when both panes contain text.
// Headers, folds and one-sided rows can still be reached from the other pane.
func (m *Model) diffScreenPosition(screen int) (row, subrow int, right bool, segment *editorWrapSegment) {
	if screen < 0 || m.diffScreenLayout == nil {
		return screen, 0, false, nil
	}
	if screen >= m.diffScreenCount() {
		return len(m.diffRows) + (screen - m.diffScreenCount()), 0, false, nil
	}
	if m.diffLayout.split {
		if row, subrow, segment := m.diffPanePosition(screen, true, 0); row >= 0 {
			return row, subrow, true, segment
		}
	}
	row, subrow, segment = m.diffPanePosition(screen, false, 0)
	return row, subrow, false, segment
}

func (m *Model) diffSegments(row int, right bool) []editorWrapSegment {
	if line := m.diffPaneLine(row, right); line != nil {
		return line.segments
	}
	return nil
}

func (m *Model) diffRowSegments(row int, right bool) int {
	return max(1, len(m.diffSegments(row, right)))
}

func (m *Model) diffRowCode(row int, right bool) string {
	return codeLine(m.selectionLine(row, right))
}

func (m *Model) diffCaret(row, column int, right bool) (screen, cell int) {
	var segments []editorWrapSegment
	if line := m.diffPaneLine(row, right); line != nil {
		screen, segments = line.first, line.segments
	} else {
		screen = m.diffScreenRow(row)
	}
	text := m.diffRowCode(row, right)
	if len(segments) > 0 {
		i := wrapSegmentIndex(segments, column)
		screen += i
		cell = segments[i].caretCell(text, column, nil)
	} else {
		visual := 0
		iter := graphemes.FromString(text)
		for column > 0 && iter.Next() {
			visual += editorClusterWidth(iter.Value(), visual)
			column -= utf8.RuneCountInString(iter.Value())
		}
		cell = visual - m.diffLeft
	}
	if m.diffWrapping() {
		cell = min(max(0, cell), m.diffTextWidth(right)-1)
	}
	return screen, cell
}

func (m *Model) diffColumnAt(row, subrow, cell int, right bool) int {
	text := m.diffRowCode(row, right)
	segments := m.diffSegments(row, right)
	if subrow >= max(1, len(segments)) {
		return utf8.RuneCountInString(text)
	}
	if subrow >= 0 && len(segments) > 0 {
		return segments[subrow].columnAt(text, cell, nil)
	}
	return textColumn(text, cell+m.diffLeft, nil)
}
