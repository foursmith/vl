package editor

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// A View owns one cursor and selection. Its document can be shared by any
// number of views, including views outside the currently visible groups.
type View struct {
	*Document
	Cursor, Anchor int
	selectionKind  uint8
}

func NewView(text string) *View {
	return (&Document{Buffer: Buffer{Text: text}}).NewView()
}

func (d *Document) NewView() *View { return &View{Document: d, Anchor: -1} }

func (v *View) Clone() *View {
	clone := *v
	return &clone
}

// TextEdit replaces [Start, End) in the original text, in UTF-8 bytes.
type TextEdit struct {
	Start, End int
	Text       string
}

// TextChange describes one or more edits in application order. Each span uses
// the coordinates immediately before that edit. Undo walks the same spans in
// reverse, even for insertions into runs of identical text.
type TextChange struct {
	spans   []editSpan
	reverse bool
}

type editSpan struct {
	start, end, nextEnd textPosition
}

type textPosition struct {
	bytes, runes, lines int
}

func (p textPosition) after(text string) textPosition {
	return textPosition{p.bytes + len(text), p.runes + utf8.RuneCountInString(text), p.lines + strings.Count(text, "\n")}
}

func (c TextChange) span(i int) editSpan {
	if !c.reverse {
		return c.spans[i]
	}
	s := c.spans[len(c.spans)-1-i]
	return editSpan{s.start, s.nextEnd, s.end}
}

func track(offset, start, end, nextEnd int) int {
	if offset <= start {
		return offset
	}
	return nextEnd + max(0, offset-end)
}

// TrackLine keeps a viewport anchored to the same line after changes above it.
func (c TextChange) TrackLine(line int) int {
	for i := range c.spans {
		s := c.span(i)
		line = track(line, s.start.lines, s.end.lines, s.nextEnd.lines)
	}
	return line
}

// TrackEdit maps a sibling view's selection into the new text. Snap only after
// all the edits have been applied, when the final grapheme boundaries exist.
func (v *View) TrackEdit(c TextChange) {
	for i := range c.spans {
		s := c.span(i)
		v.Cursor = track(v.Cursor, s.start.runes, s.end.runes, s.nextEnd.runes)
		v.Anchor = track(v.Anchor, s.start.runes, s.end.runes, s.nextEnd.runes)
	}
	v.Cursor = v.snap(v.Cursor, false)
	if v.Anchor >= 0 {
		v.Anchor = v.snap(v.Anchor, false)
	}
}

func (v *View) notify(c TextChange) {
	if v.OnChange != nil {
		v.OnChange(v, c)
	}
}

// Locate the first edit from the existing line index when available. Later
// edits advance through the intervening text once, even on very long lines.
func (v *View) textChange(edits []TextEdit) TextChange {
	var pos textPosition
	prev := 0
	if len(edits) > 0 && v.lines != nil && v.indexedText == v.Text {
		line := sort.Search(len(v.byteOffsets), func(i int) bool { return v.byteOffsets[i] > edits[0].Start }) - 1
		prev = v.byteOffsets[line]
		pos = textPosition{prev, v.lineOffsets[line], line}
		if v.plainASCII[line] {
			pos.runes += edits[0].Start - prev
			prev, pos.bytes = edits[0].Start, edits[0].Start
		}
	}
	spans := make([]editSpan, 0, len(edits))
	for _, edit := range edits {
		old := v.Text[edit.Start:edit.End]
		if old == edit.Text {
			continue
		}
		start := pos.after(v.Text[prev:edit.Start])
		pos = start.after(edit.Text)
		spans = append(spans, editSpan{start, start.after(old), pos})
		prev = edit.End
	}
	return TextChange{spans: spans}
}

// WorkspaceText previews sorted, non-overlapping edits against the current text.
func (v *View) WorkspaceText(edits []TextEdit) string {
	if len(edits) == 0 {
		return v.Text
	}
	if len(edits) == 1 {
		e := edits[0]
		return v.Text[:e.Start] + e.Text + v.Text[e.End:]
	}
	size := len(v.Text)
	for _, e := range edits {
		size += len(e.Text) - (e.End - e.Start)
	}
	var b strings.Builder
	b.Grow(size)
	prev := 0
	for _, e := range edits {
		b.WriteString(v.Text[prev:e.Start])
		b.WriteString(e.Text)
		prev = e.End
	}
	b.WriteString(v.Text[prev:])
	return b.String()
}

// ReplaceAll applies ordered, non-overlapping edits as a single undo step.
// The originating command positions its own cursor after the replacement.
func (v *View) ReplaceAll(edits []TextEdit) {
	if v.ReadOnly {
		return
	}
	text := v.WorkspaceText(edits)
	if text == v.Text {
		return
	}
	change := v.textChange(edits)
	v.record(change)
	v.Text = text
	v.notify(change)
}

func (v *View) ReplaceBytes(start, end int, text string) {
	v.ReplaceAll([]TextEdit{{start, end, text}})
}

// Edit replaces the entire buffer in one step.
func (v *View) Edit(text string) { v.ReplaceBytes(0, len(v.Text), text) }
