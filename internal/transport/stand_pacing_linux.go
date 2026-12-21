//go:build linux

package transport

import (
	"log"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func applyTrunkTune(t *net.TCPConn) {
	if t == nil {
		return
	}
	setTrunkLowat(t)
	raw, err := t.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MAX_PACING_RATE, trunkPaceBps)
		_ = unix.SetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION, "bbr")
	})
}

func waitTrunkFlushed(t *net.TCPConn) bool {
	if t == nil {
		return true
	}
	deadline := time.Now().Add(wsWriteTO)
	for {
		if tcpOutq(t) == 0 && tcpUnacked(t) == 0 {
			return true
		}
		if !time.Now().Before(deadline) {
			log.Printf("loft-relay: flush timeout outq=%d unacked=%d", tcpOutq(t), tcpUnacked(t))
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func tcpUnacked(t *net.TCPConn) int {
	raw, err := t.SyscallConn()
	if err != nil {
		return 0
	}
	var n int
	_ = raw.Control(func(fd uintptr) {
		info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
		if err == nil && info != nil {
			n = int(info.Unacked) + int(info.Notsent_bytes)
		}
	})
	return n
}

func waitTrunkOutq(c net.Conn) {
	t := tcpOf(c)
	if t == nil {
		return
	}
	deadline := time.Now().Add(wsWriteTO)
	for {
		if tcpOutq(t) <= trunkOutq {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func tcpOutq(t *net.TCPConn) int {
	raw, err := t.SyscallConn()
	if err != nil {
		return 0
	}
	var n int
	_ = raw.Control(func(fd uintptr) {
		var v int
		_, _, e := unix.Syscall(unix.SYS_IOCTL, fd, uintptr(unix.TIOCOUTQ), uintptr(unsafe.Pointer(&v)))
		if e == 0 {
			n = v
		}
	})
	return n
}
