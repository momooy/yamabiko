// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/binary"
	"runtime"

	"github.com/AFK-in-RL/tsubasa/checksum"
	"github.com/AFK-in-RL/tsubasa/conf"
)

// wideMTU is the adapter's MTU where its TCP goes as streams. What a
// connection sends then ends in this process, and what goes to it begins here:
// neither crosses the tunnel in the packets the system makes, and the larger
// those are the fewer there are to read and write, one system call each.
const wideMTU = 65535

// adapterMTU is the MTU of the adapter of a run whose tunnel takes packets of
// up to within bytes.
func adapterMTU(d *conf.Doc, within int) int {
	if !d.Bool("streams.tcp", true) || runtime.GOOS != "linux" { // not yet tried with the other systems' adapters
		return within
	}
	return wideMTU
}

// fit keeps what still goes through the tunnel as packets to the size the
// tunnel takes, whatever the adapter's MTU: as the system did when that was the
// adapter's. A TCP connection is told so as it opens; a larger packet that may
// not be cut is answered as a router with that MTU answers it; one that may is
// let through, for the link to cut. Behind it is onlyAnswers
// alone, and it sees only what the others leave for the tunnel.
type fit struct {
	within int
	toApp  func([]byte) error
}

func (f fit) RouteOutbound(pkt []byte) bool {
	clampMSS(pkt, f.within)
	return !f.refuse(pkt)
}

func (f fit) RouteInbound(pkt []byte) bool {
	clampMSS(pkt, f.within)
	return true
}

// refuse answers a packet too large for the tunnel that may not be cut, and
// says whether pkt was one.
func (f fit) refuse(pkt []byte) bool {
	if len(pkt) <= f.within {
		return false
	}
	reply := tooBig(pkt, f.within)
	if reply == nil {
		return false
	}
	_ = f.toApp(reply)
	return true
}

// clampMSS lowers the segment size a TCP connection's opening packet asks for to
// what fits a packet of within bytes.
func clampMSS(pkt []byte, within int) {
	hdr := 40
	switch {
	case len(pkt) >= 40 && pkt[0]>>4 == 4:
		if pkt[9] != 6 || binary.BigEndian.Uint16(pkt[6:])&0x1fff != 0 {
			return
		}
		hdr = int(pkt[0]&0x0f) * 4
	case len(pkt) >= 60 && pkt[0]>>4 == 6:
		if pkt[6] != 6 {
			return
		}
	default:
		return
	}
	if len(pkt) < hdr+20 || pkt[hdr+13]&tcpSYN == 0 {
		return
	}
	seg := pkt[hdr:]
	most := uint16(max(within-hdr-20, 0))
	for opts, at := seg[:min(int(seg[12]>>4)*4, len(seg))], 20; at < len(opts); {
		switch {
		case opts[at] == 0:
			return
		case opts[at] == 1:
			at++
			continue
		case at+1 >= len(opts) || opts[at+1] < 2:
			return
		case opts[at] == 2 && opts[at+1] == 4 && at+4 <= len(opts):
			was := binary.BigEndian.Uint16(opts[at+2:])
			if was > most {
				binary.BigEndian.PutUint16(opts[at+2:], most)
				// The checksum follows (RFC 1624), the option at an odd
				// place in its word or not.
				a, b := uint32(was), uint32(most)
				if at%2 != 0 {
					a, b = a>>8|a<<8&0xff00, b>>8|b<<8&0xff00
				}
				binary.BigEndian.PutUint16(seg[16:], checksum.Of(uint32(^binary.BigEndian.Uint16(seg[16:]))+uint32(^uint16(a))+b))
			}
			return
		}
		at += int(opts[at+1])
	}
}

// tooBig is the ICMP error that tells the sender of pkt that the way on takes
// packets of within bytes: "fragmentation needed" (RFC 1191), or "packet too big"
// (RFC 4443), as from where pkt was going. nil where pkt may be cut on the way,
// or no error may be sent for it.
func tooBig(pkt []byte, within int) []byte {
	if len(pkt) >= 28 && pkt[0]>>4 == 4 && pkt[6]&0x40 == 0 {
		return nil
	}
	return about(pkt, [2]byte{3, 4}, [2]byte{2, 0}, uint32(within))
}

// refusal is what a machine answers that has nothing at the port pkt is for: a reset, or the ICMP error
// that says so. nil: one that is not answered.
func refusal(pkt []byte) []byte {
	k, t, ok := flowIn(pkt)
	if !ok || k.UDP {
		return about(pkt, [2]byte{3, 3}, [2]byte{1, 4}, 0)
	}
	if len(t) < 20 || t[13]&tcpRST != 0 {
		return nil
	}
	b := append(append(make([]byte, 0, 20), t[2:4]...), t[:2]...)
	if t[13]&tcpACK != 0 {
		b = append(append(b, t[8:12]...), 0, 0, 0, 0, 5<<4, tcpRST)
	} else {
		n := len(t) - int(t[12]>>4)*4
		if t[13]&(tcpSYN|tcpFIN) != 0 {
			n++
		}
		b = binary.BigEndian.AppendUint32(append(b, 0, 0, 0, 0), binary.BigEndian.Uint32(t[4:])+uint32(n))
		b = append(b, 5<<4, tcpRST|tcpACK)
	}
	return back(pkt, protoTCP, append(b, 0, 0, 0, 0, 0, 0), nil, 16)
}

// about is an ICMP error about pkt, as from where that was going: of a kind and a code, for IPv4 and for
// IPv6, and with a number. nil where none may be sent for pkt.
func about(pkt []byte, four, six [2]byte, number uint32) []byte {
	is, proto, quote := four, byte(protoICMP), 0
	switch {
	case len(pkt) >= 28 && pkt[0]>>4 == 4:
		ihl := int(pkt[0]&0x0f) * 4
		quote = ihl + 8
		if binary.BigEndian.Uint16(pkt[6:])&0x1fff != 0 || pkt[16]>>4 == 0xe || ihl < 20 || len(pkt) < quote {
			return nil
		}
		if pkt[9] == protoICMP && pkt[ihl] != 8 { // an ICMP message other than an echo request
			return nil
		}
	case len(pkt) >= 48 && pkt[0]>>4 == 6:
		is, proto, quote = six, protoICMPv6, min(len(pkt), 1280-48)
		if pkt[24] == 0xff || pkt[6] == protoICMPv6 && pkt[40] < 128 {
			return nil // to a group, or an error itself
		}
	default:
		return nil
	}
	b := []byte{is[0], is[1], 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(b[4:], number)
	return back(pkt, proto, b, pkt[:quote], 2)
}

// back is a packet to whoever sent pkt, as from where that was going: b, and what that quotes. The checksum, at
// sum in b, is over the addresses too, the length and the protocol, but for IPv4's ICMP.
func back(pkt []byte, proto byte, b, quote []byte, sum int) []byte {
	from, to, at := 12, 16, 20 // where the header has its two addresses, and ends
	if pkt[0]>>4 == 6 {
		from, to, at = 8, 24, 40
	}
	n := len(b) + len(quote)
	out := append(append(make([]byte, at, at+n), b...), quote...)
	copy(out[from:], pkt[to:at])
	copy(out[to:], pkt[from:to])
	if at == 40 {
		out[0], out[6], out[7] = 0x60, proto, 64
		binary.BigEndian.PutUint16(out[4:], uint16(n))
	} else {
		out[0], out[8], out[9] = 0x45, 64, proto
		binary.BigEndian.PutUint16(out[2:], uint16(len(out)))
		checksum.Header(out)
	}
	beside := uint32(n) + uint32(proto)
	if proto == protoICMP {
		from, beside = at, 0
	}
	binary.BigEndian.PutUint16(out[at+sum:], checksum.Of(beside, out[from:]))
	return out
}
