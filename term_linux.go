package ktui

import (
	"runtime"
	"syscall"
)

// Package syscall does not define these. All of Go's Linux ports use the
// generic numbers except for MIPS and PowerPC.
const (
	isMIPS = runtime.GOARCH == "mips" || runtime.GOARCH == "mipsle" ||
		runtime.GOARCH == "mips64" || runtime.GOARCH == "mips64le"
	isPPC = runtime.GOARCH == "ppc64" || runtime.GOARCH == "ppc64le"
)

// termiosNow is the difference between TCSETSF and TCSETS, which does not wait.
const termiosNow = 2

func termiosRequests() (get, set uintptr) {
	switch {
	case isMIPS:
		return 0x540d, 0x5410
	case isPPC:
		return 0x402c7413, 0x802c7416
	}
	return 0x5401, 0x5404 // TCGETS, TCSETSF
}

func sysSelect(n int, r *syscall.FdSet, timeout *syscall.Timeval) error {
	_, err := syscall.Select(n, r, nil, nil, timeout)
	return err
}
