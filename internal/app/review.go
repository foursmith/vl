package app

import (
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/foursmith/vl/internal/diff"
	"github.com/foursmith/vl/internal/editor"
)

// Diff contributes source text and a mapping to painted rows for the shared
// text cursor and selection commands.
func (m *Model) editorDocument() *editor.Document {
	if d := m.document(); d != nil {
		return d
	}
	if m.diffOpen && m.images == nil {
		return m.review
	}
	return nil
}

func (m *Model) rebuildReview() {
	old := m.review
	oldRow, oldCol := 0, 0
	if old != nil {
		oldRow, oldCol = old.Position()
	}
	var oldLine *diff.Line
	for line, index := range m.reviewLine {
		if index == oldRow {
			oldLine = line
			break
		}
	}
	var lines []string
	m.reviewRows = nil
	m.reviewLine = map[*diff.Line]int{}
	for i, pair := range m.diffRows {
		line := pair.Left
		if m.diffLayout.split {
			line = pair.Right
		}
		if line == nil || (line.Kind != diff.Context && line.Kind != diff.Added && line.Kind != diff.Deleted) {
			continue
		}
		m.reviewLine[line] = len(lines)
		m.reviewRows = append(m.reviewRows, i)
		lines = append(lines, codeLine(line))
	}
	m.review = &editor.Document{Buffer: editor.Buffer{ReadOnly: true, Text: strings.Join(lines, "\n"), Anchor: -1}, Path: filepath.Join(m.repo.Root, m.diffPath)}
	if index, ok := m.reviewLine[oldLine]; ok {
		oldRow = index
	}
	m.review.SetPosition(oldRow, oldCol)
	if m.diffHunk < 0 && len(m.reviewRows) > 0 {
		row := m.reviewRows[min(oldRow, len(m.reviewRows)-1)]
		if row < len(m.diffRowHunks) {
			m.diffHunk = m.diffRowHunks[row]
		}
	}
	for i := range m.tabs {
		if !m.vimDisabled && m.tabs[i].diff == m.diffState {
			m.tabs[i].vim.Reset(m.review)
		}
	}
}

func documentPoint(d *editor.Document, offset int) textPoint {
	lines := d.Lines()
	row := sort.Search(len(lines), func(i int) bool { return d.LineOffset(i) > offset }) - 1
	row = max(0, row)
	return textPoint{row, offset - d.LineOffset(row)}
}

func (m *Model) syncReviewSelection() {
	d := m.review
	if d == nil || len(m.reviewRows) == 0 {
		return
	}
	a, b := d.Selection()
	if a == b {
		m.diffSelection = diffSelection{}
		return
	}
	start, end := documentPoint(d, a), documentPoint(d, b)
	m.diffSelection = diffSelection{
		active: true, right: m.diffLayout.split,
		anchor: textPoint{m.reviewRows[min(start.row, len(m.reviewRows)-1)], start.col},
		cursor: textPoint{m.reviewRows[min(end.row, len(m.reviewRows)-1)], end.col},
	}
}

func (m *Model) syncReviewMouse() {
	if m.review == nil {
		return
	}
	s := m.diffSelection
	m.tabs[m.activeTab].vim.Reset(m.review)
	// Left-side selections are painted and copied directly from the diff rows.
	if s.right != m.diffLayout.split || len(m.reviewRows) == 0 {
		return
	}
	offset := func(p textPoint) int {
		i := sort.SearchInts(m.reviewRows, p.row)
		i = min(i, len(m.reviewRows)-1)
		return m.review.LineOffset(i) + min(p.col, m.review.LineRuneCount(i))
	}
	m.review.SelectRange(offset(s.anchor), offset(s.cursor))
}

// Center the cursor using displayed rows, including folds, images and diff headers.
func (m *Model) centerTextCursor() {
	d := m.editorDocument()
	if d == nil {
		return
	}
	line, column := d.Position()
	if m.editing() {
		t := &m.tabs[m.activeTab]
		t.revealFold(line)
		m.syncEditorRows(t)
		row, _ := t.editorCaret(line, column)
		t.setEditorDisplayTop(row - m.contentHeight()/2)
	} else if len(m.reviewRows) > 0 {
		row, _ := m.reviewCaret(line, column)
		m.viewport.SetYOffset(row - m.contentHeight()/2)
	}
	m.ensureTextCursor()
}

func (m *Model) ensureTextCursor() {
	if m.editing() {
		m.ensureEditor()
		return
	}
	if m.review == nil || len(m.reviewRows) == 0 {
		return
	}
	d := m.review
	line, column := d.Position()
	logical := m.reviewRows[min(line, len(m.reviewRows)-1)]
	row, cell := m.diffCaret(logical, column, m.diffLayout.split)
	if row < m.viewport.YOffset() {
		m.viewport.SetYOffset(row)
	}
	if row >= m.viewport.YOffset()+m.contentHeight() {
		m.viewport.SetYOffset(row - m.contentHeight() + 1)
	}
	if !m.diffWrapping() {
		_, width := m.diffPane(m.diffLayout.split)
		width = max(1, width-m.diffGutter)
		if cell < 0 {
			m.diffLeft += cell
		} else if cell >= width {
			m.diffLeft += cell - width + 1
		}
		m.clampDiffHorizontal()
	}
	if logical < len(m.diffRowHunks) && m.diffRowHunks[logical] >= 0 {
		m.diffHunk = m.diffRowHunks[logical]
	}
	m.syncReviewSelection()
	m.ensureTabVisible()
}

func (m *Model) reviewCursor() *tea.Cursor {
	if m.review == nil || len(m.reviewRows) == 0 || m.sidebar || m.fileFindFocused() || m.modal != "" || m.contextMenu != nil {
		return nil
	}
	line, column := m.review.Position()
	row, cell := m.reviewCaret(line, column)
	y := row - m.viewport.YOffset()
	pane, width := m.diffPane(m.diffLayout.split)
	left := m.mainX() + pane
	x := left + m.diffGutter + cell
	if y < 0 || y >= m.contentHeight() || x < left+m.diffGutter || x >= left+width || m.fileFindAt(x, m.contentRow()+y) {
		return nil
	}
	shape := tea.CursorBlock
	if m.vimDisabled {
		shape = tea.CursorBar
	}
	return &tea.Cursor{Position: tea.Position{X: x, Y: m.contentRow() + y}, Shape: shape, Color: lipgloss.Color(m.colors.Foreground)}
}

func (m *Model) reviewCaret(line, column int) (row, cell int) {
	return m.diffCaret(m.reviewRows[min(line, len(m.reviewRows)-1)], column, m.diffLayout.split)
}

func (m *Model) reviewScreenMotionOrigin(line, column int) (row, cell int) {
	row, cell = m.reviewCaret(line, column)
	t := &m.tabs[m.activeTab]
	if goal := t.verticalGoal; goal.diffLayout == m.diffScreenLayout && goal.cursor == m.review.Cursor {
		cell = goal.cell
	}
	t.verticalGoal = editorVerticalGoal{diffLayout: m.diffScreenLayout, cell: cell}
	return row, cell
}

func (m *Model) wrappedReviewMotion(delta int) (line, column int) {
	line, column = m.review.Position()
	row, cell := m.reviewScreenMotionOrigin(line, column)
	first, last := m.reviewScreenBounds()
	target := min(max(first, row+delta), last)
	if target == row {
		return line, column
	}
	line, subrow := m.reviewScreenTarget(target, delta)
	return line, m.diffColumnAt(m.reviewRows[line], subrow, cell, m.diffLayout.split)
}

func (m *Model) reviewScreenBounds() (first, last int) {
	right := m.diffLayout.split
	lastLogical := m.reviewRows[len(m.reviewRows)-1]
	return m.diffScreenPaneRow(m.reviewRows[0], right), m.diffScreenPaneRow(lastLogical, right) + m.diffRowSegments(lastLogical, right) - 1
}

// Move past headers, folds, and filler rows in the keyboard's review pane.
func (m *Model) reviewScreenTarget(screen, delta int) (line, subrow int) {
	right := m.diffLayout.split
	logical, subrow := m.diffNearestPaneAt(screen, right, delta >= 0)
	if logical < 0 && delta >= 0 {
		// A forward miss is beyond the pane's last row.
		logical = len(m.diffRows)
	}
	line = sort.SearchInts(m.reviewRows, logical)
	if line < len(m.reviewRows) && m.reviewRows[line] == logical {
		return line, subrow
	}
	if line > 0 && (delta < 0 || line == len(m.reviewRows)) {
		line--
		return line, m.diffRowSegments(m.reviewRows[line], right) - 1
	}
	return line, 0
}

func (d *diffState) reviewHunkStartLine() int {
	if d.review == nil || len(d.reviewRows) == 0 || d.images != nil {
		return 0
	}
	row, _ := d.review.Position()
	paintedRow := d.reviewRows[min(row, len(d.reviewRows)-1)]
	hunk := d.diffRowHunks[paintedRow]
	if hunk < 0 {
		hunk = d.diffHunk
	}
	return d.patch.HunkStartLine(hunk)
}

func (m *Model) reviewToRow(row int) {
	if m.review == nil {
		return
	}
	m.tabs[m.activeTab].vim.Reset(m.review)
	m.diffSelection = diffSelection{}
	i := sort.SearchInts(m.reviewRows, row)
	// A deletion-only hunk still gets selected and scrolled into view.
	if i == len(m.reviewRows) || m.diffRowHunks[m.reviewRows[i]] != m.diffHunk {
		return
	}
	m.review.SetPosition(i, 0)
	m.ensureTextCursor()
}

func (m *Model) textViewport() (top, left, width, gutter int) {
	if m.editing() {
		t := &m.tabs[m.activeTab]
		return t.editorDisplayTop(), t.left, m.editorWidth(), editorGutterWidth
	}
	_, width = m.diffPane(m.diffLayout.split)
	return m.viewport.YOffset(), m.diffLeft, width, m.diffGutter
}

func (m *Model) textRowAt(y int) int {
	if m.editing() {
		return m.editorRowAt(y, false)
	}
	logical, _ := m.diffScreenPaneAt(m.viewport.YOffset()+y, m.diffLayout.split)
	return m.reviewLineAtDiffRow(logical)
}

func (m *Model) reviewLineAtDiffRow(logical int) int {
	i := sort.SearchInts(m.reviewRows, logical)
	if i < len(m.reviewRows) && m.reviewRows[i] == logical {
		return i
	}
	return -1
}

func (m *Model) partialStageReason(reverse, checkRefresh bool) string {
	if m.diffChange == nil || m.editing() || m.diffStaged != reverse {
		return m.tr("Open a working-tree or index diff first")
	}
	if checkRefresh && (m.diffLoading || m.diffStale) {
		return m.tr("Wait for the diff to finish refreshing")
	}
	c := *m.diffChange
	if reason := m.stageFileReason(c, reverse); reason != "" {
		return reason
	}
	if m.images != nil || c.Gitlink || c.Conflicted() {
		return m.tr("Stage this file as a whole")
	}
	if err := m.patch.PartialStagingError(); err != nil {
		return m.tr(err.Error())
	}
	return ""
}

func (m *Model) partialDiscardReason(checkRefresh bool) string {
	if m.busy {
		return m.tr("Wait for the current Git operation to finish")
	}
	if m.diffChange == nil || m.diffStaged || m.editing() || checkRefresh && (m.diffLoading || m.diffStale) {
		return m.tr("Open a working-tree diff first")
	}
	c := *m.diffChange
	if c.Conflicted() || c.Gitlink || !c.Unstaged() {
		return m.tr("Select a non-conflicted working-tree file to discard")
	}
	if m.fileDirty(c.Path) {
		return m.tr("Save or close edited files before discarding")
	}
	if m.images != nil || m.patch.PartialStagingError() != nil {
		return m.tr("No text changes to discard partially")
	}
	return ""
}

func (m *Model) selectedDiffChanges() map[*diff.Line]bool {
	s := m.diffSelection
	start, end := s.bounds()
	if !s.active || start == end {
		return nil
	}
	last := end.row
	if end.col == 0 {
		last--
	}
	selected := make(map[*diff.Line]bool)
	for i := max(0, start.row); i <= last && i < len(m.diffRows); i++ {
		line := m.selectionLine(i, s.right)
		if line == nil || line.Kind != diff.Added && line.Kind != diff.Deleted {
			continue
		}
		selected[line] = true
		if m.diffLayout.split {
			if other := m.selectionLine(i, !s.right); other != nil && (other.Kind == diff.Added || other.Kind == diff.Deleted) {
				selected[other] = true
			}
		}
	}
	return selected
}

func (m *Model) reviewActions() []action {
	return m.reviewActionsForCommand("", true)
}

func (m *Model) reviewActionsForCommand(pressed commandID, checkRefresh bool) []action {
	var actions []action
	add := func(a action, shortcut commandID) {
		if pressed == "" || pressed == shortcut {
			a.id = string(shortcut)
			a.key = m.commandShortcutHint(shortcut)
			actions = append(actions, a)
		}
	}
	sourceReason := ""
	if m.diffChange == nil {
		sourceReason = m.tr("Open a working-tree or index diff first")
	} else if checkRefresh && (m.diffLoading || m.diffStale) {
		sourceReason = m.tr("Wait for the diff to finish refreshing")
	}
	if m.diffChange != nil {
		reverse := m.diffStaged
		file, hunk, ranges := "Stage File", "Stage Hunk", "Stage Selected Ranges"
		if reverse {
			file, hunk, ranges = "Unstage File", "Unstage Hunk", "Unstage Selected Ranges"
		}
		target, raw := m.diffState, m.patch.Raw
		bind := func(stale string, run func() tea.Cmd) func() tea.Cmd {
			return func() tea.Cmd {
				if m.diffState != target || m.diffChange == nil || m.diffStaged != reverse || m.diffLoading || m.diffStale || m.patch.Raw != raw {
					m.notice = m.tr(stale)
					return nil
				}
				return run()
			}
		}
		stage := func(run func() tea.Cmd) func() tea.Cmd { return bind("Diff changed; refresh before staging", run) }
		partialReason := m.partialStageReason(reverse, checkRefresh)
		discardReason := m.partialDiscardReason(checkRefresh)
		addDiscard := func(label string, shortcut commandID, selected func(*diff.Line) bool, prompt string, args ...any) {
			if reverse {
				return
			}
			add(action{label: m.tr(label), disabled: discardReason,
				run: bind("Diff changed; refresh before discarding", func() tea.Cmd {
					return m.discardDiffLines(m.tr(prompt, args...), selected)
				}),
			}, shortcut)
		}
		selected := m.selectedDiffChanges()
		hunkStageKey, hunkDiscardKey := commandToggleDiffStage, commandDiscardDiffChanges
		if start, end := m.diffSelection.bounds(); m.diffSelection.active && start != end {
			hunkStageKey, hunkDiscardKey = "", ""
		}
		if len(selected) != 0 {
			inRange := func(line *diff.Line) bool { return selected[line] }
			add(action{label: m.tr(ranges), disabled: partialReason, run: stage(func() tea.Cmd {
				return m.stageDiffLines(reverse, ranges, inRange)
			})}, commandToggleDiffStage)
			addDiscard("Discard Selected Ranges", commandDiscardDiffChanges, inRange,
				"Permanently discard %d selected changed lines in %s?", len(selected), m.diffPath)
		}
		if index := m.diffHunk; index >= 0 && index < len(m.patch.Hunks) {
			inHunk := func(line *diff.Line) bool { return line.Hunk == index }
			add(action{label: m.tr(hunk), disabled: partialReason, run: stage(func() tea.Cmd {
				return m.stageDiffLines(reverse, hunk, inHunk)
			})}, hunkStageKey)
			addDiscard("Discard Hunk", hunkDiscardKey, inHunk,
				"Permanently discard hunk %d of %d in %s?", index+1, len(m.patch.Hunks), m.diffPath)
		}
		fileReason := sourceReason
		if fileReason == "" {
			fileReason = m.stageFileReason(*m.diffChange, reverse)
		}
		add(action{label: m.tr(file), disabled: fileReason, run: stage(func() tea.Cmd {
			return m.stageFile(*m.diffChange, reverse)
		})}, commandToggleDiffFileStage)
		if !reverse {
			reason := sourceReason
			if reason == "" && raw == "" {
				reason = m.tr("Open a working-tree diff first")
			}
			if reason == "" {
				reason = m.discardFileReason(*m.diffChange)
			}
			add(action{label: m.tr("Discard File"), disabled: reason,
				run: bind("Diff changed; refresh before discarding", func() tea.Cmd { return m.discardFile(*m.diffChange, raw) })}, commandDiscardDiffFile)
		}
	}
	add(action{label: m.tr("Open Working Tree File"), disabled: sourceReason, run: m.editDiff}, "")
	return actions
}

func (m *Model) diffFocused() bool {
	return m.modal == "" && m.flash == nil && !m.sidebar && m.diffOpen && m.activeTab >= 0 &&
		!m.tabs[m.activeTab].vim.CommandPending()
}

func (m *Model) diffNavigationFocused() bool {
	return m.diffFocused() && m.editorDocument() != nil && !m.tabs[m.activeTab].vim.VisualMode
}

func (m *Model) diffChangesFocused() bool {
	return m.diffFocused() && m.diffChange != nil
}

func (m *Model) applyDiffChangeShortcut(command commandID) tea.Cmd {
	if actions := m.reviewActionsForCommand(command, true); len(actions) != 0 {
		action := actions[0]
		if action.disabled != "" {
			m.notice = action.disabled
			return nil
		}
		return action.run()
	}
	if command == commandDiscardDiffChanges || command == commandDiscardDiffFile {
		if m.diffStaged {
			m.notice = m.tr("Open a working-tree diff first")
		} else if start, end := m.diffSelection.bounds(); m.diffSelection.active && start != end {
			m.notice = m.tr("Select changed lines to discard")
		} else {
			m.notice = m.tr("Use %s to discard changes to the whole file", m.diffFileActionHint(commandDiscardDiffFile, "Discard File"))
		}
	} else if start, end := m.diffSelection.bounds(); m.diffSelection.active && start != end {
		m.notice = m.tr("Select changed lines to stage or unstage")
	} else {
		label := "Stage File"
		if m.diffStaged {
			label = "Unstage File"
		}
		m.notice = m.tr("Use %s to stage or unstage the whole file", m.diffFileActionHint(commandToggleDiffFileStage, label))
	}
	return nil
}

func (m *Model) diffFileActionHint(id commandID, label string) string {
	if hint := m.commandShortcutHint(id); hint != "" {
		return hint
	}
	return m.tr(label)
}
