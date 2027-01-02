package adm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/server/panel/admproto"
)

func TestManagedAddressActivation(t *testing.T) {
	const ip, name = "93.184.216.34", "11223344556677889900.n.example.org"
	o, fn := nodeSetup(t)
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write(o.nodeConf(), strings.ReplaceAll(testNodeConf, "old.example.net", ip))
	write(o.PanelEnv, "PANEL_HOSTS="+ip+"\nPANEL_AUTO_IP="+ip+"\nPANEL_NAMES_ZONE=n.example.org\n")
	fc, kp := filepath.Join(o.tlsDir(), "fullchain.pem"), filepath.Join(o.tlsDir(), "privkey.pem")
	orig, origKey := selfSigned(t, ip, time.Now().Add(120*time.Hour))
	write(fc, orig)
	write(kp, origKey)
	if _, err := o.WriteSite(); err != nil {
		t.Fatal(err)
	}
	before := read(o.nginxSite())
	if !strings.Contains(before, "server_name *.n.example.org;") || !strings.Contains(before, "location / { return 404; }") || strings.Contains(before, name) {
		t.Fatal("pending names must be able to answer HTTP challenges before activation")
	}
	cert, key := selfSigned(t, name, time.Now().Add(90*24*time.Hour))
	req := admproto.DomainActivate{DomainSet: admproto.DomainSet{Name: name, Panel: ip}, Fullchain: cert, Key: key}
	bad := req
	bad.Name = "different.n.example.org"
	if _, err := o.activateDomain(t.Context(), bad); err == nil {
		t.Fatal("wrong SAN accepted")
	}
	bad = req
	bad.Key = origKey
	if _, err := o.activateDomain(t.Context(), bad); err == nil {
		t.Fatal("mismatched key accepted")
	}
	o.NginxTest = func() error { return os.ErrInvalid }
	if _, err := o.activateDomain(t.Context(), req); err == nil {
		t.Fatal("accepted broken nginx configuration")
	}
	info, _ := o.NodeInfo()
	if len(fn.calls) != 0 || info.Host != ip || read(fc) != orig || read(kp) != origKey || exists(o.ipFallback()) || read(o.nginxSite()) != before {
		t.Fatal("failed activation changed the serving IP or key pair")
	}
	o.NginxTest = func() error { return nil }
	info, err := o.activateDomain(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if info.Host != name || info.Panel != ip || read(fc) != cert || read(kp) != key || read(filepath.Join(o.panelTLS(), "fullchain.pem")) != orig || strings.Count(strings.Join(fn.calls, " "), "restart loft-node") != 1 {
		t.Fatalf("activation should use one restart and retain a separate IP certificate: %+v, %v", info, fn.calls)
	}
	if st, err := os.Stat(o.ipFallback()); err != nil || st.Mode().Perm() != 0640 {
		t.Fatal("fallback permissions")
	}
	testBothIdentities(t, fc, kp, ip, name, orig, cert)
	renewed, key := selfSigned(t, ip, time.Now().Add(159*time.Hour))
	if _, err := o.CertInstall(t.Context(), admproto.CertInstall{Fullchain: renewed, Key: key, Target: "panel"}); err != nil {
		t.Fatal(err)
	}
	testBothIdentities(t, fc, kp, ip, name, renewed, cert)
	if _, err := o.DomainSet(t.Context(), admproto.DomainSet{Name: ip}); err != nil {
		t.Fatal(err)
	}
	if exists(o.ipFallback()) || read(fc) != renewed || read(kp) != key {
		t.Fatal("fallback not removed or renewed IP lost")
	}
}

// Run real TLS 1.3 handshakes with hostname verification for a legacy IP
// profile (no SNI) and the new DNS profile. Only the two test roots are trusted.
func testBothIdentities(t *testing.T, fc, kp, ip, name, ipCert, dnsCert string) {
	t.Helper()
	primary, err := tls.LoadX509KeyPair(fc, kp)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{primary}, MinVersion: tls.VersionTLS13}
	transport.EnableIPFallback(cfg, kp)
	for _, test := range []struct{ address, trust string }{{ip, ipCert}, {name, dnsCert}} {
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM([]byte(test.trust))
		left, right := net.Pipe()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		done := make(chan error, 1)
		go func() { done <- tls.Server(left, cfg).HandshakeContext(ctx) }()
		client := tls.Client(right, &tls.Config{ServerName: test.address, RootCAs: roots, MinVersion: tls.VersionTLS13})
		err := client.HandshakeContext(ctx)
		if err != nil {
			cancel()
		}
		serverErr := <-done
		left.Close()
		right.Close()
		cancel()
		if err != nil || serverErr != nil {
			t.Fatalf("TLS for %s: %v, %v", test.address, err, serverErr)
		}
	}
}
