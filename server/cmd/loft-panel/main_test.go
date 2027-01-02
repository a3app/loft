package main

import (
	"net"
	"testing"
)

func TestSelectPublicIP(t *testing.T) {
	ip := "93.184.216.34"
	ips := []net.IP{net.ParseIP("10.0.0.1"), net.ParseIP("100.64.3.2"), net.ParseIP("2001:db8::1")}
	if publicIP(nil, ips) == nil {
		t.Fatal("private, shared or IPv6 address accepted")
	}
	ips = append(ips, net.ParseIP(ip))
	if err := publicIP(nil, ips); err != nil {
		t.Fatal(err)
	}
	ips = append(ips, net.ParseIP("93.184.216.35"))
	if publicIP(nil, ips) == nil {
		t.Fatal("selected address on multi-address server")
	}
	if err := publicIP([]string{ip}, ips); err != nil {
		t.Fatal(err)
	}
	if publicIP([]string{"93.184.216.36"}, ips) == nil {
		t.Fatal("non-local address accepted")
	}
}
