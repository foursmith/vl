package app

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestClassicKittyMinimapReusesPixelsAcrossInteractions(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.document().Edit(strings.Repeat("func example() {\n\tprintln(42)\n}\n\n", 125))
	m.document().SelectRange(1, 8)
	m.Update(tea.EnvMsg{"TERM_PROGRAM=WezTerm", "TERM=xterm-kitty"})
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
	r := NewRuntime(m, nil)
	var output bytes.Buffer
	writer := r.TerminalOutput(&output)
	renderer := uv.NewTerminalRenderer(writer, []string{"TERM=xterm-256color", "COLORTERM=truecolor"})
	renderer.SetFullscreen(true)
	renderer.SetColorProfile(colorprofile.ANSI256)
	frame := func() string {
		t.Helper()
		output.Reset()
		upload := imageUploadOutput(t, m)
		view := r.View()
		if strings.ContainsRune(view.Content, kitty.Placeholder) {
			t.Fatal("classic minimap emitted Unicode placeholder glyphs")
		}
		for _, line := range strings.Split(view.Content, "\n") {
			if ansi.StringWidth(line) != m.width {
				t.Fatal("classic minimap changed the frame width")
			}
		}
		if upload != "" {
			if _, err := io.WriteString(writer, upload); err != nil {
				t.Fatal(err)
			}
		}
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(view.Content).Draw(screen, screen.Bounds())
		renderer.Render(screen.RenderBuffer)
		if err := renderer.Flush(); err != nil {
			t.Fatal(err)
		}
		return upload
	}
	if _, err := io.WriteString(writer, "\x1b[?1049h"); err != nil {
		t.Fatal(err)
	}
	if upload := frame(); !strings.Contains(upload, "a=t") || !strings.Contains(upload, "f=100") || strings.Contains(upload, "U=1") {
		t.Fatal("classic minimap did not upload a PNG without Unicode placements")
	}
	raster := m.minimapRaster
	placement := r.imageFrame.Load()
	if placement == nil || len(placement.placements) != 1 {
		t.Fatal("classic minimap is missing its image placement")
	}
	want := nativeImagePlacement{
		id: raster.id, x: m.mainX() + m.editorWidth() + 1 + raster.bounds.Min.X,
		y: m.contentRow() + raster.bounds.Min.Y, columns: raster.bounds.Dx(), rows: raster.bounds.Dy(),
	}
	if placement.placements[0] != want || want.x+want.columns > m.mainX()+m.mainWidth() || want.y+want.rows > m.bodyHeight() {
		t.Fatalf("minimap overlaps its gutter or editor boundaries: %+v", placement.placements[0])
	}
	place := fmt.Sprintf("a=p,i=%d,p=1,c=%d,r=%d,C=1,q=2", want.id, want.columns, want.rows)
	x, y := m.mainX()+m.editorWidth()+1, m.contentRow()
	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x, Y: y + 3})
	m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: x, Y: m.bodyHeight()})
	if top := m.tabs[m.activeTab].editorDisplayTop(); top != m.editorMaxTop(&m.tabs[m.activeTab]) {
		t.Fatalf("classic minimap drag did not reach the end: %d", top)
	}
	if a, b := m.document().Selection(); a != 1 || b != 8 {
		t.Fatal("classic minimap drag changed the editor selection")
	}
	if upload := frame(); upload != "" || m.minimapRaster != raster ||
		!strings.Contains(output.String(), place) || strings.Contains(output.String(), "f=100") {
		t.Fatal("scrolling did not retain and restore the existing minimap pixels")
	}
	m.Update(tea.MouseClickMsg{Button: tea.MouseRight, X: want.x, Y: want.y})
	if frame() != "" || m.contextMenu == nil || len(r.imageFrame.Load().placements) != 0 || !strings.Contains(output.String(), "a=d,d=i") {
		t.Fatal("context menu did not hide the minimap it overlaps")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if frame() != "" || !strings.Contains(output.String(), place) || strings.Contains(output.String(), "f=100") {
		t.Fatal("closing the context menu did not restore the cached minimap")
	}
	m.openPalette()
	if frame() != "" || len(r.imageFrame.Load().placements) != 0 || !strings.Contains(output.String(), "a=d,d=i") || strings.Contains(output.String(), "a=p") {
		t.Fatal("classic minimap covered the palette or discarded its pixel data")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if frame() != "" || !strings.Contains(output.String(), place) {
		t.Fatal("closing the palette did not restore the cached minimap")
	}
	m.SetTerminalSize(100, 24)
	if frame() != "" || len(r.imageFrame.Load().placements) != 0 ||
		m.minimapRaster != raster || m.editorWidth() != m.mainWidth() ||
		!strings.Contains(output.String(), "a=d,d=i") {
		t.Fatal("narrowing did not hide the classic placement while retaining its pixels")
	}
	// Rex drops the uploaded pixels on erase-display, even while the minimap
	// is hidden. The next placement must send those pixels again.
	if _, err := io.WriteString(writer, "\x1b[2J"); err != nil {
		t.Fatal(err)
	}
	m.SetTerminalSize(140, 24)
	upload := frame()
	wire := output.String()
	replayAt, placeAt := strings.Index(wire, "f=100"), strings.Index(wire, place)
	if upload != "" || len(r.imageFrame.Load().placements) == 0 ||
		replayAt < 0 || placeAt <= replayAt {
		t.Fatal("widening did not replay the cached pixels before placing the minimap")
	}
	m.setMinimap(false, false)
	frame()
	if len(r.imageFrame.Load().placements) != 0 || m.minimapRaster != nil || !strings.Contains(output.String(), "a=d,d=i") {
		t.Fatal("hiding the classic minimap left an image placement")
	}
}

func TestClassicKittyMinimapPreservesViewportAndGitGutter(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.document().Edit("        xx" + strings.Repeat(" ", 16) + "yy\n" + strings.Repeat("\n", 7) + "        zz\n")
	m.document().SetPosition(0, 0)
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
	imageUploadOutput(t, m)
	tab := &m.tabs[m.activeTab]
	marks := make([]byte, len(tab.doc.Lines()))
	marks[0] = '+'
	tab.editorDiff.marks, tab.editorDiff.marked, tab.editorDiff.lineCount = marks, tab.doc.Document, len(tab.doc.Lines())
	lines := strings.Split(m.View().Content, "\n")
	x, firstRow := m.mainX()+m.editorWidth(), m.contentRow()
	for y := firstRow; y <= firstRow+5; y++ {
		text := ansi.Cut(lines[y], x, x+minimapWidth)
		cells := uv.NewStyledString(text).Lines(ansi.GraphemeWidth)[0]
		if len(cells) != minimapWidth {
			t.Fatal("classic minimap changed its cell width")
		}
		for i, cell := range cells {
			want := lipgloss.Color(m.colors.MinimapBackground)
			if y < firstRow+5 && i >= 3 && i <= 7 {
				want = lipgloss.Color(m.colors.MinimapSlider)
			}
			if !sameColor(cell.Style.Bg, want) {
				t.Errorf("row %d cell %d: background = %v, want %v", y-firstRow, i, cell.Style.Bg, want)
			}
			if i > 0 && cell.Content != " " {
				t.Fatal("classic minimap text layer contains image glyphs")
			}
		}
		if y == firstRow && (cells[0].Content != "▎" || !sameColor(cells[0].Style.Fg, lipgloss.Color(m.colors.GutterAdded))) {
			t.Fatal("classic minimap lost its Git change marker")
		}
	}
}
