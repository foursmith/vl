package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestMinimapGutterProjectsOffscreenGitChanges(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	d := m.document()
	d.Edit(strings.Repeat("value\n", 300))
	d.SetPosition(0, 0)
	m.ensureEditor()
	tab := &m.tabs[m.activeTab]
	marks := make([]byte, len(d.Lines()))
	marks[71], marks[126], marks[127], marks[259] = '+', '+', '~', '-'
	tab.editorDiff.marks, tab.editorDiff.marked, tab.editorDiff.lineCount = marks, d.Document, len(d.Lines())

	_, gutter, _, viewportEnd := m.minimapRows()
	for _, change := range []struct {
		line  int
		color string
	}{
		{71, m.colors.GutterAdded},
		{127, m.colors.GutterModified},
		{259, m.colors.GutterDeleted},
	} {
		layout := m.minimapLayout(tab)
		y := change.line * layout.height / layout.extent
		if y < viewportEnd {
			t.Fatalf("fixture change at %d is onscreen", change.line)
		}
		cells := uv.NewStyledString(gutter[y]).Lines(ansi.GraphemeWidth)[0]
		if len(cells) != 1 || cells[0].Content != "▎" || !sameColor(cells[0].Style.Fg, lipgloss.Color(change.color)) {
			t.Fatalf("missing Git mark for source line %d: %+v", change.line, cells)
		}

	}

	d.Edit(d.Text + "new\n")
	_, gutter, _, _ = m.minimapRows()
	for _, row := range gutter {
		if plain(row) != " " {
			t.Fatal("gutter retained stale positions after a line insertion")
		}
	}
}
