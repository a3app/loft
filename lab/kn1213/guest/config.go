//go:build linux && mipsle && kn1213_lab && kn1213_update && kn1213_config

package main

import "strings"

// Only the emulator's own factory panel. Never dump a complete configuration.
func cli(command string) {
	code, body := localPost("/rci/", `{"parse":"`+command+`"}`, false)
	for i := 0; i < 60 && code == 200 && strings.Contains(body, `"continued"`); i++ {
		delay()
		code, body = localPost("/rci/", "", false)
	}
	guard(code == 200, "RCI "+command+" unavailable")
	flat := strings.Join(strings.Fields(body), " ")
	log("config " + command + " => " + flat[:min(len(flat), 650)])
	guard(!strings.Contains(flat, `"error"`) && !strings.Contains(flat, `"continued"`), "RCI refused "+command)
}

func inspectConfig() {
	cli("show rc opkg")
	code, data := localPost("/rci/", `{"show":{"rc":{"opkg":{}}}}`, false)
	guard(code == 200 && strings.Contains(data, `"opkg"`), "OPKG query failed")
	log("rc opkg " + strings.Join(strings.Fields(data[:min(len(data), 500)]), " "))
	mounts := read("/proc/mounts")
	for _, line := range strings.Split(mounts, "\n") {
		if strings.Contains(line, " /opt ") {
			log("mounted " + line)
		}
	}
	if !strings.Contains(mounts, " /opt ") {
		log("no /opt mount")
	}
	if read("/tmp/loft-restore.started") == "loft-lab-start\n" {
		log("OPKG startup callback observed")
	}
}

func configure() {
	inspectConfig()
	cli("opkg disk LOFTLAB:")
	cli("opkg initrc " + initPath)
	cli("system configuration save")
	for i := 0; i < 10; i++ {
		delay()
	}
	inspectConfig()
}

func init() {
	beforeUpgrade = configure
	configProbe = func(mode string) bool {
		if mode != "LOFT-CONFIG" && mode != "LOFT-OBSERVE" {
			return false
		}
		waitFor522()
		log("NDM 5.2.2 active " + mode)
		if mode == "LOFT-CONFIG" {
			configure()
		} else {
			inspectConfig()
		}
		for i := 0; i < 12; i++ {
			delay()
		}
		inspectConfig()
		log("LAB-COMPLETE")
		return true
	}
}
