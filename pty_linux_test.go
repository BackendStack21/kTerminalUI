package ktui

import (
	"fmt"
	"syscall"
	"unsafe"
)

// unlockPTY makes the slave of a pseudo-terminal usable and returns its path.
func unlockPTY(master int) (string, error) {
	var zero, n int32
	if err := ioctl(master, syscall.TIOCSPTLCK, unsafe.Pointer(&zero)); err != nil {
		return "", err
	}
	err := ioctl(master, syscall.TIOCGPTN, unsafe.Pointer(&n))
	return fmt.Sprintf("/dev/pts/%d", n), err
}
