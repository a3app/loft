package transport

// GET origin-fetch pad count. Control plane, one step per GET.
// Data plane (AEAD / AESL) stays in crypto: Go plus AES-NI/NEON on
// amd64/arm64 when !purego.
//
// Status pad_max is the ceiling (node wait window). Idle sits on padFloor
// so the Yandex H1 pool (~10–12) keeps slots for Cookie uplink.
// Downlink backlog slow-starts (RFC 5681 §3.1, cwnd doubling). Origin
// TTFB above padTTFB is CoDel sojourn: first sample holds, the next
// steps down. Bulk Cookie uplink yields to padFloor for padIdle
// (LEDBAT-style: Speedtest upload must not share the pool with extra
// pads). After demand drops, padIdle then −1 per interval.

import (
	"sync"
	"time"

	"github.com/a3app/loft/internal/wire"
)

const (
	padFloor  = 4
	padTTFB   = 400 * time.Millisecond // ~2× Yandex idle origin-fetch (~220 ms)
	padIdle   = 800 * time.Millisecond // same horizon as liveWindow
	padBulkUp = 2048                   // muxDataBytes bulk-upload detector
)

// padAIMD is the live pad inflight. Zero value is idle at padFloor with
// ceil padFloor (no Status yet).
type padAIMD struct {
	mu     sync.Mutex
	n      uint8
	ceil   uint8
	high   uint8 // consecutive TTFB > padTTFB while backlogged
	busyAt time.Time
	upAt   time.Time
}

func (p *padAIMD) init() {
	p.mu.Lock()
	p.n = padFloor
	p.ceil = padFloor
	p.mu.Unlock()
}

func (p *padAIMD) setCeil(c uint8) {
	c = wire.ClampPadMax(int(c))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ceil = c
	if p.n == 0 {
		p.n = padFloor
	}
	p.clampLocked()
}

func (p *padAIMD) live() int {
	p.mu.Lock()
	n := p.n
	ceil := p.ceil
	p.mu.Unlock()
	if n == 0 {
		if ceil > 0 && ceil < padFloor {
			return int(ceil)
		}
		return padFloor
	}
	return int(n)
}

func (p *padAIMD) cutUplink() { p.yield(time.Now()) }

func (p *padAIMD) yield(now time.Time) {
	p.mu.Lock()
	p.n = p.floorLocked()
	p.high = 0
	p.upAt = now
	p.busyAt = time.Time{}
	p.mu.Unlock()
}

func (p *padAIMD) trip(now time.Time, ttfb time.Duration, backlogged bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.n == 0 {
		p.n = padFloor
	}
	p.clampLocked()
	if !p.upAt.IsZero() && now.Sub(p.upAt) < padIdle {
		if backlogged {
			p.busyAt = now
		}
		return
	}
	floor := p.floorLocked()
	if backlogged {
		p.busyAt = now
		if ttfb > padTTFB {
			if p.high < 255 {
				p.high++
			}
			if p.high >= 2 && p.n > floor {
				p.n--
			}
			return
		}
		p.high = 0
		if p.n < p.ceil {
			next := p.n << 1
			if next <= p.n {
				next = p.n + 1
			}
			if next > p.ceil {
				next = p.ceil
			}
			p.n = next
		}
		return
	}
	p.high = 0
	if !p.busyAt.IsZero() && now.Sub(p.busyAt) < padIdle {
		return
	}
	if p.n > floor {
		p.n--
		p.busyAt = now
	}
}

func (p *padAIMD) floorLocked() uint8 {
	if p.ceil > 0 && p.ceil < padFloor {
		return p.ceil
	}
	return padFloor
}

func (p *padAIMD) clampLocked() {
	floor := p.floorLocked()
	if p.ceil > 0 && p.n > p.ceil {
		p.n = p.ceil
	}
	if p.n < floor {
		p.n = floor
	}
	if p.ceil > 0 && p.n > p.ceil {
		p.n = p.ceil
	}
}
