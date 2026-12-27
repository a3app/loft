//go:build windows

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/transport"
)

// Run against the packaged core, using the Win32 GUI's actual session
// controller. A server-side socket loss must lead to a new working SOCKS
// listener without a second call to session_connect.
func TestWindowsReconnect(t *testing.T) {
	desktop := os.Getenv("LOFT_TEST_DESKTOP")
	if desktop == "" {
		t.Skip("requires the Windows desktop test fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	echo, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	sockets := make(chan net.Conn, 8)
	server := httptest.NewUnstartedServer(&transport.WSSServer{Token: []byte("test-token-please-change")})
	server.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateHijacked {
			select {
			case sockets <- c:
			case <-ctx.Done():
				c.Close()
			}
		}
	}
	server.StartTLS()
	defer server.Close()
	store := t.TempDir()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, desktop, "--reconnect", port, store)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()
	lines := bufio.NewScanner(stdout)
	var echoes int
	var retry, stopped bool
	for lines.Scan() {
		line := lines.Text()
		t.Log(line)
		if strings.Contains(line, "retry=1/8 in 2s") {
			retry = true
		}
		if strings.Contains(line, "Manual disconnect") {
			stopped = true
		}
		_, proxy, ready := strings.Cut(line, " socks5 ")
		if !ready {
			continue
		}
		select {
		case socket := <-sockets:
			echoes++
			if echoes > 2 {
				t.Fatal("unexpected extra reconnect")
			}
			checkEcho(t, strings.TrimSpace(proxy), echo.Addr().String(), fmt.Sprintf("session-%d", echoes))
			if echoes == 1 {
				t.Log("Closing the server connection after the first echo")
				socket.Close()
			} else if err := os.WriteFile(filepath.Join(store, "stop"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if echoes != 2 || !retry || !stopped {
		t.Fatalf("echoes=%d retry=%v stopped=%v", echoes, retry, stopped)
	}
}

func checkEcho(t *testing.T, proxy, target, payload string) {
	t.Helper()
	c, err := socks5Connect(proxy, target)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err = io.WriteString(c, payload); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len(payload))
	if _, err = io.ReadFull(c, buf); err != nil || string(buf) != payload {
		t.Fatalf("echo %q: %v", buf, err)
	}
	t.Logf("SOCKS echo passed for %s", payload)
}
