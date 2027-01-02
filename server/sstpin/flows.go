package sstpin

import (
	"context"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/a3app/loft/internal/transport"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

func serve(link *transport.SSTPPort, c net.Conn, buf []byte) {
	s := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol}, TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol}})
	ep := channel.New(256, 1280, "")
	defer ep.Close()
	defer s.Close()
	if s.CreateNIC(1, ep) != nil || s.SetPromiscuousMode(1, true) != nil || s.SetSpoofing(1, true) != nil {
		return
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	slots := make(chan struct{}, 256)
	ctx := link.Context()
	target := func(id stack.TransportEndpointID) string {
		return net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort)))
	}
	tf := tcp.NewForwarder(s, 0, 64, func(r *tcp.ForwarderRequest) {
		select {
		case slots <- struct{}{}:
		default:
			r.Complete(true)
			return
		}
		defer func() { <-slots }()
		remote, e := link.Open("tcp", target(r.ID()))
		if e != nil {
			r.Complete(true)
			return
		}
		defer remote.Close()
		stop := context.AfterFunc(ctx, func() { remote.Close() })
		defer stop()
		wq := new(waiter.Queue)
		endpoint, err := r.CreateEndpoint(wq)
		r.Complete(err != nil)
		if err != nil {
			return
		}
		local := gonet.NewTCPConn(wq, endpoint)
		defer local.Close()
		go func() { io.Copy(remote, local); remote.Close() }()
		io.Copy(local, remote)
	})
	uf := udp.NewForwarder(s, func(r *udp.ForwarderRequest) {
		select {
		case slots <- struct{}{}:
		default:
			return
		}
		wq := new(waiter.Queue)
		endpoint, err := r.CreateEndpoint(wq)
		if err != nil {
			<-slots
			return
		}
		go func(dst string) {
			defer func() { <-slots }()
			local := gonet.NewUDPConn(wq, endpoint)
			defer local.Close()
			remote, e := link.Open("udp", dst)
			if e != nil {
				return
			}
			defer remote.Close()
			stop := context.AfterFunc(ctx, func() { remote.Close(); local.Close() })
			defer stop()
			pump := func(a, b net.Conn) {
				defer a.Close()
				buf := make([]byte, 65535)
				for {
					b.SetReadDeadline(time.Now().Add(time.Minute))
					n, e := b.Read(buf)
					if e != nil {
						return
					}
					a.SetWriteDeadline(time.Now().Add(5 * time.Second))
					if _, e = a.Write(buf[:n]); e != nil {
						return
					}
				}
			}
			go pump(remote, local)
			pump(local, remote)
		}(target(r.ID()))
	})
	s.SetTransportProtocolHandler(tcp.ProtocolNumber, tf.HandlePacket)
	s.SetTransportProtocolHandler(udp.ProtocolNumber, uf.HandlePacket)
	go func() {
		for {
			pkt := ep.ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			pkt.DecRef()
			err := link.WriteIP(v.AsSlice())
			v.Release()
			if err != nil {
				c.Close()
				return
			}
		}
	}()
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		if n > 1280 || !link.ToStack(buf[:n]) {
			continue
		}
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), buf[:n]...))})
		ep.InjectInbound(ipv4.ProtocolNumber, pkt)
		pkt.DecRef()
	}
}
