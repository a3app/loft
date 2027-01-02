package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type probeTestVia struct {
	via
	conn net.Conn
	err  error
}

func (v probeTestVia) dialTCP(context.Context, string) (net.Conn, error) { return v.conn, v.err }

const privateTarget = "http://private:private@example.com:80/private?token=private#private"

func TestProbeTargetPrivacy(t *testing.T) {
	for _, proto := range []string{"auto", "all", "tcp"} {
		specs, err := collectSpecs([]string{privateTarget}, proto)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range specs {
			if s.host != "example.com" || strings.Contains(displayTarget(s), "private") {
				t.Errorf("unsafe destination %q", displayTarget(s))
			}
		}
	}
	for _, raw := range []string{"https://private@example.com:bad/", "private@example.com:80", "example.com?token=private", "example.com/private", "https://example.com/%zz?private", "example.com\nprivate"} {
		if _, err := collectSpecs([]string{raw}, "auto"); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("expected safe parse error for %q, got %v", raw, err)
		}
	}
}

func TestProbeOutputPrivacy(t *testing.T) {
	for _, tc := range []struct {
		name, method, status, detail string
		download, upload             int
		ok                           bool
	}{
		{"get", "GET", "200 private", "HTTP 200", 0, 0, true},
		{"head", "HEAD", "200 private", "HTTP 200", 0, 0, true},
		{"upload", "POST", "201 private", "HTTP 201  upload 8B", 0, 8, true},
		{"download", "GET", "200 private", "HTTP 200  4B", 4, 0, true},
		{"denied", "GET", "403 private", "HTTP 403", 0, 0, false},
		{"invalid", "GET", "private", "", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sp, err := parseSpec(privateTarget, "auto")
			if err != nil {
				t.Fatal(err)
			}
			client, server := net.Pipe()
			defer client.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer server.Close()
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil {
					t.Error(err)
					return
				}
				defer req.Body.Close()
				if req.Method != tc.method || (req.Method != "HEAD" && req.RequestURI != "/private?token=private") {
					t.Errorf("unexpected request %s %s", req.Method, req.RequestURI)
				}
				if _, err := io.Copy(io.Discard, req.Body); err != nil {
					t.Error(err)
					return
				}
				io.WriteString(server, "HTTP/1.1 "+tc.status+"\r\nX-Test: private\r\nContent-Length: 7\r\nConnection: close\r\n\r\nprivate")
			}()
			if tc.method == "HEAD" {
				sp.proto = "tcp"
			}
			r := runSpec(context.Background(), probeTestVia{conn: client}, sp, 1, 2*time.Second, "", false, tc.download, tc.upload)[0]
			<-done
			if r.OK != tc.ok || !strings.HasPrefix(r.Detail, tc.detail) || r.Detail == "" || strings.Contains(r.Detail+r.Target, "private") {
				t.Fatalf("unexpected probe result: %+v", r)
			}
		})
	}
	v := probeTestVia{err: errors.New("private")}
	if strings.Contains(viaErrorDetail(v.err), "private") || viaErrorDetail(usageError("pass -c")) != "pass -c" {
		t.Fatal("unexpected handling of setup errors")
	}
	for _, proto := range []string{"tcp", "https"} {
		r := runSpec(context.Background(), v, spec{proto: proto, host: "example.com"}, 1, time.Second, "", false, 0, 0)[0]
		if r.OK || r.Detail == "" || strings.Contains(r.Detail, "private") {
			t.Fatalf("unsafe error: %+v", r)
		}
	}
}
