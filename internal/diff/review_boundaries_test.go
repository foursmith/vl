package diff

import (
	"slices"
	"strings"
	"testing"
)

func TestParseForViewAlignsBlankLineAndPartialPatch(t *testing.T) {
	const raw = "@@ -6,3 +6,5 @@\n preceding\n \n+new paragraph\n+\n following\n"
	patch := ParseForView(raw)
	want := []Line{
		{Text: " preceding", Kind: Context, Old: 6, New: 6},
		{Text: "+", Kind: Added, New: 7},
		{Text: "+new paragraph", Kind: Added, New: 8},
		{Text: " ", Kind: Context, Old: 7, New: 9},
		{Text: " following", Kind: Context, Old: 8, New: 10},
	}
	if patch.Raw != raw || patch.Added != 2 || patch.Deleted != 0 || !slices.Equal(patch.Lines[1:], want) {
		t.Fatalf("review patch = %+v", patch)
	}
	for _, tt := range []struct {
		name, hunk string
		reverse    bool
	}{
		{"stage", "@@ -6,3 +6,4 @@\n preceding\n+new paragraph\n \n following\n", false},
		{"unstage", "@@ -6,5 +6,4 @@\n preceding\n \n-new paragraph\n \n following\n", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text, err := patch.StagingPatch("file.md", tt.reverse, func(line *Line) bool { return line == &patch.Lines[3] })
			if err != nil || !strings.HasSuffix(text, tt.hunk) {
				t.Fatalf("patch = %q, error = %v, want hunk %q", text, err, tt.hunk)
			}
		})
	}
}

func TestParseForViewBlankBoundaryCandidates(t *testing.T) {
	for _, tt := range []struct{ name, raw, want string }{
		{"deletion", "@@ -1,5 +1,3 @@\n intro\n \n-paragraph\n-\n next\n", "@@ -1,5 +1,3 @@\n intro\n-\n-paragraph\n \n next\n"},
		{"shallower following context", "@@ -1,3 +1,5 @@\n   intro\n+\n+paragraph\n \n next\n", "@@ -1,3 +1,5 @@\n   intro\n \n+paragraph\n+\n next\n"},
		{"different whitespace", "@@ -1,3 +1,5 @@\n intro\n \t\n+paragraph\n+\n next\n", ""},
		{"replacement", "@@ -1,4 +1,4 @@\n intro\n \n-deleted\n+paragraph\n \n next\n", ""},
		{"missing newline", "@@ -1,2 +1,4 @@\n intro\n \n+paragraph\n+\n\\ No newline at end of file\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := tt.want
			if raw == "" {
				raw = tt.raw
			}
			got, want := ParseForView(tt.raw), Parse(raw)
			if !slices.Equal(got.Lines, want.Lines) {
				t.Fatalf("review lines = %+v, want %+v", got.Lines, want.Lines)
			}
		})
	}
}
