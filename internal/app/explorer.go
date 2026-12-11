package app

import (
	"maps"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/diff"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/files"
	gitservice "github.com/foursmith/vl/internal/git"
)

type treeMsg struct {
	seq     int
	entries []files.Entry
	err     error
}

type treeIgnoredMsg struct {
	seq     int
	ignored map[string]bool
	err     error
}

const explorerRootKey = "."

func (m *Model) openFileInExplorer(path string) tea.Cmd {
	if !filepath.IsAbs(path) {
		path = filepath.Join(m.repo.WorkspaceRoot(), path)
	}
	if !m.openDocument(path, false) {
		return nil
	}
	return m.revealDocument(path)
}

type changeFilePositionMsg struct {
	doc            *editor.Document
	text           string
	cursor, anchor int
	line           int
	seq            int
}

func (m *Model) openChangedFileInExplorer(c gitservice.Change, staged bool) tea.Cmd {
	target := diffTarget{path: c.Path, repository: c.Repository, staged: staged}
	position := changeFilePositionMsg{}
	for _, t := range m.tabs {
		if t.diff != nil && t.diff.matches(target) {
			position.line = t.diff.reviewHunkStartLine()
			break
		}
	}
	if !m.openDocument(c.Path, false) {
		return nil
	}
	reveal := m.revealDocument(filepath.Join(m.repo.Root, c.Path))
	d := m.document()
	if d == nil {
		return reveal
	}
	m.changeFilePositionSeq++
	position.seq = m.changeFilePositionSeq
	position.doc, position.text, position.cursor, position.anchor = d, d.Text, d.Cursor, d.Anchor
	mapWorktree := staged && c.Unstaged()
	if position.line > 0 && !mapWorktree {
		m.finishChangeFilePosition(position)
		return reveal
	}
	ctx, workspace := m.ctx, m.repo
	return tea.Batch(reveal, func() tea.Msg {
		if position.line == 0 {
			if raw, err := workspace.Diff(ctx, c, staged); err == nil {
				position.line = diff.Parse(raw).HunkStartLine(0)
			}
		}
		if position.line > 0 && mapWorktree {
			// The index line can have moved in the working file.
			if worktree, err := workspace.Diff(ctx, c, false); err == nil {
				position.line = max(1, diff.Parse(worktree).MapOldLine(position.line))
			}
		}
		return position
	})
}

func (m *Model) finishChangeFilePosition(msg changeFilePositionMsg) {
	d := m.document()
	// A later edit, cursor movement, or tab change takes precedence.
	if msg.seq != m.changeFilePositionSeq || msg.line == 0 || d == nil || d != msg.doc ||
		d.Text != msg.text || d.Cursor != msg.cursor || d.Anchor != msg.anchor {
		return
	}
	m.tabs[m.activeTab].vim.Reset(d)
	d.SetPosition(msg.line-1, 0)
	m.centerTextCursor()
}

func (m *Model) revealDocument(path string) tea.Cmd {
	if m.editorOnly {
		return nil
	}
	if filepath.IsAbs(path) {
		relative, err := filepath.Rel(m.repo.WorkspaceRoot(), path)
		if err != nil || !filepath.IsLocal(relative) {
			return nil
		}
		path = filepath.ToSlash(relative)
	}
	m.section = explorer
	m.sidebarVisible = true
	delete(m.sidebarCollapsed, explorerRootKey)
	m.expandExplorerParents(path)
	m.revealPath = path
	m.rebuildItems()
	m.resize()
	return m.refreshTree()
}

func (m *Model) expandExplorerParents(path string) {
	for parent := filepath.Dir(filepath.Clean(path)); parent != "." && parent != string(filepath.Separator); parent = filepath.Dir(parent) {
		m.expanded[filepath.ToSlash(parent)] = true
	}
}

func (m *Model) refreshTree() tea.Cmd {
	m.treeSeq++
	seq := m.treeSeq
	expanded := maps.Clone(m.expanded)
	uncompressed := maps.Clone(m.uncompressed)
	ctx, root := m.ctx, m.repo.WorkspaceRoot()
	return func() tea.Msg {
		entries, err := files.ReadTree(ctx, root, expanded, uncompressed)
		return treeMsg{seq: seq, entries: entries, err: err}
	}
}

func (m *Model) refreshTreeIgnored(seq int) tea.Cmd {
	repo, ctx := m.repo, m.ctx
	if len(m.treeEntries) == 0 || repo.DiscoveryPending() {
		return nil
	}
	prefix, err := filepath.Rel(repo.Root, repo.WorkspaceRoot())
	if err != nil || !filepath.IsLocal(prefix) {
		return nil
	}
	paths := make([]string, len(m.treeEntries))
	for i, entry := range m.treeEntries {
		paths[i] = filepath.ToSlash(filepath.Join(prefix, entry.Path))
	}
	return func() tea.Msg {
		ignored, err := repo.Ignored(ctx, paths)
		if prefix != "." && len(ignored) != 0 {
			scoped := make(map[string]bool, len(ignored))
			prefix := filepath.ToSlash(prefix) + "/"
			for path := range ignored {
				scoped[strings.TrimPrefix(path, prefix)] = true
			}
			ignored = scoped
		}
		return treeIgnoredMsg{seq, ignored, err}
	}
}

func (m *Model) explorerItems() []item {
	root := m.repositoryHeader("", explorerRootKey)
	workspace := m.repo.WorkspaceRoot()
	root.label = filepath.Base(workspace)
	if m.sidebarCollapsed[root.key] {
		return []item{root}
	}
	// Index statuses once instead of scanning every change for every visible entry.
	statuses := make(map[string]byte, len(m.snapshot.Changes))
	directories := make(map[string]byte)
	staged := make(map[string]bool)
	directoryStaged := make(map[string]bool)
	for i := range m.snapshot.Changes {
		change := &m.snapshot.Changes[i]
		path := change.Path
		if workspace != m.repo.Root {
			relative, err := filepath.Rel(workspace, filepath.Join(m.repo.Root, path))
			if err != nil || !filepath.IsLocal(relative) {
				continue
			}
			path = filepath.ToSlash(relative)
		}
		status := changeStatus(change, change.Worktree == ' ')
		statuses[path] = status
		staged[path] = change.Worktree == ' '
		for parent := filepath.ToSlash(filepath.Dir(path)); parent != "."; parent = filepath.ToSlash(filepath.Dir(parent)) {
			if statusPriority(status) > statusPriority(directories[parent]) {
				directories[parent] = status
				directoryStaged[parent] = staged[path]
			}
		}
	}
	result := make([]item, 1, len(m.treeEntries)+1)
	result[0] = root
	for _, entry := range m.treeEntries {
		row := item{label: entry.Label, key: entry.Path, depth: entry.Depth + 1, ignored: entry.Ignored, status: statuses[entry.Path], staged: staged[entry.Path]}
		if entry.Directory {
			row.folder = entry.Path
			if statusPriority(directories[entry.Path]) > statusPriority(row.status) {
				row.status = directories[entry.Path]
				row.staged = directoryStaged[entry.Path]
			}
		} else {
			row.file = entry.Path
		}
		result = append(result, row)
	}

	return result
}

func (m *Model) collapseFolders() tea.Cmd {
	m.expanded = map[string]bool{}
	return m.refreshTree()
}

func (m *Model) splitFolderChain() tea.Cmd {
	entry := m.current()
	if m.section != explorer || entry == nil || entry.folder == "" || !strings.Contains(entry.label, "/") {
		return nil
	}
	// Keep the final directory's open state; reveal each previously hidden parent.
	path := strings.TrimSuffix(entry.folder, entry.label)
	parts := strings.Split(entry.label, "/")
	for _, part := range parts[:len(parts)-1] {
		path += part
		m.uncompressed[path] = true
		m.expanded[path] = true
		path += "/"
	}
	return m.refreshTree()
}

func (m *Model) selectedEntryParent() string {
	if entry := m.current(); entry != nil {
		if entry.folder != "" {
			return entry.folder
		}
		if entry.file != "" {
			return filepath.Dir(entry.file)
		}
	}
	return "."
}

func (m *Model) explorerTreeFocused() bool {
	return m.sidebar && m.section == explorer && !m.outlineHasFocus() && !m.fileHistoryHasFocus()
}

func (m *Model) newEntry(directory bool) tea.Cmd {
	path := ""
	if parent := m.selectedEntryParent(); parent != "." {
		path = filepath.ToSlash(parent) + "/"
	}
	kind, title := "newFile", m.tr("New File")
	if directory {
		kind, title = "newFolder", m.tr("New Folder")
	}
	m.prompt(kind, title, path)
	return nil
}

func (m *Model) createEntry(path string, directory bool) tea.Cmd {
	directory = directory || strings.HasSuffix(path, "/")
	root := m.repo.WorkspaceRoot()
	if err := files.Create(root, path, directory); err != nil {
		m.notice = m.tr(err.Error())
		return nil
	}
	if m.section == explorer {
		delete(m.sidebarCollapsed, explorerRootKey)
	}
	m.expandExplorerParents(path)
	if !directory {
		m.openFile(filepath.Join(root, path))
	}
	return m.refresh()
}

func (m *Model) selectedEntryPath() string {
	entry := m.current()
	if m.section != explorer || entry == nil {
		return ""
	}
	if entry.folder != "" {
		return entry.folder
	}
	return entry.file
}

func (m *Model) deletePathDirty(path string) bool {
	absolute := filepath.Join(m.repo.WorkspaceRoot(), path)
	for _, tab := range m.tabs {
		if tab.doc != nil && tab.doc.Dirty() && (tab.doc.Path == absolute || strings.HasPrefix(tab.doc.Path, absolute+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

func (m *Model) deleteSelectedEntry() tea.Cmd {
	path := m.selectedEntryPath()
	if path == "" {
		return nil
	}
	if m.busy {
		m.notice = m.tr("Wait for the current operation to finish")
		return nil
	}
	if m.deletePathDirty(path) {
		m.notice = m.tr("Save or close unsaved changes in this path first")
		return nil
	}
	root := m.repo.WorkspaceRoot()
	operation := "Delete file"
	title := m.tr("Delete file %s?", path)
	detail := m.tr("This permanently deletes the file from disk. Uncommitted content cannot be recovered by Git.")
	if m.current().folder != "" {
		operation = "Delete folder"
		title = m.tr("Delete folder %s?", path)
		detail = m.tr("This permanently deletes the folder and all its contents from disk. Uncommitted content cannot be recovered by Git.")
	}
	cmd := m.ask(title, m.tr("Delete"), func() tea.Cmd {
		if m.busy || m.deletePathDirty(path) {
			m.notice = m.tr("Path state changed; try again")
			return nil
		}
		return m.startOperation(operation, func() (string, error) {
			return "", files.Delete(root, path)
		})
	})
	m.confirmationDetail = detail
	return cmd
}

// File yanks are separate from the text clipboard used by the editor.
func (m *Model) yankEntry() tea.Cmd {
	path := m.selectedEntryPath()
	if path == "" {
		return nil
	}
	if m.deletePathDirty(path) {
		m.notice = m.tr("Save or close unsaved changes in this path first")
		return nil
	}
	m.explorerYankPath = path
	m.showStatusFeedback(m.tr("Copied %s", path))
	return nil
}

func (m *Model) pasteEntryPrompt() tea.Cmd {
	if m.explorerYankPath == "" {
		m.notice = m.tr("Copy an entry in this workspace with yy first")
		return nil
	}
	parent := m.selectedEntryParent()
	name := filepath.Base(m.explorerYankPath)
	destination := filepath.Join(parent, name)
	if destination == filepath.FromSlash(m.explorerYankPath) {
		destination = filepath.Join(parent, name+"-copy")
	}
	m.prompt("pasteFile", m.tr("Copy to"), filepath.ToSlash(destination))
	return nil
}

func (m *Model) pasteEntry(destination string) tea.Cmd {
	root, source := m.repo.WorkspaceRoot(), m.explorerYankPath
	if source == "" || m.deletePathDirty(source) {
		m.notice = m.tr("Path state changed; try again")
		return nil
	}
	return m.startOperation("Copy file", func() (string, error) { return "", files.Copy(m.ctx, root, source, destination) })
}
