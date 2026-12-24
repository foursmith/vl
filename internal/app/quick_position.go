package app

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
)

// All results for one query share the same destination within the file.
type quickPosition struct {
	line, column int
	current      bool
}

// An exact filename wins over the suffix syntax, including names containing ':'.
func (m *Model) quickPositionActions(value string) ([]action, bool) {
	if !strings.Contains(value, ":") {
		return nil, false
	}
	colon := -1
	for _, a := range m.palette {
		if a.id == value {
			return nil, false
		}
		if suffix, ok := strings.CutPrefix(value, a.id); ok && strings.HasPrefix(suffix, ":") && len(a.id) > colon {
			colon = len(a.id)
		}
	}
	if colon < 0 {
		start := strings.LastIndexAny(value, "/\\") + 1
		if offset := strings.Index(value[start:], ":"); offset >= 0 {
			colon = start + offset
		}
	}
	if colon < 0 {
		return nil, false
	}
	query, position := strings.TrimSpace(value[:colon]), value[colon+1:]
	line, column, err := editor.ParsePosition(position)
	m.pickerFilter.position = quickPosition{line, column, query == ""}
	key, reason := "", ""
	if err != nil {
		reason = m.tr(err.Error())
	} else {
		key = m.tr("Ln %d, Col %d", line, column)
	}
	if query == "" {
		d := m.editorDocument()
		if d == nil {
			return []action{{label: m.tr("Current file"), disabled: m.tr("Open a text file first, then enter :line[:column]")}}, true
		}
		path, err := filepath.Rel(m.repo.WorkspaceRoot(), d.Path)
		if err != nil {
			path = d.Path
		}
		return []action{{id: path, label: path, key: key, disabled: reason}}, true
	}
	matches := m.matchQuickFiles(query)
	rows := make([]action, len(matches))
	for i, a := range matches {
		rows[i] = action{id: a.id, label: a.id, key: key, disabled: reason}
	}
	return rows, true
}

func (m *Model) openQuickFile(id string, side bool) tea.Cmd {
	pos := m.pickerFilter.position
	path := m.quickFilePath(id)
	if pos.current && side {
		if !m.editing() {
			return nil
		}
		path = m.document().Path
	}
	m.dismissDialog()
	if pos.current && !side {
		m.SetEditorPosition(pos.line, pos.column)
		return nil
	}
	if side {
		if !m.openSideDocument(path) {
			return nil
		}
	} else if !m.openDocument(path, false) {
		return nil
	}
	cmd := m.revealDocument(path)
	if pos.line > 0 {
		if m.currentImage() != nil {
			m.notice = m.tr("Go to line is unavailable in image previews")
		} else {
			m.SetEditorPosition(pos.line, pos.column)
		}
	}
	return cmd
}

// SetEditorPosition uses one-based line and rune column numbers, clamped to the file.
func (m *Model) SetEditorPosition(line, column int) {
	if d := m.editorDocument(); d != nil {
		d.SetPosition(line-1, column-1)
		m.focusEditor()
		m.ensureTextCursor()
	}
}
