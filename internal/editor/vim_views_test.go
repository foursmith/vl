package editor

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestVimViewsVisualAnchor(t *testing.T) {
	a, b := sharedViews("abc\nabc\nxyz")
	b.SetPosition(1, 1)
	v := &Vim{}
	vimKeys(b, v, "v", "l")
	a.Insert("abc\n")
	vimKeys(b, v, "j")
	if got := b.SelectedText(); got != "bc\nxyz" {
		t.Fatalf("extended selection after sibling insert = %q", got)
	}
	a.Undo()
	vimKeys(b, v, "o")
	if row, col := b.Position(); row != 1 || col != 1 || b.SelectedText() != "bc\nxyz" {
		t.Fatalf("swapped selection after undo = %q at %d:%d", b.SelectedText(), row, col)
	}
}

func TestVimViewsMultiRangeEdits(t *testing.T) {
	// The marker tracks the other view's cursor through the edit and its history.
	for _, tc := range []struct {
		name, before, after string
		keys                []string
	}{
		{"join", "猫\n  二|三\n\t四", "猫 二|三 四", []string{"3", "J"}},
		{"indent", "a\nb|c\nd", "\ta\n\tb|c\n\td", []string{"V", "2", "j", ">"}},
		{"uncomment", "// /|/ one", "/|/ one", []string{"g", "c", "c"}},
		{"block comment", "a\nb|c\nd", "/* a\nb|c\nd */", []string{"3", "g", "c", "c"}},
		{"surround", "a|bc", "(a|bc)", []string{"y", "s", "s", "("}},
		{"empty surround", "\n|abc", "()\n|abc", []string{"V", "S", "("}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right, _ := strings.Cut(tc.before, "|")
			a, b := sharedViews(left + right)
			a.Path = "test.go"
			b.Cursor = utf8.RuneCountInString(left)
			check := func(want string) {
				t.Helper()
				i := b.ByteOffset(b.Cursor)
				if got := b.Text[:i] + "|" + b.Text[i:]; got != want {
					t.Fatalf("sibling view = %q, want %q", got, want)
				}
			}
			vimKeys(a, &Vim{}, tc.keys...)
			check(tc.after)
			a.Undo()
			check(tc.before)
			a.Redo()
			check(tc.after)
		})
	}
}
