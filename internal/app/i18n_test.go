package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/config"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
	"github.com/foursmith/vl/internal/i18n"
)

func TestDisplayLanguagePickerPersistsAndRestores(t *testing.T) {
	m := tabWorkspace(t, 0)
	defer m.Close()
	path := filepath.Join(t.TempDir(), "layout.json")
	m.SetPreferencesStore(config.NewPreferencesStore(path))
	m.openPalette()
	m.input.SetValue(">language")
	m.syncQuickPicker()
	rows := m.filteredActions()
	if len(rows) != 1 || rows[0].id != "preferences.selectDisplayLanguage" {
		t.Fatalf("language command not discoverable: %#v", rows)
	}
	m.selectPickerChoice()
	if m.modal != "languages" || !m.isPicker() {
		t.Fatal("language picker not opened")
	}
	m.input.SetValue("简体中文")
	m.syncPicker()
	drain(t, m, m.selectPickerChoice())
	if m.displayLanguage != i18n.Chinese || m.modal != "" {
		t.Fatal("language not applied immediately")
	}
	saved, err := config.LoadPreferences(path)
	if err != nil || saved.Language != "zh-CN" {
		t.Fatalf("not persisted: %#v, %v", saved, err)
	}
	restored := New(context.Background(), &gitservice.Repository{Root: t.TempDir()}, false)
	defer restored.Close()
	restored.SetPreferences(saved)
	if restored.tr("Changes") != "更改" {
		t.Fatal("saved language not restored in another workspace")
	}
	restored.SetPreferences(config.Preferences{Language: "invalid"})
	if restored.tr("Changes") != "Changes" {
		t.Fatal("invalid saved language did not fall back")
	}
	// Both language choices stay recognizable regardless of the active language.
	m.openLanguagePicker()
	if m.palette[0].label != "English" || m.palette[1].label != "简体中文" {
		t.Fatal("language names were localized")
	}
	m.input.SetValue("English")
	drain(t, m, m.selectPickerChoice())
	if m.displayLanguage != i18n.English {
		t.Fatal("cannot switch back to English")
	}
}

func TestDisplayLanguagePreservesEditingAndFitsBothLanguages(t *testing.T) {
	m := tabWorkspace(t, 0)
	defer m.Close()
	doc := (&editor.Document{Buffer: editor.Buffer{Text: "Changes\n更改\n"}, Path: filepath.Join(m.repo.Root, "Changes.go")}).NewView()
	doc.Insert("unsaved")
	m.tabs = []tab{{doc: doc}}
	m.activeTab = 0
	text, cursor := doc.Text, doc.Cursor
	for _, language := range []string{"zh-CN", "en"} {
		m.SetDisplayLanguage(language)
		if doc.Text != text || doc.Cursor != cursor || !doc.Dirty() || m.document() != doc {
			t.Fatal("switching language changed editor state")
		}
		for _, size := range [][2]int{{120, 36}, {60, 20}, {30, 8}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m.closeTab()
			if !strings.Contains(m.modalTitle, "Changes.go") {
				t.Fatal("filename was translated")
			}
			for _, line := range strings.Split(m.View().Content, "\n") {
				if ansi.StringWidth(line) != size[0] {
					t.Fatalf("%s dialog escaped %v", language, size)
				}
			}
			if m.confirmationActions[2].label != m.tr("Cancel") {
				t.Fatal("dialog language did not change")
			}
			press(m, "esc")
		}
	}
}

func TestChineseCommandsKeepStableOperationIDs(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	categories := map[string]string{
		"Appearance": "外观", "Editor": "编辑器", "File": "文件",
		"Git": "Git", "Preferences": "首选项", "Search": "搜索",
		"Text": "文本", "View": "视图", "Workbench": "工作台",
	}
	check := func() {
		t.Helper()
		m.SetDisplayLanguage("en")
		english := m.actions()
		m.SetDisplayLanguage("zh-CN")
		chinese := m.actions()
		if len(chinese) != len(english) {
			t.Fatal("translation changed command availability")
		}
		seen := make(map[string]bool)
		for i, en := range english {
			zh := chinese[i]
			if en.id == "" || seen[en.id] || zh.id != en.id || zh.key != en.key {
				t.Fatalf("duplicate or inconsistent command: %q / %q", en.id, zh.id)
			}
			seen[en.id] = true
			category, name, _ := strings.Cut(en.label, ": ")
			group, translated, _ := strings.Cut(zh.label, "：")
			if !strings.HasPrefix(en.id, strings.ToLower(category)+".") ||
				categories[category] != group || name == "" || translated == "" || translated == name {
				t.Errorf("%s: inconsistent command names %q / %q", en.id, en.label, zh.label)
			}
		}
	}
	m.sidebar, m.section = true, explorer
	check()
	m.openFile("file0.go")
	check()
	m.section = changes
	m.snapshot.NoRepository = true
	check()
	if !strings.Contains(plain(strings.Join(m.sidebarLines(), "\n")), "初始化仓库") {
		t.Fatal("folder placeholder not translated")
	}
}

func TestLanguageSwitchDuringScopedGitOperation(t *testing.T) {
	m := explorerWorkspace(t)
	defer m.Close()
	m.SetDisplayLanguage("zh-CN")
	drain(t, m, m.selectSection(changes))
	cmd := clickScopeAction(t, m, "cmd", false, false, "stage")
	if cmd == nil {
		t.Fatal("stage command unavailable")
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	m.SetDisplayLanguage("en")
	msg := <-result
	operation, ok := msg.(operationMsg)
	if !ok || operation.title != "Stage" {
		t.Fatalf("localized operation identity: %#v", msg)
	}
	_, next := m.Update(msg)
	drain(t, m, next)
	found := false
	for _, change := range m.snapshot.Changes {
		if change.Path == "cmd/main.go" {
			found = change.Staged()
		}
	}
	if !found {
		t.Fatal("language switch interrupted staging")
	}
}
