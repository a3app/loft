//go:build linux && mipsle && kn1213_lab && kn1213_tree && kn1213_gate

package main

import (
	_ "embed"
	"strings"
	"syscall"
)

// Diagnostic control only. The stock OS does not have this early reader.
// Never interpret a config string as a command or run a different USB file.
//
//go:embed loft-restore
var expectedEntry string

func init() {
	configuredBoot = func(mode, node string) {
		guard(mode == "LOFT-GATE", "need local gate fixture")
		waitFor522()
		code, body := localPost("/rci/", `{"show":{"rc":{"opkg":{}}}}`, false)
		guard(code == 200, "configuration read failed")
		rc := strings.Join(strings.Fields(body), " ")
		log("rc opkg " + rc[:min(len(rc), 500)])
		if rc == `{ "show": { "rc": { "opkg": { } } } }` {
			log("empty OPKG configuration, no restore")
			log("LAB-COMPLETE")
			return
		}
		guard(rc == `{ "show": { "rc": { "opkg": { "disk": { "disk": "LOFTLAB:" }, "initrc": { "path": "/opt/etc/loft-restore" } } } } }`, "unexpected lab configuration")
		guard(read("/tmp/loft-restore.started") == "" && !strings.Contains(read("/proc/mounts"), " /opt "), "already started")
		log("diagnostic reader acting on saved OPKG settings")
		recoverTree = loadTree
		stage(node)
		guard(active >= 0, "missing snapshot")
		validateFixture("LOFT-RESTORE")
		var st syscall.Stat_t
		guard(syscall.Lstat("/opt/etc", &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFDIR, "unsafe etc")
		guard(syscall.Lstat(initPath, &st) == syscall.ENOENT, "entry already present")
		file := lookup(lookup(2, "etc"), "loft-restore")
		guard(le16(inode(file)) == 0100755, "invalid entry mode")
		copytree(file, initPath, 1)
		guard(read(initPath) == expectedEntry, "wrong OPKG entry")
		if err := syscall.Unlink("/opt/var/run/loft-ndms.pid"); err != nil && err != syscall.ENOENT {
			stop("stale PID")
		}
		launchService(true)
		guard(read("/tmp/loft-restore.started") == "loft-lab-start\n", "callback marker missing")
		checkName("C")
		log("LAB-COMPLETE")
	}
}
