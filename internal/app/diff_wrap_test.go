package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/diff"
)

func TestSplitDiffAlignsChangeRangesBeforeAddingPadding(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	m.SetTerminalSize(125, 20)
	m.split, m.diffPath = true, "file.txt"
	old := "ALPHA " + strings.Repeat("a", 100)
	new := "XYZZY " + strings.Repeat("x", 100)
	m.patch = diff.Parse("@@ -1,3 +1,4 @@\n-" + old + "\n-BIRD\n+ZOOM\n+" + new + "\n+GGGGG\n AFTER_CONTEXT\n")
	showDiffFixture(m)
	if !m.diffLayout.split {
		t.Fatal("expected a side-by-side diff")
	}
	start := func(text string, right bool) (row, screen int) {
		t.Helper()
		for i := range m.diffRows {
			if m.diffRowCode(i, right) == text {
				return i, m.diffScreenPaneRow(i, right)
			}
		}
		t.Fatalf("missing source line %q", text)
		return -1, -1
	}
	oldRow, oldScreen := start(old, false)
	zoomRow, zoomScreen := start("ZOOM", true)
	if oldRow == zoomRow || oldScreen != zoomScreen {
		t.Fatalf("unrelated replacements should display together over distinct source rows: old %d/%d, new %d/%d", oldRow, oldScreen, zoomRow, zoomScreen)
	}
	_, contextBefore := start("AFTER_CONTEXT", false)
	if contextBefore != 3 {
		t.Fatalf("expected padding at the end of the block, context starts at %d", contextBefore)
	}
	if row, _ := m.diffScreenPaneAt(contextBefore-1, false); row != -1 {
		t.Fatalf("the shorter side contains a source row where padding belongs: %d", row)
	}

	m.setEditorWordWrap(true)
	newRow, newScreen := start(new, true)
	if newScreen != zoomScreen+1 {
		t.Fatalf("the new pane waited for the old line to finish wrapping: row %d", newScreen)
	}
	if row, part := m.diffScreenPaneAt(newScreen, false); row != oldRow || part != 1 {
		t.Fatalf("new text should align beside the continuing old line, got %d:%d", row, part)
	}
	_, birdScreen := start("BIRD", false)
	_, contextLeft := start("AFTER_CONTEXT", false)
	_, contextRight := start("AFTER_CONTEXT", true)
	if contextLeft != contextRight || contextLeft <= birdScreen+1 {
		t.Fatalf("the shorter side's range must end with padding before shared context: context %d/%d, BIRD %d", contextLeft, contextRight, birdScreen)
	}
	if row, _ := m.diffScreenPaneAt(birdScreen+1, false); row != -1 {
		t.Fatalf("expected padding after the last old source line, got %d", row)
	}
	pane, _ := m.diffPane(true)
	x, y := m.mainX()+pane+m.diffGutter, m.contentRow()+newScreen
	m.positionDiff(x, y, false)
	m.positionDiff(x+5, y, true)
	changes := m.selectedDiffChanges()
	if m.diffSelectedText() != "XYZZY" || len(changes) != 1 || !changes[m.selectionLine(newRow, true)] {
		t.Fatalf("selection %q should stage only the clicked source line, got %d changes", m.diffSelectedText(), len(changes))
	}
}

func TestSplitDiffHatchesMissingWrappedRows(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	m.SetTerminalSize(100, 20)
	m.split, m.diffPath = true, "file.txt"
	m.patch = diff.Parse("@@ -1,2 +1,2 @@\n-" + strings.Repeat("x", 110) + "\n same\n+" + strings.Repeat("y", 110) + "\n")
	showDiffFixture(m)
	m.setEditorWordWrap(true)
	if !m.diffLayout.split || !m.diffWrapping() {
		t.Fatal("fixture needs a wrapped split diff")
	}
	rendered := m.diffView()
	top := m.viewport.YOffset()
	for _, change := range []struct {
		row    int
		right  bool
		marker string
	}{{0, false, "−"}, {2, true, "+"}} {
		start := m.diffScreenPaneRow(change.row, change.right)
		count := m.diffRowSegments(change.row, change.right)
		if count < 2 || start < top || start+count > top+len(rendered) {
			t.Fatalf("fixture needs all wrapped rows on screen, start %d, count %d", start, count)
		}
		missingStart, missingWidth := m.diffPane(!change.right)
		textStart, _ := m.diffPane(change.right)
		for i := range count {
			line := plain(rendered[start-top+i])
			missing := ansi.Cut(line, missingStart, missingStart+missingWidth)
			if got, want := missing, strings.Repeat(" ", m.diffGutter)+strings.Repeat("╱", missingWidth-m.diffGutter); got != want {
				t.Fatalf("wrapped row %d paints missing pane %q, want %q", i, got, want)
			}
			gutter := ansi.Cut(line, textStart, textStart+m.diffGutter)
			if i > 0 && strings.TrimSpace(gutter) != change.marker {
				t.Fatalf("continuation gutter %q should contain only %q", gutter, change.marker)
			}
		}
	}
}

func TestDiffWrapRendersPairedContinuationsAndPreservesSource(t *testing.T) {
	for _, split := range []bool{false, true} {
		name := "inline"
		if split {
			name = "split"
		}
		t.Run(name, func(t *testing.T) {
			m := tabWorkspace(t, 0)
			t.Cleanup(m.Close)
			m.SetTerminalSize(100, 20)
			m.split = split
			m.diffPath = "file.txt"
			shared := strings.Repeat("field ", 17)
			old := shared + "before"
			new := shared + strings.Repeat("中👩‍💻 ", 13) + "AFTER"
			m.patch = diff.Parse("@@ -1,2 +1,2 @@\n-" + old + "\n+" + new + "\n next source line\n")
			showDiffFixture(m)
			if m.diffLayout.split != split {
				t.Fatalf("split = %v, want %v", m.diffLayout.split, split)
			}
			last := len(m.diffRows) - 1
			changed := last - 1
			review := m.review
			m.setEditorWordWrap(true)
			height := m.diffRowSegments(changed, split)
			first := m.diffScreenRow(changed)
			if height < 2 || m.diffScreenRow(last) != first+height {
				t.Fatalf("next pair starts at %d, want %d", m.diffScreenRow(last), first+height)
			}
			if split && m.diffRowSegments(changed, false) >= height {
				t.Fatal("fixture needs a shorter old pane")
			}
			lines := m.diffView()
			if !strings.Contains(plain(lines[first+height-1]), "AFTER") || !strings.Contains(plain(lines[first+height]), "next source line") {
				t.Fatalf("lost continuation or next line: %q", lines)
			}
			for _, rendered := range lines {
				if got := ansi.StringWidth(rendered); got != m.mainWidth() {
					t.Fatalf("painted row width = %d, want %d", got, m.mainWidth())
				}
			}
			if split {
				_, width := m.diffPane(false)
				filler := strings.TrimSpace(plain(ansi.Truncate(lines[first+height-1], width, "")))
				if filler != strings.Repeat("╱", width-m.diffGutter) {
					t.Fatalf("shorter pane should show alignment filler, got %q", filler)
				}
			} else if gutter := strings.TrimSpace(plain(ansi.Truncate(lines[first+height-1], m.diffGutter, ""))); gutter != "" {
				t.Fatalf("inline continuation should have an empty gutter, got %q", gutter)
			}
			m.scrollHorizontal(100)
			if m.diffLeft != 0 || m.review != review || m.diffRowCode(changed, split) != new {
				t.Fatal("wrapping changed logical diff text or allowed horizontal scrolling")
			}
			m.setEditorWordWrap(false)
			if m.diffWrapping() || m.diffScreenRow(last) != last || m.review != review {
				t.Fatal("disabling wrap changed the review or kept continuation rows")
			}
		})
	}
}
