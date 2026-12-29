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
	switch {
	case len(pkt) >= 28 && pkt[0]>>4 == 4:
		ihl := int(pkt[0]&0x0f) * 4
		frag := binary.BigEndian.Uint16(pkt[6:])
		if frag&0x4000 == 0 || frag&0x1fff != 0 || pkt[16]>>4 == 0xe || ihl < 20 || len(pkt) < ihl+8 {
			return nil
		}
		if pkt[9] == 1 && pkt[ihl] != 8 { // an ICMP message other than an echo request
			return nil
		}
		out := make([]byte, 28+ihl+8)
		out[0], out[8], out[9] = 0x45, 64, 1
		binary.BigEndian.PutUint16(out[2:], uint16(len(out)))
		copy(out[12:16], pkt[16:20])
		copy(out[16:20], pkt[12:16])
		checksum.Header(out)
		out[20], out[21] = 3, 4
		binary.BigEndian.PutUint16(out[26:], uint16(within))
		copy(out[28:], pkt[:ihl+8])
		binary.BigEndian.PutUint16(out[22:], checksum.Of(0, out[20:]))
		return out
	case len(pkt) >= 48 && pkt[0]>>4 == 6:
		if pkt[24] == 0xff || pkt[6] == 58 && pkt[40] < 128 {
			return nil // to a group, or an error itself
		}
		quote := pkt[:min(len(pkt), 1280-48)]
		out := make([]byte, 48+len(quote))
		out[0], out[6], out[7] = 0x60, 58, 64
		binary.BigEndian.PutUint16(out[4:], uint16(8+len(quote)))
		copy(out[8:24], pkt[24:40])
		copy(out[24:40], pkt[8:24])
		out[40] = 2
		binary.BigEndian.PutUint32(out[44:], uint32(within))
		copy(out[48:], quote)
		// Over the addresses, the length and the next header too.
		binary.BigEndian.PutUint16(out[42:], checksum.Of(uint32(8+len(quote))+58, out[8:]))
		return out
	}
	return nil
}
