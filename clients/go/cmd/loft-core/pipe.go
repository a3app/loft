package main

import (
	"io"

	"github.com/a3app/loft/clients/go/inbound"
	"github.com/a3app/loft/internal/transport"
)

// A packet pipe cannot be reattached after EOF. End this core process so
// the desktop can reconnect with a new lease and a new packet stream.
type watchedPipe struct {
	io.ReadWriteCloser
	name string
	stop func()
}

func (p *watchedPipe) Name() string { return p.name }

func (p *watchedPipe) Read(b []byte) (int, error) {
	n, err := p.ReadWriteCloser.Read(b)
	if err != nil {
		p.stop()
	}
	return n, err
}

func (p *watchedPipe) Write(b []byte) (int, error) {
	n, err := p.ReadWriteCloser.Write(b)
	if err != nil {
		p.stop()
	}
	return n, err
}

func openPipe(name string, stop func()) (*watchedPipe, error) {
	p, err := inbound.OpenPacketPipe(name)
	if err != nil {
		return nil, err
	}
	return &watchedPipe{p, p.Name(), stop}, nil
}

func startPipe(name, ip string, dialer transport.Dialer, stop func()) (*inbound.Device, error) {
	p, err := openPipe(name, stop)
	if err != nil {
		return nil, err
	}
	return inbound.StartTUNIO(p, ipCIDR(ip), dialer)
}
