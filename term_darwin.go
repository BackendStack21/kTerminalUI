package ktui

import "syscall"

// termiosNow is the difference between TIOCSETAF and TIOCSETA, which does not wait.
const termiosNow = syscall.TIOCSETAF - syscall.TIOCSETA

func termiosRequests() (get, set uintptr) {
	return syscall.TIOCGETA, syscall.TIOCSETAF
}

func sysSelect(n int, r *syscall.FdSet, timeout *syscall.Timeval) error {
	return syscall.Select(n, r, nil, nil, timeout)
}
