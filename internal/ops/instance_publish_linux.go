//go:build linux

package ops

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

func publishInstanceDir(stage, destination string) error {
	// The kernel checks destination nonexistence atomically with publication.
	// A preflight Lstat followed by an ordinary rename is not sufficient.
	err := unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) {
		return fmt.Errorf("filesystem tidak mendukung pemulihan atomik tanpa timpa; gunakan volume lokal yang mendukung renameat2: %w", err)
	}
	return err
}
