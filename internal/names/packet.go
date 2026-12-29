// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"encoding/binary"
	"net/netip"

	"github.com/AFK-in-RL/tsubasa/checksum"
)

// datagram is a UDP packet taken apart.
type datagram struct {
	Src, Dst netip.AddrPort
	Payload  []byte // a view into the packet it was read from
}

// parseUDP4 reads an unfragmented IPv4 UDP packet as it comes off the adapter.
func parseUDP4(pkt []byte) (d datagram, ok bool) {
	if len(pkt) < 28 || pkt[0]>>4 != 4 || pkt[9] != 17 {
		return d, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl+8 || int(binary.BigEndian.Uint16(pkt[2:])) != len(pkt) {
		return d, false
	}
	if binary.BigEndian.Uint16(pkt[6:])&0x3fff != 0 { // a fragment
		return d, false
	}
	udp := pkt[ihl:]
	if int(binary.BigEndian.Uint16(udp[4:])) != len(udp) {
		return d, false
	}
	return datagram{
		Src:     netip.AddrPortFrom(netip.AddrFrom4([4]byte(pkt[12:16])), binary.BigEndian.Uint16(udp)),
		Dst:     netip.AddrPortFrom(netip.AddrFrom4([4]byte(pkt[16:20])), binary.BigEndian.Uint16(udp[2:])),
		Payload: udp[8:],
	}, true
}

// parseUDP reads a UDP packet of either family as it comes off the adapter.
// An IPv6 one with anything between its header and the UDP one is not read.
func parseUDP(pkt []byte) (d datagram, ok bool) {
	if len(pkt) < 48 || pkt[0]>>4 != 6 {
		return parseUDP4(pkt)
	}
	udp := pkt[40:]
	if pkt[6] != 17 || int(binary.BigEndian.Uint16(pkt[4:]))+40 != len(pkt) || int(binary.BigEndian.Uint16(udp[4:])) != len(udp) {
		return d, false
	}
	return datagram{
		Src:     netip.AddrPortFrom(netip.AddrFrom16([16]byte(pkt[8:24])), binary.BigEndian.Uint16(udp)),
		Dst:     netip.AddrPortFrom(netip.AddrFrom16([16]byte(pkt[24:40])), binary.BigEndian.Uint16(udp[2:])),
		Payload: udp[8:],
	}, true
}

// buildUDP is buildUDP4 for either family: that of src and dst, which is one.
func buildUDP(src, dst netip.AddrPort, payload []byte) (pkt []byte, ok bool) {
	if src.Addr().Is4() || dst.Addr().Is4() {
		return buildUDP4(src, dst, payload)
	}
	n := 8 + len(payload)
	if n > 65535 || !src.Addr().Is6() || !dst.Addr().Is6() {
		return nil, false
	}
	pkt = make([]byte, 40+n)
	pkt[0] = 0x60
	binary.BigEndian.PutUint16(pkt[4:], uint16(n))
	pkt[6], pkt[7] = 17, 64 // UDP, hop limit
	s, d := src.Addr().As16(), dst.Addr().As16()
	copy(pkt[8:], s[:])
	copy(pkt[24:], d[:])
	udp := pkt[40:]
	binary.BigEndian.PutUint16(udp, src.Port())
	binary.BigEndian.PutUint16(udp[2:], dst.Port())
	binary.BigEndian.PutUint16(udp[4:], uint16(n))
	copy(udp[8:], payload)
	binary.BigEndian.PutUint16(udp[6:], checksum.UDP(17+uint32(n), pkt[8:]))
	return pkt, true
}

// Packet is the UDP packet from src to dst with payload in it.
func Packet(src, dst netip.AddrPort, payload []byte) (pkt []byte, ok bool) {
	return buildUDP(src, dst, payload)
}

// buildUDP4 makes the IPv4 UDP packet that carries payload from src to dst,
// checksums filled in. ok is false when it would not fit in one packet.
func buildUDP4(src, dst netip.AddrPort, payload []byte) (pkt []byte, ok bool) {
	total := 28 + len(payload)
	if total > 65535 || !src.Addr().Is4() || !dst.Addr().Is4() {
		return nil, false
	}
	pkt = make([]byte, total)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:], uint16(total))
	pkt[8] = 64 // TTL
	pkt[9] = 17 // UDP
	s, d := src.Addr().As4(), dst.Addr().As4()
	copy(pkt[12:], s[:])
	copy(pkt[16:], d[:])
	checksum.Header(pkt)
	udp := pkt[20:]
	binary.BigEndian.PutUint16(udp, src.Port())
	binary.BigEndian.PutUint16(udp[2:], dst.Port())
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	copy(udp[8:], payload)
	binary.BigEndian.PutUint16(udp[6:], checksum.UDP(17+uint32(len(udp)), pkt[12:]))
	return pkt, true
}
