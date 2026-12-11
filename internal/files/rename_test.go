//go:build darwin || linux || windows

package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestRenameWithinParentAndChangeOnlyCase(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "folder")
	if err := os.Mkdir(folder, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("notes"), 0644); err != nil {
		t.Fatal(err)
	}
	newPath, err := Rename(t.Context(), root, "folder/notes.txt", "Notes.txt")
	if err != nil || newPath != "folder/Notes.txt" {
		t.Fatalf("rename = %q, %v", newPath, err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != 1 || entries[0].Name() != "Notes.txt" {
		t.Fatalf("new directory listing = %v, %v", entries, err)
	}
	content, err := os.ReadFile(filepath.Join(root, newPath))
	if err != nil || string(content) != "notes" {
		t.Fatalf("renamed content = %q, %v", content, err)
	}
}

func TestRenameRefusesConcurrentDestination(t *testing.T) {
	root := t.TempDir()
	names := []string{"first", "second"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	var done sync.WaitGroup
	errs := make([]error, len(names))
	for i, name := range names {
		done.Go(func() {
			<-start
			_, errs[i] = Rename(t.Context(), root, name, "target")
		})
	}
	close(start)
	done.Wait()
	content, err := os.ReadFile(filepath.Join(root, "target"))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		if name == string(content) {
			if errs[i] != nil {
				t.Fatalf("winner got error %v", errs[i])
			}
			continue
		}
		if !errors.Is(errs[i], fs.ErrExist) {
			t.Fatalf("loser got %v, want a destination collision", errs[i])
		}
		remaining, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(remaining) != name {
			t.Fatalf("losing source = %q, %v", remaining, err)
		}
	}
}

func TestRenameRejectsInvalidPathsAndChecksSameName(t *testing.T) {
	root := t.TempDir()
	for _, tt := range []struct{ source, name string }{
		{".", "new"}, {"../outside", "new"}, {"item", "../outside"},
		{"item", "."}, {"item", "two/names"}, {"item", ""},
		{"item", ".git"}, {".git/config", "new"},
	} {
		if path, err := RenameDestination(tt.source, tt.name); err == nil {
			t.Errorf("rename %q to %q produces %q, want an error", tt.source, tt.name, path)
		}
	}
	if _, err := Rename(t.Context(), root, "missing", "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("rename missing entry to same name = %v", err)
	}
}

func TestRenameRejectsManagedGitDirectories(t *testing.T) {
	root := t.TempDir()
	managed := filepath.Join(root, "managed", "nested", "checkout")
	if err := os.MkdirAll(managed, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managed, ".git"), []byte("gitdir: ../../.git/worktrees/checkout\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(t.Context(), root, "managed", "renamed"); err == nil {
		t.Fatal("renamed a directory containing a managed Git checkout")
	}
	if _, err := os.Stat(managed); err != nil {
		t.Fatalf("managed checkout moved despite the rejection: %v", err)
	}
	// A standalone repository carries its Git directory along with the move.
	if err := os.MkdirAll(filepath.Join(root, "standalone", ".git", "internal"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "standalone", ".git", "internal", ".git"), []byte("gitdir: test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(t.Context(), root, "standalone", "moved"); err != nil {
		t.Fatalf("independent Git directory: %v", err)
	}
}

func TestRenameMovesSymlinkWithoutFollowingIt(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "target")
	if err := os.WriteFile(target, []byte("outside"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("creating symlinks is unavailable: %v", err)
	}
	if _, err := Rename(t.Context(), root, "link/target", "new"); err == nil {
		t.Fatal("renamed an entry through a symlink outside the root")
	}
	if _, err := Rename(t.Context(), root, "link", "moved"); err != nil {
		t.Fatal(err)
	}
	if path, err := os.Readlink(filepath.Join(root, "moved")); err != nil || path != outside {
		t.Fatalf("renamed link = %q, %v", path, err)
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "outside" {
		t.Fatalf("symlink target changed = %q, %v", content, err)
	}
}
