package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyCommandIDs(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	m.SetDisplayLanguage("zh-CN")
	available := make(map[string]bool)
	for _, rule := range workbenchKeybindings {
		available[rule.ruleID()] = true
	}
	palette := make(map[string]bool)
	for _, a := range m.actions() {
		palette[a.id] = true
	}
	for old, current := range legacyCommandIDs {
		id := string(current)
		if old == id || canonicalCommandID(id) != id || !available[id] && !palette[id] {
			t.Errorf("invalid command mapping %q -> %q", old, id)
		}
		if !palette[id] {
			continue
		}
		m.SetLastCommand(old)
		if m.LastCommand() != id || m.commandActions()[0].id != id {
			t.Errorf("did not restore %q as %q", old, id)
		}
		m.SetLastCommand("")
		for _, query := range []string{":" + old, ">" + id, "/" + strings.ToUpper(old)} {
			m.openQuickPicker(query)
			if rows := m.filteredActions(); len(rows) == 0 || rows[0].id != id {
				t.Errorf("expected %q first for %q", id, query)
			}
			press(m, "esc")
		}
	}
}

func TestKeybindingIDMigrationPreservesJSONC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	source := "\ufeff" + strings.ReplaceAll(`[
	// {"command": "file.save", "keys": "Ctrl+S"}
	{"command" /* keep */ : "file.save", "keys": ["F8", "Alt+S"], "other": {"command":"file.save"}},
	{"keys": [], "command":"edit.\u0063opy",},
	{"command":"view.showSearch", "keys":"F9"},
	{"command":"workspace.findInFiles", "keys":"F10"}, // workspace.findInFiles
]
`, "\n", "\r\n")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`/* keep */ : "file.save"`, `/* keep */ : "editor.save"`,
		`"edit.\u0063opy"`, `"text.copy"`,
		`"workspace.findInFiles"`, `"search.findInFiles"`,
	).Replace(source)
	var previous os.FileInfo
	for range 2 {
		keymap, err := loadWorkbenchKeymap(path)
		if err != nil {
			t.Fatal(err)
		}
		if keymap.byID["editor.save"].binding.Help().Key != "F8" || keymap.byID["text.copy"].binding.Enabled() ||
			keymap.byID["view.showSearch"].binding.Help().Key != "F9" || keymap.byID["search.findInFiles"].binding.Help().Key != "F10" {
			t.Fatal("migration changed shortcut behavior")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("migrated shortcuts: %s, %v", data, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !os.SameFile(previous, info) {
			t.Fatal("a second load rewrote current IDs")
		}
		previous = info
	}
}

func TestKeybindingMigrationKeepsOriginalOnError(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		mode        os.FileMode
		parseError  bool
	}{
		{"read only", "", 0400, false},
		{"duplicate ID", `,{"command":"editor.save","keys":"F9"}`, 0600, false},
		{"unknown ID", `,{"command":"unknown.command","keys":"F9"}`, 0600, false},
		{"invalid key", `,{"command":"text.copy","keys":"Alt+"}`, 0600, false},
		{"unsupported condition", `,{"command":"text.copy","keys":"F9","when":"sidebarFocus"}`, 0600, false},
		{"malformed JSONC", `,/* unfinished`, 0600, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keybindings.json")
			source := `[{"command":"file.save","keys":"F8"}` + tc.extra + "]"
			if err := os.WriteFile(path, []byte(source), tc.mode); err != nil {
				t.Fatal(err)
			}
			keymap, err := loadWorkbenchKeymap(path)
			if err == nil {
				t.Fatal("expected a load or migration error")
			}
			if !tc.parseError && (keymap == nil || keymap.byID["editor.save"].binding.Help().Key != "F8") {
				t.Fatal("lost the valid legacy override")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != source {
				t.Fatalf("original shortcuts changed: %s, %v", data, err)
			}
		})
	}
}
