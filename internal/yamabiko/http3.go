// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/binary"

	"github.com/AFK-in-RL/yamabiko/internal/names"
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
	k, p, ok := flowIn(pkt)
	if !ok || !k.UDP || k.Dst.Port() != 443 || len(p) < 8+1200 {
		return nil
	}
	p = p[8:]
	// A long header, a version, and in a datagram of 1200 bytes at least two connection
	// IDs, the first of 8 to 20 bytes: that is how a client begins (14.1, 7.2).
	if p[0]&0xc0 != 0xc0 || binary.BigEndian.Uint32(p[1:]) == 0 || p[5] < 8 || p[5] > 20 {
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
	b := append(make([]byte, 0, 7+20+20+4), 0xc0, 0, 0, 0, 0, byte(len(from)))
	b = append(append(append(b, from...), byte(len(to))), to...)
	no, _ := names.Packet(k.Dst, k.Src, binary.BigEndian.AppendUint32(b, none))
	return no
}
