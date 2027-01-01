package transport

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"runtime"
	"strings"

	"github.com/a3app/loft/internal/wire"
)

// A device credential is local to this installation/profile. It is never
// derived from the shared member secret, put in a share link or sent to peers.
// A read-only profile with no key can still connect as a legacy client.
func deviceKey() ed25519.PrivateKey {
	instMu.Lock()
	defer instMu.Unlock()
	instDevice = ""
	if instFile == "" {
		return nil
	}
	path := instFile + ".device"
	seed, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		f, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if createErr == nil {
			seed = make([]byte, ed25519.SeedSize)
			rand.Read(seed)
			_, err = f.Write(seed)
			if e := f.Close(); err == nil {
				err = e
			}
		} else if os.IsExist(createErr) {
			seed, err = os.ReadFile(path)
		}
	}
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil
	}
	key := ed25519.NewKeyFromSeed(seed)
	instDevice = deviceID(key.Public().(ed25519.PublicKey))
	return key
}

// ClientDeviceID is the public selector for the last signed handshake.
func ClientDeviceID() string {
	instMu.Lock()
	defer instMu.Unlock()
	return instDevice
}

func deviceID(public []byte) string {
	sum := sha256.Sum256(public)
	return devicePrefix + hex.EncodeToString(sum[:20])
}

// Display hint only. Do not send the local hostname or account name.
var devicePlatforms = [...]string{"Loft", "Windows", "macOS", "Linux", "Android", "iOS", "FreeBSD"}

const devicePrefix = "dv1-"
const deviceDomain = "loft/device/1\x00"

func clientDeviceAuth(proof []byte, h wire.Hello) []byte {
	key := deviceKey()
	if key == nil {
		return append(proof, h.Encode()...)
	}
	h.DeviceProof = make([]byte, wire.DeviceProofSize)
	h.DeviceProof[0] = map[string]byte{"windows": 1, "darwin": 2, "linux": 3, "android": 4, "ios": 5, "freebsd": 6}[runtime.GOOS]
	copy(h.DeviceProof[1:], key.Public().(ed25519.PublicKey))
	blob := append(proof, h.Encode()...)
	unsigned := blob[:len(blob)-ed25519.SignatureSize]
	// Covers the fresh 0x02 nonce, ephemeral key, member proof and complete Hello.
	return append(unsigned, ed25519.Sign(key, append([]byte(deviceDomain), unsigned...))...)
}

func validDeviceAuth(blob, rest []byte) bool {
	if len(rest) == 0 { // CONNECT preflight
		return true
	}
	h, err := wire.DecodeHello(rest)
	if err != nil || strings.HasPrefix(h.InstanceID, devicePrefix) {
		return false
	}
	d := h.DeviceProof
	if len(d) == 0 {
		return true
	}
	if len(d) != wire.DeviceProofSize || len(blob) < ed25519.SignatureSize || h.InstanceID == "" || !bytes.Equal(h.Encode(), rest) {
		return false
	}
	const end = 1 + ed25519.PublicKeySize
	return ed25519.Verify(d[1:end], append([]byte(deviceDomain), blob[:len(blob)-ed25519.SignatureSize]...), d[end:])
}

// This is evaluated only after frontAuth on incoming connections. Separate
// mux parking and address leases as well as dispatch by the verified key.
func sessionInstance(h wire.Hello) string {
	if len(h.DeviceProof) != wire.DeviceProofSize {
		return h.InstanceID
	}
	return deviceID(h.DeviceProof[1 : 1+ed25519.PublicKeySize])
}

func platform(h wire.Hello) string {
	if len(h.DeviceProof) == wire.DeviceProofSize {
		if i := int(h.DeviceProof[0]); i < len(devicePlatforms) {
			return devicePlatforms[i]
		}
		return devicePlatforms[0]
	}
	return ""
}
