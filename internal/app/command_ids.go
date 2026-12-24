package app

import "strings"

var commandAliases = map[commandID][]string{
	commandSave:         {"w", "w!"},
	commandSaveAndClose: {"wq", "wq!"},
	commandClose:        {"q", "q!"},
	commandSplitRight:   {"vs", "vsplit"},
	commandSplitDown:    {"sp", "split"},
	commandJoinGroups:   {"on", "only"},
}

func (m *Model) aliasesForCommand(id commandID) []string {
	switch id {
	case commandOpenRight:
		id = commandSplitRight
	case commandClose:
		if m.activeEditorTab() == nil {
			return nil
		}
	case commandQuit:
		if m.activeEditorTab() == nil {
			id = commandClose
		}
	}
	return commandAliases[id]
}

// Accept previous IDs at the boundaries. Actions, shortcut hints, and saved
// history all use the same current IDs internally.
var legacyCommandIDs = map[string]commandID{
	"app.quit":                  commandQuit,
	"app.reload":                commandReload,
	"workspace.openRecent":      commandRecent,
	"file.save":                 commandSave,
	"file.saveAndClose":         commandSaveAndClose,
	"editor.closeTab":           commandClose,
	"editor.joinGroups":         commandJoinGroups,
	"file.keepOpen":             "editor.keepTabOpen",
	"file.syntax":               "editor.changeSyntaxHighlighting",
	"explorer.newFile":          commandNewFile,
	"explorer.newFolder":        "file.newFolder",
	"explorer.rename":           commandRenameEntry,
	"explorer.renameAtEnd":      commandRenameAtEnd,
	"edit.copy":                 commandCopy,
	"edit.cut":                  commandCut,
	"edit.paste":                commandPaste,
	"edit.selectAll":            commandSelectAll,
	"edit.deleteToLineStart":    commandDeleteToLineStart,
	"edit.deleteToLineEnd":      commandDeleteToLineEnd,
	"edit.undo":                 commandUndo,
	"edit.redo":                 commandRedo,
	"edit.toggleComment":        commandToggleComment,
	"edit.findInFile":           commandFind,
	"edit.replace":              "search.replaceInEditor",
	"workspace.findInFiles":     commandSearch,
	"search.replace":            "search.replaceInFiles",
	"view.explorer":             commandExplorer,
	"view.changes":              commandChanges,
	"view.history":              commandHistory,
	"view.pullRequests":         commandPullRequests,
	"sidebar.showExplorer":      commandExplorer,
	"sidebar.showSearch":        commandShowSearch,
	"sidebar.showChanges":       commandChanges,
	"sidebar.showCommitHistory": commandHistory,
	"sidebar.showPullRequests":  commandPullRequests,
	"sidebar.toggleFocus":       commandFocus,
	"sidebar.refresh":           sidebarRefreshRuleID,
	"diff.toggleLayout":         commandDiffLayout,
	"sidebar.toggleVisibility":  commandSidebar,
	"view.sidebarPosition":      "appearance.toggleSidebarPosition",
	"view.sidebarResetWidth":    "appearance.resetSidebarWidth",
	"theme.select":              "appearance.selectColorTheme",
	"minimap.select":            "appearance.selectMinimapStyle",
	"statusBar.style":           "appearance.selectStatusBarStyle",
	"editor.toggleVim":          "preferences.toggleVimMode",
	"language.select":           "preferences.selectDisplayLanguage",
	"git.branch":                "git.createBranch",
	"git.publish":               "git.publishBranch",
	"github.open":               "git.openOnGitHub",
	"git.fileHistory":           "git.showFileHistory",
	"git.stashList":             "git.manageStashes",
	"git.stashModes":            "git.stashWithOptions",
}

func canonicalCommandID(id string) string {
	if current, ok := legacyCommandIDs[id]; ok {
		return string(current)
	}
	return id
}

// Only expand complete IDs. A fragment like "file" should match the current
// File category without bringing back commands like file.save.
func (m *Model) paletteQuery(query string) string {
	if !strings.Contains(query, ".") {
		return strings.ToLower(query)
	}
	for old, current := range legacyCommandIDs {
		if strings.EqualFold(query, old) {
			query = string(current)
			break
		}
	}
	switch {
	case strings.EqualFold(query, string(commandShowSearch)):
		query = string(commandSearch)
	case strings.EqualFold(query, string(commandSplitRight)) && m.explorerTreeFocused():
		query = string(commandOpenRight)
	}
	return strings.ToLower(query)
}
