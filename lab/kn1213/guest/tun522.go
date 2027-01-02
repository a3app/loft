//go:build linux && mipsle && kn1213_lab && kn1213_tun522

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

// Exercise the TUN/TAP driver in a disposable guest. No routes, config save or uplink.
func openTun522() int {
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	must(err, "open tun")
	return fd
}

func ioctl522(fd int, op uintptr, req *[32]byte) syscall.Errno {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), op, uintptr(unsafe.Pointer(req)))
	return e
}

func persist522(fd int, enabled uintptr) {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNSETPERSIST, enabled)
	guard(e == 0, "tun persistence "+e.Error())
}

func attach522(fd int, name string, kind int) {
	var req [32]byte
	copy(req[:16], name)
	*(*uint16)(unsafe.Pointer(&req[16])) = uint16(kind | syscall.IFF_NO_PI)
	guard(ioctl522(fd, syscall.TUNSETIFF, &req) == 0, "TUNSETIFF "+name)
	req = [32]byte{}
	guard(ioctl522(fd, syscall.TUNGETIFF, &req) == 0, "TUNGETIFF "+name)
	guard(strings.TrimRight(string(req[:16]), "\x00") == name && le16(req[16:])&3 == kind, "unexpected link")
	dev := "/sys/class/net/" + name
	log(name + " created flags " + number(le16(req[16:])) + " type " + strings.TrimSpace(read(dev+"/type")) + " index " + strings.TrimSpace(read(dev+"/ifindex")))
}

func checkLink522(name string, kind int) {
	path := "/sys/class/net/" + name + "/ifindex"
	guard(read(path) == "", "unexpected existing interface")
	fd := openTun522()
	var req [32]byte
	guard(ioctl522(fd, syscall.TUNGETFEATURES, &req) == 0, "tun features")
	log(name + " supported flags " + number(le16(req[:])))
	if kind == syscall.IFF_TUN {
		// Exact initial create request from clients/NDMS/tun_linux.go, original constants.
		// No network traffic is needed to compare its ABI with the target Go syscall package.
		req = [32]byte{}
		copy(req[:16], name)
		*(*uint16)(unsafe.Pointer(&req[16])) = syscall.IFF_TUN | syscall.IFF_NO_PI
		e := ioctl522(fd, 0x400454ca, &req)
		log(name + " legacy request errno " + number(int(e)) + " " + e.Error())
		must(syscall.Close(fd), "close legacy fd")
		fd = openTun522()
	}
	attach522(fd, name, kind)
	persist522(fd, 1)
	index := read(path)
	must(syscall.Close(fd), "close first queue")
	guard(index != "" && read(path) == index, "interface did not survive close")
	log(name + " retained on close")
	fd = openTun522()
	attach522(fd, name, kind)
	guard(read(path) == index, "interface was replaced")
	log(name + " reattached same index")
	persist522(fd, 0)
	must(syscall.Close(fd), "close second queue")
	for i := 0; i < 5 && read(path) != ""; i++ {
		delay()
	}
	guard(read(path) == "", "interface not removed")
	log(name + " removed")
}

func init() {
	kernelProbe = func() {
		guard(strings.TrimSpace(read("/sys/bus/usb/devices/1-1/serial")) == "LOFT-TUN522" &&
			read("/sys/class/block/sda/size") == "524288\n" &&
			strings.Contains(read("/sys/class/block/sda/device/vendor"), "QEMU") &&
			strings.Contains(read("/proc/version"), "4.9-ndm-6"), "unexpected fixture")
		checkMounts := func() {
			mounts := read("/proc/mounts")
			guard(mounts != "" && len(mounts) < 4096 && !strings.Contains(mounts, " /opt "), "unexpected mount")
			log("KeeneticOS 5.2.2 before /opt")
		}
		checkMounts()
		log("tun device " + strings.TrimSpace(read("/sys/class/misc/tun/dev")))
		checkLink522("opkgtun0", syscall.IFF_TUN)
		checkLink522("opkgtap0", syscall.IFF_TAP)
		checkMounts()
		log("LAB-COMPLETE")
	}
}
