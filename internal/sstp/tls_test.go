package sstp

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestDialOffersOnlyModernTLS(t *testing.T) {
	offers := make(chan []uint16, 1)
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		offers <- slices.Clone(h.SupportedVersions)
		return nil, errors.New("stop after ClientHello")
	}}
	srv.StartTLS()
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, insecure := range []bool{false, true} {
		if _, err := Dial(ctx, Config{URL: srv.URL, Insecure: insecure}); err == nil {
			t.Fatal("unexpected successful connection")
		}
		select {
		case versions := <-offers:
			if !slices.Contains(versions, uint16(tls.VersionTLS12)) || slices.Min(versions) < tls.VersionTLS12 {
				t.Fatalf("insecure=%t: offered %v", insecure, versions)
			}
		case <-ctx.Done():
			t.Fatal("no ClientHello")
		}
	}
}
