package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RenameDestination validates a new leaf name in the source entry's parent.
func RenameDestination(source, name string) (string, error) {
	source, err := entryPath(source)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || strings.ContainsRune(name, 0) ||
		filepath.Separator == '\\' && (strings.TrimRight(name, ". ") != name || strings.ContainsAny(name, `<>:"|?*`)) {
		return "", errors.New("enter a single file or folder name")
	}
	for part := range strings.SplitSeq(filepath.ToSlash(source), "/") {
		if strings.EqualFold(part, ".git") {
			return "", errors.New("cannot modify Git metadata")
		}
	}
	if strings.EqualFold(name, ".git") {
		return "", errors.New("cannot modify Git metadata")
	}
	return filepath.ToSlash(filepath.Join(filepath.Dir(source), name)), nil
}

// Rename renames an entry in place. It confines the move to root and refuses
// existing destinations, including entries created concurrently.
func Rename(ctx context.Context, root, source, name string) (string, error) {
	destination, err := RenameDestination(source, name)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	source = filepath.Clean(source)
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer workspace.Close()

	parentPath := filepath.Dir(source)
	for path := parentPath; path != "."; path = filepath.Dir(path) {
		info, err := workspace.Lstat(path)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("cannot rename through symbolic links")
		}
	}
	parent, err := workspace.OpenRoot(parentPath)
	if err != nil {
		return "", err
	}
	defer parent.Close()

	oldName := filepath.Base(source)
	entry, err := parent.Lstat(oldName)
	if err != nil {
		return "", err
	}
	if oldName == name {
		return destination, nil
	}
	if entry.IsDir() {
		if err := checkGitPointers(ctx, parent, oldName); err != nil {
			return "", err
		}
	}
	dir, err := parent.Open(".")
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := renameExclusive(dir, oldName, name); err != nil {
		return "", &os.LinkError{Op: "rename", Old: source, New: destination, Err: err}
	}
	return destination, nil
}

// A gitdir pointer denotes a worktree with metadata elsewhere. Moving an
// ancestor can invalidate that metadata even if its own .git file is untouched.
func checkGitPointers(ctx context.Context, parent *os.Root, source string) error {
	return fs.WalkDir(parent.FS(), source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.EqualFold(entry.Name(), ".git") {
			return nil
		}
		if entry.IsDir() {
			return fs.SkipDir
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		file, err := parent.Open(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		defer file.Close()
		const prefix = "gitdir:"
		var header [len(prefix)]byte
		if _, err := io.ReadFull(file, header[:]); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return nil
			}
			return err
		}
		if string(header[:]) == prefix {
			return errors.New("cannot rename a Git submodule or linked worktree")
		}
		return nil
	})
}
