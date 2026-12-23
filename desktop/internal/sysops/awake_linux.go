//go:build linux

package sysops

import (
	"fmt"
	"io"
	"os/exec"
	"sync"
)

// KeepAwake stops the computer from going to sleep on its own while it is on.
// The zero value is ready to use.
type KeepAwake struct {
	mu      sync.Mutex
	release io.Closer
	exited  chan struct{}
}

// Set turns the sleep block on or off. Calling it again with the same value is cheap, and
// brings the block back if the helper process has died.
func (k *KeepAwake) Set(on bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.exited != nil {
		select {
		case <-k.exited:
			k.release, k.exited = nil, nil
		default:
		}
	}
	if !on {
		if k.release != nil {
			_ = k.release.Close()
			<-k.exited
			k.release, k.exited = nil, nil
		}
		return nil
	}
	if k.release != nil {
		return nil
	}

	// cat ends when its input closes, so the block also ends if this app crashes.
	cmd := exec.Command("systemd-inhibit", "--what=idle:sleep", "--mode=block",
		"--who=Aether CBT", "--why=Server ujian sedang menyala", "cat")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open sleep block input: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start sleep block: %w", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	k.release, k.exited = stdin, exited
	return nil
}
