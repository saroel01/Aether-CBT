//go:build windows

package sysops

import (
	"fmt"
	"syscall"
)

// esSystemRequired restarts the idle timer that would put Windows to sleep.
const esSystemRequired = 0x00000001

var setThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// KeepAwake stops the computer from going to sleep on its own while it is on.
// The zero value is ready to use.
type KeepAwake struct{}

// Set must be called regularly while on is true: each call only restarts the idle timer,
// so nothing has to be undone and no goroutine has to stay on one thread.
func (k *KeepAwake) Set(on bool) error {
	if !on {
		return nil
	}
	if previous, _, err := setThreadExecutionState.Call(esSystemRequired); previous == 0 {
		return fmt.Errorf("keep Windows awake: %w", err)
	}
	return nil
}
