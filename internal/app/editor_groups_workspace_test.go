package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/editor"
)

func TestEditorGroupsRenameAndSaveBackgroundFile(t *testing.T) {
	m := renameWorkspace(t)
	m.openFile("cmd/main.go")
	d := m.document()
	d.Insert("// pending\n")
	if !m.openSideDocument("README.md") {
		t.Fatal("could not open the second group")
	}
	right := m.editorGroup
	if cmd := m.renameEntry("examples", "cmd"); cmd != nil || !strings.Contains(m.notice, "Close the tab") {
		t.Fatal("rename missed the open destination in another group", m.notice)
	}
	drain(t, m, m.renameEntry("cmd", "pkg"))
	if m.editorGroup != right || d.Path != filepath.Join(m.repo.Root, "pkg", "main.go") || !d.Dirty() {
		t.Fatal("rename lost an unsaved background file or changed focus", d.Path, m.notice)
	}
	m.snapshot.Repositories = []string{"pkg"}
	if !m.hasDirtyTabsForCheckout("pkg") || !m.hasDirtyTabsInRepository("pkg") || m.hasDirtyTabsInRepository("") {
		t.Fatal("background edit did not guard the correct repository")
	}
	m.leaveSession(false)
	if !hasSaveConfirmation(m) {
		t.Fatal("leaving skipped the unsaved file in another group")
	}
	m.activateConfirmation(0)
	if !m.quitRequested || d.Dirty() {
		t.Fatal("save on quit skipped the background file")
	}
	assertReplacementFile(t, m, "pkg/main.go", "// pending\npackage main\n")
}

func TestEditorGroupsReloadKeepsViewPositions(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	left := m.editorGroup
	m.document().SetPosition(0, 2)
	m.splitEditor(m.activeTab, false)
	right := m.editorGroup
	m.document().SetPosition(0, 7)
	path := m.document().Path
	if err := os.WriteFile(path, []byte("abcdefghij\n"), 0644); err != nil {
		t.Fatal(err)
	}
	msg, ok := m.reloadWatchedFiles([]string{path})().(fileReloadMsg)
	if !ok {
		t.Fatal("expected a single read for the shared document")
	}
	m.focusGroup(left)
	_, cmd := m.Update(msg)
	drain(t, m, cmd)
	a, b := left.activeEditorTab().doc, right.activeEditorTab().doc
	if a == b || a.Document != b.Document || a.Text != "abcdefghij\n" || a.Cursor != 2 || b.Cursor != 7 {
		t.Fatalf("reload did not preserve two views, cursors %d and %d", a.Cursor, b.Cursor)
	}
	pending := m.reloadWatchedFiles([]string{path})()
	a.Insert("new")
	if b.Cursor != 10 {
		t.Fatal("reloaded views stopped tracking edits")
	}
	drain(t, m, m.save())
	_, cmd = m.Update(pending)
	drain(t, m, cmd)
	if a.Dirty() || b.Dirty() || left.activeEditorTab().doc != a || right.activeEditorTab().doc != b {
		t.Fatal("save did not invalidate pending reads in both views")
	}
	assertReplacementFile(t, m, "file0.go", "abnewcdefghij\n")
	m.focusGroup(right)
	context := m.sharedContext()
	if len(context.Tabs) != 2 || context.Active == nil || context.Active.Cursor == nil || context.Active.Cursor.Column != 11 {
		t.Fatal("shared context did not report the focused cursor and all tabs")
	}
}

func TestEditorGroupsPendingReloadSurvivesClosingOriginalView(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	left := m.editorGroup
	d := m.document()
	d.Insert("pending ")
	if err := os.WriteFile(d.Path, []byte("external\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pending := m.reloadWatchedFiles([]string{d.Path})()
	m.splitEditor(m.activeTab, false)
	remaining := m.document()
	m.focusGroup(left)
	drain(t, m, m.closeTab())
	_, cmd := m.Update(pending)
	drain(t, m, cmd)
	if m.document() != remaining || !remaining.Dirty() || !m.activeEditorTab().reloadWhenClean {
		t.Fatal("the remaining view lost the disk conflict")
	}
	remaining.Undo()
	_, cmd = m.Update(nil)
	drain(t, m, cmd)
	if m.document().Text != "external\n" || m.activeEditorTab().reloadWhenClean {
		t.Fatal("undo to saved state did not apply the deferred reload")
	}
}

func TestEditorGroupsReplaceAllUsesUnsavedTextAndTracksViews(t *testing.T) {
	m := replacementWorkspace(t)
	m.setVimDisabled(true)
	m.openFile("file0.go")
	left := m.editorGroup
	a := m.document()
	a.Edit("old 界 body old 尾\n")
	a.SelectRange(6, 4)
	m.splitEditor(m.activeTab, false)
	b := m.document()
	b.SelectRange(6, 15)
	m.openFile("file1.go")
	background := m.document()
	background.Edit("old in background\n")
	m.focusGroup(left)
	m.openReplace()
	m.search.options.OnlyOpen = true
	m.search.replacement.SetValue("新")
	drain(t, m, m.runSearch())
	if m.search.result.Count != 3 || len(m.search.result.Files) != 2 {
		t.Fatal("search did not include each unsaved file exactly once")
	}
	drain(t, m, m.replaceAllSearchResults())
	if m.editorGroup != left || a.Cursor != 2 || a.Anchor != 4 || b.Cursor != 11 || b.Anchor != 4 || a.Dirty() || background.Dirty() {
		t.Fatalf("replace lost selection or dirty state, selections %d-%d and %d-%d", a.Anchor, a.Cursor, b.Anchor, b.Cursor)
	}
	assertReplacementFile(t, m, "file0.go", "新 界 body 新 尾\n")
	assertReplacementFile(t, m, "file1.go", "新 in background\n")
	if err := os.WriteFile(background.Path, []byte("old again\n"), 0644); err != nil {
		t.Fatal(err)
	}
	drain(t, m, m.reloadWatchedFiles([]string{background.Path}))
	if m.search.result.Count != 1 || m.search.result.Files[0].Path != background.Path || m.document() != a {
		t.Fatal("background reload did not refresh the visible search without changing focus")
	}
}

func TestEditorGroupsRestoreSurvivingViewPositionAfterClose(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer func() { m.Close() }()
	store := &config.FilePositionStore{Dir: t.TempDir()}
	m.SetFilePositionStore(store)
	restart := func() {
		t.Helper()
		if err := m.SaveFilePositions(); err != nil {
			t.Fatal(err)
		}
		session := m.Session()
		m.Close()
		m = New(t.Context(), m.repo, false)
		m.SetFilePositionStore(store)
		m.SetSession(session)
		m.restoreSession()
	}
	m.openFile("file0.go")
	m.document().SetPosition(0, 2)
	m.splitEditor(m.activeTab, false)
	m.document().SetPosition(0, 7)
	restart()
	m.closeTab()
	if m.grid != nil || m.document().Cursor != 2 {
		t.Fatal("closing the second view changed the original cursor")
	}
	restart()
	if m.document().Cursor != 2 {
		t.Fatalf("restored cursor at %d, want the surviving view's position 2", m.document().Cursor)
	}
}

func TestEditorGroupsCloseAllIncludesReloadedTab(t *testing.T) {
	m := tabWorkspace(t, 3)
	defer m.Close()
	m.openFile("file0.go")
	left := m.editorGroup
	m.openSideDocument("file1.go")
	m.document().Insert("pending")
	m.openFile("file2.go")
	path := m.document().Path
	m.closeAllTabs()
	if !hasSaveConfirmation(m) {
		t.Fatal("close all skipped the unsaved file")
	}
	if err := os.WriteFile(path, []byte("external\n"), 0644); err != nil {
		t.Fatal(err)
	}
	drain(t, m, m.reloadWatchedFiles([]string{path}))
	drain(t, m, m.chooseClose("discard"))
	if m.grid != nil || m.editorGroup != left || len(left.tabs) != 1 {
		t.Fatal("close all left a reloaded tab open or closed the wrong group")
	}
}

func TestEditorGroupsTrackMultiEditUndoRedoAfterRestart(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := tabWorkspace(t, 1)
	defer func() { m.Close() }()
	if err := os.WriteFile(filepath.Join(m.repo.Root, "file0.go"), []byte("old body old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	m.openFile("file0.go")
	m.document().ReplaceAll([]editor.TextEdit{{Start: 0, End: 3, Text: "新"}, {Start: 9, End: 12, Text: "新"}})
	m.splitEditor(m.activeTab, false)
	restart := func() *editor.View {
		t.Helper()
		if err := m.saveDocument(m.document()); err != nil {
			t.Fatal(err)
		}
		session := m.Session()
		m.Close()
		m = New(t.Context(), m.repo, false)
		m.SetSession(session)
		m.restoreSession()
		return m.grid.first.group.activeEditorTab().doc
	}

	left := restart()
	left.SelectRange(2, 6) // "body" between the two replacements
	m.document().Undo()
	if left.Text != "old body old\n" || left.Anchor != 4 || left.Cursor != 8 {
		t.Errorf("undo left %q selected at %d..%d, want 4..8", left.Text, left.Anchor, left.Cursor)
	}
	left = restart()
	left.SelectRange(4, 8)
	m.document().Redo()
	if left.Text != "新 body 新\n" || left.Anchor != 2 || left.Cursor != 6 {
		t.Errorf("redo left %q selected at %d..%d, want 2..6", left.Text, left.Anchor, left.Cursor)
	}
}
