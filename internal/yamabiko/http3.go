// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/binary"

	"github.com/AFK-in-RL/tsubasa/checksum"
)

// noHTTP3 answers the packet that opens an HTTP/3 connection as a site without a version
// of QUIC that its client speaks does (Version Negotiation, RFC 9000, 17.2.1): the client
// has to give up at once (6.2), and a browser takes TCP. Silence it waits out, 300 ms
// before it tries that too, and not every program hears that a port is closed. nil for any
// other packet.
//
// It is for where TCP goes as streams. HTTP/3 goes through the tunnel as packets, and the
// site's rate control sees the whole way and what is lost on it: over a real path, 100 KB
// took 56 ms more than a round trip and 18 as TCP, a download went at 65 Mbit/s for 112,
// and whole pages, visited again in Chrome, were there a fifth later (seven rounds by
// turns, every one of them so).
func noHTTP3(pkt []byte) []byte {
	k, ok := udpFlow(pkt)
	if !ok || k.dst.Port() != 443 {
		return nil
	}
	head := 40
	if pkt[0]>>4 == 4 {
		head = int(pkt[0]&0x0f) * 4
	}
	p := pkt[head+8:]
	// A long header, a version, and in a datagram of 1200 bytes at least two connection
	// IDs, the first of 8 to 20 bytes: that is how a client begins (14.1, 7.2).
	if len(p) < 1200 || p[0]&0xc0 != 0xc0 || binary.BigEndian.Uint32(p[1:]) == 0 || p[5] < 8 || p[5] > 20 {
		return nil
	}
	to := p[6 : 6+p[5]]
	from := p[6+len(to):]
	if from[0] > 20 {
		return nil
	}
	from = from[1 : 1+from[0]]
	none := uint32(0x1a2a3a4a) // a version kept for no use (15); the client's own would be no refusal
	if binary.BigEndian.Uint32(p[1:]) == none {
		none = 0x5a6a7a8a
	}
	b := make([]byte, 0, 40+8+7+len(to)+len(from)+4)
	if head == 40 {
		b = append(b, 0x60, 0, 0, 0, 0, 0, 17, 64)
		b = append(append(b, pkt[24:40]...), pkt[8:24]...)
	} else {
		b = append(b, 0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0)
		b = append(append(b, pkt[16:20]...), pkt[12:16]...)
	}
	at := len(b)
	b = binary.BigEndian.AppendUint16(b, k.dst.Port())
	b = binary.BigEndian.AppendUint16(b, k.src.Port())
	b = append(b, 0, 0, 0, 0, 0xc0, 0, 0, 0, 0, byte(len(from)))
	b = append(append(append(b, from...), byte(len(to))), to...)
	b = binary.BigEndian.AppendUint32(b, none)
	n := len(b) - at
	binary.BigEndian.PutUint16(b[at+4:], uint16(n))
	if at == 40 {
		binary.BigEndian.PutUint16(b[4:], uint16(n))
	} else {
		binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
		checksum.Header(b)
	}
	addrs := 8 // both addresses lie right before the datagram, as its checksum has them
	if at == 40 {
		addrs = 32
	}
	binary.BigEndian.PutUint16(b[at+6:], checksum.UDP(uint32(n)+17, b[at-addrs:]))
	return b
}
