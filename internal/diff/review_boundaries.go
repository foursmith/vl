package diff

import "strings"

// ParseForView aligns equivalent blank lines around one-sided changes. The
// parsed lines serve both the review and partial staging, while Raw keeps the
// original Git patch.
func ParseForView(raw string) Patch {
	patch := Parse(raw)
	lines := patch.Lines
	for i := 0; i < len(lines); {
		kind, hunk := lines[i].Kind, lines[i].Hunk
		if kind != Added && kind != Deleted {
			i++
			continue
		}
		start := i
		for i < len(lines) && lines[i].Kind == kind && lines[i].Hunk == hunk {
			i++
		}
		i = max(i, alignReviewBoundary(lines, start, i))
	}
	return patch
}

func alignReviewBoundary(lines []Line, start, end int) int {
	hunk := lines[start].Hunk
	isContext := func(i int) bool {
		return lines[i].Kind == Context && lines[i].Hunk == hunk
	}
	if start == 0 || end == len(lines) || !isContext(start-1) || !isContext(end) {
		return end
	}
	const maxShift = 100
	bestStart, bestCost := start, reviewBoundaryCost(lines, start, end)
	// Prefer the earlier boundary when indentation scores are equal.
	for shift := 1; shift <= min(maxShift, start-1); shift++ {
		a, b := start-shift, end-shift
		if !isContext(a-1) || !sameReviewBlank(lines[a], lines[b]) {
			break
		}
		if cost := reviewBoundaryCost(lines, a, b); cost <= bestCost {
			bestStart, bestCost = a, cost
		}
	}
	for shift := 1; shift <= min(maxShift, len(lines)-end-1); shift++ {
		a, b := start+shift, end+shift
		if !isContext(b) || !sameReviewBlank(lines[a-1], lines[b-1]) {
			break
		}
		if cost := reviewBoundaryCost(lines, a, b); cost < bestCost {
			bestStart, bestCost = a, cost
		}
	}
	for start > bestStart {
		swapReviewBlank(&lines[start-1], &lines[end-1])
		start, end = start-1, end-1
	}
	for start < bestStart {
		swapReviewBlank(&lines[end], &lines[start])
		start, end = start+1, end+1
	}
	return end
}

func sameReviewBlank(a, b Line) bool {
	text := a.Text[1:]
	return !a.noNewline && !b.noNewline && text == b.Text[1:] && strings.TrimSpace(text) == ""
}

// Score indentation on both sides of the three boundaries. Each adjacent
// context line appears in the shorter side and in the longer side.
func reviewBoundaryCost(lines []Line, start, end int) int {
	indent := func(line Line) int {
		i := 1
		for i < len(line.Text) && (line.Text[i] == ' ' || line.Text[i] == '\t') {
			i++
		}
		return i - 1
	}
	return 2*(indent(lines[start-1])+indent(lines[end])) + indent(lines[start]) + indent(lines[end-1])
}

func swapReviewBlank(context, change *Line) {
	context.Kind, change.Kind = change.Kind, Context
	context.Text, change.Text = change.Text, context.Text
	if context.Kind == Added {
		context.Old, change.Old = change.Old, context.Old
	} else {
		context.New, change.New = change.New, context.New
	}
}
