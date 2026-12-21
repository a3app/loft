package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestInfo(t *testing.T) {
	for _, arch := range []string{"aarch64-3.10", "armv7-3.2", "mipsel-3.4"} {
		got, err := parseInfo("  release: 5.01.C.8.0-2\narch all 1\narch " + arch + " 10\nloft - 1.0.40")
		if err != nil || got.arch != strings.Split(arch, "-")[0] || got.current != "1.0.40" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	for _, bad := range []string{"release: 4.1\narch armv7-3.2 1", "release: 5.1\narch unknown 1", "arch armv7-3.2 1"} {
		if _, err := parseInfo(bad); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestComponents(t *testing.T) {
	have := parseComponents([]byte(`{"opkg":{"installed":true},"tuntap":{"installed":false},"ext":{"installed":false},"ssh":true}`))
	if got := strings.Join(components(have, false), ","); got != "ext,tuntap" {
		t.Fatal(got)
	}
	if got := strings.Join(components(have, true), ","); got != "tuntap" {
		t.Fatal(got)
	}
	if !rciContinued(`[{"continued":true}]`) || rciErrorMessage(`{"status":"error","message":"failed"}`) != "failed" {
		t.Fatal("RCI")
	}
}
func TestDisks(t *testing.T) {
	disks := parseRCIMedia([]byte(`{"media":[{"label":"USB-1","fs":"ext4"},{"label":"other","fs":"fat32"},{"label":"bad;","fs":"ext4"},{"label":"dup","fs":"ext4"},{"label":"dup","fs":"ext4"}]}`))
	if got := strings.Join(eligible(disks), ","); got != "USB-1" {
		t.Fatal(got)
	}
	if eligible(append(disks, USB{Path: "/opt"})) != nil {
		t.Fatal("active disk")
	}
}
func TestRemoteSyntax(t *testing.T) {
	if err := exec.Command("/bin/sh", "-n", "-c", install).Run(); err != nil {
		t.Fatal(err)
	}
}
