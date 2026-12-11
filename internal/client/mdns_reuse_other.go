//go:build !unix

package client

import "syscall"

func setMDNSSocketReuse(_, _ string, _ syscall.RawConn) error {
	return nil
}
