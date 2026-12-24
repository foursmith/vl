//go:build vl_dev

package app

import (
	"path/filepath"
	"strings"

	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
)

func initGalleryPicker(m *Model, kind string) {
	m.repo = &gitservice.Repository{Root: "workbench"}
	m.snapshot = gitservice.Snapshot{Branch: "main"}

	switch kind {
	case "commands":
		m.editorOnly = false
		m.lastCommand = string(commandSearch)
		m.prompt("quick", "", ">")
	case "files", "filesEmpty", "filesLoading":
		m.editorOnly = false
		m.fileListLoading = kind == "filesLoading"
		if kind != "filesLoading" {
			m.snapshot.Files = galleryPickerFiles(false)
		}
		query := ""
		if kind == "filesEmpty" {
			query = "missing.go"
		}
		m.prompt("quick", "", query)
	case "recent", "recentEmpty":
		m.workspaces = nil
		if kind == "recent" {
			m.workspaces = []string{
				filepath.Join("~", "Projects", "workbench"),
				filepath.Join("~", "Projects", "terminal-tools"),
				filepath.Join("~", "Notes", "docs"),
			}
		}
		m.prompt("recent", m.tr("Search recent workspaces"), "")
		m.populateRecentWorkspaces()
	case "themes":
		m.appearance.light = m.colorTheme.IsLight()
		m.palette = m.themeChoices()
		m.prompt("themes", m.themePickerTitle(), "")
		for i, choice := range m.palette {
			if choice.id == m.colorTheme.ID {
				m.selectPickerIndex(i)
				break
			}
		}
	case "languages":
		m.openLanguagePicker()
	case "refs", "refsBase", "refsDetach":
		m.snapshot.Refs = []gitservice.Ref{
			{Name: "main", FullName: "refs/heads/main", OID: "53b4e59", Kind: gitservice.LocalBranch, Current: true},
			{Name: "feature/toolbar", FullName: "refs/heads/feature/toolbar", OID: "71d31e7", Kind: gitservice.LocalBranch},
			{Name: "origin/main", FullName: "refs/remotes/origin/main", OID: "5dce634", Kind: gitservice.RemoteBranch},
			{Name: "v1.4.0", FullName: "refs/tags/v1.4.0", OID: "9880b16", Kind: gitservice.Tag},
		}
		mode := ""
		if kind == "refsBase" {
			mode = "base"
		} else if kind == "refsDetach" {
			mode = "detach"
		}
		m.openBranchPicker("", mode)
	case "searchOptions", "fileSearchOptions":
		initGallerySearchOptions(m, kind == "fileSearchOptions")
	case "minimap":
		m.openMinimapPicker()
	case "statusBarStyles":
		m.openStatusBarStylePicker()
	case "fileSyntax":
		m.tabs = []tab{{doc: (&editor.Document{Path: "main.go"}).NewView(), syntaxRecord: "preview"}}
		m.activeTab = 0
		m.openFileSyntaxPicker()
	case "pullRequestFilter":
		m.openPullRequestFilter()
	case "remotes":
		m.snapshot.Head = "53b4e59"
		m.snapshot.Remotes = []gitservice.Remote{{Name: "origin"}, {Name: "upstream"}}
		m.publishBranchInRepository("")
	case "githubPublish", "githubPublishLoading":
		m.githubPublish = &githubPublishPicker{branch: "main"}
		if kind == "githubPublish" {
			m.githubPublish.owner = "example"
		}
		m.prompt("githubPublish", m.tr("GitHub repository name"), "workbench")
	case "stashLoading", "stashPicker", "stashEmpty", "stashModes", "stashFiles", "stashActions":
		initGalleryStashPicker(m, kind)
	}
}

func galleryPickerFiles(includeIgnored bool) []string {
	paths := []string{"cmd/vl/main.go", "internal/ui/menu.go", "docs/KEYBINDINGS.md", "assets/preview.png", "go.mod"}
	if includeIgnored {
		paths = append(paths, "build/local.log")
	}
	return paths
}

func toggleGalleryPickerIgnore(m *Model) {
	if !m.hasPickerIgnoreToggle() || m.fileListLoading {
		return
	}
	m.fileListIncludeIgnored = !m.fileListIncludeIgnored
	m.snapshot.Files = galleryPickerFiles(m.fileListIncludeIgnored)
	m.palette = nil
	m.syncQuickPicker()
	m.syncPicker()
}

func initGallerySearchOptions(m *Model, inFile bool) {
	m.palette = []action{
		{id: "case", label: "[x] " + searchText("Match case")},
		{id: "word", label: "[ ] " + searchText("Whole words")},
		{id: "regex", label: "[ ] " + searchText("Regular expression")},
		{id: "preserve", label: "[ ] " + searchText("Preserve case")},
	}
	if inFile {
		m.palette = append(m.palette, action{id: "replace", label: "[ ] " + searchText("Show replacement")})
	} else {
		m.palette = append(m.palette,
			action{id: "changed", label: "[ ] " + searchText("Only changed files"), disabled: searchText("This folder is not a Git repository")},
			action{id: "open", label: "[ ] " + searchText("Only open files")},
			action{id: "ignore", label: "[x] " + searchText("Respect ignore rules")},
		)
	}
	m.prompt("searchOptions", searchText("Search options · Enter / Space to toggle"), "")
}

func initGalleryStashPicker(m *Model, kind string) {
	stash := gitservice.Stash{ID: "a271ffe", Subject: "WIP on main: style the toolbar"}
	switch kind {
	case "stashLoading":
		m.palette = []action{{label: m.tr("Loading stash…")}}
		m.prompt("stashLoading", m.tr("Stashes")+" · "+m.repositoryName(""), "")
	case "stashModes":
		m.openStashModes("")
	case "stashActions":
		m.openStashActions("", stash)
	default:
		msg := stashPickerMsg{seq: m.stashPickerSeq}
		switch kind {
		case "stashPicker":
			msg.stashes = []gitservice.Stash{stash, {Index: 1, ID: "94f36ed", Subject: "Update keybinding docs"}}
		case "stashFiles":
			msg.stash = stash
			msg.files = []gitservice.StashFile{
				{Change: gitservice.Change{Path: "internal/ui/toolbar.go", Index: 'M'}},
				{Change: gitservice.Change{Path: "docs/KEYBINDINGS.md", Original: "docs/KEYS.md", Index: 'R'}},
				{Change: gitservice.Change{Path: "draft.md"}, Untracked: true},
			}
		}
		m.modal = "stashLoading"
		m.finishStashPicker(msg)
	}
}

// Preview selection never runs a workbench command or Git action.
func galleryPickerChoice(m *Model) string {
	rows := m.filteredActions()
	if m.pickerIndex < 0 || m.pickerIndex >= len(rows) {
		return ""
	}
	a := rows[m.pickerIndex]
	if a.disabled != "" {
		return a.disabled
	}
	if m.pickerHeading(a) || m.modal == "stashLoading" || a.run == nil && (m.modal == "githubPublish" || m.modal == "stashPicker") {
		return ""
	}
	if m.modal == "searchOptions" {
		for i := range m.palette {
			if m.palette[i].id == a.id {
				label, checked := strings.CutPrefix(a.label, "[x] ")
				mark := "[x] "
				if checked {
					mark = "[ ] "
				} else {
					label = strings.TrimPrefix(label, "[ ] ")
				}
				m.palette[i].label = mark + label
				m.pickerFilter = pickerFilterCache{}
				m.syncPicker()
				return ""
			}
		}
	}
	return a.label + " selected"
}
