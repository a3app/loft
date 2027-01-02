package transport

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"sync"
	"time"
)

// EnableIPFallback preserves IP profiles issued while a managed node was
// waiting for its own DNS certificate. The helper opts in by atomically
// writing a second, private PEM pair next to the node key. Clients using
// the new hostname always receive the ordinary DNS certificate.
func EnableIPFallback(cfg *tls.Config, keyFile string) {
	path := keyFile + ".ip"
	if _, err := os.Stat(path); err != nil || len(cfg.Certificates) != 1 || cfg.GetCertificate != nil {
		return
	}
	primary := &cfg.Certificates[0]
	var mu sync.Mutex
	var next time.Time
	var pair *tls.Certificate
	// Go skips GetCertificate for an empty SNI when Certificates is set.
	cfg.Certificates = nil
	cfg.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hello.ServerName != "" && net.ParseIP(hello.ServerName) == nil {
			return primary, nil
		}
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if !now.Before(next) {
			// Refresh after the independent, short-lived IP renewal without
			// restarting the node or doing disk I/O for each handshake.
			next = now.Add(time.Minute)
			if data, err := os.ReadFile(path); err == nil {
				if current, err := tls.X509KeyPair(data, data); err == nil {
					if leaf, err := x509.ParseCertificate(current.Certificate[0]); err == nil &&
						len(leaf.IPAddresses) == 1 && len(leaf.DNSNames) == 0 && !now.Before(leaf.NotBefore) {
						current.Leaf = leaf
						pair = &current
					}
				}
			} else if os.IsNotExist(err) {
				pair = nil
			}
		}
		if pair != nil && now.Before(pair.Leaf.NotAfter) &&
			(hello.ServerName == "" || pair.Leaf.VerifyHostname(hello.ServerName) == nil) {
			return pair, nil
		}
		return primary, nil
	}
}
