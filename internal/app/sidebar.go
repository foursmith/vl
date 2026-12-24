package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/fileicon"
	"github.com/foursmith/vl/internal/theme"
)

type navigationItem struct {
	x, width int
	glyph    string
	section  section
}

var sidebarTabs = [...]struct {
	section section
	icon    uiSymbol
	command commandID
}{
	{explorer, symbolExplorer, commandExplorer},
	{search, symbolSearch, commandSearch},
	{changes, symbolBranch, commandChanges},
	{history, symbolHistory, commandHistory},
	{pullRequests, symbolPullRequest, commandPullRequests},
}

const (
	headerHeight           = 2
	sidebarNavigationWidth = 4
)

// Monochrome sidebar headers reserve a cell for the focus marker.
func (m *Model) sidebarHeaderIndent() string {
	if m.monochrome {
		return " "
	}
	return ""
}

func (m *Model) sidebarAt(x int) bool {
	if m.sideShown() {
		start := m.sideX() - sidebarLeftPadding
		return x >= start && x < start+m.sideWidth()
	}
	return x >= 0 && x < m.width && m.sidebar && m.sidebarVisible
}

func (m *Model) navigation() []navigationItem {
	items := make([]navigationItem, len(sidebarTabs))
	for index, tab := range sidebarTabs {
		items[index] = navigationItem{index * sidebarNavigationWidth, sidebarNavigationWidth, m.symbol(tab.icon), tab.section}
	}
	return items
}

func (m *Model) sidebarTabKey(k string) (bool, tea.Cmd) {
	if !m.sidebar || m.editorOnly {
		return false, nil
	}
	var step int
	switch k {
	case "tab":
		step = 1
	case "shift+tab":
		step = -1
	default:
		return false, nil
	}
	tabs := sidebarTabs
	for index, tab := range tabs {
		if tab.section != m.section {
			continue
		}
		m.navigationState = navigationState{}
		target := tabs[(index+step+len(tabs))%len(tabs)].section
		if target == search {
			return true, m.openSearchAt(2)
		}
		return true, m.selectSection(target)
	}
	return false, nil
}

func (m *Model) sidebarNavigationAt(x int) (section, bool) {
	// Move the hit area one cell left of the rendered slot.
	x++
	for _, item := range m.navigation() {
		if x >= item.x && x < item.x+item.width {
			return item.section, true
		}
	}
	return 0, false
}

type sidebarRowCache struct {
	previous, current map[int]string
}

func (c *sidebarRowCache) begin() {
	c.previous, c.current = c.current, c.previous
	if c.current == nil {
		c.current = make(map[int]string)
	} else {
		clear(c.current)
	}
}

func (m *Model) renderSidebar(cache *sidebarRowCache) []string {
	if !m.sideShown() {
		return nil
	}
	lines := m.renderSidebarWidth(m.sidebarContentWidth(), cache)
	gutter := row("", sidebarLeftPadding, m.colors.SideForeground, m.colors.Panel)
	for y := range lines {
		lines[y] = gutter + lines[y]
	}
	return lines
}

func (m *Model) hoveredSidebarRow() int {
	if m.resizingSidebar || m.modal != "" || m.hoverX < 0 || !m.sidebarAt(m.hoverX) || m.hoverY < headerHeight || m.hoverY >= m.bodyHeight() {
		return -1
	}
	return m.sidebarRowAt(m.hoverY)
}

func (m *Model) sidebarLinesWidth(w int) []string {
	return m.renderSidebarWidth(w, nil)
}

func (m *Model) renderSidebarWidth(w int, cache *sidebarRowCache) []string {
	if w == 0 {
		return nil
	}
	h := m.bodyHeight()
	var nav, navBottom strings.Builder
	inactive := theme.Readable(m.colors.NavigationInactiveForeground, m.colors.Panel)
	for _, item := range m.navigation() {
		active := item.section == m.section
		fg, bg := inactive, m.colors.Panel
		if active {
			fg = theme.Readable(m.colors.NavigationForeground, bg)
			if !m.monochrome && fg == inactive {
				bg = m.colors.SidebarSelection(true)
				fg = theme.Readable(m.colors.NavigationForeground, bg)
			}
		}
		badge := ""
		count := 0
		switch item.section {
		case changes:
			count = len(m.snapshot.Changes)
		case pullRequests:
			if !m.snapshot.NoRepository {
				count = m.openPullRequestCount
			}
		}
		if count > 0 {
			badge = strconv.Itoa(count)
			if count > 99 {
				badge = "99+"
			}
			badgeBackground := m.colors.SidebarSelection(true)
			badgeForeground := m.colors.SelectionForeground
			if badgeForeground == "" {
				badgeForeground = m.colors.SideForeground
			}
			badge = theme.Style(theme.Readable(badgeForeground, badgeBackground), badgeBackground).Render(badge)
		}
		glyph := ansi.Truncate(item.glyph, item.width, "")
		label := theme.Style(fg, bg).Underline(active && m.monochrome).Render(glyph)
		nav.WriteString(row(label, item.width, fg, bg))
		navBottom.WriteString(row(badge, item.width, fg, bg))
	}
	lines := []string{
		row(nav.String(), w, m.colors.SideForeground, m.colors.Panel),
		row(navBottom.String(), w, m.colors.SideForeground, m.colors.Panel),
	}
	if m.section == search {
		return m.searchLines(lines, w)
	}
	if state := m.repositoryEmptyState(); state.title != "" {
		return m.renderRepositoryEmptyState(state, lines, w)
	}
	if m.section == pullRequests && len(m.items) == 0 {
		for _, message := range m.pullRequestSidebarMessage() {
			for _, line := range strings.Split(ansi.Wrap(message, max(1, w-2), ""), "\n") {
				lines = append(lines, row(" "+line, w, m.colors.Muted, m.colors.Panel))
			}
		}
	}
	panels := m.explorerPanels()
	treeEnd := h
	if panels.count > 0 {
		treeEnd = panels.panels[0].header
	}
	hovered := m.hoveredSidebarRow()
	sticky := m.sidebarStickyRows()
	treeFocused := m.sidebar && !m.outlineHasFocus() && !m.fileHistoryHasFocus()
	if cache != nil {
		cache.begin()
	}
	var blank string
	for y := len(lines); y < treeEnd; y++ {
		i := m.sideTop + y - headerHeight
		if offset := y - headerHeight; offset < len(sticky) {
			i = sticky[offset]
		}
		if i >= len(m.items) {
			if blank == "" {
				blank = row("", w, theme.Readable(m.colors.SideForeground, m.colors.Panel), m.colors.Panel)
			}
			lines = append(lines, blank)
			continue
		}
		entry := m.items[i]
		// Repository headers always draw action buttons. Their style can
		// follow the pointer even when a different row is hovered.
		reuse := cache != nil && i != hovered && !entry.repoHeader
		if reuse {
			if rendered, ok := cache.previous[i]; ok {
				cache.current[i] = rendered
				lines = append(lines, rendered)
				continue
			}
		}
		text := ""
		fg, bg := m.colors.SideForeground, m.colors.Panel
		if i == hovered {
			bg = m.colors.Hover
		}
		if i == m.selected {
			bg = m.colors.SidebarSelection(treeFocused)
		}
		state := treeRowState{selected: i == m.selected, hovered: i == hovered}
		switch {
		case entry.repoHeader:
			text, fg = m.repositoryRow(entry, w, bg)
		case m.section == explorer || m.section == changes:
			text, fg = m.treeRow(entry, w, bg, state)
			if m.section == changes && i == hovered {
				text = m.changeActionRow(entry, text, w, fg, bg, state, m.changeRowActions(entry, w))
			}
		default:
			text, fg = m.historyRow(entry, w, bg)
		}
		if i == m.selected && m.monochrome && treeFocused {
			text = ">" + ansi.Cut(text, 1, w)
		}
		rendered := row(text, w, theme.Readable(fg, bg), bg)
		if reuse {
			cache.current[i] = rendered
		}
		lines = append(lines, rendered)
	}
	pad := func(end int) {
		if len(lines) < end && blank == "" {
			blank = row("", w, m.colors.SideForeground, m.colors.Panel)
		}
		for len(lines) < end {
			lines = append(lines, blank)
		}
	}
	for _, panel := range panels.panels[:panels.count] {
		lines = append(lines, m.explorerPanelHeader(panel, w))
		lines = panel.spec.render(m, lines, w, panel.list)
		pad(panel.header + 1 + panel.list.height)
	}
	return lines[:h]
}

type treeRowState struct{ selected, hovered bool }

func (m *Model) treeRow(entry item, w int, bg string, state treeRowState) (string, string) {
	if entry.header {
		fg := theme.Readable(m.colors.Muted, bg)
		return row(strings.Repeat("  ", entry.depth)+m.treeChevron(m.folderExpanded(entry))+" "+entry.label, w, fg, bg), fg
	}
	decoration := m.gitDecorationColor(entry)
	fg := m.colors.SideForeground
	if state.hovered && !state.selected && m.colors.HoverForeground != "" {
		fg = m.colors.HoverForeground
	}
	if state.selected {
		if m.sidebar {
			if m.colors.SelectionForeground != "" {
				fg = m.colors.SelectionForeground
			}
		} else if m.colors.InactiveSelectionForeground != "" {
			fg = m.colors.InactiveSelectionForeground
		}
	}
	rowForeground := fg
	// iconlabel.css clears decorations only for a focused selected list. An
	// inactive selection/hover changes the row's inherited color, not its label's
	// explicitly declared Git decoration.
	if m.section == explorer && (entry.status != 0 || entry.ignored) && !(state.selected && m.sidebar) {
		fg = decoration
	}

	padding := "  "
	if m.section == changes {
		padding = " "
	}
	if m.section == explorer {
		padding = ""
		if m.monochrome && m.sidebar && state.selected {
			padding = " " // The selection marker occupies this cell.
		}
	}
	indent := padding + strings.Repeat("  ", min(entry.depth, 10))
	path := entryPath(&entry)
	icon := fileicon.For(path, m.nerd)
	chevron := "  "
	if entry.folder != "" {
		chevronColor := rowForeground
		chevron = row(m.treeChevron(m.folderExpanded(entry)), 2, chevronColor, bg)
		icon = fileicon.Folder(entry.folder, m.folderExpanded(entry), m.nerd)
	}
	iconColor := icon.Color
	text := indent + chevron + row(icon.Glyph, 2, iconColor, bg) + safe(entry.label)
	marker := ""
	if entry.status != 0 && !entry.ignored {
		marker = string(entry.status)
		if entry.change != nil && entry.change.Gitlink {
			marker = "S"
		}
		if entry.folder != "" {
			marker = m.symbol(symbolDot)
		}
	}
	text = ansi.Truncate(text, max(0, w-3), "…")
	if marker != "" {
		markerColor := decoration
		if state.selected && m.sidebar && m.section == explorer {
			markerColor = fg
		}
		if entry.folder != "" {
			markerColor = theme.DecorationBubble(markerColor, bg)
		} else if m.section == explorer {
			markerColor = theme.DecorationBadge(markerColor, bg)
		}
		text += strings.Repeat(" ", max(1, w-2-ansi.StringWidth(text))) + theme.TextStyle(markerColor, bg).Render(marker)
	}
	return text, theme.Readable(fg, bg)
}

func (m *Model) clickSidebar(msg tea.MouseClickMsg) tea.Cmd {
	msg.X -= m.sideX()
	y := msg.Y
	if y >= 0 && y < headerHeight {
		if target, ok := m.sidebarNavigationAt(msg.X); ok {
			if target == search {
				return m.openSearch()
			}
			return m.selectSection(target)
		}
		return nil
	}
	if state := m.repositoryEmptyState(); state.title != "" {
		if m.repositoryEmptyButtonAt(state, msg.X, y) {
			return state.action()
		}
		return nil
	}
	if m.section == search {
		return m.clickSearch(msg.X, y)
	}
	if panel, ok := m.explorerPanelAt(y); ok {
		return m.clickExplorerPanel(panel, y)
	}
	m.outlineFocused = false
	w := m.sidebarContentWidth()
	i := m.sidebarRowAt(y)
	if y < headerHeight || i < 0 || i >= len(m.items) {
		return nil
	}
	var actions []rowAction
	var layout repositoryRowLayout
	if m.items[i].repoHeader {
		layout = m.layoutRepositoryRow(m.items[i], w)
		actions = layout.actions
		if m.section == pullRequests {
			if action := rowActionAt(actions, msg.X); action != nil {
				m.lastClickKey = ""
				if action.id == "filter" {
					return m.openPullRequestFilter()
				}
				return m.forceRefreshPullRequests()
			}
		}
	} else if m.section == changes && i == m.hoveredSidebarRow() {
		actions = m.changeRowActions(m.items[i], w)
	}
	entry := m.selectSidebarRow(i)
	if entry == nil {
		return nil
	}
	if msg.Mod.Contains(tea.ModAlt) && m.section == explorer && entry.file != "" {
		return m.openSideEntry(*entry)
	}
	if entry.repoHeader && layout.branchAt(msg.X) {
		m.lastClickKey = ""
		return m.openBranchPicker(entry.repository, "")
	}
	if m.section == history && entry.repoHeader {
		if action := rowActionAt(actions, msg.X); action != nil {
			m.lastClickKey = ""
			return m.runRepositoryRemoteAction(entry.repository, action.id)
		}
	}
	if m.section == changes {
		if action := rowActionAt(actions, msg.X); action != nil {
			m.lastClickKey = ""
			return m.runChangeRowAction(i, action.id)
		}
	}
	return m.clickSidebarEntry()
}

func (m *Model) gitDecorationColor(entry item) string {
	if entry.ignored {
		return m.colors.Ignored
	}
	if entry.status == '!' {
		return m.colors.GitConflicting
	}
	if entry.change != nil && entry.change.Gitlink {
		return m.colors.GitSubmodule
	}
	switch entry.status {
	case 'U':
		return m.colors.GitUntracked
	case 'A':
		return m.colors.GitAdded
	case 'R', 'C':
		return m.colors.GitRenamed
	case 'M', 'T':
		if entry.staged {
			return m.colors.GitStageModified
		}
		return m.colors.GitModified
	case 'D':
		if entry.staged {
			return m.colors.GitStageDeleted
		}
		return m.colors.GitDeleted
	}
	return m.colors.SideForeground
}
