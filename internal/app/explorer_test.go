package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/files"
	gitservice "github.com/foursmith/vl/internal/git"
)

func explorerWorkspace(t *testing.T) *Model {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-b", "main", root).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	for _, dir := range []string{"bin", "cmd", "examples"} {
		os.Mkdir(filepath.Join(root, dir), 0755)
	}
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("bin/\nexamples/\n"), 0644)
	os.WriteFile(filepath.Join(root, "cmd", "main.go"), []byte("package main\n"), 0644)
	os.WriteFile(filepath.Join(root, "README.md"), []byte("# Workspace\n"), 0644)
	r, err := gitservice.Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	m := New(context.Background(), r, true)
	m.section = explorer
	drain(t, m, m.refresh())
	return m
}

func TestExplorerShowsDiskFoldersGitDecorationsAndLazyExpansion(t *testing.T) {
	m := explorerWorkspace(t)
	if m.selected != -1 || m.section != explorer {
		t.Fatal("explorer should start without selecting a file")
	}
	if len(m.items) != 6 || m.items[1].folder != "bin" || !m.items[1].ignored || m.items[2].folder != "cmd" || m.items[2].status != 'U' || !m.items[3].ignored {
		t.Fatalf("root entries: %+v", m.items)
	}
	for i, entry := range m.items {
		if entry.folder == "cmd" {
			m.selected = i
			break
		}
	}
	drain(t, m, m.openSelected())
	if !m.expanded["cmd"] || len(m.items) != 7 || m.items[3].file != "cmd/main.go" || m.items[3].status != 'U' {
		t.Fatalf("expanded entries: %+v", m.items)
	}
	drain(t, m, m.collapseFolders())
	if len(m.items) != 6 || len(m.expanded) != 0 {
		t.Fatal("collapse did not restore root-only tree")
	}
}

func TestExplorerWorkspaceRoot(t *testing.T) {
	m := explorerWorkspace(t)
	defer m.Close()
	root := m.items[0]
	if !root.header || root.label != filepath.Base(m.repo.Root) || !m.folderExpanded(root) || m.items[1].depth != 1 {
		t.Fatalf("workspace root: %+v", m.items)
	}
	m.selected = 1
	m.selectParentFolder()
	if m.selected != 0 || m.selectedEntryPath() != "" {
		t.Fatal("workspace root should be the parent of top-level entries")
	}
	drain(t, m, m.openSelected())
	drain(t, m, m.refresh())
	if len(m.items) != 1 || m.selected != 0 || m.folderExpanded(root) {
		t.Fatalf("collapsed root after refresh: %+v", m.items)
	}
	drain(t, m, m.revealDocument("cmd/main.go"))
	if !m.folderExpanded(root) || m.current() == nil || m.current().file != "cmd/main.go" {
		t.Fatalf("revealed file: %+v", m.current())
	}
}

func TestExplorerUsesOpenedFolderWithinRepository(t *testing.T) {
	parent := explorerWorkspace(t)
	defer parent.Close()
	root := filepath.Join(parent.repo.Root, "cmd")
	if err := os.WriteFile(filepath.Join(parent.repo.Root, ".gitignore"), []byte("cmd/ignored.go\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ignored.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	repo, err := gitservice.OpenWorkspace(t.Context(), root)
	if err != nil || repo.Root != parent.repo.Root || repo.WorkspaceRoot() != root {
		t.Fatalf("workspace roots: %+v, %v", repo, err)
	}
	m := New(t.Context(), repo, false)
	defer m.Close()
	drain(t, m, m.refresh())
	if len(m.items) != 3 || m.items[0].label != "cmd" ||
		m.items[1].file != "ignored.go" || !m.items[1].ignored ||
		m.items[2].file != "main.go" || m.items[2].status != 'U' {
		t.Fatalf("workspace tree: %+v", m.items)
	}
	for _, path := range m.snapshot.Files {
		if path != "main.go" && path != "ignored.go" {
			t.Fatalf("Go to File escaped the workspace: %s", path)
		}
	}
	m.search.options.ChangedOnly = true
	m.search.query.SetValue("package main")
	drain(t, m, m.runSearch())
	if len(m.search.result.Files) != 1 || m.search.result.Files[0].Path != filepath.Join(root, "main.go") {
		t.Fatalf("changed file search: %+v", m.search.result)
	}
	drain(t, m, m.openFileInExplorer(m.quickFilePath("main.go")))
	if m.document() == nil || m.document().Path != filepath.Join(root, "main.go") ||
		m.current() == nil || m.current().file != "main.go" {
		t.Fatal("Go to File did not open and reveal the workspace file")
	}
	drain(t, m, m.createEntry("created.go", false))
	if _, err := os.Stat(filepath.Join(root, "created.go")); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceFilesAreUsableDuringGitDiscovery(t *testing.T) {
	parent := explorerWorkspace(t)
	defer parent.Close()
	root := filepath.Join(parent.repo.Root, "cmd")
	file := filepath.Join(root, "main.go")
	pending, err := gitservice.PrepareWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	m := New(t.Context(), pending, false)
	defer m.Close()
	m.SetSession(config.Session{EditorLayout: config.EditorLayout{Tabs: []config.SessionTab{
		{Kind: "file", Path: file},
		{Kind: "diff", Path: "cmd/main.go"},
	}}})
	drain(t, m, m.restoreSession())
	drain(t, m, m.refresh())
	doc := m.document()
	if doc == nil || doc.Path != file || len(m.items) != 2 || m.items[1].file != "main.go" {
		t.Fatal("workspace files did not load before Git")
	}
	if len(m.tabs) != 2 || m.tabs[1].diff.afterDiscovery == nil {
		t.Fatal("saved Git diff did not wait for discovery")
	}
	doc.Insert("// saved before Git discovery\n")
	drain(t, m, m.save())
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "saved before Git discovery") {
		t.Fatalf("save during discovery: %q, %v", data, err)
	}
	doc.Insert("// unsaved edit\n")
	resolved := pending.Discover(t.Context())
	_, cmd := m.Update(repositoryDiscoveredMsg{repo: resolved, hasRepository: true})
	drain(t, m, cmd)
	if m.document() != doc || !doc.Dirty() || m.repo.Root != parent.repo.Root {
		t.Fatal("attaching Git displaced the active file or its edits")
	}
	if d := m.tabs[1].diff; d.afterDiscovery != nil || d.diffLoading || d.patch.Raw == "" {
		t.Fatal("saved diff did not load after Git discovery")
	}
}

func TestExplorerCreatesFilesAndFolders(t *testing.T) {
	m := explorerWorkspace(t)
	t.Cleanup(m.Close)
	m.selected = m.sidebarRowWithKey("cmd")
	press(m, "c")
	l := m.dialogLayout()
	top := strings.Split(plain(m.View().Content), "\n")[l.y]
	if m.modal != "newFile" || len(l.content) != 1 || !strings.Contains(top, "╭─ New File ─") || strings.TrimSpace(plain(l.content[0])) != "cmd/" {
		t.Fatalf("new file dialog must show a single path input with the selected directory: %q, %q", top, l.content)
	}
	m.Update(tea.PasteMsg{Content: "nested/created.go"})
	drain(t, m, press(m, "enter"))
	created := filepath.Join(m.repo.Root, "cmd", "nested", "created.go")
	if _, err := os.Stat(created); err != nil {
		t.Fatalf("new file was not created: %v", err)
	}
	if m.document() == nil || m.document().Path != created {
		t.Fatal("new file was not opened")
	}
	press(m, "c")
	if m.modal != "" {
		t.Fatal("editor focus intercepted the Vim change key")
	}
	m.sidebar = true
	m.selected = m.sidebarRowWithKey("cmd/nested/created.go")
	press(m, "c")
	if m.modal != "newFile" || m.input.Value() != "cmd/nested/" {
		t.Fatal("new entry did not start in the selected file's directory")
	}
	press(m, "esc")
	m.Update(tea.KeyPressMsg{Code: tea.KeyF7})
	m.selected = 0
	press(m, "c")
	if m.modal != "newFile" || m.input.Value() != "cmd/nested/" {
		t.Fatal("context menu shortcut did not use its original directory")
	}
	m.Update(tea.PasteMsg{Content: "empty/deep/"})
	drain(t, m, press(m, "enter"))
	info, err := os.Stat(filepath.Join(m.repo.Root, "cmd", "nested", "empty", "deep"))
	if err != nil || !info.IsDir() || m.sidebarRowWithKey("cmd/nested/empty/deep") < 0 || m.document() == nil || m.document().Path != created {
		t.Fatalf("nested folder was not created and shown in the tree: %v", err)
	}
	m.selected = 0
	m.newEntry(true)
	m.input.SetValue("new-folder")
	drain(t, m, press(m, "enter"))
	info, err = os.Stat(filepath.Join(m.repo.Root, "new-folder"))
	if err != nil || !info.IsDir() {
		t.Fatalf("new folder: %v", err)
	}
}

func TestHorizontalNavigationAndFileSearch(t *testing.T) {
	m := explorerWorkspace(t)
	for _, nav := range m.navigation() {
		if nav.section == changes {
			drain(t, m, m.click(tea.MouseClickMsg{X: nav.x + 1, Y: tabRow, Button: tea.MouseLeft}))
			if m.section != changes {
				t.Fatal("source control navigation missed")
			}
			break
		}
	}
	m.openQuickFiles()
	m.input.SetValue("README.md")
	drain(t, m, press(m, "enter"))
	if m.document() == nil || !strings.HasSuffix(m.document().Path, "README.md") {
		t.Fatal("file search did not open selected file")
	}
}

func TestExplorerStatusAggregationKeepsConflictPriority(t *testing.T) {
	m := explorerWorkspace(t)
	m.treeEntries = []files.Entry{{Path: "src", Label: "src", Directory: true}, {Path: "src/nested", Label: "nested", Directory: true}, {Path: "src/nested/typed.go", Label: "typed.go"}}
	m.snapshot.Changes = []gitservice.Change{
		{Path: "src/conflict.go", Index: 'U', Worktree: 'U'},
		{Path: "src/new.go", Index: '?', Worktree: '?'},
		{Path: "src/nested/typed.go", Index: ' ', Worktree: 'T'},
	}
	rows := m.explorerItems()
	if rows[1].status != '!' || rows[2].status != 'T' || rows[3].status != 'T' {
		t.Fatalf("status aggregation lost severity: %+v", rows)
	}
}

func TestExplorerDeleteConfirmsCancelsAndRefreshes(t *testing.T) {
	m := explorerWorkspace(t)
	defer m.Close()
	for i, entry := range m.items {
		if entry.file == "README.md" {
			m.selected = i
		}
	}
	path := filepath.Join(m.repo.Root, "README.md")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal != "confirm" {
		t.Fatal("delete did not ask for confirmation")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("file removed before confirmation")
	}
	press(m, "esc")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("cancel removed file")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	drain(t, m, press(m, "enter"))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
	for _, entry := range m.items {
		if entry.file == "README.md" {
			t.Fatal("deleted file remains in explorer")
		}
	}
}

func TestExplorerDeleteProtectsDirtyFilesAndOtherSections(t *testing.T) {
	m := explorerWorkspace(t)
	defer m.Close()
	m.openFile("README.md")
	for i, entry := range m.items {
		if entry.file == "README.md" {
			m.selected = i
		}
	}
	m.sidebar = true
	m.document().Insert("unsaved")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal != "" || !strings.Contains(m.notice, "unsaved") {
		t.Fatal("dirty file deletion was allowed")
	}
	m.document().Undo()
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal != "confirm" {
		t.Fatal("clean file could not be deleted")
	}
	m.document().Insert("changed while confirming")
	drain(t, m, press(m, "enter"))
	if _, err := os.Stat(filepath.Join(m.repo.Root, "README.md")); err != nil {
		t.Fatal("confirmation did not recheck dirty buffer")
	}
	drain(t, m, m.selectSection(changes))
	m.selected = len(m.items) - 1
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal != "" || m.busy {
		t.Fatal("delete applied outside explorer")
	}
}

func TestExplorerDeleteFolderConfirmsAndProtectsDirtyDescendants(t *testing.T) {
	m := explorerWorkspace(t)
	defer m.Close()
	m.openFile("cmd/main.go")
	for i, entry := range m.items {
		if entry.folder == "cmd" {
			m.selected = i
		}
	}
	m.sidebar = true
	m.document().Insert("unsaved")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.modal != "" || !strings.Contains(m.notice, "unsaved") {
		t.Fatal("folder containing dirty file could be deleted")
	}
	m.document().Undo()
	m.Update(tea.KeyPressMsg{Code: tea.KeyF7})
	chooseContextAction(t, m, "Delete Folder…")
	if m.modal != "confirm" || !strings.Contains(m.confirmationDetail, "all its contents") {
		t.Fatal("folder deletion did not explain recursive removal")
	}
	m.document().Insert("changed while confirming")
	drain(t, m, press(m, "enter"))
	path := filepath.Join(m.repo.Root, "cmd/main.go")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("folder confirmation failed to recheck dirty descendants")
	}
	m.document().Undo()
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	press(m, "esc")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("cancel deleted folder contents")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	drain(t, m, press(m, "enter"))
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("folder remains after confirmation: %v", err)
	}
	for _, entry := range m.items {
		if entry.folder == "cmd" || strings.HasPrefix(entry.file, "cmd/") {
			t.Fatal("deleted folder remains in explorer")
		}
	}
}
