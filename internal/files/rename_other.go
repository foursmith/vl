//go:build !darwin && !linux && !windows

package files

import (
	"errors"
	"os"
)

func renameExclusive(*os.File, string, string) error {
	return errors.ErrUnsupported
}
