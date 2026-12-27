package ktui

import "syscall"

func termiosRequests() (get, set uintptr) {
	return syscall.TIOCGETA, syscall.TIOCSETAF
}

func sysSelect(n int, r *syscall.FdSet, timeout *syscall.Timeval) error {
	return syscall.Select(n, r, nil, nil, timeout)
}
