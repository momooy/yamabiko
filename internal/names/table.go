// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"net/netip"
	"sort"
	"time"
)

// The table is what the desk has learned: which names resolved to which
// addresses, and which way each of those names is to go. From that it works
// out, for every address, whether the system's own split -- the direct set
// outside the tunnel, the rest inside -- already sends it the right way, and if
// not, the single-address route that would.
//
// An address is the same for every name that resolves to it, so when names that
// are to go different ways share one, one of them loses. The tunnel wins: a
// name that was to go direct still works through the tunnel, while a name that
// was to go through the tunnel may not work outside it, and should not be seen
// there.
//
// Inside the tunnel the same holds between lanes. An address given as the
// answer for a name that a rule sends by a lane is that name's, against one
// no rule sends anywhere in particular: that one works by any exit, while the
// one with a rule may work by its own only. Between two lanes the later answer
// has it: the connection an answer is asked for follows it at once.
//
// Where a line about who connects comes before a name's own (Rules.Open), its addresses come
// into the tunnel whichever way it goes, for each connection to be looked at there.

const (
	routeNone   = 0
	routeTunnel = 1
	routeDirect = 2
)

// change is one route to make or take out.
type change struct {
	Addr   netip.Addr
	Route  int // routeTunnel or routeDirect: set it; routeNone: clear what is there
	Before int // the route the address had
}

// entry is what the table knows of one address: until when some name that
// resolved to it is to go through the tunnel, until when some name is to go
// outside it, and the route it has. Kept per kind rather than per name, an
// answer costs the same however many names share the address.
type entry struct {
	tunnelUntil, directUntil time.Time
	routed                   int
	seen                     time.Time
	held                     time.Time // until then a name that is to go through the tunnel has it, and not for a look alone
	name                     string    // the name of a lane that it was the answer for, until nameUntil
	lane                     string
	nameUntil                time.Time
}

type table struct {
	direct  *Set                  // the addresses the system sends outside the tunnel
	skip    func(netip.Addr) bool // addresses never to route
	carry6  bool                  // the tunnel carries IPv6: its addresses are remembered, for their lanes
	hold    time.Duration         // how long an answer counts, at least
	max     int                   // how many addresses to remember
	entries map[netip.Addr]*entry
	// conflicts counts answers that put a name to go direct on an address
	// another name holds in the tunnel.
	conflicts uint64
	// laneConflicts counts answers that put a lane's name on an address another
	// lane's name holds.
	laneConflicts uint64
}

func newTable(direct *Set, skip func(netip.Addr) bool, carry6 bool) *table {
	return &table{direct: direct, skip: skip, carry6: carry6, hold: time.Hour, max: 8192, entries: map[netip.Addr]*entry{}}
}

// routable reports whether a is an address the desk may route: a public
// unicast one that nothing has set apart.
func (t *table) routable(a netip.Addr) bool {
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	if !a.Is4() {
		if !t.carry6 {
			return false
		}
	} else if b := a.As4(); b[0] == 100 && b[1]&0xC0 == 64 { // 100.64.0.0/10, carrier NAT
		return false
	}
	return t.skip == nil || !t.skip(a)
}

// wanted is the route e's address needs now, given who still holds it.
func (t *table) wanted(a netip.Addr, e *entry, now time.Time) int {
	natural := routeTunnel
	if t.direct.Contains(a) {
		natural = routeDirect
	}
	want := natural
	switch {
	case e.tunnelUntil.After(now):
		want = routeTunnel
	case e.directUntil.After(now):
		want = routeDirect
	}
	if want == natural {
		return routeNone // the system already sends it that way
	}
	return want
}

// learn records that name, which is to go the way verdict says, resolved to
// addrs, and returns the routes to change for it. A name with no verdict goes
// wherever its address goes by itself; it is recorded only when veto is set and
// that way is the tunnel, so that it can keep its address there against a name
// ruled direct. look has its connections come in, whichever way it goes. With a
// lane, a connection to one of addrs is for name for as long as this holds.
func (t *table) learn(now time.Time, name string, verdict Verdict, lane string, veto, look bool, addrs []addrTTL) []change {
	var out []change
	for _, at := range addrs {
		a := at.Addr
		if !t.routable(a) {
			continue
		}
		natural := !t.direct.Contains(a) // true: through the tunnel
		var tunnel bool
		switch {
		case verdict == Proxy || look:
			tunnel = true
		case verdict == Direct:
			tunnel = false
		default:
			if !veto || !natural {
				continue // it goes where the address goes, and can change nothing
			}
			tunnel = true
		}
		if !tunnel && !a.Is4() {
			continue // IPv6 has no way but the tunnel: there is no route outside to make
		}
		e := t.entries[a]
		if e == nil {
			if !tunnel && !natural {
				continue // direct, on an address that is direct anyway
			}
			if len(t.entries) >= t.max {
				out = append(out, t.evict(now)...)
			}
			e = &entry{}
			t.entries[a] = e
		}
		until := now.Add(t.hold)
		if ttl := now.Add(time.Duration(at.TTL) * time.Second); ttl.After(until) {
			until = ttl
		}
		if tunnel {
			if until.After(e.tunnelUntil) {
				e.tunnelUntil = until
			}
			if verdict != Direct && verdict != Block && until.After(e.held) {
				e.held = until
			}
		} else {
			if verdict == Direct && e.tunnelUntil.After(now) {
				t.conflicts++
			}
			if until.After(e.directUntil) {
				e.directUntil = until
			}
		}
		e.seen = now
		if lane != "" {
			if e.name != "" && e.lane != lane && e.nameUntil.After(now) {
				t.laneConflicts++
			}
			e.name, e.lane, e.nameUntil = name, lane, until
		}
		if want := t.wanted(a, e, now); want != e.routed {
			out = append(out, change{a, want, e.routed})
			e.routed = want
		}
	}
	return out
}

// of is the name of a lane that has a, and whether one that is to go through the tunnel does.
func (t *table) of(a netip.Addr, now time.Time) (name string, held bool) {
	e := t.entries[a]
	if e == nil {
		return "", false
	}
	if e.nameUntil.After(now) {
		name = e.name
	}
	return name, e.held.After(now)
}

// evict makes room: what has run out goes first, then, of the addresses that
// hold no route, those seen longest ago, an eighth of the table at a time, so
// that a full table is not searched at every answer. An address that holds a
// route goes only when nothing else is left to go, so that a flood of answers
// for addresses that need none cannot push out the ones that do.
func (t *table) evict(now time.Time) []change {
	out := t.sweep(now)
	if len(t.entries) < t.max {
		return out
	}
	type aged struct {
		a      netip.Addr
		seen   time.Time
		routed bool
	}
	all := make([]aged, 0, len(t.entries))
	for a, e := range t.entries {
		all = append(all, aged{a, e.seen, e.routed != routeNone})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].routed != all[j].routed {
			return !all[i].routed // the routeless first
		}
		return all[i].seen.Before(all[j].seen)
	})
	n := t.max / 8
	if n < 1 {
		n = 1
	}
	for _, v := range all[:n] {
		e := t.entries[v.a]
		delete(t.entries, v.a)
		if e.routed != routeNone {
			out = append(out, change{v.a, routeNone, e.routed})
		}
	}
	return out
}

// sweep drops what has run out and returns the routes that go with it.
func (t *table) sweep(now time.Time) []change {
	var out []change
	for a, e := range t.entries {
		want := t.wanted(a, e, now)
		if want != e.routed {
			out = append(out, change{a, want, e.routed})
			e.routed = want
		}
		if !e.tunnelUntil.After(now) && !e.directUntil.After(now) {
			delete(t.entries, a)
		}
	}
	return out
}

// reset forgets everything and returns the routes to take out.
func (t *table) reset() []change {
	var out []change
	for a, e := range t.entries {
		if e.routed != routeNone {
			out = append(out, change{a, routeNone, e.routed})
		}
	}
	t.entries = map[netip.Addr]*entry{}
	return out
}

// changed is what is to be done to the routes of was for those of is.
func changed(was, is map[netip.Addr]*entry) (out []change) {
	routed := func(m map[netip.Addr]*entry, a netip.Addr) int {
		if e := m[a]; e != nil {
			return e.routed
		}
		return routeNone
	}
	for a, e := range was {
		if want := routed(is, a); want != e.routed {
			out = append(out, change{a, want, e.routed})
		}
	}
	for a, e := range is {
		if was[a] == nil && e.routed != routeNone {
			out = append(out, change{a, e.routed, routeNone})
		}
	}
	return out
}

// routes counts the routes the table holds, by kind.
func (t *table) routes() (tunnel, direct int) {
	for _, e := range t.entries {
		switch e.routed {
		case routeTunnel:
			tunnel++
		case routeDirect:
			direct++
		}
	}
	return tunnel, direct
}
