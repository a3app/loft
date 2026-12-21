package transport

import (
	"testing"
	"time"
)

func TestPadAIMDIdleIsFloor(t *testing.T) {
	var p padAIMD
	if p.live() != padFloor {
		t.Fatalf("zero live %d", p.live())
	}
	p.setCeil(8)
	if p.live() != padFloor {
		t.Fatalf("ceil 8 idle %d", p.live())
	}
}

func TestPadAIMDSlowStartOneRTT(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	t0 := time.Unix(1, 0)
	p.trip(t0, 200*time.Millisecond, true)
	if p.live() != 8 {
		t.Fatalf("backlog %d want 8", p.live())
	}
}

func TestPadAIMDCeilCaps(t *testing.T) {
	var p padAIMD
	p.setCeil(4)
	p.trip(time.Unix(1, 0), 200*time.Millisecond, true)
	if p.live() != 4 {
		t.Fatalf("%d", p.live())
	}
}

func TestPadAIMDTTFBHoldsThenCuts(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	t0 := time.Unix(1, 0)
	p.trip(t0, 200*time.Millisecond, true)
	p.trip(t0, 500*time.Millisecond, true)
	if p.live() != 8 {
		t.Fatalf("first high %d", p.live())
	}
	p.trip(t0, 500*time.Millisecond, true)
	if p.live() != 7 {
		t.Fatalf("second high %d", p.live())
	}
}

func TestPadAIMDIdleStepsDown(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	t0 := time.Unix(1, 0)
	p.trip(t0, 200*time.Millisecond, true)
	p.trip(t0.Add(padIdle), 50*time.Millisecond, false)
	if p.live() != 7 {
		t.Fatalf("first idle %d", p.live())
	}
	p.trip(t0.Add(2*padIdle), 50*time.Millisecond, false)
	if p.live() != 6 {
		t.Fatalf("second idle %d", p.live())
	}
}

func TestPadAIMDIdleHoldsInsideWindow(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	t0 := time.Unix(1, 0)
	p.trip(t0, 200*time.Millisecond, true)
	p.trip(t0.Add(padIdle-time.Millisecond), 50*time.Millisecond, false)
	if p.live() != 8 {
		t.Fatalf("inside idle %d", p.live())
	}
}

func TestPadAIMDUplinkCutsAndYields(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	t0 := time.Unix(1, 0)
	p.trip(t0, 200*time.Millisecond, true)
	p.yield(t0)
	if p.live() != padFloor {
		t.Fatalf("yield %d", p.live())
	}
	p.trip(t0.Add(padIdle-time.Millisecond), 200*time.Millisecond, true)
	if p.live() != padFloor {
		t.Fatalf("yield hold %d", p.live())
	}
	p.trip(t0.Add(padIdle), 200*time.Millisecond, true)
	if p.live() != 8 {
		t.Fatalf("after yield %d", p.live())
	}
}

func TestPadAIMDTuneCeilLowersLive(t *testing.T) {
	var p padAIMD
	p.setCeil(8)
	p.trip(time.Unix(1, 0), 200*time.Millisecond, true)
	p.setCeil(4)
	if p.live() != 4 {
		t.Fatalf("clamp %d", p.live())
	}
}
