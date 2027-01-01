package transport

// Client overlay instance id: persisted locally, stamped on Hello, stored from Status.
//
// instance_id names one client install. The node uses it to recognise
// "the same" client after a reconnect: a fresh 0x02 with the same member key
// and instance_id gets back the parked mux, so inner connections survive.
// It must survive restarts too, so it lives in a file.

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// instID is the overlay instance; instFile is the 0600 path (empty = memory only).
var (
	instMu     sync.Mutex
	instID     string
	instFile   string
	instDevice string
)

// DefaultInstanceFile is UserConfigDir/loft/instances/<host>.instance.
// Empty host: no file.
func DefaultInstanceFile(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	instDir := filepath.Join(dir, "loft", "instances")
	_ = os.MkdirAll(instDir, 0o700)
	return filepath.Join(instDir, host+".instance")
}

// SetInstanceFile loads a persisted overlay instance id from path (0600).
// Empty path: in-memory only.
func SetInstanceFile(path string) {
	instMu.Lock()
	defer instMu.Unlock()
	if path != instFile {
		// A different profile may use the same member token. Its first
		// connection must not inherit the previous profile's GET ticket.
		clearClientHold()
		instID, instDevice = "", ""
	}
	instFile = path
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		instID = s
	}
}

// ClientInstance returns the stored overlay instance id, or empty if none.
func ClientInstance() string {
	instMu.Lock()
	defer instMu.Unlock()
	return instID
}

// RememberInstance stores the overlay instance from Status (or from the
// client config) and writes the file when the id changed.
func RememberInstance(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	instMu.Lock()
	defer instMu.Unlock()
	if instID == id {
		return
	}
	instID = id
	if instFile != "" {
		_ = os.WriteFile(instFile, []byte(id+"\n"), 0o600)
	}
}

// instanceDir is the folder of the instance file (GUI sessions/), or empty.
func instanceDir() string {
	instMu.Lock()
	defer instMu.Unlock()
	if instFile == "" {
		return ""
	}
	return filepath.Dir(instFile)
}

// EnsureInstance makes a stable id before the first Hello if none is stored.
func EnsureInstance() string {
	instMu.Lock()
	defer instMu.Unlock()
	if instID != "" {
		return instID
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	instID = hex.EncodeToString(b[:])
	if instFile != "" {
		_ = os.WriteFile(instFile, []byte(instID+"\n"), 0o600)
	}
	return instID
}
