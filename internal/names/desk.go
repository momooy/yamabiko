// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package names decides, name by name, which way traffic goes: through the
// tunnel or outside it. It does that where the name is still known, at the DNS
// question an application asks before it connects.
//
// The desk sits on the adapter as the client's packet router. It reads each
// DNS question (UDP, port 53) on its way into the tunnel and takes one of four
// courses:
//
//   - a name ruled direct is asked of the domestic resolvers, outside the
//     tunnel, so that the answer is the address a client where the user is
//     would get;
//   - a name ruled proxy, or foreign, is left alone: the application's own
//     question goes through the tunnel to the resolver it was sent to;
//   - a name ruled into a lane is ruled proxy, by that lane's exit: its
//     question goes there too, and the addresses it is answered with are the
//     lane's (Lane), so that the connections to them are;
//   - a name ruled block is answered at once: no such name;
//   - a name no rule names is, when Auto is on, sorted by asking a resolver
//     through the tunnel what a client on a domestic network would be told.
//     An address that goes direct means the name is served domestically, and
//     from then on it is treated as direct; anything else leaves it foreign.
//
// Answers are then read for their addresses. Where the system's split by
// address -- the direct set outside the tunnel, the rest inside -- would send
// an address the other way than its name is to go, the desk adds a route for
// that one address, and only then lets the application have the answer.
//
// Every address an application is told is one a resolver gave, but for the first
// moments of a name that was not asked for lately (stand.go).
package names

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/AFK-in-RL/tsubasa/news"
)

// HostRouter makes and removes routes for single addresses.
type HostRouter interface {
	// Set routes addr through the tunnel, or outside it.
	Set(addr netip.Addr, viaTunnel bool) error
	// Clear removes the route Set made for addr.
	Clear(addr netip.Addr) error
}

// Options is what a desk is made of.
type Options struct {
	Rules *Rules
	// Direct is the set of addresses the system routes outside the tunnel.
	Direct *Set
	// Home is what an address has to be in for its name to be one of the home
	// country's. nil: Direct.
	Home *Set
	// Skip names addresses the desk must never route: the tunnel's servers
	// and the adapter's own subnet.
	Skip func(netip.Addr) bool
	// Auto sorts names no rule names by a probe through the tunnel.
	Auto bool
	// Refuse6 answers every AAAA question with no address: IPv6 is refused
	// while the tunnel is up, and an application told of none does not try.
	Refuse6 bool
	// Carry6 is the other way: IPv6 goes through the tunnel, and nowhere
	// else. A name that goes direct is given no IPv6 address, an AAAA
	// question about a name not sorted yet is held as its A question is, and
	// the IPv6 addresses the tunnel answers with are remembered for their
	// lanes.
	Carry6 bool
	// Domestic asks resolvers outside the tunnel. Tunnel asks through it; it is
	// what probes go by, and the second resort when Domestic does not answer.
	Domestic, Tunnel Resolver
	// Subnet is the domestic network a probe asks as for.
	Subnet netip.Prefix
	// Findings names all that what the probes find depends on: what was found by
	// other options is of no use (GoBy).
	Findings string
	// Own reports a local port as one of the resolvers' own sockets, whose
	// packets the desk must let through untouched.
	Own    func(port uint16) bool
	Routes HostRouter
	// Hosts says whether a name is one of our own, and its addresses: the desk
	// answers for it itself, whatever the rules say, and asks nobody.
	Hosts func(name string) (addrs []netip.Addr, ok bool)
	// HostsAt says whether a is an address at which the desk is asked because of
	// those names alone. Another name asked for there is one the system would have
	// asked the machine's own resolvers for: it goes direct.
	HostsAt func(a netip.Addr) bool
	// Near is who may know a name that no rule is about, of the network that the machine is in, or nil: that one is asked
	// for it then, and it goes direct.
	Near func(name string) Resolver
	// ServeStale keeps the answers that come through the tunnel and gives
	// them again, until their TTL and for this long after, while a question
	// renews them (cache.go). Zero keeps none.
	ServeStale time.Duration
	// ByName says whether from, who asks resolver for a name, can begin a connection by a
	// lane with that in the place of an address: a name that is new is then answered at
	// once, by a stand-in (stand.go). nil: nobody can.
	ByName func(from netip.Addr, lane string, resolver netip.Addr) bool
	// Ask has a question of the desk's own, a packet as an application's is, asked
	// through the tunnel. Its answer comes as an application's does.
	Ask func(pkt []byte)
	// ToApp writes a packet to the adapter, towards the applications.
	ToApp func([]byte) error
	Logf  func(format string, args ...any)
	Now   func() time.Time
}

// Decision is what became of one name, for the control plane to show.
type Decision struct {
	At      time.Time `json:"at"`
	Name    string    `json:"name"`
	Site    string    `json:"site"` // what of the name its owner registered (Recent)
	Type    string    `json:"type"`
	Verdict string    `json:"verdict"`         // direct, proxy, block, domestic, foreign; "" where nothing decided
	Lane    string    `json:"lane,omitempty"`  // the lane a proxy rule names
	By      string    `json:"by,omitempty"`    // the rule, or "probe"
	Asked   string    `json:"asked,omitempty"` // domestic, tunnel
	Addrs   []string  `json:"addrs,omitempty"`
	Routed  string    `json:"routed,omitempty"` // tunnel, direct: a route this answer made
	Note    string    `json:"note,omitempty"`
	Count   int       `json:"count"`
}

// Stats counts what the desk has done.
type Stats struct {
	Questions     uint64 `json:"questions"`      // DNS questions read
	Direct        uint64 `json:"direct"`         // ruled direct
	Proxy         uint64 `json:"proxy"`          // ruled proxy
	Blocked       uint64 `json:"blocked"`        // ruled block
	Refused6      uint64 `json:"refused6"`       // AAAA answered with nothing
	Domestic      uint64 `json:"domestic"`       // sorted domestic by a probe, then or earlier
	Foreign       uint64 `json:"foreign"`        // sorted foreign
	BySite        uint64 `json:"by_site"`        // of those, sorted by another name of the same site
	Rechecked     uint64 `json:"rechecked"`      // domestic answers with no address that goes direct, checked by a probe
	Corrected     uint64 `json:"corrected"`      // of those, found foreign and asked again through the tunnel
	Probes        uint64 `json:"probes"`         // probes sent
	ProbesFailed  uint64 `json:"probes_failed"`  // probes that got no answer
	Failed        uint64 `json:"failed"`         // questions the desk could not get answered
	Cached        uint64 `json:"cached"`         // answered from an answer kept, still holding
	Stale         uint64 `json:"stale"`          // answered from one kept past its TTL, while renewed
	Renewed       uint64 `json:"renewed"`        // answers kept anew by a renewing question
	StoodIn       uint64 `json:"stood_in"`       // answered by a stand-in, while the answer was on its way
	Conflicts     uint64 `json:"conflicts"`      // a name ruled direct on an address held in the tunnel
	LaneConflicts uint64 `json:"lane_conflicts"` // a lane's name on an address another lane's name holds
	RoutesTunnel  int    `json:"routes_tunnel"`
	RoutesDirect  int    `json:"routes_direct"`
	RouteErrors   uint64 `json:"route_errors"`
	Rules         int    `json:"rules"`
}

const (
	classTTL      = 6 * time.Hour  // how long a probe's sorting of a name holds, before another looks
	classStale    = 24 * time.Hour // and how long after it is gone by still, while that one does
	classRetry    = time.Minute    // how long before a name whose probe failed is probed again
	maxClasses    = 16384          // names remembered as sorted
	maxHeld       = 64             // questions held on one probe
	maxWorkers    = 128            // questions being answered at once
	maxDecisions  = 400            // names kept for the control plane
	maxTold       = 8192           // addresses remembered with the name they answered
	probeTimeout  = 1500 * time.Millisecond
	answerTimeout = 2500 * time.Millisecond
	settledTTL    = 10 * time.Second // how long the tunnel's late answers to a question that has its own are dropped
)

type class struct {
	domestic bool
	known    bool // false: the probe failed, and this only spaces out the next
	until    time.Time
}

type holdKey struct {
	app, resolver netip.AddrPort
	id            uint16
}

type held struct {
	from  datagram // the question as the application sent it
	query []byte
	q     question
	resp  []byte // the tunnel's answer, once it has come: a whole packet
}

// probe is a probe out for a site: the name it asks about, and the questions
// about that name or any other of the site held until it is back.
type probe struct {
	name    string
	waiters map[holdKey]*held
}

type settle struct {
	name  string
	until time.Time
}

type told struct {
	name string
	at   time.Time
}

type job struct {
	changes []change
	then    func()
}

// Desk is the packet router. Make one with New, give it to the client as its
// router, and run Run beside it.
type Desk struct {
	// News is told when there is more in Recent, and Learned when there is more
	// to Remember.
	News, Learned news.News

	how     atomic.Pointer[Options] // opt
	rules   atomic.Pointer[Rules]
	up      atomic.Bool // the tunnel is (TunnelUp)
	awaited atomic.Pointer[awaited]

	mu        sync.Mutex
	table     *table
	classes   map[string]class   // by name: what a probe of that name found
	sites     map[string]class   // by site: what the probe that opened the site found
	probes    map[string]*probe  // by site: the probe out for it, and who waits on it
	confirm   map[string]bool    // names with a probe out that nobody waits on
	settled   map[holdKey]settle // questions that have their answer, at home or by a stand-in: the tunnel's are to be dropped
	learned   uint64             // bumped whenever there is more to Remember
	due       time.Time          // when the first of what runs out does; zero: nothing does
	sweeper   *time.Timer        // set for a while after
	decisions map[string]*Decision
	told      map[netip.Addr]told   // the name each address was last the answer for
	cache     map[cacheKey]*cached  // answers the tunnel brought, kept (cache.go)
	renewals  map[holdKey]renewal   // questions let through to renew one
	stands    map[string]*stand     // the stand-ins by name (stand.go)
	standAt   map[netip.Addr]*stand // and by address
	standNext uint16                // the last one's
	stood     map[holdKey]*stand    // questions whose answers say what one stands for
	homes     map[string]*home      // what the home country's resolvers have said for who goes direct (home.go)
	stats     Stats
	queue     []job
	pending   int // route changes queued and not yet made
	wake      chan struct{}

	workers chan struct{}
	seq     atomic.Uint32
}

// New makes a desk. It changes nothing until packets are put through it.
func New(opt Options) *Desk {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	if opt.Rules == nil {
		opt.Rules = NewRules()
	}
	if opt.Tunnel == nil || !opt.Subnet.IsValid() {
		opt.Auto = false
	}
	d := &Desk{
		table:     newTable(opt.Direct, opt.Skip, opt.Carry6),
		classes:   map[string]class{},
		sites:     map[string]class{},
		probes:    map[string]*probe{},
		confirm:   map[string]bool{},
		settled:   map[holdKey]settle{},
		decisions: map[string]*Decision{},
		told:      map[netip.Addr]told{},
		cache:     map[cacheKey]*cached{},
		renewals:  map[holdKey]renewal{},
		stands:    map[string]*stand{},
		standAt:   map[netip.Addr]*stand{},
		standNext: uint16(rand.Uint32()),
		stood:     map[holdKey]*stand{},
		wake:      make(chan struct{}, 1),
		workers:   make(chan struct{}, maxWorkers),
		sweeper:   time.NewTimer(time.Hour),
	}
	d.sweeper.Stop() // nothing runs out yet
	d.how.Store(&opt)
	d.rules.Store(opt.Rules)
	return d
}

// opt is what the desk goes by now.
func (d *Desk) opt() *Options { return d.how.Load() }

func (o *Options) home() *Set {
	if o.Home != nil {
		return o.Home
	}
	return o.Direct
}

// GoBy has the desk go by other options, from the next question on: other resolvers, another
// country's networks to go direct. (The rules are SetRules's.) The addresses given out lately have
// their routes as those say, at once; and what the probes found is forgotten if the options have
// other Findings.
func (d *Desk) GoBy(next Options) {
	was := d.opt()
	if next.Now = was.Now; next.Tunnel == nil || !next.Subnet.IsValid() {
		next.Auto = false
	}
	both := next
	if next.Own != nil && was.Own != nil { // what is out by the ones before has its answer yet
		both.Own = func(port uint16) bool { return next.Own(port) || was.Own(port) }
	}
	d.mu.Lock()
	d.how.Store(&both)
	d.table.direct, d.table.skip = next.Direct, next.Skip
	clear(d.homes)
	if next.Findings != was.Findings {
		clear(d.classes)
		clear(d.sites)
	}
	if next.ServeStale <= 0 {
		clear(d.cache)
	}
	d.againLocked(d.rules.Load())
	d.mu.Unlock()
	if w, ok := next.Domestic.(interface{ Warm() }); ok && next.Domestic != was.Domestic {
		w.Warm()
	}
	if w, ok := next.Tunnel.(interface{ Warm() }); ok && next.Tunnel != was.Tunnel && d.up.Load() {
		w.Warm()
	}
	time.AfterFunc(2*answerTimeout, func() {
		d.how.CompareAndSwap(&both, &next)
		for _, r := range []Resolver{was.Domestic, was.Tunnel} {
			if c, ok := r.(interface{ Close() }); ok && r != next.Domestic && r != next.Tunnel {
				c.Close()
			}
		}
	})
}

// SetRules replaces the rules, and reports whether they differ from those in
// force. When they do, the addresses given out lately go at once as the new
// ones say of their names, since who asked for one may keep it and ask no
// more, and the answers of the names that go another way now are forgotten.
// Rules the same as those in force change nothing, so that saving other
// settings does not disturb the routes that connections are using.
func (d *Desk) SetRules(r *Rules) bool {
	if r == nil {
		r = NewRules()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	was := d.rules.Load()
	if r.Same(was) {
		return false
	}
	d.rules.Store(r)
	for key := range d.cache {
		v, rule := was.Match(key.name)
		if now, by := r.Match(key.name); now != v || now == Proxy && by.Lane != rule.Lane {
			delete(d.cache, key) // it goes another way now, and is asked for there
		}
	}
	d.againLocked(r)
	clear(d.renewals)
	return true
}

// againLocked works out anew which way each address given out lately is to go, as r says of the
// names it was given out for.
func (d *Desk) againLocked(r *Rules) {
	now, old := d.opt().Now(), d.table.entries
	d.table.entries = map[netip.Addr]*entry{}
	for a, t := range d.told {
		if now.Sub(t.at) >= d.table.hold {
			continue
		}
		verdict, rule := r.Match(t.name)
		d.learnLocked(now, t.name, verdict, rule, []addrTTL{{Addr: a}})
	}
	d.enqueue(changed(old, d.table.entries), nil)
}

// learnLocked has addrs be the answer for name, which goes by rule, or by none, as verdict says.
func (d *Desk) learnLocked(now time.Time, name string, verdict Verdict, rule *Rule, addrs []addrTTL) []change {
	r, lane := d.rules.Load(), ""
	if verdict == Proxy {
		lane = rule.Lane
	}
	changes := d.table.learn(now, name, verdict, lane, r.direct > 0, verdict != Proxy && verdict != None && r.Open(name, false), addrs)
	d.expireLocked(now.Add(d.table.hold))
	return changes
}

// answeredInside is what the rules say of a name whose answer came through the tunnel. The question
// for one that goes direct or is blocked is not asked there, but for one whose connections are looked at,
// and an answer is from before the rules changed.
func (d *Desk) answeredInside(name string) (Verdict, *Rule) {
	r := d.rules.Load()
	verdict, rule := r.Match(name)
	if verdict != Proxy && !r.Open(name, false) {
		return None, nil
	}
	return verdict, rule
}

// Run makes the route changes the desk decides on, in the order it decided
// them, and lets go of what has run out. It returns when ctx ends, after taking
// out every route the desk made.
func (d *Desk) Run(ctx context.Context) {
	defer d.sweeper.Stop()
	// Not the tunnel's: its routes may not be made yet, and a connection
	// opened now would go beside it.
	if w, ok := d.opt().Domestic.(interface{ Warm() }); ok {
		w.Warm()
	}
	for {
		d.drain()
		select {
		case <-ctx.Done():
			for _, r := range []Resolver{d.opt().Domestic, d.opt().Tunnel} {
				if c, ok := r.(interface{ Close() }); ok {
					c.Close() // before the routes go: nothing is opened once they have
				}
			}
			d.mu.Lock()
			d.enqueue(d.table.reset(), nil)
			d.mu.Unlock()
			d.drain()
			return
		case <-d.wake:
		case <-d.sweeper.C:
			d.sweep()
		}
	}
}

// sweep lets go of what has run out, and is set for when the next thing does.
func (d *Desk) sweep() {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.opt().Now()
	d.due = time.Time{}
	d.enqueue(d.table.sweep(now), nil)
	for _, e := range d.table.entries {
		for _, until := range []time.Time{e.tunnelUntil, e.directUntil} {
			if until.After(now) {
				d.expireLocked(until)
			}
		}
	}
	for k, st := range d.settled {
		if !st.until.After(now) {
			delete(d.settled, k)
		} else {
			d.expireLocked(st.until)
		}
	}
	d.sweepCacheLocked(now)
	for _, c := range d.cache {
		d.expireLocked(d.staleAt(c))
	}
	for _, r := range d.renewals {
		d.expireLocked(r.until)
	}
}

// expireLocked says that something runs out at at. What does so within the
// half minute after goes with it.
func (d *Desk) expireLocked(at time.Time) {
	if d.due.IsZero() || at.Before(d.due) {
		d.due = at
		d.sweeper.Reset(at.Sub(d.opt().Now()) + 30*time.Second)
	}
}

// TunnelUp says the tunnel's routes are made: the resolvers asked through it
// may open their connections now.
func (d *Desk) TunnelUp() {
	d.up.Store(true)
	if w, ok := d.opt().Tunnel.(interface{ Warm() }); ok {
		w.Warm()
	}
}

// enqueue hands route changes, and what to do once they are made, to Run. The
// caller holds d.mu: the queue's order is then the order the table changed in.
func (d *Desk) enqueue(changes []change, then func()) {
	if len(changes) == 0 && then == nil {
		return
	}
	d.queue = append(d.queue, job{changes, then})
	d.pending += len(changes)
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *Desk) drain() {
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.mu.Unlock()
			return
		}
		jobs := d.queue
		d.queue = nil
		d.mu.Unlock()
		for _, j := range jobs {
			for _, c := range j.changes {
				d.route(c)
				d.mu.Lock()
				d.pending--
				d.mu.Unlock()
			}
			if j.then != nil {
				j.then()
			}
		}
	}
}

func (d *Desk) route(c change) {
	if d.opt().Routes == nil {
		return
	}
	var err error
	if c.Before != routeNone {
		err = d.opt().Routes.Clear(c.Addr)
	}
	if c.Route != routeNone {
		if e := d.opt().Routes.Set(c.Addr, c.Route == routeTunnel); e != nil {
			err = e
		}
	}
	if err != nil {
		d.mu.Lock()
		d.stats.RouteErrors++
		first := d.stats.RouteErrors == 1
		d.mu.Unlock()
		if first { // say it once: every later one would say the same
			d.opt().Logf("names: a route for %v could not be changed (%v); it goes where its address goes", c.Addr, err)
		}
	}
}

// RouteOutbound is given each packet read from the adapter. It returns false
// for a DNS question the desk answers itself.
func (d *Desk) RouteOutbound(pkt []byte) (forward bool) {
	u, ok := parseUDP(pkt)
	if !ok || u.Dst.Port() != 53 {
		return true
	}
	if d.opt().Own != nil && d.opt().Own(u.Src.Port()) {
		return true // one of the desk's own questions, on its way out
	}
	_, q, ok := parseQuery(u.Payload)
	if !ok || q.Class != classIN {
		return true
	}
	if w := d.awaited.Load(); w != nil && w.name == q.Name {
		w.once.Do(func() { close(w.came) })
		d.answer(u, reply(u.Payload, q, rcodeNXDomain))
		return false
	}
	if d.opt().Hosts != nil {
		if addrs, ok := d.opt().Hosts(q.Name); ok {
			d.count(func(s *Stats) { s.Questions++ })
			d.answer(u, hostReply(u.Payload, q, addrs))
			return false
		}
	}
	if d.opt().HostsAt != nil && d.opt().HostsAt(u.Dst.Addr()) {
		d.count(func(s *Stats) { s.Questions++; s.Direct++ })
		d.resolve(d.opt().Domestic, u, q, Direct, "", false)
		return false
	}
	now := d.opt().Now()
	if forward = d.question(u, q, now); forward {
		d.standIn(u, q, now)
	}
	return forward
}

// awaited is a name that somebody waits to be asked for here.
type awaited struct {
	name string
	came chan struct{}
	once sync.Once
}

// Await has a question for name, which nobody else asks for, answered by there being no such
// name, and came closed once there is one: whom it was asked of asks others by way of the desk.
func (d *Desk) Await(name string) (came <-chan struct{}) {
	w := &awaited{name: name, came: make(chan struct{})}
	d.awaited.Store(w)
	return w.came
}

// question sees to u's question, q, and says whether it goes on into the tunnel.
func (d *Desk) question(u datagram, q question, now time.Time) (forward bool) {
	if q.Type == typeAAAA && d.opt().Refuse6 {
		d.count(func(s *Stats) { s.Questions++; s.Refused6++ })
		d.answer(u, reply(u.Payload, q, rcodeOK))
		return false
	}
	// With IPv6 carried, what goes direct has no IPv6 address: its AAAA
	// question is answered with none, here and below.
	six := q.Type == typeAAAA && d.opt().Carry6
	none := func() bool {
		d.answer(u, reply(u.Payload, q, rcodeOK))
		return false
	}
	verdict, rule := d.rules.Load().Match(q.Name)
	switch verdict {
	case Block:
		d.count(func(s *Stats) { s.Questions++; s.Blocked++ })
		dec := Decision{Verdict: "block", By: rule.Text}
		if d.rules.Load().Open(q.Name, false) { // not for everybody: who connects is refused, or not
			return d.onward(u, q, dec, now)
		}
		d.answer(u, reply(u.Payload, q, rcodeNXDomain))
		d.record(now, q, dec)
		return false
	case Direct:
		if six {
			d.count(func(s *Stats) { s.Questions++; s.Refused6++ })
			return none()
		}
		d.count(func(s *Stats) { s.Questions++; s.Direct++ })
		d.resolve(d.opt().Domestic, u, q, Direct, rule.Text, false)
		return false
	case Proxy:
		d.count(func(s *Stats) { s.Questions++; s.Proxy++ })
		return d.onward(u, q, Decision{Verdict: "proxy", Lane: rule.Lane, By: rule.Text}, now)
	}
	if near := d.near(q.Name); near != nil {
		d.count(func(s *Stats) { s.Questions++; s.Direct++ })
		d.resolve(near, u, q, Direct, ofTheNetwork, false)
		return false
	}
	d.mu.Lock()
	d.stats.Questions++
	if !d.opt().Auto {
		d.mu.Unlock()
		return d.onward(u, q, Decision{}, now)
	}
	if c, ok := d.sorted(d.classes, q.Name, now); ok {
		if !c.until.After(now) {
			d.confirmLocked(q.Name)
		}
		if c.domestic && six {
			d.stats.Refused6++
			d.mu.Unlock()
			return none()
		}
		if c.domestic {
			d.stats.Domestic++
			d.mu.Unlock()
			d.resolve(d.opt().Domestic, u, q, None, "probe", false)
			return false
		}
		d.stats.Foreign++
		d.mu.Unlock()
		return d.onward(u, q, Decision{Verdict: "foreign", By: "probe"}, now)
	}
	// A probe of this name that failed a moment ago: no new one until the
	// next is due.
	c, failed := d.classes[q.Name]
	failed = failed && !c.known && c.until.After(now)
	site := siteOf(q.Name)
	if c, ok := d.sorted(d.sites, site, now); ok {
		// Another name of the same site has been sorted: this one goes the
		// same way at once.
		d.stats.BySite++
		if !failed && (!c.domestic && q.Type == typeA || !c.until.After(now)) {
			d.confirmLocked(q.Name) // a probe of its own, for the next time
		}
		if c.domestic && six {
			d.stats.Refused6++
			d.mu.Unlock()
			return none()
		}
		if c.domestic {
			d.stats.Domestic++
			d.mu.Unlock()
			d.resolve(d.opt().Domestic, u, q, None, "site", true)
			return false
		}
		d.stats.Foreign++
		d.mu.Unlock()
		return d.onward(u, q, Decision{Verdict: "foreign", By: "site"}, now)
	}
	if q.Type != typeA && !six || failed {
		// Only an address answer is worth holding back for a probe. Other
		// questions about a name not sorted yet go on as they are, and so
		// do all of them while a failed probe waits to be tried again.
		d.mu.Unlock()
		return d.onward(u, q, Decision{}, now)
	}
	p := d.probes[site]
	start := p == nil
	if start && len(d.probes) >= maxWorkers {
		// As many probes out as the desk takes on: this one goes as it would
		// without the desk.
		d.mu.Unlock()
		return true
	}
	if start {
		p = &probe{name: q.Name, waiters: map[holdKey]*held{}}
		d.probes[site] = p
		d.stats.Probes++
	}
	key := holdKey{u.Src, u.Dst, binaryID(u.Payload)}
	if w := p.waiters[key]; w != nil && w.q.Name == q.Name {
		// A retransmission: the one held stands, with any answer it has.
	} else if len(p.waiters) < maxHeld {
		p.waiters[key] = &held{
			from:  datagram{Src: u.Src, Dst: u.Dst},
			query: append([]byte(nil), u.Payload...),
			q:     q,
		}
	}
	d.mu.Unlock()
	if start {
		go d.probe(site, q.Name)
	}
	return true // the question itself goes on through the tunnel meanwhile
}

// onward lets a question go on through the tunnel, unless an answer kept
// answers it (cache.go); one answered so goes on all the same when its
// answer is due for renewal.
func (d *Desk) onward(u datagram, q question, dec Decision, now time.Time) bool {
	served, forward := d.fromCache(u, q, dec, now)
	return !served || forward
}

// sorted returns what m holds for key, if a probe sorted it and that is not
// past going by.
func (d *Desk) sorted(m map[string]class, key string, now time.Time) (class, bool) {
	c, ok := m[key]
	if !ok || !c.known || !c.until.Add(classStale).After(now) {
		return class{}, false
	}
	return c, true
}

// Site is the registrable part of a name, the one its owner registered:
// www.bilibili.com and api.bilibili.com are both bilibili.com, and
// a.example.co.uk is example.co.uk. A name that has none is its own site.
func Site(name string) string { return siteOf(name) }

func siteOf(name string) string {
	if site, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
		return site
	}
	return name
}

func binaryID(msg []byte) uint16 { return uint16(msg[0])<<8 | uint16(msg[1]) }

// RouteInbound is given each packet from the tunnel before it is written to
// the adapter. It returns false for a DNS answer the desk holds back: to make a
// route first, or because the name turned out to be for the domestic
// resolvers to answer.
func (d *Desk) RouteInbound(pkt []byte) (deliver bool) {
	u, ok := parseUDP(pkt)
	if !ok || u.Src.Port() != 53 {
		return true
	}
	if d.opt().Own != nil && d.opt().Own(u.Dst.Port()) {
		return true // an answer to one of the desk's own questions
	}
	id, q, rcode, _, addrs, ok := parseResponse(u.Payload)
	if !ok || q.Class != classIN {
		return true
	}
	now, key := d.opt().Now(), holdKey{u.Dst, u.Src, id}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.renewedLocked(key, q, u.Payload, now) {
		return false // the application has its answer already, from the cache
	}
	if st, ok := d.settled[key]; ok && st.name == q.Name && st.until.After(now) {
		// Kept until it runs out, for each copy a retransmission brings back.
		return false
	}
	verdict, rule := d.answeredInside(q.Name) // under the lock: SetRules changes them there, with the table
	dec := Decision{Asked: "tunnel"}
	switch verdict {
	case Proxy, Direct, Block:
		dec.Verdict, dec.By, dec.Lane = verdict.String(), rule.Text, rule.Lane
	case None:
		if d.opt().Auto && (q.Type == typeA || q.Type == typeAAAA) { // an AAAA answer is held only where its question was
			if p := d.probes[siteOf(q.Name)]; p != nil {
				if w := p.waiters[key]; w != nil && w.q.Name == q.Name {
					w.resp = append([]byte(nil), pkt...)
					return false // kept until the probe says which way the name goes
				}
			}
			if c, ok := d.sorted(d.classes, q.Name, now); ok && !c.domestic {
				dec.Verdict, dec.By = "foreign", "probe"
			} else if c, ok := d.sorted(d.sites, siteOf(q.Name), now); ok && !c.domestic {
				dec.Verdict, dec.By = "foreign", "site"
			}
		}
	}
	changes := d.learnLocked(now, q.Name, verdict, rule, addrs)
	d.noteLocked(now, q, dec, addrs, changes)
	d.keepLocked(q, u.Payload, now)
	if st := d.stood[key]; st != nil && st.name == q.Name && q.Type == typeA { // the application has a stand-in for it
		if rcode == rcodeOK || rcode == rcodeNXDomain { // else the resolver does not say, and is asked again
			at := addrsOf(u.Payload)
			d.enqueue(changes, func() { d.settle(st, at, now) })
		}
		return false
	}
	if len(changes) == 0 && d.pending == 0 {
		return true
	}
	// Either this answer needs a route, or a route is still to be made that
	// it may need (the table counts a route from when it is queued): it goes
	// behind them.
	held := append([]byte(nil), pkt...)
	d.enqueue(changes, func() { _ = d.opt().ToApp(held) })
	return false
}

// ask asks, through the tunnel, what a domestic client would be told name
// resolves to. known is false when no answer came.
func (d *Desk) ask(name string) (domestic, known bool) {
	msg, ok := buildQuery(uint16(d.seq.Add(1)*40503), name, typeA, d.opt().Subnet)
	if !ok {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	resp, err := d.opt().Tunnel.Exchange(ctx, msg)
	cancel()
	if err != nil {
		return false, false
	}
	_, _, _, _, addrs, ok := parseResponse(resp)
	if !ok {
		return false, false
	}
	for _, a := range addrs {
		if d.opt().home().Contains(a.Addr) {
			return true, true
		}
	}
	return false, true
}

// noteClassLocked records what a probe of name found: for name, and for its
// site where no other holds for that. The caller holds d.mu.
func (d *Desk) noteClassLocked(name string, domestic, known bool, now time.Time) {
	prune(d.classes)
	if !known {
		d.stats.ProbesFailed++
		c, _ := d.sorted(d.classes, name, now) // what was found before stands
		c.until = now.Add(classRetry)
		d.classes[name] = c
		return
	}
	c := class{domestic: domestic, known: true, until: now.Add(classTTL)}
	d.classes[name] = c
	if site := siteOf(name); !d.sites[site].until.After(now) {
		prune(d.sites)
		d.sites[site] = c
	}
	d.learned++
	d.Learned.Tell()
}

// prune makes room in a full map: any eighth of it goes.
func prune(m map[string]class) {
	if len(m) < maxClasses {
		return
	}
	for k := range m {
		delete(m, k)
		if len(m) < maxClasses*7/8 {
			break
		}
	}
}

// confirmLocked sends a probe of name that nobody waits on, for the next time
// it is asked. The caller holds d.mu.
func (d *Desk) confirmLocked(name string) {
	if d.confirm[name] || len(d.confirm) >= maxWorkers {
		return
	}
	d.confirm[name] = true
	d.stats.Probes++
	go func() {
		domestic, known := d.ask(name)
		d.mu.Lock()
		delete(d.confirm, name)
		d.noteClassLocked(name, domestic, known, d.opt().Now())
		d.mu.Unlock()
	}()
}

// probe asks about name for its site, sorts both by the answer, and settles
// the questions held on it: about name itself, or about any other name of the
// site, which then go the way the site does.
func (d *Desk) probe(site, name string) {
	domestic, known := d.ask(name)
	now := d.opt().Now()
	d.mu.Lock()
	p := d.probes[site]
	delete(d.probes, site)
	d.noteClassLocked(name, domestic, known, now)
	var waiters []*held
	if p != nil {
		for key, w := range p.waiters {
			waiters = append(waiters, w)
			if known && domestic {
				d.settledLocked(key, w.q.Name) // answered at home, below
			}
		}
	}
	if known {
		for _, w := range waiters {
			switch {
			case domestic && w.q.Type == typeAAAA:
				d.stats.Refused6++
			case domestic:
				d.stats.Domestic++
			default:
				d.stats.Foreign++
			}
			if w.q.Name != name {
				d.stats.BySite++
				if !domestic {
					d.confirmLocked(w.q.Name)
				}
			}
		}
	}
	d.mu.Unlock()
	for _, w := range waiters {
		by := "probe"
		if w.q.Name != name {
			by = "site"
		}
		switch {
		case known && domestic && w.q.Type == typeAAAA:
			// It goes direct, and so by IPv4: no IPv6 address for it.
			d.answer(w.from, reply(w.query, w.q, rcodeOK))
		case known && domestic:
			// The domestic resolvers answer it; what the tunnel said is dropped.
			d.resolve(d.opt().Domestic, datagram{Src: w.from.Src, Dst: w.from.Dst, Payload: w.query}, w.q, None, by, by == "site")
		case w.resp != nil:
			if d.RouteInbound(w.resp) { // sorted now: this reads it and lets it go
				_ = d.opt().ToApp(w.resp)
			}
		}
		// A foreign name whose answer has not come yet: it passes when it does.
	}
}

// settledLocked has the tunnel's answers to a question about name, those still
// to come, dropped: it has its answer.
func (d *Desk) settledLocked(key holdKey, name string) {
	until := d.opt().Now().Add(settledTTL)
	d.settled[key] = settle{name, until}
	d.expireLocked(until)
}

// ofTheNetwork is why a name goes direct that Near has somebody for.
const ofTheNetwork = "a name of this network's own"

func (d *Desk) near(name string) Resolver {
	if near := d.opt().Near; near != nil {
		return near(name)
	}
	return nil
}

// resolve gets a question answered by from, the domestic resolvers or a network's own (Near), and gives the
// application the answer, after the routes it calls for are made. u.Payload is
// copied: the caller's packet is free to be reused.
//
// A name sorted only by its site (provisional) whose domestic answer has no
// address that goes direct is checked by a probe of its own before the answer
// goes: a site served domestically may still have a name that is not, and a domestic
// resolver may answer some names with addresses that are not theirs. If the probe
// finds it foreign, the question is asked through the tunnel instead.
func (d *Desk) resolve(from Resolver, u datagram, q question, verdict Verdict, by string, provisional bool) {
	u.Payload = append([]byte(nil), u.Payload...)
	select {
	case d.workers <- struct{}{}:
	default:
		// More at once than the desk takes on: say so, and the system asks again.
		d.count(func(s *Stats) { s.Failed++ })
		d.answer(u, reply(u.Payload, q, rcodeServFail))
		return
	}
	go func() {
		defer func() { <-d.workers }()
		dec := Decision{Verdict: verdict.String(), By: by, Asked: "domestic"}
		if verdict == None {
			dec.Verdict = "domestic"
		}
		ctx, cancel := context.WithTimeout(context.Background(), answerTimeout)
		resp, err := from.Exchange(ctx, u.Payload)
		cancel()
		if err != nil && d.opt().Tunnel != nil {
			// The resolvers outside did not answer. Through the tunnel the name
			// still resolves, to wherever it is served from abroad.
			ctx, cancel := context.WithTimeout(context.Background(), answerTimeout)
			resp, err = d.opt().Tunnel.Exchange(ctx, u.Payload)
			cancel()
			dec.Asked, dec.Note = "tunnel", "the domestic resolvers did not answer"
		}
		now := d.opt().Now()
		if err != nil {
			d.count(func(s *Stats) { s.Failed++ })
			dec.Asked, dec.Note = "", "no resolver answered"
			d.record(now, q, dec)
			d.answer(u, reply(u.Payload, q, rcodeServFail))
			return
		}
		_, _, _, _, addrs, _ := parseResponse(resp) // Exchange has checked it is the answer
		if provisional && q.Type == typeA && dec.Asked == "domestic" && !anyIn(d.opt().home(), addrs) {
			domestic, known := d.ask(q.Name)
			d.mu.Lock()
			d.stats.Rechecked++
			d.stats.Probes++
			d.noteClassLocked(q.Name, domestic, known, d.opt().Now())
			d.mu.Unlock()
			if known && !domestic && d.opt().Tunnel != nil {
				ctx, cancel := context.WithTimeout(context.Background(), answerTimeout)
				tresp, terr := d.opt().Tunnel.Exchange(ctx, u.Payload)
				cancel()
				if terr == nil {
					resp = tresp
					_, _, _, _, addrs, _ = parseResponse(resp)
					dec.Verdict, dec.By, dec.Asked = "foreign", "probe", "tunnel"
					dec.Note = "its site is served domestically, this name is not"
					d.count(func(s *Stats) { s.Corrected++; s.Domestic--; s.Foreign++ })
				}
			}
		}
		d.mu.Lock()
		var rule *Rule
		if verdict == Direct && by != ofTheNetwork {
			// The rules may have changed while the resolvers were asked: a
			// name no longer ruled direct gets no route out of the tunnel.
			var v Verdict
			if v, rule = d.rules.Load().Match(q.Name); v != Direct {
				verdict = None
			}
		}
		changes := d.learnLocked(now, q.Name, verdict, rule, addrs)
		d.noteLocked(now, q, dec, addrs, changes)
		d.enqueue(changes, func() { d.answer(u, resp) })
		d.mu.Unlock()
	}()
}

// answer sends a DNS message to the application that asked u, as from the
// resolver it asked.
func (d *Desk) answer(u datagram, msg []byte) {
	if pkt, ok := buildUDP(u.Dst, u.Src, msg); ok {
		_ = d.opt().ToApp(pkt)
	}
}

func (d *Desk) count(f func(*Stats)) {
	d.mu.Lock()
	f(&d.stats)
	d.mu.Unlock()
}

func (d *Desk) record(now time.Time, q question, dec Decision) {
	d.mu.Lock()
	d.noteLocked(now, q, dec, nil, nil)
	d.mu.Unlock()
}

func typeName(t uint16) string {
	switch t {
	case typeA:
		return "A"
	case typeAAAA:
		return "AAAA"
	case 5:
		return "CNAME"
	case 16:
		return "TXT"
	case 33:
		return "SRV"
	case 65:
		return "HTTPS"
	}
	return strconv.Itoa(int(t))
}

// noteLocked keeps what became of a name, for Recent. Only address questions
// are kept, and a name nothing decided is kept only when a route came of it.
func (d *Desk) noteLocked(now time.Time, q question, dec Decision, addrs []addrTTL, changes []change) {
	d.News.Tell()
	for _, a := range addrs {
		if len(d.told) >= maxTold {
			for old := range d.told { // any one: a connection asks for its name as it opens
				delete(d.told, old)
				break
			}
		}
		d.told[a.Addr.Unmap()] = told{q.Name, now}
	}
	for _, c := range changes {
		switch c.Route {
		case routeTunnel:
			dec.Routed = "tunnel"
		case routeDirect:
			dec.Routed = "direct"
		}
	}
	if q.Type != typeA && dec.Verdict != "block" {
		return
	}
	if dec.Verdict == "" && dec.Routed == "" {
		return
	}
	dec.At, dec.Name, dec.Type = now, q.Name, typeName(q.Type)
	for i, a := range addrs {
		if i == 4 {
			break
		}
		dec.Addrs = append(dec.Addrs, a.Addr.String())
	}
	if old := d.decisions[q.Name]; old != nil {
		dec.Count = old.Count
		if dec.Routed == "" && len(changes) == 0 {
			dec.Routed = old.Routed // the route made for it earlier still stands
		}
	}
	dec.Count++
	if len(d.decisions) >= maxDecisions && d.decisions[q.Name] == nil {
		var oldest string
		var at time.Time
		for name, o := range d.decisions {
			if oldest == "" || o.At.Before(at) {
				oldest, at = name, o.At
			}
		}
		delete(d.decisions, oldest)
	}
	d.decisions[q.Name] = &dec
}

// NameOf is the name addr was last the answer for, and its site; "" for an
// address no answer had. Asked as a connection opens, it is the name the
// connection was opened for, though others have the address too.
func (d *Desk) NameOf(addr netip.Addr) (name, site string) {
	d.mu.Lock()
	if st := d.standAt[addr.Unmap()]; st != nil {
		name = st.name
	} else {
		name = d.told[addr.Unmap()].name
	}
	d.mu.Unlock()
	if name == "" {
		return "", ""
	}
	return name, siteOf(name)
}

// Recent returns what became of the names seen lately, newest first.
func (d *Desk) Recent() []Decision {
	d.mu.Lock()
	out := make([]Decision, 0, len(d.decisions))
	for _, dec := range d.decisions {
		out = append(out, *dec)
	}
	d.mu.Unlock()
	for i := range out {
		out[i].Site = siteOf(out[i].Name)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Snapshot returns the counters.
func (d *Desk) Snapshot() Stats {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.stats
	s.Conflicts = d.table.conflicts
	s.LaneConflicts = d.table.laneConflicts
	s.RoutesTunnel, s.RoutesDirect = d.table.routes()
	s.Rules = d.rules.Load().Len()
	return s
}

// Lane says which lane a packet on its way into the tunnel goes by; "" is the
// exit in use. A DNS question goes by the lane of the rule on its name, so
// that the name is resolved where it will be reached from. Anything else goes
// by the lane of the name its destination last answered.
func (d *Desk) Lane(pkt []byte) string {
	if u, ok := parseUDP(pkt); ok && u.Dst.Port() == 53 {
		if _, q, ok := parseQuery(u.Payload); ok && q.Class == classIN {
			return d.LaneOfName(q.Name)
		}
		return ""
	}
	if dst, ok := Destination(pkt); ok {
		return d.LaneOf(dst)
	}
	return ""
}

// Destination is the address an IP packet of either family is for.
func Destination(pkt []byte) (netip.Addr, bool) {
	switch {
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		return netip.AddrFrom4([4]byte(pkt[16:20])), true
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		return netip.AddrFrom16([16]byte(pkt[24:40])), true
	}
	return netip.Addr{}, false
}

// LaneOf is the lane a connection to addr goes by; "" is the exit in use.
func (d *Desk) LaneOf(addr netip.Addr) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if st := d.standAt[addr.Unmap()]; st != nil {
		return d.LaneOfName(st.name)
	}
	name, _ := d.table.of(addr.Unmap(), d.opt().Now())
	return d.LaneOfName(name)
}

// For is what a connection to an address is taken to be for.
type For struct {
	Name   string     // "" where none is known
	Addr   netip.Addr // where that is: the zero one for a stand-in whose name has no answer yet
	Home   bool       // the name was sorted as one of the home country's
	Shared bool       // a name that is to go through the tunnel has the address too
	Out    bool       // the system sends what is for it outside, but for that of a device (netcfg.LeadIn)
}

// At is what one to addr is for. It is a monitor, and may be asked under any lock: nobody is told of it.
func (d *Desk) At(addr netip.Addr) (f For) {
	addr = addr.Unmap()
	now := d.opt().Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if StandIns.Contains(addr) {
		if st := d.standAt[addr]; st != nil {
			if f.Name = st.name; st.said.isKnown() && len(st.said.addrs) > 0 {
				f.Addr = st.said.addrs[0]
			}
		}
		return f
	}
	f.Addr = addr
	if f.Name, f.Shared = d.table.of(addr, now); f.Name == "" {
		f.Name = d.told[addr].name
	}
	c, ok := d.sorted(d.classes, f.Name, now)
	if !ok {
		c, ok = d.sorted(d.sites, siteOf(f.Name), now)
	}
	f.Home, f.Out = ok && c.domestic, d.outsideLocked(addr)
	return f
}

// LaneOfName is the lane that a rule gives name; "" is the exit in use.
func (d *Desk) LaneOfName(name string) string {
	if v, rule := d.rules.Load().Match(name); v == Proxy {
		return rule.Lane
	}
	return ""
}

// DropAnswers lets go of the answers kept (cache.go). A lane set to another
// exit calls it: an answer may differ by where the question is asked from.
func (d *Desk) DropAnswers() {
	d.mu.Lock()
	defer d.mu.Unlock()
	clear(d.cache)
	clear(d.renewals)
	for _, st := range d.stands {
		st.at = time.Time{}
	}
}

// Closest is Rules.Closest of the rules in force.
func (d *Desk) Closest(name string, addr netip.Addr, home bool) (*Rule, int) {
	return d.rules.Load().Closest(name, addr, home)
}

// NetOut says whether a network of the rules has addr, and whether that is routed outside the tunnel.
func (d *Desk) NetOut(addr netip.Addr) (out, has bool) {
	r := d.rules.Load()
	rule := r.Net(addr)
	return rule != nil && r.out(rule), rule != nil
}

// Try says which way name would go and why, without asking anyone: the rule
// that names it, or how a probe sorted it, or neither.
func (d *Desk) Try(name string) (verdict, by string) {
	name = cleanName(name)
	if v, rule := d.rules.Load().Match(name); v != None {
		return v.String(), rule.Text
	}
	if d.near(name) != nil {
		return Direct.String(), ofTheNetwork
	}
	return d.Found(name)
}

// Found is Try whatever the rules say.
func (d *Desk) Found(name string) (verdict, by string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.opt().Now()
	for _, look := range []struct {
		m   map[string]class
		key string
		by  string
	}{{d.classes, name, "probe"}, {d.sites, siteOf(name), "site"}} {
		if c, ok := d.sorted(look.m, look.key, now); ok {
			if c.domestic {
				return "domestic", look.by
			}
			return "foreign", look.by
		}
	}
	return "", ""
}

// anyIn reports whether any of addrs is in set.
func anyIn(set *Set, addrs []addrTTL) bool {
	for _, a := range addrs {
		if set.Contains(a.Addr) {
			return true
		}
	}
	return false
}

// Sorted is one name or site a probe sorted, and until when that holds.
type Sorted struct {
	Key      string    `json:"k"`
	Domestic bool      `json:"d"`
	Until    time.Time `json:"u"`
}

// Memory is what the desk's probes have found that is not past going by, and
// the answers it keeps: what a restart would otherwise have to find again, a
// round trip at a time.
type Memory struct {
	Names   []Sorted `json:"names"`
	Sites   []Sorted `json:"sites"`
	Answers []Answer `json:"answers"`
	Stands  []Stood  `json:"stands,omitempty"`
}

// Remember returns the desk's memory, and a number that changes whenever there
// is more of it, so that a caller keeping it knows when there is something new
// to keep.
func (d *Desk) Remember() (Memory, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.opt().Now()
	var m Memory
	for _, from := range []struct {
		src map[string]class
		dst *[]Sorted
	}{{d.classes, &m.Names}, {d.sites, &m.Sites}} {
		for k := range from.src {
			if c, ok := d.sorted(from.src, k, now); ok {
				*from.dst = append(*from.dst, Sorted{k, c.domestic, c.until})
			}
		}
	}
	d.sweepCacheLocked(now)
	for _, c := range d.cache {
		m.Answers = append(m.Answers, Answer{c.msg, c.at})
	}
	for _, st := range d.stands {
		if now.Sub(st.used) < standKept {
			m.Stands = append(m.Stands, Stood{st.name, st.addr, st.resolver, st.used})
		}
	}
	return m, d.learned
}

// Recall takes back what Remember gave, as far as it still holds and is not
// overtaken by what the desk has found since. It returns how many entries it
// took.
func (d *Desk) Recall(m Memory) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.opt().Now()
	took := 0
	for _, from := range []struct {
		src []Sorted
		dst map[string]class
	}{{m.Names, d.classes}, {m.Sites, d.sites}} {
		for _, e := range from.src {
			if !e.Until.Add(classStale).After(now) || e.Key == "" {
				continue
			}
			if c, ok := from.dst[e.Key]; ok && c.known && !c.until.Before(e.Until) {
				continue
			}
			if e.Until.After(now.Add(classTTL)) {
				e.Until = now.Add(classTTL) // a clock that went back does not make it hold longer
			}
			prune(from.dst)
			from.dst[e.Key] = class{domestic: e.Domestic, known: true, until: e.Until}
			took++
		}
	}
	for _, a := range m.Answers {
		if d.recallLocked(a, now) {
			took++
		}
	}
	for _, s := range m.Stands {
		if d.recallStandLocked(s, now) {
			took++
		}
	}
	return took
}
