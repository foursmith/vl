package app

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/x/term"
)

type nativeImagePlacement struct {
	id, x, y, columns, rows int
}

func (p nativeImagePlacement) bounds() image.Rectangle {
	return image.Rect(p.x, p.y, p.x+p.columns, p.y+p.rows)
}

type nativeImageFrame struct {
	width, height int
	placements    []nativeImagePlacement
	minimapID     int
	minimapUpload string
}

func (m *Model) nativeImageFrame() *nativeImageFrame {
	frame := &nativeImageFrame{width: m.width, height: m.height}
	if m.kittySupported || !m.imageProtocol.graphics || m.modal != "" {
		return frame
	}
	if raster := m.minimapRaster; raster != nil && raster.upload != nil && raster.upload.sent &&
		m.editorWidth() != m.mainWidth() && !m.mainShowsSidebar() && !raster.bounds.Empty() {
		t := &m.tabs[m.activeTab]
		if raster.fits(t.doc, m.minimapKey(t)) {
			frame.minimapID, frame.minimapUpload = raster.id, raster.nativeUpload
			frame.placements = append(frame.placements, nativeImagePlacement{
				id: raster.id, x: m.mainX() + m.editorWidth() + 1 + raster.bounds.Min.X,
				y: m.contentRow() + raster.bounds.Min.Y, columns: raster.bounds.Dx(), rows: raster.bounds.Dy(),
			})
		}
	}
	m.visibleImageSurfaces(func(_ *Model, im *imageState, bounds image.Rectangle) {
		region := im.region
		if im.upload == nil || !im.upload.sent || im.renderErr != nil || im.content == nil ||
			region.Columns > bounds.Dx() || region.Rows > bounds.Dy() {
			return
		}
		frame.placements = append(frame.placements, nativeImagePlacement{
			id: im.id, x: bounds.Min.X + (bounds.Dx()-region.Columns)/2,
			y: bounds.Min.Y + (bounds.Dy()-region.Rows)/2, columns: region.Columns, rows: region.Rows,
		})
	})
	if m.contextMenu != nil {
		menu := m.contextMenuLayout().bounds()
		// Classic placements draw over the text frame, including menu borders.
		frame.placements = slices.DeleteFunc(frame.placements, func(placement nativeImagePlacement) bool {
			return placement.bounds().Overlaps(menu)
		})
	}
	return frame
}

// TerminalOutput restores classic Kitty placements only when their cells or
// pixels change. Only immutable placement snapshots cross from the model loop
// to the renderer goroutine.
func (r *Runtime) TerminalOutput(w io.Writer) io.Writer {
	output := &nativeImageWriter{runtime: r, output: w}
	if file, ok := w.(term.File); ok {
		return &nativeImageTerminalWriter{nativeImageWriter: output, file: file}
	}
	return output
}

// Preserve terminal detection, console modes, color profiles, and resize events.
type nativeImageTerminalWriter struct {
	*nativeImageWriter
	file term.File
}

func (w *nativeImageTerminalWriter) Fd() uintptr                { return w.file.Fd() }
func (w *nativeImageTerminalWriter) Read(p []byte) (int, error) { return w.file.Read(p) }
func (w *nativeImageTerminalWriter) Close() error               { return w.file.Close() }

type nativeImageWriter struct {
	mu       sync.Mutex
	runtime  *Runtime
	output   io.Writer
	previous []nativeImagePlacement
	damage   imageDamageTracker
}

func (w *nativeImageWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	frame := w.runtime.imageFrame.Load()
	var current []nativeImagePlacement
	var width, height int
	if frame != nil {
		current, width, height = frame.placements, frame.width, frame.height
	}
	w.damage.scan(p, width, height, current)
	// Do not insert graphics commands into a split escape sequence or upload.
	if !w.damage.ready() {
		return w.output.Write(p)
	}
	if !w.damage.alternate {
		current = nil
	}
	var commands strings.Builder
	for _, old := range w.previous {
		if !slices.Contains(current, old) && !w.damage.virtual[old.id] {
			// Lowercase d=i removes placements while retaining their pixel data.
			fmt.Fprintf(&commands, "\x1b_Ga=d,d=i,i=%d,q=2\x1b\\", old.id)
		}
	}
	placed := false
	replayed := 0
	for _, placement := range current {
		replay := placement.id == frame.minimapID && frame.minimapUpload != "" && placement.id != w.damage.lastUpload
		if slices.Contains(w.previous, placement) && !w.damage.damaged[placement.id] && !replay {
			continue
		}
		if replay {
			commands.WriteString(frame.minimapUpload)
			replayed = placement.id
		}
		if !placed {
			commands.WriteString("\x1b7")
			placed = true
		}
		fmt.Fprintf(&commands, "\x1b[%d;%dH\x1b_Ga=p,i=%d,p=1,c=%d,r=%d,C=1,q=2\x1b\\",
			placement.y+1, placement.x+1, placement.id, placement.columns, placement.rows)
	}
	if placed {
		commands.WriteString("\x1b8")
	}
	w.previous = current
	clear(w.damage.damaged)
	clear(w.damage.virtual)
	if commands.Len() == 0 {
		return w.output.Write(p)
	}
	// Restore pixels before the renderer presents its synchronized frame.
	const syncEnd = "\x1b[?2026l"
	split := len(p)
	if bytes.HasSuffix(p, []byte(syncEnd)) {
		split -= len(syncEnd)
	}
	var out strings.Builder
	out.Grow(len(p) + commands.Len())
	out.Write(p[:split])
	out.WriteString(commands.String())
	out.Write(p[split:])
	data := out.String()
	n, err := io.WriteString(w.output, data)
	if n != len(data) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil {
		return 0, err
	}
	if replayed != 0 {
		w.damage.lastUpload = replayed
	}
	return len(p), nil
}
