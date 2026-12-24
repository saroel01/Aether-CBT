//go:build !windows

package server

import "syscall"

var errAddrNotAvailable error = syscall.EADDRNOTAVAIL
