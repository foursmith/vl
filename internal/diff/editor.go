package diff

import (
	"strings"

	"znkr.io/diff"
	"znkr.io/diff/textdiff"
)

// EditorMarks compares the cached HEAD text with the current editor buffer.
// A deletion is shown beside the following line, or the last line at EOF.
func EditorMarks(base, text string) []byte {
	if base == text {
		return nil
	}
	marks := make([]byte, strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1)
	for _, h := range textdiff.Hunks(base, text, diff.Context(0), textdiff.IndentHeuristic()) {
		if h.LineNoY == h.EndLineNoY {
			row := min(h.LineNoY, len(marks)-1)
			if marks[row] == 0 {
				marks[row] = '-'
			}
			continue
		}
		rows := marks[h.LineNoY:h.EndLineNoY]
		for i := range rows {
			if i < h.EndLineNoX-h.LineNoX {
				rows[i] = '~'
			} else {
				rows[i] = '+'
			}
		}
	}
	return marks
}
