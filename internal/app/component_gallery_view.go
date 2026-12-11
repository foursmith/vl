//go:build vl_dev

package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/theme"
	"github.com/foursmith/vl/internal/ui"
)

type galleryPane struct {
	sample              gallerySample
	x, y, width, height int
}

var galleryTitles = [...]string{"Command picker", "Context menu", "Confirmation dialog", "Editor tabs", "Status bar"}

var galleryHints = [...]string{
	"Type to filter · ↑/↓ select · Enter choose",
	"↑/↓ select · Enter choose",
	"←/→ select · Enter confirm",
	"←/→ switch tabs",
	"Enter change Vim mode",
}

func (p galleryPane) local(x, y int) (int, int, bool) {
	x, y = x-p.x, y-p.y-1 // The section heading occupies the first row.
	return x, y, x >= 0 && x < p.width && y >= -1 && y < p.height
}

func (p galleryPane) inset() int {
	if p.sample == galleryTabs || p.sample == galleryStatus {
		return 2
	}
	return 0
}

func (g *componentGallery) fitsTerminal() bool {
	return g.width >= 32 && g.height >= 13
}

func (g *componentGallery) panes() []galleryPane {
	if g.group != galleryOverviewGroup || !g.fitsTerminal() {
		return nil
	}
	const gutter = 2
	width := min(g.width-2*gutter, 126)
	x := (g.width - width) / 2
	if g.width < 80 || g.height < 23 {
		return []galleryPane{{g.focus, x, 2, width, min(g.height-4, 13)}}
	}
	left := max(45, (width-gutter)*56/100)
	right := width - left - gutter
	return []galleryPane{
		{galleryPicker, x, 2, left, 9},
		{galleryMenu, x + left + gutter, 2, right, 7},
		{galleryDialog, x + left + gutter, 10, right, 10},
		{galleryTabs, x, 13, left, 1},
		{galleryStatus, x, 17, left, 2},
	}
}

func (g *componentGallery) View() tea.View {
	selected := g.themes[g.themeIndex]
	colors := selected.Palette()
	panes := g.panes()
	v := tea.NewView("")
	v.AltScreen = true
	v.BackgroundColor = lipgloss.Color(colors.Background)
	v.MouseMode = tea.MouseModeAllMotion
	if !g.fitsTerminal() {
		v.Content = ui.Row(" Resize terminal to at least 32 × 13", g.width, colors.Foreground, colors.Background)
		return v
	}
	lines := galleryBlank(g.width, g.height, colors)
	brand := theme.TextStyle(colors.PopupSelectionForeground, colors.PopupSelection).Bold(true).Render(" vl ")
	label := "Component Library"
	if g.width < 48 {
		label = "Components"
	}
	title := brand + "  " + theme.TextStyle(colors.Foreground, colors.Panel).Bold(true).Render(label)
	name := ansi.Truncate(safe(selected.Name), max(0, g.width-ansi.StringWidth(title)-4), "…")
	space := max(1, g.width-ansi.StringWidth(title)-ansi.StringWidth(name)-2)
	lines[0] = ui.Row(title+strings.Repeat(" ", space)+name+"  ", g.width, colors.Foreground, colors.Panel)
	lines[1] = g.groupBar(colors)
	if g.group != galleryOverviewGroup {
		lines, v.Cursor = g.renderStory(lines, colors)
	}
	for _, p := range panes {
		indicator, fg := "  ", colors.Foreground
		if p.sample == g.focus {
			indicator, fg = "› ", colors.Accent
		}
		heading := theme.TextStyle(fg, colors.Background).Bold(true).Render(indicator + galleryTitles[p.sample])
		lines = ui.Overlay(lines, []string{heading}, p.x+2, p.y, g.width, colors.Foreground, colors.Background)
		preview, caret := g.renderSample(p)
		lines = ui.Overlay(lines, preview, p.x+p.inset(), p.y+1, g.width, colors.Foreground, colors.Background)
		if p.sample == g.focus {
			v.Cursor = galleryCaretAt(caret, p.x+p.inset(), p.y+1)
		}
	}
	hint := g.feedback
	if hint == "" {
		hint = g.storyHint()
	}
	controls := " F8 Group  F6 Sample  F3 Theme  Esc Exit "
	if g.width < 44 {
		controls = " F8 Group  F6 Item  F3 Theme  Esc"
	}
	available := g.width - ansi.StringWidth(controls) - 3
	footer := ui.Row(controls, g.width, colors.SideForeground, colors.Panel)
	if available >= 12 {
		caption := ansi.Truncate(hint, available, "…")
		footer = ui.Row(controls+strings.Repeat(" ", max(2, g.width-ansi.StringWidth(controls)-ansi.StringWidth(caption)-2))+caption,
			g.width, colors.SideForeground, colors.Panel)
	}
	lines[len(lines)-1] = footer
	v.Content = strings.Join(lines, "\n")
	return v
}

func galleryBlank(width, height int, colors theme.Palette) []string {
	lines := make([]string, height)
	blank := ui.Row("", width, colors.Foreground, colors.Background)
	for i := range lines {
		lines[i] = blank
	}
	return lines
}

func galleryCaretAt(caret *tea.Cursor, x, y int) *tea.Cursor {
	if caret == nil {
		return nil
	}
	translated := *caret
	translated.X += x
	translated.Y += y
	return &translated
}

func renderGalleryPopup(m *Model, width, height int) ([]string, *tea.Cursor) {
	base := galleryBlank(width, height, m.colors)
	if m.contextMenu != nil {
		return m.contextMenuOverlay(base), nil
	}
	m.inputCaret = nil
	lines := m.overlay(base)
	return lines, m.inputCaret
}

func (g *componentGallery) renderSample(p galleryPane) ([]string, *tea.Cursor) {
	m := g.samples[p.sample]
	switch p.sample {
	case galleryPicker, galleryMenu, galleryDialog:
		return renderGalleryPopup(m, p.width, p.height)
	case galleryTabs:
		return []string{m.tabBar()}, nil
	case galleryStatus:
		standard := m.statusLine()
		m.statusBarStyle = statusBarPure
		pure := m.statusLine()
		m.statusBarStyle = statusBarStandard
		return []string{standard, pure}, nil
	default:
		return nil, nil
	}
}
