package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/config"
	gitservice "github.com/foursmith/vl/internal/git"
)

var sidebarSessionNames = [...]string{
	explorer:     "explorer",
	search:       "search",
	changes:      "changes",
	history:      "history",
	pullRequests: "pull-requests",
}

type restoredPullRequest struct {
	version string
	patches map[string]string
}

type restoreSessionMsg struct{}

// SetSession selects the sidebar before discovery and defers editor tab restoration.
func (m *Model) SetSession(session config.Session) {
	if m.editorOnly {
		return
	}
	for index, name := range sidebarSessionNames {
		if session.SidebarTab == name {
			m.section = section(index)
			break
		}
	}
	m.pendingSession = &session
}

func (m *Model) Session() config.Session {
	if m.editorOnly {
		return config.Session{EditorLayout: config.EditorLayout{Active: -1}}
	}
	sidebarTab := sidebarSessionNames[m.section]
	// Preserve editor tabs if startup was interrupted before discovery.
	if m.pendingSession != nil {
		session := *m.pendingSession
		session.SidebarTab = sidebarTab
		return session
	}
	return config.Session{EditorLayout: m.saveLayout(m.grid), SidebarTab: sidebarTab}
}

func (m *Model) saveLayout(n *editorGrid) config.EditorLayout {
	if n != nil && n.group == nil {
		first, second := m.saveLayout(n.first), m.saveLayout(n.second)
		return config.EditorLayout{First: &first, Second: &second, Down: n.down, Ratio: n.ratio}
	}
	g := m.editorGroup
	if n != nil {
		g = n.group
	}
	layout := config.EditorLayout{Active: g.activeTab, Focused: n != nil && g == m.editorGroup}
	for _, t := range g.tabs {
		saved := config.SessionTab{Kind: "file", Path: t.path(), Preview: t.preview}
		if m.sharedDocument(t.doc) {
			position := documentPosition(t)
			saved.Position = &position
		}
		if d := t.diff; d != nil {
			if d.diffPR.Number != 0 {
				saved.Kind = "pr-diff"
				saved.PullRequest = &config.SessionPullRequest{Number: d.diffPR.Number, URL: d.diffPR.URL, Version: d.diffPRVersion}
			} else {
				saved.Kind, saved.Repository, saved.Commit, saved.Staged = "diff", d.diffRepository, d.diffCommit, d.diffStaged
				saved.Original = d.diffOriginal
			}
		}
		layout.Tabs = append(layout.Tabs, saved)
	}
	return layout
}

func (m *Model) restoreSession() tea.Cmd {
	if m.pendingSession == nil {
		return nil
	}
	session := *m.pendingSession
	m.pendingSession = nil
	// Do not replace tabs opened while startup discovery was in progress.
	if len(m.tabs) != 0 {
		return nil
	}
	var commands []tea.Cmd
	var focused *editorGroup
	readers := make(sessionPRReaders)
	var restore func(*editorGrid, *config.EditorLayout)
	restore = func(n *editorGrid, layout *config.EditorLayout) {
		if layout.First != nil && layout.Second != nil {
			// Attach both groups before opening files so repeated paths share a document.
			n.first = &editorGrid{group: n.group}
			n.second = &editorGrid{group: &editorGroup{activeTab: -1}}
			n.group, n.down, n.ratio = nil, layout.Down, layout.Ratio
			restore(n.first, layout.First)
			restore(n.second, layout.Second)
			return
		}
		g := n.group
		for i, saved := range layout.Tabs {
			index, cmd := m.restoreTab(g, saved, readers)
			if index < 0 {
				continue
			}
			if cmd != nil {
				commands = append(commands, cmd)
			}
			if g.activeTab < 0 || i <= layout.Active {
				g.activeTab = index
			}
			t := &g.tabs[index]
			t.preview = saved.Preview
			if t.positionBaseline == nil {
				t.capturePosition()
			}
			if t.doc != nil && saved.Position != nil {
				t.applyPosition(*saved.Position)
			}
			if t.image != nil {
				m.trimImageTabs()
			}
		}
		if g.activeTab >= 0 && (focused == nil || layout.Focused) {
			focused = g
		}
	}
	m.grid = &editorGrid{group: m.editorGroup}
	restore(m.grid, &session.EditorLayout)
	if focused != nil {
		m.editorGroup = focused
	}
	m.pruneGroups()
	if t := m.activeEditorTab(); t != nil {
		if t.preview && m.sidebarVisible {
			m.sidebar = true
			m.selectTab(m.activeTab)
		} else {
			m.activateTab(m.activeTab)
		}
	}
	if m.section == search {
		m.focusSearch(m.search.focus)
	}
	return tea.Batch(commands...)
}

type sessionPRReaders map[config.SessionPullRequest]func() (restoredPullRequest, error)

func (m *Model) restoreTab(group *editorGroup, saved config.SessionTab, prReaders sessionPRReaders) (int, tea.Cmd) {
	if saved.Path == "" {
		return -1, nil
	}
	switch saved.Kind {
	case "file":
		return m.openFileTab(saved.Path, false, group), nil
	case "diff":
		// Deleted files still have valid diffs; only the owning repository must exist.
		if !m.repo.DiscoveryPending() && !m.gitUnavailable && m.repo.DiscoveryError() == nil {
			if _, err := os.Stat(filepath.Join(m.repo.Root, saved.Repository)); err != nil {
				return -1, nil
			}
		}
		c := gitservice.Change{Path: saved.Path, Repository: saved.Repository, Original: saved.Original, Index: ' ', Worktree: ' '}
		target := diffTarget{path: c.Path, repository: c.Repository, commit: saved.Commit, staged: saved.Staged}
		index, d := m.prepareDiffTab(group, target)
		d.diffOriginal = saved.Original
		return index, m.loadAfterRepositoryDiscovery(d, func() tea.Cmd {
			if saved.Commit != "" {
				repo := m.repo
				d.read = func(ctx context.Context) (string, error) { return repo.CommitFileDiff(ctx, saved.Commit, c) }
				return m.loadDiff(d, true)
			}
			if m.loading {
				// Reserve the tab's place without guessing the current Git status.
				d.waitingForSnapshot, d.diffLoading = true, true
				return nil
			}
			return m.loadRestoredWorktreeDiff(d)
		})
	case "pr-diff":
		if saved.PullRequest == nil || saved.PullRequest.Number <= 0 || saved.PullRequest.URL == "" {
			return -1, nil
		}
		source := *saved.PullRequest
		target := diffTarget{path: saved.Path, pr: gitservice.PullRequest{Number: source.Number, URL: source.URL}, prVersion: source.Version}
		index, tab := m.prepareDiffTab(group, target)
		return index, m.loadAfterRepositoryDiscovery(tab, func() tea.Cmd {
			// All tabs for this PR share one read of the workspace's cache.
			read := prReaders[source]
			if read == nil {
				read = restoredPullRequestReader(m.ctx, m.repo, source)
				prReaders[source] = read
			}
			return m.loadVersionedDiff(tab, true, func(ctx context.Context) (string, string, error) {
				if err := ctx.Err(); err != nil {
					return "", "", err
				}
				data, err := read()
				if err != nil {
					return "", "", err
				}
				return strings.Clone(data.patches[saved.Path]), data.version, nil
			})
		})
	default:
		return -1, nil
	}
}

func restoredPullRequestReader(ctx context.Context, repo *gitservice.Repository, source config.SessionPullRequest) func() (restoredPullRequest, error) {
	return sync.OnceValues(func() (restoredPullRequest, error) {
		files, version, err := readPullRequestFiles(ctx, repo, source.URL, source.Version)
		if err != nil {
			return restoredPullRequest{}, err
		}
		patches := make(map[string]string, len(files))
		for _, file := range files {
			patches[file.Path] = file.Raw
		}
		return restoredPullRequest{version: version, patches: patches}, nil
	})
}

func (m *Model) loadAfterRepositoryDiscovery(d *diffState, load func() tea.Cmd) tea.Cmd {
	if m.repo.DiscoveryPending() {
		d.diffLoading = true
		d.afterDiscovery = load
		return nil
	}
	if m.repo.DiscoveryError() != nil || m.gitUnavailable && d.diffPR.Number == 0 {
		return nil
	}
	return load()
}

func (m *Model) loadDeferredGitTabs() tea.Cmd {
	var commands []tea.Cmd
	for tab := range m.allTabs {
		d := tab.diff
		if d == nil || d.afterDiscovery == nil {
			continue
		}
		load := d.afterDiscovery
		d.afterDiscovery = nil
		d.diffLoading = false
		commands = append(commands, m.loadAfterRepositoryDiscovery(d, load))
	}
	return tea.Batch(commands...)
}

func (m *Model) loadRestoredWorktreeDiff(d *diffState) tea.Cmd {
	change := gitservice.Change{Path: d.diffPath, Repository: d.diffRepository, Original: d.diffOriginal, Index: ' ', Worktree: ' '}
	for _, current := range m.snapshot.Changes {
		if current.Path == change.Path && current.Repository == change.Repository {
			change = current
			break
		}
	}
	d.diffChange, d.diffOriginal = &change, change.Original
	d.waitingForSnapshot = false
	repo, staged := m.repo, d.diffStaged
	d.read = func(ctx context.Context) (string, error) { return repo.Diff(ctx, change, staged) }
	return m.loadDiff(d, true)
}
