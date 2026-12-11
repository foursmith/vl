//go:build vl_dev

package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
	"github.com/foursmith/vl/internal/ui"
)

const gallerySearchSource = `package main

func next(count int) int {
    count++
    return count
}
`

func configureGalleryFileFind(m *Model) {
	m.tabs = []tab{{doc: &editor.Document{
		Path: "main.go", Buffer: editor.Buffer{Text: gallerySearchSource, Anchor: -1},
	}}}
	m.activeTab = 0
	m.openFileFind()
	m.findWidget.query.SetValue("count")
	m.findWidget.replacement.SetValue("total")
	m.navigateFileFind(0)
}

func galleryFileFindLines(m *Model) []string {
	return ui.Overlay(m.editorLines(), m.fileFindLines(), m.fileFindX(), m.contentRow(), m.width, m.colors.Foreground, m.colors.Background)
}

func updateGalleryFileFind(m *Model, msg tea.KeyPressMsg) string {
	if matchesShortcut(msg.String(), dismissKey) {
		return ""
	}
	m.presentFileFind()
	m.findWidget.field().Focus()
	before := m.document().Text
	// The file Find handler updates the sample document in memory. The gallery
	// never runs the returned workspace command.
	m.fileFindKey(msg)
	if m.document().Text != before {
		return m.statusNotice()
	}
	return ""
}

func pasteGalleryFileFind(m *Model, msg tea.PasteMsg) {
	m.presentFileFind()
	m.findWidget.field().Focus()
	m.fileFindInput(msg)
}

func configureGalleryGitInput(m *Model, kind string) {
	m.repo = &gitservice.Repository{Root: "sample-project"}
	m.snapshot.Branch = "main"
	switch kind {
	case "branch":
		m.promptCreateBranch("", gitservice.Ref{})
		m.input.SetValue("feature/component-gallery")
	case "commit":
		m.prompt("commit", "Commit staged changes", "fix: preserve search selection")
	case "commitEmpty":
		m.prompt("commit", "Commit staged changes", "")
	case "stash":
		m.prompt("stash", "Stash changes", "")
	}
}

func configureGalleryTextPrompt(m *Model, kind string) {
	switch kind {
	case "renameEntry":
		m.promptRename("cmd/vl/main.go", false)
	case "newFile":
		m.prompt(kind, "New File", "internal/ui/panel.go")
	case "newFolder":
		m.prompt(kind, "New Folder", "internal/ui/")
	case "pasteFile":
		m.prompt(kind, "Copy to", "docs/components.md")
	}
}
