//go:build vl_dev

package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/theme"
	"github.com/foursmith/vl/internal/ui"
)

const galleryGroupBarMinWidth = 58

func (g *componentGallery) groupBar(colors theme.Palette) string {
	if g.width < galleryGroupBarMinWidth {
		label := " ‹  " + galleryGroups[g.group].title + "  › "
		return ui.Row(label, g.width, colors.PopupSelectionForeground, colors.PopupSelection)
	}
	var tabs strings.Builder
	tabs.WriteString("  ")
	for i, group := range galleryGroups {
		fg, bg := colors.SideForeground, colors.Panel
		if i == g.group {
			fg, bg = colors.PopupSelectionForeground, colors.PopupSelection
		}
		style := theme.TextStyle(fg, bg).Bold(i == g.group)
		tabs.WriteString(style.Render(" " + group.title + " "))
		tabs.WriteByte(' ')
	}
	return ui.Row(tabs.String(), g.width, colors.SideForeground, colors.Panel)
}

func (g *componentGallery) clickGroup(x int) {
	if g.width < galleryGroupBarMinWidth {
		direction := 1
		if x < 4 {
			direction = -1
		}
		g.selectGroup((g.group + direction + len(galleryGroups)) % len(galleryGroups))
		return
	}
	start := 2
	for i, group := range galleryGroups {
		end := start + ansi.StringWidth(group.title) + 2
		if x >= start && x < end {
			g.selectGroup(i)
			return
		}
		start = end + 1
	}
}

type galleryRect struct{ x, y, width, height int }

func (r galleryRect) contains(x, y int) bool {
	return r.x <= x && x < r.x+r.width && r.y <= y && y < r.y+r.height
}

func (g *componentGallery) storyLayout() (list, preview galleryRect) {
	width := min(g.width-2, 126)
	start := (g.width - width) / 2
	preview = galleryRect{x: start, y: 4, width: width, height: min(19, g.height-5)}
	if g.width >= 68 {
		list = galleryRect{x: start, y: 3, width: 27, height: g.height - 4}
		preview.x += list.width + 2
		preview.width -= list.width + 2
	}
	return list, preview
}

func (g *componentGallery) storyListTop(height int) int {
	return max(0, min(g.story-height/2, len(galleryGroups[g.group].items)-height))
}

func (g *componentGallery) renderStory(lines []string, colors theme.Palette) ([]string, *tea.Cursor) {
	list, preview := g.storyLayout()
	items := galleryGroups[g.group].items
	if list.height > 0 {
		top := g.storyListTop(list.height)
		menu := make([]string, 0, list.height)
		for index := top; index < min(len(items), top+list.height); index++ {
			indicator, fg, bg := "  ", colors.SideForeground, colors.Panel
			if g.story == index {
				indicator, fg, bg = "› ", colors.PopupSelectionForeground, colors.PopupSelection
			}
			menu = append(menu, ui.Row(indicator+items[index].title, list.width, fg, bg))
		}
		lines = ui.Overlay(lines, menu, list.x, list.y, g.width, colors.Foreground, colors.Background)
	}
	title := g.currentStory().title
	if list.height == 0 {
		title = fmt.Sprintf("%s  %d/%d", title, g.story+1, len(items))
	}
	heading := theme.TextStyle(colors.Foreground, colors.Background).Bold(true).Render("  " + title)
	lines = ui.Overlay(lines, []string{heading}, preview.x, preview.y-1, g.width, colors.Foreground, colors.Background)

	m := g.storyModel
	var sample []string
	var caret *tea.Cursor
	if g.group != galleryEditorGroup {
		sample, caret = renderGalleryPopup(m, m.width, m.height)
	} else if g.currentStory().kind == "pathCompletion" {
		sample, caret = galleryPathCompletionLines(m)
	} else {
		m.inputCaret = nil
		sample = galleryFileFindLines(m)
		caret = m.inputCaret
	}
	return ui.Overlay(lines, sample, preview.x, preview.y, g.width, colors.Foreground, colors.Background), galleryCaretAt(caret, preview.x, preview.y)
}

func (g *componentGallery) clickStory(msg tea.MouseClickMsg) {
	if !g.fitsTerminal() {
		return
	}
	list, preview := g.storyLayout()
	if list.contains(msg.X, msg.Y) {
		index := g.storyListTop(list.height) + msg.Y - list.y
		if index < len(galleryGroups[g.group].items) && index != g.story {
			g.selectStory(index)
		}
		return
	}
	if !preview.contains(msg.X, msg.Y) {
		return
	}
	m := g.storyModel
	x, y := msg.X-preview.x, msg.Y-preview.y
	if g.group != galleryEditorGroup {
		g.clickPopup(m, x, y)
		return
	}
	if m.fileFindAt(x, y) {
		before := m.document().Text
		m.clickFileFind(x, y)
		if m.document().Text != before {
			g.feedback = m.statusNotice()
		} else if !m.findWidget.visible {
			g.feedback = "Find closed · press any key to reopen"
		}
	}
}

func (g *componentGallery) clickPopup(m *Model, x, y int) {
	switch {
	case m.isPicker():
		rows := m.filteredActions()
		l := m.pickerLayout(rows)
		if m.pickerIgnoreAt(l, x, y) {
			toggleGalleryPickerIgnore(m)
		} else if index := l.indexAt(x, y); index >= 0 && !m.pickerHeading(rows[index]) {
			m.selectPickerIndex(index)
			g.feedback = galleryPickerChoice(m)
		} else {
			input, _ := m.pickerInput(l)
			m.clickInput(&m.input, input, x, y)
		}
	case m.contextMenu != nil:
		l := m.contextMenuLayout()
		if x > l.x && x < l.x+l.width-1 && y > l.y && y <= l.y+l.count {
			m.contextMenu.selected = m.contextMenu.top + y - l.y - 1
			g.chooseMenu(m)
		}
	default:
		l := m.dialogLayout()
		for i, button := range l.buttons {
			if y == l.y+button.y && x >= l.x+button.x && x < l.x+button.x+button.width {
				switch {
				case m.confirmationDialog():
					m.activateConfirmation(i)
				case i == 0:
					g.feedback = "Cancel chosen"
				default:
					g.submitStoryDialog(m)
				}
				return
			}
		}
		m.clickInput(&m.input, l.input, x, y)
	}
}
