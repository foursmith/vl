package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/theme"
)

// ButtonSlot describes a button's position in a rendered row in terminal cells.
type ButtonSlot struct{ X, Width int }

// ButtonGroup centers equal-width buttons, with Cancel immediately before the primary action.
type ButtonGroup struct {
	Width, Selected int
	Palette         theme.Palette
	Monochrome      bool
}

// Render takes a nonempty list of action labels, with Cancel last, and returns hit areas in the same order.
func (g ButtonGroup) Render(labels []string) (string, []ButtonSlot) {
	count := len(labels)
	const gap = 3
	space := g.Width - gap*(count-1)
	width := max(1, min(12, space/count))
	start := max(0, (space-width*count)/2)
	slots := make([]ButtonSlot, count)
	var text strings.Builder
	text.WriteString(strings.Repeat(" ", start))
	for position := range count {
		// Move the primary action to the right edge without changing its action index.
		index := (position + 1) % count
		text.WriteString(g.button(labels[index], index, width))
		slots[index] = ButtonSlot{X: start + position*(width+gap), Width: width}
		if position < count-1 {
			text.WriteString(strings.Repeat(" ", gap))
		}
	}
	return Row(text.String(), g.Width, g.Palette.Foreground, g.Palette.Panel), slots
}

func (g ButtonGroup) button(label string, index, width int) string {
	fg, bg := g.Palette.InputForeground, g.Palette.Panel
	selected := index == g.Selected
	if selected {
		fg, bg = g.Palette.PopupSelectionForeground, g.Palette.PopupSelection
		if g.Monochrome {
			label = "> " + label
		}
	}
	label = ansi.Truncate(label, width, "")
	padding := width - ansi.StringWidth(label)
	left := padding / 2
	label = strings.Repeat(" ", left) + label + strings.Repeat(" ", padding-left)
	return theme.TextStyle(fg, bg).Bold(selected).Underline(selected).Render(label)
}
