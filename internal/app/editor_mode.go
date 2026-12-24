package app

import (
	"context"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
)

// NewEditor opens a single text file without repository discovery or workspace state.
func NewEditor(ctx context.Context, path string, nerd bool) (*Model, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	doc, err := editor.OpenOrNew(abs)
	if err != nil {
		return nil, err
	}
	m := newModel(ctx, &gitservice.Repository{Root: filepath.Dir(doc.Path)}, nerd, true)
	m.activateTab(m.insertTab(m.editorGroup, tab{doc: doc}))
	return m, nil
}

// Shared editing/preferences commands; standalone mode adds no workspace commands.
func (m *Model) editorActions() []action {
	docReason := ""
	if !m.editing() {
		docReason = m.tr("Open a text file first")
	}
	syntaxReason := ""
	if !m.canSetFileSyntax() {
		syntaxReason = m.tr("Open a text file first")
	}
	wrapReason := ""
	if !m.canToggleWordWrap() {
		wrapReason = m.tr("Open a text file or text diff first")
	}
	tabReason := ""
	if m.activeTab < 0 {
		tabReason = m.tr("No active tab")
	}
	groupReason := ""
	if m.grid == nil {
		groupReason = m.tr("Only one editor group")
	}
	splitReason := tabReason
	if splitReason == "" && !m.canSplit(m.activeTab) {
		splitReason = m.tr("Open a file or text diff first")
	}
	rightLabel, rightReason := "View: Split Editor Right", splitReason
	if m.explorerTreeFocused() {
		rightLabel, rightReason = "Explorer: Open to the Side", ""
		if entry := m.current(); entry == nil || entry.file == "" {
			rightReason = m.tr("Select a file in the workspace")
		}
	}
	actions := []action{
		m.commandAction(commandOpenConfig, "Preferences: Open Configuration File", "", ""),
		m.commandAction(commandOpenKeybindings, "Preferences: Open Keyboard Shortcuts File", "", ""),
		{"theme.select", m.tr("Appearance: Color Theme"), "", "", m.openThemePicker},
		{"minimap.select", m.tr("Appearance: Minimap"), "", "", m.openMinimapPicker},
		{"statusBar.style", m.tr("Appearance: Status Bar Style"), "", "", m.openStatusBarStylePicker},
		{"editor.toggleVim", m.tr("Preferences: Toggle Vim Mode"), "", "", func() tea.Cmd {
			m.setVimDisabled(!m.vimDisabled)
			return m.savePreferences()
		}},
		{"language.select", m.tr("Preferences: Configure Display Language"), "", "", m.openLanguagePicker},
		{"file.syntax", m.tr("Change Syntax Highlighting"), "", syntaxReason, m.openFileSyntaxPicker},
		m.commandAction(commandToggleWordWrap, "Editor: Toggle Word Wrap", wrapReason, ""),
		m.commandAction(commandSave, "File: Save", docReason, ""),
		m.commandAction(commandClose, "View: Close Editor", tabReason, ""),
		m.commandAction(commandCloseOthers, "View: Close Other Editors", tabReason, ""),
		m.commandAction(commandPreviousTab, "View: Previous Editor", "", ""),
		m.commandAction(commandNextTab, "View: Next Editor", "", ""),
		m.commandAction(commandSplitRight, rightLabel, rightReason, ""),
		m.commandAction(commandSplitDown, "View: Split Editor Down", splitReason, ""),
		m.commandAction(commandNextGroup, "View: Focus Next Editor Group", groupReason, ""),
		m.commandAction(commandPreviousGroup, "View: Focus Previous Editor Group", groupReason, ""),
		m.commandAction(commandJoinGroups, "View: Join All Editor Groups", groupReason, ""),
		{"edit.replace", m.tr("Find: Replace Current View"), "", docReason, m.openFileReplace},
		m.commandAction(commandFind, "Find: Search Current View", "", ""),
		m.commandAction(commandRefresh, "Refresh", "", ""),
		m.commandAction(commandReload, "Reload VL", "", ""),
		m.commandAction(commandQuit, "Quit", "", ""),
	}
	return append(actions, m.textEditorActions()...)
}
