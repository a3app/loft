//go:build linux && mipsle && kn1213_lab && kn1213_tree && kn1213_ram519

package main

import (
	"strings"
	"syscall"
)

// Use the guest's own RCI before allowing the independent RAM control.
// Never save the configuration, guess a disk type or cover an existing mount.
func ramQuery(query, name string) string {
	code, body := localPost("/rci/", query, false)
	for i := 0; i < 60 && code == 200 && strings.Contains(body, `"continued"`); i++ {
		delay()
		code, body = localPost("/rci/", "", false)
	}
	s := strings.Join(strings.Fields(body), " ")
	log("probe " + name + " HTTP " + number(code) + " => " + s[:min(600, len(s))])
	guard(code == 200 && len(s) > 0 && !strings.Contains(s, `"continued"`), "incomplete "+name)
	return s
}

func ramCLI(cmd string) string {
	return ramQuery(`{"parse":"`+cmd+`"}`, cmd)
}

func ramState(label string) {
	rc := ramQuery(`{"show":{"rc":{"opkg":{}}}}`, "rc "+label)
	mounts := read("/proc/mounts")
	guard(mounts != "" && len(mounts) < 4096, "mount list unavailable")
	for _, line := range strings.Split(mounts, "\n") {
		if strings.Contains(line, " /opt ") || strings.Contains(line, " /tmp ") {
			log(label + " mount " + line)
		}
	}
	guard(rc == `{ "show": { "rc": { "opkg": { } } } }`, "OPKG configuration changed, inspect")
	guard(!strings.Contains(mounts, " /opt "), "NDM mounted /opt, inspect")
	log(label + " empty OPKG, /opt absent")
}

func ramUsage(label string) {
	for _, line := range strings.Split(read("/proc/meminfo"), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") || strings.HasPrefix(line, "Shmem:") || strings.HasPrefix(line, "MemTotal:") {
			log(label + " " + line)
		}
	}
}

func init() {
	configuredBoot = func(mode, node string) {
		guard(mode == "LOFT-RAM519", "RAM519 fixture required")
		waitForPanel("5.01.C.9.0-3")
		log("NDM 5.1.9 active, RAM disk probe")
		ramState("before")
		guard(!strings.Contains(ramCLI("mkdir temp:/LoftLab"), `"error"`), "temp directory unavailable")
		for i, path := range []string{"temp:/", "temp:", "temp:/LoftLab/"} {
			reply := ramCLI("opkg disk " + path)
			for j := 0; j < 5; j++ {
				delay()
			}
			ramState("trial" + number(i+1))
			guard(strings.Contains(reply, "Opkg::Manager") && strings.Contains(reply, `"error"`), "unclassified disk response")
		}
		log("end of OPKG probe, starting independent diagnostic control")
		ramUsage("before-restore")
		recoverTree = loadTree
		stage(node)
		guard(active >= 0, "missing snapshot")
		validateFixture("LOFT-RESTORE")
		guard(syscall.Close(disk) == nil, "close USB")
		for _, line := range strings.Split(read("/proc/mounts"), "\n") {
			if strings.Contains(line, " /opt ") {
				log("control mount " + line)
			}
		}
		guard(strings.Contains(read("/proc/mounts"), "tmpfs /opt tmpfs "), "RAM mount missing")
		if e := syscall.Unlink("/opt/var/run/loft-ndms.pid"); e != nil && e != syscall.ENOENT {
			stop("stale PID")
		}
		launchLoft()
		checkName("C")
		ramUsage("after-start")
		waitForPanel("5.01.C.9.0-3")
		log("NDM 5.1.9 responsive with Loft")
		checkName("C")
		log("LAB-COMPLETE")
	}
}
