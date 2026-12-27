package main

import (
	"context"
	"testing"
	"time"
)

func TestUplinkChangeDebounce(t *testing.T) {
	const base = "if=3 ip=192.0.2.1 gateway=192.0.2.254"
	for _, next := range []string{"", "if=5 ip=192.0.2.1 gateway=192.0.2.254", "if=3 ip=192.0.2.1 gateway=192.0.2.253"} {
		samples := []string{"", base, next, next}
		i := 0
		ticks := make(chan time.Time, len(samples))
		for range samples {
			ticks <- time.Time{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		stopped := false
		waitUplinkChange(ctx, func() { stopped = true }, func() string { v := samples[i]; i++; return v }, base, ticks)
		cancel()
		if !stopped || i != len(samples) {
			t.Fatalf("new route %q: stopped=%v samples=%d", next, stopped, i)
		}
	}
}
