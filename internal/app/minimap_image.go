package app

import (
	"image"
	"image/color"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/imagepreview"
)

type minimapRaster struct {
	key          minimapRasterKey
	document     *editor.Document
	id           int
	upload       *imageUpload
	nativeUpload string
	rows         []minimapRow
	nativeRows   []minimapRow
	bounds       image.Rectangle
}

// Classic Kitty draws pixels after the text frame. Paint only the background
// and viewport shading here; the transparent image retains both underneath it.
func (r *minimapRaster) classicRows() []minimapRow {
	if r.nativeRows == nil {
		r.nativeRows = minimapImageRows(r.key.minimapRasterStyle, r.bounds, len(r.rows), nil)
	}
	return r.nativeRows
}

func minimapImageRows(style minimapRasterStyle, bounds image.Rectangle, height int, placeholders []string) []minimapRow {
	base := uv.Style{Bg: lipgloss.Color(style.background)}
	shaded := uv.Style{Bg: lipgloss.Color(style.slider)}
	background, slider := base.Diff(&uv.Style{}), shaded.Diff(&uv.Style{})
	const reset = "\x1b[0m"
	left, right := bounds.Min.X, bounds.Max.X
	if bounds.Empty() {
		left, right = 0, style.columns
	}
	prefix := background + strings.Repeat(" ", left)
	suffix := ""
	if n := style.columns - right; n > 0 {
		suffix = background + strings.Repeat(" ", n) + reset
	}
	rows := make([]minimapRow, height)
	blank := strings.Repeat(" ", right-left) + reset
	for y := range rows {
		content := blank
		if placeholders != nil && y >= bounds.Min.Y && y < bounds.Max.Y {
			content = placeholders[y-bounds.Min.Y]
		}
		rows[y] = minimapRow{normal: prefix + content + suffix, active: prefix + slider + content + suffix}
	}
	return rows
}

type minimapRasterResult struct {
	raster  *minimapRaster
	payload string
	rows    []minimapRow
	bounds  image.Rectangle
}

type minimapRefresh struct {
	text     string
	deadline time.Time
	queued   bool
}

type minimapRefreshMsg struct{ refresh *minimapRefresh }

func (r *minimapRaster) fits(doc *editor.Document, key minimapRasterKey) bool {
	projection := key.projection
	return r != nil && r.document == doc && r.key.minimapRasterStyle == key.minimapRasterStyle &&
		r.key.projection.layout.height == projection.layout.height &&
		r.key.projection.wrapWidth == projection.wrapWidth &&
		(r.key.projection.text != projection.text || r.key.projection.minimapGeometry == projection.minimapGeometry)
}

func (m *Model) prepareMinimapRaster() tea.Cmd {
	if m.editorWidth() == m.mainWidth() {
		m.minimapRefresh = nil
		// A resize can hide the minimap without changing its raster geometry.
		// Keep the current document's pixels ready for the first wider frame.
		doc := m.document()
		if !m.minimapEnabled || m.monochrome {
			doc = nil
		}
		if raster := m.minimapRaster; raster != nil && raster.document != doc {
			m.retireMinimapRaster()
		}
		if pending := m.minimapPending; pending != nil && pending.document != doc {
			delete(m.imageIDs, pending.id)
			m.minimapPending = nil
		}
		return nil
	}
	// Let one encode finish before taking another snapshot. The runtime
	// checks for new work after processing the result.
	if m.minimapPending != nil {
		return nil
	}
	t := &m.tabs[m.activeTab]
	key := m.minimapKey(t)
	old := m.minimapRaster
	if old != nil && old.document == t.doc && old.key == key {
		m.minimapRefresh = nil
		return nil
	}
	if old.fits(t.doc, key) && old.key.projection.text != key.projection.text &&
		t.doc.Dirty() && (key.syntax == nil || key.syntax.request.projection != key.projection) {
		refresh := m.minimapRefresh
		if refresh == nil {
			refresh = &minimapRefresh{}
			m.minimapRefresh = refresh
		}
		if refresh.text != key.projection.text || refresh.deadline.IsZero() {
			// When syntax is available, give the color pass a chance to
			// finish so one encode serves both the edit and its colors.
			delay := 100 * time.Millisecond
			if t.highlighter != nil {
				delay = 250 * time.Millisecond
			}
			refresh.text, refresh.deadline = key.projection.text, time.Now().Add(delay)
		}
		if wait := time.Until(refresh.deadline); wait > 0 {
			if refresh.queued {
				return nil
			}
			refresh.queued = true
			return delayedMessage(m.ctx, wait, func(time.Time) tea.Msg {
				return minimapRefreshMsg{refresh}
			})
		}
	}
	m.minimapRefresh = nil
	raster := &minimapRaster{key: key, document: t.doc}
	if !key.dots {
		raster.id = m.allocateImageID()
	}
	m.minimapPending = raster
	source, mapping := t.doc.Lines(), minimapSamples(t, key.projection)
	return func() tea.Msg {
		samples := minimapSources(source, mapping, key)
		if key.dots {
			rows, bounds := minimapDotRows(samples, key.minimapRasterStyle)
			return minimapRasterResult{raster: raster, rows: rows, bounds: bounds}
		}
		pixels, bounds := rasterMinimap(samples, key.minimapRasterStyle, key.projection.layout.height)
		defer releaseMinimapPixels(pixels)
		var payload string
		var placeholders []string
		if !bounds.Empty() {
			crop := image.Rect(bounds.Min.X*key.cellWidth, bounds.Min.Y*key.cellHeight,
				bounds.Max.X*key.cellWidth, bounds.Max.Y*key.cellHeight)
			var err error
			payload, placeholders, err = imagepreview.KittyPixelRows(raster.id, bounds.Dx(), bounds.Dy(), pixels.SubImage(crop))
			if err != nil {
				return minimapRasterResult{raster: raster}
			}
		}
		rows := minimapImageRows(key.minimapRasterStyle, bounds, key.projection.layout.height, placeholders)
		return minimapRasterResult{raster, payload, rows, bounds}
	}
}

func (m *Model) retireMinimapRaster() {
	if raster := m.minimapRaster; raster != nil {
		if raster.upload != nil && raster.upload.sent {
			m.retireImageID(raster.id)
		} else {
			delete(m.imageIDs, raster.id)
		}
		m.minimapRaster = nil
	}
}

func (m *Model) finishMinimapRaster(result minimapRasterResult) {
	raster := result.raster
	if raster != m.minimapPending {
		return
	}
	m.minimapPending = nil
	if !m.minimapEnabled || m.monochrome || m.document() != raster.document {
		delete(m.imageIDs, raster.id)
		return
	}
	t := &m.tabs[m.activeTab]
	if raster.key != m.minimapKey(t) {
		delete(m.imageIDs, raster.id)
		return
	}
	m.retireMinimapRaster()
	raster.rows, raster.bounds = result.rows, result.bounds
	if result.payload != "" {
		raster.upload = &imageUpload{payload: result.payload, id: raster.id, columns: result.bounds.Dx(), rows: result.bounds.Dy()}
	}
	m.minimapRaster = raster
}

var minimapPixelPool sync.Pool

func minimapPixels(width, height int) *image.NRGBA {
	stride := width * 4
	length := stride * height
	if pixels, _ := minimapPixelPool.Get().(*image.NRGBA); pixels != nil && cap(pixels.Pix) >= length {
		pixels.Pix = pixels.Pix[:length]
		clear(pixels.Pix)
		pixels.Stride, pixels.Rect = stride, image.Rect(0, 0, width, height)
		return pixels
	}
	return image.NewNRGBA(image.Rect(0, 0, width, height))
}

func releaseMinimapPixels(pixels *image.NRGBA) {
	if cap(pixels.Pix) <= 1<<20 {
		minimapPixelPool.Put(pixels)
	}
}

func (style minimapRasterStyle) pixelScale(rows, samples int) (width, height, columns int) {
	scale := min(3, max(1, rows*style.cellHeight/(3*max(1, samples))))
	// Cap horizontal zoom separately so larger blocks show more columns
	// within the same panel and edits do not cause the editor to reflow.
	width, height = min(scale, 2), 2*scale
	columns = min(minimapMaxPixelColumns, style.columns*style.cellWidth) / width
	return width, height, columns
}

// Pixel bars follow the source columns, so adjacent characters of the same
// color connect while spaces and the gaps between source rows remain clear.
func rasterMinimap(samples []minimapSource, style minimapRasterStyle, rows int) (*image.NRGBA, image.Rectangle) {
	width, height := style.cellWidth, style.cellHeight
	pixelWidth := style.columns * width
	pixelHeight := rows * height
	pixels := minimapPixels(pixelWidth, pixelHeight)
	blockWidth, blockHeight, columns := style.pixelScale(rows, len(samples))
	var bounds image.Rectangle
	colors := make(map[string]color.NRGBA)
	for sample, source := range samples {
		top := int(int64(sample) * int64(pixelHeight) / int64(len(samples)))
		bottom := int(int64(sample+1) * int64(pixelHeight) / int64(len(samples)))
		if top == bottom {
			continue
		}
		thickness := min(blockHeight, max(1, (bottom-top)*2/3))
		top += (bottom - top - thickness) / 2
		for segment := range source.inkRanges(columns) {
			fg := segment.color
			if fg == "" {
				fg = style.foreground
			}
			tint, found := colors[fg]
			if !found {
				tint = color.NRGBAModel.Convert(lipgloss.Color(fg)).(color.NRGBA)
				tint.A /= 2
				colors[fg] = tint
			}
			left, right := segment.start*blockWidth, segment.end*blockWidth
			if tint.A == 0 {
				continue
			}
			bounds = bounds.Union(image.Rect(left/width, top/height, (right-1)/width+1, (top+thickness-1)/height+1))
			for y := top; y < top+thickness; y++ {
				for x := left; x < right; x++ {
					pixels.SetNRGBA(x, y, tint)
				}
			}
		}
	}
	return pixels, bounds
}
