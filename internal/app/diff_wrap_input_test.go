package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/diff"
)

func wrappedReviewFixture(t *testing.T, split bool) (*Model, int, int, int) {
	t.Helper()
	m := reviewWorkspace(t, split)
	_, paneWidth := m.diffPane(split)
	width := paneWidth - m.diffGutter
	added := strings.Repeat("a", width-1) + "Z界" + strings.Repeat("b", 20)
	deleted := added[:width-1] + "Y" + added[width:]
	m.patch = diff.Parse("@@ -1,2 +1,2 @@\n-" + deleted + "\n+" + added + "\n context\n")
	m.renderDiff()
	m.setEditorWordWrap(true)
	for line, logical := range m.reviewRows {
		if codeLine(m.selectionLine(logical, split)) == added {
			return m, width, line, logical
		}
	}
	t.Fatal("added line missing from review")
	return nil, 0, 0, 0
}

func TestDiffWrapMouseSelectionKeepsPatchLine(t *testing.T) {
	for _, split := range []bool{false, true} {
		m, width, _, logical := wrappedReviewFixture(t, split)
		raw := m.patch.Raw
		pane, _ := m.diffPane(split)
		x, y := m.mainX()+pane+m.diffGutter, m.contentRow()+m.diffScreenPaneRow(logical, split)
		m.Update(tea.MouseClickMsg{X: x + width - 1, Y: y, Button: tea.MouseLeft})
		m.Update(tea.MouseReleaseMsg{X: x + 2, Y: y + 1, Button: tea.MouseLeft})
		if got := m.diffSelectedText(); got != "Z界" || m.review.SelectedText() != got {
			t.Fatalf("split=%t selected %q in pane and %q in review", split, got, m.review.SelectedText())
		}
		changes := m.selectedDiffChanges()
		want := 1
		if split {
			want = 2
			if !changes[m.selectionLine(logical, false)] {
				t.Fatalf("split selection lost the paired original line: %v", changes)
			}
		}
		if len(changes) != want || !changes[m.selectionLine(logical, split)] {
			t.Fatalf("split=%t selected incorrect patch lines: %v", split, changes)
		}
		if m.patch.Raw != raw {
			t.Fatal("soft wrapping or mouse selection changed the patch")
		}
	}
}

func TestDiffWrapSkipsSplitFillerDuringReviewMotion(t *testing.T) {
	m := reviewWorkspace(t, true)
	pane, paneWidth := m.diffPane(true)
	short := strings.Repeat("a", paneWidth-m.diffGutter-3)
	m.patch = diff.Parse("@@ -1,2 +1,2 @@\n-" + short + "123456789\n+" + short + "\n next review line\n")
	m.renderDiff()
	m.setEditorWordWrap(true)
	logical := m.reviewRows[0]
	if m.diffRowSegments(logical, false) != 2 || m.diffRowSegments(logical, true) != 1 {
		t.Fatal("fixture did not produce a filler row in the right pane")
	}
	m.review.SetPosition(0, 2)
	m.ensureTextCursor()
	press(m, "g")
	press(m, "j")
	if row, column := m.review.Position(); row != 1 || column != 2 {
		t.Fatalf("gj stopped at filler: %d:%d", row, column)
	}
	press(m, "g")
	press(m, "k")
	if row, column := m.review.Position(); row != 0 || column != 2 {
		t.Fatalf("gk did not skip filler: %d:%d", row, column)
	}
	x, y := m.mainX()+pane+m.diffGutter, m.contentRow()+m.diffScreenPaneRow(logical, true)
	m.positionDiff(x+len(short)-2, y, false)
	m.positionDiff(x, y+1, true)
	if got := m.diffSelectedText(); got != "aa" {
		t.Fatalf("filler contributed text to selection: %q", got)
	}
}

func TestDiffWrapPagesByScreenRow(t *testing.T) {
	m := reviewWorkspace(t, true)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 9})
	_, paneWidth := m.diffPane(true)
	width := paneWidth - m.diffGutter
	m.patch = diff.Parse("@@ -1 +1,2 @@\n+" + strings.Repeat("x", 20*width) + "\n context\n")
	m.renderDiff()
	m.setEditorWordWrap(true)
	m.review.SetPosition(0, 4)
	m.ensureTextCursor()
	height := m.contentHeight()
	press(m, "ctrl+d")
	if row, column := m.review.Position(); row != 0 || column != width*(height/2)+4 || m.viewport.YOffset() != height/2 {
		t.Fatalf("Ctrl+D reached %d:%d, viewport starts at %d", row, column, m.viewport.YOffset())
	}
	press(m, "ctrl+u")
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if row, column := m.review.Position(); row != 0 || column != width*height+4 {
		t.Fatalf("Page Down reached %d:%d", row, column)
	}
}

func TestDiffWrapKeyboardAndFlashUseScreenRows(t *testing.T) {
	for _, split := range []bool{false, true} {
		m, width, line, logical := wrappedReviewFixture(t, split)
		m.review.SetPosition(line, 3)
		m.ensureTextCursor()
		press(m, "g")
		press(m, "j")
		if row, column := m.review.Position(); row != line || column != width+2 {
			t.Fatalf("split=%t gj reached %d:%d, want %d:%d", split, row, column, line, width+2)
		}
		if caret := m.reviewCursor(); caret == nil || caret.Y != m.contentRow()+m.diffScreenPaneRow(logical, split)+1-m.viewport.YOffset() {
			t.Fatalf("split=%t caret not on continuation: %+v", split, caret)
		}
		press(m, "g")
		press(m, "k")
		if row, column := m.review.Position(); row != line || column != 3 {
			t.Fatalf("split=%t gk reached %d:%d, want %d:3", split, row, column, line)
		}
		press(m, "f")
		m.Update(tea.PasteMsg{Content: "Z界"})
		if m.flash == nil || len(m.flash.targets) != 1 {
			t.Fatalf("split=%t did not find match across soft wrap", split)
		}
		target := m.flash.targets[0]
		if target.offset != m.review.LineOffset(line)+width-1 || target.end-target.offset != 2 {
			t.Fatalf("split=%t Flash target = %+v", split, target)
		}
		press(m, "esc")
		m.setVimDisabled(true)
		m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		if row, column := m.review.Position(); row != line || column != width+2 || m.diffSelectedText() != m.review.SelectedText() || m.diffSelectedText() == "" {
			t.Fatalf("split=%t Shift+Down reached %d:%d with selection %q", split, row, column, m.diffSelectedText())
		}
	}
}

func TestSplitDiffVisualPairKeepsSelectionOnSourceLines(t *testing.T) {
	m := reviewWorkspace(t, true)
	m.patch = diff.Parse("@@ -1,2 +1,2 @@\n-abc old\n+XYZ NEW\n next line\n")
	m.renderDiff()
	left, right := -1, -1
	for i, pair := range m.diffRows {
		if codeLine(pair.Left) == "abc old" {
			left = i
		}
		if codeLine(pair.Right) == "XYZ NEW" {
			right = i
		}
	}
	if left < 0 || right < 0 || left == right {
		t.Fatalf("fixture needs distinct patch rows, got (%d, %d)", left, right)
	}
	screen := m.diffScreenPaneRow(right, true)
	if m.diffScreenPaneRow(left, false) != screen {
		t.Fatal("replacement block did not align both panes at its start")
	}
	for _, side := range []bool{false, true} {
		logical, want := left, "abc"
		if side {
			logical, want = right, "XYZ"
		}
		pane, _ := m.diffPane(side)
		x, y := m.mainX()+pane+m.diffGutter, m.contentRow()+screen-m.viewport.YOffset()
		if !m.positionDiff(x, y, false) || !m.positionDiff(x+3, y, true) {
			t.Fatalf("could not select text in right=%t", side)
		}
		if selected := m.diffSelectedText(); selected != want {
			t.Fatalf("right=%t: selected %q, want %q", side, selected, want)
		}
		if changes := m.selectedDiffChanges(); len(changes) != 1 || !changes[m.selectionLine(logical, side)] {
			t.Fatalf("right=%t: display alignment changed staging targets %v", side, changes)
		}
	}
}

func TestSplitDiffPagesByPanePositionWithoutWrapping(t *testing.T) {
	m := reviewWorkspace(t, true)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 11})
	m.patch = diff.Parse("@@ -1,40 +1,40 @@\n" + strings.Repeat("-abc old\n+XYZ NEW\n context\n", 20))
	m.renderDiff()
	if len(m.diffRows) <= m.diffScreenCount() || m.editorWordWrap {
		t.Fatal("fixture must align distinct patch rows without wrapping")
	}
	m.review.SetPosition(0, 2)
	m.ensureTextCursor()
	step := m.contentHeight() / 2
	press(m, "ctrl+d")
	if row, col := m.review.Position(); row != step || col != 2 || m.viewport.YOffset() != step {
		t.Fatalf("Ctrl+D reached %d:%d at screen top %d, want %d:2 at top %d", row, col, m.viewport.YOffset(), step, step)
	}
}
