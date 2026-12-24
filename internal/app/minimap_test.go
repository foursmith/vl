package app

import (
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/highlight"
)

func TestMinimapPickerSavesAndAppliesSelection(t *testing.T) {
	m := tabWorkspace(t, 1)
	t.Cleanup(m.Close)
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	path := filepath.Join(t.TempDir(), "vl.config.json")
	m.SetPreferencesStore(config.NewPreferencesStore(path))

	for _, choice := range []struct {
		label, savedStyle string
		currentIndex      int
		enabled           bool
	}{
		{label: "Dots", savedStyle: "dots", currentIndex: 0, enabled: true},
		{label: "Off", savedStyle: "dots", currentIndex: 1},
		{label: "Automatic", currentIndex: 2, enabled: true},
	} {
		drain(t, m, press(m, "ctrl+p"))
		m.input.SetValue(">Minimap")
		m.syncQuickPicker()
		if rows := m.filteredActions(); len(rows) != 1 || rows[0].id != "appearance.selectMinimapStyle" {
			t.Fatalf("expected one minimap command, got %#v", rows)
		}
		drain(t, m, m.selectPickerChoice())
		if m.modal != "minimap" || len(m.palette) != 3 ||
			m.pickerIndex != choice.currentIndex || m.palette[choice.currentIndex].key != "Current" {
			t.Fatal("minimap picker did not select the current choice")
		}
		m.input.SetValue(choice.label)
		drain(t, m, m.selectPickerChoice())
		saved, err := config.LoadPreferences(path)
		if err != nil || saved.Appearance.Minimap == nil || *saved.Appearance.Minimap != choice.enabled ||
			saved.Appearance.MinimapStyle != choice.savedStyle {
			t.Fatalf("saving %s gave appearance %+v, error %v", choice.label, saved.Appearance, err)
		}
		if m.modal != "" || m.minimapStyle().dots != (choice.savedStyle == "dots") ||
			(m.editorWidth() < m.mainWidth()) != choice.enabled {
			t.Fatalf("selecting %s did not apply the setting and close the picker", choice.label)
		}
	}
}

func TestMinimapScrollsWithoutMovingSelection(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	d := m.document()
	d.Edit(strings.Repeat("func sample() {\n\tprintln(\"中文\")\n}\n\n", 125))
	d.SelectRange(1, 8)
	tab := &m.tabs[m.activeTab]
	tab.setEditorDisplayTop(0)
	if upload := imageUploadOutput(t, m); upload != "" || m.minimapRaster == nil {
		t.Fatal("dot minimap did not render without graphics")
	}
	raster := m.minimapRaster
	x, y := m.mainX()+m.editorWidth(), m.contentRow()
	if !m.minimapAt(x, y) {
		t.Fatal("minimap is missing")
	}
	click := func(y int) {
		m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	}
	drag := func(y int) {
		m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x, Y: y})
	}
	release := func(y int) {
		m.Update(tea.MouseReleaseMsg{Button: tea.MouseNone, X: x, Y: y})
	}
	click(y)
	if tab.editorDisplayTop() != 0 {
		t.Fatal("pressing the viewport thumb moved the view")
	}
	drag(y + 3)
	if top := tab.editorDisplayTop(); top <= 0 || top >= m.editorMaxTop(tab) {
		t.Fatalf("drag did not scroll to an intermediate position: %d", top)
	}
	layout := m.minimapLayout(tab)
	size, travel := layout.thumb()
	last := y + size + travel - 1
	drag(last)
	if top := tab.editorDisplayTop(); top != layout.maxTop {
		t.Fatalf("dragging inside the last minimap row stopped at %d, want %d", top, layout.maxTop)
	}
	release(last)
	if tab.editorDisplayTop() != m.editorMaxTop(tab) || m.minimapDrag != nil {
		t.Fatal("drag did not reach the end or release the thumb")
	}
	click(y)
	release(y)
	if tab.editorDisplayTop() != 0 {
		t.Fatal("click did not jump to the beginning")
	}
	if a, b := d.Selection(); a != 1 || b != 8 {
		t.Fatalf("minimap changed selection to %d..%d", a, b)
	}
	if upload := imageUploadOutput(t, m); upload != "" || m.minimapRaster != raster {
		t.Fatal("scrolling replaced the dot minimap")
	}
}

func TestMinimapFitsBesideFindAndHonorsPreferences(t *testing.T) {
	m := tabWorkspace(t, 1)
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	m.openFileFind()
	for _, right := range []bool{false, true} {
		m.SetSidebarLayout(36, right)
		x, y := m.mainX()+m.editorWidth(), m.contentRow()
		line := strings.Split(m.View().Content, "\n")[y]
		if ansi.StringWidth(line) != m.width || strings.Contains(plain(ansi.Cut(line, x, x+minimapWidth)), "▏") {
			t.Fatalf("find obscured or displaced the minimap: %q", plain(line))
		}
		if m.fileFindAt(x, y) || !m.minimapAt(x, y) {
			t.Fatal("find input and minimap hit targets overlap")
		}
	}
	m.SetTerminalSize(100, 24)
	if m.editorWidth() != m.mainWidth() {
		t.Fatal("minimap took space from a narrow editor")
	}
	m.SetTerminalSize(140, 24)
	if m.editorWidth() == m.mainWidth() {
		t.Fatal("minimap did not return after resizing")
	}
	m.setMinimap(false, false)
	if prefs := m.Preferences(); prefs.Appearance.Minimap == nil || *prefs.Appearance.Minimap {
		t.Fatal("minimap preference did not capture disabled state")
	}
	m.SetPreferences(config.Preferences{})
	if m.editorWidth() == m.mainWidth() {
		t.Fatal("missing preference did not default to a visible minimap")
	}
	m.SetPreferences(config.Preferences{Appearance: config.Appearance{Minimap: new(false)}})
	if m.editorWidth() != m.mainWidth() {
		t.Fatal("explicit preference did not hide the minimap")
	}
	m.setMinimap(true, false)
	if prefs := m.Preferences(); prefs.Appearance.Minimap == nil || !*prefs.Appearance.Minimap {
		t.Fatal("minimap preference did not capture enabled state")
	}
}

func TestMinimapColorsCodeOutsideViewport(t *testing.T) {
	m := tabWorkspace(t, 1)
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	d := m.document()
	d.Edit("package main\n" + strings.Repeat("\n", 40) +
		strings.Repeat("var answer = 42; var sample = \"string\"\n", 24))
	d.SetPosition(0, 0)
	m.ensureEditor()
	drain(t, m, m.scheduleHighlight())
	tab := &m.tabs[m.activeTab]
	if tab.minimap.syntax == nil {
		t.Fatal("minimap syntax was never produced")
	}
	key := m.minimapKey(tab)
	projection := key.projection
	samples := minimapSources(d.Lines(), minimapSamples(tab, projection), key)
	pixels, _ := rasterMinimap(samples, m.minimapStyle(), projection.layout.height)
	colors := make(map[color.NRGBA]bool)
	for sample := range projection.sampleRows(tab) {
		line := sample.line
		if _, visible := tab.spans[line]; visible || d.Lines()[line] == "" {
			continue
		}
		if len(tab.minimap.syntax.spans[line]) == 0 {
			t.Fatal("minimap syntax omitted an offscreen sampled row")
		}
		height := pixels.Bounds().Dy()
		for y := sample.index * height / len(samples); y < (sample.index+1)*height/len(samples); y++ {
			for x := range pixels.Bounds().Dx() {
				if c := pixels.NRGBAAt(x, y); c.A != 0 {
					colors[c] = true
				}
			}
		}
	}
	if len(colors) < 3 {
		t.Fatalf("minimap should distinguish token colors, got %v", colors)
	}
}

func TestMinimapSamplesWrappedSourceRanges(t *testing.T) {
	m := flashModel(t, "")
	width := m.editorWidth() - editorGutterWidth
	d := m.document()
	d.Edit(strings.Repeat("x", width) + strings.Repeat("y", width))
	d.SetPosition(0, 0)
	m.setEditorWordWrap(true)
	current := &m.tabs[m.activeTab]
	projection := m.minimapKey(current).projection
	if projection.layout.rows != 2 {
		t.Fatalf("minimap projected %d rows for one source line wrapped twice", projection.layout.rows)
	}
	var continuation bool
	for sample := range projection.sampleRows(current) {
		if sample.segment == nil || sample.segment.columnStart != width {
			continue
		}
		continuation = true
		source := sample.source(d.Text, []highlight.Span{{Start: width, End: 2 * width, Color: "#123456"}})
		if source.text != strings.Repeat("y", width) {
			t.Fatalf("minimap sampled wrong wrapped text: %q", source.text)
		}
		for ink := range source.inkRanges(1) {
			if ink.color != "#123456" {
				t.Fatal("minimap syntax spans lost their source column")
			}
		}
	}
	if !continuation {
		t.Fatal("minimap dropped the continuation")
	}
	m.SetTerminalSize(m.width+2, m.height)
	if next := m.minimapKey(current).projection; next.layout != projection.layout || next.wrapWidth == projection.wrapWidth {
		t.Fatal("resizing should invalidate the minimap even when the row count stays the same")
	}
}

func TestMinimapViewportUsesAClippedRectangle(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.document().Edit("        xx" + strings.Repeat(" ", 16) + "yy\n" + strings.Repeat("\n", 7) + "        zz\n")
	m.document().SetPosition(0, 0)
	m.ensureEditor()
	m.kittySupported = true
	imageUploadOutput(t, m)
	x := m.mainX() + m.editorWidth()
	lines := strings.Split(m.View().Content, "\n")
	bg := lipgloss.Color(m.colors.MinimapBackground)
	slider := lipgloss.Color(m.colors.MinimapSlider)
	firstRow := m.contentRow()
	for y := firstRow; y <= firstRow+5; y++ {
		text := ansi.Cut(lines[y], x, x+minimapWidth)
		cells := uv.NewStyledString(text).Lines(ansi.GraphemeWidth)[0]
		if len(cells) != minimapWidth || cells[0].Content != " " {
			t.Fatalf("viewport left a border or changed its width: %q", plain(text))
		}
		for i, cell := range cells {
			want := bg
			if y < firstRow+5 && i >= 3 && i <= 7 {
				want = slider
			}
			if !sameColor(cell.Style.Bg, want) {
				t.Errorf("row %d cell %d: background = %v, want %v", y-firstRow, i, cell.Style.Bg, want)
			}
		}
	}
}

func TestMinimapKeepsItsWidthWhenKittyGraphicsIsDetected(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.document().Edit("xxxx\n    xxxx\n        中文\n            é\n")
	width := m.mainWidth() - minimapWidth
	if m.editorWidth() != width || !m.minimapStyle().dots {
		t.Fatal("minimap did not reserve space for dots before the Kitty reply")
	}
	if upload := imageUploadOutput(t, m); upload != "" || len(m.imageIDs) != 0 {
		t.Fatal("dot minimap allocated or uploaded a Kitty image")
	}
	x := m.mainX() + width + 1
	lines := strings.Split(m.View().Content, "\n")
	for y, want := range []string{"⢂        ", " ⢂       "} {
		line := lines[m.contentRow()+y]
		if got := ansi.Strip(ansi.Cut(line, x, x+minimapWidth-1)); got != want || ansi.StringWidth(line) != m.width {
			t.Fatalf("dot minimap content or width is incorrect: %q, want %q", got, want)
		}
	}
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyProbeID}, Payload: []byte("OK")})
	if m.editorWidth() != width || m.minimapStyle().dots || m.kittySupported {
		t.Fatal("minimap did not enable classic Kitty rendering")
	}
	if upload := imageUploadOutput(t, m); !strings.Contains(upload, "a=t") || strings.ContainsRune(m.View().Content, '⢂') {
		t.Fatal("classic Kitty did not replace the dot minimap")
	}
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: kittyPlaceholderProbeID, VirtualPlacement: true}, Payload: []byte("OK")})
	if m.editorWidth() != width || m.minimapStyle().dots || !m.kittySupported {
		t.Fatal("minimap did not enable Kitty placeholder rendering")
	}
	if upload := imageUploadOutput(t, m); !strings.Contains(upload, "U=1") || !strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("Kitty placeholders did not replace the classic placement")
	}
	m.SetPreferences(config.Preferences{Appearance: config.Appearance{MinimapStyle: "dots"}})
	if output := imageUploadOutput(t, m); strings.Contains(output, "f=100") || !strings.ContainsRune(m.View().Content, '⢂') ||
		m.Preferences().Appearance.MinimapStyle != "dots" || !m.imagePreviewSupported() {
		t.Fatal("dot preference did not override Kitty for the minimap alone")
	}
	m.SetPreferences(config.Preferences{})
	if upload := imageUploadOutput(t, m); !strings.Contains(upload, "U=1") || m.minimapStyle().dots {
		t.Fatal("resetting the dot preference did not restore automatic rendering")
	}
}

func TestMinimapDotsShadeSparseAndDenseInk(t *testing.T) {
	samples := make([]minimapSource, minimapSamplesPerRow)
	samples[0].text = "x       xxxx"
	for _, colors := range []struct {
		foreground, background, slider string
		dark                           bool
	}{
		{"#FFFFFF", "#000000", "#222222", true},
		{"#000000", "#FFFFFF", "#DDDDDD", false},
	} {
		style := minimapRasterStyle{dots: true, columns: 2, foreground: colors.foreground, background: colors.background, slider: colors.slider}
		rows, _ := minimapDotRows(samples, style)
		for _, rendered := range []string{rows[0].normal, rows[0].active} {
			cells := uv.NewStyledString(rendered).Lines(ansi.GraphemeWidth)[0]
			if len(cells) != 2 || cells[0].Content != "⠁" || cells[1].Content != "⠁" {
				t.Fatalf("dot shading changed the shape or width: %q", plain(rendered))
			}
			sparse, _, _, _ := cells[0].Style.Fg.RGBA()
			dense, _, _, _ := cells[1].Style.Fg.RGBA()
			if sparse == dense || (sparse < dense) != colors.dark {
				t.Fatalf("sparse ink isn't lighter on %s: sparse=%d, dense=%d", colors.background, sparse, dense)
			}
		}
	}
}

func TestMinimapViewportKeepsItsHeightWhenScrolling(t *testing.T) {
	for _, tc := range []struct {
		rows, wantHeight int
	}{
		{20_000, 1},
		{1464, 1},
		{500, 3},
		{20, 10},
	} {
		const height = 40
		maxTop := max(0, tc.rows-1-height/2)
		extent := max(2*height, maxTop+height, tc.rows)
		layout := minimapLayout{height: height, extent: extent, rows: tc.rows, maxTop: maxTop}
		previous := 0
		for top := 0; top <= maxTop; top++ {
			start, end := layout.viewport(top)
			if start < previous || end > height || end-start != tc.wantHeight {
				t.Fatalf("%d lines at %d: viewport %d..%d after %d, want height %d",
					tc.rows, top, start, end, previous, tc.wantHeight)
			}
			previous = start
		}
		if maxTop > 0 {
			_, end := layout.viewport(maxTop)
			last := (tc.rows*height + extent - 1) / extent
			if end != last {
				t.Fatalf("%d lines: viewport ends at %d when fully scrolled, want %d", tc.rows, end, last)
			}
		}
	}
}

func TestMinimapSamplesRepeatedCodeInLongFiles(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	tab := &m.tabs[m.activeTab]
	const count = 88
	const stride = 256
	tab.doc.Edit(strings.Repeat(strings.Repeat(" \n", stride/2)+"\tvalue++\n"+
		strings.Repeat(" other++\n", stride/2-1), count))
	layout := minimapLayout{height: count / minimapSamplesPerRow, rows: count * stride, extent: count * stride}
	projection := minimapProjection{minimapGeometry: minimapGeometry{layout: layout}, samples: count, columns: 72}
	samples := minimapSamples(tab, projection)
	for i, sample := range samples {
		if sample.index != i || sample.line/stride != i || sample.line%stride < stride/2 {
			t.Fatalf("sample %d selected row %d", sample.index, sample.line)
		}
	}
	if len(samples) != count {
		t.Fatalf("sampled %d intervals, want %d", len(samples), count)
	}
}

func TestPixelMinimapScalesAcrossFileLengths(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	tab := &m.tabs[m.activeTab]
	height := m.contentHeight()
	for _, tc := range []struct{ lines, wantSamples int }{
		{height, 2 * height},
		{height * 5, height*5 + height/2},
		{20_000, height * m.cellHeight},
	} {
		tab.doc.Edit(strings.Repeat("value++\n", tc.lines-1) + "return")
		m.minimapDots = false
		pixels := m.minimapKey(tab).projection
		if pixels.samples != tc.wantSamples {
			t.Fatalf("%d lines: samples = %d, want %d", tc.lines, pixels.samples, tc.wantSamples)
		}
		m.minimapDots = true
		dots := m.minimapKey(tab).projection
		if dots.minimapGeometry != pixels.minimapGeometry || dots.samples != height*minimapSamplesPerRow {
			t.Fatalf("%d lines: dot projection changed viewport mapping or density", tc.lines)
		}
	}
}

func TestMinimapFitsPixelWidthAtLargeCellSizes(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetTerminalSize(140, 24)
	m.kittySupported = true
	m.document().Edit(strings.Repeat("x", 130))
	m.Update(uv.CellSizeEvent{Width: 23, Height: 40})
	style := m.minimapStyle()
	if style.columns != 6 || m.editorWidth() != m.mainWidth()-7 {
		t.Fatalf("minimap column budget = %d, editor width = %d", style.columns, m.editorWidth())
	}
	pixels, _ := rasterMinimap([]minimapSource{{text: m.document().Text}}, style, 1)
	defer releaseMinimapPixels(pixels)
	if pixels.NRGBAAt(119, 19).A == 0 || pixels.NRGBAAt(120, 19).A != 0 {
		t.Fatal("minimap did not stop at 120 source columns")
	}
	for _, dots := range []bool{false, true} {
		m.minimapDots = dots
		imageUploadOutput(t, m)
		for _, line := range strings.Split(m.View().Content, "\n") {
			if ansi.StringWidth(line) != m.width {
				t.Fatalf("minimap changed frame width with dots=%v", dots)
			}
		}
	}
}

func TestMinimapViewportShowsOutsideCodeInk(t *testing.T) {
	for _, dots := range []bool{false, true} {
		m := tabWorkspace(t, 1)
		t.Cleanup(m.Close)
		m.openFile("file0.go")
		m.SetTerminalSize(140, 24)
		m.kittySupported, m.minimapDots = true, dots
		tab := &m.tabs[m.activeTab]
		tab.doc.Edit(strings.Repeat("\n", 8000) + strings.Repeat("\tvalue++\n", 1000) + strings.Repeat("\n", 8000))
		tab.doc.SetPosition(0, 0)
		m.ensureEditor()
		imageUploadOutput(t, m)
		raster := m.minimapRaster
		if raster == nil || raster.bounds.Empty() || raster.key.dots != dots {
			t.Fatalf("missing minimap ink for dots=%v", dots)
		}
		for _, top := range []int{0, m.editorMaxTop(tab)} {
			tab.setEditorDisplayTop(top)
			rows, _, start, end := m.minimapRows()
			if end-start != 1 || (start >= raster.bounds.Min.Y && start < raster.bounds.Max.Y) ||
				rows[start].normal == rows[start].active {
				t.Fatalf("dots=%v at %d: missing viewport outside code at %d..%d", dots, top, start, end)
			}
			if upload := imageUploadOutput(t, m); upload != "" || m.minimapRaster != raster {
				t.Fatalf("dots=%v at %d: scrolling replaced minimap", dots, top)
			}
		}
	}
}
