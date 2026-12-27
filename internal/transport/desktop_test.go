package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/wire"
)

func TestPermanentDesktopStatus(t *testing.T) {
	for _, err := range []error{refused(), context.DeadlineExceeded, context.Canceled} {
		if PermanentDialError(err) {
			t.Fatalf("unexpected permanent error %v", err)
		}
	}
	if !PermanentDialError(fmt.Errorf("front: %w", wire.Fail(wire.AuthExpired, ""))) {
		t.Fatal("missed explicit refusal")
	}
}

func TestCancelSilentStatus(t *testing.T) {
	for _, front := range []string{"h2", "l3"} {
		t.Run(front, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c, server := net.Pipe()
			defer c.Close()
			defer server.Close()
			result := make(chan error, 1)
			go func() {
				if front == "l3" {
					_, err := startL3(ctx, c, []byte("test-token-please-change"), wire.MemberCaps, "", "")
					result <- err
				} else {
					_, err := startRaw(ctx, c, []byte("test-token-please-change"), wire.MemberCaps, "", "", config.Outbound{}, front)
					result <- err
				}
			}()
			server.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, err := readMsg(server); err != nil {
				t.Fatal(err)
			}
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("status read ignored cancellation")
			}
		})
	}
}
