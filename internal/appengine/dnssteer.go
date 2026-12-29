// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package appengine

import (
	"net/netip"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/checksum"
)

const maxDNSMappings = 1 << 16

// dnsSteer implements the "smart" app bucket's DNS behaviour. A smart flow
// rides the tunnel like a proxied flow, but its DNS queries are redirected to a
// chosen resolver beyond the tunnel: since the query leaves from the server's
// end AND is addressed to a resolver there, the app gets the answers a client
// at the server's end would (e.g. a game resolves to the servers nearest the
// exit) instead of the locally tuned result its configured resolver would
// return.
//
// Query rewrites an outbound DNS packet's destination to the resolver and
// remembers the address the app originally used; Reply restores that address on
// the way back so the app sees an answer from the resolver it addressed. It is
// a small destination-NAT.
type dnsSteer struct {
	mu       sync.Mutex
	resolver netip.Addr
	orig     map[dnsKey]dnsVal
	nextID   uint16
	now      func() time.Time
	swept    time.Time
}

type dnsKey struct {
	proto uint8
	app   netip.AddrPort // the app's own endpoint (src on query, dst on reply)
	id    uint16         // rewritten DNS transaction ID for UDP; zero for TCP
}

type dnsVal struct {
	resolver netip.Addr // the resolver the app originally addressed
	origID   uint16     // original UDP DNS transaction ID
	lastSeen time.Time
}

// newDNSSteer redirects smart-bucket DNS to resolver (e.g. 1.1.1.1, 8.8.8.8).
func newDNSSteer(resolver netip.Addr) *dnsSteer {
	return &dnsSteer{resolver: resolver, orig: make(map[dnsKey]dnsVal), now: time.Now}
}

// Query rewrites an app→resolver DNS packet (UDP/TCP dst port 53) so it targets
// the configured overseas resolver. It returns false (untouched) for non-DNS
// packets, or if the packet is already addressed to that resolver.
func (s *dnsSteer) Query(pkt []byte) bool {
	ihl, proto, ok := ipv4Header(pkt)
	if !ok || !s.resolver.Is4() || be16(pkt[ihl+2:]) != 53 {
		return false
	}
	origDst := addr4(pkt[16:20])
	if origDst == s.resolver {
		return false
	}
	app := netip.AddrPortFrom(addr4(pkt[12:16]), be16(pkt[ihl:]))
	key := dnsKey{proto: proto, app: app}
	origID := uint16(0)
	if proto == 17 {
		if len(pkt) < ihl+10 { // UDP header plus the DNS transaction ID
			return false
		}
		origID = be16(pkt[ihl+8:])
		key.id = origID
	}

	s.mu.Lock()
	s.sweepLocked()
	_, keyExists := s.orig[key]
	willInsert := proto == 17 || !keyExists
	if willInsert && len(s.orig) >= maxDNSMappings {
		// Keep hostile or broken clients that never receive replies from growing
		// this process without bound. At this extreme limit, sacrificing one old
		// in-flight lookup is safer than an unbounded control-plane allocation.
		for old := range s.orig {
			delete(s.orig, old)
			break
		}
	}
	if proto == 17 {
		// Applications may reuse one UDP socket for concurrent queries to
		// different resolvers, even with the same transaction ID. Give each
		// in-flight query a unique on-wire ID so replies restore the right
		// source resolver instead of whichever query happened to run last.
		if _, occupied := s.orig[key]; occupied {
			found := false
			for range 1 << 16 {
				s.nextID++
				candidate := dnsKey{proto: proto, app: app, id: s.nextID}
				if _, used := s.orig[candidate]; !used {
					key = candidate
					found = true
					break
				}
			}
			if !found {
				s.mu.Unlock()
				return false
			}
		}
	}
	s.orig[key] = dnsVal{resolver: origDst, origID: origID, lastSeen: s.now()}
	s.mu.Unlock()

	r := s.resolver.As4()
	copy(pkt[16:20], r[:])
	if proto == 17 && key.id != origID {
		putBE16(pkt[ihl+8:], key.id)
	}
	fixChecksums(pkt, ihl, proto)
	return true
}

// Reply restores the source of a DNS answer (from the overseas resolver, src
// port 53) back to the resolver address the app originally used, so the answer
// looks like it came from where the app sent the query. Returns false if it is
// not a steered reply.
func (s *dnsSteer) Reply(pkt []byte) bool {
	ihl, proto, ok := ipv4Header(pkt)
	if !ok || be16(pkt[ihl:]) != 53 || addr4(pkt[12:16]) != s.resolver {
		return false
	}
	app := netip.AddrPortFrom(addr4(pkt[16:20]), be16(pkt[ihl+2:]))
	key := dnsKey{proto: proto, app: app}
	if proto == 17 {
		if len(pkt) < ihl+10 {
			return false
		}
		key.id = be16(pkt[ihl+8:])
	}

	s.mu.Lock()
	v, ok := s.orig[key]
	if ok {
		if proto == 17 {
			delete(s.orig, key) // one UDP response completes the transaction
		} else {
			v.lastSeen = s.now()
			s.orig[key] = v
		}
	}
	s.mu.Unlock()
	if !ok {
		return false
	}

	o := v.resolver.As4()
	copy(pkt[12:16], o[:])
	if proto == 17 && key.id != v.origID {
		putBE16(pkt[ihl+8:], v.origID)
	}
	fixChecksums(pkt, ihl, proto)
	return true
}

// dnsIdle is how long a mapping is kept with nothing asked or answered by it.
const dnsIdle = 5 * time.Minute

// sweepLocked drops the mappings past that, looked for as often.
func (s *dnsSteer) sweepLocked() {
	now := s.now()
	if now.Sub(s.swept) < dnsIdle {
		return
	}
	s.swept = now
	for k, v := range s.orig {
		if now.Sub(v.lastSeen) > dnsIdle {
			delete(s.orig, k)
		}
	}
}

// ipv4Header validates an IPv4 TCP/UDP packet and returns its header length and
// protocol. Fragmented packets are rejected because rewriting transport ports
// safely requires IP reassembly, which this does not do.
func ipv4Header(pkt []byte) (ihl int, proto uint8, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return 0, 0, false
	}
	ihl = int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl+4 {
		return 0, 0, false
	}
	total := int(be16(pkt[2:4]))
	if total < ihl+4 || total != len(pkt) {
		return 0, 0, false
	}
	if be16(pkt[6:8])&0x3fff != 0 { // MF flag or non-zero fragment offset
		return 0, 0, false
	}
	proto = pkt[9]
	l4Len := total - ihl
	switch proto {
	case 6: // TCP
		if l4Len < 20 {
			return 0, 0, false
		}
		tcpHeaderLen := int(pkt[ihl+12]>>4) * 4
		if tcpHeaderLen < 20 || tcpHeaderLen > l4Len {
			return 0, 0, false
		}
	case 17: // UDP
		if l4Len < 8 || int(be16(pkt[ihl+4:])) != l4Len {
			return 0, 0, false
		}
	default:
		return 0, 0, false
	}
	return ihl, proto, true
}

func addr4(b []byte) netip.Addr { return netip.AddrFrom4([4]byte{b[0], b[1], b[2], b[3]}) }
func be16(b []byte) uint16      { return uint16(b[0])<<8 | uint16(b[1]) }
func putBE16(b []byte, v uint16) {
	b[0] = byte(v >> 8)
	b[1] = byte(v)
}

// fixChecksums has them right after a rewrite: the IPv4 header's, and that of the TCP or UDP behind it,
// with the pseudo-header.
func fixChecksums(pkt []byte, ihl int, proto uint8) {
	checksum.Header(pkt)
	l4 := pkt[ihl:]
	beside := uint32(proto) + uint32(len(l4))
	switch {
	case proto == 6 && len(l4) >= 18:
		l4[16], l4[17] = 0, 0
		putBE16(l4[16:], checksum.Of(beside, pkt[12:20], l4))
	case proto == 17 && len(l4) >= 8:
		l4[6], l4[7] = 0, 0
		putBE16(l4[6:], checksum.UDP(beside, pkt[12:20], l4))
	}
}
