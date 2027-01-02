//go:build linux && mipsle && kn1213_lab && kn1213_update

package main

import (
	"strings"
	"syscall"
)

var configProbe func(string) bool
var beforeUpgrade func()

func init() {
	extraScenario = func(mode, node string) bool {
		guard(strings.Contains(read("/proc/mtd"), "Firmware_2") && strings.Contains(read("/sys/class/block/sda/device/model"), "QEMU"), "no lab NOR")
		if configProbe != nil && configProbe(mode) {
			return true
		}
		guard(mode == "LOFT-UPDATE", "update fixture required")
		runUpdate(node)
		return true
	}
}

func runUpdate(node string) {
	log("checking offline update input")
	var err error
	disk, err = syscall.Open(node, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	must(err, "read-only update media")
	defer syscall.Close(disk)
	guard(string(bytesAt(0, 4)) == "\x27\x05\x19\x56" && string(bytesAt(0x170000, 4)) == "hsqs", "vendor file required")
	guard(strings.Contains(read("/proc/net/fib_trie"), "192.168.1.1"), "private lab address not ready")
	log("confirmed vendor file and private interface")
	ready := false
	for i := 0; i < 90; i++ {
		if i%10 == 0 {
			log("checking factory session " + number(i))
		}
		st, _ := localPost("/auth", "", false)
		if st == 0 || st == 503 {
			delay()
			continue
		}
		guard(st == 200 || st == 204, "factory session unavailable")
		status, body := localPost("/rci/", `{"show":{"version":{}}}`, false)
		if status == 200 && strings.Contains(body, "5.01.C.9.0-3") {
			log("NDM 5.1.9 active")
			ready = true
			break
		}
		if status == 401 || status == 403 {
			log("denied " + body[:min(len(body), 160)])
			stop("requires factory login")
		}
		delay()
	}
	guard(ready, "factory panel unavailable")
	if beforeUpgrade != nil {
		beforeUpgrade()
	}
	for _, part := range []string{"flash:", "ndm:"} {
		_, body := localPost("/rci/", `{"ls":{"path":"`+part+`"}}`, false)
		if strings.Contains(body, `"firmware"`) {
			log("firmware listed in " + part)
		}
	}
	status, resp := localPost("/rci/", `{"put":{"filename":"flash:firmware","size":`+number(fwLength)+`}}`, false)
	just := strings.NewReplacer(" ", "", "\r", "", "\n", "", "\t", "").Replace(resp)
	_, port, ok := strings.Cut(just, `"port":"`)
	port = strings.TrimLeft(port, `"`)
	digits := ""
	for _, c := range port {
		if c < '0' || c > '9' {
			break
		}
		digits += string(c)
	}
	if !ok || len(digits) < 1 || len(digits) > 24 || status != 200 {
		log("no transfer id")
		stop("NDM declined upload")
	}
	log("NDM accepted file transfer")
	data := "--LoftUpdateBoundary\r\nContent-Disposition: form-data; name=\"port\"\r\n\r\n" + digits + "\r\n--LoftUpdateBoundary\r\nContent-Disposition: form-data; name=\"Filedata\"; filename=\"firmware.bin\"\r\nContent-Type: application/octet-stream\r\n\r\n"
	status, resp = localPost("/fui", data, true)
	log("FUI result " + resp[:min(160, len(resp))])
	for i := 0; i < 180; i++ {
		delay()
		code, result := localPost("/rci/put", "", false)
		more := strings.Contains(result, "continued")
		if i == 0 || !more || strings.Contains(result, "error") {
			log("NDM transfer status " + result[:min(1024, len(result))])
		}
		if code == 0 && i < 4 {
			continue
		}
		if code != 200 || strings.Contains(result, `"error"`) {
			break
		}
		if !more {
			if status == 200 && strings.Contains(result, "firmware update done.") && !strings.Contains(result, "failed") {
				log("NDM upload complete, requesting regular reboot")
				localPost("/rci/", `{"system":{"reboot":{}}}`, false)
				for i := 0; i < 90; i++ {
					delay()
				}
			}
			break
		}
	}
	log("LAB-COMPLETE")
}
