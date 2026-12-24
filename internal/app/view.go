package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/diff"
	searchservice "github.com/foursmith/vl/internal/search"
	"github.com/foursmith/vl/internal/theme"
	"github.com/foursmith/vl/internal/ui"
)

func safe(text string) string {
	if strings.IndexFunc(text, unicode.IsControl) < 0 {
		return text
	}
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("    ")
		default:
			if !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}
func row(text string, width int, fg, bg string) string {
	return ui.Row(text, width, fg, bg)
}

func underlineRow(rendered, color string, startColumn int) string {
	var out strings.Builder
	var pen uv.Style
	underline := lipgloss.Color(color)
	column := 0
	for _, cell := range uv.NewStyledString(rendered).Lines(ansi.GraphemeWidth)[0] {
		style := cell.Style
		if column >= startColumn && style.Underline == uv.UnderlineNone {
			style.Underline = uv.UnderlineSingle
			style.UnderlineColor = underline
		}
		out.WriteString(style.Diff(&pen))
		out.WriteString(cell.Content)
		pen = style
		column += cell.Width
	}
	out.WriteString("\x1b[0m")
	return out.String()
}

const tabRow = 0
const editorContentRow = tabRow + 2
const editorGutterWidth = 7

func (m *Model) contentRow() int {
	if m.editorOnly {
		if m.showTabBar() {
			return m.mainY() + 1
		}
		return 0
	}
	return m.mainY() + editorContentRow
}

func (m *Model) bodyHeight() int    { return max(1, m.height-1) }
func (m *Model) contentHeight() int { return max(1, m.mainBottom()-m.contentRow()) }

// SetTerminalSize lets the first frame use the actual terminal dimensions.
func (m *Model) SetTerminalSize(width, height int) {
	m.imagePan = nil
	m.resizingSidebar = false
	m.resizingGroup = nil
	width, height = max(1, width), max(1, height)
	if m.width == width && m.height == height {
		return
	}
	preserveTop := m.editorWordWrap && m.editorViewportDetached()
	m.width, m.height = width, height
	m.resizeLayout(preserveTop)
}

func (m *Model) resize() {
	m.resizeLayout(m.editorWordWrap && m.editorViewportDetached())
}

func (m *Model) editorViewportDetached() bool {
	if !m.editing() {
		return false
	}
	t := &m.tabs[m.activeTab]
	line, column := t.doc.Position()
	row, _ := t.editorCaret(line, column)
	top := t.editorDisplayTop()
	return row < top || row >= top+m.contentHeight()
}

func (m *Model) resizeLayout(preserveEditorTop bool) {
	m.layoutGroups()
	m.minimapDrag = nil
	unchangedPosition := false
	if m.document() != nil {
		t := &m.tabs[m.activeTab]
		unchangedPosition = t.positionBaseline != nil && t.positionBaseline.Equal(documentPosition(*t))
	}
	m.hoverOnly = false
	m.renderFrame = frameCache{}
	m.pickerFilter = pickerFilterCache{}
	m.syncPicker()
	m.renderDiff()
	m.ensureSidebar()
	m.clampSearch()

	if preserveEditorTop && m.editing() {
		t := &m.tabs[m.activeTab]
		m.syncEditorRows(t)
		m.clampEditorScroll(t)
	} else {
		m.ensureEditor()
	}
	// Layout adjustments alone do not make an untouched position worth saving.
	if unchangedPosition {
		m.tabs[m.activeTab].capturePosition()
	}
	for p := range m.visibleGroups {
		p.ensureTabVisible()
	}
}

type scrollRegion uint8

const (
	scrollEditor scrollRegion = iota + 1
	scrollDiff
	scrollSidebar
	scrollUnchanged
)

// Local interactions can keep regions whose inputs did not change.
type frameCache struct {
	content      []string
	sidebar      []string
	sidebarRows  sidebarRowCache
	sidebarCaret *tea.Cursor
	tabBar       string
	toolbar      string
	status       string
	sidebarPoint tea.Position
	view         tea.View
	key          hoverRenderKey
	reuseRegions bool
}

func (m *Model) scrollAt(msg tea.MouseWheelMsg) (scrollRegion, tea.Cmd) {
	if m.currentImage() != nil && m.imageContentAt(msg.X, msg.Y) {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.zoomImage(1.2, msg.X, msg.Y)
		case tea.MouseWheelDown:
			m.zoomImage(1/1.2, msg.X, msg.Y)
		}
		return 0, nil
	}
	delta := 3
	if msg.Button == tea.MouseWheelLeft || msg.Button == tea.MouseWheelUp {
		delta = -delta
	}
	if msg.Button == tea.MouseWheelLeft || msg.Button == tea.MouseWheelRight || msg.Mod.Contains(tea.ModShift) {
		if m.sidebarAt(msg.X) || m.minimapAt(msg.X, msg.Y) || !m.scrollHorizontal(delta) {
			return scrollUnchanged, nil
		}
		if m.editing() {
			return scrollEditor, nil
		}
		return scrollDiff, nil
	}
	if msg.Button != tea.MouseWheelUp && msg.Button != tea.MouseWheelDown {
		return scrollUnchanged, nil
	}
	if m.sidebarAt(msg.X) {
		l := m.sidebarList()
		if panel, ok := m.explorerPanelAt(msg.Y); ok {
			l = panel.list
		}
		if l.count > 0 && msg.Y >= l.start && msg.Y < l.start+l.height {
			top := *l.top
			*l.top += delta
			l.clampScroll()
			if *l.top != top {
				return scrollSidebar, nil
			}
		}
		return scrollUnchanged, nil
	}
	if m.editing() {
		t := &m.tabs[m.activeTab]
		top := t.editorDisplayTop()
		t.setEditorDisplayTop(top + delta)
		m.clampEditorScroll(t)
		if t.editorDisplayTop() == top {
			return scrollUnchanged, nil
		}
		return scrollEditor, nil
	}
	top := m.viewport.YOffset()
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	if m.viewport.YOffset() == top {
		return scrollUnchanged, cmd
	}
	return scrollDiff, cmd
}

func (f *frameCache) afterScroll(region scrollRegion) {
	switch region {
	case scrollEditor:
		f.content = nil
	case scrollDiff:
		f.content, f.status = nil, ""
	case scrollSidebar:
		f.sidebar, f.sidebarCaret, f.status = nil, nil, ""
	case scrollUnchanged:
		f.reuseRegions = true
		return
	default:
		*f = frameCache{}
		return
	}
	f.view = tea.View{}
	f.reuseRegions = true
}

type hoverRenderKey struct {
	row, panelRow         int
	tab                   int
	menu                  *contextMenu
	menuSelected, menuTop int
	picker                int
	findX                 int
	findY                 int
	statusX               int
	hint                  string
	divider               bool
	groupHover            *editorGrid
	groupTabX             int
	diffButtons           diffButtons
}

func (m *Model) View() tea.View {
	if m.width < 30 || m.height < 8 {
		v := tea.NewView(row(m.tr("Resize terminal to at least 30 × 8"), m.width, m.colors.Foreground, m.colors.Background))
		v.AltScreen = true
		v.BackgroundColor = lipgloss.Color(m.colors.Panel)
		return v
	}
	key := hoverRenderKey{
		row: m.hoveredSidebarRow(), panelRow: m.hoveredExplorerPanelRow(), hint: m.hoverHint(),
		tab:         m.hoveredTab(),
		picker:      m.hoveredPickerIndex(),
		divider:     m.sidebarDividerAt(m.hoverX, m.hoverY),
		diffButtons: m.hoveredDiffButtons(),
	}
	if n := m.gridAt(m.hoverX, m.hoverY); n != nil && m.contextMenu == nil && m.modal == "" {
		if n.group == nil {
			key.groupHover = n
		} else if n.group != m.editorGroup && m.hoverY == n.bounds.Min.Y {
			key.groupHover, key.groupTabX = n, m.hoverX
		}
	}
	if menu := m.contextMenu; menu != nil {
		key.menu, key.menuSelected, key.menuTop = menu, menu.selected, menu.top
	}
	if m.fileFindAt(m.hoverX, m.hoverY) {
		key.findX, key.findY = m.hoverX+1, m.hoverY+1
	}
	if m.hoverY == m.height-1 {
		key.statusX = m.hoverX + 1
	}
	frame := &m.renderFrame
	if (m.hoverOnly || frame.reuseRegions) && frame.view.Content != "" && frame.key == key {
		return frame.view
	}
	if !m.hoverOnly && !frame.reuseRegions {
		*frame = frameCache{}
	}
	sidebarPoint := tea.Position{X: -1, Y: -1}
	if m.sidebarAt(m.hoverX) {
		sidebarPoint = tea.Position{X: m.hoverX, Y: m.hoverY}
	}
	if m.sideShown() && (frame.sidebar == nil || frame.sidebarPoint != sidebarPoint) {
		m.inputCaret = nil
		frame.sidebar = m.renderSidebar(&frame.sidebarRows)
		frame.sidebarCaret = m.inputCaret
		frame.sidebarPoint = sidebarPoint
	}
	m.inputCaret = frame.sidebarCaret
	if !m.mainShowsSidebar() {
		if frame.content == nil {
			frame.content = m.contentLines()
		}
		if m.showTabBar() {
			if frame.tabBar == "" || frame.key.tab != key.tab || frame.key.hint != key.hint {
				frame.tabBar = m.tabBar()
			}
			if frame.toolbar == "" {
				frame.toolbar = m.contentToolbar()
			}
		}
	}
	lines := m.composeBody(frame, key)
	if frame.status == "" || frame.key.hint != key.hint || frame.key.statusX != key.statusX {
		frame.status = m.statusLine()
	}
	lines = append(lines, frame.status)
	cursor := m.editorCursor()
	if m.pathCompletion != nil {
		lines = m.pathCompletionOverlay(lines, cursor)
	}
	if m.modal != "" {
		lines = m.overlay(lines)
	}
	if m.contextMenu != nil {
		lines = m.contextMenuOverlay(lines)
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	// Terminal padding sits outside painted cells and should match the chrome.
	v.BackgroundColor = lipgloss.Color(m.colors.Panel)
	v.MouseMode = tea.MouseModeAllMotion
	v.ReportFocus = true
	v.Cursor = cursor
	if m.inputCaret != nil && m.contextMenu == nil {
		v.Cursor = m.inputCaret
	}
	frame.view, frame.key = v, key
	return v
}

func (m *Model) composeBody(frame *frameCache, key hoverRenderKey) []string {
	if m.mainShowsSidebar() {
		return m.sidebarLinesWidth(m.mainWidth())
	}
	lines := m.paneLines(frame, key)
	if m.grid != nil && !m.compactGroups {
		lines = m.renderGrid(m.grid, lines)
	}
	if m.sideShown() {
		glyph, color := " ", ""
		if m.colors.Accent != "" && (m.resizingSidebar || key.divider) {
			glyph, color = "│", m.colors.Accent
		}
		divider := row(glyph, 1, color, m.colors.Background)
		tabDivider := row(glyph, 1, color, m.colors.Panel)
		for y := range lines {
			separator := divider
			if y == tabRow {
				separator = tabDivider
			}
			if m.sidebarRight {
				lines[y] += separator + frame.sidebar[y]
			} else {
				lines[y] = frame.sidebar[y] + separator + lines[y]
			}
		}
	}
	return lines
}

func (m *Model) paneLines(frame *frameCache, key hoverRenderKey) []string {
	mapRows, mapGutter, mapTop, mapEnd := m.minimapRows()
	var emptyMinimap minimapRow
	if len(mapGutter) != 0 && len(mapRows) == 0 {
		emptyMinimap = minimapRow{
			normal: row("", m.minimapColumns(), m.colors.Foreground, m.colors.MinimapBackground),
			active: row("", m.minimapColumns(), m.colors.Foreground, m.colors.MinimapSlider),
		}
	}
	find := m.fileFindLines()
	findOffset := m.fileFindX() - m.mainX()
	contentRow := m.contentRow()
	height := m.mainBottom() - m.mainY()
	lines := make([]string, height, height+1)
	for i := range lines {
		y := i + m.mainY()
		index := y - contentRow
		var line string
		switch {
		case index >= 0:
			line = frame.content[index]
		case y == m.mainY():
			line = frame.tabBar
		default:
			line = frame.toolbar
		}
		if key.diffButtons.visible {
			glyph := "+"
			if m.diffStaged {
				glyph = "−"
			}
			line = m.drawDiffButton(line, y, key.diffButtons.discard, "→")
			line = m.drawDiffButton(line, y, key.diffButtons.stage, glyph)
		}
		if index >= 0 && index < len(find) {
			line = row(ansi.Cut(line, 0, findOffset), findOffset, m.colors.Foreground, m.colors.Background) + find[index]
		}
		var mapMarker, mapContent string
		if index >= 0 && index < len(mapGutter) {
			mapRow := emptyMinimap
			if index < len(mapRows) {
				mapRow = mapRows[index]
			}
			mapMarker, mapContent = mapGutter[index], mapRow.normal
			if index >= mapTop && index < mapEnd {
				mapContent = mapRow.active
			}
		}
		lines[i] = line + mapMarker + mapContent
	}
	return lines
}

func (m *Model) editorCursor() *tea.Cursor {
	if !m.editing() && m.diffOpen {
		return m.reviewCursor()
	}
	if !m.editing() || m.sidebar || m.fileFindFocused() || m.modal != "" || m.contextMenu != nil {
		return nil
	}
	t := &m.tabs[m.activeTab]
	line, col := t.doc.Position()
	row, cell := t.editorCaret(line, col)
	y := row - t.editorDisplayTop()
	sticky := m.editorStickyRows()
	if index := slices.Index(sticky, line); index >= 0 && row == t.editorDisplayRow(line) {
		y = index
	} else if y < len(sticky) {
		return nil
	}
	x := editorGutterWidth + cell
	if x < editorGutterWidth || x >= m.editorWidth() || y < 0 || y >= m.contentHeight() || m.fileFindAt(m.mainX()+x, m.contentRow()+y) {
		return nil
	}
	shape, blink := tea.CursorBar, true
	if !m.textInserting() {
		shape, blink = tea.CursorBlock, false
	}
	return &tea.Cursor{Position: tea.Position{X: m.mainX() + x, Y: m.contentRow() + y}, Shape: shape, Blink: blink, Color: lipgloss.Color(m.colors.Foreground)}
}

func (m *Model) contentLines() []string {
	if m.editing() {
		return m.editorLines()
	}
	var content []string
	if m.currentImage() != nil {
		content = m.imageLines()
	} else if m.patch.Raw != "" {
		content = m.diffView()
	} else if m.welcomeVisible() {
		content = m.welcomeLines()
	} else {
		message := m.tr("No changes in this diff")
		if m.section == changes && len(m.snapshot.Changes) == 0 {
			message = m.tr("Working tree clean")
		}
		if m.diffLoading {
			message = ""
		}
		content = make([]string, m.contentHeight())
		middle := max(0, m.contentHeight()/2-2)
		if message != "" {
			content[middle] = theme.Style(m.colors.Foreground, m.colors.Background).Render("  " + message)
		}
	}
	w := m.mainWidth()
	lines := make([]string, m.contentHeight())
	for i := range lines {
		text := ""
		if i < len(content) {
			text = content[i]
		}
		lines[i] = row(text, w, m.colors.Foreground, m.colors.Background)
	}
	return lines
}

type diffLayoutKey struct {
	raw, path string
	split     bool
}

func (m *Model) renderDiff() {
	w, height := m.mainWidth(), m.contentHeight()
	topRow, _, topRight, anchor := m.diffScreenPosition(m.viewport.YOffset())
	screenForAnchor := func(row int, right bool) int {
		if anchor != nil && m.diffWrapping() {
			screen, _ := m.diffCaret(row, anchor.columnStart, right)
			return screen
		}
		return m.diffScreenPaneRow(row, right)
	}
	m.viewport.SetWidth(w)
	heightChanged := m.viewport.Height() != height
	m.viewport.SetHeight(height)
	if m.images != nil {
		m.diffRows, m.diffRowHunks = nil, nil
		m.diffScreenLayout = nil
		m.diffSelection = diffSelection{}
		m.diffHunk = -1
		m.viewport.SetContent("")
		return
	}
	key := diffLayoutKey{m.patch.Raw, m.diffPath, m.splitDiff()}
	if m.diffRows != nil && m.diffLayout == key {
		changed := m.syncDiffLayout()
		m.clampDiffHorizontal()
		if changed || heightChanged {
			m.setDiffScrollRows()
		}
		if changed {
			m.viewport.SetYOffset(screenForAnchor(topRow, topRight))
		}
		return
	}
	var topLine *diff.Line
	if m.diffScreenLayout != nil && m.diffLayout.split != key.split {
		topLine = m.selectionLine(topRow, topRight)
	}
	m.diffLayout = key
	m.diffScreenLayout = nil
	m.diffSelection = diffSelection{}
	m.diffDrag = nil
	metrics := m.measurePatch()
	largest := metrics.largest
	m.diffWidth = metrics.width
	m.diffRows = make([]diff.Pair, 0, len(m.patch.Lines))
	m.diffRowHunks = make([]int, 0, len(m.patch.Lines))
	hidden := func(line *diff.Line) bool {
		if m.diffPath == "" || line == nil {
			return false
		}
		if m.diffPR.Number != 0 && len(m.patch.Hunks) == 0 {
			return strings.HasPrefix(line.Text, "diff --git ")
		}
		if line.Kind != diff.Header {
			return false
		}
		for _, prefix := range []string{"diff --git ", "index ", "--- ", "+++ ", "new file mode ", "deleted file mode ", "old mode ", "new mode ", "similarity index ", "dissimilarity index ", "rename from ", "rename to ", "copy from ", "copy to "} {
			if strings.HasPrefix(line.Text, prefix) {
				return true
			}
		}
		return false
	}
	appendRow := func(pair diff.Pair) {
		m.diffRows = append(m.diffRows, pair)
		m.diffRowHunks = append(m.diffRowHunks, pair.Hunk)
	}
	appendFold := func(index int) {
		if index >= len(m.contextFolds) || m.contextFolds[index].Count == 0 {
			return
		}
		fold := &m.contextFolds[index]
		fold.start = len(m.diffRows)
		if fold.lines == nil {
			appendRow(diff.Pair{Left: &diff.Line{Kind: diff.Fold, Hunk: index}, Hunk: -1})
			return
		}
		for i := range fold.lines {
			line := &fold.lines[i]
			m.diffWidth = max(m.diffWidth, ansi.StringWidth(expandTabs(line.Text[1:])))
			appendRow(diff.Pair{Left: line, Right: line, Hunk: -1})
		}
	}
	appendPatchRow := func(pair diff.Pair) {
		if pair.Left != nil && pair.Left.Kind == diff.HunkHeader {
			appendFold(pair.Hunk)
			return
		}
		if !hidden(pair.Left) {
			appendRow(pair)
		}
	}
	if key.split {
		for _, pair := range metrics.Pairs {
			appendPatchRow(pair)
		}
	} else {
		for i := range m.patch.Lines {
			line := &m.patch.Lines[i]
			appendPatchRow(diff.Pair{Left: line, Hunk: line.Hunk})
		}
	}
	foldWidth := 0
	if tail := len(m.contextFolds) - 1; tail >= 0 {
		fold := m.contextFolds[tail]
		appendFold(tail)
		largest = max(largest, fold.Old+fold.Count-1, fold.New+fold.Count-1)
		foldWidth = 1
	}
	m.diffGutter = max(4, len(fmt.Sprint(largest))+foldWidth) + 2
	m.syncDiffLayout()
	m.clampDiffHorizontal()
	m.setDiffScrollRows()
	top := m.diffScreenRow(topRow)
	if topLine != nil {
		for i, pair := range m.diffRows {
			if pair.Left == topLine || pair.Right == topLine {
				top = screenForAnchor(i, key.split && pair.Right == topLine)
				break
			}
		}
	}
	m.viewport.SetYOffset(top)
	m.rebuildReview()
}

func (m *Model) nextHunk(delta int) {
	if m.images != nil || len(m.patch.Hunks) == 0 {
		return
	}
	m.diffHunk = min(max(0, m.diffHunk+delta), len(m.patch.Hunks)-1)
	first, top := -1, m.diffScreenCount()
	for i, hunk := range m.diffRowHunks {
		if hunk == m.diffHunk {
			if first < 0 {
				first = i
			}
			top = min(top, m.diffScreenRow(i))
		}
	}
	if first >= 0 {
		m.viewport.SetYOffset(top)
		m.reviewToRow(first)
	}
}

func (m *Model) ensureEditor() {
	if m.document() == nil {
		return
	}
	t := &m.tabs[m.activeTab]
	line, col := t.doc.Position()
	t.revealFold(line)
	m.syncEditorRows(t)
	cursorRow, cell := t.editorCaret(line, col)
	top := t.editorDisplayTop()
	if cursorRow < top {
		t.setEditorDisplayTop(cursorRow)
	} else if cursorRow >= top+m.contentHeight() {
		t.setEditorDisplayTop(cursorRow - m.contentHeight() + 1)
	}
	m.clampEditorScroll(t)
	m.revealEditorRow(line, cursorRow)
	if t.wrap == nil {
		w := max(1, m.editorWidth()-editorGutterWidth)
		if cell < 0 {
			t.left += cell
		} else if cell >= w {
			t.left += cell - w + 1
		}
	}
	m.ensureTabVisible()
}

// Allow scrolling the last text row to the middle while keeping any trailing image reachable.
func (m *Model) clampEditorScroll(t *tab) {
	top, limit := t.editorDisplayTop(), m.editorMaxTop(t)
	if t.wrap == nil || top > limit {
		t.setEditorDisplayTop(min(top, limit))
	}
}

func (m *Model) editorMaxTop(t *tab) int {
	height := m.contentHeight()
	lastRow := t.editorLastTextRow()
	maxTop := max(0, lastRow-height/2)
	if cache := t.markdownImages; cache != nil && len(cache.blocks) > 0 {
		last := cache.blocks[len(cache.blocks)-1]
		maxTop = max(maxTop, last.first+last.region.Rows-height)
	}
	return maxTop
}

// displayCluster is shared by painting, cursor scrolling and mouse hit testing.
func displayCluster(cluster string, visual int) string {
	if len(cluster) == 1 && cluster[0] >= 32 && cluster[0] < 127 {
		return cluster
	}
	if cluster == "\t" {
		return strings.Repeat(" ", 4-visual%4)
	}
	if strings.IndexFunc(cluster, unicode.IsControl) >= 0 {
		cluster = safe(cluster)
	}
	if cluster == "" {
		return " "
	}
	if ansi.StringWidth(cluster) == 0 {
		return "◌" + cluster
	}
	return cluster
}

func expandTabs(text string) string {
	var b strings.Builder
	col := 0
	iter := graphemes.FromString(text)
	for iter.Next() {
		cluster := iter.Value()
		display := displayCluster(cluster, col)
		b.WriteString(display)
		col += ansi.StringWidth(display)
	}
	return b.String()
}

// Document-wide changes invalidate the cache. Cursor and sticky styling
// are keyed per row so movement can reuse the rest of the viewport.
type editorRenderKey struct {
	flashRevision                             uint64
	findOptions                               searchservice.Options
	text                                      string
	selectionStart, selectionEnd, width, left int
	wrap                                      *editorWrapLayout
}

type editorRowID struct {
	line, segment int
	sticky        bool
}

type editorRowKey struct {
	activeLine, current, stickyBorder bool
	guideColumn                       int
	guideColor                        string
	gitMark                           byte
}

type editorRenderedRow struct {
	key  editorRowKey
	text string
}

func (m *Model) editorLines() []string {
	width, height := m.editorWidth(), m.contentHeight()
	textWidth := max(1, width-editorGutterWidth)
	t := &m.tabs[m.activeTab]
	d := t.doc
	source := d.Lines()
	highlights := t.highlightRows(source)
	tableRows := t.tableRows()
	line, column := d.Position()
	cursorSegment := t.editorSegmentIndex(line, column)
	a, b := d.Selection()
	guides := t.editorGuides(source)
	flash := m.flash
	if !m.flashValid() {
		flash = nil
	}
	var bracket bracketGuide
	if a == b && flash == nil {
		bracket = guides.activeBracket(d.Cursor, m.colors)
	}
	sticky := m.editorStickyRows()
	findOptions := m.findWidget.matchOptions()
	if m.findHidden {
		findOptions = searchservice.Options{}
	}
	key := editorRenderKey{findOptions: findOptions, flashRevision: m.flashRevision, text: d.Text, width: width, left: t.left, wrap: t.wrap}
	if a != b {
		key.selectionStart, key.selectionEnd = a, b
	}
	if t.renderedRows == nil || t.renderKey != key {
		t.renderKey = key
		t.renderedRows = make(map[editorRowID]editorRenderedRow, height)
	}
	top := t.editorDisplayTop()
	for id := range t.renderedRows {
		display := t.editorDisplayRow(id.line) + id.segment
		if id.sticky && !slices.Contains(sticky, id.line) || !id.sticky && (display < top+len(sticky) || display >= top+height) {
			delete(t.renderedRows, id)
		}
	}
	lines := make([]string, 0, height)
	var blank string
	currentRow := -1
	matchLine := -1
	var matches [][2]int
	for y := 0; y < height; y++ {
		i, image, index, isSticky := t.editorViewportRow(top, y, sticky)
		if image != nil {
			content := ""
			if image.image == nil {
				content = m.markdownRemoteImageRow(t.markdownImages, image, index)
			} else if mdRows := image.image.regionRows(image.region); index <= len(mdRows) {
				content = mdRows[index-1]
			}
			lines = append(lines, row("", editorGutterWidth, m.colors.Foreground, m.colors.Background)+row(content, textWidth, m.colors.Foreground, m.colors.Background))
			continue
		}
		if i >= len(source) {
			if blank == "" {
				blank = row("", width, m.colors.Foreground, m.colors.Background)
			}
			lines = append(lines, blank)
			continue
		}
		highlightCurrentLine := i == line && index == cursorSegment && a == b
		if highlightCurrentLine && !isSticky {
			currentRow = y
		}
		id := editorRowID{line: i, segment: index, sticky: isSticky}
		rowKey := editorRowKey{activeLine: i == line && index == 0, current: highlightCurrentLine, stickyBorder: isSticky && y == len(sticky)-1}
		if index == 0 {
			rowKey.gitMark = t.editorDiff.mark(d.Document, i, len(source))
		}
		left, byteStart, byteEnd, visual, runeIndex := t.left, 0, len(source[i]), 0, 0
		if segment := t.editorSegmentAt(i, index); segment != nil {
			left, byteStart, byteEnd = segment.left, segment.byteStart, segment.byteEnd
			visual, runeIndex = segment.cellStart, segment.columnStart
		}
		var rowBracket bracketGuide
		if !isSticky && bracket.color != "" && bracket.column >= left && i > bracket.start && i < bracket.end {
			rowBracket = bracket
			rowKey.guideColumn, rowKey.guideColor = bracket.column, bracket.color
		}
		if rendered, ok := t.renderedRows[id]; ok && rendered.key == rowKey {
			lines = append(lines, rendered.text)
			continue
		}
		offset := d.LineOffset(i)
		gutterBG := m.colors.Background
		if isSticky {
			gutterBG = m.colors.StickyBackground
		}
		bg := gutterBG
		if highlightCurrentLine {
			bg = m.colors.CurrentLine
		}
		foldedLines := 0
		for _, fold := range t.folds {
			if fold.start == i {
				foldedLines = fold.end - fold.start
				bg = theme.Composite(m.colors.FoldBackground, bg)
				gutterBG = bg
				break
			}
		}
		var text, run strings.Builder
		runFG, runBG, runUnderline := "", "", ""
		var runFont theme.FontStyle
		flush := func() {
			if run.Len() == 0 {
				return
			}
			style := theme.CodeStyle(runFG, runBG, runUnderline, runFont)
			text.WriteString(style.Render(run.String()))
			run.Reset()
		}
		appendRun := func(s, fg, bg, underline string, font theme.FontStyle) {
			if fg != runFG || bg != runBG || underline != runUnderline || font != runFont {
				flush()
				runFG, runBG, runUnderline, runFont = fg, bg, underline, font
			}
			run.WriteString(s)
		}
		if matchLine != i {
			matches = m.fileSearchRowRanges(d, i)
			matchLine = i
		}
		spans := highlights.at(i)
		padding := tableRows[i]
		if t.wrap == nil && len(padding) == 0 && d.PlainASCII(i) {
			byteStart = min(left, byteEnd)
			visual, runeIndex = byteStart, byteStart
		}
		matchIndex, spanIndex := 0, 0
		if runeIndex > 0 {
			matchIndex = sort.Search(len(matches), func(j int) bool { return matches[j][1] > runeIndex })
			spanIndex = sort.Search(len(spans), func(j int) bool { return spans[j].End > runeIndex })
		}
		right := left + textWidth
		iter := graphemes.FromString(source[i][byteStart:byteEnd])
		for iter.Next() {
			cluster := iter.Value()
			j := runeIndex
			runeIndex += utf8.RuneCountInString(cluster)
			gapStart := visual
			if gapStart >= right {
				break
			}
			visual += padding[byteStart+iter.Start()]
			start := visual
			s := displayCluster(cluster, visual)
			visual += ansi.StringWidth(s)
			if visual <= left {
				continue
			}
			if start < left {
				s = strings.Repeat(" ", visual-left)
			}
			fg := m.colors.Foreground
			cellBG := bg
			var font theme.FontStyle
			for spanIndex < len(spans) && j >= spans[spanIndex].End {
				spanIndex++
			}
			inSpan := spanIndex < len(spans) && j >= spans[spanIndex].Start
			if inSpan {
				fg = spans[spanIndex].Color
				font = spans[spanIndex].Font
				if spans[spanIndex].Background != "" {
					cellBG = theme.Composite(spans[spanIndex].Background, bg)
				}
			}
			if depth, ok := guides.bracketDepth(offset + j); ok && (!inSpan || !spans[spanIndex].IgnoreBrackets) {
				if color := m.colors.BracketColor(depth); color != "" {
					fg = color
				}
			}
			for matchIndex < len(matches) && matches[matchIndex][1] <= j {
				matchIndex++
			}
			searchMatch := matchIndex < len(matches) && matches[matchIndex][0] < runeIndex
			selected := offset+j >= a && offset+j < b
			if selected {
				if m.colors.EditorSelection != "" {
					cellBG = theme.Composite(m.colors.EditorSelection, cellBG)
				}
				if m.colors.EditorSelectionForeground != "" {
					fg = m.colors.EditorSelectionForeground
				}
			}
			underline := ""
			if searchMatch {
				fg, cellBG, underline = m.colors.FindColors(fg, cellBG, selected)
			}
			if flash != nil && flash.matches[offset+j] {
				cellBG = m.colors.PopupSelection
				if label := flash.marks[offset+j]; label != "" {
					s = label + strings.Repeat(" ", max(0, ansi.StringWidth(s)-1))
					fg = m.colors.Background
					cellBG = m.colors.Accent
					font = theme.Bold
				}
			}
			if gap := min(start, right) - max(gapStart, left); gap > 0 {
				appendRun(strings.Repeat(" ", gap), fg, cellBG, underline, font)
			}
			if start >= right {
				break
			}
			appendRun(s, fg, cellBG, underline, font)
		}
		selectedEOL := offset+d.LineRuneCount(i) >= a && offset+d.LineRuneCount(i) < b
		lastSegment := byteEnd == len(source[i])
		if selectedEOL && lastSegment && visual >= left && visual < right {
			selectionBG := bg
			if m.colors.EditorSelection != "" {
				selectionBG = theme.Composite(m.colors.EditorSelection, bg)
			}
			fg := m.colors.Foreground
			if m.colors.EditorSelectionForeground != "" {
				fg = m.colors.EditorSelectionForeground
			}
			appendRun(" ", fg, selectionBG, "", 0)
		}
		flush()
		if foldedLines > 0 && lastSegment {
			text.WriteString(theme.TextStyle(m.colors.Accent, bg).Render(" … " + m.tr("%d lines", foldedLines)))
		}
		numberColor := m.colors.LineNumber
		if rowKey.activeLine {
			numberColor = m.colors.LineNumberActive
		}
		number := fmt.Sprintf("%*d", editorGutterWidth-2, i+1)
		if foldedLines > 0 && index == 0 {
			numberColor = m.colors.Accent
		}
		marker, markerColor := " ", numberColor
		switch rowKey.gitMark {
		case '+':
			marker, markerColor = "+", m.colors.GutterAdded
		case '~':
			marker, markerColor = "~", m.colors.GutterModified
		case '-':
			marker, markerColor = "-", m.colors.GutterDeleted
		}
		if index > 0 {
			number = strings.Repeat(" ", editorGutterWidth-2)
		} else if foldedLines > 0 {
			if number[0] == ' ' {
				number = ">" + number[1:]
			} else if rowKey.gitMark == 0 {
				marker = ">"
			}
		}
		gutter := theme.TextStyle(numberColor, gutterBG).Render(number) +
			row(marker, 1, markerColor, gutterBG) + row("", 1, numberColor, gutterBG)
		rendered := gutter + row(text.String(), textWidth, m.colors.Foreground, bg)
		// Both segments already have a full background and the expected width.
		// Six-digit line numbers extend the gutter and still need clipping.
		if i >= 99999 || width < editorGutterWidth+1 {
			rendered = row(rendered, width, m.colors.Foreground, m.colors.Background)
		}
		rendered = guides.decorate(rendered, i, editorGutterWidth, left, rowBracket, m.colors)
		if rowKey.stickyBorder {
			rendered = underlineRow(rendered, theme.Composite(m.colors.StickyBorder, m.colors.StickyBackground), 0)
		}
		t.renderedRows[id] = editorRenderedRow{key: rowKey, text: rendered}
		lines = append(lines, rendered)
	}

	if currentRow >= 0 && m.colors.CurrentLineBorder != "" {
		border := theme.Composite(m.colors.CurrentLineBorder, m.colors.Background)
		lines[currentRow] = underlineRow(lines[currentRow], border, editorGutterWidth)
		// The previous text row's underline draws the top edge without moving content.
		if currentRow > len(sticky) {
			if _, image, _ := t.editorDisplayAt(top + currentRow - 1); image == nil {
				lines[currentRow-1] = underlineRow(lines[currentRow-1], border, editorGutterWidth)
			}
		}
	}
	return lines
}

func (m *Model) overlay(base []string) []string {
	if m.isPicker() {
		return m.pickerOverlay(base)
	}
	l := m.dialogLayout()
	frame := ui.Frame{Width: l.width, Border: theme.Style(m.colors.PopupBorder, m.colors.Panel), Title: l.title}
	return m.composeOverlay(base, frame.Render(l.content), l.x, l.y)
}

func (m *Model) click(msg tea.MouseClickMsg) tea.Cmd {
	if m.showTabBar() && msg.Y == m.mainY() && msg.X >= m.mainX() && msg.X < m.mainX()+m.mainWidth() && !m.mainShowsSidebar() && (msg.Button == tea.MouseLeft || msg.Button == tea.MouseMiddle) {
		return m.clickTab(msg)
	}
	if msg.Button != tea.MouseLeft {
		return nil
	}
	if msg.Y == m.height-1 {
		return m.clickStatus(msg.X)
	}
	if m.sidebarAt(msg.X) {
		return m.clickSidebar(msg)
	}
	if m.fileFindAt(msg.X, msg.Y) {
		return m.clickFileFind(msg.X-m.mainX(), msg.Y-m.contentRow())
	}
	if !m.editorOnly && !m.mainShowsSidebar() && msg.Y == m.contentRow()-1 {
		return m.clickContentToolbar(msg.X - m.mainX())
	}
	if msg.Y < 0 || msg.Y >= m.mainBottom() {
		return nil
	}
	if cmd, handled := m.clickDiffButton(msg); handled {
		return cmd
	}
	if cmd, handled := m.clickDiffFold(msg); handled {
		return cmd
	}
	m.focusEditor()
	m.blurFileFind()
	m.lastClickKey = ""
	if m.minimapAt(msg.X, msg.Y) {
		m.beginMinimapDrag(msg.Y)
		return nil
	}
	if m.welcomeVisible() {
		return m.clickWelcome(msg)
	}
	if msg.Y >= m.contentRow() && msg.Y < m.mainBottom() {
		if msg.Mod == 0 {
			if cmd, handled := m.clickMarkdownRemoteImage(msg.X-m.mainX(), msg.Y-m.contentRow()); handled {
				return cmd
			}
		}
		m.beginTextDrag(msg)
		if !m.editing() && m.diffOpen {
			if hunk := m.diffHunkAtScreen(m.viewport.YOffset() + msg.Y - m.contentRow()); hunk >= 0 {
				m.diffHunk = hunk
			}
		}
	}
	return nil
}
