package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/highlight"
)

func renameWorkspace(t *testing.T) *Model {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := explorerWorkspace(t)
	t.Cleanup(m.Close)
	return m
}

func selectRenameEntry(t *testing.T, m *Model, path string) {
	t.Helper()
	m.selected = m.sidebarRowWithKey(path)
	if m.selected < 0 {
		t.Fatalf("missing Explorer entry %q", path)
	}
}

func confirmExplorerRename(t *testing.T, m *Model, from, to string) {
	t.Helper()
	if m.modal != "renameEntry" || m.input.Value() != from {
		t.Fatalf("rename dialog = %q, input = %q, want %q", m.modal, m.input.Value(), from)
	}
	m.input.SetValue(to)
	drain(t, m, press(m, "enter"))
}

func renameFromExplorer(t *testing.T, m *Model, from, to string) {
	t.Helper()
	selectRenameEntry(t, m, from)
	m.sidebar = true
	drain(t, m, press(m, "i"))
	confirmExplorerRename(t, m, filepath.Base(from), to)
}

func TestExplorerRenameDialogTitleAndCaret(t *testing.T) {
	m := renameWorkspace(t)
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	selectRenameEntry(t, m, "README.md")
	drain(t, m, m.openRenameEntry(true))
	l := m.dialogLayout()
	if len(l.content) != 1 || l.y+3 > m.bodyHeight() {
		t.Fatalf("rename dialog does not fit the compact viewport: %+v", l)
	}
	top := strings.Split(plain(m.View().Content), "\n")[l.y]
	if !strings.Contains(top, "╭─ Rename ─") || strings.TrimSpace(plain(l.content[0])) != "README.md" {
		t.Fatalf("rename dialog must put the title in the border and the name on its own line: %q", top)
	}
	drain(t, m, press(m, "esc"))
	if m.modal != "" {
		t.Fatal("Esc did not dismiss the rename dialog")
	}
	drain(t, m, m.openRenameEntry(true))
	name := "说明" + strings.Repeat("文", 20) + ".md"
	m.input.SetValue(name)
	l = m.dialogLayout()
	view := m.View()
	if c := view.Cursor; c == nil || c.Y != l.input.y || c.X < l.input.x || c.X > l.input.x+l.input.width {
		t.Fatalf("caret escaped the scrolled filename field: %+v", c)
	}
	m.input.buffer.Move("home", false)
	m.Update(tea.MouseClickMsg{X: l.input.x + 2, Y: l.input.y, Button: tea.MouseLeft})
	if position := m.input.Position(); position != 1 {
		t.Fatalf("click after a wide filename character placed the caret at %d", position)
	}
	drain(t, m, press(m, "enter"))
	if _, err := os.Stat(filepath.Join(m.repo.WorkspaceRoot(), name)); err != nil {
		t.Fatalf("Enter did not submit the filename: %v", err)
	}
}

func TestExplorerRenameFolderKeepsUnsavedDocument(t *testing.T) {
	m := renameWorkspace(t)
	drain(t, m, m.openFileInExplorer("cmd/main.go"))
	doc := m.document()
	if doc == nil || !m.expanded["cmd"] {
		t.Fatal("fixture did not open the document and expand its folder")
	}
	doc.Insert("// Unsaved\n")
	doc.SetPosition(1, 4)
	oldPath, text := doc.Path, doc.Text

	selectRenameEntry(t, m, "cmd")
	m.sidebar = true
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyF7})
	drain(t, m, cmd)
	drain(t, m, press(m, "i"))
	confirmExplorerRename(t, m, "cmd", "renamed folder")

	newPath := filepath.Join(m.repo.WorkspaceRoot(), "renamed folder", "main.go")
	if m.document() != doc || doc.Path != newPath || doc.Text != text || !doc.Dirty() {
		t.Fatalf("rename did not retain dirty document at %q, got %q", newPath, doc.Path)
	}
	if row, column := doc.Position(); row != 1 || column != 4 {
		t.Fatalf("rename moved the caret to %d:%d", row, column)
	}
	if entry := m.current(); entry == nil || entry.folder != "renamed folder" || !m.expanded["renamed folder"] || m.sidebarRowWithKey("renamed folder/main.go") < 0 {
		t.Fatal("renamed folder lost its selection or expansion")
	}
	data, err := os.ReadFile(newPath)
	if err != nil || string(data) != "package main\n" {
		t.Fatalf("rename unexpectedly changed the saved contents to %q, %v", data, err)
	}
	drain(t, m, m.save())
	if data, err := os.ReadFile(newPath); err != nil || string(data) != text || doc.Dirty() {
		t.Fatalf("dirty document did not save at the new path, got %q, %v", data, err)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old path remains after rename and save, err = %v", err)
	}
}

func TestExplorerRenameRetargetsOpenCaseAlias(t *testing.T) {
	m := renameWorkspace(t)
	root := m.repo.WorkspaceRoot()
	actual := filepath.Join(root, "README.md")
	alias := filepath.Join(root, "readme.md")
	info, err := os.Stat(actual)
	if err != nil {
		t.Fatal(err)
	}
	aliasInfo, err := os.Stat(alias)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !os.SameFile(info, aliasInfo) {
		t.Skip("workspace filesystem distinguishes case aliases")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !m.openDocument(alias, false) {
		t.Fatalf("could not open case alias %q", alias)
	}
	doc := m.document()
	if filepath.Base(doc.Path) != filepath.Base(alias) {
		t.Skip("the editor canonicalizes filename casing on this platform")
	}
	doc.Insert("unsaved through alias\n")
	renameFromExplorer(t, m, "README.md", "Project.md")
	newPath := filepath.Join(root, "Project.md")
	if m.document() != doc || doc.Path != newPath || !doc.Dirty() {
		t.Fatalf("open case alias did not follow rename to %q, got %q", newPath, doc.Path)
	}
	drain(t, m, m.save())
	if data, err := os.ReadFile(newPath); err != nil || string(data) != doc.Text || doc.Dirty() {
		t.Fatalf("renamed case alias did not save at its new path, got %q, %v", data, err)
	}
}

func TestExplorerRenameFromPaletteRecomputesFolds(t *testing.T) {
	m := renameWorkspace(t)
	root := m.repo.WorkspaceRoot()
	if err := os.WriteFile(filepath.Join(root, "cmd", "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(42)\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	drain(t, m, m.openFileInExplorer("cmd/main.go"))
	doc := m.document()
	doc.SetPosition(2, 0)
	m.editorFold("c")
	tab := &m.tabs[m.activeTab]
	if len(tab.folds) == 0 || len(tab.scopes) == 0 {
		t.Fatal("fixture did not contain a folded Go scope")
	}
	selectRenameEntry(t, m, "cmd/main.go")
	drain(t, m, m.openPalette())
	m.input.SetValue(">explorer.rename")
	drain(t, m, press(m, "enter"))
	confirmExplorerRename(t, m, "main.go", "main.txt")

	if m.document() != doc || filepath.Base(doc.Path) != "main.txt" {
		t.Fatal("command palette did not retarget the original document")
	}
	if len(tab.folds) != 0 || len(tab.scopes) != 0 {
		t.Fatalf("plain-text file kept folds %v or Go scopes %v", tab.folds, tab.scopes)
	}
}

func TestExplorerRenamePreservesExplicitSyntax(t *testing.T) {
	m := renameWorkspace(t)
	drain(t, m, m.openFileInExplorer("README.md"))
	tab := &m.tabs[m.activeTab]
	m.setFileSyntax(tab.syntaxRecord, highlight.LanguageByID("go"))
	if m.activeSyntax().ID != "go" {
		t.Fatal("fixture did not set a syntax override")
	}
	renameFromExplorer(t, m, "README.md", "README-renamed.md")
	newPath := filepath.Join(m.repo.WorkspaceRoot(), "README-renamed.md")
	if tab.path() != newPath || m.activeSyntax().ID != "go" {
		t.Fatal("renamed tab lost its explicit syntax")
	}
	record, err := config.FileSyntaxPath(newPath)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := config.LoadFileSyntax(record); err != nil || id != "go" {
		t.Fatalf("new path did not retain syntax for reopening, got %q, %v", id, err)
	}
}

func TestExplorerRenameRejectsExistingDestination(t *testing.T) {
	m := renameWorkspace(t)
	root := m.repo.WorkspaceRoot()
	destination := filepath.Join(root, "notes.md")
	if err := os.WriteFile(destination, []byte("Existing destination\n"), 0644); err != nil {
		t.Fatal(err)
	}
	drain(t, m, m.openFileInExplorer("README.md"))
	doc := m.document()
	oldPath := doc.Path
	doc.Insert("unsaved\n")
	renameFromExplorer(t, m, "README.md", "notes.md")
	if !strings.Contains(strings.ToLower(m.notice), "exist") {
		t.Fatalf("destination conflict was not reported, notice = %q", m.notice)
	}
	if m.document() != doc || doc.Path != oldPath || !doc.Dirty() {
		t.Fatal("failed rename changed the original document")
	}
	if data, err := os.ReadFile(oldPath); err != nil || string(data) != "# Workspace\n" {
		t.Fatalf("failed rename changed the original file, got %q, %v", data, err)
	}
	if data, err := os.ReadFile(destination); err != nil || string(data) != "Existing destination\n" {
		t.Fatalf("failed rename changed the existing destination, got %q, %v", data, err)
	}
}
