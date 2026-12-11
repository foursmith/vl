package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/theme"
)

type MenuItem struct {
	Label, Shortcut string
	Disabled        bool
}

// Menu renders the visible items of a context menu. The caller owns the
// selection and scrolling state.
func Menu(colors theme.Palette, width int, items []MenuItem, selected int, monochrome bool) []string {
	rows := make([]string, len(items))
	for i, item := range items {
		fg, bg := colors.MenuForeground, colors.Panel
		prefix := " "
		if i == selected {
			fg, bg = colors.MenuSelectionForeground, colors.MenuSelection
			if monochrome {
				prefix = ">"
			}
		}
		if item.Disabled {
			fg = colors.Brand
		}
		shortcutWidth := ansi.StringWidth(item.Shortcut)
		text := prefix + ansi.Truncate(item.Label, max(0, width-6-shortcutWidth), "…")
		text += strings.Repeat(" ", max(1, width-3-ansi.StringWidth(text)-shortcutWidth)) + item.Shortcut + " "
		fg = theme.Readable(fg, bg)
		if item.Disabled {
			text = theme.Style(fg, bg).Italic(true).Render(text)
		}
		rows[i] = Row(text, width-2, fg, bg)
	}
	frame := Frame{Width: width, Border: theme.Style(colors.MenuBorder, colors.Panel)}
	return frame.Render(rows)
}
