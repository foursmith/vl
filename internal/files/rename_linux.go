package files

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameExclusive(parent *os.File, oldName, newName string) error {
	dir := int(parent.Fd())
	return unix.Renameat2(dir, oldName, dir, newName, unix.RENAME_NOREPLACE)
}
