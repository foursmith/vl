package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/diff"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
	"github.com/foursmith/vl/internal/highlight"
	"github.com/foursmith/vl/internal/theme"
)

type diffState struct {
	review           *editor.View
	reviewRows       []int
	reviewLine       map[*diff.Line]int
	patch            diff.Patch
	diffPath         string
	diffOriginal     string
	diffRepository   string
	diffChange       *gitservice.Change
	diffStaged       bool
	followIndex      bool
	diffHunk         int
	diffRowHunks     []int
	diffRows         []diff.Pair
	diffGutter       int
	diffLeft         int
	diffWidth        int
	diffLayout       diffLayoutKey
	diffScreenLayout *diffScreenLayout
	patchMetrics     diffPatchMetrics
	diffSelection    diffSelection
	diffLoading      bool
	diffStale        bool
	diffCancel       context.CancelFunc
	diffSyntaxCancel context.CancelFunc
	diffSyntax       map[*diff.Line][]highlight.Span
	diffOpen         bool
	diffCommit       string
	diffPR           gitservice.PullRequest
	diffPRVersion    string
	diffSeq          int
	viewport         viewport.Model
	read             func(context.Context) (string, error)
	images           *diffImages
	contextSource    []string
	contextFolds     []diffFold

	waitingForSnapshot bool
	afterDiscovery     func() tea.Cmd
}

func newDiffState() *diffState {
	view := viewport.New()
	view.KeyMap = viewport.KeyMap{} // Text navigation belongs to the shared editor.
	return &diffState{viewport: view, diffHunk: -1}
}

func (m *Model) splitDiff() bool {
	return m.split && m.mainWidth() >= 68 && !m.patch.NewFile && !m.patch.DeletedFile
}

func (m *Model) setDiffScrollRows() {
	rows := m.diffScreenCount()
	if rows > 0 {
		height := m.viewport.Height()
		rows += height - height/2 - 1
	}
	// The viewport tracks scroll geometry, including the blank space below the last row.
	m.viewport.SetContentLines(make([]string, rows))
}

func (d *diffState) clearSyntax() {
	if d.diffSyntaxCancel != nil {
		d.diffSyntaxCancel()
		d.diffSyntaxCancel = nil
	}
	d.diffSyntax = nil
}

func (d *diffState) clearContent() {
	d.clearSyntax()
	d.patchMetrics = diffPatchMetrics{}
	d.patch = diff.Patch{}
	d.contextSource, d.contextFolds = nil, nil
	d.images = nil
	d.diffRows, d.diffRowHunks = nil, nil
	d.diffLayout = diffLayoutKey{}
	d.diffScreenLayout = nil
	d.diffSelection = diffSelection{}
	d.review = nil
	d.reviewRows = nil
	d.reviewLine = nil
	d.diffLeft, d.diffWidth = 0, 0
	d.diffHunk = -1
	d.viewport.SetContent("")
	d.viewport.GotoTop()
}

func (d *diffState) cancelLoad() {
	d.diffSeq++
	if d.diffCancel != nil {
		d.diffCancel()
		d.diffCancel = nil
	}
	d.diffLoading = false
}

func (d *diffState) close() {
	d.diffOpen = false
	d.cancelLoad()
	d.read = nil
	d.afterDiscovery = nil
	d.clearContent()
}

// A tab identity includes the review source: a document, worktree diff,
// index diff and commit diff of the same path are distinct tabs.
type diffTarget struct {
	path, repository, commit string
	staged                   bool
	preview                  bool
	change                   *gitservice.Change
	pr                       gitservice.PullRequest
	prVersion                string
}

type diffIdentity struct {
	path, repository, commit, pr string
	staged                       bool
}

func (d *diffState) identity() diffIdentity {
	return diffIdentity{d.diffPath, d.diffRepository, d.diffCommit, d.diffPR.URL, d.diffStaged}
}

func (d *diffState) matches(target diffTarget) bool {
	return d.identity() == (diffIdentity{target.path, target.repository, target.commit, target.pr.URL, target.staged})
}

func (m *Model) requestDiff(target diffTarget, read func(context.Context) (string, error)) tea.Cmd {
	d := m.openDiffTab(target)
	// Update refreshes an outdated Changes diff after selection.
	if d.diffChange != nil && (d.diffStale || d.diffLoading || d.patch.Raw != "") {
		return nil
	}
	d.read = read
	return m.loadDiff(d, true)
}

func (m *Model) openDiffTab(target diffTarget) *diffState {
	index, d := m.prepareDiffTab(m.editorGroup, target)
	m.selectTab(index)
	return d
}

func (m *Model) prepareDiffTab(group *editorGroup, target diffTarget) (int, *diffState) {
	index := -1
	for i, t := range group.tabs {
		if t.diff != nil && t.diff.matches(target) {
			index = i
			break
		}
	}
	var d *diffState
	if index < 0 {
		d = newDiffState()
		d.diffOpen = true
		d.diffPath, d.diffRepository, d.diffCommit = target.path, target.repository, target.commit
		d.diffStaged = target.staged
	} else {
		d = group.tabs[index].diff
		if !target.preview {
			group.tabs[index].preview = false
		}
	}
	d.diffPR, d.diffPRVersion = target.pr, target.prVersion
	d.diffChange = target.change
	if target.change != nil {
		d.diffOriginal = target.change.Original
	}
	// Commit metadata must not enable worktree staging or editing actions.
	if target.commit != "" || target.pr.Number != 0 {
		d.diffChange = nil
	}
	if index < 0 {
		index = m.insertTab(group, tab{diff: d, preview: target.preview})
	}
	return index, d
}

func (m *Model) loadDiff(d *diffState, reset bool) tea.Cmd {
	read := d.read
	return m.loadVersionedDiff(d, reset, func(ctx context.Context) (string, string, error) {
		raw, err := read(ctx)
		return raw, "", err
	})
}

func (m *Model) loadVersionedDiff(d *diffState, reset bool, read func(context.Context) (string, string, error)) tea.Cmd {
	d.cancelLoad()
	ctx, cancel := context.WithCancel(m.ctx)
	d.diffCancel = cancel
	d.diffLoading = true
	d.diffStale = false
	if reset {
		m.setDiffImages(d, nil)
		d.clearContent()
	}
	seq := d.diffSeq
	imageRead := m.diffImageReader(d)
	workspace, repository := m.repo, d.diffRepository
	readContext := d.diffPath != "" && d.diffPR.Number == 0
	previousRaw := d.patch.Raw
	return func() tea.Msg {
		defer cancel()
		raw, version, err := read(ctx)
		msg := diffMsg{target: d, seq: seq, raw: raw, prVersion: version, err: err}
		if err == nil && raw != "" && imageRead != nil {
			msg.images = imageRead(ctx)
		} else if err == nil && readContext && raw != previousRaw {
			msg.oldSource = readDiffContext(ctx, workspace, repository, raw)
		}
		return msg
	}
}

func (m *Model) diffTab(d *diffState) (*editorGroup, int) {
	for g := range m.allGroups {
		for i := range g.tabs {
			if g.tabs[i].diff == d {
				return g, i
			}
		}
	}
	return nil, -1
}

func (m *Model) finishDiff(msg diffMsg) tea.Cmd {
	d := msg.target
	if d == nil || !d.diffOpen || msg.seq != d.diffSeq {
		return nil
	}
	d.diffLoading = false
	if d.diffStale {
		return nil
	}
	if d.diffPR.Number != 0 {
		d.read = nil
	}
	if msg.err != nil {
		m.notice = m.tr(msg.err.Error())
		return nil
	}
	if msg.prVersion != "" {
		d.diffPRVersion = msg.prVersion
	}
	followIndex := d.followIndex
	d.followIndex = false
	g, index := m.diffTab(d)
	if g == nil {
		return nil
	}
	if msg.raw == "" {
		if followIndex && canFollowIndex(d) {
			m.followIndexDiff(g, index)
		} else {
			m.removeGroupTab(g, index)
		}
		return nil
	}
	// Keep asynchronous results local to the originating tab, even if
	// the user switched groups or selected another tab during the read.
	p := *m.forGroup(g)
	p.diffState = d
	m = &p
	m.setDiffImages(d, msg.images)
	if msg.raw != d.patch.Raw {
		d.patch = diff.ParseForView(msg.raw)
		d.initContextFolds(msg.oldSource)
		d.diffLayout = diffLayoutKey{}
		if len(d.patch.Hunks) > 0 {
			d.diffHunk = min(max(0, d.diffHunk), len(d.patch.Hunks)-1)
		} else {
			d.diffHunk = -1
		}
		d.diffSyntax = nil
	}
	m.renderDiff()
	if d.diffSyntax == nil {
		return m.highlightDiff()
	}
	return nil
}

type diffSyntaxMsg struct {
	target *diffState
	seq    int
	raw    string
	ctx    context.Context
	spans  map[*diff.Line][]highlight.Span
}

type diffRange struct{ start, end int }

type diffPatchMetrics struct {
	diff.View
	first          *diff.Line
	width, largest int
}

// The patch owns the lines referenced by pairs and emphasis. Window width
// and expanded context affect the viewport but leave these results intact.
func (d *diffState) measurePatch() diffPatchMetrics {
	if len(d.patch.Lines) == 0 {
		d.patchMetrics = diffPatchMetrics{}
		return d.patchMetrics
	}
	first := &d.patch.Lines[0]
	if d.patchMetrics.first == first {
		return d.patchMetrics
	}
	metrics := diffPatchMetrics{first: first, largest: 1}
	for _, line := range d.patch.Lines {
		metrics.largest = max(metrics.largest, line.Old, line.New)
		if line.Kind == diff.Added || line.Kind == diff.Deleted || line.Kind == diff.Context {
			metrics.width = max(metrics.width, ansi.StringWidth(expandTabs(line.Text[1:])))
		}
	}
	metrics.View = d.patch.View()
	d.patchMetrics = metrics
	return metrics
}

func (m *Model) highlightDiff() tea.Cmd {
	if m.images != nil {
		return nil
	}
	m.diffState.clearSyntax()
	if m.patch.Raw == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.diffSyntaxCancel = cancel
	target := m.diffState
	patch, path, seq := m.patch, m.diffPath, m.diffSeq
	var language highlight.LanguageInfo
	for _, t := range m.tabs {
		if t.diff == target {
			language = t.syntax
			break
		}
	}
	colors := m.colorTheme
	contextLines := m.contextSource
	var expanded [][]diff.Line
	for _, fold := range m.contextFolds {
		if fold.lines != nil {
			expanded = append(expanded, fold.lines)
		}
	}
	return func() tea.Msg {
		spans := diffSpans(ctx, patch, path, colors, language)
		if len(expanded) > 0 && spans != nil && ctx.Err() == nil {
			if language.ID == "" {
				language = highlight.Language(path)
			}
			source := strings.Join(contextLines, "\n")
			contextSpans := new(highlight.Session).Lines(ctx, language, source, colors)
			for _, lines := range expanded {
				for i := range lines {
					if line := &lines[i]; line.Old <= len(contextSpans) {
						spans[line] = contextSpans[line.Old-1]
					}
				}
			}
		}
		return diffSyntaxMsg{target: target, seq: seq, raw: patch.Raw, ctx: ctx, spans: spans}
	}
}

// Tokenize each side separately so removed code cannot change the new side's
// string/comment state. Bound all syntax work by the editor's byte budget.
func diffSpans(ctx context.Context, patch diff.Patch, path string, colors *theme.Theme, language highlight.LanguageInfo) map[*diff.Line][]highlight.Span {
	if len(patch.Raw) > highlight.MaxBytes || ctx.Err() != nil {
		return nil
	}
	result := make(map[*diff.Line][]highlight.Span)
	if language.ID != "" && language.Scope == "" {
		return result
	}
	// One session shares exact line/start-state tokens across the two sides.
	// Each call still starts lexical state at the beginning of its own text.
	var syntax highlight.Session
	var old, added []*diff.Line
	flush := func() {
		if len(old) == 0 && len(added) == 0 {
			return
		}
		sides := [2][]*diff.Line{old, added}
		old, added = nil, nil
		selected := language
		if selected.ID == "" {
			selected = highlight.Language(path)
		}
		if selected.Scope == "" {
			return
		}
		for _, side := range sides {
			if len(side) == 0 {
				continue
			}
			var source strings.Builder
			for _, line := range side {
				source.WriteString(line.Text[1:])
				source.WriteByte('\n')
			}
			spans := syntax.Lines(ctx, selected, source.String(), colors)
			for i, line := range side {
				if i < len(spans) {
					result[line] = spans[i]
				}
			}
		}
	}
	for i := range patch.Lines {
		if ctx.Err() != nil {
			return nil
		}
		line := &patch.Lines[i]
		switch line.Kind {
		case diff.Header:
			if strings.HasPrefix(line.Text, "diff --git ") {
				flush()
			}
			if strings.HasPrefix(line.Text, "+++ b/") {
				path = strings.TrimPrefix(line.Text, "+++ b/")
			}
			if strings.HasPrefix(line.Text, "--- a/") {
				path = strings.TrimPrefix(line.Text, "--- a/")
			}
		case diff.HunkHeader:
			// Hunks omit source between them; don't leak lexical state across that gap.
			flush()
		case diff.Context:
			old = append(old, line)
			added = append(added, line)
		case diff.Deleted:
			old = append(old, line)
		case diff.Added:
			added = append(added, line)
		}
	}
	flush()
	return result
}

const diffSeparatorWidth = 3

func (m *Model) diffPane(right bool) (start, width int) {
	w := m.mainWidth()
	if !m.diffLayout.split {
		return 0, w
	}
	left := (w - diffSeparatorWidth) / 2
	if right {
		start = left + diffSeparatorWidth
		return start, w - start
	}
	return 0, left
}

func (m *Model) diffView() []string {
	if m.images != nil {
		return m.diffImageLines()
	}
	var lines []string
	w := m.mainWidth()
	_, left := m.diffPane(false)
	_, right := m.diffPane(true)
	separator := row(" │ ", diffSeparatorWidth, m.colors.Border, m.colors.Background)
	for y := m.viewport.YOffset(); y < min(m.diffScreenCount(), m.viewport.YOffset()+m.contentHeight()); y++ {
		leftRow, _, leftSegment := m.diffPanePosition(y, false, 0)
		leftLine := m.selectionLine(leftRow, false)
		if !m.diffLayout.split || fullWidthDiffRow(leftLine) {
			lines = append(lines, m.diffRow(leftLine, w, false, m.diffSelectedRange(leftRow, false), leftSegment))
		} else {
			rightRow, _, rightSegment := m.diffPanePosition(y, true, 0)
			leftText := m.diffRow(leftLine, left, false, m.diffSelectedRange(leftRow, false), leftSegment)
			rightText := m.diffRow(m.selectionLine(rightRow, true), right, true, m.diffSelectedRange(rightRow, true), rightSegment)
			lines = append(lines, leftText+separator+rightText)
		}
	}
	return lines
}

func fullWidthDiffRow(line *diff.Line) bool {
	return line != nil && (line.Kind == diff.Header || line.Kind == diff.Fold)
}

func (m *Model) diffRow(line *diff.Line, width int, right bool, selected diffRange, segment *editorWrapSegment) string {
	gutter := min(width, max(6, m.diffGutter))
	if line == nil {
		return row("", gutter, m.colors.LineNumber, m.colors.Background) + row(strings.Repeat("╱", max(0, width-gutter)), width-gutter, m.colors.DiffPlaceholder, m.colors.Background)
	}
	fg, bg := m.colors.Foreground, m.colors.Background
	text := ""
	switch line.Kind {
	case diff.Header:
		text = safe(line.Text)
		fg = m.colors.Muted
		if m.diffPath != "" && strings.HasPrefix(line.Text, "Binary files ") {
			text = m.tr("  Binary file changed")
		}
	case diff.Fold:
		count := m.contextFolds[line.Hunk].Count
		label := "%d hidden lines"
		if count == 1 {
			label = "%d hidden line"
		}
		return row(" "+m.symbol(symbolRight)+" "+m.tr(label, count), width, m.colors.Muted, m.colors.Panel)
	case diff.Added:
		bg = m.colors.AddedBackground
	case diff.Deleted:
		bg = m.colors.DeletedBackground
	}
	if line.Kind != diff.Added && line.Kind != diff.Deleted && line.Kind != diff.Context {
		return row(text, width, fg, bg)
	}
	gutterColor := theme.Readable(m.colors.LineNumber, m.colors.Background)
	first := segment == nil || segment.byteStart == 0
	marker := " "
	if first || m.diffLayout.split {
		if line.Kind == diff.Added {
			marker = theme.Style(m.colors.GutterAdded, m.colors.Background).Render("+")
		} else if line.Kind == diff.Deleted {
			marker = theme.Style(m.colors.GutterDeleted, m.colors.Background).Render("−")
		}
	}
	var label string
	if first {
		number := line.Old
		if right || line.Kind == diff.Added {
			number = line.New
		}
		label = fmt.Sprintf("%*d%s ", gutter-2, number, marker)
	} else if marker != " " {
		label = strings.Repeat(" ", max(0, gutter-2)) + marker + " "
	}
	var gutterText string
	if first && gutter == m.diffGutter && m.expandedDiffFoldStart(line) != nil {
		gutterText = row(m.symbol(symbolFold), 1, m.colors.Foreground, m.colors.Background) +
			row(label[1:], gutter-1, gutterColor, m.colors.Background)
	} else {
		gutterText = row(label, gutter, gutterColor, m.colors.Background)
	}
	code := line.Text[1:]
	emphasis, border := "", ""
	if line.Kind == diff.Added {
		emphasis, border = m.colors.AddedText, m.colors.AddedBorder
	} else if line.Kind == diff.Deleted {
		emphasis, border = m.colors.DeletedText, m.colors.DeletedBorder
	}
	overlay := diffCodeOverlay{changeBorder: border, segment: segment}
	if logical, ok := m.reviewLine[line]; ok && right == m.diffLayout.split && m.review != nil {
		overlay.offset = m.review.LineOffset(logical)
		overlay.matches = m.fileSearchRowRanges(m.review, logical)
		if m.flashValid() {
			overlay.flash = m.flash
		}
	}
	return gutterText + diffCode(m.colors, code, m.diffSyntax[line], width-gutter, m.diffLeft, bg, emphasis, m.patchMetrics.Inline[line], selected, overlay)
}

type diffCodeOverlay struct {
	matches      [][2]int
	offset       int
	flash        *flashState
	changeBorder string
	segment      *editorWrapSegment
}

// Paint token runs only up to the visible right edge, preserving source rune
// offsets for syntax and emphasis while clipping by terminal display columns.
func diffCode(colors theme.Palette, code string, spans []highlight.Span, width, left int, bg, emphasis string, changed []diff.Range, selected diffRange, overlays ...diffCodeOverlay) string {
	if width <= 0 {
		return ""
	}
	overlay := diffCodeOverlay{}
	if len(overlays) > 0 {
		overlay = overlays[0]
	}
	matches := overlay.matches
	matchIndex, changeIndex := 0, 0
	var out, run strings.Builder
	color := colors.Foreground
	var font theme.FontStyle
	runBG := bg
	runUnderline := ""
	spanIndex, column, visual := 0, 0, 0
	if segment := overlay.segment; segment != nil {
		code = code[segment.byteStart:segment.byteEnd]
		left, visual, column = segment.left, segment.cellStart, segment.columnStart
		spanIndex = sort.Search(len(spans), func(i int) bool { return spans[i].End > column })
		changeIndex = sort.Search(len(changed), func(i int) bool { return changed[i].End > column })
		matchIndex = sort.Search(len(matches), func(i int) bool { return matches[i][1] > column })
	}
	flush := func() {
		if run.Len() > 0 {
			out.WriteString(theme.CodeStyle(color, runBG, runUnderline, font).Render(run.String()))
			run.Reset()
		}
	}
	iter := graphemes.FromString(code)
	for iter.Next() {
		if visual >= left+width {
			break
		}
		cluster := iter.Value()
		display := displayCluster(cluster, visual)
		start := visual
		visual += ansi.StringWidth(display)
		runeColumn := column
		column += utf8.RuneCountInString(cluster)
		if visual <= left {
			continue
		}
		for spanIndex < len(spans) && runeColumn >= spans[spanIndex].End {
			spanIndex++
		}
		next := colors.Foreground
		nextBG := bg
		var nextFont theme.FontStyle
		if spanIndex < len(spans) && runeColumn >= spans[spanIndex].Start {
			next = spans[spanIndex].Color
			nextFont = spans[spanIndex].Font
			if bg == colors.Background && spans[spanIndex].Background != "" {
				nextBG = theme.Composite(spans[spanIndex].Background, bg)
			}
		}
		underline := ""
		for changeIndex < len(changed) && changed[changeIndex].End <= runeColumn {
			changeIndex++
		}
		if changeIndex < len(changed) && changed[changeIndex].Start < column {
			if emphasis != "" {
				nextBG = emphasis
			}
			underline = overlay.changeBorder
		}
		isSelected := runeColumn >= selected.start && runeColumn < selected.end
		if isSelected {
			if colors.EditorSelection != "" {
				nextBG = theme.Composite(colors.EditorSelection, nextBG)
			}
			if colors.EditorSelectionForeground != "" {
				next = colors.EditorSelectionForeground
			}
		}
		for matchIndex < len(matches) && matches[matchIndex][1] <= runeColumn {
			matchIndex++
		}
		if matchIndex < len(matches) && matches[matchIndex][0] < column {
			var matchBorder string
			next, nextBG, matchBorder = colors.FindColors(next, nextBG, isSelected)
			if matchBorder != "" {
				underline = matchBorder
			}
		}
		if f := overlay.flash; f != nil && f.matches[overlay.offset+runeColumn] {
			nextBG = colors.PopupSelection
			if label := f.marks[overlay.offset+runeColumn]; label != "" {
				display = label + strings.Repeat(" ", max(0, ansi.StringWidth(display)-1))
				next, nextBG, nextFont = colors.Background, colors.Accent, theme.Bold
			}
		}
		if next != color || nextBG != runBG || underline != runUnderline || nextFont != font {
			flush()
			color, font = next, nextFont
			runBG, runUnderline = nextBG, underline
		}
		run.WriteString(ansi.Cut(display, max(0, left-start), min(visual-start, left+width-start)))
	}
	flush()
	return row(out.String(), width, colors.Foreground, bg)
}
