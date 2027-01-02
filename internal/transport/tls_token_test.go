package transport

import (
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/a3app/loft/internal/config"
)

func TestTLSExplicitServerNameVerifiesCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	addr := s.Listener.Addr().String()
	// PublicDecoy falls back to the advertised hostname for loopback origins.
	RememberDecoy(addr, PublicDecoy([]string{"127.0.0.1:24444"}, "https://example.com:24443"))
	t.Cleanup(func() { RememberDecoy(addr, nil) })
	c, err := dialTLS(addr, "example.com", "chrome", false, []byte("test-token"))
	if c != nil {
		c.Close()
	}
	var untrusted x509.UnknownAuthorityError
	if !errors.As(err, &untrusted) {
		t.Fatalf("want untrusted certificate error, got %v", err)
	}
}

func TestTLSTokenSkipsMaskOnCDN(t *testing.T) {
	tok := []byte("lt_0123456789abcdef0123456789abcdef0123456789abcdef")
	if got := tlsToken(config.Outbound{CDN: "yandex"}, tok); got != nil {
		t.Fatalf("cdn yandex still injects token")
	}
	if got := tlsToken(config.Outbound{CDN: " cloudflare "}, tok); got != nil {
		t.Fatalf("cdn with spaces still injects token")
	}
	if got := tlsToken(config.Outbound{}, tok); string(got) != string(tok) {
		t.Fatalf("direct path dropped token")
	}
}
