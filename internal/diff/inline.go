package diff

import (
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Range holds half-open offsets. Display ranges use rune columns, while
// the diff engine compares UTF-16 code units like VS Code.
type Range struct{ Start, End int }

type viewPosition struct{ row, column int }

// Map each change once. The same endpoints determine both the inline
// spans on individual lines and the alignment of the two panes.
func (s viewSequence) highlight(out map[*Line][]Range, lines []*Line, span Range) (viewPosition, viewPosition) {
	start := s.position(span.Start, span.Start < span.End)
	end := s.position(span.End, false)
	from := start.column
	for row := start.row; row <= end.row && row < len(lines); row++ {
		until := s.lines[row].width
		if row == end.row {
			until = end.column
		}
		if from < until {
			line := lines[row]
			out[line] = append(out[line], Range{from, until})
		}
		from = 0
	}
	return start, end
}

func (s viewSequence) convertHighlights(out map[*Line][]Range, lines []*Line) {
	for row, line := range lines {
		text := line.Text[1:]
		if len(text) != s.lines[row].width && len(out[line]) > 0 {
			out[line] = graphemeRanges(text, out[line])
		}
	}
}

// Convert sorted UTF-16 spans in one pass. Even a change to part of a
// surrogate pair or a combining sequence must paint the entire glyph.
func graphemeRanges(text string, spans []Range) []Range {
	out := make([]Range, 0, len(spans))
	units, runes := 0, 0
	iter := graphemes.FromString(text)
	for len(spans) > 0 && iter.Next() {
		cluster := iter.Value()
		start := runes
		units += viewUTF16Length(cluster)
		runes += utf8.RuneCountInString(cluster)
		if units <= spans[0].Start {
			continue
		}
		if n := len(out); n > 0 && out[n-1].End == start {
			out[n-1].End = runes
		} else {
			out = append(out, Range{start, runes})
		}
		for len(spans) > 0 && spans[0].End <= units {
			spans = spans[1:]
		}
	}
	return out
}
