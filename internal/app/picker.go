package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	searchservice "github.com/foursmith/vl/internal/search"
	"github.com/foursmith/vl/internal/theme"
	"github.com/foursmith/vl/internal/ui"
)

type pickerLayout struct {
	x, y, width, start, count int
}

const recentRemoveWidth = 3 // " × "

func (m *Model) pickerHeight() int { return min(16, max(1, m.bodyHeight()-m.modalTop()-4)) }

func (m *Model) hasPickerIgnoreToggle() bool {
	return !m.editorOnly && m.modal == "quick" && !m.commandPicker()
}

func (l pickerLayout) indexAt(x, y int) int {
	i := y - l.y - 3
	if x < l.x || x >= l.x+l.width || i < 0 || i >= l.count {
		return -1
	}
	return l.start + i
}

func (m *Model) hoveredPickerIndex() int {
	if !m.isPicker() {
		return -1
	}
	return m.pickerLayout(m.filteredActions()).indexAt(m.hoverX, m.hoverY)
}

func (m *Model) pickerLayout(rows []action) pickerLayout {
	w := min(96, m.width-4)
	return pickerLayout{(m.width - w) / 2, m.modalTop(), w, m.pickerTop, min(m.pickerHeight(), max(0, len(rows)-m.pickerTop))}
}

func (m *Model) pickerIgnoreControl(l pickerLayout) searchPanelControl {
	label := m.symbol(symbolIgnoreRules)
	width := max(2, ansi.StringWidth(label))
	return searchPanelControl{id: "ignore", label: label, x: l.x + l.width - 2 - width, y: l.y + 1, width: width, embedded: true}
}

func (m *Model) pickerIgnoreAt(l pickerLayout, x, y int) bool {
	if !m.hasPickerIgnoreToggle() {
		return false
	}
	c := m.pickerIgnoreControl(l)
	return y == c.y && x >= c.x && x < c.x+c.width
}

func (m *Model) pickerInput(l pickerLayout) (inputArea, int) {
	rowWidth := l.width - 2
	width := max(1, l.width-4)
	if m.hasPickerIgnoreToggle() {
		rowWidth = m.pickerIgnoreControl(l).x - l.x - 1
		width = max(1, rowWidth-3)
	}
	return inputArea{x: l.x + 2, y: l.y + 1, width: width}, rowWidth
}

func (m *Model) pickerOverlay(base []string) []string {
	rows := m.filteredActions()
	l := m.pickerLayout(rows)
	bg := m.colors.Panel
	w := l.width - 2
	frame := ui.Frame{Width: l.width, Border: theme.Style(m.colors.PopupBorder, bg)}
	input, inputWidth := m.pickerInput(l)
	controls := ""
	if m.hasPickerIgnoreToggle() {
		c := m.pickerIgnoreControl(l)
		controls = m.searchControlView(c, bg, !m.fileListIncludeIgnored, m.pickerIgnoreAt(l, m.hoverX, m.hoverY)) +
			row("", w-inputWidth-c.width, m.colors.InputForeground, bg)
	}
	box := []string{
		frame.Top(),
		frame.Line(row(" "+m.inputView(m.input, input), inputWidth, m.colors.InputForeground, bg) + controls),
		frame.Divider(),
	}
	hovered := l.indexAt(m.hoverX, m.hoverY)
	for index := l.start; index < l.start+l.count; index++ {
		box = append(box, frame.Line(m.pickerRow(rows[index], index, w, hovered)))
	}

	if len(rows) == 0 {
		message := m.tr("No matches")
		if m.modal == "quick" && !m.commandPicker() && m.fileListLoading && len(m.snapshot.Files) == 0 {
			message = m.tr("Loading…")
		} else if m.modal == "recent" && m.input.Value() == "" {
			message = m.tr("No recent workspaces")
		}
		box = append(box, frame.Line(row("  "+message, w, theme.Readable(m.colors.Muted, bg), bg)))
	}
	box = append(box, frame.Bottom())
	return m.composeOverlay(base, box, l.x, l.y)
}

func (m *Model) clickPicker(msg tea.MouseClickMsg) tea.Cmd {
	rows := m.filteredActions()
	l := m.pickerLayout(rows)
	if msg.Button == tea.MouseRight && m.modal == "recent" {
		if index := l.indexAt(msg.X, msg.Y); index >= 0 {
			m.selectPickerIndex(index)
			folder := rows[index].id
			m.contextMenu = &contextMenu{x: msg.X, y: msg.Y, modal: m.modal, actions: []action{
				{label: m.tr("Remove from workspace list"), run: func() tea.Cmd { return m.removeWorkspace(folder) }},
			}}
		}
		return nil
	}
	if msg.Button == tea.MouseLeft && msg.X >= l.x && msg.X < l.x+l.width {
		if m.pickerIgnoreAt(l, msg.X, msg.Y) {
			return m.togglePickerIgnore()
		}
		if msg.Y >= l.y && msg.Y < l.y+3 {
			input, _ := m.pickerInput(l)
			m.clickInput(&m.input, input, msg.X, msg.Y)
			return nil
		}
		if index := l.indexAt(msg.X, msg.Y); index >= 0 {
			if m.pickerHeading(rows[index]) {
				return nil
			}
			right := l.x + l.width - 1
			if m.modal == "recent" && msg.X >= right-recentRemoveWidth && msg.X < right &&
				index == l.indexAt(m.hoverX, m.hoverY) {
				return m.removeWorkspace(rows[index].id)
			}
			m.selectPickerIndex(index)
			return m.selectPickerChoice()
		}
	}
	return m.updateModal(tea.KeyPressMsg{Code: tea.KeyEscape})
}

func (m *Model) isPicker() bool {
	switch m.modal {
	case "searchOptions", "stashPicker", "stashLoading", "quick", "remotes", "githubPublish", "refs", "recent", "themes", "languages", "statusBarStyles", "minimap", "fileSyntax", "pullRequestFilter":
		return true
	default:
		return false
	}
}

func (m *Model) pickerChoice() (action, bool) {
	m.syncPicker()
	rows := m.filteredActions()
	if len(rows) == 0 {
		return action{}, false
	}
	a := rows[m.pickerIndex]
	if a.disabled != "" {
		m.notice = a.disabled
		return action{}, false
	}
	return a, true
}

func (m *Model) selectPickerChoice() tea.Cmd {
	a, ok := m.pickerChoice()
	if !ok {
		return nil
	}
	if a.run == nil {
		if m.modal == "quick" {
			return m.openQuickFile(a.id, false)
		}
		return nil
	}
	if m.commandPicker() && a.id != "" {
		m.lastCommand = a.id
	}
	if m.modal == "themes" {
		if a.id == themeImportID {
			return a.run()
		}
		m.themeBeforePreview = nil
	}
	m.dismissDialog()
	return a.run()
}

func (m *Model) openQuickFiles() tea.Cmd { return m.openQuickPicker("") }

func (m *Model) refreshFileList() tea.Cmd {
	if m.fileListCancel != nil {
		m.fileListCancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.fileListCancel = cancel
	m.fileListSeq++
	m.fileListLoading = true
	seq, root, includeIgnored := m.fileListSeq, m.repo.WorkspaceRoot(), m.fileListIncludeIgnored
	editorOnly := m.editorOnly
	if editorOnly {
		root = m.quickFileDir
	}
	return func() tea.Msg {
		defer cancel()
		if editorOnly {
			paths, err := listEditorDirectoryFiles(ctx, root)
			return fileListMsg{seq, paths, err}
		}
		paths, err := searchservice.ListFilePaths(ctx, root, includeIgnored)
		return fileListMsg{seq, paths, err}
	}
}

func listEditorDirectoryFiles(ctx context.Context, dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.Type().IsRegular() {
			paths = append(paths, entry.Name())
		} else if entry.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(dir, entry.Name())); err == nil && info.Mode().IsRegular() {
				paths = append(paths, entry.Name())
			}
		}
	}
	return paths, nil
}

func (m *Model) quickFilePath(path string) string {
	if m.editorOnly {
		return filepath.Join(m.quickFileDir, path)
	}
	return filepath.Join(m.repo.WorkspaceRoot(), path)
}

func (m *Model) togglePickerIgnore() tea.Cmd {
	m.fileListIncludeIgnored = !m.fileListIncludeIgnored
	m.snapshot.Files = nil
	m.palette = nil
	m.syncQuickPicker()
	m.syncPicker()
	return m.refreshFileList()
}

func (m *Model) clearQuickFilePicker() {
	if m.quickFilesFilter.base == nil {
		return
	}
	if len(m.palette) > 0 && m.quickFilesFilter.base == &m.palette[0] {
		m.palette = nil
	}
	m.pickerFilter = pickerFilterCache{}
	m.quickFilesFilter = quickFilesFilter{}
}

func (m *Model) commandPicker() bool {
	return m.modal == "quick" && isCommandQuery(m.input.Value())
}

func isCommandQuery(value string) bool {
	return value != "" && strings.ContainsRune(":>/", rune(value[0]))
}

func (m *Model) openQuickPicker(value string) tea.Cmd {
	restore := m.cancelThemePreview()
	var listFiles tea.Cmd
	if m.editorOnly {
		m.quickFileDir = m.repo.Root
		if m.activeTab >= 0 && m.activeTab < len(m.tabs) {
			m.quickFileDir = filepath.Dir(m.tabs[m.activeTab].path())
		}
		m.snapshot.Files = nil
		listFiles = m.refreshFileList()
	}
	m.palette = nil
	m.prompt("quick", "", value)
	return tea.Batch(restore, listFiles)
}

func (m *Model) syncQuickPicker() {
	if m.modal != "quick" {
		return
	}
	title := m.tr("Go to File")
	if m.commandPicker() {
		title = m.tr("Commands")
	}
	if m.modalTitle == title && m.palette != nil {
		return
	}
	m.modalTitle = title
	m.pickerIndex = 0
	m.quickFilesFilter = quickFilesFilter{}
	if m.commandPicker() {
		m.input.Placeholder = ""
		m.palette = m.commandActions()
		return
	}
	m.input.Placeholder = m.tr("Go to File (name or path, add :line or :line:column)")
	m.palette = make([]action, 0, len(m.snapshot.Files))
	for _, path := range m.snapshot.Files {
		m.palette = append(m.palette, action{id: path, label: path})
	}
	if len(m.palette) > 0 {
		m.quickFilesFilter.base = &m.palette[0]
	}
}
