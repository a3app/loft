package transport

// A member carrier is one authenticated byte stream. It runs the normal
// Loft handshake and mux, without a second lease or any direct bulk lanes.
import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/ss2022"
	"github.com/a3app/loft/internal/trojan"
	"github.com/a3app/loft/internal/vless"
	"github.com/a3app/loft/internal/wire"
)

const memberCaps = wire.MemberCaps &^ (wire.CapL3 | wire.CapHold | wire.CapTicket | wire.CapP2P | wire.CapRoster | wire.CapConnect)

func startMemberStream(ctx context.Context, token string, o config.Outbound) (Dialer, error) {
	addr, e := outboundAddr(o)
	if e != nil {
		return nil, memberlink.ErrProfile
	}
	key, u, e := memberlink.Unpack(token, o.Type, addr)
	if e != nil {
		return nil, e
	}
	var conn net.Conn
	switch u.Scheme {
	case "vless":
		client, err := vless.New(vless.Config{URL: u.String()})
		if err != nil {
			return nil, memberlink.ErrProfile
		}
		conn, e = client.OpenContext(ctx, memberlink.Target)
	case "trojan":
		client, err := trojan.New(trojan.Config{URL: u.String(), Insecure: o.Insecure})
		if err != nil {
			return nil, memberlink.ErrProfile
		}
		conn, e = client.OpenContext(ctx, memberlink.Target)
	case "ss":
		pass, _ := u.User.Password()
		conn, e = ss2022.Dial(ctx, addr, pass)
	default:
		return nil, memberlink.ErrProfile
	}
	if e != nil {
		return nil, e
	}
	r, e := startRaw(ctx, conn, []byte(key), memberCaps, addr, "", o, o.Type)
	if e != nil {
		conn.Close()
		return nil, e
	}
	return r, nil
}

// These streams cannot be resumed via the ordinary hold/attach registry.
// Reconnect always performs both authentications, including after revocation.
func newMemberStream(conn net.Conn, key []byte, st wire.Status, front string) *rawSess {
	takeInner(front, key, st)
	s := &rawSess{conn: conn, key: key, sess: mux.NewClient(), done: make(chan struct{})}
	go s.readLoop()
	go s.writeLoop()
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		defer conn.Close()
		defer s.sess.Close()
		for {
			select {
			case <-s.done:
				return
			case <-s.sess.Done():
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				_, err := s.sess.Ping(ctx)
				cancel()
				if err != nil {
					return
				}
			}
		}
	}()
	return s
}

var carrierNonces = ecrypto.NewNonces()

// ServeMemberStream accepts only a Loft proof for the exact member named by
// the authenticated outer account. A proxy password alone grants no reverse
// access. Never accept relay, attach or shared-token auth on this endpoint.
func (o *Overlay) ServeMemberStream(conn net.Conn, member, proto, keyHash string) {
	defer conn.Close()
	front := "loft-" + proto
	if o == nil || o != NetSwitch() || AuthKeys == nil || member == "" || !memberlink.IsMember(front) {
		return
	}
	token := AuthKeys.TokenFor(member)
	if len(token) == 0 || !identity.Match(string(token), keyHash) || relayIDFor(token) != "" {
		return
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	raw, e := readMsg(conn)
	if e != nil {
		return
	}
	a, e := ecrypto.FinishAuth([][]byte{token}, raw, carrierNonces)
	if e != nil || a.Replay || !validDeviceAuth(raw, a.Rest) {
		return
	}
	h, e := wire.DecodeHello(a.Rest)
	if e != nil || h.Caps.Has(wire.CapRelay) || h.Caps.Has(wire.CapL3) || h.InstanceID == "" || strings.HasPrefix(h.InstanceID, proxyPrefix) || h.MemberID != "" && h.MemberID != member {
		return
	}
	h.MemberID = member
	ms := mux.NewServer()
	defer ms.Close()
	ms.SetInstance(sessionInstance(h))
	ms.SetOwner(parkOwner(token))
	bindServerLists(ms)
	st := NodeInfo{Caps: memberCaps}.Status("")
	st.Fronts = nil
	o.bindMember(&st, h, ms, nil, nil, nil, keyHash)
	defer o.Detach(ms)
	st.P2P = 0
	st.PeerHints = nil
	o.mu.Lock()
	p := o.byS[ms]
	if p != nil {
		p.carrier = front
	}
	o.mu.Unlock()
	if st.Code.OK() && (p == nil || p.member != member || st.IP == "") {
		return
	}
	o.setPin(ms, h.ControllerPin)
	applyInner(&st, front, a.Rest)
	sealed, e := ecrypto.Seal(a.Key, st.Encode(), nil)
	if e != nil {
		return
	}
	commitInner(a.Key, st)
	if writeMsg(conn, ecrypto.WrapHello(a.EphN, sealed)) != nil || !st.Code.OK() {
		return
	}
	_ = conn.SetDeadline(time.Time{})
	go serveMux(ms)
	go serveDgrams(ms)
	go func() { <-ms.Done(); conn.Close() }()
	go func() { pumpMux(ms, conn, a.Key, ms.Done(), nil); conn.Close() }()
	for {
		// Heartbeats keep idle links up. Bound a half-open connection even
		// if the proxy retains its local socket after a network failure.
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		raw, e := readMsg(conn)
		if e != nil {
			return
		}
		plain, e := ecrypto.Open(a.Key, raw, nil)
		if e != nil || !ingestPlain(ms, plain) {
			return
		}
	}
}
