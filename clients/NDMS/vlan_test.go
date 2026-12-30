package ndms

import (
	"slices"
	"testing"
)

func TestVLANRoutes(t *testing.T) {
	old := []string{"10.77.10.0/24", "10.77.20.0/24"}
	next := []string{"10.77.10.0/24", "10.77.30.0/24", "10.77.30.0/24"}
	lines, err := segmentLines("OpkgTun0", old, next)
	if err != nil || !slices.Equal(lines, []string{"no ip route 10.77.20.0/24 OpkgTun0", "ip route 10.77.10.0/24 OpkgTun0", "ip route 10.77.30.0/24 OpkgTun0"}) {
		t.Fatal(lines, err)
	}
	for _, s := range []string{"0.0.0.0/0", "::/0", "10.0.0.2/24", "10.0.0.0/24\nsystem configuration save"} {
		if _, err := segmentLines("OpkgTun0", nil, []string{s}); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
