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
	right := m.commandAction(commandSplitRight, "Editor: Split Right", splitReason, "")
	if m.explorerTreeFocused() {
		// Same shortcut and handler, but describe the file being opened.
		right.id, right.label, right.disabled = string(commandOpenRight), m.tr("File: Open to the Right"), ""
		if entry := m.current(); entry == nil || entry.file == "" {
			right.disabled = m.tr("Select a file in the workspace")
		}
	}
	actions := []action{
		{"appearance.selectColorTheme", m.tr("Appearance: Select Color Theme…"), "", "", m.openThemePicker},
		{"appearance.selectMinimapStyle", m.tr("Appearance: Select Minimap Style…"), "", "", m.openMinimapPicker},
		{"appearance.selectStatusBarStyle", m.tr("Appearance: Select Status Bar Style…"), "", "", m.openStatusBarStylePicker},

		m.commandAction(commandOpenConfig, "Preferences: Open Configuration File", "", ""),
		m.commandAction(commandOpenKeybindings, "Preferences: Open Keyboard Shortcuts File", "", ""),
		{"preferences.selectDisplayLanguage", m.tr("Preferences: Select Display Language…"), "", "", m.openLanguagePicker},
		{"preferences.toggleVimMode", m.tr("Preferences: Toggle Vim Mode"), "", "", func() tea.Cmd {
			m.setVimDisabled(!m.vimDisabled)
			return m.savePreferences()
		}},

		{"editor.changeSyntaxHighlighting", m.tr("Editor: Change Syntax Highlighting…"), "", syntaxReason, m.openFileSyntaxPicker},
		m.commandAction(commandToggleWordWrap, "Editor: Toggle Word Wrap", wrapReason, ""),
		m.commandAction(commandSave, "Editor: Save", docReason, ""),
		m.commandAction(commandSaveAndClose, "Editor: Save and Close", docReason, ""),
		m.commandAction(commandClose, "Editor: Close", tabReason, ""),
		m.commandAction(commandCloseOthers, "Editor: Close Other Tabs", tabReason, ""),
		m.commandAction(commandPreviousTab, "Editor: Previous Tab", "", ""),
		m.commandAction(commandNextTab, "Editor: Next Tab", "", ""),
		right,
		m.commandAction(commandSplitDown, "Editor: Split Down", splitReason, ""),
		m.commandAction(commandNextGroup, "Editor: Focus Next Group", groupReason, ""),
		m.commandAction(commandPreviousGroup, "Editor: Focus Previous Group", groupReason, ""),
		m.commandAction(commandJoinGroups, "Editor: Join All Groups", groupReason, ""),

		m.commandAction(commandFind, "Search: Find in Editor", "", ""),
		{"search.replaceInEditor", m.tr("Search: Replace in Editor"), "", docReason, m.openFileReplace},

		m.commandAction(commandRefresh, "Workbench: Refresh", "", ""),
		m.commandAction(commandReload, "Workbench: Reload VL", "", ""),
		m.commandAction(commandQuit, "Workbench: Quit VL", "", ""),
	}
	textActions := m.textEditorActions()
	for i := range textActions {
		textActions[i].label = m.tr("Text: %s", textActions[i].label)
	}
	return append(actions, textActions...)
}
