package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/diff"
	gitservice "github.com/foursmith/vl/internal/git"
	fzf "github.com/junegunn/fzf/src/algo"
	"github.com/junegunn/fzf/src/util"
)

func init() {
	fzf.Init("default")
}

type action struct {
	id, label, key string
	disabled       string
	run            func() tea.Cmd
}

func (m *Model) actions() []action {
	editorActions := m.editorActions()
	if m.editorOnly {
		return editorActions
	}
	target := m.selectedRepository()
	statusTarget := m.statusRepository()
	sync, publish, openGitHub := m.syncRepository, m.publishBranch, m.openGitHub
	if m.snapshot.NoRepository {
		if !m.sidebar || target == "" {
			target = statusTarget
		}
		statusTarget = target
		sync = func() tea.Cmd { return m.syncRepositoryAt(target) }
		publish = func() tea.Cmd { return m.publishBranchInRepository(target) }
		openGitHub = func() tea.Cmd { return m.openGitHubAt(target) }
	}
	suffix := " · " + m.repositoryName(target)
	stageTarget := target
	if !m.sidebar && m.diffOpen && m.diffChange != nil {
		stageTarget = m.diffRepository
	}
	stageSuffix := " · " + m.repositoryName(stageTarget)
	var remoteTarget, branchTarget, stageAllKey, unstageAllKey, commitKey, stashKey, fetchKey, pullKey, pushKey string
	if m.snapshot.NoRepository {
		remoteTarget, branchTarget = target, target
	}
	if m.section == changes {
		remoteTarget = target
		if m.sidebar {
			if m.stageScopeUnstages(m.current()) {
				unstageAllKey = gitKeys.StageScope.Help().Key
			} else {
				stageAllKey = gitKeys.StageScope.Help().Key
			}
			commitKey = gitKeys.Commit.Help().Key
			stashKey = gitKeys.Stash.Help().Key
			fetchKey, pullKey, pushKey = gitKeys.Fetch.Help().Key, gitKeys.Pull.Help().Key, gitKeys.Push.Help().Key
		}
	}
	tabReason := ""
	if m.activeTab < 0 {
		tabReason = m.tr("No active tab")
	}
	githubReason := ""
	if m.repositoryState(statusTarget).GitHubURL == "" {
		githubReason = m.tr("No GitHub remote found")
	}
	historyPath := m.fileHistoryPath()
	fileHistory := m.fileHistoryAction(historyPath)
	fileHistory.label = m.tr("Git: %s", fileHistory.label)
	if historyPath == "" {
		fileHistory.disabled = m.tr("Select a file in the workspace")
	} else if m.gitUnavailable {
		fileHistory.disabled = m.tr("Git is not available")
	}
	var renameReason string
	if m.selectedEntryPath() == "" {
		renameReason = m.tr("Select a file or folder in Explorer")
	}
	actions := []action{
		m.commandAction(commandRecent, "Workbench: Open Recent Workspace…", "", ""),
		{"editor.keepTabOpen", m.tr("Editor: Keep Tab Open"), "", tabReason, m.keepTab},
		m.commandAction(commandCloseAll, "Editor: Close All Tabs", "", ""),

		m.commandAction(commandNewFile, "File: New File…", "", ""),
		{"file.newFolder", m.tr("File: New Folder…"), "", "", func() tea.Cmd { return m.newEntry(true) }},
		m.commandAction(commandRenameEntry, "File: Rename…", renameReason, ""),
		m.commandAction(commandSearch, "Search: Find in Files", "", ""),
		{"search.replaceInFiles", m.tr("Search: Replace in Files"), "", "", m.openReplace},

		m.commandAction(commandExplorer, "View: Show Explorer", "", ""),
		m.commandAction(commandChanges, "View: Show Changes", "", ""),
		m.commandAction(commandHistory, "View: Show Commit History", "", ""),
		m.commandAction(commandPullRequests, "View: Show Pull Requests", "", ""),
		m.commandAction(commandDiffLayout, "View: Toggle Inline Diff", "", ""),

		m.commandAction(commandSidebar, "Appearance: Toggle Sidebar Visibility", "", ""),
		{"appearance.toggleSidebarPosition", m.tr("Appearance: Toggle Sidebar Position"), "", "", func() tea.Cmd {
			m.SetSidebarLayout(m.sidebarWidth, !m.sidebarRight)
			return m.savePreferences()
		}},
		{"appearance.resetSidebarWidth", m.tr("Appearance: Reset Sidebar Width"), "", "", func() tea.Cmd {
			m.SetSidebarLayout(0, m.sidebarRight)
			return m.savePreferences()
		}},

		fileHistory,
		{"git.stageAll", m.tr("Git: Stage All Changes") + stageSuffix, stageAllKey, m.repositoryStageReason(stageTarget, false), func() tea.Cmd { return m.stageRepository(stageTarget, false) }},
		{"git.unstageAll", m.tr("Git: Unstage All Changes") + stageSuffix, unstageAllKey, m.repositoryStageReason(stageTarget, true), func() tea.Cmd { return m.stageRepository(stageTarget, true) }},
		{"git.commit", m.tr("Git: Commit Staged Changes…") + suffix, commitKey, m.commitDisabled(target), func() tea.Cmd { return m.commitInRepository(target) }},
		{"git.fetch", m.tr("Git: Fetch"), fetchKey, "", func() tea.Cmd { return m.fetch(remoteTarget) }},
		{"git.pull", m.tr("Git: Pull (Fast-Forward Only)"), pullKey, "", func() tea.Cmd { return m.pull(remoteTarget) }},
		{"git.push", m.tr("Git: Push"), pushKey, "", func() tea.Cmd { return m.push(remoteTarget) }},
		{"git.createBranch", m.tr("Git: Create Branch…"), "", "", func() tea.Cmd {
			return m.promptCreateBranch(branchTarget, gitservice.Ref{})
		}},
		{"git.checkout", m.tr("Git: Check Out Branch or Tag…"), "", "", func() tea.Cmd { return m.openBranchPicker(branchTarget, "") }},
		{"git.sync", m.tr("Git: Sync"), "", "", sync},
		{"git.publishBranch", m.tr("Git: Publish Branch"), "", "", publish},
		{"git.openOnGitHub", m.tr("Git: Open Repository on GitHub"), "", githubReason, openGitHub},
		{"git.stash", m.tr("Git: Stash Changes (Include Untracked)…"), stashKey, "", func() tea.Cmd { return m.stash(target) }},
		{"git.manageStashes", m.tr("Git: Manage Stashes…") + suffix, "", "", func() tea.Cmd { return m.openStashes(target) }},
		{"git.stashWithOptions", m.tr("Git: Stash with Options…") + suffix, "", "", func() tea.Cmd { return m.openStashModes(target) }},
	}
	if m.snapshot.NoRepository && target == "" {
		reason := m.tr("This folder is not a Git repository")
		if m.gitUnavailable {
			reason = m.tr("Git is not available")
		} else if m.repo.DiscoveryPending() {
			reason = m.tr("Loading repository…")
		}
		for i := range actions {
			if strings.HasPrefix(actions[i].id, "git.") {
				actions[i].disabled = reason
			}
		}
	}
	if m.canInitializeRepository() {
		actions = append(actions, action{id: "git.init", label: m.tr("Git: Initialize Repository"), run: m.initializeRepository})
	}
	return append(editorActions, actions...)
}

func (m *Model) canInitializeRepository() bool {
	return !m.editorOnly && m.snapshot.NoRepository && !m.gitUnavailable &&
		!m.repo.DiscoveryPending() && m.repo.DiscoveryError() == nil
}

func (m *Model) initializeRepository() tea.Cmd {
	if !m.canInitializeRepository() {
		return nil
	}
	if m.repo.HasRepository() {
		return m.refresh()
	}
	return m.startOperation("Initialize repository", func() (string, error) {
		return m.repo.Initialize(m.ctx)
	})
}

func (m *Model) LastCommand() string      { return m.lastCommand }
func (m *Model) SetLastCommand(id string) { m.lastCommand = canonicalCommandID(id) }

func (m *Model) commandActions() []action {
	actions := m.actions()
	slices.SortFunc(actions, func(a, b action) int {
		if (a.id == m.lastCommand) != (b.id == m.lastCommand) {
			if a.id == m.lastCommand {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.label), strings.ToLower(b.label))
	})
	return actions
}

func (m *Model) openPalette() tea.Cmd { return m.openQuickPicker(">") }

// Cache filtering across passive mouse motion and repeated reads in one event.
// Other events clear the cache before they can change action labels or targets.
type pickerFilterCache struct {
	valid        bool
	modal, query string
	palette      *action
	count        int
	rows         []action
	position     quickPosition
}

func (m *Model) filteredActions() []action {
	var first *action
	if len(m.palette) > 0 {
		first = &m.palette[0]
	}
	cache := &m.pickerFilter
	if cache.valid && cache.modal == m.modal && cache.query == m.input.Value() && cache.palette == first && cache.count == len(m.palette) {
		return cache.rows
	}
	*cache = pickerFilterCache{valid: true, modal: m.modal, query: m.input.Value(), palette: first, count: len(m.palette)}
	cache.rows = m.filterActions()
	return cache.rows
}

func (m *Model) filterCommands(query string) []action {
	if query == "" {
		return m.palette
	}
	if strings.ContainsRune("+-0123456789", rune(query[0])) {
		return []action{m.quickLineAction(query)}
	}

	query = m.paletteQuery(query)
	type candidate struct {
		index       int
		label, name string
	}
	pending := make([]candidate, 0, len(m.palette))
	var exact, completions, prefixes, labels, ids []action
	for i, a := range m.palette {
		aliases := m.aliasesForCommand(commandID(a.id))
		label, _, _ := strings.Cut(a.label, " · ")
		label = strings.ToLower(label)
		name := label
		if i := strings.IndexAny(label, ":："); i >= 0 {
			name = strings.TrimLeft(label[i:], ":： ")
		}
		alias := slices.Contains(aliases, query)
		switch {
		case alias || strings.EqualFold(query, a.id) || query == label || query == name:
			if alias && a.id == string(commandClose) {
				a = m.vimQuitAction(a.label, query == "q!")
			}
			exact = append(exact, a)
		case slices.ContainsFunc(aliases, func(alias string) bool { return strings.HasPrefix(alias, query) }):
			completions = append(completions, a)
		case strings.HasPrefix(label, query) || strings.HasPrefix(name, query):
			prefixes = append(prefixes, a)
		case strings.Contains(label, query):
			labels = append(labels, a)
		default:
			pending = append(pending, candidate{i, label, name})
		}
	}

	// Exact commands and aliases only need direct matches and completions.
	var pattern []rune
	if len(exact) == 0 {
		pattern = []rune(strings.Join(strings.Fields(query), ""))
	}
	fuzzy := func(text string, positions bool) fzf.Result {
		input := util.ToChars([]byte(text))
		hit, _ := fzf.FuzzyMatchV2(false, false, true, &input, pattern, positions, nil)
		return hit
	}
	type match struct{ index, score int }
	var starts, others []match
	for _, c := range pending {
		if len(pattern) > 0 {
			// Only the action name needs the best match's start position.
			hit := fuzzy(c.name, true)
			if hit.Start == 0 {
				starts = append(starts, match{c.index, hit.Score})
				continue
			}
			if hit.Start < 0 && c.name != c.label {
				hit = fuzzy(c.label, false)
			}
			if hit.Start >= 0 {
				others = append(others, match{c.index, hit.Score})
				continue
			}
		}
		a := m.palette[c.index]
		if strings.Contains(strings.ToLower(a.id), query) {
			ids = append(ids, a)
		}
	}
	for _, group := range [][]match{starts, others} {
		slices.SortStableFunc(group, func(a, b match) int { return b.score - a.score })
		for _, hit := range group {
			labels = append(labels, m.palette[hit.index])
		}
	}
	return slices.Concat(exact, completions, prefixes, labels, ids)
}

func (m *Model) filterActions() []action {
	if m.modal == "githubPublish" {
		return m.githubPublishActions()
	}
	query := m.input.Value()
	if m.commandPicker() {
		return m.filterCommands(strings.TrimSpace(query[1:]))
	}
	if m.modal == "quick" {
		query = strings.TrimPrefix(query, "./")
		if strings.HasSuffix(query, "/") {
			var rows []action
			for _, a := range m.palette {
				if strings.HasPrefix(a.id, query) {
					rows = append(rows, a)
				}
			}
			return rows
		}
		if rows, ok := m.quickPositionActions(query); ok {
			return rows
		}
		if len(m.palette) > 0 && m.quickFilesFilter.base == &m.palette[0] {
			return m.matchQuickFiles(query)
		}
	}
	query = strings.ToLower(query)
	if query == "" {
		return m.palette
	}
	var result []action
	var heading action
	pendingHeading := false
	for _, a := range m.palette {
		if m.pickerHeading(a) {
			heading, pendingHeading = a, true
			continue
		}
		if strings.Contains(strings.ToLower(a.label), query) || a.id != a.label && strings.Contains(strings.ToLower(a.id), query) ||
			strings.Contains(strings.ToLower(heading.label), query) {
			if pendingHeading {
				result = append(result, heading)
				pendingHeading = false
			}
			result = append(result, a)
		}
	}
	return result
}

type quickFilesFilter struct {
	base  *action
	query string
	rows  []action
}

func (m *Model) matchQuickFiles(query string) []action {
	query = strings.ToLower(query)
	if query == "" {
		return m.palette
	}
	filter := &m.quickFilesFilter
	cached := len(m.palette) > 0 && filter.base == &m.palette[0]
	if cached && filter.query == query {
		return filter.rows
	}
	candidates := m.palette
	if cached && filter.query != "" && strings.HasPrefix(query, filter.query) {
		candidates = filter.rows
	}
	var rows []action
	if len(query) == 1 {
		// A single character commonly matches most paths in a large worktree.
		rows = make([]action, 0, len(candidates))
	}
	for _, file := range candidates {
		if strings.Contains(strings.ToLower(file.id), query) {
			rows = append(rows, file)
		}
	}
	if cached {
		filter.query, filter.rows = query, rows
	}
	return rows
}

func (m *Model) prompt(kind, title, value string) {
	m.showDialog(kind, title)
	m.input.SetValue(value)
	switch {
	case kind == "branch":
		m.input.Placeholder = m.tr("New branch name")
	case kind == "commit":
		m.input.Placeholder = m.tr("Commit message")
	case kind == "stash":
		m.input.Placeholder = m.tr("Optional message")
	case m.isPicker():
		m.input.Placeholder = title
	default:
		m.input.Placeholder = ""
	}
	m.pickerIndex = 0
	m.input.Focus()
	m.syncQuickPicker()
	m.syncPicker()
}

func (m *Model) updateModal(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.modal == "searchOptions" {
		if matchesShortcut(k, dialogKeys.Toggle) && m.input.Value() == "" {
			return m.selectPickerChoice()
		}
	}

	if m.confirmationDialog() {
		return m.updateConfirmation(k)
	}
	if m.isPicker() {
		if cmd, handled := m.runOverlayWorkbenchShortcut(k); handled {
			return cmd
		}
	}
	if key.Matches(msg, dismissKey) {
		restore := m.cancelThemePreview()
		m.rememberCommitDraft()
		m.dismissDialog()
		return restore
	}
	if m.isPicker() {
		if m.modal == "quick" && m.matchWorkbenchCommand(k, commandSplitRight) {
			if file, ok := m.pickerChoice(); ok && file.run == nil {
				return m.openQuickFile(file.id, true)
			}
			if !m.commandPicker() {
				return nil
			}
		}
		if m.hasPickerIgnoreToggle() && key.Matches(msg, pickerKeys.ToggleIgnore) {
			return m.togglePickerIgnore()
		}
		if key.Matches(msg, pickerKeys.Accept) {
			return m.selectPickerChoice()
		}
		if m.pickerKey(msg) {
			return m.previewSelectedTheme()
		}
	}

	if matchesShortcut(k, pickerKeys.Accept) && !m.isPicker() {
		kind, input := m.modal, m.input.Value()
		value := strings.TrimSpace(input)
		if m.gitInputSubmitDisabled() {
			return nil
		}
		m.rememberCommitDraft()
		renamePath := m.renamePath
		m.dismissDialog()
		switch kind {
		case "commit":
			target := m.commitRepository
			if reason := m.commitDisabled(target); reason != "" {
				m.notice = reason
				return nil
			}
			return m.operation(target, "Commit", func() (string, error) {
				repo, err := m.repo.RepositoryAt(m.ctx, target)
				if err != nil {
					return "", err
				}
				return repo.Run(m.ctx, "commit", "-m", value)
			})
		case "branch":
			return m.createBranch(value)
		case "stash":
			args := []string{"stash", "push"}
			if m.stashOption != "" {
				args = append(args, m.stashOption)
			}
			if value != "" {
				args = append(args, "-m", value)
			}
			return m.gitOperationInRepository(m.stashRepository, "Stash", args...)
		case "newFile", "newFolder":
			return m.createEntry(value, kind == "newFolder")
		case "pasteFile":
			return m.pasteEntry(value)
		case "renameEntry":
			return m.renameEntry(renamePath, input)
		}
		return nil
	}
	return m.updateDialogInput(msg)
}

func (m *Model) updateDialogInput(msg tea.Msg) tea.Cmd {
	before := m.input.Value()
	cmd := m.input.update(msg, m.hanDictionary)
	if m.input.Value() != before {
		m.syncQuickPicker()
		m.selectPickerIndex(0)
	}
	return cmd
}

func (m *Model) operation(repository, title string, run func() (string, error)) tea.Cmd {
	if m.snapshot.NoRepository && repository == "" {
		m.notice = m.tr("This folder is not a Git repository")
		return nil
	}
	return m.startOperation(title, run)
}

func (m *Model) startOperation(title string, run func() (string, error)) tea.Cmd {
	return m.startOperationResult(title, func() operationMsg {
		_, err := run()
		return operationMsg{err: err}
	})
}

func (m *Model) startOperationResult(title string, run func() operationMsg) tea.Cmd {
	if m.busy {
		m.notice = m.tr("Wait for the current Git operation")
		return nil
	}
	m.busy = true
	m.notice = ""
	m.statusFeedback = nil
	m.operationProgress = m.tr(title) + "…"
	m.refreshSeq++
	if m.refreshCancel != nil {
		m.refreshCancel()
		m.refreshCancel = nil
	}
	m.loading = false
	for t := range m.allTabs {
		if d := t.diff; d != nil {
			d.cancelLoad()
		}
	}
	fetchDone := m.autoFetch.done
	if fetchDone != nil {
		m.autoFetch.cancel()
	}
	return func() tea.Msg {
		if fetchDone != nil {
			<-fetchDone
		}
		result := run()
		result.title = title
		return result
	}
}

func (m *Model) gitOperationInRepository(target, title string, args ...string) tea.Cmd {
	if (title == "Pull" || title == "Stash") &&
		(target == "" && m.hasDirtyTabs() || target != "" && m.hasDirtyTabsInRepository(target)) {
		m.notice = m.tr("Save or close edited files before this operation")
		return nil
	}
	return m.operation(target, title, func() (string, error) {
		repo, err := m.repo.RepositoryAt(m.ctx, target)
		if err != nil {
			return "", err
		}
		return repo.Run(m.ctx, args...)
	})
}

func (m *Model) fetch(target string) tea.Cmd {
	return m.showRemoteProgress(m.gitOperationInRepository(target, "Fetch", "fetch", "--all", "--prune"), target, "sync")
}

func (m *Model) pull(target string) tea.Cmd {
	return m.showRemoteProgress(m.gitOperationInRepository(target, "Pull", "pull", "--ff-only"), target, "pull")
}

func (m *Model) push(target string) tea.Cmd {
	return m.showRemoteProgress(m.gitOperationInRepository(target, "Push", "push"), target, "push")
}

func (m *Model) refreshView() tea.Cmd {
	var reload tea.Cmd
	if !m.sidebar && m.activeTab >= 0 && m.activeTab < len(m.tabs) {
		if t := &m.tabs[m.activeTab]; t.diff == nil {
			reload = m.reloadWatchedFiles([]string{t.path()})
		}
	}
	if m.editorOnly {
		m.invalidateEditorDiffs()
		return reload
	}
	if m.sidebar && m.section == search {
		return m.runSearch()
	}
	if m.fileHistory != nil && m.section == explorer {
		m.setFileHistory(m.fileHistory.path, m.fileHistory.anchor, m.fileHistory.focused)
	}
	if !m.snapshot.NoRepository {
		if m.sidebar && m.section == pullRequests {
			return m.forceRefreshPullRequests()
		}
		if !m.sidebar && m.diffOpen && m.diffPR.Number != 0 {
			return m.fetchPullRequestDiff(m.pullRequestReviewFor(m.diffPR), true)
		}
	}
	if !m.busy {
		return tea.Batch(reload, m.refresh())
	}
	return reload
}

func (m *Model) changesKey(k string) (bool, tea.Cmd) {
	switch {
	case matchesShortcut(k, gitKeys.Stage):
		if entry := m.current(); entry != nil {
			id := "stage"
			if entry.staged {
				id = "unstage"
			}
			return true, m.runChangeRowAction(m.selected, id)
		}
		return true, nil
	case matchesShortcut(k, gitKeys.StageScope):
		return true, m.stageRepository(m.selectedRepository(), m.stageScopeUnstages(m.current()))
	case matchesShortcut(k, gitKeys.Commit):
		return true, m.commit()
	case matchesShortcut(k, gitKeys.Discard):
		if entry := m.current(); entry != nil && !entry.staged && !entry.repoHeader {
			return true, m.runChangeRowAction(m.selected, "discard")
		}
		return true, nil
	case matchesShortcut(k, gitKeys.DiscardScope):
		entry := m.current()
		if reason := m.discardScopeReason(entry); reason != "" {
			m.notice = reason
			return true, nil
		}
		return true, m.runScopeAction(item{repoHeader: true, repository: entry.repository}, "discard")
	case matchesShortcut(k, gitKeys.Stash):
		return true, m.stash(m.selectedRepository())
	case matchesShortcut(k, gitKeys.Fetch):
		return true, m.fetch(m.selectedRepository())
	case matchesShortcut(k, gitKeys.Pull):
		return true, m.pull(m.selectedRepository())
	case matchesShortcut(k, gitKeys.Push):
		return true, m.push(m.selectedRepository())
	default:
		return false, nil
	}
}

func (m *Model) stageFileReason(c gitservice.Change, unstage bool) string {
	if m.busy {
		return m.tr("Wait for the current Git operation to finish")
	}
	if !unstage && c.GitlinkDirty {
		return m.tr("Submodule has file changes; stage and commit them in its repository")
	}
	if !unstage && m.fileDirty(c.Path) {
		return m.tr("Save this file before staging")
	}
	if unstage && !c.Staged() {
		return m.tr("This file has no staged changes")
	}
	if !unstage && !c.Unstaged() {
		return m.tr("This file has no unstaged changes")
	}
	return ""
}

func (m *Model) stageFile(c gitservice.Change, unstage bool) tea.Cmd {
	if reason := m.stageFileReason(c, unstage); reason != "" {
		m.notice = reason
		return nil
	}
	title := m.tr("Stage %s", c.Path)
	if unstage {
		title = m.tr("Unstage %s", c.Path)
	}
	return m.stageChanges([]gitservice.Change{c}, unstage, title)
}

func (m *Model) stageChanges(scope []gitservice.Change, unstage bool, title string) tea.Cmd {
	return m.indexOperation(scope, unstage, title, func() error {
		return m.repo.StageChanges(m.ctx, scope, unstage)
	})
}

func (m *Model) indexOperation(scope []gitservice.Change, unstage bool, title string, apply func() error) tea.Cmd {
	if m.snapshot.NoRepository && slices.ContainsFunc(scope, func(c gitservice.Change) bool { return c.Repository == "" }) {
		m.notice = m.tr("This folder is not a Git repository")
		return nil
	}
	sources := make(map[[2]string][]*diffState)
	for t := range m.allTabs {
		if d := t.diff; d != nil && d.diffChange != nil && d.diffStaged == unstage {
			key := [2]string{d.diffRepository, d.diffPath}
			sources[key] = append(sources[key], d)
		}
	}
	var affected []*diffState
	for _, c := range scope {
		affected = append(affected, sources[[2]string{c.Repository, c.Path}]...)
	}
	return m.startOperationResult(title, func() operationMsg {
		if err := apply(); err != nil {
			return operationMsg{err: err}
		}
		return operationMsg{indexDiffs: affected}
	})
}

func (m *Model) stageScopeUnstages(entry *item) bool {
	if entry == nil || !entry.repoHeader {
		return entry != nil && entry.staged
	}
	staged := false
	for _, c := range m.snapshot.Changes {
		if c.Repository == entry.repository {
			if c.Unstaged() && !c.GitlinkDirty {
				return false
			}
			staged = staged || c.Staged()
		}
	}
	return staged
}

func (m *Model) stageRepository(target string, unstage bool) tea.Cmd {
	entry := item{repoHeader: true, repository: target, staged: unstage}
	if unstage {
		return m.runScopeAction(entry, "unstage")
	}
	return m.runScopeAction(entry, "stage")
}

func (m *Model) repositoryStageReason(target string, unstage bool) string {
	entry := item{repoHeader: true, repository: target, staged: unstage}
	id := "stage"
	if unstage {
		id = "unstage"
	}
	return m.changeActionDisabled(entry, id, m.scopedChanges(entry))
}

func (m *Model) stageDiffLines(reverse bool, title string, selected func(*diff.Line) bool) tea.Cmd {
	if reason := m.partialStageReason(reverse, true); reason != "" {
		m.notice = reason
		return nil
	}
	c, source, workspace := *m.diffChange, m.patch, m.repo
	return m.indexOperation([]gitservice.Change{c}, reverse, title, func() error {
		current, err := workspace.Diff(m.ctx, c, reverse)
		if err != nil {
			return err
		}
		if current != source.Raw {
			return fmt.Errorf("Diff changed; refresh before staging")
		}
		repo, local, err := workspace.ForChange(m.ctx, c)
		if err != nil {
			return err
		}
		patch, err := source.StagingPatch(local.Path, reverse, selected)
		if err != nil {
			return err
		}
		return repo.ApplyIndexPatch(m.ctx, patch)
	})
}

func (m *Model) discardDiffLines(title string, selected func(*diff.Line) bool) tea.Cmd {
	if reason := m.partialDiscardReason(true); reason != "" {
		m.notice = reason
		return nil
	}
	c, source, workspace := *m.diffChange, m.patch, m.repo
	return m.askDiscard(title, func() tea.Cmd {
		if m.fileDirty(c.Path) {
			m.notice = m.tr("Save or close edited files before discarding")
			return nil
		}
		return m.operation(c.Repository, "Discard", func() (string, error) {
			return workspace.DiscardLines(m.ctx, c, source, selected)
		})
	})
}

func (m *Model) commit() tea.Cmd { return m.commitInRepository(m.selectedRepository()) }

func (m *Model) openSelected() tea.Cmd {
	if state := m.repositoryEmptyState(); state.action != nil {
		return state.action()
	}
	entry := m.sidebarEntry()
	if entry == nil {
		return nil
	}
	return m.activateSidebarEntry(*entry, false)
}

func (m *Model) editSelected() tea.Cmd {
	entry := m.current()
	if entry == nil {
		return nil
	}
	if entry.file != "" {
		return m.openFile(filepath.Join(m.repo.WorkspaceRoot(), entry.file))
	}
	if entry.change != nil {
		if entry.change.Gitlink {
			m.notice = m.tr("Submodule commit pointer; select files in its repository")
			return nil
		}
		return m.openFile(entry.change.Path)
	}
	return nil
}
func (m *Model) editDiff() tea.Cmd {
	if m.repo.DiscoveryPending() || m.repo.DiscoveryError() != nil {
		return nil
	}
	if m.diffPR.Number != 0 {
		m.notice = m.tr("PR diffs are read-only")
		return nil
	}
	if m.diffCommit != "" {
		m.notice = m.tr("Commit diffs are read-only")
		return nil
	}
	if m.diffChange != nil && m.diffChange.Gitlink {
		m.notice = m.tr("Submodule commit pointer; select files in its repository")
		return nil
	}
	if m.diffPath != "" {
		return m.openFile(m.diffPath)
	}
	return nil
}

func (m *Model) discardFileReason(c gitservice.Change) string {
	if m.busy {
		return m.tr("Wait for the current Git operation to finish")
	}
	if c.Gitlink {
		return m.tr("Cannot discard a repository directory as a file")
	}
	if c.Conflicted() || !c.Unstaged() {
		return m.tr("Select a non-conflicted working-tree file to discard")
	}
	if m.hasDirtyTabsInRepository(c.Repository) {
		return m.tr("Save or close edited files before discarding")
	}
	return ""
}

func (m *Model) discardFile(c gitservice.Change, expectedDiff string) tea.Cmd {
	if reason := m.discardFileReason(c); reason != "" {
		m.notice = reason
		return nil
	}
	title := m.tr("Permanently discard unstaged edits to %s?", c.Path)
	if c.Untracked() {
		title = m.tr("Delete untracked file %s?", c.Path)
	}
	cmd := m.askDiscard(title, func() tea.Cmd {
		if reason := m.discardFileReason(c); reason != "" {
			m.notice = reason
			return nil
		}
		return m.operation(c.Repository, "Discard", func() (string, error) {
			if expectedDiff != "" {
				current, err := m.repo.Diff(m.ctx, c, false)
				if err != nil {
					return "", err
				}
				if current != expectedDiff {
					return "", fmt.Errorf("Diff changed; refresh before discarding")
				}
			}
			return m.repo.Discard(m.ctx, c)
		})
	})
	if expectedDiff != "" {
		m.confirmationButton = 1
	}
	if c.Untracked() {
		m.confirmationDetail = m.tr("This file cannot be recovered by Git.")
	}
	return cmd
}

func (m *Model) askDiscard(title string, run func() tea.Cmd) tea.Cmd {
	return m.ask(title, m.tr("Discard"), run)
}

func (m *Model) quit() tea.Cmd {
	return m.leaveSession(false)
}

func (m *Model) ReloadRequested() bool { return m.reloadRequested }

func (m *Model) leaveSession(reload bool) tea.Cmd {
	if m.busy {
		if reload {
			m.notice = m.tr("Wait for the current Git operation before reloading")
		} else {
			m.notice = m.tr("Wait for the current Git operation before quitting")
		}
		return nil
	}
	leave := func() tea.Cmd {
		m.reloadRequested = reload
		m.quitRequested = !reload
		return tea.Quit
	}
	if m.hasDirtyTabs() {
		title := "Save changes before quitting?"
		if reload {
			title = "Save changes before reloading?"
		}
		return m.confirmLeavingWorkspace(m.tr(title), leave)
	}
	return leave()
}

func (m *Model) findNext() tea.Cmd {
	if m.findWidget.query.Value() != "" {
		m.presentFileFind()
		m.navigateFileFind(1)
	}
	return nil
}
