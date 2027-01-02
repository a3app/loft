//go:build !linux

package sstpin

import "net"

func privileged(*net.UnixConn) bool { return false }
