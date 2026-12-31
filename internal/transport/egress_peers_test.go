package transport

import (
	"net"
	"testing"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

// GET pushes datagrams with ss.mu held. A status read waiting for that
// session must leave the overlay available for the synchronous ICMP reply.
func TestPeersDuringGETGatewayPing(t *testing.T) {
	const ip, gw = "10.8.0.14", "10.8.0.1"
	o := NewOverlay(&netconf.Network{ID: "test", Enabled: true, CIDR: "10.8.0.0/24", Gateway: gw})
	old := NetSwitch()
	SetNetSwitch(o)
	defer SetNetSwitch(old)

	srv := mux.NewServer()
	defer srv.Close()
	o.attach(ip, 0, srv, nil, "client", "instance")
	hookServerDgrams(srv)
	ss := &serverSess{mux: srv}
	ticketTab.Store(t.Name(), ss)
	defer ticketTab.Delete(t.Name())
	req := makeEchoPkt(net.ParseIP(ip), net.ParseIP(gw), []byte("ping"))
	frames := []wire.Frame{{Cmd: wire.CmdDgram, Payload: append(mux.EncodeTarget(gw, 1), req...)}}

	ss.mu.Lock()
	started := make(chan struct{})
	status := make(chan []Peer, 1)
	go func() {
		close(started)
		status <- o.Peers()
	}()
	<-started
	// Give the status reader a chance to reach the busy session.
	time.Sleep(10 * time.Millisecond)
	pong := make(chan []wire.Frame, 1)
	go func() {
		ss.pushUplinkLocked(1, frames)
		pong <- srv.Pull(64*1024, 0)
	}()
	select {
	case reply := <-pong:
		ss.mu.Unlock()
		if len(reply) == 0 || reply[0].Cmd != wire.CmdDgram {
			t.Fatal("gateway echo reply missing")
		}
	case <-time.After(2 * time.Second):
		ss.mu.Unlock()
		<-pong
		t.Fatal("status read blocked gateway ICMP while waiting for the GET session")
	}
	select {
	case peers := <-status:
		if len(peers) != 1 || peers[0].IP != ip || peers[0].Front != wire.FrontGET {
			t.Fatalf("unexpected status: %+v", peers)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("status read did not finish after GET unlocked")
	}
}
