package adm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/netconf"
)

func (o *Ops) forwardFile() string { return filepath.Join(o.etc(), forward.File) }
func (o *Ops) readForwards() (forward.Config, []byte, error) {
	var c forward.Config
	b, err := os.ReadFile(o.forwardFile())
	if os.IsNotExist(err) {
		return c, nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, b, err
}

// The helper runs with PrivateNetwork=true. Query the host, as Net does,
// otherwise the only interface we see is the helper's private loopback.
func (o *Ops) forwardAddresses(ctx context.Context) ([]forward.Bind, error) {
	if o.ForwardBinds != nil {
		return o.ForwardBinds, nil
	}
	data, err := o.host(ctx, "ip", "-j", "addr", "show")
	if err != nil {
		return nil, err
	}
	var devs []ipAddr
	if err := json.Unmarshal([]byte(data), &devs); err != nil {
		return nil, err
	}
	channels, err := o.readChans()
	if err != nil {
		return nil, err
	}
	var out []forward.Bind
	for _, dev := range devs {
		if dev.LinkType == "loopback" || dev.Operstate == "DOWN" {
			continue
		}
		name := dev.IfName
		for _, ch := range channels.Channels {
			if ch.Dev == dev.IfName {
				if !ch.Accept || !ch.On {
					name = ""
				} else {
					name = ch.Name
				}
			}
		}
		if name == "" {
			continue
		}
		for _, a := range dev.AddrInfo {
			ip := net.ParseIP(a.Local)
			if a.Family != "inet" || a.Scope != "global" || ip.To4() == nil || !ip.IsGlobalUnicast() {
				continue
			}
			out = append(out, forward.Bind{IP: ip.String(), Name: name})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return !net.ParseIP(out[i].IP).IsPrivate() && net.ParseIP(out[j].IP).IsPrivate() })
	return out, nil
}

func (o *Ops) Forwards(ctx context.Context) (forward.View, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c, b, err := o.readForwards()
	if err != nil {
		return forward.View{}, err
	}
	binds, err := o.forwardAddresses(ctx)
	if err != nil {
		return forward.View{}, err
	}
	v := forward.View{Devices: o.forwardDevices(c.Rules), Rules: c.Rules, Base: sum(b), Binds: binds, Panel: c.Panel}
	if st, err := os.Stat(filepath.Join(o.Dir, "forward-status.json")); err == nil && time.Since(st.ModTime()) < 10*time.Second && st.Size() < 256<<10 {
		if b, err := os.ReadFile(filepath.Join(o.Dir, "forward-status.json")); err == nil {
			_ = json.Unmarshal(b, &v.Status)
		}
	}
	return v, nil
}

func (o *Ops) ApplyForwards(ctx context.Context, in forward.Apply) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	previous, before, err := o.readForwards()
	if err != nil {
		return err
	}
	if in.Base != sum(before) {
		return errors.New("rules changed, reload the page")
	}
	site, err := o.currentSite()
	if err != nil {
		return err
	}
	in.Panel = firstNonEmpty(site.Panel, site.Node)
	in.Local = site.Listen
	in.PanelPort = site.PanelPort
	if err := forward.Validate(in.Rules, site.Node, in.Panel); err != nil {
		return err
	}
	n, err := netconf.LoadDir(o.Dir)
	if err != nil {
		return err
	}
	addresses, err := o.forwardAddresses(ctx)
	if err != nil {
		return err
	}
	devices := o.forwardDevices(previous.Rules)
	for _, r := range in.Rules {
		if r.Device != "" && !slices.ContainsFunc(devices, func(d forward.Device) bool { return d.Member == r.Member && d.ID == r.Device }) {
			return fmt.Errorf("%s: unknown device for this member", r.ID)
		}
		// An unavailable interface or removed member on a different rule
		// must not prevent the owner from disabling a publication.
		if !r.On || slices.ContainsFunc(previous.Rules, func(old forward.Rule) bool {
			return old.ID == r.ID && reflect.DeepEqual(r, old) && (r.Kind != "https" || previous.Pairs[r.Cert] == in.Pairs[r.Cert] || in.Check)
		}) {
			continue
		}
		if usesSSTPPort(r) && o.accelInstalled() {
			return fmt.Errorf("%s: TCP port %d is reserved for SSTP", r.ID, sstpPort)
		}
		if _, _, err := forward.Target(n, r); err != nil {
			return fmt.Errorf("%s: %w", r.ID, err)
		}
		if !slices.ContainsFunc(addresses, func(a forward.Bind) bool { return a.IP == r.Bind }) {
			return fmt.Errorf("unavailable input address %s", r.Bind)
		}
		if r.Login() {
			h, _, e := net.SplitHostPort(in.Local)
			if e != nil || !net.ParseIP(h).IsLoopback() || !forward.HostOK(in.Panel) {
				return errors.New("web login needs HTTPS panel and local panel listener")
			}
		}
		if r.Kind == "https" && !in.Check {
			if _, err := in.Pairs[r.Cert].Certificate(r.Domain); err != nil {
				return fmt.Errorf("%s: %w", r.Domain, err)
			}
		}
	}
	if in.Check {
		return nil
	}
	body, err := json.Marshal(in.Config)
	if err != nil {
		return err
	}
	oldHTTP, err := renderForwardHTTP(previous, site.Listen)
	if err != nil {
		return err
	}
	newHTTP, err := renderForwardHTTP(in.Config, site.Listen)
	if err != nil {
		return err
	}
	// Test and reload the frontend before exposing the new table to the
	// node. No nginx reload is needed for a TCP/UDP or SNI-only change.
	changed := false
	if oldHTTP != newHTTP {
		changed, err = o.writeSiteBody(RenderSite(site) + newHTTP)
		if err == nil && changed {
			err = o.reloadNginx(ctx)
		}
	}
	if err == nil {
		err = o.writeTLS(o.forwardFile(), body)
	}
	if err != nil && changed {
		if _, restore := o.writeSiteBody(RenderSite(site) + oldHTTP); restore != nil {
			return errors.Join(err, restore)
		}
		return errors.Join(err, o.reloadNginx(ctx))
	}
	return err
}

// Only validated DNS names become nginx tokens. The bridge has no API or panel
// routes. Override the address headers even if the request supplied them.
func renderForwardHTTP(c forward.Config, listen string) (string, error) {
	names := map[string]bool{}
	for _, r := range c.Rules {
		if r.On && (r.Redirect || r.Kind == "http" && r.From == 80) {
			if !forward.HostOK(r.Domain) {
				return "", errors.New("invalid forwarding domain")
			}
			names[r.Domain] = true
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	var sorted []string
	for k := range names {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	return fmt.Sprintf(`
server {
 listen 80;
 server_name %s;
 location /.well-known/acme-challenge/ {
  proxy_pass http://%s;
  proxy_set_header Host 127.0.0.1;
 }
 location / {
  proxy_pass http://%s;
  proxy_http_version 1.1;
  proxy_set_header Host $http_host;
  proxy_set_header X-Loft-Address $server_addr;
  proxy_set_header X-Loft-Source $remote_addr;
  proxy_set_header Upgrade $http_upgrade;
  proxy_set_header Connection "upgrade";
  proxy_request_buffering off;
  proxy_buffering off;
  client_max_body_size 0;
 }
}
`, strings.Join(sorted, " "), listen, forward.HTTPBridge), nil
}

// A device can be selected offline. Never infer ownership from a name, an
// address, or a legacy instance ID. Keep old bindings editable after restore.
func (o *Ops) forwardDevices(rules []forward.Rule) []forward.Device {
	var snapshot struct {
		At      time.Time        `json:"at"`
		Members []forward.Device `json:"members"`
		Devices []forward.Device `json:"devices"`
	}
	if raw, err := os.ReadFile(filepath.Join(o.Dir, "node-status.json")); err == nil {
		if err := json.Unmarshal(raw, &snapshot); err != nil {
			snapshot.Members = nil
			snapshot.Devices = nil
		}
	}
	var out []forward.Device
	seen := map[[2]string]bool{}
	add := func(d forward.Device, online bool) {
		key := [2]string{d.Member, d.ID}
		if !forward.ValidDevice(d.ID) || seen[key] || d.Member == "" {
			return
		}
		seen[key] = true
		d.Online = online
		out = append(out, d)
	}
	fresh := time.Since(snapshot.At) < time.Minute
	for _, d := range snapshot.Members {
		add(d, fresh)
	}
	for _, d := range snapshot.Devices {
		add(d, false)
	}
	for _, r := range rules {
		add(forward.Device{Member: r.Member, ID: r.Device}, false)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Member < out[j].Member || out[i].Member == out[j].Member && out[i].ID < out[j].ID
	})
	return out
}

func usesSSTPPort(r forward.Rule) bool {
	return r.On && r.Kind != "udp" && r.Kind != "ip" && r.From <= sstpPort && r.End() >= sstpPort
}
