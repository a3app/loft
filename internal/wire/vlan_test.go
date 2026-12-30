package wire

import (
	"bytes"
	"slices"
	"testing"
)

func TestVLANStatusExtension(t *testing.T) {
	s := Status{IP: "10.0.10.8", VLAN: 10, Gateway: "10.0.10.1", OverlayPrefix: 24, Caps: NodeCaps}
	base := s.Encode()
	s.NoNative = true
	s.ExtraVLANs = []VLANAddress{{VLAN: 20, IP: "10.0.20.8", Prefix: 23, Gateway: "10.0.20.1"}, {VLAN: 4094, IP: "10.0.30.9", Prefix: 24}}
	b := s.Encode()
	if !bytes.HasPrefix(b, base) || !MemberCaps.Has(CapMultiVLAN) {
		t.Fatal("old status prefix or new capability missing")
	}
	st, err := DecodeStatus(b)
	if err != nil || !slices.Equal(st.ExtraVLANs, s.ExtraVLANs) || !st.NoNative || !st.OwnsAddress("10.0.30.9") {
		t.Fatal(st.ExtraVLANs, err)
	}
	old, err := DecodeStatus(base)
	if err != nil || old.NoNative || len(old.ExtraVLANs) != 0 || old.IP != s.IP {
		t.Fatal(err)
	}
	for k := len(base) + 2; k < len(b); k++ {
		if _, err := DecodeStatus(b[:k]); err == nil {
			t.Fatalf("truncated lease accepted at %d", k)
		}
	}
	for _, bad := range []VLANAddress{{VLAN: 10, IP: "10.0.1.8", Prefix: 24}, {VLAN: 20, IP: s.IP, Prefix: 24}, {VLAN: 20, IP: "10.0.1.8", Prefix: 8}} {
		s.ExtraVLANs = []VLANAddress{bad}
		if _, err := DecodeStatus(s.Encode()); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
