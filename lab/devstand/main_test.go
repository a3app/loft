package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a3app/loft/internal/netconf"
)

func TestSeedNetwork(t *testing.T) {
	dir := t.TempDir()
	seed(dir)
	text, err := os.ReadFile(filepath.Join(dir, "network.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := netconf.ParseCommands(string(text)); err != nil {
		t.Fatal(err)
	}
}
