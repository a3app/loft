package dnswire

import (
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestMatchAndTruncate(t *testing.T) {
	m := dnsmessage.Message{
		Header: dnsmessage.Header{ID: 123, RecursionDesired: true},
		Questions: []dnsmessage.Question{{
			Name: dnsmessage.MustNewName("example.com."), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA,
		}},
	}
	q, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	m.Response, m.AuthenticData = true, true
	m.Questions[0].Name = dnsmessage.MustNewName("EXAMPLE.com.")
	m.Answers = []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET},
		Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}},
	}}
	a, err := m.Pack()
	if err != nil || !Match(q, a) {
		t.Fatalf("valid response rejected: %v", err)
	}
	if Match(q, q) || Match(nil, a) || Match(q, a[:1]) || Match(q, a[:len(a)-1]) {
		t.Fatal("accepted invalid response")
	}
	tc := Truncate(a)
	if !Match(q, tc) || tc[2]&2 == 0 || tc[3]&32 != 0 || len(tc) != len(q) {
		t.Fatalf("bad truncated response: %x", tc)
	}
	for _, i := range []int{0, 2, 5, 13, len(q) - 1, len(q) - 3} {
		b := append([]byte(nil), a...)
		if i == 2 {
			b[i] ^= 8 // opcode
		} else {
			b[i] ^= 1
		}
		if Match(q, b) {
			t.Fatalf("accepted changed byte %d", i)
		}
	}
}
