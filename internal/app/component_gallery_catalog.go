//go:build vl_dev

package app

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

const (
	galleryOverviewGroup = iota
	galleryPickersGroup
	galleryDialogsGroup
	galleryMenusGroup
	galleryEditorGroup
)

type galleryGroup struct {
	title string
	items []galleryStory
}

type galleryStory struct{ title, kind string }

var galleryGroups = []galleryGroup{
	{title: "Overview"},
	{title: "Pickers", items: []galleryStory{
		{"Command Palette", "commands"}, {"Go to File", "files"}, {"Recent Workspaces", "recent"},
		{"Color Theme", "themes"}, {"Display Language", "languages"}, {"File Syntax", "fileSyntax"},
		{"Minimap", "minimap"}, {"Status Bar Style", "statusBarStyles"},
		{"Workspace Search Options", "searchOptions"}, {"File Search Options", "fileSearchOptions"},
		{"Switch Branch", "refs"}, {"Branch from Ref", "refsBase"}, {"Detach HEAD", "refsDetach"},
		{"Select Remote", "remotes"}, {"Publish to GitHub", "githubPublish"}, {"Pull Request Filter", "pullRequestFilter"},
		{"New Stash Options", "stashModes"}, {"Stashes", "stashPicker"}, {"Stash Actions", "stashActions"}, {"Stash Files", "stashFiles"},
		{"No File Matches", "filesEmpty"}, {"Loading Files", "filesLoading"}, {"No Recent Workspaces", "recentEmpty"},
		{"No Stashes", "stashEmpty"}, {"Loading Stashes", "stashLoading"}, {"Checking GitHub", "githubPublishLoading"},
	}},
	{title: "Dialogs", items: []galleryStory{
		{"Rename", "renameEntry"}, {"New File", "newFile"}, {"New Folder", "newFolder"}, {"Paste File", "pasteFile"},
		{"Create Branch", "branch"}, {"Commit", "commit"}, {"Empty Commit Message", "commitEmpty"}, {"Stash Message", "stash"},
		{"Replace Confirmation", "replace"}, {"Delete Confirmation", "delete"}, {"Save Changes", "save"},
	}},
	{title: "Menus", items: []galleryStory{
		{"Explorer", "explorer"}, {"Editor", "editor"}, {"Editor Tab", "tab"}, {"Diff", "diff"},
		{"Git Changes", "changes"}, {"Git Repository", "repository"}, {"Pull Request", "pullRequest"},
		{"Search Result", "searchResult"}, {"Search Field", "searchField"}, {"Recent Workspace", "recent"}, {"Image", "image"},
	}},
	{title: "Editor Overlays", items: []galleryStory{
		{"Find", "find"}, {"Find and Replace", "replace"}, {"Path Completion", "pathCompletion"},
	}},
}

func (g *componentGallery) currentStory() galleryStory {
	return galleryGroups[g.group].items[g.story]
}

func (g *componentGallery) selectGroup(group int) {
	if group == g.group {
		return
	}
	g.group = group
	g.selectStory(0)
}

func (g *componentGallery) moveSample(direction int) {
	if g.group == galleryOverviewGroup {
		g.focusSample((g.focus + gallerySample(direction) + gallerySampleCount) % gallerySampleCount)
		return
	}
	count := len(galleryGroups[g.group].items)
	g.selectStory((g.story + direction + count) % count)
}

func (g *componentGallery) selectStory(index int) {
	g.story, g.feedback = index, ""
	if g.storyModel != nil {
		g.storyModel.Close()
		g.storyModel = nil
	}
	if g.group != galleryOverviewGroup {
		m := newModel(context.Background(), g.samples[galleryPicker].repo, g.samples[galleryPicker].nerd, true)
		m.monochrome = g.samples[galleryPicker].monochrome
		g.storyModel = m
		g.applyTheme(m)
		kind := g.currentStory().kind
		switch g.group {
		case galleryPickersGroup:
			initGalleryPicker(m, kind)
		case galleryDialogsGroup:
			g.initStoryDialog(m, kind)
		case galleryMenusGroup:
			g.initStoryMenu(m, kind)
		case galleryEditorGroup:
			if kind == "pathCompletion" {
				initGalleryPathCompletion(m)
			} else {
				configureGalleryFileFind(m)
				if kind == "replace" {
					m.openFileReplace()
				}
			}
		}
	}
	g.resize()
}

func (g *componentGallery) initStoryDialog(m *Model, kind string) {
	switch kind {
	case "branch", "commit", "commitEmpty", "stash":
		configureGalleryGitInput(m, kind)
	case "save":
		m.askSaveChanges("Save changes to main.go?", func(choice string) tea.Cmd {
			switch choice {
			case "save":
				g.feedback = "Save chosen"
			case "discard":
				g.feedback = "Don't Save chosen"
			case "cancel":
				g.feedback = "Cancel chosen"
			}
			return nil
		})
	case "replace", "delete":
		title, detail, label := "Replace this match?", "1 match in main.go", "Replace"
		if kind == "delete" {
			title, detail, label = "Delete main.go?", "This file will be removed from the workspace.", "Delete"
		}
		m.openConfirmation(title, detail, g.report("Cancel chosen"), confirmationAction{label: label, run: g.report(label + " chosen")})
	default:
		configureGalleryTextPrompt(m, kind)
	}
}

func (g *componentGallery) initStoryMenu(m *Model, kind string) {
	menu := &contextMenu{x: 2, y: 1}
	add := func(label, shortcut string) {
		menu.actions = append(menu.actions, action{label: label, key: shortcut, run: g.report(label + " chosen")})
	}
	paths := func() { add("Copy Path", ""); add("Copy Relative Path", "") }
	switch kind {
	case "explorer":
		add("Copy", "yy")
		add("Paste", "p")
		add("New File…", "c")
		add("New Folder…", "")
		add("Rename…", "i")
		add("Refresh", "F5")
		add("Collapse Folders", "")
		add("Delete…", "dd / Del")
		add("File History", "")
		paths()
	case "editor", "diff":
		add("Copy", "Ctrl+C")
		if kind == "editor" {
			add("Cut", "Ctrl+X")
			add("Paste", "Ctrl+V")
			add("Save", "Ctrl+S")
		} else {
			add("Stage Hunk", "s")
			add("Discard Hunk…", "d")
			add("Toggle Inline View", "")
		}
		add("Find…", "Ctrl+F")
		paths()
	case "tab":
		add("Close", "Ctrl+W")
		add("Close Others", "Ctrl+Shift+W")
		add("Close All", "")
		paths()
	case "changes":
		add("Stage Changes", "s")
		add("Discard Changes…", "d")
		add("New Stash…", "")
		add("Manage Stashes…", "")
		paths()
	case "repository":
		add("Switch Branch…", "")
		add("Fetch", "")
		add("Pull", "")
		menu.actions = append(menu.actions, action{label: "Push", disabled: "Set an upstream branch to push"})
		add("New Stash…", "")
	case "pullRequest":
		add("Open on GitHub", "o")
		add("Refresh", "F5")
	case "searchResult":
		add("Dismiss Result", "dd / Del")
		paths()
	case "searchField":
		add("Search Options", "")
	case "recent":
		add("Remove from workspace list", "")
	case "image":
		add("Fit to Window", imageKeys.Fit.Help().Key)
		paths()
	}
	m.contextMenu = menu
}

func (g *componentGallery) menuKey(m *Model, name string) {
	menu := m.contextMenu
	switch name {
	case "up", "k":
		m.moveContextMenu(-1)
	case "down", "j":
		m.moveContextMenu(1)
	case "enter":
		g.chooseMenu(m)
	default:
		m.runContextMenuShortcut(name)
		m.contextMenu = menu
	}
}

func galleryPickerKey(m *Model, msg tea.KeyPressMsg) string {
	name := msg.String()
	switch {
	case matchesShortcut(name, pickerKeys.Accept), m.modal == "searchOptions" && m.input.Value() == "" && matchesShortcut(name, dialogKeys.Toggle):
		return galleryPickerChoice(m)
	case m.hasPickerIgnoreToggle() && matchesShortcut(name, pickerKeys.ToggleIgnore):
		toggleGalleryPickerIgnore(m)
	case !m.pickerKey(msg):
		m.updateDialogInput(msg)
	}
	return ""
}

func (g *componentGallery) popupKey(m *Model, msg tea.KeyPressMsg) {
	name := msg.String()
	switch {
	case m.isPicker():
		g.feedback = galleryPickerKey(m, msg)
	case m.contextMenu != nil:
		g.menuKey(m, name)
	case m.confirmationDialog():
		m.updateConfirmation(name)
	case name == "enter":
		g.submitStoryDialog(m)
	default:
		m.updateDialogInput(msg)
		g.feedback = ""
	}
}

func (g *componentGallery) storyKey(msg tea.KeyPressMsg) {
	m := g.storyModel
	if g.group != galleryEditorGroup {
		g.popupKey(m, msg)
		return
	}
	if g.currentStory().kind == "pathCompletion" {
		g.feedback = updateGalleryPathCompletion(m, msg)
		return
	}
	if !m.findWidget.visible {
		m.presentFileFind()
	}
	g.feedback = updateGalleryFileFind(m, msg)
}

func (g *componentGallery) submitStoryDialog(m *Model) {
	switch m.modal {
	case "branch":
		g.feedback = "Create chosen"
		if m.gitInputSubmitDisabled() {
			g.feedback = "Enter a branch name"
		}
	case "commit":
		g.feedback = "Commit chosen"
		if m.gitInputSubmitDisabled() {
			g.feedback = "Enter a commit message"
		}
	case "stash":
		g.feedback = "Stash chosen"
	default:
		g.feedback = "Input accepted"
	}
}

func (g *componentGallery) resizeStory() {
	if g.storyModel == nil || !g.fitsTerminal() {
		return
	}
	_, p := g.storyLayout()
	m := g.storyModel
	m.SetTerminalSize(p.width, p.height)
	if m.contextMenu != nil {
		m.ensureContextMenu()
		m.contextMenu.top = min(m.contextMenu.top, len(m.contextMenu.actions)-m.contextMenuLayout().count)
	}
}

func (g *componentGallery) storyHint() string {
	switch g.group {
	case galleryPickersGroup:
		if g.storyModel.hasPickerIgnoreToggle() {
			return "Type to filter · F4 ignore rules · Enter choose"
		}
		return galleryHints[galleryPicker]
	case galleryDialogsGroup:
		if g.storyModel.confirmationDialog() {
			return galleryHints[galleryDialog]
		}
		return "Edit the field · Enter submit"
	case galleryMenusGroup:
		return galleryHints[galleryMenu]
	case galleryEditorGroup:
		if g.currentStory().kind == "pathCompletion" {
			return "↑/↓ select · Tab complete"
		}
		return "Type to find · Enter next · Tab change field"
	default:
		return galleryHints[g.focus]
	}
}
