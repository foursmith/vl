package git

import (
	"bytes"
	"context"
	"strings"
	"unicode/utf8"
)

// EditorBaseText reads the current commit’s copy of an editable path. New,
// ignored, and conflicted paths have no baseline.
func (r *Repository) EditorBaseText(ctx context.Context, path string, maxBytes int) (string, bool) {
	raw, err := r.Run(ctx, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", path)
	if err != nil {
		return "", false
	}
	if raw == "" {
		ignored, err := r.ignored(ctx, []string{path})
		if err != nil || ignored[path] {
			return "", false
		}
	} else {
		record, rest, _ := strings.Cut(raw, "\x00")
		meta, _, _ := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if rest != "" || len(fields) != 3 || fields[2] != "0" ||
			(fields[0] != "100644" && fields[0] != "100755") || !validObjectID(fields[1]) {
			return "", false
		}
	}
	data, err := r.Blob(ctx, "HEAD:"+path, maxBytes)
	if err != nil || data == nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	// The editor buffer always uses LF, including when the checkout uses CRLF.
	return strings.ReplaceAll(string(data), "\r\n", "\n"), true
}
