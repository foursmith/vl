package app

import (
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/diff"
)

const maxContextSelection = 16 << 10

type publishContextMsg struct{}

func (r *Runtime) SetContextShare(share *config.ContextShare) {
	r.contextShare = share
}

func (r *Runtime) updateSharedContext(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.MouseReleaseMsg:
		r.contextActivity = time.Now().UnixNano()
	case tea.MouseMotionMsg:
		if r.current.hoverOnly {
			return nil
		}
		r.contextActivity = time.Now().UnixNano()
	}
	if r.contextQueued {
		return nil
	}
	r.contextQueued = true
	return delayedMessage(r.current.ctx, 30*time.Millisecond, func(time.Time) tea.Msg { return publishContextMsg{} })
}

func (r *Runtime) publishContext() {
	r.contextQueued = false
	r.contextShare.Publish(r.current.sharedContext(), r.contextActivity)
}

func (m *Model) sharedContext() config.SharedContext {
	root := m.repo.WorkspaceRoot()
	result := config.SharedContext{Workspace: root, Tabs: make([]config.ContextTab, 0, len(m.tabs))}
	active := m.activeEditorTab()
	for tab := range m.allTabs {
		path, kind := tab.path(), "file"
		switch {
		case tab.diff != nil:
			path, kind = filepath.Join(m.repo.Root, path), "diff"
		case tab.image != nil:
			kind = "image"
		}
		item := config.ContextTab{Kind: kind, Path: contextPath(root, path)}
		result.Tabs = append(result.Tabs, item)
		if tab != active {
			continue
		}
		view := &config.ContextView{ContextTab: item}
		result.Active = view
		switch {
		case tab.doc != nil:
			doc := tab.doc
			unsaved := doc.Dirty() || doc.NewFile()
			view.Unsaved = &unsaved
			cursor := contextPosition(documentPoint(doc, doc.Cursor))
			view.Cursor = &cursor
			if start, end := doc.Selection(); start != end {
				text := doc.Text[doc.ByteOffset(start):doc.ByteOffset(end)]
				bounded, truncated := boundContextText(text, maxContextSelection)
				view.Selection = &config.ContextSelection{
					Start: contextPosition(documentPoint(doc, start)), End: contextPosition(documentPoint(doc, end)),
					Text: strings.Clone(bounded), Truncated: truncated,
				}
			}
		case tab.diff != nil:
			m.describeDiffContext(view, root)
		}
	}
	return result
}

func contextPath(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
		path = rel
	}
	return filepath.ToSlash(path)
}

func contextPosition(p textPoint) config.ContextPosition {
	return config.ContextPosition{Line: p.row + 1, Column: p.col + 1}
}

func (m *Model) describeDiffContext(view *config.ContextView, root string) {
	metadata := &config.ContextDiff{
		Source: "worktree", Repository: contextPath(root, filepath.Join(m.repo.Root, m.diffRepository)),
		Commit: m.diffCommit, PullRequest: m.diffPR.URL,
	}
	switch {
	case m.diffPR.Number > 0:
		metadata.Source = "pull-request"
	case m.diffCommit != "":
		metadata.Source = "commit"
	case m.diffStaged:
		metadata.Source = "staged"
	}
	if m.diffOriginal != "" {
		metadata.OriginalPath = contextPath(root, filepath.Join(m.repo.Root, m.diffOriginal))
	}
	view.Diff = metadata
	view.Selection = m.sharedDiffSelection()
	if m.review != nil && len(m.reviewRows) > 0 {
		row, col := m.review.Position()
		if line := m.selectionLine(m.reviewRows[min(row, len(m.reviewRows)-1)], m.diffLayout.split); line != nil {
			cursor := m.diffContextPosition(line, col, m.diffLayout.split)
			view.Cursor = &cursor
		}
	}
}

func (m *Model) sharedDiffSelection() *config.ContextSelection {
	selected := m.diffSelection
	if !selected.active || selected.anchor == selected.cursor {
		return nil
	}
	var selection *config.ContextSelection
	var text strings.Builder
	_, end := selected.bounds()
	last := m.selectionLine(end.row, selected.right)
	for line, columns := range m.selectedDiffLines {
		if selection == nil {
			selection = &config.ContextSelection{Start: m.diffContextPosition(line, columns.start, selected.right)}
		} else if !selection.Truncated {
			selection.Truncated = text.Len() == maxContextSelection
			if !selection.Truncated {
				text.WriteByte('\n')
			}
		}
		if line == last && columns.end == 0 && selection.End.Line > 0 {
			// A linewise selection can end at the start of the next painted
			// row, which may belong to the other side of a unified diff.
			selection.End.Line++
			selection.End.Column = 1
		} else {
			selection.End = m.diffContextPosition(line, columns.end, selected.right)
		}
		if !selection.Truncated {
			bounded, truncated := boundContextText(columns.text(line), maxContextSelection-text.Len())
			text.WriteString(bounded)
			selection.Truncated = truncated
		}
	}
	if selection != nil {
		selection.Text = text.String()
	}
	return selection
}

func (m *Model) diffContextPosition(line *diff.Line, column int, right bool) config.ContextPosition {
	if line.New == 0 || m.diffLayout.split && !right && line.Old > 0 {
		return config.ContextPosition{Line: line.Old, Column: column + 1, Side: "base"}
	}
	return config.ContextPosition{Line: line.New, Column: column + 1, Side: "target"}
}

func boundContextText(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit], true
}
