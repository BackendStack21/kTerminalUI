package ktui

import (
	"bytes"
	"syscall"
	"unsafe"
)

// unlockPTY makes the slave of a pseudo-terminal usable and returns its path.
func unlockPTY(master int) (string, error) {
	var name [128]byte
	for _, req := range []uintptr{syscall.TIOCPTYGRANT, syscall.TIOCPTYUNLK, syscall.TIOCPTYGNAME} {
		if err := ioctl(master, req, unsafe.Pointer(&name)); err != nil {
			return "", err
		}
	}
	return string(name[:bytes.IndexByte(name[:], 0)]), nil
}
