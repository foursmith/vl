package app

import (
	"sort"

	"github.com/foursmith/vl/internal/imagepreview"
)

func (m *Model) syncMarkdownImageRows(t *tab) {
	cache := t.markdownImages
	if cache == nil {
		return
	}
	w := min(48, m.editorWidth()-editorGutterWidth)
	h := min(12, m.contentHeight()/2)
	if !m.kittySupported || w <= 0 || h <= 0 {
		if len(cache.blocks) > 0 {
			cache.layoutRevision++
		}
		cache.key, cache.blocks = markdownImageLayoutKey{}, nil
		t.topImageOffset = 0
		return
	}
	t.syncCodeScopes()
	key := markdownImageLayoutKey{source: t.doc.Text, width: w, height: h, cellWidth: m.cellWidth, cellHeight: m.cellHeight, wrap: t.wrap}
	if len(t.foldRows) > 0 {
		key.firstFold = &t.foldRows[0]
	}
	if cache.key == key {
		return
	}
	t.syncMarkdown()
	cache.layoutRevision++
	clear(cache.blocks)
	cache.key, cache.blocks = key, cache.blocks[:0]
	// Fit a 16:9 frame in physical pixels, rounding to whole terminal cells.
	rowDenominator := 16 * m.cellHeight
	frameHeight := min(max(3, h), max(3, (w*m.cellWidth*9+rowDenominator/2)/rowDenominator))
	columnDenominator := 9 * m.cellWidth
	frameWidth := min(w, max(2, (frameHeight*m.cellHeight*16+columnDenominator/2)/columnDenominator))
	frame := imagepreview.Region{Columns: frameWidth, Rows: frameHeight}
	extra, previous := 0, -1
	for _, ref := range t.markdown.images {
		base := t.visibleRow(ref.line)
		if t.sourceRow(base) != ref.line {
			continue
		}
		var im *imageState
		var address string
		if ref.remote {
			address = ref.path
			if state := cache.remote[address]; state != nil {
				im = state.image
			} else if cache.remoteScan != nil {
				continue
			}
		} else {
			im = cache.files[ref.path]
			if im == nil || ref.line == previous {
				continue
			}
			previous = ref.line
		}
		region := frame
		if im != nil {
			region = im.ViewRegion(w, h, m.cellWidth, m.cellHeight, 1, .5, .5)
			if region.Rows <= 0 || region.Columns <= 0 {
				continue
			}
		}
		first, segments := t.wrap.displayLine(base)
		cache.blocks = append(cache.blocks, markdownImageBlock{
			line: ref.line, first: first + max(1, len(segments)) + extra,
			address: address, image: im, region: region,
		})
		extra += region.Rows
	}
}

func (t *tab) editorLastTextRow() int {
	return t.editorLineEndRow(len(t.doc.Lines()) - 1)
}

func (t *tab) editorLineEndRow(line int) int {
	first, segments := t.editorDisplayLine(line)
	return first + max(0, len(segments)-1)
}

// editorDisplayRow gives the first text row of a source line after folds,
// soft wrapping, and any preceding images.
func (t *tab) editorDisplayRow(line int) int {
	first, _ := t.editorDisplayLine(line)
	return first
}

func (t *tab) editorDisplayLine(line int) (first int, segments []editorWrapSegment) {
	visible := t.visibleRow(line)
	first, segments = t.wrap.displayLine(visible)
	if c := t.markdownImages; c != nil && len(c.blocks) != 0 {
		line = t.sourceRow(visible)
		i := sort.Search(len(c.blocks), func(i int) bool { return c.blocks[i].line >= line })
		if i > 0 {
			first += t.imageRowsThrough(c.blocks[i-1])
		}
	}
	return first, segments
}

func (t *tab) imageRowsThrough(block markdownImageBlock) int {
	first, segments := t.wrap.displayLine(t.visibleRow(block.line))
	textEnd := first + max(1, len(segments))
	return block.first + block.region.Rows - textEnd
}

// offset is a zero-based segment for text and a one-based row for an image.
func (t *tab) editorDisplayAt(row int) (line int, block *markdownImageBlock, offset int) {
	if c := t.markdownImages; c != nil {
		i := sort.Search(len(c.blocks), func(i int) bool { return c.blocks[i].first+c.blocks[i].region.Rows > row })
		if i < len(c.blocks) && row >= c.blocks[i].first {
			b := &c.blocks[i]
			return b.line, b, row - b.first + 1
		}
		if i > 0 {
			row -= t.imageRowsThrough(c.blocks[i-1])
		}
	}
	visible, segment := t.wrap.visibleRow(row)
	return t.sourceRow(visible), nil, segment
}

func (t *tab) editorViewportRow(top, y int, sticky []int) (line int, image *markdownImageBlock, offset int, isSticky bool) {
	if y >= 0 && y < len(sticky) {
		return sticky[y], nil, 0, true
	}
	line, image, offset = t.editorDisplayAt(top + y)
	return line, image, offset, false
}

func (t *tab) editorDisplayTop() int {
	if t.topImageOffset > 0 && t.markdownImages != nil {
		blocks := t.markdownImages.blocks
		end := sort.Search(len(blocks), func(i int) bool { return blocks[i].line > t.top })
		if end > 0 && blocks[end-1].line == t.top {
			last := blocks[end-1]
			return min(t.editorLineEndRow(t.top)+t.topImageOffset, last.first+last.region.Rows-1)
		}
	}
	first, segments := t.editorDisplayLine(t.top)
	return first + wrapSegmentIndex(segments, t.topWrapColumn)
}

func (t *tab) setEditorDisplayTop(row int) {
	row = max(0, row)
	line, block, offset := t.editorDisplayAt(row)
	t.top, t.topImageOffset, t.topWrapColumn = line, 0, 0
	if block != nil {
		t.topImageOffset = row - t.editorLineEndRow(line)
	} else if segment := t.editorSegmentAt(line, offset); segment != nil {
		t.topWrapColumn = segment.columnStart
	}
}

func (m *Model) visibleMarkdownImages(visit func(*markdownImageBlock)) {
	if !m.kittySupported || m.width < 30 || m.height < 8 || m.mainShowsSidebar() {
		return
	}
	for p := range m.visibleGroups {
		p.groupMarkdownImages(visit)
	}
}

func (m *Model) groupMarkdownImages(visit func(*markdownImageBlock)) {
	if !m.editing() {
		return
	}
	t := &m.tabs[m.activeTab]
	if t.markdownImages == nil {
		return
	}
	top := t.editorDisplayTop()
	end := top + m.contentHeight()
	blocks := t.markdownImages.blocks
	first := sort.Search(len(blocks), func(i int) bool { return blocks[i].first+blocks[i].region.Rows > top })
	for i := first; i < len(blocks) && blocks[i].first < end; i++ {
		if blocks[i].image != nil {
			visit(&blocks[i])
		}
	}
}
