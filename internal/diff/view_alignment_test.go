package diff

import (
	"slices"
	"strings"
	"testing"
)

func TestViewAlignmentMatchesReferenceRanges(t *testing.T) {
	// Expected groups were measured with Monaco 0.58.0's advanced line diff
	// and split-view alignment. Each example has unchanged context around it.
	longPrefix := strings.Repeat("item A repeated with offsets ", 12)
	sharedWords := strings.Repeat("keep content ", 6)
	replacedWords := strings.Repeat("整理 skip item 🚀 ", 6)
	for _, tt := range []struct {
		name, old, new string
		want           []ViewAlignmentRange
	}{
		{"unrelated replacement", "aaaaa\nbbbbb", "XXXXX\nYYYYY\nZZZZZ", []ViewAlignmentRange{{2, 3}}},
		{"replacement and leading insertion", "call(\"north\", commonToken)\ncall(\"south\", commonToken)",
			"logNewAction();\ncall(\"up\", commonToken)\ncall(\"down\", commonToken)", []ViewAlignmentRange{{0, 1}, {1, 2}, {2, 3}}},
		{"replacement and middle insertion", "call(\"north\", commonToken)\ncall(\"south\", commonToken)",
			"call(\"up\", commonToken)\nlogNewAction();\ncall(\"down\", commonToken)", []ViewAlignmentRange{{1, 2}, {2, 3}}},
		{"indented replacement with insertion and deletion", "    load(\"alpha\", keepMiddle(), 10)\n    return nil\n    closeStream(\"default\")",
			"    audit(\"new event\")\n    load(\"beta\", keepMiddle(), 20)\n    closeStream(\"fast\")", []ViewAlignmentRange{{0, 1}, {2, 2}, {3, 3}}},
		{"repeated prefixes", "    emit(\"alpha\", oldSettings);\n    emit(\"alpha\", oldCache);\n    emit(\"omega\", oldQueue);",
			"    emit(\"alpha\", newSettings);\n    emit(\"alpha\", extraCache);\n    emit(\"alpha\", newCache);\n    emit(\"omega\", newQueue);", []ViewAlignmentRange{{1, 1}, {2, 3}, {3, 4}}},
		{"long repeated text", longPrefix + "old suffix\ncall(\"south\", commonToken)",
			"insertBeforeNewText()\n" + longPrefix + "new suffix\ncall(\"down\", commonToken)", []ViewAlignmentRange{{0, 1}, {1, 2}, {2, 3}}},
		{"wide characters and emoji", "    emit(\"乒乓🦄\", commonToken)\n    emit(\"🧑🏾‍🔧\", commonToken)",
			"    emit(\"乒乓🎉\", commonToken)\n    跳过这行();\n    emit(\"🌻\", commonToken)", []ViewAlignmentRange{{1, 2}, {2, 3}}},
		{"short match between long edits",
			"\tconst category1 = \"" + sharedWords + "north\";\n\tconst category2 = \"" + replacedWords + "\";\n\tconst category3 = \"" + sharedWords + "north\";",
			"\tlet category1 = \"" + sharedWords + "south\";\n  console.log(\"新建\");\n\tlet category3 = \"" + sharedWords + "south\";", []ViewAlignmentRange{{2, 2}, {3, 3}}},
		{"split source line", "render(alpha, beta, gamma)", "render(alpha,\n       beta,\n       gamma)", []ViewAlignmentRange{{1, 3}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lines := func(text, prefix string) []*Line {
				var result []*Line
				for _, line := range strings.Split(text, "\n") {
					result = append(result, &Line{Text: prefix + line})
				}
				return result
			}
			got := newViewAligner().align(lines(tt.old, "-"), lines(tt.new, "+"))
			if !slices.Equal(got, tt.want) {
				t.Fatalf("range ends %v, want %v", got, tt.want)
			}
		})
	}
}

func TestViewAlignerHighlightsAfterLongInsertion(t *testing.T) {
	left := []*Line{{Text: `-load("old")`}}
	right := []*Line{{Text: "+" + strings.Repeat("x", 600)}, {Text: `+load("new")`}}
	v := newViewAligner()
	if got, want := v.align(left, right), []ViewAlignmentRange{{0, 1}, {1, 2}}; !slices.Equal(got, want) {
		t.Fatalf("range ends %v, want %v", got, want)
	}
	for line, want := range map[*Line]Range{
		left[0]: {6, 9}, right[0]: {0, 600}, right[1]: {6, 9},
	} {
		if got := v.Inline[line]; !slices.Equal(got, []Range{want}) {
			t.Fatalf("highlights for %q = %v, want %v", line.Text, got, want)
		}
	}
}

func TestViewAlignerSharesPatchBudget(t *testing.T) {
	left := []*Line{{Text: "-call(\"north\", commonToken)"}, {Text: "-call(\"south\", commonToken)"}}
	right := []*Line{{Text: "+logNewAction();"}, {Text: "+call(\"up\", commonToken)"}, {Text: "+call(\"down\", commonToken)"}}
	a, b := newViewSequence(left), newViewSequence(right)
	cost := len(a.text)*len(b.text) + len(a.text) + len(b.text)
	aligner := &viewAligner{remaining: cost}
	if got, want := aligner.align(left, right), []ViewAlignmentRange{{0, 1}, {1, 2}, {2, 3}}; !slices.Equal(got, want) {
		t.Fatalf("first block groups = %v, want %v", got, want)
	}
	if got, want := aligner.align(left, right), []ViewAlignmentRange{{2, 3}}; !slices.Equal(got, want) {
		t.Fatalf("groups after exhausting budget = %v, want %v", got, want)
	}
}
