//go:build vl_dev

package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/highlight"
)

const galleryPathSource = `const iconPath = "./icons/";

export { iconPath };
`

func initGalleryPathCompletion(m *Model) {
	document := &editor.Document{
		Path:   "toolbar.ts",
		Buffer: editor.Buffer{Text: galleryPathSource, Anchor: -1},
	}
	document.SetPosition(0, strings.Index(galleryPathSource, "icons/")+len("icons/"))
	m.tabs = []tab{{doc: document, vim: editor.Vim{InsertMode: true}}}
	m.activeTab = 0
	m.minimapEnabled = false
	m.pathCompletion = nil
	m.ensureEditor()
	m.refreshPathCompletion() // Use the parsed prefix and supply local sample entries.
	m.pathCompletion.entries = []string{"arrow.svg", "chevron.svg", "close.svg", "search.svg", "菜单.svg"}
	m.pathCompletion.filter()
	refreshGalleryPathCompletionTheme(m)
}

func refreshGalleryPathCompletionTheme(m *Model) {
	t := &m.tabs[m.activeTab]
	if t.highlighter == nil {
		t.highlighter = &highlight.Session{}
	}
	source := t.doc.Lines()
	rows := make([]int, len(source))
	for i := range rows {
		rows[i] = i
	}
	t.highlightText, t.highlightSource = t.doc.Text, source
	t.spans = t.highlighter.Rows(m.ctx, t.documentLanguage(), source, m.colorTheme, rows)
	t.renderedRows = nil
}

func galleryPathCompletionLines(m *Model) ([]string, *tea.Cursor) {
	cursor := m.editorCursor()
	return m.pathCompletionOverlay(m.editorLines(), cursor), cursor
}

func updateGalleryPathCompletion(m *Model, msg tea.KeyPressMsg) string {
	key := msg.String()
	if m.pathCompletion == nil {
		if matchesShortcut(key, completionAccept) {
			initGalleryPathCompletion(m)
		}
		return ""
	}
	choice := m.pathCompletion.matches[m.pathCompletion.selected]
	handled, _ := m.pathCompletionKey(key)
	if handled && m.pathCompletion == nil {
		refreshGalleryPathCompletionTheme(m)
		return "Inserted " + choice + " · Tab reset"
	}
	return ""
}
