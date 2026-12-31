package main

import (
	"testing"
	"time"
)

func TestStatusByteRates(t *testing.T) {
	r := newByteRates(300, 200)
	start := r.at
	for _, tc := range []struct {
		name                 string
		elapsed              time.Duration
		up, down, sent, recv uint64
	}{
		{"first tick", time.Second, 301, 65736, 1, 65536},
		{"same instant", time.Second, 303, 65740, 0, 0},
		{"late tick", 3500 * time.Millisecond, 306, 65746, 2, 4},
		{"short tick", 4 * time.Second, 306, 65846, 0, 200},
		{"upload reset", 5 * time.Second, 1, 65946, 0, 100},
		{"download reset", 6 * time.Second, 41, 8, 40, 0},
		{"idle", 7 * time.Second, 41, 8, 0, 0},
	} {
		up, down := r.sample(start.Add(tc.elapsed), tc.up, tc.down)
		if up != tc.sent || down != tc.recv {
			t.Fatalf("%s: got %d/%d B/s, want %d/%d", tc.name, up, down, tc.sent, tc.recv)
		}
	}
}
