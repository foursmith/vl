package app

import (
	"image"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/editor"
)

type editorGroup struct {
	tabs                []tab
	activeTab, tabStart int
	bounds              image.Rectangle
}

func (g *editorGroup) activeEditorTab() *tab {
	if g.activeTab < 0 || g.activeTab >= len(g.tabs) {
		return nil
	}
	return &g.tabs[g.activeTab]
}

type editorGrid struct {
	group           *editorGroup
	first, second   *editorGrid
	down            bool
	ratio           float64
	bounds, divider image.Rectangle
}

const (
	minGroupWidth  = 24
	minGroupHeight = 6
)

func (n *editorGrid) walk(yield func(*editorGroup) bool) bool {
	if n.group != nil {
		return yield(n.group)
	}
	return n.first.walk(yield) && n.second.walk(yield)
}

// Tab indices are local to their group. Workspace operations use these
// iterators, including groups hidden by a narrow terminal.
func (m *Model) allGroups(yield func(*editorGroup) bool) {
	if m.grid == nil {
		yield(m.editorGroup)
		return
	}
	m.grid.walk(yield)
}

func (m *Model) allTabs(yield func(*tab) bool) {
	for g := range m.allGroups {
		for i := range g.tabs {
			if !yield(&g.tabs[i]) {
				return
			}
		}
	}
}

func (n *editorGrid) leaf(g *editorGroup) *editorGrid {
	if n == nil || n.group == g {
		return n
	}
	if left := n.first.leaf(g); left != nil {
		return left
	}
	return n.second.leaf(g)
}

func (n *editorGrid) prune() *editorGrid {
	if n.group != nil {
		if len(n.group.tabs) == 0 {
			return nil
		}
		return n
	}
	n.first, n.second = n.first.prune(), n.second.prune()
	if n.first == nil {
		return n.second
	}
	if n.second == nil {
		return n.first
	}
	return n
}

func (n *editorGrid) minimum() image.Point {
	if n.group != nil {
		return image.Pt(minGroupWidth, minGroupHeight)
	}
	a, b := n.first.minimum(), n.second.minimum()
	if n.down {
		return image.Pt(max(a.X, b.X), a.Y+1+b.Y)
	}
	return image.Pt(a.X+1+b.X, max(a.Y, b.Y))
}

func (n *editorGrid) layout(bounds image.Rectangle) {
	n.bounds = bounds
	if n.group != nil {
		n.group.bounds = bounds
		return
	}
	a, b := n.first.minimum(), n.second.minimum()
	left, right := bounds, bounds
	if n.down {
		size := int(float64(bounds.Dy()-1)*n.ratio + .5)
		left.Max.Y = bounds.Min.Y + min(max(size, a.Y), bounds.Dy()-1-b.Y)
		right.Min.Y = left.Max.Y + 1
		n.divider = image.Rect(bounds.Min.X, left.Max.Y, bounds.Max.X, right.Min.Y)
	} else {
		size := int(float64(bounds.Dx()-1)*n.ratio + .5)
		left.Max.X = bounds.Min.X + min(max(size, a.X), bounds.Dx()-1-b.X)
		right.Min.X = left.Max.X + 1
		n.divider = image.Rect(left.Max.X, bounds.Min.Y, right.Min.X, bounds.Max.Y)
	}
	n.first.layout(left)
	n.second.layout(right)
}

func (m *Model) layoutGroups() {
	if m.grid == nil {
		return
	}
	x, w, h := m.workbenchX(), m.workbenchWidth(), m.bodyHeight()
	bounds := image.Rect(x, 0, x+w, h)
	minimum := m.grid.minimum()
	m.compactGroups = w < minimum.X || h < minimum.Y
	if m.compactGroups {
		for g := range m.allGroups {
			g.bounds = image.Rectangle{}
		}
		m.editorGroup.bounds = bounds
		return
	}
	m.grid.layout(bounds)
}

func (m *Model) mainBounds() image.Rectangle {
	if m.grid != nil && !m.mainShowsSidebar() {
		return m.editorGroup.bounds
	}
	x := m.workbenchX()
	return image.Rect(x, 0, x+m.workbenchWidth(), m.bodyHeight())
}

func (m *Model) mainX() int      { return m.mainBounds().Min.X }
func (m *Model) mainY() int      { return m.mainBounds().Min.Y }
func (m *Model) mainWidth() int  { return max(1, m.mainBounds().Dx()) }
func (m *Model) mainBottom() int { return m.mainBounds().Max.Y }

func (m *Model) gridAt(x, y int) *editorGrid {
	if m.grid == nil || m.mainShowsSidebar() || m.compactGroups {
		return nil
	}
	point := image.Pt(x, y)
	n := m.grid
	if !point.In(n.bounds) {
		return nil
	}
	for n.group == nil && !point.In(n.divider) {
		if point.In(n.first.bounds) {
			n = n.first
		} else {
			n = n.second
		}
	}
	return n
}

func (m *Model) dragGroup(x, y int) {
	n := m.resizingGroup
	if n.down {
		n.ratio = float64(y-n.bounds.Min.Y) / float64(n.bounds.Dy()-1)
	} else {
		n.ratio = float64(x-n.bounds.Min.X) / float64(n.bounds.Dx()-1)
	}
	n.ratio = min(1, max(0, n.ratio))
	m.resizeLayout(true)
}

func (m *Model) adjacentGroup(step int) *editorGroup {
	if m.grid == nil {
		return nil
	}
	groups := slices.Collect(m.allGroups)
	return groups[(slices.Index(groups, m.editorGroup)+step+len(groups))%len(groups)]
}

func (m *Model) focusGroup(g *editorGroup) {
	if g == nil {
		return
	}
	if m.editorGroup != g {
		m.selectGroupTab(g, g.activeTab, true)
	}
	m.focusEditor()
}

func (m *Model) canSplit(index int) bool {
	if index < 0 || index >= len(m.tabs) {
		return false
	}
	d := m.tabs[index].diff
	return d == nil || d.images == nil && !d.diffLoading && d.patch.Raw != ""
}

func (m *Model) hasSplitRoom(down bool) bool {
	if m.compactGroups {
		return false
	}
	if down {
		return m.mainBounds().Dy() >= 2*minGroupHeight+1
	}
	return m.mainWidth() >= 2*minGroupWidth+1
}

func (m *Model) newGroup(down bool) *editorGroup {
	if !m.hasSplitRoom(down) {
		m.showStatusFeedback(m.tr("Not enough space to split the editor"))
		return nil
	}
	m.keepTab()
	if m.grid == nil {
		m.grid = &editorGrid{group: m.editorGroup}
	}
	g := &editorGroup{activeTab: -1}
	node := m.grid.leaf(m.editorGroup)
	*node = editorGrid{down: down, ratio: .5, first: &editorGrid{group: m.editorGroup}, second: &editorGrid{group: g}}
	return g
}

func (m *Model) splitEditor(index int, down bool) tea.Cmd {
	if !m.canSplit(index) {
		return nil
	}
	if index != m.activeTab {
		m.activateTab(index)
	}
	previous := m.editorGroup
	cursorVisible := m.editing() && !m.editorViewportDetached()
	g := m.newGroup(down)
	if g == nil {
		return nil
	}
	t := &m.tabs[index]
	next := tab{syntax: t.syntax, syntaxRecord: t.syntaxRecord}
	switch {
	case t.doc != nil:
		next.cloneDocument(t)
		next.top, next.left, next.topWrapColumn = t.top, t.left, t.topWrapColumn
		next.folds, next.scopeText, next.scopeExt, next.scopes = slices.Clone(t.folds), t.scopeText, t.scopeExt, t.scopes
		next.foldRows = slices.Clone(t.foldRows)
		next.editorDiff.base = t.editorDiff.base
		next.vim.InsertMode = t.vim.InsertMode
	case t.diff != nil:
		source := t.diff
		d := newDiffState()
		d.diffOpen, d.diffPath, d.diffOriginal, d.diffRepository = true, source.diffPath, source.diffOriginal, source.diffRepository
		d.diffCommit, d.diffPR, d.diffPRVersion = source.diffCommit, source.diffPR, source.diffPRVersion
		d.diffChange, d.diffStaged, d.diffHunk, d.read = source.diffChange, source.diffStaged, source.diffHunk, source.read
		d.patch, d.patchMetrics, d.diffSyntax = source.patch, source.patchMetrics, source.diffSyntax
		d.contextSource, d.contextFolds = source.contextSource, slices.Clone(source.contextFolds)
		next.diff = d
	case t.image != nil:
		next.image = m.copyImageView(t.image)
	}
	g.tabs = append(g.tabs, next)
	m.selectGroupTab(g, 0, false)
	if cursorVisible {
		m.forGroup(previous).ensureEditor()
	}
	m.focusEditor()
	if next.diff != nil {
		m.viewport.SetYOffset(t.diff.viewport.YOffset())
		if t.diff.review != nil && m.review != nil {
			m.review.SetPosition(t.diff.review.Position())
		}
	}
	m.resizeLayout(true)
	return nil
}

// Reuse the neighbor on the right when one is already open.
func (m *Model) openSideDocument(path string) bool {
	if m.activeTab < 0 {
		return m.openDocument(path, false)
	}
	right := m.gridAt(m.mainX()+m.mainWidth()+1, m.mainY())
	var group *editorGroup
	if right != nil {
		group = right.group
	}
	create := group == nil
	if create {
		group = m.newGroup(false)
		if group == nil {
			return false
		}
	}
	index := m.openFileTab(path, false, group)
	if index < 0 {
		if create {
			m.pruneGroups()
		}
		return false
	}
	m.selectGroupTab(group, index, false)
	m.focusEditor()
	if create {
		m.resizeLayout(true)
	}
	return true
}

func (m *Model) sharedDocument(view *editor.View) bool {
	if m.grid != nil && view != nil {
		for t := range m.allTabs {
			if t.doc != nil && t.doc != view && t.doc.Document == view.Document {
				return true
			}
		}
	}
	return false
}

func (m *Model) documentChanged(source *editor.View, change editor.TextChange) {
	m.search.workspaceDirty = true
	if m.grid == nil {
		return
	}
	for t := range m.allTabs {
		if t.doc != nil && t.doc != source && t.doc.Document == source.Document {
			t.doc.TrackEdit(change)
			t.top = change.TrackLine(t.top)
		}
	}
}

// The binding is local. A background pane can update its own view and
// caches without borrowing keyboard focus or changing the active diff.
func (m *Model) forGroup(g *editorGroup) *Model {
	if g == m.editorGroup {
		return m
	}
	p := &Model{workbenchState: m.workbenchState, editorGroup: g, inactiveGroup: true, diffState: m.emptyDiff}
	if t := g.activeEditorTab(); t != nil && t.diff != nil {
		p.diffState = t.diff
	}
	return p
}

// Visit the focused group first so it gets priority for background work.
func (m *Model) visibleGroups(yield func(*Model) bool) {
	if !yield(m) || m.grid == nil || m.compactGroups || m.mainShowsSidebar() {
		return
	}
	for g := range m.allGroups {
		if g != m.editorGroup && g.activeTab >= 0 && !yield(m.forGroup(g)) {
			return
		}
	}
}

func (m *Model) syncOtherGroups() tea.Cmd {
	var commands []tea.Cmd
	for p := range m.visibleGroups {
		if p == m {
			continue
		}
		if p.editing() {
			t := &p.tabs[p.activeTab]
			p.syncEditorRows(t)
			p.clampEditorScroll(t)
			commands = append(commands, p.scheduleMarkdownImages(), p.scheduleEditorDiff(), p.scheduleHighlight())
		} else if p.diffOpen {
			p.renderDiff()
			commands = append(commands, p.refreshActiveDiff())
			if !p.diffLoading && p.diffSyntax == nil && p.diffSyntaxCancel == nil && p.patch.Raw != "" {
				commands = append(commands, p.highlightDiff())
			}
		}
	}
	return tea.Batch(commands...)
}

func (m *Model) renderGrid(n *editorGrid, active []string) []string {
	if n.group != nil {
		if n.group == m.editorGroup {
			return active
		}
		p := m.forGroup(n.group)
		frame := frameCache{content: p.contentLines(), tabBar: p.tabBar(), toolbar: p.contentToolbar()}
		return p.paneLines(&frame, hoverRenderKey{})
	}
	a, b := m.renderGrid(n.first, active), m.renderGrid(n.second, active)
	color := m.colors.Muted
	if m.resizingGroup == n || m.gridAt(m.hoverX, m.hoverY) == n {
		color = m.colors.Accent
	}
	if n.down {
		line := row(strings.Repeat("─", n.bounds.Dx()), n.bounds.Dx(), color, m.colors.Background)
		return append(append(a, line), b...)
	}
	line := row("│", 1, color, m.colors.Background)
	for i := range a {
		a[i] += line + b[i]
	}
	return a
}

// Close empty groups after removing tabs, rolling back an open, or restoring
// a workspace in which some files no longer exist.
func (m *Model) pruneGroups() {
	m.resizingGroup = nil
	m.grid = m.grid.prune()
	if m.grid == nil || m.grid.group != nil {
		m.grid, m.compactGroups = nil, false
	}
	m.layoutGroups()
}

func (m *Model) showTabBar() bool { return !m.editorOnly || m.grid != nil }

func (m *Model) splitButtonWidth() int {
	if !m.canSplit(m.activeTab) || !m.showTabBar() || !m.hasSplitRoom(false) {
		return 0
	}
	return ansi.StringWidth(m.symbol(symbolDiffSplit)) + 2
}

func (m *Model) openSideEntry(entry item) tea.Cmd {
	path := filepath.Join(m.repo.WorkspaceRoot(), entry.file)
	if !m.openSideDocument(path) {
		return nil
	}
	return m.revealDocument(path)
}

// Keep the focused view of each resource and pin the remaining previews.
func (m *Model) joinGroups() {
	if m.grid == nil {
		return
	}
	type identity struct {
		file string
		diff diffIdentity
	}
	key := func(t *tab) identity {
		if t.diff != nil {
			return identity{diff: t.diff.identity()}
		}
		return identity{file: t.path()}
	}
	keep := make(map[identity]*tab)
	for g := range m.allGroups {
		for i := range g.tabs {
			t := &g.tabs[i]
			id := key(t)
			if keep[id] == nil || g == m.editorGroup {
				keep[id] = t
			}
		}
	}
	active := m.activeEditorTab()
	joined := &editorGroup{tabs: make([]tab, 0, len(keep))}
	for t := range m.allTabs {
		if keep[key(t)] != t {
			m.retireImage(t)
			t.close()
			continue
		}
		if t == active {
			joined.activeTab = len(joined.tabs)
		}
		t.preview = false
		joined.tabs = append(joined.tabs, *t)
	}
	m.editorGroup = joined
	m.grid, m.resizingGroup, m.compactGroups = nil, nil, false
	m.resizeLayout(true)
	m.focusEditor()
}
