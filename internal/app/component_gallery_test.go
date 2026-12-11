//go:build vl_dev

package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/theme"
)

func TestComponentGalleryFitsAndSwitchesSamples(t *testing.T) {
	g := NewComponentGallery(theme.Builtin(theme.DefaultDarkID), false).(*componentGallery)
	assertFrame := func(width, height int, want ...string) {
		t.Helper()
		view := g.View()
		lines := strings.Split(view.Content, "\n")
		if len(lines) != height {
			t.Fatalf("got %d rows, want %d", len(lines), height)
		}
		for i, line := range lines {
			if cells := ansi.StringWidth(line); cells != width {
				t.Fatalf("row %d spans %d cells, want %d", i+1, cells, width)
			}
		}
		plain := ansi.Strip(view.Content)
		for _, text := range want {
			if !strings.Contains(plain, text) {
				t.Errorf("gallery is missing %q", text)
			}
		}
	}
	assertFrame(80, 24, "Open Recent Workspace", "Context menu", "Replace this match?", "ui.go", "NORMAL")
	if cursor := g.View().Cursor; cursor == nil {
		t.Fatal("focused picker has no input caret")
	}
	g.Update(tea.PasteMsg{Content: "没有结果"})
	assertFrame(80, 24, "没有结果", "No matches")
	g.Update(tea.WindowSizeMsg{Width: 38, Height: 14})
	assertFrame(38, 14, "Command picker", "No matches")
	g.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	g.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	assertFrame(38, 14, "Context menu", "Light Modern")
	if cursor := g.View().Cursor; cursor != nil {
		t.Fatal("unfocused picker is still drawing a caret")
	}
	for _, title := range []string{"Confirmation dialog", "Editor tabs", "Status bar"} {
		g.Update(tea.KeyPressMsg{Code: tea.KeyF6})
		assertFrame(38, 14, title)
	}
}

func TestComponentGalleryRendersAllPopupSamples(t *testing.T) {
	g := NewComponentGallery(theme.Builtin(theme.DefaultDarkID), false).(*componentGallery)
	for group, spec := range galleryGroups[1:] {
		for item, story := range spec.items {
			t.Run(spec.title+"/"+story.title, func(t *testing.T) {
				g.selectGroup(group + 1)
				g.selectStory(item)
				for _, size := range []tea.WindowSizeMsg{{Width: 38, Height: 14}, {Width: 90, Height: 25}} {
					g.Update(size)
					view := g.View()
					lines := strings.Split(view.Content, "\n")
					if len(lines) != size.Height {
						t.Fatalf("at %v, got %d rows", size, len(lines))
					}
					for i, line := range lines {
						if width := ansi.StringWidth(line); width != size.Width {
							t.Fatalf("at %v, row %d spans %d cells", size, i+1, width)
						}
					}
					if !strings.Contains(ansi.Strip(lines[3]), story.title) {
						t.Errorf("no sample title at %v: %s", size, fmt.Sprintf("%q", ansi.Strip(lines[3])))
					}
					if c := view.Cursor; c != nil && (c.X < 0 || c.X >= size.Width || c.Y < 0 || c.Y >= size.Height-1) {
						t.Errorf("caret %v is outside %v", c.Position, size)
					}
				}
			})
		}
	}
}
