//go:build linux && mipsle && kn1213_lab && (kn1213_update || kn1213_gate || kn1213_ram519)

package main

import (
	"strings"
	"syscall"
)

// Diagnostic image only. No address or firmware can be supplied over the network.
// The host pins the unmodified vendor file before attaching it as a read-only USB.
const fwLength = 15990844

var cookies = map[string]string{}

const initPath = "/opt/etc/loft-restore"

func localPost(path, body string, upload bool) (int, string) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	must(err, "socket")
	defer syscall.Close(fd)
	timeout := syscall.Timeval{Sec: 12}
	if upload || path == "/rci/put" {
		timeout.Sec = 360
	}
	must(syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout), "timeout")
	must(syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_SNDTIMEO, &timeout), "timeout")
	if err := syscall.Connect(fd, &syscall.SockaddrInet4{Port: 80, Addr: [4]byte{192, 168, 1, 1}}); err != nil {
		log("waiting for panel " + err.Error())
		return 0, ""
	}
	ct := "application/json"
	n := len(body)
	const tail = "\r\n--LoftUpdateBoundary--\r\n"
	if upload {
		ct = "multipart/form-data; boundary=LoftUpdateBoundary"
		n += fwLength + len(tail)
	}
	cookie := ""
	for k, v := range cookies {
		cookie += k + "=" + v + "; "
	}
	method := "POST "
	if path == "/auth" || path == "/rci/put" || body == "" && path == "/rci/" {
		method = "GET "
	}
	header := method + path + " HTTP/1.0\r\nHost: 192.168.1.1\r\nOrigin: http://192.168.1.1\r\nReferer: http://192.168.1.1/\r\nConnection: close\r\nContent-Type: " + ct + "\r\nContent-Length: " + number(n) + "\r\n"
	if cookie != "" {
		header += "Cookie: " + cookie + "\r\n"
	}
	must(writeAll(fd, []byte(header+"\r\n"+body)), "post")
	if upload {
		for i := 0; i < fwLength; {
			size := min(len(scratch), fwLength-i)
			readat(i, scratch[:size])
			must(writeAll(fd, scratch[:size]), "upload")
			i += size
			if i%(4<<20) == 0 {
				log("uploaded " + number(i) + " bytes")
			}
		}
		must(writeAll(fd, []byte(tail)), "post end")
		log("sent original vendor file " + number(fwLength))
	}
	var buf [32768]byte
	pos := 0
	for pos < len(buf) {
		count, e := syscall.Read(fd, buf[pos:])
		if e == syscall.EINTR {
			continue
		}
		if count <= 0 {
			break
		}
		pos += count
	}
	head, response, found := strings.Cut(string(buf[:pos]), "\r\n\r\n")
	if !found || len(head) < 12 {
		log("incomplete HTTP response " + number(pos))
		return 0, ""
	}
	for _, line := range strings.Split(head, "\r\n") {
		if strings.HasPrefix(strings.ToLower(line), "set-cookie:") {
			item, _, _ := strings.Cut(strings.TrimSpace(line[11:]), ";")
			k, v, ok := strings.Cut(item, "=")
			if ok {
				cookies[k] = v
			}
		}
	}
	code := 0
	for _, c := range head[9:12] {
		code = code*10 + int(c-'0')
	}
	log("NDM " + path + " HTTP " + number(code))
	return code, response
}

func waitFor522() {
	waitForPanel("5.02.C.2.0-1")
}

func waitForPanel(version string) {
	ready := false
	for i := 0; i < 100; i++ {
		delay()
		st, _ := localPost("/auth", "", false)
		if st == 0 || st == 503 {
			continue
		}
		guard(st == 200 || st == 204, "factory panel session required")
		code, s := localPost("/rci/", `{"show":{"version":{}}}`, false)
		if code == 200 && strings.Contains(s, version) {
			ready = true
			break
		}
	}
	guard(ready, "expected KN-1213 NDM "+version)
}
