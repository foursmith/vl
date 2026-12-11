package app

import (
	"strings"
	"testing"

	"github.com/foursmith/vl/internal/config"
)

func TestEditorWrapRendersContinuationWithSourceColumns(t *testing.T) {
	const source = "const result\n123456789👩‍💻中e\u0301\nlast"
	m := newWrapInputEditor(t, source)
	rows := m.editorLines()
	want := []string{"    1  const", "       result", "    2  123456789", "       👩‍💻中e\u0301", "    3  last"}
	for i, expected := range want {
		if got := strings.TrimRight(plain(rows[i]), " "); got != expected {
			t.Fatalf("row %d = %q, want %q", i, got, expected)
		}
	}
	tab := &m.tabs[m.activeTab]
	if row, cell := tab.editorCaret(1, 12); row != 3 || cell != 2 {
		t.Fatalf("caret after emoji = (%d, %d), want (3, 2)", row, cell)
	}
	if got := tab.editorColumnAt(1, 1, 3); got != 12 {
		t.Fatalf("cell in wide glyph resolved to column %d, want 12", got)
	}
	if tab.doc.Dirty() || tab.doc.Text != source {
		t.Fatal("wrap changed the source document")
	}
}

func TestEditorWrapBreaksAtIdeographs(t *testing.T) {
	m := newWrapInputEditor(t, "x 中文自动换行测试\nx 中文自动，测试\nx 中文alphabet")
	rows := m.editorLines()
	want := []string{
		"    1  x 中文自动", "       换行测试",
		"    2  x 中文自", "       动，测试",
		"    3  x 中文", "       alphabet",
	}
	for i, expected := range want {
		if got := strings.TrimRight(plain(rows[i]), " "); got != expected {
			t.Fatalf("row %d = %q, want %q", i, got, expected)
		}
	}
}

func TestEditorWrapRestoresViewportAnchorAcrossWidthChanges(t *testing.T) {
	m := newWrapInputEditor(t, strings.Repeat("0123456789", 30))
	store := &config.FilePositionStore{Dir: t.TempDir()}
	m.SetFilePositionStore(store)
	tab := &m.tabs[m.activeTab]
	tab.doc.SetPosition(0, 51)
	tab.setEditorDisplayTop(4)
	if err := m.SaveFilePositions(); err != nil {
		t.Fatal(err)
	}
	m.SetTerminalSize(editorGutterWidth+12, 9)
	if got := tab.editorDisplayTop(); got != 3 || tab.topWrapColumn != 40 {
		t.Fatalf("resize moved the anchor: display row %d, source column %d", got, tab.topWrapColumn)
	}
	m.SetTerminalSize(editorGutterWidth+10, 9)
	if got := tab.editorDisplayTop(); got != 4 {
		t.Fatalf("resizing back left top at %d, want 4", got)
	}
	other, err := NewEditor(t.Context(), tab.doc.Path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	other.SetTerminalSize(editorGutterWidth+10, 9)
	other.setEditorWordWrap(true)
	other.SetFilePositionStore(store)
	restored := &other.tabs[other.activeTab]
	if got := restored.editorDisplayTop(); got != 4 || restored.topWrapColumn != 40 {
		t.Fatalf("reopen moved the anchor: display row %d, source column %d", got, restored.topWrapColumn)
	}
	// Reading ahead with the wheel or minimap leaves the source cursor behind.
	tab.setEditorDisplayTop(18)
	m.SetTerminalSize(editorGutterWidth+12, 9)
	if got := tab.editorDisplayTop(); got != 15 || tab.topWrapColumn != 180 {
		t.Fatalf("resize followed the offscreen caret: display row %d, source column %d", got, tab.topWrapColumn)
	}
}
