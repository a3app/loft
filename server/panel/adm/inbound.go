package adm

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/trojan"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/proxyin"
)

const ssMethod = "2022-blake3-aes-128-gcm"

// SS-2022 multi-user profiles carry a common server key and a separate
// identity key. Neither value is used for the internal Loft relay.
func ssKey() string {
	var key [16]byte
	rand.Read(key[:])
	return base64.StdEncoding.EncodeToString(key[:])
}
func issueInbound(proto string, clients map[string]string) (string, error) {
	switch proto {
	case "vless":
		return newUUIDv4()
	case "trojan", "sstp":
		return rand.Text(), nil
	case "ss":
		for _, p := range clients {
			common, _, ok := strings.Cut(p, ":")
			if !ok {
				return "", errors.New("invalid SS-2022 credential")
			}
			return common + ":" + ssKey(), nil
		}
		return ssKey() + ":" + ssKey(), nil
	}
	return "", errors.New("unknown inbound protocol")
}

var inboundProtocols = []string{"vless", "trojan", "ss"}

func (o *Ops) inboundFile(proto, suffix string) string {
	return filepath.Join(o.vlessDir(), proto+suffix)
}
func (o *Ops) accountFile(proto string) string {
	return filepath.Join(firstNonEmpty(o.Etc, o.sys("/etc/loft")), proxyin.File(proto))
}
func inboundUser(id string) string { return hex.EncodeToString([]byte(id)) + "@loft" }

func (o *Ops) inboundClients(proto string) (map[string]string, error) {
	clients := map[string]string{}
	data, err := os.ReadFile(o.inboundFile(proto, "-clients.json"))
	if errors.Is(err, os.ErrNotExist) {
		return clients, nil
	}
	if err != nil {
		return nil, err
	}
	if proto == "vless" {
		var doc vlessClientsDoc
		if err = json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		for _, r := range doc.Clients {
			if clients[r.ID] != "" || !vlessUUID.MatchString(r.UUID) {
				return nil, errors.New("invalid VLESS account")
			}
			clients[r.ID] = strings.ToLower(r.UUID)
		}
	} else if err = json.Unmarshal(data, &clients); err != nil || clients == nil {
		return nil, fmt.Errorf("invalid %s accounts", proto)
	}
	seen := map[string]bool{}
	for id, p := range clients {
		if !memberID.MatchString(id) || len(p) < 16 || seen[p] {
			return nil, fmt.Errorf("invalid %s account", proto)
		}
		seen[p] = true
	}
	return clients, nil
}

func inboundLink(proto, host, id, pass string, v vlessFile) string {
	if pass == "" || host == "" {
		return ""
	}
	switch proto {
	case "vless":
		return vlessShare(v, host, pass, id)
	case "sstp":
		return sstpLink(host, id, pass)
	case "trojan":
		q := url.Values{"security": {"tls"}, "type": {"tcp"}, "sni": {host}}
		return "trojan://" + url.User(pass).String() + "@" + net.JoinHostPort(host, "4434") + "?" + q.Encode() + "#" + url.PathEscape(id)
	case "ss":
		return "ss://" + url.UserPassword(ssMethod, pass).String() + "@" + net.JoinHostPort(host, "8388") + "#" + url.PathEscape(id)
	}
	return ""
}

func (o *Ops) proxyConfig(proto string, v vlessFile, clients map[string]string) (map[string]any, error) {
	if proto == "vless" {
		return vlessConfig(v, clients), nil
	}
	conf := map[string]any{"log": map[string]any{"loglevel": "warning"}, "inbounds": []any{}}
	// An installed component with no subscribers must never accept anonymous traffic.
	if len(clients) == 0 {
		return conf, nil
	}
	var users []any
	var serverKey string
	for _, id := range sortedKeys(clients) {
		u := map[string]any{"email": inboundUser(id), "password": clients[id]}
		if proto == "ss" {
			common, key, ok := strings.Cut(clients[id], ":")
			if !ok || (serverKey != "" && common != serverKey) {
				return nil, errors.New("inconsistent SS-2022 credentials")
			}
			serverKey = common
			u["password"] = key
		}
		users = append(users, u)
	}
	settings := map[string]any{"clients": users}
	in := map[string]any{"tag": proto + "-in", "listen": "0.0.0.0", "settings": settings}
	if proto == "ss" {
		in["protocol"] = "shadowsocks"
		in["port"] = 8388
		settings["network"] = "tcp,udp"
		settings["method"] = ssMethod
		settings["password"] = serverKey
	} else {
		dir := filepath.Join(filepath.Dir(o.accountFile(proto)), "tls")
		cert, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
		if err != nil {
			return nil, err
		}
		key, err := os.ReadFile(filepath.Join(dir, "privkey.pem"))
		if err != nil {
			return nil, err
		}
		if _, err = tls.X509KeyPair(cert, key); err != nil {
			return nil, fmt.Errorf("trojan TLS: %w", err)
		}
		// DynamicUser gets only this unit's root-only config via LoadCredential.
		// A renewed node certificate changes the config and triggers a restart.
		pem := func(data []byte) []string { return strings.Split(strings.TrimSpace(string(data)), "\n") }
		pair := map[string]any{"certificate": pem(cert), "key": pem(key), "oneTimeLoading": true}
		in["protocol"] = "trojan"
		in["port"] = 4434
		in["streamSettings"] = map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{"certificates": []any{pair}}}
	}
	conf["inbounds"] = []any{in}
	return conf, nil
}

// Build one outbound per authenticated identity. A client credential alone
// cannot be used on the loopback transport. No default route to the host.
func routeInbound(conf map[string]any, proto string, clients map[string]string, hashes map[string]string, seed []byte) proxyin.Accounts {
	accounts := proxyin.Accounts{}
	out := []any{map[string]any{"protocol": "blackhole", "tag": "reject"}}
	rules := []any{}
	for _, id := range sortedKeys(clients) {
		h := hmac.New(sha256.New, seed)
		fmt.Fprintf(h, "%s\x00%s\x00%s", proto, id, clients[id])
		token := hex.EncodeToString(h.Sum(nil))
		accounts[trojan.LocalAuth(token)] = proxyin.Account{Member: id, Protocol: proto, KeyHash: hashes[id]}
		tag := "loft-" + inboundUser(id)
		server := map[string]any{"address": "127.0.0.1", "port": 18094, "password": token}
		out = append(out, map[string]any{"tag": tag, "protocol": "trojan", "settings": map[string]any{"servers": []any{server}}, "streamSettings": map[string]any{"network": "tcp", "security": "none"}})
		rules = append(rules, map[string]any{"type": "field", "user": []string{inboundUser(id)}, "outboundTag": tag})
	}
	conf["outbounds"] = out
	conf["routing"] = map[string]any{"rules": rules}
	return accounts
}

type inboundChange struct {
	file          string
	before, after []byte
	table         bool
}
type inboundBatch struct {
	changes []inboundChange
	restart []string
}

func (b *inboundBatch) stage(file string, data []byte, table bool) (bool, error) {
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if bytes.Equal(data, old) {
		return false, nil
	}
	b.changes = append(b.changes, inboundChange{file, old, data, table})
	return true, nil
}
func (o *Ops) stageInbound(b *inboundBatch, proto string, v vlessFile, clients map[string]string) error {
	// Preserve the binding across restarts and package reinstalls. Replacing
	// a member key invalidates all its proxy credentials, even for a reused ID.
	bindingFile := o.inboundFile(proto, "-bindings.json")
	before := map[string]string{}
	if data, e := os.ReadFile(bindingFile); e == nil {
		if err := json.Unmarshal(data, &before); err != nil {
			return err
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	hashes := map[string]string{}
	if len(clients) > 0 {
		n, e := netconf.LoadDir(o.Dir)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		for id := range clients {
			hash := before[id]
			if n != nil {
				if m := n.MemberByID(id); m != nil {
					hash = m.KeySHA256
				}
			}
			if prev, bound := before[id]; bound && hash != prev {
				value, issueErr := issueInbound(proto, clients)
				if issueErr != nil {
					return issueErr
				}
				clients[id] = value
			}
			hashes[id] = hash
		}
	}
	if proto == "sstp" {
		return o.stageSSTP(b, clients, hashes)
	}
	conf, err := o.proxyConfig(proto, v, clients)
	if err != nil {
		return err
	}
	seedFile := o.inboundFile(proto, "-local.key")
	seed, err := os.ReadFile(seedFile)
	if errors.Is(err, os.ErrNotExist) {
		seed = make([]byte, 32)
		rand.Read(seed)
		if _, err = b.stage(seedFile, seed, false); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if len(seed) != 32 {
		return fmt.Errorf("invalid %s local key", proto)
	}
	accounts := routeInbound(conf, proto, clients, hashes, seed)
	stage := func(file string, obj any, table bool) (bool, error) {
		data, e := json.MarshalIndent(obj, "", "  ")
		if e != nil {
			return false, e
		}
		return b.stage(file, append(data, '\n'), table)
	}
	if _, err = stage(bindingFile, hashes, false); err != nil {
		return err
	}
	var rows any = clients
	if proto == "vless" {
		if _, err = stage(o.vlessSetFile(), v, false); err != nil {
			return err
		}
		var doc vlessClientsDoc
		for _, id := range sortedKeys(clients) {
			doc.Clients = append(doc.Clients, vlessClientRow{ID: id, UUID: clients[id]})
		}
		rows = doc
	}
	if _, err = stage(o.inboundFile(proto, "-clients.json"), rows, false); err != nil {
		return err
	}
	if _, err = stage(o.accountFile(proto), accounts, true); err != nil {
		return err
	}
	changed, err := stage(o.inboundFile(proto, ".json"), conf, false)
	if changed {
		b.restart = append(b.restart, proto)
	}
	return err
}

func (o *Ops) writeInbound(f inboundChange, data []byte) error {
	if data == nil {
		return os.Remove(f.file)
	}
	if err := os.MkdirAll(filepath.Dir(f.file), 0755); err != nil {
		return err
	}
	if !f.table || o.Root != "" {
		return storeWrite(f.file, data, 0600)
	}
	gid := o.GID
	if gid <= 0 {
		g, err := user.LookupGroup("loft")
		if err != nil {
			return err
		}
		gid, err = strconv.Atoi(g.Gid)
		if err != nil {
			return err
		}
	}
	// Publish only after ownership is correct. A reader must never see
	// the new table as root-only and disconnect all live users.
	tmp, err := os.CreateTemp(filepath.Dir(f.file), ".inbound-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Chown(0, gid); err != nil {
		return err
	}
	if err = tmp.Chmod(0640); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.file)
}
func (o *Ops) restartInbound(ctx context.Context, proto string) error {
	if o.Root != "" {
		return nil
	}
	p := inboundPackage(proto)
	// A periodic certificate or credential refresh must respect an
	// operator's explicit "disable --now".
	active, enabled := o.unitStates(ctx, []string{p.Unit})
	if active[p.Unit] == "inactive" && !enabled[p.Unit] {
		return nil
	}
	for _, args := range [][]string{{"restart", p.Unit}, {"is-active", "--quiet", p.Unit}} {
		if args[0] == "is-active" {
			time.Sleep(500 * time.Millisecond)
		}
		if _, err := o.exec(ctx, "systemd-run", append([]string{"--wait", "--pipe", "--collect", "--quiet", "systemctl"}, args...)...); err != nil {
			return fmt.Errorf("%s %s: %w", p.Unit, args[0], err)
		}
	}
	return nil
}

func (o *Ops) commitInbound(ctx context.Context, b *inboundBatch, start bool) (err error) {
	written, restarted := 0, 0
	defer func() {
		if err == nil {
			return
		}
		for i := written - 1; i >= 0; i-- {
			f := b.changes[i]
			if e := o.writeInbound(f, f.before); e != nil && !os.IsNotExist(e) {
				err = errors.Join(err, e)
			}
		}
		rollback, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, p := range b.restart[:restarted] {
			err = errors.Join(err, o.restartInbound(rollback, p))
		}
	}()
	for _, f := range b.changes {
		written++
		if err = o.writeInbound(f, f.after); err != nil {
			return err
		}
	}
	if start {
		for _, p := range b.restart {
			restarted++
			if err = o.restartInbound(ctx, p); err != nil {
				return err
			}
		}
	}
	return nil
}
func (o *Ops) applyInbound(ctx context.Context, proto string, v vlessFile, clients map[string]string, start bool) error {
	var b inboundBatch
	if err := o.stageInbound(&b, proto, v, clients); err != nil {
		return err
	}
	return o.commitInbound(ctx, &b, start)
}

func (o *Ops) InboundSync(ctx context.Context, r admproto.InboundSync) (admproto.InboundLinks, error) {
	o.vlessMu.Lock()
	defer o.vlessMu.Unlock()
	if r.Members != nil {
		if j, e := o.readJob(); e == nil && j.State == "running" && j.Plan != nil {
			return nil, errors.New("a package job is running: wait for it to finish")
		}
		// Never reconcile a tentative network while NetworkApply is
		// waiting for the node or preparing to roll the files back.
		o.mu.Lock()
		defer o.mu.Unlock()
	}
	links := admproto.InboundLinks{}
	var batch inboundBatch
	var known map[string]bool
	for _, proto := range append(slices.Clone(inboundProtocols), "sstp") {
		p := inboundPackage(proto)
		if !o.packageInstalled(ctx, p) {
			if slices.Contains(r.Require, proto) {
				return nil, fmt.Errorf("package %q is not installed", proto)
			}
			continue
		}
		if o.Root == "" && slices.Contains(r.Require, proto) {
			active, enabled := o.unitStates(ctx, []string{p.Unit})
			if active[p.Unit] == "inactive" && !enabled[p.Unit] {
				return nil, fmt.Errorf("%s is disabled", p.Unit)
			}
		}
		clients, err := o.inboundClients(proto)
		if err != nil {
			return nil, err
		}
		var v vlessFile
		if proto == "vless" {
			v, err = o.readVLESS()
			if errors.Is(err, os.ErrNotExist) && r.Members != nil {
				v, err = newVLESS(vlessPort, vlessDest)
			}
			if err != nil {
				return nil, err
			}
		}
		if r.Members != nil {
			if known == nil {
				n, e := netconf.LoadDir(o.Dir)
				if e != nil {
					return nil, e
				}
				known = map[string]bool{}
				for _, m := range n.Members {
					known[m.ID] = true
					if r.Select == m.ID && slices.Contains(r.Require, "sstp") && m.NoNative {
						return nil, errors.New("SSTP requires an untagged segment")
					}
				}
				if len(r.Require) > 0 && !known[r.Select] {
					return nil, errors.New("unknown member")
				}
			}
			for id := range clients {
				if !known[id] || !slices.Contains(r.Members[id], proto) {
					delete(clients, id)
				}
			}
			for id, list := range r.Members {
				if !known[id] || !slices.Contains(list, proto) || clients[id] != "" {
					continue
				}
				if !memberID.MatchString(id) {
					return nil, errors.New("invalid member id")
				}
				value, issueErr := issueInbound(proto, clients)
				if issueErr != nil {
					return nil, issueErr
				}
				clients[id] = value
			}
			if err = o.stageInbound(&batch, proto, v, clients); err != nil {
				return nil, err
			}
		}
		if pass := clients[r.Select]; pass != "" {
			info, e := o.NodeInfo()
			if e != nil {
				return nil, e
			}
			if info.Host == "" {
				return nil, errors.New("missing node hostname")
			}
			links[proto] = inboundLink(proto, info.Host, r.Select, pass, v)
		}
	}
	if err := o.commitInbound(ctx, &batch, true); err != nil {
		return nil, err
	}
	return links, nil
}
