package app

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

type commandID string

const (
	commandQuit        commandID = "workbench.quit"
	commandFiles       commandID = "workbench.goToFile"
	commandRecent      commandID = "workbench.openRecentWorkspace"
	commandPalette     commandID = "workbench.openCommandPalette"
	commandReload      commandID = "workbench.reload"
	commandRefresh     commandID = "workbench.refresh"
	commandContextMenu commandID = "workbench.openContextMenu"

	commandOpenConfig      commandID = "preferences.openConfig"
	commandOpenKeybindings commandID = "preferences.openKeybindings"

	commandSidebar commandID = "appearance.toggleSidebarVisibility"

	commandExplorer     commandID = "view.showExplorer"
	commandChanges      commandID = "view.showChanges"
	commandHistory      commandID = "view.showCommitHistory"
	commandPullRequests commandID = "view.showPullRequests"
	commandFocus        commandID = "view.toggleSidebarFocus"
	commandDiffLayout   commandID = "view.toggleInlineDiff"
	commandShowSearch   commandID = "view.showSearch"

	commandNewFile     commandID = "file.newFile"
	commandRenameEntry commandID = "file.rename"
	commandRenameAtEnd commandID = "file.renameAtEnd"
	commandOpenRight   commandID = "file.openToRight"

	commandToggleWordWrap commandID = "editor.toggleWordWrap"
	commandSave           commandID = "editor.save"
	commandClose          commandID = "editor.close"
	commandCloseOthers    commandID = "editor.closeOtherTabs"
	commandCloseAll       commandID = "editor.closeAllTabs"
	commandPreviousTab    commandID = "editor.previousTab"
	commandNextTab        commandID = "editor.nextTab"
	commandSplitRight     commandID = "editor.splitRight"
	commandSplitDown      commandID = "editor.splitDown"
	commandNextGroup      commandID = "editor.focusNextGroup"
	commandPreviousGroup  commandID = "editor.focusPreviousGroup"
	commandJoinGroups     commandID = "editor.joinAllGroups"
	commandSaveAndClose   commandID = "editor.saveAndClose"

	commandCopy              commandID = "text.copy"
	commandCut               commandID = "text.cut"
	commandPaste             commandID = "text.paste"
	commandSelectAll         commandID = "text.selectAll"
	commandDeleteToLineStart commandID = "text.deleteToLineStart"
	commandDeleteToLineEnd   commandID = "text.deleteToLineEnd"
	commandUndo              commandID = "text.undo"
	commandRedo              commandID = "text.redo"
	commandToggleComment     commandID = "text.toggleComment"

	commandSearch commandID = "search.findInFiles"
	commandFind   commandID = "search.findInEditor"

	commandPreviousHunk        commandID = "diff.previousHunk"
	commandNextHunk            commandID = "diff.nextHunk"
	commandToggleDiffContext   commandID = "diff.toggleContextLines"
	commandToggleDiffStage     commandID = "diff.toggleStageSelectionOrHunk"
	commandToggleDiffFileStage commandID = "diff.toggleStageFile"
	commandDiscardDiffChanges  commandID = "diff.discardSelectionOrHunk"
	commandDiscardDiffFile     commandID = "diff.discardFile"
)

// A workbench command can be invoked on the current selection or on an
// explicit target supplied by a context menu. Tab identities survive reorder.
func (m *Model) executeCommand(id commandID, tabKey string) tea.Cmd {
	if isTextEditCommand(id) {
		return m.executeTextEdit(id)
	}
	switch id {
	case commandQuit:
		return m.quit()
	case commandReload:
		return m.leaveSession(true)
	case commandFiles:
		return m.openQuickFiles()
	case commandRecent:
		return m.openRecentWorkspaces()
	case commandPalette:
		return m.openPalette()
	case commandOpenConfig:
		return m.openConfig()
	case commandOpenKeybindings:
		return m.openKeybindings()
	case commandSearch, commandShowSearch:
		return m.openSearch()
	case commandExplorer:
		return m.selectSection(explorer)
	case commandNewFile:
		return m.newEntry(false)
	case commandRenameEntry, commandRenameAtEnd:
		return m.openRenameEntry(id == commandRenameAtEnd)
	case commandChanges:
		return m.selectSection(changes)
	case commandHistory:
		return m.selectSection(history)
	case commandPullRequests:
		return m.selectSection(pullRequests)
	case commandSidebar:
		return m.toggleSidebar()
	case commandFocus:
		m.toggleEditorFocus()
	case commandRefresh:
		return m.refreshView()
	case commandDiffLayout:
		m.split = !m.split
		m.renderDiff()
	case commandToggleWordWrap:
		if m.canToggleWordWrap() {
			m.setEditorWordWrap(!m.editorWordWrap)
			return m.savePreferences()
		}
	case commandPreviousHunk:
		m.nextHunk(-1)
	case commandNextHunk:
		m.nextHunk(1)
	case commandToggleDiffContext:
		return m.toggleNearestDiffFold()
	case commandToggleDiffStage, commandToggleDiffFileStage, commandDiscardDiffChanges, commandDiscardDiffFile:
		return m.applyDiffChangeShortcut(id)
	case commandSave:
		if m.editing() {
			if v := &m.tabs[m.activeTab].vim; !v.InsertMode {
				v.CancelPending()
			}
			return m.save()
		}
	case commandClose:
		if index, ok := m.commandTabIndex(tabKey); ok {
			return m.closeTabAt(index)
		}
	case commandCloseOthers:
		if index, ok := m.commandTabIndex(tabKey); ok {
			return m.closeOtherTabsExcept(index)
		}
	case commandCloseAll:
		return m.closeAllTabs()
	case commandFind:
		if m.fileFindFocused() {
			m.focusFileFind(0)
		} else {
			m.openFileFind()
		}
	case commandContextMenu:
		return m.openFocusedContextMenu()
	case commandSplitRight, commandSplitDown:
		if id == commandSplitRight && tabKey == "" && m.explorerTreeFocused() {
			if entry := m.current(); entry != nil && entry.file != "" {
				return m.openSideEntry(*entry)
			}
			return nil
		}
		if i, ok := m.commandTabIndex(tabKey); ok {
			return m.splitEditor(i, id == commandSplitDown)
		}
	case commandNextGroup:
		m.focusGroup(m.adjacentGroup(1))
	case commandPreviousGroup:
		m.focusGroup(m.adjacentGroup(-1))
	case commandJoinGroups:
		m.joinGroups()
	case commandPreviousTab:
		m.selectAdjacentTab(-1)
	case commandNextTab:
		m.selectAdjacentTab(1)
	case commandSaveAndClose:
		if m.editing() {
			return m.saveEditor(true)
		}
	}
	return nil
}

func (m *Model) canToggleWordWrap() bool {
	return m.editing() || m.diffOpen && m.images == nil && (len(m.reviewRows) > 0 || m.patch.Deleted > 0)
}

func (m *Model) commandTabIndex(target string) (int, bool) {
	if target == "" {
		return m.activeTab, true
	}
	for i, tab := range m.tabs {
		if tab.clickKey() == target {
			return i, true
		}
	}
	m.notice = m.tr("Target changed; reopen the menu")
	return -1, false
}

func (m *Model) commandAction(id commandID, label, disabled, tabKey string) action {
	return action{string(id), m.tr(label), m.commandShortcutHint(id), disabled, func() tea.Cmd {
		return m.executeCommand(id, tabKey)
	}}
}

func (m *Model) commandShortcutHint(id commandID) string {
	for _, rule := range slices.Backward(m.activeWorkbenchKeymap().byCommand[id]) {
		if m.resolveWorkbenchShortcut(rule.binding.Keys()[0]).ruleID() == rule.ruleID() {
			return rule.binding.Help().Key
		}
	}
	if id == commandSearch {
		return m.commandShortcutHint(commandShowSearch)
	}
	return ""
}
