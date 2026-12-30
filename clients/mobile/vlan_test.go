package mobile

import (
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
	"testing"
)

func TestVLANMobileSnapshot(t *testing.T) {
	st := wire.Status{IP: "10.0.10.9", VLAN: 10, NoNative: true, OverlayPrefix: 23, ExtraVLANs: []wire.VLANAddress{{VLAN: 20, IP: "10.0.20.9", Prefix: 24}}}
	transport.RememberVis(st)
	defer transport.RememberVis(wire.Status{})
	e := NewEngine()
	s := e.Snapshot()
	if s.Prefix != 23 || s.Routes != "10.0.20.0/24" || s.VLANs != "10@10.0.10.9/23,20@10.0.20.9/24" {
		t.Fatal(s.Prefix, s.Routes, s.VLANs)
	}
	st.NoNative = false
	st.ExtraVLANs = nil
	transport.RememberVis(st)
	if s = e.Snapshot(); s.Routes != "" || s.VLANs != "" {
		t.Fatal("stale VLAN routes")
	}
}
