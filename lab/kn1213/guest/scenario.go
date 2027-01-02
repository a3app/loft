//go:build linux && mipsle && kn1213_lab

package main

import (
	"strings"
	"syscall"
)

// The diagnostic router has a blank factory profile and no uplink.
// Use the same loopback HTTP API and authentication rules as Loft's panel.
func call(payload string) (string, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return "", err
	}
	defer syscall.Close(fd)
	timeout := syscall.Timeval{Sec: 8}
	must(syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout), "timeout")
	err = syscall.Connect(fd, &syscall.SockaddrInet4{Port: 8090, Addr: [4]byte{127, 0, 0, 1}})
	if err != nil {
		return "", err
	}
	req := "GET /api/status HTTP/1.0\r\n"
	if payload != "" {
		req = "POST /api/conn HTTP/1.0\r\nX-Loft: 1\r\nContent-Type: application/json\r\nContent-Length: " + number(len(payload)) + "\r\n"
	}
	err = writeAll(fd, []byte(req+"Host: 127.0.0.1:8090\r\nConnection: close\r\n\r\n"+payload))
	if err != nil {
		return "", err
	}
	var buf [16384]byte
	n := 0
	for n < len(buf) {
		count, err := syscall.Read(fd, buf[n:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		if count <= 0 {
			break
		}
		n += count
	}
	head, body, found := strings.Cut(string(buf[:n]), "\r\n\r\n")
	if !found || len(head) < 12 || n == len(buf) {
		return "", syscall.EIO
	}
	log(strings.SplitN(req, " HTTP/", 2)[0] + " " + head[:12])
	if head[9:12] != "200" {
		return "", syscall.EPROTO
	}
	return body, nil
}

// First boot after a bank change can bring up the LAN before the local
// management service. Probe only the lab router's own factory endpoint.
func probeFactoryPanel() {
	if !strings.Contains(read("/proc/net/fib_trie"), "192.168.1.1") {
		log("lab LAN address not ready")
		return
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return
	}
	defer syscall.Close(fd)
	timeout := syscall.Timeval{Sec: 5}
	for _, k := range []int{syscall.SO_RCVTIMEO, syscall.SO_SNDTIMEO} {
		if syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, k, &timeout) != nil {
			return
		}
	}
	if err := syscall.Connect(fd, &syscall.SockaddrInet4{Port: 80, Addr: [4]byte{192, 168, 1, 1}}); err != nil {
		log("local /auth " + err.Error())
		return
	}
	if writeAll(fd, []byte("GET /auth HTTP/1.0\r\nHost: 192.168.1.1\r\nConnection: close\r\n\r\n")) != nil {
		return
	}
	var b [128]byte
	if n, _ := syscall.Read(fd, b[:]); n >= 12 && string(b[:5]) == "HTTP/" {
		log("local /auth " + string(b[:12]))
	} else {
		log("no local /auth response")
	}
}

func status() string {
	for i := 0; i < 36; i++ {
		body, err := call("")
		if err == nil {
			return body
		}
		if i%5 == 0 {
			probeFactoryPanel()
		}
		delay()
		delay()
	}
	stop("status unavailable")
	return ""
}

func checkName(name string) {
	body := status()
	for _, s := range []string{`"id":"lab-cold"`, `"name":"Loft Lab ` + name + `"`, `"enabled":false`, `"state":"off"`} {
		guard(strings.Contains(body, s), "unexpected status")
	}
	log("Loft confirmed profile " + name + " disabled")
}

func edit(name string, want uint32, saved <-chan uint32) {
	_, err := call(`{"id":"lab-cold","name":"Loft Lab ` + name + `","enabled":false,"opkg":-1,"mode":"manual","kind":"loft","host":"router.invalid","port":443}`)
	must(err, "panel edit")
	for j := 0; j < 30; j++ {
		select {
		case seq := <-saved:
			guard(seq == want, "wrong saved generation")
			checkName(name)
			return
		default:
			delay()
		}
	}
	stop("save confirmation timeout")
}

func exercise(mode string, seq uint32, saved <-chan uint32) {
	switch mode {
	case "LOFT-SEED":
		guard(seq == 2 && !strings.Contains(status(), "lab-cold"), "not a fresh fixture")
		edit("A", 3, saved)
		edit("B", 4, saved)
		syscall.Sync()
		log("LAB-REBOOT after durable generation 4")
		must(syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART), "guest reboot")
	case "LOFT-COLD":
		guard(seq == 4, "expected newest checkpoint")
		checkName("B")
	case "LOFT-FAULT":
		guard(seq == 3, "expected previous checkpoint")
		checkName("A")
	default:
		stop("unknown test")
	}
	for j := 0; j < 3; j++ {
		delay()
	}
	guard(len(saved) == 0, "unexpected save")
	log("LAB-COMPLETE")
}
