package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Frame draws a rounded border around already sized and styled content rows.
type Frame struct {
	Width  int
	Border lipgloss.Style
	Title  string // Optional styled text in the top border.
}

func (f Frame) rule(left, right string) string {
	return f.Border.Render(left + strings.Repeat("─", max(0, f.Width-2)) + right)
}

func (f Frame) Top() string {
	title := ansi.Truncate(f.Title, max(0, f.Width-6), "…")
	width := ansi.StringWidth(title)
	if width == 0 {
		return f.rule("╭", "╮")
	}
	return f.Border.Render("╭─ ") + title + f.Border.Render(" "+strings.Repeat("─", f.Width-5-width)+"╮")
}

func (f Frame) Bottom() string  { return f.rule("╰", "╯") }
func (f Frame) Divider() string { return f.rule("├", "┤") }

func (f Frame) Line(content string) string {
	side := f.Border.Render("│")
	return side + content + side
}

func (f Frame) Render(content []string) []string {
	lines := make([]string, 0, len(content)+2)
	lines = append(lines, f.Top())
	for _, line := range content {
		lines = append(lines, f.Line(line))
	}
	return append(lines, f.Bottom())
}

// Overlay paints a popup over the affected rows and clips it at the frame edges.
func Overlay(base, popup []string, x, y, width int, fg, bg string) []string {
	if x < 0 || y < 0 || x >= width || y >= len(base) || len(popup) == 0 {
		return base
	}
	popup = popup[:min(len(popup), len(base)-y)]
	clipped := make([]string, len(popup))
	popupWidth := 0
	for i, line := range popup {
		clipped[i] = ansi.Truncate(line, width-x, "")
		popupWidth = max(popupWidth, ansi.StringWidth(clipped[i]))
	}
	// Rebuilding the full canvas would reparse every image placeholder and
	// pixel upload on each menu movement.
	canvas := lipgloss.NewCanvas(width, len(popup))
	uv.NewStyledString(strings.Join(base[y:y+len(popup)], "\n")).Draw(canvas, canvas.Bounds())
	uv.NewStyledString(strings.Join(clipped, "\n")).Draw(canvas, uv.Rect(x, 0, popupWidth, len(popup)))
	composed := strings.Split(canvas.Render(), "\n")
	lines := append([]string(nil), base...)
	// Canvas output omits trailing blanks; restore only the affected rows.
	for i := range popup {
		text := ""
		if i < len(composed) {
			text = composed[i]
		}
		lines[y+i] = Row(text, width, fg, bg)
	}
	return lines
}
