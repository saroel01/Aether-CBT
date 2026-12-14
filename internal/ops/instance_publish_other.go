//go:build !linux && !windows

package ops

import (
	"errors"
	"runtime"
)

func publishInstanceDir(_, _ string) error {
	return errors.New("pemulihan instans tanpa timpa tidak didukung pada " + runtime.GOOS)
}
