package ss2022

import (
	"bytes"
	"io"
	"math"
	"net"
	"testing"
	"time"
)

func TestWriteChunkBoundaries(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	deadline := time.Now().Add(5 * time.Second)
	a.SetDeadline(deadline)
	b.SetDeadline(deadline)
	tx, rx := &stream{Conn: a}, &stream{Conn: b}
	for _, c := range []*chunks{&tx.tx, &rx.rx} {
		if err := c.start(make([]byte, 16), make([]byte, 16)); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{0, 1, math.MaxUint16, math.MaxUint16 + 1, 2*math.MaxUint16 + 7} {
		want := bytes.Repeat([]byte{0x42}, n)
		done := make(chan error, 1)
		go func() {
			count, err := tx.Write(want)
			if err == nil && count != len(want) {
				err = io.ErrShortWrite
			}
			done <- err
		}()
		got := make([]byte, n)
		if _, err := io.ReadFull(rx, got); err != nil {
			t.Fatalf("%d: %v", n, err)
		}
		if err := <-done; err != nil || !bytes.Equal(got, want) {
			t.Fatalf("round trip %d: %v", n, err)
		}
	}
}

type shortSecondWrite struct {
	net.Conn
	lengths []int
}

func (c *shortSecondWrite) Write(frame []byte) (int, error) {
	c.lengths = append(c.lengths, len(frame))
	if len(c.lengths) == 2 {
		return len(frame) - 1, nil
	}
	return len(frame), nil
}

func TestWriteCountsOnlyCompleteChunks(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	conn := &shortSecondWrite{Conn: a}
	tx := &stream{Conn: conn}
	if err := tx.tx.start(make([]byte, 16), make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	n, err := tx.Write(make([]byte, math.MaxUint16+1))
	if n != math.MaxUint16 || err != io.ErrShortWrite {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if len(conn.lengths) != 2 || conn.lengths[0] != math.MaxUint16+34 || conn.lengths[1] != 1+34 {
		t.Fatalf("frame lengths = %v", conn.lengths)
	}
}
