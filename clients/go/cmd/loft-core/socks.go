package main

// Runtime SOCKS5 bind. The GUI writes "socks host:port" or "socks off"
// on stdin; the mux session stays up.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/a3app/loft/clients/go/inbound"
	"github.com/a3app/loft/internal/transport"
)

// serveSOCKS binds addr (unless off) and rebinds on stdin socks commands.
func serveSOCKS(ctx context.Context, addr string, d transport.Dialer) *inbound.SocksGate {
	g := inbound.NewSocksGate(d)
	if !inbound.SocksOff(addr) {
		status("connecting", "socks", "", false)
		bound, err := g.Set(addr)
		if err != nil {
			status("error", "socks "+err.Error(), "", false)
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "socks5 %s\n", bound)
		reportSocksIP(ctx, bound)
	}
	go watchSOCKS(ctx, g)
	return g
}

// onSwitch drops the live front so Supervise dials the next one.
// SOCKS and TUN stay up. The GUI does not send this line.
var onSwitch func()

// watchSOCKS reads "socks ADDR" / "socks off" / "switch" until ctx is done.
func watchSOCKS(ctx context.Context, g *inbound.SocksGate) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		select {
		case <-ctx.Done():
			return
		default:
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		cmd, arg, _ := strings.Cut(line, " ")
		if strings.EqualFold(cmd, "switch") {
			if onSwitch != nil {
				onSwitch()
			}
			continue
		}
		if !strings.EqualFold(cmd, "socks") {
			continue
		}
		bound, err := g.Set(strings.TrimSpace(arg))
		if err != nil {
			fmt.Fprintf(os.Stderr, "socks %v\n", err)
			continue
		}
		if bound == "" {
			fmt.Fprintf(os.Stderr, "socks5 off\n")
		} else {
			fmt.Fprintf(os.Stderr, "socks5 %s\n", bound)
		}
	}
}

// Only requested for a Windows SOCKS-only session. The SOCKS proxy
// resolves the destination, and HTTPS retains certificate validation.
var socksIPURL string

func reportSocksIP(ctx context.Context, bound string) {
	if socksIPURL == "" || !strings.HasPrefix(bound, "127.0.0.1:") {
		return
	}
	go func() {
		ip := socksIP(ctx, bound, socksIPURL)
		fmt.Fprintf(os.Stdout, "SOCKS_IP %s\n", ip)
	}()
}

func socksIP(ctx context.Context, bound, target string) string {
	proxy := &url.URL{Scheme: "socks5", Host: bound}
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil || req.URL.User != nil || (req.URL.Scheme != "https" && req.URL.Scheme != "http") {
		return ""
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(b) > 4096 {
		return ""
	}
	value := strings.TrimSpace(string(b))
	if strings.HasPrefix(value, "{") {
		var obj struct{ IP string }
		if json.Unmarshal(b, &obj) != nil {
			return ""
		}
		value = obj.IP
	}
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return ""
}
