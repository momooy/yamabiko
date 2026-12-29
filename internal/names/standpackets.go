// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/checksum"
)

// Packets is a packet router that has what is sent to a stand-in, and is not of a connection that
// began by the name, go to the first of the name's addresses: a call, a game, a ping. It waits for
// the answer that says which that is, as the application would have, and what comes back is from the
// stand-in again. It goes last of the routers: what goes as a stream does not get here.
type Packets struct {
	desk *Desk
	send func(pkt []byte) // into the tunnel, behind this router

	mu     sync.Mutex
	held   map[netip.Addr][][]byte // by stand-in: what waits for its answer
	legs   map[leg]*went
	pieces map[leg]netip.Addr // of packets that come in pieces, of which only the first has the ports: by the packet's number
}

// leg is what the packets of one flow have in common once they are on their way.
type leg struct {
	app, to netip.Addr
	proto   byte
	id      uint32 // the ports, the application's first; of an ICMP echo, its identifier
}

type went struct {
	to   netip.Addr // the stand-in
	last time.Time
}

const (
	maxHeldUp = 8 // packets to one stand-in
	maxLegs   = 4096
	legIdle   = 5 * time.Minute
	maxPieces = 64
)

// Packets makes one; send takes what has waited.
func (d *Desk) Packets(send func(pkt []byte)) *Packets {
	return &Packets{desk: d, send: send, held: map[netip.Addr][][]byte{}, legs: map[leg]*went{}, pieces: map[leg]netip.Addr{}}
}

func (p *Packets) RouteOutbound(pkt []byte) (forward bool) {
	if !whole4(pkt) {
		return true
	}
	a := netip.AddrFrom4([4]byte(pkt[16:]))
	s, ok := p.desk.Stand(a)
	if !ok {
		return true
	}
	if addrs, known := s.Known(); known {
		return p.turn(pkt, a, addrs)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, waits := p.held[a]; !waits {
		go p.release(a, s)
	}
	if q := p.held[a]; len(q) < maxHeldUp {
		p.held[a] = append(q, slices.Clone(pkt))
	}
	return false
}

// release lets go what waits for s, which a stands for, once that is known.
func (p *Packets) release(a netip.Addr, s Stand) {
	addrs := s.Addrs(context.Background())
	p.mu.Lock()
	q := p.held[a]
	delete(p.held, a)
	p.mu.Unlock()
	for _, pkt := range q {
		if p.turn(pkt, a, addrs) {
			p.send(pkt)
		}
	}
}

// turn has pkt, sent to a, go to the first of addrs, and says whether there is one.
func (p *Packets) turn(pkt []byte, a netip.Addr, addrs []netip.Addr) bool {
	i := slices.IndexFunc(addrs, netip.Addr.Is4)
	if i < 0 {
		return false
	}
	setAddr(pkt, 16, addrs[i])
	l, _ := legOf(pkt, false)
	now := p.desk.opt().Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.legs) >= maxLegs && p.legs[l] == nil {
		for l, w := range p.legs {
			if now.Sub(w.last) >= legIdle {
				delete(p.legs, l)
			}
		}
		if len(p.legs) >= maxLegs { // whoever is still there makes it again with the next it sends
			clear(p.legs)
		}
	}
	if w := p.legs[l]; w != nil {
		w.to, w.last = a, now
	} else {
		p.legs[l] = &went{a, now}
	}
	return true
}

func (p *Packets) RouteInbound(pkt []byte) (deliver bool) {
	if !whole4(pkt) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.legs) == 0 {
		return true
	}
	l, first := legOf(pkt, true)
	number := l
	number.id = uint32(binary.BigEndian.Uint16(pkt[4:]))
	if !first {
		if a, ok := p.pieces[number]; ok {
			setAddr(pkt, 12, a)
		}
		return true
	}
	if w := p.legs[l]; w != nil {
		w.last = p.desk.opt().Now()
		setAddr(pkt, 12, w.to)
		if pkt[6]&0x20 != 0 { // more of it is to come
			if len(p.pieces) >= maxPieces {
				clear(p.pieces)
			}
			p.pieces[number] = w.to
		}
		return true
	}
	// What a router says of a packet that did not get there names where that was sent on to.
	icmp := pkt[int(pkt[0]&15)*4:]
	if pkt[9] != 1 || len(icmp) < 8 || icmp[0] != 3 && icmp[0] != 11 || !whole4(icmp[8:]) {
		return true
	}
	if l, _ = legOf(icmp[8:], false); p.legs[l] != nil {
		setAddr(icmp[8:], 16, p.legs[l].to)
		icmp[2], icmp[3] = 0, 0
		binary.BigEndian.PutUint16(icmp[2:], checksum.Of(0, icmp))
	}
	return true
}

// whole4 says whether pkt is of IPv4, with all of its header.
func whole4(pkt []byte) bool {
	return len(pkt) >= 20 && pkt[0]>>4 == 4 && pkt[0]&15 >= 5 && len(pkt) >= int(pkt[0]&15)*4
}

// legOf is what pkt is of, or, back, what it answers; first is false for a piece of a packet that is
// not its first, which does not say.
func legOf(pkt []byte, back bool) (l leg, first bool) {
	l = leg{app: netip.AddrFrom4([4]byte(pkt[12:])), to: netip.AddrFrom4([4]byte(pkt[16:])), proto: pkt[9]}
	if back {
		l.app, l.to = l.to, l.app
	}
	if binary.BigEndian.Uint16(pkt[6:])&0x1fff != 0 {
		return l, false
	}
	b := pkt[int(pkt[0]&15)*4:]
	switch {
	case (l.proto == 6 || l.proto == 17) && len(b) >= 4:
		if l.id = binary.BigEndian.Uint32(b); back {
			l.id = l.id<<16 | l.id>>16
		}
	case l.proto == 1 && len(b) >= 8 && b[0]&^8 == 0: // an echo, or its answer
		l.id = uint32(binary.BigEndian.Uint16(b[4:]))
	}
	return l, true
}

// setAddr writes a at at in an IPv4 packet, and has the checksums it is in be right again.
func setAddr(pkt []byte, at int, a netip.Addr) {
	was, is := [4]byte(pkt[at:]), a.As4()
	copy(pkt[at:], is[:])
	head := int(pkt[0]&15) * 4
	checksum.Header(pkt)
	sum := head + 6
	if pkt[9] == 6 {
		sum = head + 16
	}
	if pkt[9] != 6 && pkt[9] != 17 || binary.BigEndian.Uint16(pkt[6:])&0x1fff != 0 || len(pkt) < sum+2 {
		return
	}
	s := binary.BigEndian.Uint16(pkt[sum:])
	if s == 0 && pkt[9] == 17 {
		return // it has none
	}
	for i := range was {
		was[i] = ^was[i]
	}
	if s = checksum.Of(uint32(^s), was[:], is[:]); s == 0 && pkt[9] == 17 { // RFC 1624
		s = 0xffff
	}
	binary.BigEndian.PutUint16(pkt[sum:], s)
}
