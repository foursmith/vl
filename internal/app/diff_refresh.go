package app

import (
	"context"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"
	gitservice "github.com/foursmith/vl/internal/git"
)

func (d *diffState) tracksChanges() bool {
	return d != nil && d.read != nil && d.diffCommit == "" && d.diffPR.Number == 0
}

func (m *Model) invalidateDiffs() {
	for t := range m.allTabs {
		if t.diff.tracksChanges() {
			t.diff.diffStale = true
		}
	}
}

func (m *Model) invalidateWorktreeDiffs(path string) {
	for t := range m.allTabs {
		d := t.diff
		if !d.tracksChanges() || d.diffStaged {
			continue
		}
		file := filepath.Join(m.repo.Root, filepath.FromSlash(d.diffPath))
		if coversPath(path, file) || d.diffChange != nil && d.diffChange.Gitlink && coversPath(file, path) {
			d.diffStale = true
		}
		if d.diffOriginal != "" && coversPath(path, filepath.Join(m.repo.Root, filepath.FromSlash(d.diffOriginal))) {
			d.diffStale = true
		}
	}
}

func (m *Model) invalidateIndexDiffs(dir string) {
	repository := ""
	for path, state := range m.snapshot.RepositoryStates {
		if len(state.GitDirectories) > 0 && state.GitDirectories[0] == dir {
			repository = path
			break
		}
	}
	for t := range m.allTabs {
		if d := t.diff; d.tracksChanges() && d.diffRepository == repository {
			d.diffStale = true
		}
	}
}

func (m *Model) reconcileChangeDiffs(previous gitservice.Snapshot) {
	for t := range m.allTabs {
		d := t.diff
		if !d.tracksChanges() || d.diffChange == nil {
			continue
		}
		old := *d.diffChange
		change := old
		change.Index, change.Worktree = ' ', ' '
		if i := slices.IndexFunc(m.snapshot.Changes, func(c gitservice.Change) bool {
			return c.Path == d.diffPath && c.Repository == d.diffRepository
		}); i >= 0 {
			change = m.snapshot.Changes[i]
		}
		d.diffChange, d.diffOriginal = &change, change.Original
		if old.Index != change.Index || old.Original != change.Original || old.Gitlink != change.Gitlink ||
			!d.diffStaged && (old.Worktree != change.Worktree || old.GitlinkDirty != change.GitlinkDirty) {
			d.diffStale = true
		}
		if d.diffStaged {
			oldHead, head := previous.Head, m.snapshot.Head
			if d.diffRepository != "" {
				oldHead = previous.RepositoryStates[d.diffRepository].Head
				head = m.snapshot.RepositoryStates[d.diffRepository].Head
			}
			d.diffStale = d.diffStale || oldHead != head
		} else if change.Gitlink {
			d.diffStale = d.diffStale || previous.RepositoryStates[d.diffPath].Head != m.snapshot.RepositoryStates[d.diffPath].Head
		}
	}
}

func (m *Model) refreshActiveDiff() tea.Cmd {
	d := m.diffState
	if m.loading || m.busy || !d.tracksChanges() || !d.diffStale {
		return nil
	}
	if d.diffChange != nil {
		workspace, change, staged := m.repo, *d.diffChange, d.diffStaged
		d.read = func(ctx context.Context) (string, error) { return workspace.Diff(ctx, change, staged) }
	}
	return m.loadDiff(d, false)
}

func canFollowIndex(d *diffState) bool {
	return d.diffChange != nil && (d.diffStaged && d.diffChange.Unstaged() || !d.diffStaged && d.diffChange.Staged())
}

// Move tabs whose source side vanished, including tabs saved before they are revisited.
func (m *Model) reconcileIndexDiffTabs() {
	for g := range m.allGroups {
		for i := len(g.tabs) - 1; i >= 0; i-- {
			d := g.tabs[i].diff
			if d == nil || !d.followIndex || !canFollowIndex(d) {
				continue
			}
			c := d.diffChange
			if d.diffStaged && !c.Staged() || !d.diffStaged && !c.Unstaged() {
				m.followIndexDiff(g, i)
			}
		}
	}
}

func (m *Model) followIndexDiff(g *editorGroup, index int) {
	source := g.tabs[index]
	d := source.diff
	d.followIndex = false
	target := diffTarget{path: d.diffPath, repository: d.diffRepository, staged: !d.diffStaged}
	for i, t := range g.tabs {
		if t.diff == nil || !t.diff.matches(target) {
			continue
		}
		active := index == g.activeTab
		g.tabs[i].preview = t.preview && source.preview
		m.removeGroupTab(g, index)
		if active {
			if i > index {
				i--
			}
			if g == m.editorGroup {
				m.selectTab(i)
			} else {
				g.activeTab = i
			}
		}
		return
	}
	d.diffStaged = target.staged
	d.cancelLoad()
	d.diffStale = true
	m.setDiffImages(d, nil)
	d.clearContent()
}
