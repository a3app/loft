package transport

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

func TestDeviceProofAndLegacy(t *testing.T) {
	resetInstance(t)
	saved := AuthKeys
	AuthKeys = identity.NewRing()
	t.Cleanup(func() { AuthKeys = saved })
	const memberKey = "lt_lab_device"
	AuthKeys.Put("alice", memberKey)
	proof := func() []byte {
		p, _, _, err := ecrypto.MakeAuth([]byte(memberKey))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	verify := func(blob []byte) wire.Hello {
		t.Helper()
		a, err := frontAuth(nil, blob, ecrypto.NewNonces())
		if err != nil {
			t.Fatal(err)
		}
		h, err := wire.DecodeHello(a.Rest)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	path := filepath.Join(t.TempDir(), "instance")
	SetInstanceFile(path)
	h := newClientHello(wire.MemberCaps)
	signed := clientDeviceAuth(proof(), h)
	decoded := verify(signed)
	id := sessionInstance(decoded)
	if id == h.InstanceID || ClientDeviceID() != id || platform(decoded) == "" {
		t.Fatal("missing installation identity")
	}
	info, err := os.Stat(path + ".device")
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("private key permissions")
	}
	// A new connection must have its own signature even with the same member key.
	for _, blob := range [][]byte{
		append(proof(), signed[ecrypto.ProofLen:]...),
		append(proof(), wire.Hello{InstanceID: id}.Encode()...),
		signed[:len(signed)-1],
	} {
		if _, err := frontAuth(nil, blob, ecrypto.NewNonces()); err == nil {
			t.Fatal("unverified device identity accepted")
		}
	}
	held, _ := takeClientHold(memberKey)
	parkClient(held, "original", []byte("lab"), 1)
	SetInstanceFile(path + "-other")
	if !held.Closed() || ClientDeviceID() != "" {
		t.Fatal("old profile retained its session")
	}
	other := verify(clientDeviceAuth(proof(), h))
	if sessionInstance(other) == id {
		t.Fatal("copying the legacy instance string copied the device")
	}
	SetInstanceFile(path)
	if sessionInstance(verify(clientDeviceAuth(proof(), newClientHello(wire.MemberCaps)))) != id {
		t.Fatal("device changed on restart")
	}
	legacy := verify(append(proof(), h.Encode()...))
	if platform(legacy) != "" || sessionInstance(legacy) != h.InstanceID {
		t.Fatal("legacy was misclassified")
	}
	o := NewOverlay(reloadNet(t, "config member alice multi enable 2\n"))
	bind := func(h wire.Hello) (wire.Status, *mux.Session) {
		server := mux.NewServer()
		t.Cleanup(func() { o.Detach(server); server.Close() })
		var st wire.Status
		h.MemberID = "alice"
		o.Bind(&st, h, server, nil)
		if !st.Code.OK() {
			t.Fatal(st.Code)
		}
		return st, server
	}
	old, s := bind(legacy)
	o.Detach(s)
	st, s := bind(decoded)
	if old.IP != st.IP || st.InstanceID != h.InstanceID {
		t.Fatal("legacy reservation lost on upgrade")
	}
	if _, err := o.ForwardDevice("alice", ""); err == nil {
		t.Fatal("one active device still needs explicit selection")
	}
	_, _ = bind(other)
	if _, err := o.ForwardDevice("bob", id); err == nil {
		t.Fatal("wrong member selected")
	}
	p, err := o.ForwardDevice("alice", id)
	if err != nil || p.IP() != st.IP {
		t.Fatal("wrong lease")
	}
	o.Detach(s)
	if _, err := o.ForwardDevice("alice", id); !errors.Is(err, ErrDeviceOffline) {
		t.Fatalf("offline: %v", err)
	}
	if _, err := p.Open("tcp", "", 80); !errors.Is(err, net.ErrClosed) {
		t.Fatal("detached mux still accepts new streams")
	}
}

// Real encrypted L3 handshake: one device can have three VLAN addresses.
func TestSignedDeviceVLANL3(t *testing.T) {
	resetInstance(t)
	SetInstanceFile(filepath.Join(t.TempDir(), "client"))
	o := switchVLANs(t)
	saved := AuthKeys
	AuthKeys = identity.NewRing()
	const token = "lt_lab_device"
	AuthKeys.Put("alice", token)
	t.Cleanup(func() { AuthKeys = saved; RememberVis(wire.Status{}) })
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); serveRaw(b, NodeInfo{Caps: wire.NodeCaps}, nil) }()
	defer func() { a.Close(); b.Close(); <-done }()
	a.SetDeadline(time.Now().Add(4 * time.Second))
	c, err := startL3(t.Context(), a, []byte(token), wire.MemberCaps, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.die()
	peers := o.Peers()
	if len(peers) != 1 || len(peers[0].Tagged) != 2 || peers[0].Device == "" || peers[0].Platform == "" {
		t.Fatal("invalid device count or data")
	}
	p, err := o.ForwardDevice("alice", peers[0].Device)
	if err != nil || !p.L3() {
		t.Fatal(err)
	}
	if err = p.SendProtocol(47, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	frame, err := c.ReadIP()
	if err != nil || len(frame) < 25 || string(frame[20:]) != "hello" {
		t.Fatalf("L3 delivery: %v", err)
	}
}
