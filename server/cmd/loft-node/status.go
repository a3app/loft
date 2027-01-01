package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/server/origin"
)

// status.go holds the files the node shares with loft-panel: it merges the
// panel's lists.conf into the config, reloads the relay allowlist on SIGHUP,
// and writes node-status.json (connected members, live relays) every 5 s.
// A relay is a node that forwards clients to the controller, the node that
// owns the network's members and keys.

// mergeLists adds lists.conf (written by loft-panel) to the lists of
// node.conf; a name in lists.conf replaces the same name.
func mergeLists(dir string, cfg *config.ServerConfig) error {
	m, err := config.LoadLists(filepath.Join(dir, "lists.conf"))
	if err != nil {
		return err
	}
	if len(m) == 0 {
		return nil
	}
	if cfg.Lists == nil {
		cfg.Lists = map[string][]string{}
	}
	for k, v := range m {
		cfg.Lists[k] = v
	}
	return nil
}

// reloadFleet re-reads the relay allowlist from node.conf and lists.conf,
// re-signs both. The rest of node.conf still needs a restart.
func reloadFleet(dir, cfgPath string, cfg *config.ServerConfig) error {
	lists := cfg.Lists
	if cfgPath != "" {
		c, err := config.LoadServer(cfgPath)
		if err != nil {
			return err
		}
		if transport.FleetCtl != nil {
			rk, err := loadRelayKeys(dir, c.Relays)
			if err != nil {
				return err
			}
			if transport.RelayKeys == nil {
				transport.RelayKeys = identity.NewRing()
			}
			transport.RelayKeys.Replace(rk)
			transport.FleetCtl.SetRelays(c.Relays)
		}
		lists = c.Lists
	}
	next := *cfg
	next.Lists = lists
	if err := mergeLists(dir, &next); err != nil {
		return err
	}
	cfg.Lists = next.Lists // the egress rules read these
	origin.ReloadLists(cfg)
	log.Printf("reload: %d lists", len(cfg.Lists))
	return nil
}

// writeNodeStatus keeps dir/node-status.json fresh for the panel: who is
// connected, which relays beat.
func writeNodeStatus(dir string) {
	path := filepath.Join(dir, "node-status.json")
	// Retain verified installations across disconnects and restarts. The
	// helper computes liveness from Members and the timestamp, never this cache.
	var prev struct {
		Devices []forward.Device `json:"devices"`
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &prev)
	}
	for range time.Tick(5 * time.Second) {
		// L3 counters since start: segments resent to members (lost on
		// their side) and l3 messages dropped because they did not decrypt
		// or parse. Growing numbers point at a lossy member link.
		openErr, splitErr := transport.L3RecvErrors()
		st := struct {
			Devices    []forward.Device      `json:"devices,omitempty"`
			At         time.Time             `json:"at"`
			Members    []transport.Peer      `json:"members"`
			Relays     []transport.LiveRelay `json:"relays"`
			L3Resends  uint64                `json:"l3_resends"`
			L3BadOpen  uint64                `json:"l3_bad_open"`
			L3BadSplit uint64                `json:"l3_bad_split"`
			L3OOOKept  uint64                `json:"l3_ooo_kept"`
			L3OOODrop  uint64                `json:"l3_ooo_dropped"`
			L3DupData  uint64                `json:"l3_dup_data"`
		}{At: time.Now().UTC(), Members: []transport.Peer{}, Relays: []transport.LiveRelay{},
			L3Resends: transport.L3Resends(), L3BadOpen: openErr, L3BadSplit: splitErr}
		st.L3OOOKept, st.L3OOODrop, st.L3DupData = transport.L3UplinkStats()
		if o := transport.NetSwitch(); o != nil {
			st.Members = o.Peers()
			seen := map[[2]string]bool{}
			keep := func(d forward.Device) {
				key := [2]string{d.Member, d.ID}
				if seen[key] || !forward.ValidDevice(d.ID) {
					return
				}
				if m := o.N().MemberByID(d.Member); m == nil || !m.Authorized {
					return
				}
				seen[key] = true
				d.Online = false
				st.Devices = append(st.Devices, d)
			}
			for _, p := range st.Members {
				keep(forward.Device{Member: p.Member, ID: p.Device, Platform: p.Platform, IP: p.IP})
			}
			// Most recently active first. Rules survive history eviction.
			for _, d := range prev.Devices {
				if len(st.Devices) >= 512 {
					break
				}
				keep(d)
			}
			prev.Devices = st.Devices
		}
		if transport.FleetCtl != nil {
			st.Relays = transport.FleetCtl.Live()
		}
		b, _ := json.Marshal(st)
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o644); err == nil {
			os.Rename(tmp, path)
		} else {
			fmt.Fprintln(os.Stderr, "node-status:", err)
		}
	}
}
