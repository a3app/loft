// Package ss2022 opens a single TCP stream to the multi-user Shadowsocks
// endpoint issued by Loft. Only 2022-blake3-aes-128-gcm with one identity
// header is supported (SIP022 sections 2-3, SIP023 TCP). Loft carries UDP
// and ICMP inside its own session on this stream.
package ss2022

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/internal/protect"
	"lukechampine.com/blake3"
)

const sessionContext = "shadowsocks 2022 session subkey"
const identityContext = "shadowsocks 2022 identity subkey"

var errResponse = errors.New("invalid Shadowsocks 2022 response")
var be = binary.BigEndian

type stream struct {
	net.Conn
	readMu, writeMu sync.Mutex
	key, salt       []byte
	rx, tx          chunks
	pending         []byte
}

type chunks struct {
	aead  cipher.AEAD
	nonce [12]byte
}

func block(key, salt []byte, label string) cipher.Block {
	var raw [16]byte
	blake3.DeriveKey(raw[:], label, append(bytes.Clone(key), salt...))
	b, _ := aes.NewCipher(raw[:]) // fixed AES-128 key size
	return b
}
func (c *chunks) start(key, salt []byte) error {
	a, e := cipher.NewGCM(block(key, salt, sessionContext))
	c.aead = a
	return e
}
func (c *chunks) next() []byte {
	n := c.nonce
	for i := range c.nonce {
		c.nonce[i]++
		if c.nonce[i] != 0 {
			break
		}
	}
	return n[:]
}
func (c *chunks) seal(dst, data []byte) []byte     { return c.aead.Seal(dst, c.next(), data, nil) }
func (c *chunks) open(data []byte) ([]byte, error) { return c.aead.Open(data[:0], c.next(), data, nil) }

// Dial connects only to the member service, never to an arbitrary target.
func Dial(ctx context.Context, endpoint, password string) (net.Conn, error) {
	a, b, ok := strings.Cut(password, ":")
	id, e1 := base64.StdEncoding.DecodeString(a)
	key, e2 := base64.StdEncoding.DecodeString(b)
	if !ok || e1 != nil || e2 != nil || len(id) != 16 || len(key) != 16 {
		return nil, memberlink.ErrProfile
	}
	raw, e := protect.DialTCP(ctx, endpoint, 15*time.Second)
	if e != nil {
		return nil, e
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	s := &stream{Conn: raw, key: key, salt: make([]byte, 16)}
	rand.Read(s.salt)
	if e = s.tx.start(key, s.salt); e != nil {
		raw.Close()
		return nil, e
	}
	hash := blake3.Sum256(key)
	header := make([]byte, 32, 384)
	copy(header, s.salt)
	block(id, s.salt, identityContext).Encrypt(header[16:], hash[:16])
	host, _, _ := net.SplitHostPort(memberlink.Target)
	v := append([]byte{3, byte(len(host))}, host...)
	v = be.AppendUint16(v, 443)
	var size [1]byte
	rand.Read(size[:])
	pad := make([]byte, int(size[0])+1)
	rand.Read(pad)
	v = append(be.AppendUint16(v, uint16(len(pad))), pad...)
	fixed := be.AppendUint64([]byte{0}, uint64(time.Now().Unix()))
	header = s.tx.seal(header, be.AppendUint16(fixed, uint16(len(v))))
	header = s.tx.seal(header, v)
	if e = s.send(header); e != nil {
		return nil, e
	}
	return s, nil
}

func (s *stream) send(data []byte) error {
	n, e := s.Conn.Write(data)
	if e == nil && n != len(data) {
		e = io.ErrShortWrite
	}
	if e != nil {
		s.Close()
	}
	return e
}
func (s *stream) Write(p []byte) (n int, err error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	// Reuse one frame for the whole write. Bound the payload before
	// adding the uint16 length and two 16-byte authentication tags.
	limit := len(p)
	if limit > math.MaxUint16 {
		limit = math.MaxUint16
	}
	frame := make([]byte, 0, limit+2+2*16)
	var header [2]byte
	for len(p) > 0 {
		size := min(len(p), limit)
		be.PutUint16(header[:], uint16(size))
		frame = s.tx.seal(frame[:0], header[:])
		frame = s.tx.seal(frame, p[:size])
		if err = s.send(frame); err != nil {
			return n, err
		}
		n += size
		p = p[size:]
	}
	return n, nil
}

func (s *stream) length() (int, error) {
	if s.rx.aead == nil {
		// SIP022 requires a single read for the salt and fixed header.
		var head [16 + 27 + 16]byte
		n, e := s.Conn.Read(head[:])
		if n != len(head) {
			return 0, errResponse
		}
		if e = s.rx.start(s.key, head[:16]); e != nil {
			return 0, e
		}
		raw, e := s.rx.open(head[16:])
		if e != nil || raw[0] != 1 || !bytes.Equal(s.salt, raw[9:25]) {
			return 0, errResponse
		}
		ts := int64(be.Uint64(raw[1:9]))
		now := time.Now().Unix()
		if ts < now-30 || ts > now+30 {
			return 0, errResponse
		}
		return int(be.Uint16(raw[25:])), nil
	}
	b, e := s.readChunk(2)
	if e != nil {
		return 0, e
	}
	return int(be.Uint16(b)), nil
}
func (s *stream) readChunk(size int) ([]byte, error) {
	b := make([]byte, size+s.rx.aead.Overhead())
	if _, e := io.ReadFull(s.Conn, b); e != nil {
		return nil, e
	}
	return s.rx.open(b)
}
func (s *stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if len(s.pending) == 0 {
		n, e := s.length()
		if e == nil && n == 0 {
			e = errResponse
		}
		if e == nil {
			s.pending, e = s.readChunk(n)
		}
		if e != nil {
			s.Close()
			return 0, e
		}
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}
