//go:build unix

package client

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func setMDNSSocketReuse(_, _ string, c syscall.RawConn) error {
	var optErr error
	if err := c.Control(func(fd uintptr) {
		if err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
			optErr = err
		}
		// SO_REUSEPORT allows sharing 224.0.0.251:5353 with avahi-daemon or
		// macOS mDNSResponder; ignore ENOPROTOOPT if unsupported by the kernel.
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	}); err != nil {
		return err
	}

	return optErr
}
