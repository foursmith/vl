package diff

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
)

// ViewAlignmentRange is the exclusive end of one aligned display range on
// each side of a contiguous change. Its start is the preceding range's end.
type ViewAlignmentRange struct{ Left, Right int }

// View keeps the logical pairs used for selection and staging alongside
// the visual alignment and inline highlights for the same patch.
type View struct {
	Pairs  []Pair
	Blocks []ViewBlock
	Inline map[*Line][]Range
}

// A change block is identified by its first logical pair so it can move
// when the viewer folds context or hides headers.
type ViewBlock struct {
	First  Pair
	Ranges []ViewAlignmentRange
}

func (p Patch) View() View {
	v := newViewAligner()
	v.Pairs = p.pairs(true, v)
	return v.View
}

type viewAligner struct {
	View
	remaining int
}

func newViewAligner() *viewAligner { return &viewAligner{remaining: 8_000_000} }

// Align both sides at matching text within a change. The renderer pads
// the shorter side at the end of each range.
func (v *viewAligner) align(left, right []*Line) []ViewAlignmentRange {
	last := ViewAlignmentRange{len(left), len(right)}
	if v.remaining == 0 {
		return []ViewAlignmentRange{last}
	}
	a, b := newViewSequence(left), newViewSequence(right)
	if a.text == nil || b.text == nil {
		return []ViewAlignmentRange{last}
	}
	length := len(a.text) + len(b.text)
	v.remaining = max(0, v.remaining-length)

	var changes []viewChange
	if length < 500 {
		cost := len(a.text) * len(b.text)
		if cost > v.remaining {
			v.remaining = 0
			return []ViewAlignmentRange{last}
		}
		v.remaining -= cost
		changes = viewSmallChanges(a.text, b.text)
	} else {
		const maxBlockWork = 2_000_000
		budget := min(v.remaining, maxBlockWork)
		work := budget
		changes = viewLargeChanges(a.text, b.text, &work)
		v.remaining -= budget - work
	}
	if len(changes) == 0 {
		return []ViewAlignmentRange{last}
	}
	changes = normalizeViewChanges(a.text, b.text, changes)
	changes = extendViewWordChanges(a.text, b.text, changes)
	changes = joinBriefViewMatches(changes)
	changes = joinShortViewMatchesBetweenEdits(a, b, changes)
	if v.Inline == nil {
		v.Inline = make(map[*Line][]Range)
	}

	var ranges []ViewAlignmentRange
	previous := ViewAlignmentRange{}
	seenBoundary := false
	emit := func(a, b int) {
		if a < previous.Left || b < previous.Right || a > last.Left || b > last.Right {
			return
		}
		if seenBoundary && (a == previous.Left || b == previous.Right) {
			return
		}
		seenBoundary = true
		boundary := ViewAlignmentRange{a, b}
		if boundary != previous {
			ranges = append(ranges, boundary)
			previous = boundary
		}
	}
	for _, change := range changes {
		startA, endA := a.highlight(v.Inline, left, change.left)
		startB, endB := b.highlight(v.Inline, right, change.right)
		if startA.column > 0 && startB.column > 0 {
			emit(startA.row, startB.row)
		}
		if endA.row < len(left) && endA.column < a.lines[endA.row].width {
			emit(endA.row, endB.row)
		}
	}
	a.convertHighlights(v.Inline, left)
	b.convertHighlights(v.Inline, right)
	if previous != last {
		ranges = append(ranges, last)
	}
	return ranges
}

type viewLine struct{ start, leading, width int }
type viewSequence struct {
	text  []uint16
	lines []viewLine
}

func newViewSequence(lines []*Line) viewSequence {
	const maxBlockBytes = 64 << 10
	// Size the allocation before converting characters to UTF-16 to match the
	// line and column convention used by VS Code's diff engine.
	size := len(lines)
	for _, line := range lines {
		size += len(line.Text)
		if size > maxBlockBytes {
			return viewSequence{}
		}
	}
	seq := viewSequence{make([]uint16, 0, size), make([]viewLine, 0, len(lines)+1)}
	for i, line := range lines {
		text := line.Text[1:]
		left := strings.TrimLeftFunc(text, unicode.IsSpace)
		middle := strings.TrimRightFunc(left, unicode.IsSpace)
		seq.lines = append(seq.lines, viewLine{len(seq.text), viewUTF16Length(text[:len(text)-len(left)]), viewUTF16Length(text)})
		for _, r := range middle {
			seq.text = utf16.AppendRune(seq.text, r)
		}
		if i < len(lines)-1 || !line.noNewline {
			seq.text = append(seq.text, '\n')
		}
	}
	if !lines[len(lines)-1].noNewline {
		seq.lines = append(seq.lines, viewLine{start: len(seq.text)})
	}
	return seq
}

func viewUTF16Length(text string) int {
	length := 0
	for _, r := range text {
		length += utf16.RuneLen(r)
	}
	return length
}

func (s viewSequence) lineAt(offset int) int {
	return sort.Search(len(s.lines), func(i int) bool { return s.lines[i].start > offset }) - 1
}

func (s viewSequence) position(offset int, start bool) viewPosition {
	row := s.lineAt(offset)
	info := s.lines[row]
	column := offset - info.start
	if column != 0 || start {
		column += info.leading
	}
	return viewPosition{row, column}
}

type viewChange struct{ left, right Range }

// The small-block diff favors runs of consecutive equal characters. Keep the
// score and run length for just the current and previous rows of the matrix.
func viewSmallChanges(left, right []uint16) []viewChange {
	const (
		up = iota
		across
		diagonal
	)
	width := len(right) + 1
	steps := make([]uint8, (len(left)+1)*width)
	previous, current := make([]int, width), make([]int, width)
	previousRun, currentRun := make([]int, width), make([]int, width)
	for i, a := range left {
		for j, b := range right {
			index := (i+1)*width + j + 1
			var run int
			score, step := previous[j+1], uint8(up)
			if current[j] > score {
				score, step = current[j], across
			}
			if a == b && previous[j]+previousRun[j]+1 >= score {
				score, step, run = previous[j]+previousRun[j]+1, diagonal, previousRun[j]+1
			}
			steps[index], current[j+1], currentRun[j+1] = step, score, run
		}
		previous, current = current, previous
		previousRun, currentRun = currentRun, previousRun
	}
	var changes []viewChange
	x, y := len(left), len(right)
	endX, endY := x, y
	for x > 0 && y > 0 {
		switch steps[x*width+y] {
		case diagonal:
			changes = appendViewChange(changes, x, endX, y, endY)
			x, y = x-1, y-1
			endX, endY = x, y
		case up:
			x--
		case across:
			y--
		}
	}
	changes = appendViewChange(changes, 0, endX, 0, endY)
	slices.Reverse(changes)
	return changes
}

// Use a bounded Myers frontier for longer blocks. Each frontier entry points
// to the last matching run so reconstruction doesn't require a full matrix.
func viewLargeChanges(left, right []uint16, work *int) []viewChange {
	type endpoint struct{ x, match int }
	type matchingRun struct {
		previous     int
		startX, endX int
		startY, endY int
	}
	// Reaching distance d consumes at least 1 + 2 + ... + d entries.
	// Size the frontier from the work budget so a long insertion can still
	// align with the surrounding edits.
	distanceLimit := min(len(left)+len(right), int(math.Sqrt(2*float64(*work))))
	center := distanceLimit + 1
	frontier := make([]endpoint, 2*center+1)
	for i := range frontier {
		frontier[i] = endpoint{-1, -1}
	}
	frontier[center+1] = endpoint{0, -1}
	var matches []matchingRun
	for distance := 0; distance <= distanceLimit && *work > 0; distance++ {
		for k := -distance; k <= distance && *work > 0; k += 2 {
			i := center + k
			top, side := frontier[i+1], frontier[i-1]
			if side.x >= 0 {
				side.x++
			}
			if side.x > len(left) {
				side.x = -1
			}
			if top.x-k > len(right) {
				top.x = -1
			}
			start := side
			if top.x >= side.x {
				start = top
			}
			x, y := start.x, start.x-k
			*work--
			if x < 0 || y < 0 || x > len(left) || y > len(right) {
				frontier[i] = endpoint{-1, -1}
				continue
			}
			startX, startY := x, y
			for x < len(left) && y < len(right) && *work > 0 && left[x] == right[y] {
				x, y = x+1, y+1
				*work--
			}
			if x > startX {
				matches = append(matches, matchingRun{start.match, startX, x, startY, y})
				start.match = len(matches) - 1
			}
			frontier[i] = endpoint{x, start.match}
			if x == len(left) && y == len(right) {
				var changes []viewChange
				for match := start.match; match >= 0; {
					run := matches[match]
					changes = appendViewChange(changes, run.endX, x, run.endY, y)
					x, y, match = run.startX, run.startY, run.previous
				}
				changes = appendViewChange(changes, 0, x, 0, y)
				slices.Reverse(changes)
				return changes
			}
		}
	}
	return nil
}

func appendViewChange(changes []viewChange, x, endX, y, endY int) []viewChange {
	if x < endX || y < endY {
		return append(changes, viewChange{Range{x, endX}, Range{y, endY}})
	}
	return changes
}

func (c viewChange) oneSided() bool {
	return c.left.Start == c.left.End || c.right.Start == c.right.End
}

func (c viewChange) shifted(delta int) viewChange {
	return viewChange{
		Range{c.left.Start + delta, c.left.End + delta},
		Range{c.right.Start + delta, c.right.End + delta},
	}
}

// Moving a pure insertion or deletion through equal text can join neighboring
// changes or put an entire inserted line before the corresponding old line.
func normalizeViewChanges(left, right []uint16, changes []viewChange) []viewChange {
	canShift := func(c viewChange, delta int) bool {
		return left[c.left.Start+delta] == left[c.left.End+delta] &&
			right[c.right.Start+delta] == right[c.right.End+delta]
	}
	for range 2 {
		joined := changes[:0]
		for _, cur := range changes {
			if len(joined) > 0 && cur.oneSided() {
				prev := &joined[len(joined)-1]
				for cur.left.Start > prev.left.End && canShift(cur, -1) {
					cur = cur.shifted(-1)
				}
				if cur.left.Start == prev.left.End {
					prev.left.End, prev.right.End = cur.left.End, cur.right.End
					continue
				}
			}
			joined = append(joined, cur)
		}
		changes = joined

		joined = changes[:0]
		for i, cur := range changes {
			if i+1 < len(changes) && cur.oneSided() {
				next := &changes[i+1]
				for cur.left.End < next.left.Start && canShift(cur, 0) {
					cur = cur.shifted(1)
				}
				if cur.left.End == next.left.Start {
					next.left.Start, next.right.Start = cur.left.Start, cur.right.Start
					continue
				}
			}
			joined = append(joined, cur)
		}
		changes = joined
	}
	for i, cur := range changes {
		if !cur.oneSided() {
			continue
		}
		low, high := -cur.left.Start, min(len(left)-cur.left.End, len(right)-cur.right.End)
		if i > 0 {
			low = changes[i-1].left.End - cur.left.Start + 1
		}
		if i+1 < len(changes) {
			high = changes[i+1].left.Start - cur.left.End - 1
		}
		const maxShift = 100
		before, after := 0, 0
		for offset := max(low, -maxShift); before-1 >= offset && canShift(cur, before-1); {
			before--
		}
		for limit := min(high, maxShift); after < limit && canShift(cur, after); {
			after++
		}
		best, score := cur, -1
		for shift := before; shift <= after; shift++ {
			candidate := cur.shifted(shift)
			rank := viewBoundaryScore(left, candidate.left.Start) + viewBoundaryScore(right, candidate.right.Start)
			if cur.left.Start == cur.left.End {
				rank += viewBoundaryScore(right, candidate.right.End)
			} else {
				rank += viewBoundaryScore(left, candidate.left.End)
			}
			if rank > score {
				best, score = candidate, rank
			}
		}
		changes[i] = best
	}
	return changes
}

func viewBoundaryScore(text []uint16, offset int) int {
	const (
		startEnd = iota
		lineBreak
		lowercase
		uppercase
		number
		separator
		space
		other
	)
	category := func(i int) int {
		if i < 0 || i >= len(text) {
			return startEnd
		}
		switch ch := text[i]; {
		case ch == '\n':
			return lineBreak
		case ch >= 'a' && ch <= 'z':
			return lowercase
		case ch >= 'A' && ch <= 'Z':
			return uppercase
		case ch >= '0' && ch <= '9':
			return number
		case ch == ',' || ch == ';':
			return separator
		case unicode.IsSpace(rune(ch)):
			return space
		default:
			return other
		}
	}
	prev, next := category(offset-1), category(offset)
	if prev == lineBreak {
		return 150
	}
	scores := [...]int{startEnd: 10, lineBreak: 10, separator: 30, space: 3, other: 2}
	score := scores[prev] + scores[next]
	if prev != next {
		score += 10
		if prev == lowercase && next == uppercase {
			score++
		}
	}
	return score
}

// A few shared characters inside substantially changed words don't anchor
// the surrounding code. Measure the equal runs touching both words before
// extending the change over the whole words.
func extendViewWordChanges(left, right []uint16, changes []viewChange) []viewChange {
	var matches []viewChange
	x, y := 0, 0
	for _, change := range changes {
		matches = appendViewChange(matches, x, change.left.Start, y, change.right.Start)
		x, y = change.left.End, change.right.End
	}
	matches = appendViewChange(matches, x, len(left), y, len(right))

	var words []viewChange
	limitX, limitY := 0, 0
	for i, match := range matches {
		for _, offset := range []int{0, match.left.End - match.left.Start - 1} {
			x, y := match.left.Start+offset, match.right.Start+offset
			if x < limitX || y < limitY {
				continue
			}
			before, after := viewWordAt(left, x), viewWordAt(right, y)
			if before.Start == before.End || after.Start == after.End {
				continue
			}
			count := func(word, matched Range) int {
				return max(0, min(word.End, matched.End)-max(word.Start, matched.Start))
			}
			equal := count(before, match.left) + count(after, match.right)
			spanX, spanY := before, after
			for _, next := range matches[i+1:] {
				if next.left.Start >= before.End && next.right.Start >= after.End {
					break
				}
				if next.left.Start >= spanX.End {
					spanX = viewWordAt(left, next.left.Start)
				}
				if next.right.Start >= spanY.End {
					spanY = viewWordAt(right, next.right.Start)
				}
				if spanX.Start == spanX.End || spanY.Start == spanY.End {
					break
				}
				equal += count(spanX, next.left) + count(spanY, next.right)
				before.End, after.End = max(before.End, spanX.End), max(after.End, spanY.End)
			}
			if equal*3 < 2*(before.End-before.Start+after.End-after.Start) {
				words = append(words, viewChange{before, after})
			}
			limitX, limitY = before.End, after.End
		}
	}
	if len(words) == 0 {
		return changes
	}
	combined := append(changes, words...)
	slices.SortStableFunc(combined, func(a, b viewChange) int { return a.left.Start - b.left.Start })
	merged := combined[:1]
	for _, next := range combined[1:] {
		prev := &merged[len(merged)-1]
		if next.left.Start <= prev.left.End {
			prev.left.End = max(prev.left.End, next.left.End)
			prev.right.Start = min(prev.right.Start, next.right.Start)
			prev.right.End = max(prev.right.End, next.right.End)
		} else {
			merged = append(merged, next)
		}
	}
	return merged
}

func viewWordAt(text []uint16, offset int) Range {
	word := func(c uint16) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	if offset < 0 || offset >= len(text) || !word(text[offset]) {
		return Range{}
	}
	start, end := offset, offset+1
	for start > 0 && word(text[start-1]) {
		start--
	}
	for end < len(text) && word(text[end]) {
		end++
	}
	return Range{start, end}
}

func joinBriefViewMatches(changes []viewChange) []viewChange {
	joined := changes[:1]
	for _, next := range changes[1:] {
		last := &joined[len(joined)-1]
		if next.left.Start-last.left.End <= 2 || next.right.Start-last.right.End <= 2 {
			last.left.End, last.right.End = next.left.End, next.right.End
		} else {
			joined = append(joined, next)
		}
	}
	return joined
}

// Tiny equal islands between substantial edits should not create alignment
// boundaries. The line count contributes to the size of a multi-line change.
func joinShortViewMatchesBetweenEdits(left, right viewSequence, changes []viewChange) []viewChange {
	lineSpan := func(seq viewSequence, r Range) int {
		return seq.lineAt(r.End) - seq.lineAt(r.Start)
	}
	const maxSize = 130
	strength := func(change viewChange) float64 {
		size := func(seq viewSequence, r Range) float64 {
			return float64(min(maxSize, lineSpan(seq, r)*40+r.End-r.Start))
		}
		return math.Pow(math.Pow(size(left, change.left), 1.5)+math.Pow(size(right, change.right), 1.5), 1.5)
	}
	threshold := math.Pow(maxSize, 2.25) * 1.3
	for range 11 {
		joined := changes[:1]
		for _, next := range changes[1:] {
			prev := &joined[len(joined)-1]
			gap := Range{prev.left.End, next.left.Start}
			if gap.End-gap.Start <= 500 && lineSpan(left, gap) <= 5 {
				content := trimViewSpace(left.text[gap.Start:gap.End])
				if len(content) <= 20 && !slices.Contains(content, '\n') && !slices.Contains(content, '\r') &&
					strength(*prev)+strength(next) > threshold {
					prev.left.End, prev.right.End = next.left.End, next.right.End
					continue
				}
			}
			joined = append(joined, next)
		}
		if len(changes) == len(joined) {
			break
		}
		changes = joined
	}

	// The remaining start or end of a heavily edited line can also be too
	// short to preserve as an independent match.
	joined := changes[:0]
	for i, cur := range changes {
		if cur.left.End-cur.left.Start+cur.right.End-cur.right.Start > 100 {
			firstLine := left.lineAt(cur.left.Start)
			nextLine := sort.Search(len(left.lines), func(i int) bool { return left.lines[i].start >= cur.left.End })
			fullStart, fullEnd := left.lines[firstLine].start, len(left.text)
			if nextLine < len(left.lines) {
				fullEnd = left.lines[nextLine].start
			}
			if prefix := left.text[fullStart:cur.left.Start]; len(prefix) > 0 && len(trimViewSpace(prefix)) <= 3 {
				delta := min(len(prefix), cur.left.Start, cur.right.Start)
				if len(joined) > 0 {
					prev := joined[len(joined)-1]
					delta = min(delta, cur.left.Start-prev.left.End, cur.right.Start-prev.right.End)
				}
				cur.left.Start, cur.right.Start = cur.left.Start-delta, cur.right.Start-delta
			}
			if suffix := left.text[cur.left.End:fullEnd]; len(suffix) > 0 && len(trimViewSpace(suffix)) <= 3 {
				delta := min(len(suffix), len(left.text)-cur.left.End, len(right.text)-cur.right.End)
				if i+1 < len(changes) {
					next := changes[i+1]
					delta = min(delta, next.left.Start-cur.left.End, next.right.Start-cur.right.End)
				}
				cur.left.End, cur.right.End = cur.left.End+delta, cur.right.End+delta
			}
		}
		if len(joined) > 0 {
			prev := &joined[len(joined)-1]
			if cur.left.Start == prev.left.End && cur.right.Start == prev.right.End {
				prev.left.End, prev.right.End = cur.left.End, cur.right.End
				continue
			}
		}
		joined = append(joined, cur)
	}
	return joined
}

func trimViewSpace(chars []uint16) []uint16 {
	for len(chars) > 0 && unicode.IsSpace(rune(chars[0])) {
		chars = chars[1:]
	}
	for len(chars) > 0 && unicode.IsSpace(rune(chars[len(chars)-1])) {
		chars = chars[:len(chars)-1]
	}
	return chars
}
