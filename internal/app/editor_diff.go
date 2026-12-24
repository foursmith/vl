package app

import (
	"context"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/diff"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
)

type editorDiffBase struct {
	text  string
	dirs  []string
	valid bool
}

type editorDiffRequest struct {
	doc  *editor.Document
	text string
	bom  bool
}

type editorDiffState struct {
	base      *editorDiffBase
	request   *editorDiffRequest
	cancel    context.CancelFunc
	marks     []byte
	marked    *editor.Document
	lineCount int
}

type editorDiffMsg struct {
	request *editorDiffRequest
	base    *editorDiffBase
	marks   []byte
}

func (state *editorDiffState) invalidate() {
	if state.cancel != nil {
		state.cancel()
	}
	state.base, state.request, state.cancel = nil, nil, nil
}

func (m *Model) invalidateEditorDiffs() {
	for t := range m.allTabs {
		t.editorDiff.invalidate()
	}
}

func (m *Model) scheduleEditorDiff() tea.Cmd {
	doc := m.document()
	if doc == nil || doc.ReadOnly || !m.editorOnly && (!coversPath(m.repo.Root, doc.Path) ||
		(m.snapshot.NoRepository && m.fileRepository(doc.Path) == "")) {
		return nil
	}
	state := &m.tabs[m.activeTab].editorDiff
	if state.base != nil && !state.base.valid {
		return nil
	}
	request := editorDiffRequest{doc: doc.Document, text: doc.Text, bom: doc.BOM}
	if state.request != nil && *state.request == request {
		return nil
	}
	// Each view of this buffer has the same Git marks. Let one request
	// finish, then share the immutable result with the other views.
	if m.grid != nil {
		for t := range m.allTabs {
			other := &t.editorDiff
			if other.request == nil || *other.request != request {
				continue
			}
			if state.cancel != nil {
				state.cancel()
			}
			if other.cancel == nil {
				*state = *other
			} else {
				state.request, state.cancel = nil, nil
			}
			return nil
		}
	}
	if state.cancel != nil {
		state.cancel()
	}
	base, path, standalone := state.base, doc.Path, m.editorOnly
	var delay time.Duration
	if state.request != nil {
		delay = 40 * time.Millisecond
	}
	ctx, cancel := context.WithCancel(m.ctx)
	state.request, state.cancel = &request, cancel
	return delayedMessage(ctx, delay, func(time.Time) tea.Msg {
		defer cancel()
		if base == nil {
			base = readEditorDiffBase(ctx, path, standalone)
		}
		result := editorDiffMsg{request: &request, base: base}
		if base.valid && ctx.Err() == nil && len(request.text) <= editor.MaxFileSize {
			text := request.text
			if request.bom {
				text = "\xef\xbb\xbf" + text
			}
			result.marks = diff.EditorMarks(base.text, text)
		}
		if ctx.Err() != nil {
			return nil
		}
		return result
	})
}

func readEditorDiffBase(ctx context.Context, path string, standalone bool) *editorDiffBase {
	base := new(editorDiffBase)
	repo, err := gitservice.Open(ctx, filepath.Dir(path))
	if err != nil || !repo.HasRepository() {
		return base
	}
	local, err := filepath.Rel(repo.Root, path)
	if err != nil || !filepath.IsLocal(local) {
		return base
	}
	base.text, base.valid = repo.EditorBaseText(ctx, filepath.ToSlash(local), editor.MaxFileSize)
	if standalone {
		base.dirs, _ = repo.MetadataDirectories(ctx)
	}
	return base
}

func (m *Model) finishEditorDiff(msg editorDiffMsg) {
	for t := range m.allTabs {
		state := &t.editorDiff
		if state.request != msg.request || t.doc == nil || t.doc.Document != msg.request.doc || t.doc.Text != msg.request.text || t.doc.BOM != msg.request.bom {
			continue
		}
		newBase := state.base != msg.base
		state.base, state.marks, state.cancel = msg.base, msg.marks, nil
		state.marked, state.lineCount = t.doc.Document, len(t.doc.Lines())
		if newBase && len(msg.base.dirs) > 0 {
			m.syncWatch()
		}
		return
	}
}

// Keep the previous markers while recomputing a line edit. If lines were
// inserted or removed, their coordinates are stale until the result arrives.
func (state *editorDiffState) mark(doc *editor.Document, line, lineCount int) byte {
	marks := state.marksFor(doc, lineCount)
	if line >= len(marks) {
		return 0
	}
	return marks[line]
}

func (state *editorDiffState) marksFor(doc *editor.Document, lineCount int) []byte {
	if state.marked != doc || state.lineCount != lineCount {
		return nil
	}
	return state.marks
}
