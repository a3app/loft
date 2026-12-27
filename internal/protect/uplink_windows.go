package protect

import (
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getIPForwardTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetIpForwardTable")

// MIB_IPFORWARDROW consists of 14 DWORDs on both 32- and 64-bit Windows.
// From Vista onward, Metric1 includes the cost of the interface.
type ipv4Route struct {
	dest, mask, policy, nextHop, index, kind uint32
	proto, age, nextHopAS, metric            uint32
	_                                        [4]uint32
}

func windowsRoutes() []ipv4Route {
	size := uint32(4096)
	for tries := 0; tries < 3 && size >= 4 && size <= 64<<20; tries++ {
		buf := make([]uint32, (size+3)/4)
		rc, _, _ := getIPForwardTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
		if rc == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue // The table may grow between calls.
		}
		// MIB_IPFORWARDTABLE starts with a DWORD count, then the rows.
		const words = int(unsafe.Sizeof(ipv4Route{}) / unsafe.Sizeof(buf[0]))
		if rc != 0 || buf[0] == 0 || buf[0] > uint32((len(buf)-1)/words) {
			return nil
		}
		return unsafe.Slice((*ipv4Route)(unsafe.Pointer(&buf[1])), buf[0])
	}
	return nil
}

func pickWindowsRoute(rows []ipv4Route, resolve func(int) string) string {
	name, _ := defaultRoute(rows, resolve)
	return name
}

func defaultRoute(rows []ipv4Route, resolve func(int) string) (string, ipv4Route) {
	var selected ipv4Route
	const invalid = 2 // MIB_IPROUTE_TYPE_INVALID
	best, metric := "", ^uint32(0)
	for _, row := range rows {
		if row.dest != 0 || row.mask != 0 || row.index == 0 || row.kind == invalid || row.metric >= metric {
			continue
		}
		name := resolve(int(row.index))
		if name == "" || tunnelIface(name) {
			continue
		}
		selected = row
		best, metric = name, row.metric
	}
	return best, selected
}

func physicalFromRoutes() string {
	name, _ := desktopRoute()
	return name
}

func desktopRoute() (string, ipv4Route) {
	return defaultRoute(windowsRoutes(), func(index int) string {
		ifi, err := net.InterfaceByIndex(index)
		if err != nil || ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 || firstIPv4(ifi) == nil {
			return ""
		}
		return ifi.Name
	})
}

func UplinkKey() string {
	name, r := desktopRoute()
	if name == "" {
		return ""
	}
	iface, err := net.InterfaceByIndex(int(r.index))
	if err != nil {
		return ""
	}
	g := r.nextHop
	return fmt.Sprintf("if=%d ip=%s gateway=%s", r.index, firstIPv4(iface), net.IPv4(byte(g), byte(g>>8), byte(g>>16), byte(g>>24)))
}
