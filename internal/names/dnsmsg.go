// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"encoding/binary"
	"net/netip"
	"strings"
)

// As much of the DNS wire format (RFC 1035) as the desk reads and writes: the
// header, one question, and the address records of an answer. What it sends an
// application is a resolver's message, forwarded, or a question handed back
// with a result code and no answer, or with one address: a machine's of our
// own (hostReply), or a stand-in (stand.go).

const (
	typeA    = 1
	typeAAAA = 28
	typeOPT  = 41
	classIN  = 1

	rcodeOK       = 0
	rcodeServFail = 2
	rcodeNXDomain = 3

	flagQR = 0x8000 // a response
	flagRD = 0x0100 // recursion desired
	flagRA = 0x0080 // recursion available

	dnsHeader  = 12
	maxNameLen = 253
)

// question is the one question of a message.
type question struct {
	Name  string // lower case, no trailing dot
	Type  uint16
	Class uint16
	end   int // offset in the message just past the question
}

// readName reads the name at off, following compression pointers, and returns
// it with the offset just past it in the message (past the pointer, when it
// ends in one).
func readName(msg []byte, off int) (name string, next int, ok bool) {
	var b strings.Builder
	jumped := false
	for hops := 0; hops < 32; hops++ {
		if off >= len(msg) {
			return "", 0, false
		}
		l := int(msg[off])
		switch {
		case l == 0:
			if !jumped {
				next = off + 1
			}
			return b.String(), next, true
		case l&0xC0 == 0xC0:
			if off+1 >= len(msg) {
				return "", 0, false
			}
			if !jumped {
				next = off + 2
				jumped = true
			}
			off = int(l&0x3F)<<8 | int(msg[off+1])
		case l&0xC0 != 0:
			return "", 0, false // the two reserved label types
		default:
			need := b.Len() + l
			if b.Len() > 0 {
				need++ // the dot between labels
			}
			if off+1+l > len(msg) || need > maxNameLen {
				return "", 0, false
			}
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			for _, c := range msg[off+1 : off+1+l] {
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				b.WriteByte(c)
			}
			off += 1 + l
		}
	}
	return "", 0, false // a loop of pointers
}

// readQuestion reads the first question of a message with exactly one.
func readQuestion(msg []byte) (q question, ok bool) {
	if len(msg) < dnsHeader || binary.BigEndian.Uint16(msg[4:]) != 1 {
		return q, false
	}
	name, off, ok := readName(msg, dnsHeader)
	if !ok || off+4 > len(msg) {
		return q, false
	}
	return question{
		Name:  name,
		Type:  binary.BigEndian.Uint16(msg[off:]),
		Class: binary.BigEndian.Uint16(msg[off+2:]),
		end:   off + 4,
	}, true
}

// parseQuery reads a standard query: its ID and its question.
func parseQuery(msg []byte) (id uint16, q question, ok bool) {
	if len(msg) < dnsHeader {
		return 0, q, false
	}
	flags := binary.BigEndian.Uint16(msg[2:])
	if flags&flagQR != 0 || flags>>11&0xF != 0 { // a response, or not a standard query
		return 0, q, false
	}
	q, ok = readQuestion(msg)
	return binary.BigEndian.Uint16(msg), q, ok
}

// addrTTL is one address of an answer and how long the answer says it holds.
type addrTTL struct {
	Addr netip.Addr
	TTL  uint32
}

// parseResponse reads a response: its ID, question, result code, whether it
// was cut short (TC), and the addresses in its answer section, whatever
// name each is under -- an answer reached through aliases lists them under the
// last alias.
func parseResponse(msg []byte) (id uint16, q question, rcode int, truncated bool, addrs []addrTTL, ok bool) {
	if len(msg) < dnsHeader {
		return 0, q, 0, false, nil, false
	}
	flags := binary.BigEndian.Uint16(msg[2:])
	if flags&flagQR == 0 {
		return 0, q, 0, false, nil, false
	}
	q, ok = readQuestion(msg)
	if !ok {
		return 0, q, 0, false, nil, false
	}
	off := q.end
	for n := int(binary.BigEndian.Uint16(msg[6:])); n > 0; n-- {
		_, next, ok := readName(msg, off)
		if !ok || next+10 > len(msg) {
			return 0, q, 0, false, nil, false
		}
		typ := binary.BigEndian.Uint16(msg[next:])
		class := binary.BigEndian.Uint16(msg[next+2:])
		ttl := binary.BigEndian.Uint32(msg[next+4:])
		rdlen := int(binary.BigEndian.Uint16(msg[next+8:]))
		data := next + 10
		if data+rdlen > len(msg) {
			return 0, q, 0, false, nil, false
		}
		switch {
		case typ == typeA && class == classIN && rdlen == 4:
			addrs = append(addrs, addrTTL{netip.AddrFrom4([4]byte(msg[data : data+4])), ttl})
		case typ == typeAAAA && class == classIN && rdlen == 16:
			addrs = append(addrs, addrTTL{netip.AddrFrom16([16]byte(msg[data : data+16])), ttl})
		}
		off = data + rdlen
	}
	return binary.BigEndian.Uint16(msg), q, int(flags & 0xF), flags&0x0200 != 0, addrs, true
}

// reply answers query, whose question is q, with a result code and no records:
// the header and the question, as a response from a recursive resolver.
func reply(query []byte, q question, rcode int) []byte {
	out := make([]byte, q.end)
	copy(out, query[:q.end])
	flags := binary.BigEndian.Uint16(query[2:])&flagRD | flagQR | flagRA | uint16(rcode)
	binary.BigEndian.PutUint16(out[2:], flags)
	binary.BigEndian.PutUint16(out[4:], 1) // one question
	binary.BigEndian.PutUint16(out[6:], 0) // and nothing else
	binary.BigEndian.PutUint16(out[8:], 0)
	binary.BigEndian.PutUint16(out[10:], 0)
	return out
}

// hostTTL is how long an answer about a name of our own holds: a machine that
// is given another address is found again within it.
const hostTTL = 30

// hostReply answers query with those of addrs that are of the type it asks for.
func hostReply(query []byte, q question, addrs []netip.Addr) []byte {
	out := reply(query, q, rcodeOK)
	n := uint16(0)
	for _, a := range addrs {
		if q.Type == typeA && !a.Is4() || q.Type == typeAAAA && !a.Is6() || q.Type != typeA && q.Type != typeAAAA {
			continue
		}
		out = appendAddr(out, q.Type, hostTTL, a)
		n++
	}
	binary.BigEndian.PutUint16(out[6:], n)
	return out
}

// appendAddr appends a, as a record of the name in the question.
func appendAddr(msg []byte, typ uint16, ttl uint32, a netip.Addr) []byte {
	msg = append(msg, 0xC0, dnsHeader)
	msg = binary.BigEndian.AppendUint16(msg, typ)
	msg = binary.BigEndian.AppendUint16(msg, classIN)
	msg = binary.BigEndian.AppendUint32(msg, ttl)
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(a.AsSlice())))
	return append(msg, a.AsSlice()...)
}

// buildQuery makes a query for name's type-typ records. With a valid subnet it
// carries the EDNS client-subnet option (RFC 7871) naming it: the resolver is
// asked to answer as it would a client there.
func buildQuery(id uint16, name string, typ uint16, subnet netip.Prefix) ([]byte, bool) {
	name = strings.TrimSuffix(name, ".")
	if name == "" || len(name) > maxNameLen {
		return nil, false
	}
	msg := make([]byte, dnsHeader, dnsHeader+len(name)+2+4+24)
	binary.BigEndian.PutUint16(msg, id)
	binary.BigEndian.PutUint16(msg[2:], flagRD)
	binary.BigEndian.PutUint16(msg[4:], 1)
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return nil, false
		}
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0)
	msg = binary.BigEndian.AppendUint16(msg, typ)
	msg = binary.BigEndian.AppendUint16(msg, classIN)
	if subnet.IsValid() && subnet.Addr().Is4() {
		bits := subnet.Bits()
		addr := subnet.Masked().Addr().As4()
		prefix := addr[:(bits+7)/8]
		binary.BigEndian.PutUint16(msg[10:], 1) // one additional record: OPT
		msg = append(msg, 0)                    // the root name
		msg = binary.BigEndian.AppendUint16(msg, typeOPT)
		msg = binary.BigEndian.AppendUint16(msg, 1232) // the UDP payload we take
		msg = binary.BigEndian.AppendUint32(msg, 0)    // extended rcode, version, flags
		msg = binary.BigEndian.AppendUint16(msg, uint16(8+len(prefix)))
		msg = binary.BigEndian.AppendUint16(msg, 8) // option: client subnet
		msg = binary.BigEndian.AppendUint16(msg, uint16(4+len(prefix)))
		msg = binary.BigEndian.AppendUint16(msg, 1) // family: IPv4
		msg = append(msg, byte(bits), 0)            // source prefix length, scope
		msg = append(msg, prefix...)
	}
	return msg, true
}
