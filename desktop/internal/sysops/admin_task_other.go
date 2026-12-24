//go:build !windows

package sysops

// RunAdminTask is only needed on Windows; pkexec gives rights per command on Linux.
func RunAdminTask([]string) (exitCode int, ours bool) { return 0, false }
