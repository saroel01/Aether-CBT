//go:build windows

package ops

import (
	"os"

	"golang.org/x/sys/windows"
)

func publishInstanceDir(stage, destination string) error {
	src, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	// MoveFileW (without MOVEFILE_REPLACE_EXISTING) requires a fresh target
	// and a same-volume move for directories.
	if err := windows.MoveFile(src, dst); err != nil {
		if _, check := os.Lstat(destination); check == nil {
			return &os.LinkError{Op: "MoveFileW", Old: stage, New: destination, Err: os.ErrExist}
		}
		return err
	}
	return nil
}
