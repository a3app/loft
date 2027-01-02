package identity

// Member-key mint, SHA-256 match, and prefix.

import (
	"encoding/hex"
	"strings"
	"testing"
)

// TestKeyRoundTrip mints lt_…, matches its SHA-256, and rejects a wrong key.
func TestKeyRoundTrip(t *testing.T) {
	plain, sha, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	encoded, ok := strings.CutPrefix(plain, "lt_")
	raw, err := hex.DecodeString(encoded)
	if !ok || err != nil || len(raw) != 24 {
		t.Fatal("expected a member key with 24 random bytes")
	}
	if !Match(plain, sha) {
		t.Fatal("match")
	}
	if Match("lt_nope", sha) {
		t.Fatal("false positive")
	}
}
