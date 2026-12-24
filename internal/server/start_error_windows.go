//go:build windows

package server

import "golang.org/x/sys/windows"

var errAddrNotAvailable error = windows.WSAEADDRNOTAVAIL
