//go:build !linux

package transport

import "net"

func applyTrunkTune(t *net.TCPConn) {
	if t == nil {
		return
	}
	setTrunkLowat(t)
}

func waitTrunkOutq(c net.Conn) {}

func waitTrunkFlushed(t *net.TCPConn) bool { return true }
