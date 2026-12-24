package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceKeybindingsPreservesSymlinkAndNewerEdits(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles.json")
	path := filepath.Join(dir, "keybindings.json")
	before, after := []byte("before"), []byte("after")
	if err := os.WriteFile(target, before, 0644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(target), path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := ReplaceKeybindings(path, before, after); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(path); err != nil {
		t.Fatal("migration replaced the link")
	}
	if updated, err := os.Stat(target); err != nil || info.Mode().Perm() != updated.Mode().Perm() {
		t.Fatal("migration changed permissions")
	}
	if err := ReplaceKeybindings(path, before, []byte("stale")); err == nil {
		t.Fatal("overwrote edits made since loading")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != string(after) {
		t.Fatalf("unexpected contents %q, %v", data, err)
	}
}
