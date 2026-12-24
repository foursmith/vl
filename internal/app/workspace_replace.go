package app

import (
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
)

func (s *searchState) canReplaceAll() bool {
	return !s.loading && s.err == "" && s.result.Count > 0 && len(s.result.Files) > 0
}

func (m *Model) confirmReplaceAllSearchResults() tea.Cmd {
	s := &m.search
	if !s.canReplaceAll() {
		return nil
	}
	seq := s.seq
	title := m.tr("Replace %d matches in %d files and save the changes?", s.result.Count, len(s.result.Files))
	cmd := m.ask(title, m.tr("Replace All"), func() tea.Cmd {
		if m.search.seq != seq {
			m.notice = searchText("Search result changed; search again before replacing")
			return nil
		}
		return m.replaceAllSearchResults()
	})
	m.confirmationButton = 1
	return cmd
}

// Validate all targets before writing.
func (m *Model) replaceAllSearchResults() tea.Cmd {
	s := &m.search
	if !s.canReplaceAll() {
		return nil
	}
	if m.busy {
		m.notice = searchText("Wait for the current Git operation before replacing")
		return nil
	}
	if s.result.Unreadable > 0 {
		m.notice = searchText("Search is incomplete; resolve unreadable files before bulk replacement")
		return nil
	}
	matcher, err := s.options.Compile()
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	type edit struct {
		doc     *editor.View
		changes []editor.TextEdit
	}
	open := make(map[string]*editor.View)
	for t := range m.allTabs {
		if t.doc != nil && (open[t.doc.Path] == nil || t == m.activeEditorTab()) {
			open[t.doc.Path] = t.doc
		}
	}
	replacement := s.replacement.Value()
	edits := make([]edit, 0, len(s.result.Files))
	for _, f := range s.result.Files {
		d := open[f.Path]
		if real, err := filepath.EvalSymlinks(f.Path); err != nil || real != f.Path {
			m.notice = searchText("Search file path changed; search again")
			return m.runSearch()
		}
		if d == nil {
			var err error
			d, err = editor.Open(f.Path)
			if err != nil {
				m.notice = err.Error()
				return nil
			}
		}
		targets, current := f.ResolveMatches(d.Text)
		if !current {
			m.notice = searchText("Search result changed; search again before replacing")
			return m.runSearch()
		}
		matches := matcher.Find(d.Text, replacement)
		retained := matches[:0]
		for _, match := range matches {
			next := len(retained)
			if next < len(targets) && match.Start == targets[next].Start && match.End == targets[next].End {
				retained = append(retained, match)
			}
		}
		if len(retained) != len(targets) {
			return m.runSearch()
		}
		changes := replacementEdits(retained)
		nextText := d.WorkspaceText(changes)
		if nextText == d.Text {
			continue
		}
		if d.EncodedSize(nextText) > editor.MaxFileSize {
			m.notice = searchText("Replacement exceeds editor file size limit")
			return nil
		}

		edits = append(edits, edit{d, changes})
	}
	saved := make(map[*editor.Document]bool)
	var lastError string
	var count, savedFiles, failedFiles int
	for _, e := range edits {
		if err := e.doc.SaveWorkspaceEdit(e.changes); err != nil {
			path, relErr := filepath.Rel(m.repo.WorkspaceRoot(), e.doc.Path)
			if relErr != nil {
				path = e.doc.Path
			}
			lastError = searchText("Could not replace in %s: %s", path, err.Error())
			failedFiles++
			continue
		}
		savedFiles++
		count += len(e.changes)
		saved[e.doc.Document] = true
	}
	for t := range m.allTabs {
		if t.doc == nil || !saved[t.doc.Document] {
			continue
		}
		t.reloadSeq++
		t.diskNotice, t.reloadWhenClean = "", false
		if t == m.activeEditorTab() {
			if !m.vimDisabled {
				t.vim.Reset(t.doc)
			}
			m.syncEditorRows(t)
			m.clampEditorScroll(t)
		} else {
			t.vim.CancelPending()
		}
	}
	summary := searchText("Replaced %d matches; saved %d files", count, savedFiles)
	if failedFiles > 0 {
		m.notice = summary + searchText("; %d files failed (%s)", failedFiles, lastError)
	} else {
		m.showStatusFeedback(summary)
	}
	if savedFiles > 0 {
		return tea.Batch(m.refresh(), m.runSearch())
	}
	return m.runSearch()
}
