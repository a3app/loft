//go:build !windows

package protect

import "runtime"

// physicalFromRoutes reads the OS routing table; other systems return empty.
func physicalFromRoutes() string {
	switch runtime.GOOS {
	case "darwin":
		return darwinPhysical()
	case "linux", "android":
		return linuxPhysical()
	default:
		return ""
	}
}

func UplinkKey() string { return Bound() }
