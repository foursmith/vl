package app

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/charmbracelet/x/term"
	gitservice "github.com/foursmith/vl/internal/git"
)

func TestClassicKittyPreviewSurvivesRedrawAndOverlays(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.SetTerminalSize(140, 30)
	m.Update(tea.EnvMsg{"TERM_PROGRAM=WezTerm", "TERM=xterm-kitty"})
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
	writePreviewPNG(t, filepath.Join(m.repo.Root, "image.png"), 800, 600)
	m.openPreviewFile("image.png")
	r := NewRuntime(m, nil)
	var output bytes.Buffer
	writer := r.TerminalOutput(&output)
	renderer := uv.NewTerminalRenderer(writer, []string{"TERM=xterm-256color", "COLORTERM=truecolor"})
	renderer.SetFullscreen(true)
	renderer.SetColorProfile(colorprofile.ANSI256)
	write := func(text string) {
		t.Helper()
		if _, err := io.WriteString(writer, text); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		t.Helper()
		upload := imageUploadOutput(t, m)
		view := r.View()
		if strings.ContainsRune(view.Content, kitty.Placeholder) {
			t.Fatal("classic Kitty frame contains Unicode placeholder glyphs")
		}
		if upload != "" {
			write(upload)
		}
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(view.Content).Draw(screen, screen.Bounds())
		renderer.Render(screen.RenderBuffer)
		if err := renderer.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	write("\x1b[?1049h")
	frame()
	im := m.tabs[m.activeTab].image
	place := fmt.Sprintf("a=p,i=%d,p=1,c=%d,r=%d,C=1,q=2", im.id, im.region.Columns, im.region.Rows)
	if !strings.Contains(output.String(), "a=t") || !strings.Contains(output.String(), place) || strings.Contains(output.String(), "U=1") {
		t.Fatal("classic Kitty did not upload and place real pixels without placeholders")
	}
	output.Reset()
	frame()
	if strings.Contains(output.String(), "f=100") {
		t.Fatal("unchanged classic preview retransmitted PNG data")
	}
	placement := r.imageFrame.Load().placements[0]
	write(fmt.Sprintf("\x1b[%d;%dHredrawn text", placement.y+1, placement.x+1))
	if !strings.Contains(output.String(), "redrawn text\x1b7") || !strings.Contains(output.String(), place) {
		t.Fatal("text repaint did not restore the image after the text")
	}
	output.Reset()
	m.openPalette()
	frame()
	if !strings.Contains(output.String(), fmt.Sprintf("a=d,d=i,i=%d", im.id)) || strings.Contains(output.String(), "a=p") {
		t.Fatal("classic image covered the palette or discarded cached pixels")
	}
	output.Reset()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	frame()
	if !strings.Contains(output.String(), place) || strings.Contains(output.String(), "f=100") {
		t.Fatal("closing the palette did not restore the cached image")
	}
	output.Reset()
	m.zoomImage(2, m.mainX()+m.mainWidth()/2, m.contentRow()+m.contentHeight()/2)
	frame()
	if im.zoom != 2 || !strings.Contains(output.String(), "a=t") || strings.Contains(output.String(), "U=1") {
		t.Fatal("classic image zoom did not upload the new viewport")
	}
	output.Reset()
	write("\x1b[?1049l")
	write("shell prompt")
	if strings.Contains(output.String(), "a=p") || !strings.Contains(output.String(), "a=d,d=i") {
		t.Fatal("classic image leaked into the shell after exiting the alternate screen")
	}
}

func TestClassicKittyDiffPlacesImagesInsideBothPanes(t *testing.T) {
	m := tabWorkspace(t, 0)
	defer m.Close()
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
	writePreviewPNG(t, filepath.Join(m.repo.Root, "image.png"), 80, 40)
	imageGit(t, m, "add", "image.png")
	writePreviewPNG(t, filepath.Join(m.repo.Root, "image.png"), 120, 60)
	drain(t, m, m.requestDiff(diffTarget{path: "image.png"}, readImageDiff(m, gitservice.Change{Path: "image.png"}, false, "")))
	if upload := imageUploadOutput(t, m); !strings.Contains(upload, "a=t") || strings.Contains(upload, "U=1") {
		t.Fatal("classic image diff did not upload pixel data")
	}
	r := NewRuntime(m, nil)
	if strings.ContainsRune(r.View().Content, kitty.Placeholder) {
		t.Fatal("classic image diff contains placeholder glyphs")
	}
	frame := r.imageFrame.Load()
	if frame == nil || len(frame.placements) != 2 {
		t.Fatal("classic image diff is missing a placement")
	}
	divider := m.mainX() + (m.mainWidth()-1)/2
	for side, placement := range frame.placements {
		if placement.id != m.images.sides[side].id || placement.y < m.contentRow()+1 ||
			placement.y+placement.rows > m.bodyHeight() || placement.x < m.mainX() ||
			placement.x+placement.columns > m.mainX()+m.mainWidth() ||
			side == 0 && placement.x+placement.columns > divider || side == 1 && placement.x <= divider {
			t.Fatalf("classic image escaped pane %d: %+v", side, placement)
		}
	}
}

func TestImageOutputPreservesTerminalFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r := NewRuntime(nil, nil)
	output, ok := r.TerminalOutput(file).(term.File)
	if !ok || output.Fd() != file.Fd() {
		t.Fatal("image output lost terminal detection or console mode access")
	}
}

func TestClassicKittySidebarKeepsImagePlacements(t *testing.T) {
	for _, minimap := range []bool{false, true} {
		for _, right := range []bool{false, true} {
			t.Run(fmt.Sprintf("minimap=%v/right=%v", minimap, right), func(t *testing.T) {
				m := tabWorkspace(t, 3)
				defer m.Close()
				m.SetTerminalSize(160, 30)
				m.SetSidebarLayout(32, right)
				m.Update(tea.EnvMsg{"TERM_PROGRAM=WezTerm"})
				m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
				if minimap {
					m.openFile("file0.go")
					m.document().Edit(strings.Repeat("var value = 42\n", 200))
				} else {
					writePreviewPNG(t, filepath.Join(m.repo.Root, "image.png"), 320, 180)
					m.openPreviewFile("image.png")
				}
				m.items = nil
				for i := range 3 {
					name := fmt.Sprintf("file%d.go", i)
					m.items = append(m.items, item{file: name, label: name, key: name})
				}
				m.selected = -1
				r := NewRuntime(m, nil)
				var output bytes.Buffer
				writer := r.TerminalOutput(&output)
				renderer := uv.NewTerminalRenderer(writer, []string{"TERM=xterm-256color", "COLORTERM=truecolor"})
				renderer.SetFullscreen(true)
				renderer.SetColorProfile(colorprofile.ANSI256)
				frame := func() {
					t.Helper()
					upload := imageUploadOutput(t, m)
					view := r.View()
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
				}
				if _, err := io.WriteString(writer, "\x1b[?1049h"); err != nil {
					t.Fatal(err)
				}
				frame()
				if len(r.imageFrame.Load().placements) == 0 || !strings.Contains(output.String(), "a=p,") {
					t.Fatal("test did not display a classic Kitty image")
				}
				for i := range 6 {
					output.Reset()
					m.Update(tea.MouseMotionMsg{X: m.sideX() + 8, Y: headerHeight + i%3})
					frame()
					if output.Len() == 0 {
						t.Fatal("hover did not repaint a sidebar row")
					}
					if strings.Contains(output.String(), "\x1b_G") {
						t.Fatalf("sidebar hover disturbed image placement: %q", output.String())
					}
				}
				placement := r.imageFrame.Load().placements[0]
				output.Reset()
				m.Update(tea.MouseClickMsg{Button: tea.MouseRight, X: m.sideX() + 2, Y: headerHeight})
				frame()
				if m.contextMenu == nil || len(r.imageFrame.Load().placements) != 1 || r.imageFrame.Load().placements[0] != placement {
					t.Fatal("sidebar context menu changed an unrelated image placement")
				}
				if strings.Contains(output.String(), "a=d,d=i") || strings.Contains(output.String(), "f=100") {
					t.Fatal("sidebar context menu deleted or reuploaded unrelated pixels")
				}
			})
		}
	}
}
