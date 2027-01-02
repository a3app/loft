//go:build linux && mipsle && kn1213_lab

// Standalone helper only in a private emulated guest.
package main

import "syscall"
import "strings"
import "unsafe"

func log(s string) {
	fd, err := syscall.Open("/dev/console", syscall.O_WRONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		fd = 2
	} else {
		defer syscall.Close(fd)
	}
	syscall.Write(fd, []byte("\nLOFT-LAB "+s+"\n"))
}
func delay() {
	t := syscall.Timespec{Sec: 1}
	syscall.Nanosleep(&t, nil)
}
func read(path string) string {
	fd, e := syscall.Open(path, syscall.O_RDONLY, 0)
	if e != nil {
		return ""
	}
	defer syscall.Close(fd)
	var buf [4096]byte
	n, e := syscall.Read(fd, buf[:])
	if e != nil || n < 1 {
		return ""
	}
	return string(buf[:n])
}

// Only for the in-memory MT7628 lab. No external NIC or tap.
func bringUpLabPort() {
	log("bridge before: " + read("/sys/class/net/br0/operstate") + " network: " + read("/proc/net/dev"))
	guard(strings.Contains(read("/sys/class/net/sda/device/model")+read("/sys/class/block/sda/device/model"), "QEMU"), "not a virtual disk")
	id := read("/sys/class/net/dummy0/ifindex")
	if id == "" {
		log("dummy0 is missing")
		return
	}
	index := 0
	for _, c := range id {
		if c >= '0' && c <= '9' {
			index = index*10 + int(c-'0')
		}
	}
	guard(index >= 1 && index < 1024, "unexpected dummy0 index")
	fd, e := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if e != nil {
		log("socket " + e.Error())
		return
	}
	defer syscall.Close(fd)
	var buf [40]byte
	ioctl := func(op uintptr) bool {
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), op, uintptr(unsafe.Pointer(&buf[0])))
		if err != 0 {
			log("dummy ioctl: " + err.Error())
			return false
		}
		return true
	}
	copy(buf[:16], "br0")
	buf[16] = byte(index)
	buf[17] = byte(index >> 8)
	if !ioctl(0x89a2) {
		return
	}
	buf = [40]byte{}
	copy(buf[:16], "dummy0")
	if !ioctl(syscall.SIOCGIFFLAGS) {
		return
	}
	buf[16] |= 1
	if !ioctl(syscall.SIOCSIFFLAGS) {
		return
	}
	log("local dummy0 connected to br0; no host uplink")
	for j := 0; j < 12; j++ {
		delay()
	}
	log("bridge after: " + read("/sys/class/net/br0/operstate") + " IPv6 " + read("/proc/net/if_inet6"))
}

// Optional experiments are linked only under their own build tags.
var extraScenario func(string, string) bool
var kernelProbe func()

func main() {
	if syscall.Getpid() == 1 {
		log("init: starting diagnostic child before factory init")
		_, err := syscall.ForkExec("/sbin/labinit", []string{"labinit", "observe"}, &syscall.ProcAttr{Env: []string{"GOMAXPROCS=1"}, Files: []uintptr{0, 1, 2}})
		if err != nil {
			log("child: " + err.Error())
		}
		err = syscall.Exec("/sbin/ndminit", []string{"/sbin/init"}, syscall.Environ())
		log("original init: " + err.Error())
		for {
			delay()
		}
	}

	for j := 0; j < 130; j++ {
		if read("/sys/class/block/sda/size") == "524288\n" && strings.Contains(read("/proc/net/unix"), "ndm.core.socket") {
			break
		}
		delay()
	}
	if kernelProbe != nil {
		kernelProbe()
		return
	}
	for j := 0; j < 27; j++ {
		delay()
	}
	log("filesystems " + read("/proc/filesystems"))
	log("block devices " + read("/proc/partitions"))
	log("NOR layout " + read("/proc/mtd"))
	log("mounts " + read("/proc/mounts"))
	if read("/sys/class/block/sda/size") != "524288\n" || read("/sys/class/block/sda/dev") != "8:0\n" || read("/sys/class/block/sda/device/vendor") != "QEMU    \n" && !strings.Contains(read("/sys/class/block/sda/device/model"), "QEMU") {
		log("wrong disk " + read("/sys/class/block/sda/device/model"))
		log("LAB-COMPLETE")
		return
	}
	node := "/dev/loft-virtual-sda"
	if err := syscall.Mknod(node, syscall.S_IFBLK|0600, 8<<8); err != nil && err != syscall.EEXIST {
		log("node " + err.Error())
		return
	}
	c, e := syscall.Open("/dev/console", syscall.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		return
	}
	for i := 0; i <= 2; i++ {
		if c != i {
			syscall.Dup2(c, i)
		}
	}

	for j := 0; j < 600; j++ {
		if read("/sys/class/net/br0/ifindex") != "" {
			break
		}
		delay()
	}
	guard(read("/sys/class/net/br0/ifindex") != "", "br0 unavailable")
	bringUpLabPort()
	for i := 0; i < 120; i++ {
		if strings.TrimSpace(read("/sys/class/net/br0/operstate")) == "up" && strings.Contains(read("/proc/net/fib_trie"), "192.168.1.1") {
			break
		}
		delay()
	}
	guard(strings.TrimSpace(read("/sys/class/net/br0/operstate")) == "up" && strings.Contains(read("/proc/net/fib_trie"), "192.168.1.1"), "private lab bridge unavailable")
	log("before copy " + strings.Split(read("/proc/meminfo"), "Buffers")[0])
	mode := strings.TrimSpace(read("/sys/bus/usb/devices/1-1/serial"))
	if extraScenario != nil && extraScenario(mode, node) {
		return
	}
	guard(mode == "LOFT-SEED" || mode == "LOFT-COLD" || mode == "LOFT-FAULT" || mode == "LOFT-WATCH", "test mode")
	log("USB scenario " + mode)
	stage(node)
	startLoft(mode)
}
