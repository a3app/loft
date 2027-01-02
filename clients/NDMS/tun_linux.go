//go:build linux

package ndms

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// ensureTUN makes sure name is a persistent tun, admin-up, and that nobody
// holds its queue. A new device is created and the fd is closed, so a later
// TUNSETIFF can attach. An existing device is only brought up.
func ensureTUN(name string) error {
	if name == "" || len(name) >= unix.IFNAMSIZ || strings.ContainsAny(name, "/\x00") {
		return fmt.Errorf("tun name %q", name)
	}
	if _, err := os.Stat("/sys/class/net/" + name); err != nil {
		if err := createTUN(name); err != nil {
			return err
		}
	}
	return linkUp(name)
}

// createTUN attaches name, marks it persistent, and closes the fd.
func createTUN(name string) error {
	f, err := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	req, err := unix.NewIfreq(name)
	if err != nil {
		return err
	}
	// Linux encodes the ioctl direction differently on MIPS and ARM.
	// Use the target ABI for both requests and the ifreq layout.
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(int(f.Fd()), unix.TUNSETIFF, req); err != nil {
		return fmt.Errorf("tun %s: %w", name, err)
	}
	if err := unix.IoctlSetInt(int(f.Fd()), unix.TUNSETPERSIST, 1); err != nil {
		return fmt.Errorf("tun %s persist: %w", name, err)
	}
	return nil
}

// linkUp sets IFF_UP. ndmc answers "interface is up" without doing it when
// the NDM object already says up and the kernel device was just created.
// The queue then stays admin-down and the read loop sees no packets.
func linkUp(name string) error {
	req, err := unix.NewIfreq(name)
	if err != nil {
		return err
	}
	s, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(s)
	if err := unix.IoctlIfreq(s, unix.SIOCGIFFLAGS, req); err != nil {
		return fmt.Errorf("tun %s flags: %w", name, err)
	}
	req.SetUint16(req.Uint16() | unix.IFF_UP)
	if err := unix.IoctlIfreq(s, unix.SIOCSIFFLAGS, req); err != nil {
		return fmt.Errorf("tun %s up: %w", name, err)
	}
	return nil
}
