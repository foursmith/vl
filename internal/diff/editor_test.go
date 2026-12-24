package diff

import (
	"strings"
	"testing"
)

func TestEditorMarks(t *testing.T) {
	for _, tt := range []struct {
		name, base, text, want string
	}{
		{"unchanged", "a\n", "a\n", ""},
		{"empty file", "", "\n", "+"},
		{"delete everything", "a\nb\n", "", "-"},
		{"first and last deleted", "a\nb\nc\nd\n", "b\nc\n", "--"},
		{"no final newline", "a\nb\n", "a\nb", " ~"},
		{"add final newline", "a\nb", "a\nb\n", " ~"},
		{"extra blank line", "a\n", "a\n\n", " +"},
		{"replace and insert", "a\nb\nc\n", "A\nB\ninsert\nc\n", "~~+ "},
		{"replace and delete", "a\nb\nc\n", "A\nc\n", "~ "},
		{"separate edits", "a\nb\nc\nd\n", "A\nb\nd\ne\n", "~ -+"},
		{"repeated lines", "a\nx\nx\nb\n", "a\nx\n新\nx\nb\n", "  +  "},
		{"BOM", "a\nb\n", "\ufeffa\nb\n", "~ "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.ReplaceAll(string(EditorMarks(tt.base, tt.text)), "\x00", " ")
			if got != tt.want {
				t.Fatalf("marks = %q, want %q", got, tt.want)
			}
		})
	}
}
