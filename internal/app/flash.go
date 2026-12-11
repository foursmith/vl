package app

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/editor"
)

const flashLabels = "asdfghjklqwertyuiopzxcvbnmASDFGHJKLQWERTYUIOPZXCVBNM0123456789"

type flashTarget struct {
	offset, end int
	next, label string
}
type flashState struct {
	doc                                      *editor.Document
	text, query                              string
	operator                                 string
	register                                 editor.VimRegister
	cursor, anchor, top, left, width, height int
	visual, linewise                         bool
	targets                                  []flashTarget
	labels                                   string
	page                                     int
	explicit                                 bool
	matches                                  map[int]bool
	marks                                    map[int]string
}

func (m *Model) startFlash(operator string, register editor.VimRegister) {
	d := m.editorDocument()
	t := &m.tabs[m.activeTab]
	t.vim.CancelPending()
	top, left, width, _ := m.textViewport()
	m.flash = &flashState{operator: operator, register: register, doc: d, text: d.Text, cursor: d.Cursor, anchor: d.Anchor, top: top, left: left, width: width, height: m.contentHeight(), visual: t.vim.VisualMode, linewise: t.vim.VisualLine}
	m.flashRevision++
}
func (m *Model) cancelFlash() {
	if m.flash != nil {
		m.flash = nil
		m.flashRevision++
		m.hoverOnly = false
		m.renderFrame = frameCache{}
	}
}
func (m *Model) flashValid() bool {
	f := m.flash
	if f == nil || m.sidebar || m.modal != "" || m.contextMenu != nil || m.editorDocument() == nil || m.editorDocument() != f.doc {
		return false
	}
	t := &m.tabs[m.activeTab]
	top, left, width, _ := m.textViewport()
	return f.doc.Text == f.text && f.doc.Cursor == f.cursor && f.doc.Anchor == f.anchor && top == f.top && left == f.left && width == f.width && m.contentHeight() == f.height && !t.vim.InsertMode && t.vim.VisualMode == f.visual && t.vim.VisualLine == f.linewise
}
func (m *Model) flashKey(msg tea.KeyPressMsg) tea.Cmd {
	if !m.flashValid() {
		m.cancelFlash()
		return nil
	}
	f := m.flash
	k := msg.String()
	switch {
	case matchesShortcut(k, dismissKey):
		m.cancelFlash()
		return nil
	case matchesShortcut(k, eraseCharacter):
		iter := graphemes.FromString(f.query)
		end := 0
		for iter.Next() {
			end = iter.Start()
		}
		f.query = f.query[:end]
		f.page = 0
		f.explicit = false
		m.rebuildFlash()
		return nil
	case matchesShortcut(k, searchKeys.NextField), matchesShortcut(k, searchKeys.PreviousField):
		if f.labels == "" {
			f.explicit = true
			m.labelFlash()
		} else if len(f.targets) > len(f.labels) {
			pages := (len(f.targets) + len(f.labels) - 1) / len(f.labels)
			delta := 1
			if matchesShortcut(k, searchKeys.PreviousField) {
				delta = -1
			}
			f.page = (f.page + delta + pages) % pages
			m.labelFlash()
		}
		m.flashRevision++
		return nil
	case matchesShortcut(k, pickerKeys.Accept):
		index := f.page * max(1, len(f.labels))
		if index < len(f.targets) {
			return m.finishFlash(f.targets[index].offset)
		}
		return nil
	}
	if msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModMeta) != 0 || msg.Text == "" {
		m.cancelFlash()
		return m.key(msg)
	}
	for _, target := range f.targets {
		if target.label != "" && target.label == msg.Text {
			return m.finishFlash(target.offset)
		}
	}
	return m.flashText(msg.Text)
}
func (m *Model) flashText(text string) tea.Cmd {
	if !m.flashValid() {
		m.cancelFlash()
		return nil
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return nil
	}
	f := m.flash
	if len(f.query)+len(text) > 1024 {
		return nil
	}
	f.query += text
	f.page = 0
	f.explicit = false
	m.rebuildFlash()
	return nil
}
func (m *Model) finishFlash(offset int) tea.Cmd {
	f := m.flash
	if !m.flashValid() {
		m.cancelFlash()
		return nil
	}
	m.cancelFlash()
	v := &m.tabs[m.activeTab].vim
	value := v.ApplyFlash(f.doc, offset, f.query, f.operator)
	m.ensureTextCursor()
	return m.storeVimRegister(value, f.register)
}
func (m *Model) rebuildFlash() {
	f := m.flash
	f.targets = nil
	if f.query != "" {
		if m.wrappedScreenMotion() != nil {
			m.collectWrappedFlash(f)
		} else {
			m.collectUnwrappedFlash(f)
		}
	}
	sort.SliceStable(f.targets, func(i, j int) bool {
		a, b := absOffset(f.targets[i].offset-f.cursor), absOffset(f.targets[j].offset-f.cursor)
		if a != b {
			return a < b
		}
		return f.targets[i].offset < f.targets[j].offset
	})
	m.labelFlash()
	m.flashRevision++
}

func (m *Model) collectUnwrappedFlash(f *flashState) {
	d := f.doc
	seen := map[int]bool{}
	var tableRows map[int]tablePadding
	if m.editing() {
		tableRows = m.tabs[m.activeTab].tableRows()
	}
	_, _, _, gutter := m.textViewport()
	right := f.left + max(1, f.width-gutter)
	for y := 0; y < m.contentHeight(); y++ {
		row := m.textRowAt(y)
		if row < 0 || row >= len(d.Lines()) || seen[row] {
			continue
		}
		seen[row] = true
		text := d.Lines()[row]
		type boundary struct{ bytes, runes, cells int }
		var boundaries []boundary
		iter := graphemes.FromString(text)
		runes, cells := 0, 0
		for iter.Next() {
			cells += tableRows[row][iter.Start()]
			boundaries = append(boundaries, boundary{iter.Start(), runes, cells})
			runes += utf8.RuneCountInString(iter.Value())
			cells += ansi.StringWidth(displayCluster(iter.Value(), cells))
		}
		boundaries = append(boundaries, boundary{len(text), runes, cells})
		for _, start := range boundaries[:len(boundaries)-1] {
			if start.cells < f.left || start.cells >= right || !strings.HasPrefix(text[start.bytes:], f.query) {
				continue
			}
			endByte := start.bytes + len(f.query)
			j := sort.Search(len(boundaries), func(n int) bool { return boundaries[n].bytes >= endByte })
			if j >= len(boundaries) || boundaries[j].bytes != endByte || boundaries[j].cells-tableRows[row][endByte] > right {
				continue
			}
			target := flashTarget{offset: d.LineOffset(row) + start.runes, end: d.LineOffset(row) + boundaries[j].runes}
			if j+1 < len(boundaries) {
				target.next = text[boundaries[j].bytes:boundaries[j+1].bytes]
			}
			f.targets = append(f.targets, target)
		}
	}
}

func (m *Model) collectWrappedFlash(f *flashState) {
	type visibleText struct{ line, start, end, column int }
	var visible visibleText
	lines := f.doc.Lines()
	t := &m.tabs[m.activeTab]
	top, _, width, gutter := m.textViewport()
	width = max(1, width-gutter)
	editing := m.editing()
	var sticky []int
	if editing {
		sticky = m.editorStickyRows()
	}
	queryRunes := utf8.RuneCountInString(f.query)
	collect := func() {
		if visible.start == visible.end {
			return
		}
		source := lines[visible.line]
		column := f.doc.LineOffset(visible.line) + visible.column
		iter := graphemes.FromString(source[visible.start:visible.end])
		for iter.Next() {
			byteAt := visible.start + iter.Start()
			if visible.end-byteAt >= len(f.query) && strings.HasPrefix(source[byteAt:], f.query) {
				end := graphemes.FromString(source[byteAt:])
				for end.Next() && end.End() <= len(f.query) {
					if end.End() == len(f.query) {
						target := flashTarget{offset: column, end: column + queryRunes}
						if end.Next() {
							target.next = end.Value()
						}
						f.targets = append(f.targets, target)
						break
					}
				}
			}
			column += utf8.RuneCountInString(iter.Value())
		}
	}
	for y := range m.contentHeight() {
		var line int
		var segment *editorWrapSegment
		if editing {
			row, image, index, _ := t.editorViewportRow(top, y, sticky)
			if image != nil || row >= len(lines) {
				continue
			}
			line, segment = row, t.editorSegmentAt(row, index)
		} else {
			var logical int
			logical, _, segment = m.diffPanePosition(top+y, m.diffLayout.split, 0)
			line = m.reviewLineAtDiffRow(logical)
			if line < 0 {
				continue
			}
		}
		part := visibleText{line: line, end: len(lines[line])}
		if segment != nil {
			if segment.cellEnd-segment.left > width {
				continue
			}
			part.start, part.end, part.column = segment.byteStart, segment.byteEnd, segment.columnStart
		}
		// A match can cross a soft break only if both sides are painted.
		if visible.line == part.line && visible.end == part.start {
			visible.end = part.end
			continue
		}
		collect()
		visible = part
	}
	collect()
}

func absOffset(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func (m *Model) labelFlash() {
	f := m.flash
	blocked := map[string]bool{}
	if !f.explicit {
		for _, target := range f.targets {
			blocked[target.next] = true
		}
	}
	f.labels = ""
	for _, label := range flashLabels {
		if !blocked[string(label)] {
			f.labels += string(label)
		}
	}
	f.marks = map[int]string{}
	f.matches = map[int]bool{}
	for i := range f.targets {
		target := &f.targets[i]
		target.label = ""
		if i >= f.page*len(f.labels) && i < (f.page+1)*len(f.labels) {
			target.label = string(f.labels[i-f.page*len(f.labels)])
			f.marks[target.offset] = target.label
		}
		for pos := target.offset; pos < target.end; {
			f.matches[pos] = true
			iter := graphemes.FromString(f.doc.Text[f.doc.ByteOffset(pos):])
			if !iter.Next() {
				break
			}
			pos += utf8.RuneCountInString(iter.Value())
		}
	}
}
func (m *Model) flashLabel() string {
	if !m.flashValid() {
		return ""
	}
	f := m.flash
	prefix := ""
	if f.operator != "" {
		prefix = f.operator + " "
	}
	return fmt.Sprintf("%sFLASH %s · %d", prefix, ansi.Truncate(f.query, 16, "…"), len(f.targets))
}
