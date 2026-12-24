package app

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/highlight"
)

const (
	minimapWidth                = 10
	minimapMinMainWidth         = 76
	minimapSamplesPerRow        = 4
	minimapSourceColumnsPerCell = 8
	minimapMaxPixelColumns      = 120
	minimapStyleDots            = "dots"
)

type minimapDrag struct {
	doc    *editor.View
	y, top int
}

func (m *Model) editorWidth() int {
	width := m.mainWidth()
	if m.minimapEnabled && !m.inactiveGroup && !m.monochrome &&
		width >= minimapMinMainWidth && m.height >= 8 && m.editing() {
		return width - 1 - m.minimapColumns()
	}
	return width
}

func (m *Model) minimapColumns() int {
	// Keep the gutter outside the code image and round its width up to a
	// whole cell. The remaining pixels in the last cell stay transparent.
	width := max(1, m.cellWidth)
	return min(minimapWidth-1, (minimapMaxPixelColumns+width-1)/width)
}

func (m *Model) resizeIfEditorWidthChanged(before int) {
	if m.editorWidth() != before {
		m.resize()
	}
}

func (m *Model) minimapAt(x, y int) bool {
	return x >= m.mainX()+m.editorWidth() && x < m.mainX()+m.mainWidth() &&
		y >= m.contentRow() && y < m.mainBottom()
}

type minimapLayout struct {
	height, extent, rows, maxTop int
}

func (m *Model) minimapLayout(t *tab) minimapLayout {
	height := m.contentHeight()
	rows := t.editorLastTextRow() + 1
	if c := t.markdownImages; c != nil && len(c.blocks) > 0 {
		last := c.blocks[len(c.blocks)-1]
		rows = max(rows, last.first+last.region.Rows)
	}
	maxTop := m.editorMaxTop(t)
	// Let short files use more of the map, up to half a terminal cell per
	// source row. Keep the space the editor can scroll past the last line.
	return minimapLayout{height, max(2*height, rows, maxTop+height), rows, maxTop}
}

func (l minimapLayout) displayRow(position, steps int) int {
	return int(int64(position) * int64(l.extent) / int64(steps))
}

func (l minimapLayout) thumb() (size, travel int) {
	height, extent := int64(l.height), int64(l.extent)
	last := int((int64(l.rows)*height + extent - 1) / extent)
	// Snap the size once. Rounding each edge independently makes a fixed
	// editor viewport gain or lose a terminal row as it moves.
	size = min(last, max(1, int((height*height+extent/2)/extent)))
	return size, last - size
}

func (l minimapLayout) viewport(top int) (start, end int) {
	size, travel := l.thumb()
	if l.maxTop > 0 {
		top = min(max(top, 0), l.maxTop)
		start = int((int64(top)*int64(travel) + int64(l.maxTop)/2) / int64(l.maxTop))
	}
	return start, start + size
}

func (l minimapLayout) topForThumb(start, travel int) int {
	start = min(max(start, 0), travel)
	return int((int64(start)*int64(l.maxTop) + int64(travel)/2) / int64(travel))
}

type minimapProjection struct {
	minimapGeometry
	text             string
	samples, columns int
}

type minimapGeometry struct {
	layout        minimapLayout
	firstFoldRow  *int
	imageRevision uint64
	wrapWidth     int
}

func (m *Model) minimapKey(t *tab) minimapRasterKey {
	layout := m.minimapLayout(t)
	style := m.minimapStyle()
	samples := layout.height * minimapSamplesPerRow
	columns := style.columns * minimapSourceColumnsPerCell
	if !style.dots {
		// Keep each line until it would take less than one physical pixel.
		samples = min(layout.extent, layout.height*style.cellHeight)
		_, _, columns = style.pixelScale(layout.height, samples)
	}
	projection := minimapProjection{text: t.doc.Text, samples: samples, columns: columns, minimapGeometry: minimapGeometry{layout: layout}}
	if t.wrap != nil {
		projection.wrapWidth = t.wrap.width
	}
	if len(t.foldRows) > 0 {
		// Folding replaces this slice, so its identity tracks the projection.
		projection.firstFoldRow = &t.foldRows[0]
	}
	if t.markdownImages != nil {
		projection.imageRevision = t.markdownImages.layoutRevision
	}
	return minimapRasterKey{minimapRasterStyle: style, projection: projection, syntax: t.minimap.syntax}
}

func (p minimapProjection) sampleRows(t *tab) func(func(minimapSample) bool) {
	source := t.doc.Lines()
	var tables map[int]tablePadding
	if p.wrapWidth > 0 {
		tables = t.tableRows()
	}
	return func(yield func(minimapSample) bool) {
		for sample := range p.samples {
			first := p.layout.displayRow(sample, p.samples)
			if first >= p.layout.rows {
				return
			}
			count := min(p.layout.displayRow(sample+1, p.samples), p.layout.rows) - first
			// Rotate through three strata and vary the offset within each
			// so samples don't lock onto the same lines in repeated code.
			probes := min(count, 3)
			phase := int((uint32(sample+1) * 0x9e3779b9) >> 24)
			for probe := range probes {
				slot := (sample + probe) % probes
				display := first + int(int64(slot*256+phase)*int64(count)/int64(probes*256))
				line, image, segment := t.editorDisplayAt(display)
				if image != nil {
					continue
				}
				entry := minimapSample{sample, line, t.editorSegmentAt(line, segment), tables[line]}
				if count > 1 && !entry.source(source[line], nil).hasInk(p.columns) {
					continue
				}
				if !yield(entry) {
					return
				}
				break
			}
		}
	}
}

func (s minimapSource) hasInk(columns int) bool {
	for range s.inkRanges(columns) {
		return true
	}
	return false
}

type minimapState struct {
	pending *minimapHighlightRequest
	syntax  *minimapHighlightResult
	gutter  minimapGutterCache
}

type minimapRasterKey struct {
	minimapRasterStyle
	projection minimapProjection
	syntax     *minimapHighlightResult
}

type minimapRasterStyle struct {
	dots                           bool
	columns                        int
	cellWidth, cellHeight          int
	foreground, background, slider string
}

type minimapRow struct {
	normal, active string
}

func (m *Model) minimapRows() (lines []minimapRow, gutter []string, start, end int) {
	if m.editorWidth() == m.mainWidth() {
		return nil, nil, 0, 0
	}
	t := &m.tabs[m.activeTab]
	key := m.minimapKey(t)
	start, end = key.projection.layout.viewport(t.editorDisplayTop())
	gutter = m.minimapGutter(t, key.projection.minimapGeometry)
	raster := m.minimapRaster
	if !raster.fits(t.doc, key) {
		return nil, gutter, start, end
	}
	if !raster.key.dots && !m.kittySupported {
		return raster.classicRows(), gutter, start, end
	}
	return raster.rows, gutter, start, end
}

func (m *Model) minimapStyle() minimapRasterStyle {
	style := minimapRasterStyle{
		dots:       true,
		columns:    m.minimapColumns(),
		foreground: m.colors.Foreground, background: m.colors.MinimapBackground, slider: m.colors.MinimapSlider,
	}
	const maxPixels = 1 << 20
	height, cw, ch := m.contentHeight(), m.cellWidth, m.cellHeight
	if !m.minimapDots && m.imagePreviewSupported() && height <= 255 && cw > 0 && cw <= 128 && ch > 0 && ch <= 256 &&
		style.columns*height*cw*ch <= maxPixels {
		style.dots, style.cellWidth, style.cellHeight = false, cw, ch
	}
	return style
}

type minimapSource struct {
	text                 string
	spans                []highlight.Span
	padding              tablePadding
	byteStart, runeStart int
	cellStart, left      int
}

type minimapSample struct {
	index, line int
	segment     *editorWrapSegment
	padding     tablePadding
}

func (s minimapSample) source(text string, spans []highlight.Span) minimapSource {
	if s.segment == nil {
		return minimapSource{text: text, spans: spans, padding: s.padding}
	}
	row := s.segment
	return minimapSource{
		text: text[row.byteStart:row.byteEnd], spans: spans, padding: s.padding,
		byteStart: row.byteStart, runeStart: row.columnStart, cellStart: row.cellStart, left: row.left,
	}
}

func minimapSamples(t *tab, projection minimapProjection) []minimapSample {
	samples := make([]minimapSample, 0, min(projection.layout.rows, projection.samples))
	for sample := range projection.sampleRows(t) {
		samples = append(samples, sample)
	}
	return samples
}

func minimapSources(source []string, mapping []minimapSample, key minimapRasterKey) []minimapSource {
	samples := make([]minimapSource, key.projection.samples)
	var colors editorHighlightRows
	if key.syntax != nil {
		before := key.syntax.source
		prefix, suffix := len(source), 0
		if key.syntax.request.projection.text != key.projection.text {
			prefix, suffix = highlight.UnchangedEdges(before, source)
		}
		colors = editorHighlightRows{
			spans: key.syntax.spans, prefix: prefix, suffixStart: len(source) - suffix,
			shift: len(before) - len(source),
		}
	}
	for _, sample := range mapping {
		samples[sample.index] = sample.source(source[sample.line], colors.at(sample.line))
	}
	return samples
}

type minimapInkRange struct {
	start, end int
	color      string
}

func (s minimapSource) inkRanges(limit int) func(func(minimapInkRange) bool) {
	return func(yield func(minimapInkRange) bool) {
		cell, offset := s.cellStart, s.runeStart
		span := sort.Search(len(s.spans), func(i int) bool { return s.spans[i].End > offset })
		iter := graphemes.FromString(s.text)
		for cell-s.left < limit && iter.Next() {
			cluster := iter.Value()
			cell += s.padding[s.byteStart+iter.Start()]
			col := cell - s.left
			width, ink := editorClusterWidth(cluster, cell), cluster != " "
			if len(cluster) != 1 || cluster[0] >= 127 || cluster[0] < 32 {
				ink = strings.IndexFunc(cluster, minimapInk) >= 0
			}
			if ink && width > 0 && col < limit && col+width > 0 {
				for span < len(s.spans) && s.spans[span].End <= offset {
					span++
				}
				color := ""
				if span < len(s.spans) && s.spans[span].Start <= offset {
					color = s.spans[span].Color
				}
				if !yield(minimapInkRange{max(0, col), min(col+width, limit), color}) {
					return
				}
			}
			offset += utf8.RuneCountInString(cluster)
			cell += width
		}
	}
}

func minimapInk(r rune) bool { return !unicode.IsSpace(r) && !unicode.IsControl(r) }

func (m *Model) beginMinimapDrag(y int) {
	t := &m.tabs[m.activeTab]
	layout, top := m.minimapLayout(t), t.editorDisplayTop()
	y -= m.contentRow()
	start, end := layout.viewport(top)
	if y < start || y >= end {
		size, travel := layout.thumb()
		if y >= size+travel-1 {
			top = layout.maxTop
		} else if travel > 0 {
			top = layout.topForThumb(y-size/2, travel)
		}
		t.setEditorDisplayTop(top)
	}
	m.minimapDrag = &minimapDrag{t.doc, y, top}
}

func (m *Model) dragMinimap(y int) {
	drag := m.minimapDrag
	if m.document() != drag.doc || m.editorWidth() == m.mainWidth() || m.modal != "" {
		m.minimapDrag = nil
		return
	}
	t := &m.tabs[m.activeTab]
	layout := m.minimapLayout(t)
	y -= m.contentRow()
	if y == drag.y {
		return
	}
	size, travel := layout.thumb()
	switch {
	case y < 0:
		t.setEditorDisplayTop(0)
	case y >= size+travel:
		t.setEditorDisplayTop(layout.maxTop)
	case travel > 0:
		start, _ := layout.viewport(drag.top)
		t.setEditorDisplayTop(layout.topForThumb(start+y-drag.y, travel))
	}
}

func (m *Model) setMinimap(enabled, dots bool) tea.Cmd {
	width := m.editorWidth()
	m.minimapEnabled, m.minimapDots = enabled, dots
	m.resizeIfEditorWidthChanged(width)
	return m.savePreferences()
}

func (m *Model) openMinimapPicker() tea.Cmd {
	m.palette = nil
	current := 0
	for i, choice := range []struct {
		id, label     string
		enabled, dots bool
	}{
		{id: "auto", label: m.tr("Automatic"), enabled: true},
		{id: minimapStyleDots, label: m.tr("Dots"), enabled: true, dots: true},
		{id: "off", label: m.tr("Off"), dots: m.minimapDots},
	} {
		key := ""
		if m.minimapEnabled == choice.enabled && m.minimapDots == choice.dots {
			key = m.tr("Current")
			current = i
		}
		m.palette = append(m.palette, action{id: choice.id, label: choice.label, key: key, run: func() tea.Cmd {
			return m.setMinimap(choice.enabled, choice.dots)
		}})
	}
	m.prompt("minimap", m.tr("Minimap"), "")
	m.selectPickerIndex(current)
	return nil
}
