package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/diff"
	gitservice "github.com/foursmith/vl/internal/git"
)

func TestDiffWrapHunkActionsUseSourceHunk(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%t", split), func(t *testing.T) {
			m := tabWorkspace(t, 0)
			t.Cleanup(m.Close)
			m.split = split
			m.Update(tea.WindowSizeMsg{Width: 110, Height: 14})
			const path = "wrap.txt"
			lines := make([]string, 32)
			for i := range lines {
				lines[i] = fmt.Sprintf("line %02d", i)
			}
			run := func(args ...string) string {
				t.Helper()
				out, err := m.repo.Run(t.Context(), args...)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			write := func() {
				t.Helper()
				if err := os.WriteFile(filepath.Join(m.repo.Root, path), []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write()
			run("add", "--", path)
			run("-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "--no-gpg-sign", "-m", "base")
			first := lines[6]
			lines[6] += strings.Repeat(" first edit", 20)
			lines[22] += strings.Repeat(" second edit", 32)
			write()
			change := gitservice.Change{Path: path, Worktree: 'M'}
			drain(t, m, m.requestDiff(diffTarget{path: path, change: &change}, func(ctx context.Context) (string, error) {
				return m.repo.Diff(ctx, change, false)
			}))
			m.setEditorWordWrap(true)
			index := slices.IndexFunc(m.diffRows, func(pair diff.Pair) bool {
				line := pair.Left
				if split {
					line = pair.Right
				}
				return pair.Hunk == 1 && strings.Contains(codeLine(line), "second edit")
			})
			if m.diffLayout.split != split || index < 0 || m.diffRowSegments(index, split) < 2 {
				t.Fatal("expected a wrapped added line in the second hunk")
			}
			top := m.diffScreenPaneRow(index, split) + 1
			m.viewport.SetYOffset(top)
			if m.viewport.YOffset() != top {
				t.Fatal("cannot scroll the continuation to the viewport top")
			}
			pane, _ := m.diffPane(split)
			x, y := m.mainX()+pane+m.diffGutter, m.contentRow()
			m.Update(tea.MouseMotionMsg{X: x, Y: y})
			buttons := m.hoveredDiffButtons()
			if !buttons.visible || buttons.hunk != 1 {
				t.Fatalf("hover over continuation targeted %+v", buttons)
			}
			for _, pos := range []diffButtonPosition{buttons.stage, buttons.discard} {
				row, _ := m.diffScreenAt(top + pos.y - m.contentRow())
				if pos.width == 0 || pos.y < y || pos.y >= m.bodyHeight() || row >= len(m.diffRows) || m.diffRowHunks[row] != 1 {
					t.Fatalf("hunk button falls outside the visible part of the hunk: %+v", pos)
				}
			}

			m.diffHunk = 0
			m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
			if m.diffHunk != 1 {
				t.Fatal("right-click on continuation selected the wrong hunk")
			}
			drain(t, m, chooseContextAction(t, m, "Stage Hunk"))
			lines[6] = first
			if got := run("show", ":"+path); got != strings.Join(lines, "\n")+"\n" {
				t.Fatal("staging the hunk from a wrapped row changed unrelated lines")
			}
		})
	}
}

func TestDiffReviewBlankAlignmentMatchesPartialStage(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	m.split = true
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 18})
	const path = "alignment.md"
	paragraph := strings.Repeat("新段落内容 ", 18) + "结束"
	before := "intro\n\nnext\n"
	after := "intro\n\n" + paragraph + "\n\nnext\n"
	run := func(args ...string) string {
		t.Helper()
		out, err := m.repo.Run(t.Context(), args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.repo.Root, path), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(before)
	run("add", "--", path)
	run("-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "--no-gpg-sign", "-m", "base")
	write(after)
	change := gitservice.Change{Path: path, Worktree: 'M'}
	raw := run("diff", "--", path)
	if !strings.Contains(raw, "\n \n+"+paragraph+"\n+\n") {
		t.Fatalf("fixture needs Git to report the trailing blank as added: %q", raw)
	}
	drain(t, m, m.requestDiff(diffTarget{path: path, change: &change}, func(ctx context.Context) (string, error) {
		return m.repo.Diff(ctx, change, false)
	}))
	m.setEditorWordWrap(true)
	blankRow := slices.IndexFunc(m.diffRows, func(pair diff.Pair) bool {
		return pair.Right != nil && pair.Right.New == 2 && pair.Right.Kind == diff.Added && pair.Left == nil
	})
	contextRow := slices.IndexFunc(m.diffRows, func(pair diff.Pair) bool {
		return pair.Left != nil && pair.Right != nil && pair.Left.Old == 2 && pair.Right.New == 4 && pair.Right.Kind == diff.Context
	})
	paragraphRow := blankRow + 1
	if !m.diffLayout.split || blankRow < 0 || contextRow < 0 || m.diffRowSegments(paragraphRow, true) < 2 {
		t.Fatal("expected the leading blank and wrapped paragraph to form the insertion")
	}
	paragraphScreen := m.diffScreenPaneRow(paragraphRow, true)
	contextScreen := m.diffScreenPaneRow(contextRow, true)
	if m.diffScreenPaneRow(blankRow, true) != paragraphScreen-1 || m.diffScreenPaneRow(contextRow, false) != contextScreen {
		t.Fatal("pane layout did not align the source blank after the insertion")
	}
	pane, _ := m.diffPane(true)
	x, y := m.mainX()+pane+m.diffGutter, m.contentRow()-m.viewport.YOffset()
	if !m.positionDiff(x, y+paragraphScreen, false) || !m.positionDiff(x, y+contextScreen, true) {
		t.Fatal("could not select the wrapped paragraph")
	}
	selected := m.selectedDiffChanges()
	if len(selected) != 1 || !selected[m.diffRows[paragraphRow].Right] {
		t.Fatal("paragraph selection includes other changed lines")
	}
	drain(t, m, m.stageDiffLines(false, "Stage Selected Ranges", func(line *diff.Line) bool { return selected[line] }))
	if got, want := run("show", ":"+path), "intro\n"+paragraph+"\n\nnext\n"; got != want {
		t.Fatalf("selected paragraph staged on the wrong side of the original blank: %q", got)
	}
	if got, err := os.ReadFile(filepath.Join(m.repo.Root, path)); err != nil || string(got) != after {
		t.Fatalf("staging changed the worktree: %q, %v", got, err)
	}
}

func TestDiffWrapContextFoldTracksScreenRows(t *testing.T) {
	m := reviewWorkspace(t, true)
	long := strings.Repeat("unchanged text ", 18)
	second := strings.Repeat("later text ", 72)
	m.patch = diff.Parse("@@ -3 +3 @@\n-old\n+" + long + "\n@@ -12 +12 @@\n-later old\n+" + second + "\n")
	base := strings.Repeat(long+"\n", 16)
	m.initContextFolds(base)
	m.renderDiff()
	m.setEditorWordWrap(true)
	fold := &m.contextFolds[1]
	if fold.Count == 0 || m.diffScreenRow(fold.start) <= fold.start {
		t.Fatal("expected the fold below wrapped content")
	}
	start := m.diffScreenRow(fold.start)
	m.viewport.SetYOffset(start)
	y := m.contentRow() + start - m.viewport.YOffset()
	cmd, handled := m.clickDiffFold(tea.MouseClickMsg{X: m.mainX() + 3, Y: y, Button: tea.MouseLeft})
	if !handled || fold.lines == nil {
		t.Fatal("click at the displayed fold row did not expand it")
	}
	drain(t, m, cmd)
	pane, _ := m.diffPane(true)
	x := m.mainX() + pane
	if m.diffFoldAt(x, y) != fold || m.diffFoldAt(x, y+1) != nil {
		t.Fatal("collapse gutter target must appear only on the first displayed line")
	}
	row := slices.IndexFunc(m.diffRows, func(pair diff.Pair) bool {
		return pair.Hunk == 1 && codeLine(pair.Right) == second
	})
	if row < 0 || m.diffRowSegments(row, true) < 2 {
		t.Fatal("second hunk is missing its wrapped addition")
	}
	next := m.diffRows[row].Right
	top := m.diffScreenPaneRow(row, true) + 1
	m.viewport.SetYOffset(top)
	if m.viewport.YOffset() != top {
		t.Fatal("cannot scroll the second hunk continuation to the viewport top")
	}
	drain(t, m, m.toggleDiffFold(fold, false))
	row, segment := m.diffScreenAt(m.viewport.YOffset())
	if fold.lines != nil || m.diffRows[row].Right != next || segment != 1 {
		t.Fatalf("collapsing context above the viewport moved to row %d, segment %d", row, segment)
	}
}
