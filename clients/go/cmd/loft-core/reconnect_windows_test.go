//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/transport"
)

// Run against the packaged core, using the Win32 GUI's actual session
// controller. A server-side socket loss must lead to a new working SOCKS
// listener without a second call to session_connect.
func TestWindowsReconnect(t *testing.T) {
	runWindowsDesktop(t, "disconnect")
}

func TestWindowsUpdateResume(t *testing.T) {
	for _, mode := range []string{"update", "rollback"} {
		t.Run(mode, func(t *testing.T) { runWindowsDesktop(t, mode) })
	}
}

func runWindowsDesktop(t *testing.T, mode string) {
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
	if mode != "disconnect" {
		testUpdateResume(t, ctx, desktop, mode, store, port, echo.Addr().String(), sockets)
		return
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

// Run the actual desktop transaction before the separate signed service tests.
// The two test executables have different images, the same private store and
// the same packaged core. No profile is configured to connect on startup.
func testUpdateResume(t *testing.T, ctx context.Context, desktop, mode, store, port, target string, sockets <-chan net.Conn) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("requires an isolated Windows runner")
	}
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(path string, b []byte) {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, stage := t.TempDir(), t.TempDir()
	for _, dir := range []string{root, stage} {
		if err := os.CopyFS(dir, os.DirFS(filepath.Dir(desktop))); err != nil {
			t.Fatal(err)
		}
	}
	old, next := read(os.Getenv("LOFT_TEST_PREVIOUS")), read(desktop)
	exe := filepath.Join(root, "loft.exe")
	write(exe, old)
	write(filepath.Join(stage, "loft.exe"), next)
	if bytes.Equal(old, next) {
		t.Fatal("expected distinct desktop images")
	}
	command := func(path string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = append(os.Environ(), "LOFT_TEST_UPDATE_STORE="+store)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd
	}
	// Reserve two independent ports, then let the desktop bind them.
	var listeners [2]net.Listener
	var ports [2]string
	for i := range listeners {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listeners[i] = ln
		ports[i] = strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	}
	for _, ln := range listeners {
		ln.Close()
	}
	app := command(exe, "--test-origin", port, ports[0], ports[1])
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(store, "journal.log")
	defer func() {
		if t.Failed() {
			b, _ := os.ReadFile(journal)
			t.Logf("desktop journal:\n%s", b)
		}
		// The replacement process was started by the updater, not by Go.
		closeApp := command(desktop, "--test-close", root)
		if err := closeApp.Run(); err != nil {
			t.Errorf("closing test desktop: %v", err)
		}
		if app.ProcessState == nil {
			_ = app.Process.Kill()
			_ = app.Wait()
		}
	}()
	verify := func(phase string) {
		for range ports {
			select {
			case <-sockets:
			case <-time.After(12 * time.Second):
				t.Fatal(phase, "missing WebSocket session")
			}
		}
		for _, p := range ports {
			addr := "127.0.0.1:" + p
			deadline := time.Now().Add(5 * time.Second)
			for {
				c, err := net.DialTimeout("tcp4", addr, time.Second)
				if err == nil {
					c.Close()
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(err)
				}
				time.Sleep(50 * time.Millisecond)
			}
			checkEcho(t, addr, target, phase+"-"+p)
		}
	}
	verify("before-" + mode)
	prefs := filepath.Join(store, "prefs.yaml")
	initial := read(prefs)
	if !bytes.Contains(initial, []byte("\nauto: false\n")) {
		t.Fatal("auto-connect must be off")
	}
	fail := filepath.Join(store, "fail-once")
	want := next
	if mode == "rollback" {
		write(fail, nil)
		want = old
	}
	if err := command(desktop, "--test-apply", root, stage, strconv.Itoa(app.Process.Pid)).Run(); err != nil {
		t.Fatal("desktop transaction:", err)
	}
	if err := app.Wait(); err != nil {
		t.Fatal("original desktop:", err)
	}
	if _, err := os.Stat(fail); !os.IsNotExist(err) || !bytes.Equal(read(exe), want) {
		t.Fatal("wrong executable or failed launch did not consume the handoff")
	}
	verify("after-" + mode)
	if !bytes.Equal(initial, read(prefs)) || bytes.Count(read(journal), []byte("resuming sessions started=2 skipped=0")) != 1 {
		t.Fatal("expected one restoration of both profiles with unchanged settings")
	}
	t.Logf("%s: verified desktop image, both original SOCKS ports and unchanged manual startup", mode)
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
