package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/fileicon"
	"github.com/foursmith/vl/internal/imagepreview"
	"github.com/foursmith/vl/internal/theme"
)

func (m *Model) keepEditedTabs() bool {
	changed := false
	for t := range m.allTabs {
		if t.preview && t.dirty() {
			t.preview = false
			changed = true
		}
	}
	return changed
}

func (m *Model) openFile(path string) tea.Cmd {
	m.openDocument(path, false)
	return nil
}

func (m *Model) openDocument(path string, preview bool) bool {
	index := m.openFileTab(path, preview, m.editorGroup)
	if index < 0 {
		return false
	}
	if preview {
		m.selectTab(index)
	} else {
		m.activateTab(index)
	}
	return true
}

// openFileTab prepares the file or image without changing the active tab.
func (m *Model) openFileTab(path string, preview bool, group *editorGroup) int {
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(m.repo.Root, path)
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	next := tab{preview: preview}
	for i := range group.tabs {
		if t := &group.tabs[i]; t.diff == nil && t.path() == abs {
			return i
		}
	}
	if m.grid != nil {
		for t := range m.allTabs {
			if t.diff != nil || t.path() != abs {
				continue
			}
			if t.image != nil {
				next.image = m.copyImageView(t.image)
			} else {
				next.cloneDocument(t)
			}
			return m.insertTab(group, next)
		}
	}
	if m.renameInProgress != nil && m.renameInProgress.contains(abs) {
		m.notice = m.tr("Wait for the rename to finish")
		return -1
	}
	if imagepreview.Supported(abs) {
		im, err := imagepreview.Open(m.ctx, abs)
		if err != nil {
			m.notice = m.tr(err.Error())
			return -1
		}
		next.image = newImageState(im, m.allocateImageID())
		return m.insertTab(group, next)
	}
	d, err := editor.Open(abs)
	if err != nil {
		m.notice = m.tr(err.Error())
		return -1
	}
	next.doc = d
	m.restoreFilePosition(&next)
	return m.insertTab(group, next)
}

func (t *tab) cloneDocument(source *tab) {
	t.doc = source.doc.Clone()
	t.positionBaseline = source.positionBaseline
	t.vim.VisualMode, t.vim.VisualLine = source.vim.VisualMode, source.vim.VisualLine
	t.reloadSeq, t.diskNotice, t.reloadWhenClean = source.reloadSeq, source.diskNotice, source.reloadWhenClean
}

func (m *Model) insertTab(group *editorGroup, next tab) int {
	defer m.syncWatch()
	if next.doc != nil {
		next.doc.OnChange = m.documentChanged
	}
	m.restoreFileSyntax(&next)
	m.keepEditedTabs()
	if next.preview {
		for i := range group.tabs {
			if group.tabs[i].preview && !group.tabs[i].dirty() {
				m.rememberFilePosition(&group.tabs[i])
				m.retireImage(&group.tabs[i])
				group.tabs[i].close()
				group.tabs[i] = next
				return i
			}
		}
	}
	group.tabs = append(group.tabs, next)
	return len(group.tabs) - 1
}

func (t tab) dirty() bool { return t.doc != nil && t.doc.Dirty() }

func (t tab) clickKey() string {
	if t.diff != nil {
		return fmt.Sprintf("tab:diff:%p", t.diff)
	}
	if t.image != nil {
		return fmt.Sprintf("tab:image:%p", t.image)
	}
	return fmt.Sprintf("tab:file:%p", t.doc)
}

func (t tab) path() string {
	if t.diff != nil {
		return t.diff.diffPath
	}
	if t.image != nil {
		return t.image.Path
	}
	return t.doc.Path
}

func (m *Model) editing() bool { return m.document() != nil }

// selectTab changes the displayed content while leaving keyboard focus where it is.
func (m *Model) selectTab(index int) { m.selectGroupTab(m.editorGroup, index, false) }

func (m *Model) selectGroupTab(group *editorGroup, index int, keepScroll bool) {
	m.blurFileFind()
	m.cancelLeader()
	if prev := m.activeEditorTab(); prev != nil && (m.editorGroup != group || m.activeTab != index) {
		m.rememberFilePosition(prev)
		if prev.doc != nil {
			prev.doc.EndEditGroup()
		}
	}
	if m.editorGroup != group {
		m.editorGroup = group
		m.layoutGroups()
	}
	t := &group.tabs[index]
	m.stopTextDrag()
	m.imagePan = nil
	m.activeTab = index
	m.outlineFocused = false
	m.clampSidebarScroll()
	m.diffState = m.emptyDiff
	if t.diff != nil {
		m.diffState = t.diff
		m.lastFileRepository = t.diff.diffRepository
		m.renderDiff()
	} else {
		m.lastFileRepository = m.fileRepository(t.path())
	}
	if keepScroll && t.doc != nil {
		m.syncEditorRows(t)
		m.clampEditorScroll(t)
	} else {
		m.ensureEditor()
	}
	if im := t.image; im != nil {
		m.imageUse++
		im.lastUsed = m.imageUse
	}
	m.trimImageTabs()
	if t.doc != nil && t.positionBaseline == nil {
		t.capturePosition()
	}
	m.ensureTabVisible()
}

func (m *Model) activateTab(index int) {
	m.selectTab(index)
	m.focusEditor()
}

func (m *Model) selectAdjacentTab(step int) {
	if n := len(m.tabs); n > 1 && m.activeTab >= 0 {
		m.activateTab((m.activeTab + step + n) % n)
	}
}

func (m *Model) focusEditor() {
	m.blurFileHistory()
	m.sidebar = false
	m.outlineFocused = false
	m.keepTab()
}

func (m *Model) keepTab() tea.Cmd {
	if m.activeTab >= 0 && m.activeTab < len(m.tabs) {
		m.tabs[m.activeTab].preview = false
	}
	return nil
}

func (m *Model) closeTab() tea.Cmd {
	return m.closeTabAt(m.activeTab)
}

func (m *Model) closeTabAt(index int) tea.Cmd {
	if index < 0 || index >= len(m.tabs) {
		return nil
	}
	return m.requestCloseTabs([]int{index})
}

func (m *Model) closeAllTabs() tea.Cmd {
	return m.closeOtherTabsExcept(-1)
}

func (m *Model) closeOtherTabsExcept(index int) tea.Cmd {
	var indices []int
	for i := range m.tabs {
		if i != index {
			indices = append(indices, i)
		}
	}
	return m.requestCloseTabs(indices)
}

func (m *Model) requestCloseTabs(indices []int) tea.Cmd {
	// Remove views back to front, then prompt for the last view of each
	// document in the original tab order.
	m.closeQueue = nil
	for _, i := range slices.Backward(indices) {
		doc := m.tabs[i].doc
		if doc == nil || m.sharedDocument(doc) {
			m.removeTabAt(i)
		} else {
			m.closeQueue = append(m.closeQueue, doc)
		}
	}
	slices.Reverse(m.closeQueue)
	return m.advanceClose()
}

func (m *Model) advanceClose() tea.Cmd {
	for len(m.closeQueue) > 0 {
		d := m.closeQueue[0]
		if d.Dirty() {
			path, err := filepath.Rel(m.repo.WorkspaceRoot(), d.Path)
			if err != nil {
				path = d.Path
			}
			m.askSaveChanges(m.tr("Save changes to %s?", path), m.chooseClose)
			return nil
		}
		m.removeTab(d)
		m.closeQueue = m.closeQueue[1:]
	}
	return m.finishClose()
}

func (m *Model) finishClose() tea.Cmd {
	m.closeQueue = nil
	m.dismissDialog()
	if m.editorOnly && len(m.tabs) == 0 {
		return tea.Quit
	}
	return nil
}

func (m *Model) chooseClose(choice string) tea.Cmd {
	if choice == "cancel" {
		m.closeQueue = nil
		m.dismissDialog()
		return nil
	}
	if len(m.closeQueue) == 0 {
		m.dismissDialog()
		return nil
	}
	d := m.closeQueue[0]
	if choice == "save" && !m.saveDialogDocument(d) {
		return nil
	}
	m.removeTab(d)
	m.closeQueue = m.closeQueue[1:]
	return m.advanceClose()
}

func (m *Model) removeTab(view *editor.View) {
	for g := range m.allGroups {
		for i := range g.tabs {
			if view != nil && g.tabs[i].doc == view {
				m.removeGroupTab(g, i)
				return
			}
		}
	}
}

func (m *Model) removeTabAt(index int) {
	m.removeGroupTab(m.editorGroup, index)
}

func (m *Model) removeGroupTab(g *editorGroup, index int) {
	m.lastClickKey = ""
	t := &g.tabs[index]
	m.rememberFilePosition(t)
	m.retireImage(t)
	t.close()
	wasActive := index == g.activeTab
	if wasActive && g == m.editorGroup && t.doc != nil {
		t.doc.EndEditGroup()
	}
	g.tabs = slices.Delete(g.tabs, index, index+1)
	if index < g.activeTab {
		g.activeTab--
	} else if wasActive {
		g.activeTab = min(index, len(g.tabs)-1)
	}
	focused := g == m.editorGroup
	if len(g.tabs) == 0 && m.grid != nil {
		if focused {
			m.editorGroup = m.adjacentGroup(-1)
		}
		m.pruneGroups()
	}
	if len(m.tabs) == 0 {
		m.outlineFocused = false
		m.clampSidebarScroll()
		m.diffState = m.emptyDiff
		m.sidebar = !m.editorOnly
	} else if focused && wasActive {
		m.selectGroupTab(m.editorGroup, m.activeTab, len(g.tabs) == 0)
		if !m.sidebar {
			m.focusEditor()
		}
	}
	m.syncWatch()
	if len(g.tabs) > 0 {
		m.forGroup(g).ensureTabVisible()
	}
}

func (t *tab) close() {
	t.editorDiff.invalidate()
	t.highlightJob.stop()
	t.minimap.stopHighlight()
	t.clearMarkdown()
	if t.diff != nil {
		t.diff.close()
	}
}

func (t *tab) clearMarkdown() {
	if cache := t.markdownImages; cache != nil {
		if cache.cancel != nil {
			cache.cancel()
		}
		if cache.remoteScan != nil {
			cache.remoteScan.cancel()
		}
		for _, state := range cache.remote {
			if state.cancel != nil {
				state.cancel()
			}
		}
	}
	t.markdown, t.markdownImages = markdownLayout{}, nil
	t.topImageOffset = 0
}

type tabSlot struct {
	x, width, index int
	label           string
	control         int
}

func (s tabSlot) contains(x int) bool {
	return x >= s.x && x < s.x+s.width
}

func (m *Model) tabLabel(index int) string {
	t := m.tabs[index]
	label := filepath.Base(t.path())
	if d := t.diff; d != nil {
		if d.diffPR.Number != 0 {
			return safe(label) + fmt.Sprintf(" · PR #%d", d.diffPR.Number)
		}
		if d.diffCommit != "" {
			return safe(label) + " · " + shortOID(d.diffCommit)
		}
		if d.diffStaged {
			return safe(label) + m.tr(" · Staged")
		}
		return safe(label) + m.tr(" · Diff")
	}
	for i, other := range m.tabs {
		if i != index && other.diff == nil && filepath.Base(other.path()) == label {
			label += " · " + filepath.Base(filepath.Dir(t.path()))
			break
		}
	}
	return safe(label)
}

// Tab decorations use the same status and colors as Explorer.
func (m *Model) tabDecoration(index int) item {
	t := m.tabs[index]
	if t.diff != nil || m.editorOnly {
		return item{}
	}
	path, err := filepath.Rel(m.repo.Root, t.path())
	if err != nil {
		return item{}
	}
	path = filepath.ToSlash(path)
	for i := range m.snapshot.Changes {
		c := &m.snapshot.Changes[i]
		if c.Path == path {
			staged := c.Worktree == ' '
			return item{status: changeStatus(c, staged), staged: staged, change: c}
		}
	}
	return item{}
}

func (m *Model) tabLayout() []tabSlot {
	var all []tabSlot
	for index := range m.tabs {
		all = append(all, tabSlot{index: index, label: m.tabLabel(index)})
	}
	if len(all) == 0 {
		return nil
	}
	w := m.mainWidth() - m.splitButtonWidth()
	total := 0
	for i := range all {
		extra := 0
		if m.tabs[all[i].index].dirty() || m.tabDecoration(all[i].index).status != 0 {
			extra = 2
		}
		maxWidth := 28
		if d := m.tabs[all[i].index].diff; d != nil && (d.diffCommit != "" || d.diffPR.Number != 0) {
			maxWidth = 60
		}
		all[i].width = min(maxWidth, max(12, ansi.StringWidth(all[i].label)+extra+7))
		total += all[i].width
	}
	overflow := total > w
	available := w
	x, start := 0, 0
	var slots []tabSlot
	if overflow {
		available = max(1, w-6)
		x = 3
		start = min(m.tabStart, len(all)-1)
		slots = append(slots, tabSlot{x: 0, width: 3, control: -1})
	}
	for i := start; i < len(all); i++ {
		slot := all[i]
		slot.width = min(slot.width, available)
		if slot.width < 7 || x+slot.width > w-3 && overflow || x+slot.width > w {
			break
		}
		slot.x = x
		slots = append(slots, slot)
		x += slot.width
	}
	if overflow {
		slots = append(slots, tabSlot{x: w - 3, width: 3, control: 1})
	}
	return slots
}

func (m *Model) ensureTabVisible() {
	count, active := len(m.tabs), m.activeTab
	m.tabStart = min(max(0, m.tabStart), max(0, count-1))
	for tries := 0; tries < count; tries++ {
		for _, slot := range m.tabLayout() {
			if slot.control == 0 && slot.index == m.activeTab {
				return
			}
		}
		if active < m.tabStart {
			m.tabStart = max(0, active)
		} else {
			m.tabStart++
		}
		m.tabStart = min(max(0, m.tabStart), max(0, count-1))
	}
}

func (m *Model) doubleClick(key string) bool {
	now := time.Now()
	double := m.lastClickKey == key && now.Sub(m.lastClickTime) < multiClickInterval
	m.lastClickKey, m.lastClickTime = key, now
	if double {
		m.lastClickKey = ""
	}
	return double
}

func (m *Model) tabSlotAt(x int) (tabSlot, bool) {
	if x < 0 {
		return tabSlot{}, false
	}
	for _, slot := range m.tabLayout() {
		if slot.contains(x) {
			return slot, true
		}
	}
	return tabSlot{}, false
}

func (m *Model) tabHoverColumn() int {
	if m.hoverY != m.mainY() || !m.showTabBar() || m.modal != "" || m.contextMenu != nil ||
		m.resizingSidebar || m.mainShowsSidebar() {
		return -1
	}
	return m.hoverX - m.mainX()
}

func (m *Model) hoveredTab() int {
	if slot, ok := m.tabSlotAt(m.tabHoverColumn()); ok && slot.control == 0 {
		return slot.index
	}
	return -1
}

func (m *Model) clickTab(msg tea.MouseClickMsg) tea.Cmd {
	x := msg.X - m.mainX()
	if msg.Button == tea.MouseLeft && x >= m.mainWidth()-m.splitButtonWidth() {
		return m.splitEditor(m.activeTab, msg.Mod.Contains(tea.ModAlt))
	}
	slot, ok := m.tabSlotAt(x)
	if !ok {
		return nil
	}
	if slot.control != 0 {
		if msg.Button == tea.MouseLeft {
			count := len(m.tabs)
			m.tabStart = min(max(0, count-1), max(0, m.tabStart+slot.control))
		}
		return nil
	}
	m.lastClickKey = ""
	if msg.Button == tea.MouseMiddle || msg.Button == tea.MouseLeft && msg.Y == m.mainY() &&
		x >= slot.x+slot.width-3 && (slot.index == m.activeTab || slot.contains(m.tabHoverColumn())) {
		return m.closeTabAt(slot.index)
	}
	m.activateTab(slot.index)
	return nil
}

func (m *Model) tabBar() string {
	w := m.mainWidth()
	hoverX := m.tabHoverColumn()
	text := ""
	x := 0
	for _, slot := range m.tabLayout() {
		text += row("", slot.x-x, m.colors.Foreground, m.colors.Panel)
		if slot.control != 0 {
			glyph := " " + m.symbol(symbolLeft) + " "
			if slot.control > 0 {
				glyph = " " + m.symbol(symbolRight) + " "
			}
			text += row(glyph, slot.width, theme.Readable(m.colors.Muted, m.colors.Panel), m.colors.Panel)
		} else {
			active := slot.index == m.activeTab
			hovered := slot.contains(hoverX)
			fg, bg := m.colors.TabInactiveForeground, m.colors.Panel
			if active {
				fg, bg = m.colors.TabActiveForeground, m.colors.TabActiveBackground
			} else if hovered {
				bg = m.colors.Hover
				if m.colors.HoverForeground != "" {
					fg = m.colors.HoverForeground
				}
				fg = theme.Readable(fg, bg)
			}
			t := m.tabs[slot.index]
			icon := fileicon.For(t.path(), m.nerd)
			glyph, color, preview := icon.Glyph, icon.Color, t.preview
			label := slot.label
			decoration := m.tabDecoration(slot.index)
			if decoration.status != 0 {
				fg = m.gitDecorationColor(decoration)
			}
			suffix := ""
			if decoration.status != 0 {
				suffix = " " + string(decoration.status)
			}
			if t.dirty() {
				suffix = " " + m.symbol(symbolDot)
			}
			label = ansi.Truncate(label, max(0, slot.width-7-ansi.StringWidth(suffix)), "…") + suffix
			label += strings.Repeat(" ", max(0, slot.width-7-ansi.StringWidth(label)))
			closeButton := "   "
			if active || hovered {
				closeButton = theme.TextStyle(m.colors.TabActiveForeground, bg).Render(" " + m.symbol(symbolClose) + " ")
			}
			divider := row(" ", 1, fg, bg)
			if m.colors.TabBorder != "" {
				divider = theme.Style(m.colors.TabBorder, bg).Render("│")
			}
			indicator := " "
			if active && !m.inactiveGroup {
				indicator = theme.Style(m.colors.TabActiveBorderTop, bg).Render("▎")
			}
			content := indicator + row(glyph, 2, color, bg) + theme.TextStyle(fg, bg).Italic(preview).Underline(m.monochrome && active).Render(label) + closeButton + divider
			text += row(content, slot.width, fg, bg)
		}
		x = slot.x + slot.width
	}
	if width := m.splitButtonWidth(); width > 0 {
		color := m.colors.Muted
		if hoverX >= w-width && hoverX < w {
			color = m.colors.Accent
		}
		return row(text, w-width, m.colors.Foreground, m.colors.Panel) + row(" "+m.symbol(symbolDiffSplit)+" ", width, color, m.colors.Panel)
	}
	return row(text, w, m.colors.Foreground, m.colors.Panel)
}

func (m *Model) fileDirty(path string) bool {
	path = filepath.Join(m.repo.Root, path)
	for tab := range m.allTabs {
		if tab.doc != nil && tab.doc.Path == path && tab.doc.Dirty() {
			return true
		}
	}
	return false
}

func (m *Model) hasDirtyTabs() bool {
	for t := range m.allTabs {
		if t.dirty() {
			return true
		}
	}
	return false
}
