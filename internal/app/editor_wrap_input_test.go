package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func newWrapInputEditor(t *testing.T, source string) *Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := NewEditor(t.Context(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.SetTerminalSize(editorGutterWidth+10, 9)
	m.setEditorWordWrap(true)
	return m
}

func TestEditorWrapVimScreenMotion(t *testing.T) {
	const line = "0123456789abcdefghijklmnopqrstuvwxyz"
	m := newWrapInputEditor(t, line+"\nanother line\n")
	for _, key := range []string{"l", "l", "2", "g", "j"} {
		press(m, key)
	}
	if row, column := m.document().Position(); row != 0 || column != 22 {
		t.Fatalf("2gj moved to (%d, %d), want (0, 22)", row, column)
	}
	press(m, "v")
	press(m, "g")
	press(m, "k")
	if got := m.document().SelectedText(); got != line[12:23] {
		t.Fatalf("visual gk selected %q, want %q", got, line[12:23])
	}
	press(m, "esc")
	press(m, "j")
	if row, _ := m.document().Position(); row != 1 {
		t.Fatalf("j moved to source row %d, want 1", row)
	}
}

func TestEditorWrapPreservesVimLinewiseSelection(t *testing.T) {
	m := newWrapInputEditor(t, "one\ntwo\nthree\n")
	press(m, "V")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	if got := m.document().SelectedText(); got != "one\ntwo\n" {
		t.Fatalf("V Shift+Down selected %q, want two whole lines", got)
	}
	press(m, "d")
	if got := m.document().Text; got != "three\n" {
		t.Fatalf("deleting the linewise selection left %q", got)
	}
}

func TestEditorWrapArrowMotionKeepsScreenColumn(t *testing.T) {
	for _, mode := range []string{"plain", "insert"} {
		t.Run(mode, func(t *testing.T) {
			m := newWrapInputEditor(t, "0123456789x\nabcdefghij")
			if mode == "plain" {
				m.setVimDisabled(true)
			} else {
				press(m, "i")
			}
			m.document().SetPosition(0, 8)
			m.ensureEditor()
			m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
			if got := m.document().SelectedText(); got != "89x" {
				t.Fatalf("Shift+Down selected %q, want %q", got, "89x")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			if row, column := m.document().Position(); row != 1 || column != 8 {
				t.Fatalf("Down moved to (%d, %d), want (1, 8)", row, column)
			}
		})
	}
}

func TestEditorWrapPageMotionUsesScreenRows(t *testing.T) {
	m := newWrapInputEditor(t, strings.Repeat("0123456789", 30))
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	d := m.document()
	if row, column := d.Position(); row != 0 || column != 10*m.contentHeight() {
		t.Fatalf("Page Down moved to (%d, %d)", row, column)
	}
	tab := &m.tabs[m.activeTab]
	top := tab.editorDisplayTop()
	press(m, "ctrl+d")
	if delta := tab.editorDisplayTop() - top; delta != m.contentHeight()/2 {
		t.Fatalf("Ctrl+D scrolled %d screen rows, want %d", delta, m.contentHeight()/2)
	}
	m.centerTextCursor()
	row, col := d.Position()
	cursor, _ := tab.editorCaret(row, col)
	if offset := cursor - tab.editorDisplayTop(); offset != m.contentHeight()/2 {
		t.Fatalf("centering left the cursor at screen row %d, want %d", offset, m.contentHeight()/2)
	}
}

func TestEditorWrapMouseSelectionAcrossGraphemeBoundary(t *testing.T) {
	m := newWrapInputEditor(t, "abcdefghij👩‍💻 e\u0301")
	x, y := m.mainX()+editorGutterWidth, m.contentRow()
	m.beginTextDrag(tea.MouseClickMsg{X: x + 9, Y: y, Button: tea.MouseLeft})
	m.dragText(x+5, y+1)
	if got := m.document().SelectedText(); got != "j👩‍💻 e\u0301" {
		t.Fatalf("drag selected %q across the soft break", got)
	}
	m.positionEditor(x+1, y+1, false)
	if row, column := m.document().Position(); row != 0 || column != 10 {
		t.Fatalf("click on the second half of the emoji moved to (%d, %d), want (0, 10)", row, column)
	}
}

func TestEditorWrapVimMotionSkipsInlineImageRows(t *testing.T) {
	dir := t.TempDir()
	writePreviewPNG(t, filepath.Join(dir, "image.png"), 160, 128)
	path := filepath.Join(dir, "test.md")
	source := "![A long description that wraps the image reference](image.png)\nAfter\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := NewEditor(t.Context(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.kittySupported = true
	m.SetTerminalSize(35, 20)
	m.setEditorWordWrap(true)
	d := m.document()
	drain(t, m, m.scheduleMarkdownImages())
	tab := &m.tabs[m.activeTab]
	segments := tab.editorSegments(0)
	if len(segments) < 2 || tab.markdownImages == nil || len(tab.markdownImages.blocks) != 1 {
		t.Fatal("expected a wrapped image reference followed by one image")
	}
	col := segments[len(segments)-1].columnStart
	d.SetPosition(0, col)
	m.ensureEditor()
	press(m, "g")
	press(m, "j")
	if row, column := d.Position(); row != 1 || column != 0 {
		t.Fatalf("gj moved to (%d, %d), want (1, 0)", row, column)
	}
	press(m, "g")
	press(m, "k")
	if row, column := d.Position(); row != 0 || column != col {
		t.Fatalf("gk moved to (%d, %d), want (0, %d)", row, column, col)
	}
}
