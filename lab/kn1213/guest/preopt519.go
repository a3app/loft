//go:build linux && mipsle && kn1213_lab && kn1213_update && kn1213_preopt && !kn1213_config

package main

import "strings"

// The upload client is a test instrument inside the isolated guest. It never
// mounts /opt or runs an installer. Compare the console with the factory RCI
// using only the version of a bundled program, without starting a network test.
func init() {
	beforeUpgrade = func() {
		guard(strings.TrimSpace(read("/sys/bus/usb/devices/1-1/serial")) == "LOFT-UPDATE", "lab update only")
		code, data := localPost("/rci/", `{"show":{"rc":{"opkg":{}}}}`, false)
		guard(code == 200 && strings.Contains(data, "0dd49727-37f6-4437-8853-36530b6d0757:") &&
			strings.Contains(data, "/opt/etc/initrc"), "saved OPKG values missing")
		code, data = localPost("/rci/", `{"parse":"show rc schedule"}`, false)
		guard(code == 200 && strings.Contains(data, "LoftLab"), "saved schedule missing")
		mounts := read("/proc/mounts")
		guard(mounts != "" && len(mounts) < 4096 && !strings.Contains(mounts, " /opt "), "unexpected mounts")
		log("saved disk, initrc and LoftLab schedule found before upgrade, no /opt")
		code, data = localPost("/rci/", `{"parse":"exec /usr/bin/iperf3 --version"}`, false)
		// A continuation or an HTTP 200 alone does not confirm program output.
		result := "no version in reply"
		if strings.Contains(data, "iperf 3.19") {
			result = "iperf 3.19"
		}
		log("local version probe HTTP " + number(code) + " => " + result)
	}
}
