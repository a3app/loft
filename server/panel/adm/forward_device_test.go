package adm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/forward"
)

func TestDeviceOwnershipAndHistory(t *testing.T) {
	o, _ := nodeSetup(t)
	o.ForwardBinds = []forward.Bind{{IP: "192.0.2.10", Name: "WAN"}}
	n, err := o.NetworkGet()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(o.Dir, "network.conf"), []byte(n.Text+"\nconfig member alice-phone multi enable 3\n"), 0640); err != nil {
		t.Fatal(err)
	}
	left := forward.Device{ID: "dv1-" + strings.Repeat("a", 40), Member: "alice-phone", Platform: "Windows", IP: "10.77.0.11"}
	right := forward.Device{ID: "dv1-" + strings.Repeat("b", 40), Member: "bob", Platform: "Android", IP: "10.77.0.12"}
	data, _ := json.Marshal(map[string]any{"at": time.Now(), "members": []forward.Device{right}, "devices": []forward.Device{left, right}})
	path := filepath.Join(o.Dir, "node-status.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := o.Forwards(t.Context())
	if err != nil || len(v.Devices) != 2 || v.Devices[0].Online || !v.Devices[1].Online {
		t.Fatalf("inventory %+v: %v", v.Devices, err)
	}
	r := forward.Rule{ID: "desk", Kind: "both", On: true, From: 13389, To: 3389, Bind: o.ForwardBinds[0].IP, Member: left.Member, Access: "ip", Sources: []string{"192.0.2.1"}}
	apply := func() error {
		return o.ApplyForwards(t.Context(), forward.Apply{Config: forward.Config{Rules: []forward.Rule{r}}, Base: v.Base})
	}
	for _, bad := range []string{"", "no-such-id", "dv1-" + strings.Repeat("c", 40), right.ID} {
		r.Device = bad
		if apply() == nil {
			t.Fatalf("invalid target accepted %q", bad)
		}
	}
	r.Device = left.ID
	if err = apply(); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	v, err = o.Forwards(t.Context())
	if err != nil || len(v.Devices) != 1 || v.Devices[0].Online || v.Rules[0].Device != left.ID {
		t.Fatalf("restored rule: %+v %v", v, err)
	}
	r.On = false
	if err = apply(); err != nil {
		t.Fatal(err)
	}
}
