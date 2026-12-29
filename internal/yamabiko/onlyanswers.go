// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/binary"
	"log"
	"sync/atomic"
)

// onlyAnswers lets in from the tunnel what answers something here, and nothing that begins: what
// listens on this machine is not there for whoever has the server.
//
// It takes no record of connections. A TCP segment that begins one says so. A UDP port is let in to,
// whoever sends there, once something has gone out by it: a bit for each, as behind a router that
// a console calls open, by which two players come together. Any other protocol is once it has gone
// out itself. It is the router next to the tunnel, and sees go out only what the others leave to that.
type onlyAnswers struct {
	open   atomic.Bool // let-in: all of it is
	ports  [1 << 16 / 64]atomic.Uint64
	protos [1 << 8 / 64]atomic.Uint64
	said   atomic.Bool
}

const (
	protoICMP, protoTCP, protoUDP, protoICMPv6 = 1, 6, 17, 58
)

func (a *onlyAnswers) RouteOutbound(pkt []byte) bool {
	switch proto, b, at := behindIP(pkt); {
	case proto == protoUDP && at == 0 && len(b) >= 4:
		mark(a.ports[:], binary.BigEndian.Uint16(b))
	case proto > 0:
		mark(a.protos[:], uint16(proto))
	}
	return true
}

func (a *onlyAnswers) RouteInbound(pkt []byte) bool {
	if a.open.Load() {
		return true
	}
	proto, b, at := behindIP(pkt)
	switch {
	case proto < 0:
		return false
	case at > 0:
		return proto != protoTCP || at > 1 // nothing comes of it without the first piece, whose flags the second could write over
	case proto == protoTCP:
		if len(b) >= 14 && b[13]&(tcpSYN|tcpACK) != tcpSYN {
			return true
		}
		if len(b) >= 4 && !a.said.Swap(true) {
			log.Printf("yamabiko: the server's side begins a connection to TCP port %d of this machine: nothing that begins there is let in (let-in = true has it, for a server with -client-to-client)", binary.BigEndian.Uint16(b[2:]))
		}
		return false
	case proto == protoUDP:
		return len(b) >= 4 && marked(a.ports[:], binary.BigEndian.Uint16(b[2:]))
	case proto == protoICMP, proto == protoICMPv6:
		return true
	}
	return marked(a.protos[:], uint16(proto))
}

func mark(bits []atomic.Uint64, i uint16) {
	if w := &bits[i/64]; w.Load()&(1<<(i%64)) == 0 {
		w.Or(1 << (i % 64))
	}
}

func marked(bits []atomic.Uint64, i uint16) bool { return bits[i/64].Load()&(1<<(i%64)) != 0 }

// behindIP is what an IP packet carries, behind whatever headers of IPv6's own: its protocol, -1
// for what cannot be read, and that itself; of a piece of a packet, how far into that it
// begins, in units of eight bytes.
func behindIP(pkt []byte) (proto int, b []byte, at int) {
	switch {
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		n := int(pkt[0]&0xf) * 4
		if n < 20 || n > len(pkt) {
			return -1, nil, 0
		}
		return int(pkt[9]), pkt[n:], int(binary.BigEndian.Uint16(pkt[6:]) & 0x1fff)
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		next, b := pkt[6], pkt[40:]
		for {
			n := 0
			switch next {
			case 0, 43, 60: // hop by hop, routing, for the destination
				if len(b) >= 8 {
					n = 8 + 8*int(b[1])
				}
			case 51: // authentication
				if len(b) >= 8 {
					n = 8 + 4*int(b[1])
				}
			case 44: // a piece
				if n = 8; len(b) >= n {
					if at = int(binary.BigEndian.Uint16(b[2:]) >> 3); at > 0 {
						return int(b[0]), b[n:], at
					}
				}
			default:
				return int(next), b, 0
			}
			if n == 0 || n > len(b) {
				return -1, nil, 0
			}
			next, b = b[0], b[n:]
		}
	}
	return -1, nil, 0
}
