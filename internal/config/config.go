package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/MoeForge/moego/json"
)

// Dir is vl's preferences directory on every platform.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "vl"), nil
}

func KeybindingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keybindings.json"), nil
}

func EnsureKeybindingsFile(path string) error {
	return ensureConfigFile(path, "[\n]\n")
}

// ReplaceKeybindings updates the file read at startup, following a dotfiles
// symlink and leaving concurrent edits alone.
func ReplaceKeybindings(path string, original, updated []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return os.ErrPermission
	}
	current, err := os.ReadFile(target)
	if err != nil || bytes.Equal(current, updated) {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("keyboard shortcuts file changed on disk")
	}
	return writeConfigFileMode(target, updated, info.Mode().Perm())
}

func loadJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func saveJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeConfigFile(path, append(data, '\n'))
}

func writeConfigFile(path string, data []byte) error {
	return writeConfigFileMode(path, data, 0600)
}

func writeConfigFileMode(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if mode != 0600 {
		if err := file.Chmod(mode); err != nil {
			file.Close()
			return err
		}
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// CacheDir returns the application cache directory for kind.
func CacheDir(kind string) string {
	base := os.Getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(base) {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			return ""
		}
	}
	return filepath.Join(base, "vl", kind)
}
