package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/files"
)

type explorerRename struct {
	source, destination string
	from, to            string
	tabs                map[string]string
}

func (m *Model) canRenameFocusedEntry() bool {
	return m.explorerTreeFocused() && m.selectedEntryPath() != ""
}

func (m *Model) openRenameEntry(atEnd bool) tea.Cmd {
	source := m.selectedEntryPath()
	if source == "" {
		return nil
	}
	m.promptRename(source, atEnd)
	return nil
}

func (m *Model) promptRename(source string, atEnd bool) {
	m.prompt("renameEntry", m.tr("Rename"), filepath.Base(source))
	m.renamePath = source
	if !atEnd {
		m.input.buffer.Move("home", false)
	}
}

func (m *Model) renameEntry(source, name string) tea.Cmd {
	if m.busy {
		m.notice = m.tr("Wait for the current Git operation")
		return nil
	}
	destination, err := files.RenameDestination(source, name)
	if err != nil {
		m.notice = m.tr(err.Error())
		return nil
	}
	root := m.repo.WorkspaceRoot()
	parent, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Dir(source)))
	if err != nil {
		m.notice = m.tr(err.Error())
		return nil
	}
	move := &explorerRename{
		source: source, destination: destination,
		from: filepath.Join(parent, filepath.Base(source)), to: filepath.Join(parent, name),
		tabs: make(map[string]string),
	}
	info, err := os.Lstat(move.from)
	if err != nil {
		m.notice = m.tr(err.Error())
		return nil
	}
	if source == destination {
		return nil
	}
	for t := range m.allTabs {
		if t.diff != nil {
			continue
		}
		path := t.path()
		if relative, ok := renameDescendant(move.from, info, path); ok {
			dest := filepath.Join(move.to, relative)
			// Other views of the same document will already see the renamed path.
			move.tabs[path], move.tabs[dest] = dest, dest
		} else if coversPath(move.to, path) {
			m.notice = m.tr("Close the tab using the new path before renaming")
			return nil
		}
	}
	ctx := m.ctx
	m.renameInProgress = move
	return m.startOperation("Rename", func() (string, error) {
		path, err := files.Rename(ctx, root, source, name)
		if errors.Is(err, fs.ErrExist) {
			err = errors.New("an entry with that name already exists")
		}
		return path, err
	})
}

func renameDescendant(source string, info os.FileInfo, path string) (string, bool) {
	for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
		if ancestor == source || sameRenameSpelling(source, info, ancestor) {
			relative, err := filepath.Rel(ancestor, path)
			return relative, err == nil
		}
		if !info.IsDir() || filepath.Dir(ancestor) == ancestor {
			return "", false
		}
	}
}

// Check alternate spellings against disk. Distinct case-sensitive hard links
// are separate entries, even when their inode is shared.
func sameRenameSpelling(source string, info os.FileInfo, candidate string) bool {
	if !strings.EqualFold(source, candidate) {
		return false
	}
	other, err := os.Lstat(candidate)
	if err != nil || !os.SameFile(info, other) {
		return false
	}
	if info.IsDir() {
		return true
	}
	parent := filepath.Dir(source)
	oldParent, oldErr := os.Stat(parent)
	newParent, newErr := os.Stat(filepath.Dir(candidate))
	if oldErr != nil || newErr != nil || !os.SameFile(oldParent, newParent) {
		return false
	}
	name := filepath.Base(candidate)
	if filepath.Base(source) == name {
		return true
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Name() == name {
			return false
		}
	}
	return true
}

func (move *explorerRename) contains(path string) bool {
	path = strings.ToLower(path)
	return coversPath(strings.ToLower(move.from), path) || coversPath(strings.ToLower(move.to), path)
}

func (m *Model) finishExplorerRename(move *explorerRename) tea.Cmd {
	for _, paths := range []map[string]bool{m.expanded, m.uncompressed} {
		for path, value := range paths {
			if moved := move.retargetPath(path); moved != path {
				delete(paths, path)
				paths[moved] = value
			}
		}
	}
	m.explorerYankPath = move.retargetPath(m.explorerYankPath)
	for t := range m.allTabs {
		if t.diff != nil {
			continue
		}
		path, ok := move.tabs[t.path()]
		if !ok {
			continue
		}
		t.diskNotice = ""
		if t.image != nil {
			t.image.Path = path
			continue
		}
		m.retireImage(t)
		t.clearMarkdown()
		t.doc.Path = path
		t.clearHighlight()
		t.wrap = nil
		t.positionBaseline = nil
		m.relocateFileSyntax(t)
		t.syncCodeScopes()
		if t == m.activeEditorTab() {
			m.syncEditorRows(t)
			m.clampEditorScroll(t)
		}
	}
	if m.section == explorer {
		m.revealPath = move.destination
	}
	m.ensureTabVisible()
	m.syncWatch()
	m.showStatusFeedback(m.tr("Renamed to %s", move.destination))
	return tea.Batch(m.refresh(), m.reloadWatchedFiles([]string{move.to}), m.refreshWorkspaceSearch())
}

func (move *explorerRename) retargetPath(path string) string {
	if path == move.source || strings.HasPrefix(path, move.source+"/") {
		return move.destination + strings.TrimPrefix(path, move.source)
	}
	return path
}

func (m *Model) relocateFileSyntax(t *tab) {
	old := t.syntaxRecord
	record, err := config.FileSyntaxPath(t.doc.Path)
	if err == nil {
		t.syntaxRecord = record
		if record != old && t.syntax.ID != "" {
			err = config.SaveFileSyntax(record, t.syntax.ID)
		}
	}
	if err != nil {
		m.notice = m.tr("Save syntax highlighting: %s", err.Error())
	}
}
