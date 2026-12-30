// Package dnswire checks answers received by the node and the TUN resolver.
package dnswire

import (
	"encoding/binary"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// Match requires the same transaction, opcode and question. A DNS ID alone
// cannot distinguish concurrent users of a shared UDP socket.
func Match(query, reply []byte) bool {
	var q, r dnsmessage.Parser
	qh, err := q.Start(query)
	if err != nil || qh.Response || binary.BigEndian.Uint16(query[4:]) != 1 {
		return false
	}
	rh, err := r.Start(reply)
	if err != nil || !rh.Response || rh.ID != qh.ID || rh.OpCode != qh.OpCode ||
		binary.BigEndian.Uint16(reply[4:]) != 1 {
		return false
	}
	want, err := q.Question()
	if err != nil {
		return false
	}
	got, err := r.Question()
	if err != nil || want.Type != got.Type || want.Class != got.Class ||
		!strings.EqualFold(want.Name.String(), got.Name.String()) {
		return false
	}
	return r.SkipAllQuestions() == nil && r.SkipAllAnswers() == nil &&
		r.SkipAllAuthorities() == nil && r.SkipAllAdditionals() == nil
}

// Retry excludes negative answers such as NXDOMAIN and NOERROR/NODATA.
func Retry(reply []byte) bool {
	if len(reply) < 12 {
		return true
	}
	switch dnsmessage.RCode(reply[3] & 15) {
	case dnsmessage.RCodeServerFailure, dnsmessage.RCodeRefused:
		return true
	}
	return false
}

// Truncate keeps the question and sets TC so the caller can retry over TCP.
// Never cut inside an RR or emit a datagram larger than the TUN MTU.
func Truncate(reply []byte) []byte {
	var p dnsmessage.Parser
	h, err := p.Start(reply)
	if err != nil || !h.Response {
		return nil
	}
	q, err := p.Question()
	if err != nil {
		return nil
	}
	h.Truncated = true
	h.AuthenticData = false
	msg := dnsmessage.Message{Header: h, Questions: []dnsmessage.Question{q}}
	out, err := msg.Pack()
	if err != nil {
		return nil
	}
	return out
}
