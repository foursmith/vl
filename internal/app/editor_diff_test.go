package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	gitservice "github.com/foursmith/vl/internal/git"
	"github.com/foursmith/vl/internal/watcher"
)

func TestEditorDiffTracksBufferAndHEAD(t *testing.T) {
	for _, mode := range []string{"workspace", "standalone"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "demo.txt")
			const original = "first\nkeep\nremove\nlast\n"
			const edited = "first!\nkeep\nlast\nadded\n"
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			runGit := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=VL Test", "-c", "user.email=vl@example.invalid"}, args...)...)
				cmd.Dir = dir
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s: %v", args, output, err)
				}
			}
			runGit("init", "-q", "-b", "main")
			runGit("add", "--", "demo.txt")
			runGit("commit", "-qm", "baseline")
			repo, err := gitservice.Open(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			var m *Model
			if mode == "standalone" {
				m, err = NewEditor(t.Context(), path, false)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				m = New(t.Context(), repo, false)
				if !m.openDocument(path, false) {
					t.Fatal("opening editor failed")
				}
			}
			defer m.Close()
			m.SetTerminalSize(100, 30)
			m.setVimDisabled(true)
			drain(t, m, m.scheduleEditorDiff())

			assertMarks := func(want string) {
				t.Helper()
				lines := m.editorLines()
				for i := range len(want) {
					row := plain(lines[i])
					gutter := fmt.Sprintf("%*d%c ", editorGutterWidth-2, i+1, want[i])
					if !strings.HasPrefix(row, gutter) {
						t.Errorf("row %d: want gutter %q, got %q", i+1, gutter, row)
					}
				}
			}
			assertMarks("    ")

			m.document().SelectAll()
			_, cmd := m.Update(tea.PasteMsg{Content: edited})
			drain(t, m, cmd)
			assertMarks("~ -+")
			if data, err := os.ReadFile(path); err != nil || string(data) != original || !m.document().Dirty() {
				t.Fatalf("diff changed the worktree or dirty state: %q, %v", data, err)
			}

			drain(t, m, press(m, "ctrl+z"))
			assertMarks("    ")
			_, cmd = m.Update(tea.KeyPressMsg{Code: 'Z', Mod: tea.ModCtrl | tea.ModShift})
			drain(t, m, cmd)
			assertMarks("~ -+")

			drain(t, m, press(m, "ctrl+s"))
			assertMarks("~ -+")
			runGit("add", "--", "demo.txt")
			dirs, err := repo.MetadataDirectories(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			m.snapshot.GitDirectories = dirs
			drain(t, m, m.handleWatch(watcher.Batch{Paths: []string{filepath.Join(dirs[0], "index")}}))
			drain(t, m, m.scheduleEditorDiff())
			assertMarks("~ -+")

			runGit("commit", "-qm", "changes")
			ref := filepath.Join(dirs[0], "refs", "heads", "main")
			drain(t, m, m.handleWatch(watcher.Batch{Paths: []string{ref}}))
			drain(t, m, m.scheduleEditorDiff())
			assertMarks("    ")
		})
	}
}

func TestMinimapAndEditorGutterShowTheSameGitChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.txt")
	middle := strings.Repeat("keep\n", 20)
	original := "first\n" + middle + "last\n"
	staged := "staged\n" + middle + "last\n"
	working := "staged\n" + middle + "unsaved\n"
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=VL Test", "-c", "user.email=vl@example.invalid"}, args...)...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, output, err)
		}
	}
	runGit("init", "-q", "-b", "main")
	write(original)
	runGit("add", "demo.txt")
	runGit("commit", "-qm", "baseline")
	write(staged)
	runGit("add", "demo.txt")

	m, err := NewEditor(t.Context(), path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	d := m.document()
	state := &m.tabs[m.activeTab].editorDiff
	drain(t, m, m.scheduleEditorDiff())
	if got := state.mark(d.Document, 0, len(d.Lines())); got != '~' {
		t.Fatalf("editor gutter before enabling minimap = %q, want ~", got)
	}
	m.kittySupported = true
	m.SetTerminalSize(100, 30)
	assertMarks := func(first, last bool) {
		t.Helper()
		rows := m.editorLines()
		_, gutter, _, _ := m.minimapRows()
		layout := m.minimapLayout(&m.tabs[m.activeTab])
		for _, update := range []struct {
			line int
			want bool
		}{{0, first}, {21, last}} {
			editorMark := strings.Contains(plain(rows[update.line])[:editorGutterWidth], "~")
			mapMark := plain(gutter[update.line*layout.height/layout.extent]) == "▎"
			if editorMark != update.want || mapMark != update.want {
				t.Errorf("line %d: editor and minimap marks = %t/%t, want %t", update.line+1, editorMark, mapMark, update.want)
			}
		}
	}
	assertMarks(true, false)

	d.Edit(working)
	drain(t, m, m.scheduleEditorDiff())
	assertMarks(true, true)

	ref := filepath.Join(state.base.dirs[0], "refs", "heads", "main")
	runGit("commit", "-qm", "stage becomes HEAD")
	drain(t, m, m.handleWatch(watcher.Batch{Paths: []string{ref}}))
	drain(t, m, m.scheduleEditorDiff())
	assertMarks(false, true)
}
