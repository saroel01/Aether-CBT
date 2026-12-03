//go:build linux

package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// DiskSpace returns available and total bytes on the filesystem containing path.
func DiskSpace(path string) (uint64, uint64, error) {
	target := resolveExistingDir(path)
	var stat syscall.Statfs_t
	if err := syscall.Statfs(target, &stat); err != nil {
		return 0, 0, fmt.Errorf("statfs %q: %w", target, err)
	}
	free := stat.Bavail * uint64(stat.Bsize)
	total := stat.Blocks * uint64(stat.Bsize)
	return free, total, nil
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
