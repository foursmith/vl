package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/diff"
)

func checkGroupFrame(t *testing.T, m *Model) string {
	t.Helper()
	v := m.View()
	lines := strings.Split(v.Content, "\n")
	if len(lines) != m.height {
		t.Fatalf("frame has %d lines, want %d", len(lines), m.height)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w != m.width {
			t.Fatalf("row %d has width %d, want %d: %q", i, w, m.width, plain(line))
		}
	}
	if c := v.Cursor; c != nil && (c.X < m.mainX() || c.X >= m.mainX()+m.mainWidth() || c.Y < m.contentRow() || c.Y >= m.mainBottom()) {
		t.Fatalf("cursor outside pane: %v", c)
	}
	return plain(v.Content)
}

func TestEditorGroupsShareBufferAndKeepIndependentViews(t *testing.T) {
	m := tabWorkspace(t, 2)
	defer m.Close()
	m.openFile("file0.go")
	m.setVimDisabled(true)
	d := m.document()
	d.Edit(strings.Repeat("中文 👨‍💻 é العربية\n", 100))
	d.SetPosition(2, 1)
	press(m, "ctrl+\\")
	if m.grid == nil || m.document() == d || m.document().Document != d.Document || m.grid.first.group == m.editorGroup || m.sidebar {
		t.Fatal("split did not open a second view of the file")
	}
	if text := checkGroupFrame(t, m); strings.Count(text, "file0.go") < 2 || strings.Count(text, "▎") != 1 {
		t.Fatalf("expected one focused tab across two groups: %s", text)
	}
	m.document().SetPosition(70, 2)
	m.ensureEditor()
	m.Update(tea.PasteMsg{Content: "patch"})
	if m.grid.first.group.tabs[0].top != 0 || m.tabs[0].top == 0 || !strings.Contains(d.Text, "patch") {
		t.Fatal("cursor followed the other group")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	if row, col := m.document().Position(); row != 2 || col != 1 || m.activeTab != 0 {
		t.Fatalf("restored %d:%d on %d", row, col, m.activeTab)
	}
	press(m, "ctrl+z")
	if strings.Contains(d.Text, "patch") {
		t.Fatal("undo did not use shared history")
	}
	m.openFile("file1.go")
	if len(m.tabs) != 2 {
		t.Fatal("opening another file replaced the other group")
	}
	m.selectAdjacentTab(1)
	if m.activeTab != 0 {
		t.Fatal("cycling tabs escaped group")
	}
	m.closeOtherTabsExcept(m.activeTab)
	press(m, "ctrl+w")
	if m.grid != nil || len(m.tabs) != 1 || m.document().Document != d.Document || !d.Dirty() || m.confirmationDialog() {
		t.Fatal("closing a duplicate discarded or prompted for a shared document")
	}
	press(m, "ctrl+w")
	if !hasSaveConfirmation(m) {
		t.Fatal("final close omitted the save prompt")
	}
}

func TestEditorGroupLayoutInputAndResize(t *testing.T) {
	m := tabWorkspace(t, 3)
	defer m.Close()
	m.openFile("file0.go")
	m.document().Edit(strings.Repeat("hello world\n", 100))
	m.SetTerminalSize(149, 33)
	m.openSideEntry(item{file: "file1.go"})
	if m.grid == nil || m.grid.first.group.tabs[0].doc.Document == m.document().Document {
		t.Fatal("side open failed")
	}
	m.Update(tea.MouseClickMsg{X: m.mainX() + m.mainWidth() - 2, Y: m.mainY(), Button: tea.MouseLeft, Mod: tea.ModAlt})
	m.openFile("file2.go")
	if m.mainY() == 0 || m.editorGroup != m.grid.second.second.group {
		t.Fatal("expected editor at bottom right")
	}
	checkGroupFrame(t, m)
	bottom := m.editorGroup
	left := m.grid.first.group
	m.Update(tea.MouseWheelMsg{X: left.bounds.Min.X + 9, Y: 6, Button: tea.MouseWheelDown})
	if m.editorGroup != bottom || left.tabs[0].top != 3 {
		t.Fatal("wheel changed focus or scrolled wrong pane")
	}
	x := m.grid.divider.Min.X
	m.Update(tea.MouseClickMsg{X: x, Y: 4, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x - 6, Y: 4, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: x - 6, Y: 4, Button: tea.MouseLeft})
	if m.grid.divider.Min.X != x-6 || m.editorGroup != bottom {
		t.Fatal("separator drag changed focus or failed")
	}
	m.Update(tea.MouseClickMsg{X: left.bounds.Min.X + 9, Y: 4, Button: tea.MouseLeft})
	if r, c := m.document().Position(); m.editorGroup != left || r != 5 || c != 2 {
		t.Fatalf("click at %d:%d, group=%v", r, c, m.editorGroup)
	}
	m.Update(tea.MouseReleaseMsg{X: left.bounds.Min.X + 9, Y: 4, Button: tea.MouseLeft})
	for _, size := range [][2]int{{30, 8}, {40, 12}, {75, 25}, {166, 28}, {198, 32}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		checkGroupFrame(t, m)
	}
	if m.compactGroups || bottom.bounds.Empty() {
		t.Fatal("resize lost editors")
	}
	m.SetSidebarLayout(34, true)
	m.Update(tea.KeyPressMsg{Code: tea.KeyF6, Mod: tea.ModShift})
	if m.editorGroup != bottom {
		t.Fatal("previous group order")
	}
	checkGroupFrame(t, m)
	m.joinGroups()
	checkGroupFrame(t, m)
	if m.grid != nil || len(m.tabs) != 3 || filepath.Base(m.document().Path) != "file2.go" {
		t.Fatal("join lost tabs or kept duplicate")
	}
}

func TestEditorGroupSharesDiskReloadAndDiffLayouts(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(196, 24)
	m.tabs[0].reloadSeq = 7
	press(m, "ctrl+\\")
	path := m.document().Path
	if err := os.WriteFile(path, []byte("reloaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	drain(t, m, m.reloadWatchedFiles([]string{path}))
	if m.document().Text != "reloaded\n" || m.grid.first.group.tabs[0].doc.Document != m.document().Document {
		t.Fatal("reload detached a view")
	}
	m.openDiffTab(diffTarget{path: "file0.go"})
	m.patch = diff.Parse("@@ -1 +1 @@\n-previous\n+current\n")
	m.renderDiff()
	orig := m.diffState
	m.Update(tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl | tea.ModShift})
	if m.diffState == orig || m.patch.Raw != orig.patch.Raw {
		t.Fatal("split didn't create an independent diff viewport")
	}
	if text := checkGroupFrame(t, m); strings.Count(text, "previous") != 2 {
		t.Fatalf("missing diff: %s", text)
	}
	m.closeTab()
	m.closeTab()
	if m.document() == nil || m.grid == nil {
		t.Fatal("closing diffs lost text group")
	}
	checkGroupFrame(t, m)
}

func TestEditorGroupSessionAndMissingFiles(t *testing.T) {
	m := tabWorkspace(t, 2)
	defer m.Close()
	m.openFile("file0.go")
	m.document().SetPosition(0, 2)
	press(m, "ctrl+\\")
	m.document().SetPosition(0, 6)
	m.openFile("file1.go")
	m.activateTab(0)
	m.grid.ratio = .36
	s := m.Session()
	restore := func() *Model {
		n := New(t.Context(), m.repo, false)
		t.Cleanup(n.Close)
		n.SetSession(s)
		n.Update(restoreSessionMsg{})
		checkGroupFrame(t, n)
		return n
	}
	n := restore()
	if n.grid == nil || n.grid.ratio != .36 || n.activeTab != 0 || n.editorGroup != n.grid.second.group || n.grid.first.group.tabs[0].doc.Document != n.document().Document || n.document().Cursor != 6 {
		t.Fatal("session lost the shared editor, layout or focused view")
	}
	n.focusGroup(n.adjacentGroup(1))
	if n.document().Cursor != 2 {
		t.Fatal("background cursor wasn't restored")
	}
	n.reloadCleanTabs()
	if n.grid.second.group.tabs[0].doc.Document != n.document().Document {
		t.Fatal("refresh duplicated the file buffer")
	}
	if err := os.Remove(n.document().Path); err != nil {
		t.Fatal(err)
	}
	n = restore()
	if n.grid != nil || len(n.tabs) != 1 || filepath.Base(n.document().Path) != "file1.go" {
		t.Fatal("missing editor left an empty group")
	}
}

func TestEditorGroupQuickFileAndPosition(t *testing.T) {
	m := tabWorkspace(t, 3)
	defer m.Close()
	m.snapshot.Files = []string{"file0.go", "file1.go", "file2.go"}
	m.openFile("file0.go")
	openSide := func(query string) {
		m.openQuickFiles()
		m.Update(tea.PasteMsg{Content: query})
		drain(t, m, press(m, "ctrl+\\"))
	}
	openSide("file1.go:1:6")
	if m.grid == nil || m.modal != "" || filepath.Base(m.document().Path) != "file1.go" || m.document().Cursor != 5 {
		t.Fatal("Go to File did not open the requested position on the right")
	}
	right := m.editorGroup
	m.focusGroup(m.grid.first.group)
	openSide("file2.go")
	if m.editorGroup != right || len(m.tabs) != 2 || filepath.Base(m.document().Path) != "file2.go" {
		t.Fatal("Go to File did not reuse the right group")
	}
	m.focusGroup(m.grid.first.group)
	m.document().SetPosition(0, 7)
	openSide(":1:3")
	if m.editorGroup != right || m.document().Document != m.grid.first.group.tabs[0].doc.Document || m.document().Cursor != 2 {
		t.Fatal("current-file location didn't open in the other group")
	}
	m.focusGroup(m.grid.first.group)
	if m.document().Cursor != 7 {
		t.Fatal("opening an existing file in another group moved its original caret")
	}
	checkGroupFrame(t, m)
}

func TestEditorGroupsFollowSharedEdits(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.setVimDisabled(true)
	d := m.document()
	d.Edit(strings.Repeat("abc\n", 100))
	d.SetPosition(70, 2)
	m.ensureEditor()
	top := m.tabs[0].top
	press(m, "ctrl+\\")
	m.document().SetPosition(0, 0)
	m.Update(tea.PasteMsg{Content: "你好👋\n"})
	m.focusGroup(m.grid.first.group)
	if line, col := d.Position(); line != 71 || col != 2 || m.tabs[0].top != top+1 {
		t.Fatalf("shared insert lost position at %d:%d top %d, previously %d", line, col, m.tabs[0].top, top)
	}
	m.focusGroup(m.grid.second.group)
	press(m, "ctrl+z")
	m.focusGroup(m.grid.first.group)
	if line, col := d.Position(); line != 70 || col != 2 || m.tabs[0].top != top {
		t.Fatal("shared undo lost position")
	}
}

func TestEditorGroupStageFollowsBothDiffs(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.section = changes
	drain(t, m, m.refresh())
	drain(t, m, m.openSelected())
	drain(t, m, press(m, "ctrl+\\"))
	right := m.editorGroup
	for _, staged := range []bool{true, false} {
		_, cmd := m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModShift, Text: "S"})
		drain(t, m, cmd)
		if m.grid == nil || m.editorGroup != right || len(m.tabs) != 1 || len(m.grid.first.group.tabs) != 1 {
			t.Fatalf("stage=%t lost a diff or changed focus: %d tabs, %s", staged, len(m.tabs), m.notice)
		}
		for i, tab := range []*tab{m.grid.first.group.activeEditorTab(), right.activeEditorTab()} {
			if tab.diff.diffStaged != staged || !strings.Contains(tab.diff.patch.Raw, "+package main") {
				t.Fatalf("diff %d did not follow index after stage=%t", i, staged)
			}
		}
		checkGroupFrame(t, m)
	}
}

func TestSplitRightUsesFocusedFileAndMenuTarget(t *testing.T) {
	m := tabWorkspace(t, 3)
	defer m.Close()
	m.openFile("file0.go")
	left := m.document()
	m.openFile("file1.go")
	m.sidebar = true
	m.items = []item{{key: "file2.go", file: "file2.go"}}
	m.selected = 0
	m.workbenchKeymap = testKeybindings(t, []byte(`[{"command":"editor.splitRight","keys":"F8"},{"command":"editor.splitDown","keys":[]}]`))
	if m.commandShortcutHint(commandSplitRight) != "F8" || m.commandShortcutHint(commandSplitDown) != "" {
		t.Fatal("split command hints did not match configured bindings")
	}
	key := tea.KeyPressMsg{Code: tea.KeyF8}
	m.openContextMenu(m.mainX()+2, m.mainY())
	m.Update(key)
	if m.grid == nil || m.document().Document != left.Document || m.contextMenu != nil {
		t.Fatal("the selected Explorer file took precedence over the tab menu target")
	}
	m.focusGroup(m.grid.first.group)
	m.sidebar = true
	_, cmd := m.Update(key)
	drain(t, m, cmd)
	if m.editorGroup != m.grid.second.group || filepath.Base(m.document().Path) != "file2.go" {
		t.Fatal("the Explorer shortcut did not use the selected file")
	}
	m.focusGroup(m.grid.first.group)
	m.snapshot.Files = []string{"file1.go"}
	m.openQuickFiles()
	press(m, "ctrl+\\")
	if m.modal != "quick" {
		t.Fatal("the old shortcut still opened a file from Go to File")
	}
	_, cmd = m.Update(key)
	drain(t, m, cmd)
	if m.editorGroup != m.grid.second.group || filepath.Base(m.document().Path) != "file1.go" || m.modal != "" {
		t.Fatal("Go to File did not follow the same binding as Explorer")
	}
}

func TestEditorGroupImageViewsAndSession(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	path := filepath.Join(m.repo.Root, "pic.png")
	writePreviewPNG(t, path, 9, 5)
	m.openFile("pic.png")
	m.splitEditor(m.activeTab, false)
	m.openFile("file0.go")
	left, right := m.grid.first.group, m.grid.second.group
	m.focusGroup(left)
	if m.openSideDocument(filepath.Join(m.repo.Root, "missing.go")) || m.editorGroup != left {
		t.Fatal("failed side open changed the focused group")
	}
	m.focusGroup(right)
	m.activateTab(0)
	n := New(t.Context(), m.repo, false)
	defer n.Close()
	n.SetSession(m.Session())
	n.Update(restoreSessionMsg{})
	if n.grid == nil || n.grid.first.group.tabs[0].image == nil || n.tabs[0].image == nil || n.grid.first.group.tabs[0].image.id == n.tabs[0].image.id {
		t.Fatal("restored image views must have distinct terminal placements")
	}
	writePreviewPNG(t, path, 13, 5)
	drain(t, n, n.reloadWatchedFiles([]string{n.currentImage().Path}))
	for i, im := range []*imageState{n.grid.first.group.tabs[0].image, n.tabs[0].image} {
		if im.Bounds().Dx() != 13 {
			t.Fatalf("stale pixels in image view %d", i)
		}
	}
	checkGroupFrame(t, n)
}

func TestEditorGroupExplorerOpensSameImage(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	writePreviewPNG(t, filepath.Join(m.repo.Root, "pic.png"), 9, 5)
	m.openFile("pic.png")
	left := m.tabs[0].image
	m.sidebar = true
	m.items = []item{{key: "pic.png", file: "pic.png"}}
	m.selected = 0
	press(m, "ctrl+\\")
	if m.grid == nil || m.currentImage() == nil || m.tabs[m.activeTab].image == left || m.tabs[m.activeTab].image.id == left.id {
		t.Fatal("Explorer did not open an independent image view")
	}
	checkGroupFrame(t, m)
}

func TestEditorGroupImageUsesOwnViewport(t *testing.T) {
	m := zoomWorkspace(t)
	defer m.Close()
	m.splitEditor(m.activeTab, false)
	m.grid.ratio = .65
	m.layoutGroups()
	left := m.forGroup(m.grid.first.group)
	right := m.activeEditorTab().image
	right.zoom = 2
	imageUploadOutput(t, m)
	if left.activeEditorTab().image.region != left.imageRegion() || right.region != m.imageRegion() {
		t.Fatal("image raster used the other group's viewport")
	}
	m.openFile("file0.go")
	left.activeEditorTab().image.zoom = 1.5
	m.prepareImageUploads()
	if m.imageRaster == nil || m.imageRaster.region != left.imageRegion() {
		t.Fatal("background image did not schedule its own raster while editing text")
	}
}

func TestEditorGroupClonesVisualSelection(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	left := m.document()
	press(m, "v")
	press(m, "l")
	press(m, "ctrl+\\")
	press(m, "l")
	if left.SelectedText() != "pa" || m.document().SelectedText() != "pac" {
		t.Fatal("split did not preserve independent Visual selections")
	}
}

func TestEditorGroupSplitKeepsVisibleCursorInBothPanes(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.document().Edit(strings.Repeat("line\n", 80))
	m.SetEditorPosition(45, 2)
	m.splitEditor(m.activeTab, true)
	for p := range m.visibleGroups {
		if p.editorViewportDetached() {
			t.Fatal("shrinking a pane during split hid its cursor")
		}
	}
}

func TestEditorGroupInsertIdenticalLine(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.setVimDisabled(true)
	m.document().Edit("abc\nabc\nxyz\n")
	m.document().SetPosition(1, 2)
	press(m, "ctrl+\\")
	m.document().SetPosition(0, 0)
	m.Update(tea.PasteMsg{Content: "abc\n"})
	m.focusGroup(m.grid.first.group)
	if row, col := m.document().Position(); row != 2 || col != 2 {
		t.Fatalf("expected original second line to move down, got %d:%d", row+1, col+1)
	}
	m.focusGroup(m.grid.second.group)
	press(m, "ctrl+z")
	m.focusGroup(m.grid.first.group)
	if row, col := m.document().Position(); row != 1 || col != 2 {
		t.Fatalf("undo lost position at %d:%d", row+1, col+1)
	}
}
