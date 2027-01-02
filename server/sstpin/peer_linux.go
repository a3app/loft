package sstpin

import (
	"golang.org/x/sys/unix"
	"net"
)

func privileged(c *net.UnixConn) bool {
	raw, e := c.SyscallConn()
	if e != nil {
		return false
	}
	ok := false
	e = raw.Control(func(fd uintptr) {
		p, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		ok = e == nil && p.Uid == 0
	})
	return e == nil && ok
}
