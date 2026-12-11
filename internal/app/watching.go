package app

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/imagepreview"
	"github.com/foursmith/vl/internal/watcher"
)

type watchReadyMsg struct {
	watcher *watcher.Watcher
	err     error
}
type watchMsg struct {
	batch watcher.Batch
	open  bool
}
type fileReloadMsg struct {
	original *editor.Document
	fresh    *editor.Document
	seq      uint64
	err      error
}

func coversPath(directoryOrFile, path string) bool {
	return path == directoryOrFile || strings.HasPrefix(path, directoryOrFile+string(filepath.Separator))
}

func (m *Model) startWatcher() tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		w, err := watcher.New(ctx)
		return watchReadyMsg{watcher: w, err: err}
	}
}
func (m *Model) nextWatch() tea.Cmd {
	w := m.watcher
	return func() tea.Msg { b, open := w.Next(); return watchMsg{b, open} }
}
func (m *Model) watchedGitDirectories() []string {
	if !m.editorOnly {
		return m.snapshot.GitDirectories
	}
	if m.editing() {
		if base := m.tabs[m.activeTab].editorDiff.base; base != nil {
			return base.dirs
		}
	}
	return nil
}

func (m *Model) syncWatch() {
	if m.watcher == nil {
		return
	}
	root := m.repo.WorkspaceRoot()
	config := watcher.Config{Directories: []string{root}}
	if root != m.repo.Root {
		config.Directories = append(config.Directories, m.repo.Root)
	}
	seen := map[string]bool{".": true, "": true}
	for _, entry := range m.treeEntries {
		// Watch compacted ancestors too so adding a sibling splits the row.
		path := entry.Path
		if !entry.Directory {
			path = filepath.ToSlash(filepath.Dir(path))
		}
		for !seen[path] {
			seen[path] = true
			config.Directories = append(config.Directories, filepath.Join(root, path))
			path = filepath.ToSlash(filepath.Dir(path))
		}
	}
	for _, t := range m.tabs {
		if t.diff == nil {
			config.Directories = append(config.Directories, filepath.Dir(t.path()))
		} else if d := t.diff; d.diffCommit == "" && d.diffPR.Number == 0 && !d.diffStaged {
			config.Directories = append(config.Directories, filepath.Dir(filepath.Join(m.repo.Root, d.diffPath)))
			if d.diffOriginal != "" {
				config.Directories = append(config.Directories, filepath.Dir(filepath.Join(m.repo.Root, d.diffOriginal)))
			}
		}
	}
	for _, path := range m.snapshot.Repositories {
		config.Directories = append(config.Directories, filepath.Join(m.repo.Root, path))
	}
	gitDirectories := m.watchedGitDirectories()
	config.Directories = append(config.Directories, gitDirectories...)
	for _, dir := range gitDirectories {
		config.Recursive = append(config.Recursive, filepath.Join(dir, "refs"))
	}
	m.watcher.Sync(config)
}
func (m *Model) handleWatch(batch watcher.Batch) tea.Cmd {
	if batch.Err != nil {
		m.watchDirty, m.watchFilesDirty = true, true
		m.invalidateDiffs()
		m.notice = m.tr("File watcher: %s", batch.Err.Error())
	}
	gitDirectories := m.watchedGitDirectories()
	editorDiffDirty := batch.Err != nil
	for _, path := range batch.Paths {
		metadata, refsChanged := false, false
		for _, dir := range gitDirectories {
			if coversPath(dir, path) {
				metadata = true
				refsChanged = refsChanged || coversPath(filepath.Join(dir, "refs"), path)
			}
		}
		if metadata && strings.HasSuffix(path, ".lock") {
			continue
		}
		name := filepath.Base(path)
		if name == ".gitignore" || metadata && (refsChanged || name == "HEAD" || name == "packed-refs" ||
			name == "index" || name == "config" || name == "exclude") {
			editorDiffDirty = true
		}
		if !metadata {
			m.watchFilesDirty = true
			m.invalidateWorktreeDiffs(path)
		} else if filepath.Base(path) == "index" {
			m.invalidateIndexDiffs(filepath.Dir(path))
		}
		m.watchDirty = true
	}
	if editorDiffDirty {
		m.invalidateEditorDiffs()
	}
	if batch.Err != nil {
		return m.reloadWatchedFiles(nil)
	}
	return m.reloadWatchedFiles(batch.Paths)
}

func (m *Model) reloadWatchedFiles(paths []string) tea.Cmd {
	var commands []tea.Cmd
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.diff != nil {
			continue
		}
		changed := paths == nil
		for _, path := range paths {
			if coversPath(path, t.path()) {
				changed = true
				break
			}
		}
		if !changed {
			continue
		}
		t.reloadSeq++
		if t.image != nil {
			if !t.image.HasPixels() && i != m.activeTab {
				continue
			}
			original, path, seq := t.image.Image, t.path(), t.reloadSeq
			commands = append(commands, func() tea.Msg {
				fresh, err := imagepreview.Open(m.ctx, path)
				return imageReloadMsg{original, fresh, seq, err}
			})
			continue
		}
		original, path, seq := t.doc, t.doc.Path, t.reloadSeq
		commands = append(commands, func() tea.Msg { fresh, err := editor.Open(path); return fileReloadMsg{original, fresh, seq, err} })
	}
	return tea.Batch(commands...)
}
func (m *Model) finishReload(msg fileReloadMsg) {
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.doc == nil {
			continue
		}
		if t.doc != msg.original || t.reloadSeq != msg.seq {
			continue
		}
		if msg.err != nil {
			t.reloadWhenClean = false
			if t.doc.NewFile() && errors.Is(msg.err, fs.ErrNotExist) {
				t.diskNotice = ""
				return
			}
			notice := m.tr("File unavailable on disk: %s: %s", filepath.Base(t.doc.Path), m.tr(msg.err.Error()))
			t.diskNotice = notice
			return
		}
		if t.doc.SameDisk(msg.fresh) {
			t.reloadWhenClean = false
			t.diskNotice = ""
			return
		}
		if t.doc.Dirty() {
			t.reloadWhenClean = true
			notice := m.tr("File changed on disk; keeping unsaved changes: %s", filepath.Base(t.doc.Path))
			t.diskNotice = notice
			return
		}
		line, col := t.doc.Position()
		msg.fresh.SetPosition(line, col)
		t.clearHighlight()
		t.doc = msg.fresh
		t.diskNotice = ""
		t.reloadWhenClean = false
		m.syncEditorRows(t)
		m.clampEditorScroll(t)
		m.syncWatch()
		return
	}
}

// Close releases watcher and background requests when the program exits.
func (m *Model) Close() {
	for i := range m.tabs {
		m.tabs[i].close()
	}
	m.cancel()
	if m.watcher != nil {
		m.watcher.Close()
	}
}

// A conflicting external edit can be applied once undo returns the buffer to
// its saved state. Clear the flag before scheduling so mouse events don't retry.
func (m *Model) reloadCleanConflicts() tea.Cmd {
	var commands []tea.Cmd
	for i := range m.tabs {
		t := &m.tabs[i]
		if t.doc == nil {
			continue
		}
		if t.reloadWhenClean && !t.doc.Dirty() {
			t.reloadWhenClean = false
			commands = append(commands, m.reloadWatchedFiles([]string{t.doc.Path}))
		}
	}
	return tea.Batch(commands...)
}
