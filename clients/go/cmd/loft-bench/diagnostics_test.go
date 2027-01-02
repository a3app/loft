package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/transport"
)

type failedBenchDialer struct{ transport.Dialer }

func (failedBenchDialer) Open(string) (net.Conn, error) {
	return nil, fmt.Errorf("https://user:secret@node.invalid/?token=private: %w", context.DeadlineExceeded)
}

func TestMuxRowsOmitCredentials(t *testing.T) {
	rows := measureMux(context.Background(), failedBenchDialer{}, "example.invalid:443", 32, time.Second, "ws")
	if !anyFail(rows) {
		t.Fatal("expected a failed measurement")
	}
	for _, r := range rows {
		if r.Err != "timeout" || strings.Contains(r.Extra, "secret") {
			t.Fatalf("unexpected row: %+v", r)
		}
	}
}
