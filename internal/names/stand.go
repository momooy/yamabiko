// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"context"
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// A name that was not asked for in the last hour has its answer a round trip through the tunnel
// away, and the page of a site that is new waits for three or four such names one after another.
// So the application is given an address that stands for the name, at once, and the question goes
// on as it would have. The answer comes here, and says what the name's addresses are: whoever asks
// next is given those (cache.go). What is sent to the stand-in is known to be for the name: a
// connection can begin by that (Stand), and what else there is waits for the answer (Packets).

// StandIns is where they are from: the upper half of what is kept for tests between networks (RFC
// 2544). It is nobody's on the internet, and a browser takes it for a public address, which it does
// not a private one or one of a carrier's.
var StandIns = netip.MustParsePrefix("198.19.0.0/16")

const (
	standTTL   = 1              // seconds
	standAgain = time.Hour      // a name is answered so once in this, and what is known of it holds as long
	standKept  = 24 * time.Hour // one that nobody goes by is remembered for this long (Remember)
	maxStands  = 4096

	// Who has a stand-in for an answer does not ask again. The desk does, so long after, and after
	// twice as long each time.
	askAgain = time.Second
	maxAsked = 3
)

// answer is what the addresses of a name are, once known is closed.
type answer struct {
	known chan struct{}
	addrs []netip.Addr
}

func answered(addrs []netip.Addr) *answer {
	a := &answer{known: make(chan struct{}), addrs: addrs}
	close(a.known)
	return a
}

func (a *answer) isKnown() bool {
	select {
	case <-a.known:
		return true
	default:
		return false
	}
}

// stand is a stand-in as the desk has it.
type stand struct {
	name     string
	addr     netip.Addr
	resolver netip.AddrPort // whom the name was asked of
	used     time.Time      // given, or gone by
	said     *answer
	at       time.Time // when that was; zero: nobody has said
	asked    int
	again    *time.Timer // nil: no question is out
}

// Stand is what there is to a stand-in for who goes by it.
type Stand struct {
	Name     string
	Resolver netip.AddrPort // who is asked for it
	Lane     string         // the lane that a rule gives it; "" is the exit in use
	Inside   bool           // it goes into the tunnel, by what is known of it now: a connection can begin by it
	// ByAddress says that no rule is about the name, and one is about some addresses: where it goes is
	// certain once its own is known.
	ByAddress bool
	said      *answer
}

// WhenKnown is a doorbell: it is closed once the addresses are known, which Known has then.
func (s Stand) WhenKnown() <-chan struct{} { return s.said.known }

// Known is the addresses of the name, if they are known by now. It may have none.
func (s Stand) Known() (addrs []netip.Addr, ok bool) {
	if s.said.isKnown() {
		return s.said.addrs, true
	}
	return nil, false
}

// Addrs waits until they are.
func (s Stand) Addrs(ctx context.Context) []netip.Addr {
	select {
	case <-s.said.known:
		return s.said.addrs
	case <-ctx.Done():
		return nil
	}
}

// Stand says what a stands for, if it is a stand-in. One of an earlier run that this one does not
// know stands for nothing: a name without an address.
func (d *Desk) Stand(a netip.Addr) (s Stand, ok bool) {
	if a = a.Unmap(); !StandIns.Contains(a) {
		return s, false
	}
	now := d.opt().Now()
	d.mu.Lock()
	st := d.standAt[a]
	if st == nil {
		d.mu.Unlock()
		return Stand{said: answered(nil)}, true
	}
	st.used = now
	var ask []byte
	if st.said.isKnown() && now.Sub(st.at) >= standAgain { // whoever goes by it has had it for long
		ask = d.askLocked(st)
	}
	r := d.rules.Load()
	verdict, _ := r.Match(st.name)
	s = Stand{st.name, st.resolver, d.LaneOfName(st.name), d.insideLocked(st.name, now), verdict == None && r.HasNets(), st.said}
	d.mu.Unlock()
	if ask != nil {
		d.opt().Ask(ask)
	}
	return s, true
}

func addrsOf(msg []byte) (out []netip.Addr) {
	_, _, _, _, addrs, _ := parseResponse(msg)
	for _, a := range addrs {
		out = append(out, a.Addr)
	}
	return out
}

// insideLocked says whether name goes into the tunnel by what is known now: by a rule, or by what
// a probe found of it or of its site.
func (d *Desk) insideLocked(name string, now time.Time) bool {
	if v, _ := d.rules.Load().Match(name); v != None || !d.opt().Auto {
		return v == Proxy
	}
	c, ok := d.sorted(d.classes, name, now)
	if !ok {
		c, ok = d.sorted(d.sites, siteOf(name), now)
	}
	return ok && !c.domestic
}

// connectedTo says whether name is asked for, in msg, so that something can be connected to: it is
// one that somebody may have on the internet, and who asks does not look at the answer itself. Of
// any other name, a printer's say, who asks is to hear that there is none.
func connectedTo(name string, msg []byte, end int) bool {
	suffix, icann := publicsuffix.PublicSuffix(name)
	switch {
	case len(suffix) == len(name) || !icann && !strings.Contains(suffix, "."):
		return false
	case name == "dns.msftncsi.com": // Windows says that there is no internet where that has another address than it knows
		return false
	case digits(name) >= 4: // an address in the name, which a list of senders of spam, or the like, has an answer to
		return false
	}
	// With DO in its OPT record the question asks for signatures (RFC 3225), to check the answer by.
	return len(msg) < end+11 || msg[end] != 0 || binary.BigEndian.Uint16(msg[end+1:]) != typeOPT || msg[end+7]&0x80 == 0
}

// digits is how many labels of only digits name begins with.
func digits(name string) (n int) {
	for label := range strings.SplitSeq(name, ".") {
		if strings.Trim(label, "0123456789") != "" {
			break
		}
		n++
	}
	return n
}

// standIn answers u's question, q, which goes on into the tunnel, by a stand-in for the name, where
// a connection can begin by it. If the name was answered so in the last hour the answer of then is
// not one that was kept, and this one is waited for.
func (d *Desk) standIn(u datagram, q question, now time.Time) {
	by := d.opt().ByName
	if q.Type != typeA || by == nil || !connectedTo(q.Name, u.Payload, q.end) || !by(u.Src.Addr(), d.LaneOfName(q.Name), u.Dst.Addr()) {
		return
	}
	key := holdKey{u.Src, u.Dst, binaryID(u.Payload)}
	d.mu.Lock()
	st := d.stands[q.Name]
	if _, has := d.renewals[key]; has || !d.insideLocked(q.Name, now) || st != nil && st.said.isKnown() && now.Sub(st.at) < standAgain {
		d.mu.Unlock()
		return // it has its answer, or goes another way, or is to wait
	}
	if st == nil {
		st = d.standLocked(q.Name, d.freeLocked())
	}
	st.used, st.resolver = now, u.Dst
	d.outLocked(st, key)
	d.stats.StoodIn++
	addr := st.addr
	d.mu.Unlock()
	msg := reply(u.Payload, q, rcodeOK)
	binary.BigEndian.PutUint16(msg[6:], 1)
	d.answer(u, appendAddr(msg, q.Type, standTTL, addr))
}

// standLocked makes a the stand-in for name.
func (d *Desk) standLocked(name string, a netip.Addr) *stand {
	if len(d.stands) >= maxStands { // the one that nobody has gone by for longest goes
		var oldest *stand
		for _, st := range d.stands {
			if oldest == nil || st.used.Before(oldest.used) {
				oldest = st
			}
		}
		delete(d.stands, oldest.name)
		delete(d.standAt, oldest.addr)
	}
	st := &stand{name: name, addr: a, said: answered(nil)}
	d.stands[name], d.standAt[a] = st, st
	return st
}

// freeLocked is the next address that stands for nothing. They go round, so that who keeps one for
// long does not find another name behind it.
func (d *Desk) freeLocked() netip.Addr {
	first := StandIns.Addr().As4()
	for {
		if d.standNext++; d.standNext == 0 || d.standNext == 0xffff {
			continue
		}
		if a := netip.AddrFrom4([4]byte{first[0], first[1], byte(d.standNext >> 8), byte(d.standNext)}); d.standAt[a] == nil {
			return a
		}
	}
}

// outLocked notes that a question for st's name is out, by key, and that it is unknown until that is
// answered.
func (d *Desk) outLocked(st *stand, key holdKey) {
	d.stood[key] = st
	if st.said.isKnown() {
		st.said = &answer{known: make(chan struct{})}
	}
	if st.again == nil {
		st.asked = 1
		st.again = time.AfterFunc(askAgain, func() { d.askAgain(st) })
	}
}

// askLocked is a question of the desk's own for st's name, to be asked. nil: it cannot be.
func (d *Desk) askLocked(st *stand) []byte {
	msg, ok := buildQuery(uint16(d.seq.Add(1)*40503), st.name, typeA, netip.Prefix{})
	from := netip.AddrPortFrom(StandIns.Addr(), uint16(49152+rand.IntN(16384)))
	if !ok || d.opt().Ask == nil {
		return nil
	}
	pkt, ok := buildUDP(from, st.resolver, msg)
	if ok {
		d.outLocked(st, holdKey{from, st.resolver, binaryID(msg)})
	}
	return pkt
}

// askAgain asks for st's name once more, or gives up.
func (d *Desk) askAgain(st *stand) {
	d.mu.Lock()
	if st.again == nil {
		d.mu.Unlock()
		return // it has its answer
	}
	var ask []byte
	if st.asked < maxAsked {
		st.again.Reset(askAgain << st.asked)
		st.asked++
		ask = d.askLocked(st)
	} else {
		d.settleLocked(st, nil, time.Time{})
	}
	d.mu.Unlock()
	if ask != nil {
		d.opt().Ask(ask)
	}
}

// settle has it known what the name's addresses are.
func (d *Desk) settle(st *stand, addrs []netip.Addr, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.settleLocked(st, addrs, now)
}

func (d *Desk) settleLocked(st *stand, addrs []netip.Addr, now time.Time) {
	if st.said.isKnown() {
		return
	}
	if st.again != nil {
		st.again.Stop()
		st.again = nil
	}
	for key, x := range d.stood {
		if x == st { // what else comes to it is for nobody
			delete(d.stood, key)
			d.settledLocked(key, st.name)
		}
	}
	st.at, st.said.addrs = now, addrs
	close(st.said.known)
}

// Outside says whether the system sends what is for a outside the tunnel, as far as the desk knows:
// to a network of this machine's, or to one that goes direct.
func (d *Desk) Outside(a netip.Addr) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.outsideLocked(a.Unmap())
}

func (d *Desk) outsideLocked(a netip.Addr) bool {
	if !d.table.routable(a) {
		return true
	}
	if e := d.table.entries[a]; e != nil && e.routed != routeNone {
		return e.routed == routeDirect
	}
	if out, has := d.NetOut(a); has {
		return out
	}
	return d.table.direct.Contains(a)
}

// Stood is a stand-in as it is remembered.
type Stood struct {
	Name     string         `json:"n"`
	Addr     netip.Addr     `json:"a"`
	Resolver netip.AddrPort `json:"r"`
	Used     time.Time      `json:"u"`
}

// recallStandLocked takes back one of an earlier run's, for a program that has it still.
func (d *Desk) recallStandLocked(s Stood, now time.Time) bool {
	if s.Name == "" || !StandIns.Contains(s.Addr) || !s.Resolver.IsValid() || now.Sub(s.Used) >= standKept || len(d.stands) >= maxStands ||
		d.stands[s.Name] != nil || d.standAt[s.Addr] != nil {
		return false
	}
	st := d.standLocked(s.Name, s.Addr)
	st.resolver, st.used = s.Resolver, s.Used
	return true
}
