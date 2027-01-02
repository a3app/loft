package adm

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/a3app/loft/server/panel/catalog"
	"github.com/a3app/loft/server/sstpin"
)

const sstpPort = 4435
const accelDir = "/opt/loft-accel"
const accelBin = accelDir + "/sbin/accel-pppd"

func inboundPackage(proto string) catalog.Package {
	if proto == "sstp" {
		proto = "sstp-server"
	}
	p, _ := catalog.Find(proto)
	return p
}
func sstpLogin(id, pass string) string {
	// Rotate the login with the secret. An old instance reading an earlier
	// secrets file cannot use the new binding during a credential update.
	sum := sha256.Sum256([]byte("sstp/" + id + "/" + pass))
	return fmt.Sprintf("loft-%x", sum[:10])
}
func sstpLink(host, id, pass string) string {
	return (&url.URL{Scheme: "sstp", User: url.UserPassword(sstpLogin(id, pass), pass), Host: net.JoinHostPort(host, sstpin.Port), Fragment: id}).String()
}

var sstpSecret = regexp.MustCompile("^[A-Za-z0-9]{20,64}$")

func (o *Ops) stageSSTP(b *inboundBatch, clients, hashes map[string]string) error {
	cert := filepath.Join(o.tlsDir(), "fullchain.pem")
	key := filepath.Join(o.tlsDir(), "privkey.pem")
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return fmt.Errorf("SSTP: node TLS certificate: %w", err)
	}
	accounts := sstpin.Accounts{}
	var secrets strings.Builder
	secrets.WriteString("# Managed by Loft\n")
	for _, id := range sortedKeys(clients) {
		pass := clients[id]
		if !sstpSecret.MatchString(pass) || !memberID.MatchString(id) {
			return fmt.Errorf("invalid SSTP account")
		}
		if hashes[id] == "" {
			return fmt.Errorf("SSTP requires a member key for %s", id)
		}
		login := sstpLogin(id, pass)
		accounts[login] = sstpin.Account{Member: id, KeyHash: hashes[id]}
		fmt.Fprintf(&secrets, "%s * %s *\n", login, pass)
	}
	secretFile := o.inboundFile("sstp", ".secrets")
	config := fmt.Sprintf(`[modules]
log_file
sstp
auth_mschap_v2
loft
chap-secrets

[core]
thread-count=2
[common]
single-session=deny
[ppp]
verbose=0
unit-preallocate=1
unit-cache=0
ipv4=require
ipv6=deny
mtu=1280
mru=1280
min-mtu=1280
ccp=0
lcp-echo-interval=20
lcp-echo-failure=3
[sstp]
verbose=0
bind=unix:%s
accept=ssl,proxy
ssl-protocol=tls1.2,tls1.3
ssl-pemfile=%s
ssl-keyfile=%s
# certificate %x
cert-hash-proto=sha256
ppp-mode=async
ppp-max-mtu=1280
[client-ip-range]
disable
[chap-secrets]
chap-secrets=%s
[loft]
socket=%s
[log]
log-file=/dev/stderr
level=3
`, o.sys(sstpin.Front), cert, key, sha256.Sum256(pair.Certificate[0]), secretFile, filepath.Join(o.Dir, sstpin.Socket))
	for _, f := range []struct {
		path  string
		data  any
		table bool
	}{
		{o.inboundFile("sstp", "-bindings.json"), hashes, false},
		{o.inboundFile("sstp", "-clients.json"), clients, false},
		{o.accountFile("sstp"), accounts, true},
	} {
		data, e := json.Marshal(f.data)
		if e != nil {
			return e
		}
		if _, e = b.stage(f.path, data, f.table); e != nil {
			return e
		}
	}
	// Accel-PPP reads chap-secrets on each login. Only a change of
	// configuration or certificate needs to interrupt other PPP sessions.
	if _, err = b.stage(secretFile, []byte(secrets.String()), false); err != nil {
		return err
	}
	changed, err := b.stage(o.inboundFile("sstp", ".conf"), []byte(config), false)
	if changed {
		b.restart = append(b.restart, "sstp")
	}
	return err
}

func (o *Ops) accelInstalled() bool {
	for _, path := range []string{accelBin, "/etc/systemd/system/loft-sstp.service"} {
		if info, e := os.Stat(o.sys(path)); e != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}
