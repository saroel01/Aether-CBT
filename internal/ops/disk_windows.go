//go:build windows

package ops

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// DiskSpace returns available and total bytes on the filesystem containing path.
func DiskSpace(path string) (uint64, uint64, error) {
	target := resolveExistingDir(path)
	ptr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return 0, 0, fmt.Errorf("encode path %q: %w", target, err)
	}
	var freeBytesAvailable, totalNumberOfBytes, totalNumberOfFreeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(
		ptr,
		&freeBytesAvailable,
		&totalNumberOfBytes,
		&totalNumberOfFreeBytes,
	); err != nil {
		return 0, 0, fmt.Errorf("GetDiskFreeSpaceEx %q: %w", target, err)
	}
	return freeBytesAvailable, totalNumberOfBytes, nil
}

func resolveExistingDir(path string) string {
	cur := filepath.Clean(path)
	if cur == "" || cur == "." {
		if wd, err := os.Getwd(); err == nil {
			cur = wd
		}
	}
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if info.IsDir() {
				return cur
			}
			return filepath.Dir(cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "."
		}
		cur = parent
	}
}
