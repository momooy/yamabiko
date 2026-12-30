// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package approute says which way a connection goes by the lines of route.rules (Lines): by where it
// is to, which internal/names says, and by who connects. Whose a connection is, internal/procmatch says.
package approute

import (
	"container/list"
	"encoding/binary"
	"log"
	"maps"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/localtime"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// The ways that are no lane's name.
const (
	Direct = "direct" // beside the tunnel, out of the physical interface
	Proxy  = "proxy"  // through the tunnel, by the exit in use
	Block  = "block"  // nowhere

	// Ask is no way of its own: what a line has so waits until somebody has said whether it may be, once for
	// each Wish. If it may, the lines below that one say where it goes.
	Ask = "ask"

	// Wait is none either: it is for an exit to say, of which it is not known yet whether it answers. (No lane is
	// called so.)
	Wait = "?"
)

// Wish is a program's, or a device's, to connect to a site.
type Wish struct {
	Who  string `json:"who"`  // the program, or the one that it comes from, by its name, or a script's; a device by its address
	What string `json:"what"` // the site, or the address if no name is known
}

// Program is what a program is known by: the last part of its path, in small letters.
func Program(name string) string {
	name = strings.TrimSpace(name)
	return strings.ToLower(name[strings.LastIndexAny(name, `/\`)+1:])
}

// Flow is a TCP connection, or the datagrams between two ends.
type Flow struct {
	UDP      bool
	Src, Dst netip.AddrPort // Src is the end that is here
}

// FlowOf is what an IP packet is of, and whether it is the sop of a TCP connection, which begins with
// it; ok is false for one that is of no TCP or UDP, or cannot be read: one cut short, or of IPv6 with
// headers of its own before those.
func FlowOf(pkt []byte) (f Flow, begins, ok bool) {
	var src, dst netip.Addr
	head, all, proto := 0, 0, byte(0) // how long its header is, how long it says that it is, and what is in it
	switch {
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		if binary.BigEndian.Uint16(pkt[6:])&0x3fff != 0 {
			break // a piece of one: only the first has the ports, and a flow is not to go two ways
		}
		head, all, proto = int(pkt[0]&0x0f)*4, int(binary.BigEndian.Uint16(pkt[2:])), pkt[9]
		src, dst = netip.AddrFrom4([4]byte(pkt[12:])), netip.AddrFrom4([4]byte(pkt[16:]))
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		head, all, proto = 40, 40+int(binary.BigEndian.Uint16(pkt[4:])), pkt[6]
		src, dst = netip.AddrFrom16([16]byte(pkt[8:])), netip.AddrFrom16([16]byte(pkt[24:]))
	}
	if head < 20 || all < head+4 || all != len(pkt) || proto != 6 && proto != 17 {
		return Flow{}, false, false
	}
	f = Flow{proto == 17, netip.AddrPortFrom(src, binary.BigEndian.Uint16(pkt[head:])), netip.AddrPortFrom(dst, binary.BigEndian.Uint16(pkt[head+2:]))}
	const syn, ack = 0x02, 0x10
	begins = !f.UDP && len(pkt) > head+13 && pkt[head+13]&(syn|ack) == syn
	return f, begins, true
}

// Way is where a connection goes: Direct, Proxy, Block or a lane's name, and "" where no line says. By is
// the line, and Failed what is wrong with it: a connection of which one cannot say goes nowhere. Wish is
// what a line has asked about, if one has: it goes by what was said of that, or waits (Ask).
type Way struct {
	To, By, Failed string
	Line           int // of a script that has several: where in it that was said; 0: that is not known
	Wish           Wish
	// Began is the way by which somebody has taken the connection, where that may be another than To: one that waits
	// is taken (Ask), and of others it is noted (Goes). What its program sends still goes there.
	Began string
	// Timed is whether a line has looked at the time for that.
	Timed bool
}

// Finder finds out what there is to know of a connection.
type Finder struct {
	Where                            // where connections go by where they are to
	At    func(netip.Addr) names.For // what is known of one to an address
	Match procmatch.Matcher          // finds out whose they are; nil: no line asks
	Own   func(netip.Addr) bool      // whether what comes from there is a program's of this machine; nil: all is
	Who   func(Flow) netip.Addr      // which device sent it, if another did; nil: no line asks, or there are none
}

// Router is the scoreboard of the connections that are under way: it says of each which way it goes, and
// says the same for as long as it lasts.
type Router struct {
	lines *Lines
	timed bool // they look at the time
	find  Finder
	now   func() time.Time

	mu     sync.Mutex
	cache  map[Flow]*list.Element
	recent list.List         // the last one seen is in front
	failed map[string]string // the lines that could not say of a connection where it goes, and why not
}

type settled struct {
	flow    Flow
	way     Way
	asked   bool              // whose it is had to be known for that
	program procmatch.Process // and it is this one's
	name    string            // of where it goes to, as it has said itself (Called)
	seen    time.Time
}

const (
	// The connections that are kept, and for how long of one that says nothing. Of too many those
	// that have been quiet for longest go.
	maxCache  = 8192
	cacheIdle = 10 * time.Minute
	// ceased is the debounce of datagrams: for how long they may, without the port being taken for another
	// program's. (A connection says itself that it begins.)
	ceased = time.Second
)

// NewRouter goes by lines. find.Match knows the programs in them, at least.
func NewRouter(lines *Lines, find Finder) *Router {
	return &Router{lines: lines, timed: lines.Timed(), find: find, now: time.Now, cache: map[Flow]*list.Element{}, failed: map[string]string{}}
}

// Failed is the lines that could not say of a connection where it goes, and why not the last time.
func (r *Router) Failed() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.failed)
}

// GoOn has what was goes by go on as it does, by whatever lines r has.
func (r *Router) GoOn(was *Router) {
	if r == nil || was == nil {
		return
	}
	was.mu.Lock()
	defer was.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	for e := was.recent.Front(); e != nil; e = e.Next() {
		s := *e.Value.(*settled)
		r.cache[s.flow] = r.recent.PushBack(&s)
	}
}

// Again has the lines say once more where those go that which is true of, as what that goes by is other than it was. It
// says which of them went another way until now, and did not wait.
func (r *Router) Again(which func(Way) bool) (others []Flow) {
	for _, s := range r.these(which) {
		if r.again(s) && s.way.To != Ask && s.way.To != Wait {
			others = append(others, s.flow)
		}
	}
	return others
}

// Past is those that are to go nowhere by the time that it is now, by a line that has looked at it. Any other way that they
// would go by now is for the next: what is open goes on as it does.
func (r *Router) Past() (over []Flow) {
	for _, s := range r.these(func(w Way) bool { return w.Timed && w.To != Block }) {
		if w, _ := r.of(s); w.To == Block && r.again(s) {
			over = append(over, s.flow)
		}
	}
	return over
}

func (r *Router) these(which func(Way) bool) (these []settled) {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.cache {
		if s := e.Value.(*settled); which(s.way) {
			these = append(these, *s)
		}
	}
	return these
}

// of is where the lines say now that s goes.
func (r *Router) of(s settled) (w Way, lacks bool) {
	k, device := Known{For: r.find.At(s.flow.Dst.Addr()), Program: &s.program}, netip.Addr{}
	if s.name != "" && s.name != k.Name { // the address has others' names too
		k.For = names.For{Name: s.name, Addr: k.Addr}
	}
	if r.find.Who != nil {
		device = r.find.Who(s.flow)
	}
	k.Device = &device
	return r.lines.Of(s.flow, k, r.find.Where, r.here(r.now()))
}

// here is now as the clock of this machine has it, if a line looks at that.
func (r *Router) here(now time.Time) time.Time {
	if r.timed {
		return localtime.Of(now)
	}
	return now
}

// again has s go where the lines say now, and says whether it is another way.
func (r *Router) again(s settled) (other bool) {
	w, lacks := r.of(s)
	if lacks {
		return false
	}
	w.Began = s.way.Began
	s.way = w
	return r.keep(s)
}

// kept is what is kept of f.
func (r *Router) kept(f Flow) (s settled, ok bool) {
	if r == nil {
		return s, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.cache[f]; e != nil {
		return *e.Value.(*settled), true
	}
	return s, false
}

// Called has f go by the name that it has said itself: of an address with several names only that says which it is.
func (r *Router) Called(f Flow, name string) {
	if s, ok := r.kept(f); ok {
		s.name = name
		r.again(s)
	}
}

// Goes notes who has taken f, by the way that such go.
func (r *Router) Goes(f Flow, began string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.cache[f]; e != nil {
		e.Value.(*settled).way.Began = began
	}
}

// Is is whose f is, as far as that was asked, and the name that it has said.
func (r *Router) Is(f Flow) (program procmatch.Process, name string) {
	s, _ := r.kept(f)
	return s.program, s.name
}

// Whose has the system say whose these are, or all there are with none given, for Settle. It is nil if no
// line asks, or if the system does not say: then they are nobody's.
func (r *Router) Whose(of ...Flow) *procmatch.Table {
	if r.find.Match == nil {
		return nil
	}
	var ends []procmatch.End
	for _, f := range of {
		if r.ours(f) {
			ends = append(ends, procmatch.End{Proto: protoOf(f.UDP), Local: f.Src, Remote: f.Dst})
		}
	}
	if len(of) > 0 && len(ends) == 0 {
		return nil
	}
	t, _ := r.find.Match.Read(ends...)
	return t
}

// ours says whether f is a program's of this machine.
func (r *Router) ours(f Flow) bool { return r.find.Own == nil || r.find.Own(f.Src.Addr()) }

// Of is where f goes, of which a packet is there; begins says that it is a connection's first. known
// is false while something has to be found out for it (Whose, Settle). other says that it went another
// way until now, as another program's.
func (r *Router) Of(f Flow, begins bool) (w Way, known, other bool) {
	now := r.now()
	r.mu.Lock()
	if s := r.goesOn(f, begins, now, nil); s != nil {
		w = s.way
		r.mu.Unlock()
		return w, true, false
	}
	r.mu.Unlock()
	return r.begins(f, now)
}

// Packet is Of for a packet: where that goes, which is to whoever has taken its connection (Way.Began).
func (r *Router) Packet(f Flow, begins bool) (to string, known, other bool) {
	now := r.now()
	r.mu.Lock()
	if s := r.goesOn(f, begins, now, nil); s != nil {
		to = s.way.to()
		r.mu.Unlock()
		return to, true, false
	}
	r.mu.Unlock()
	w, known, other := r.begins(f, now)
	return w.to(), known, other
}

func (w *Way) to() string {
	if w.Began != "" {
		return w.Began
	}
	return w.To
}

func (r *Router) begins(f Flow, now time.Time) (w Way, known, other bool) {
	w, _, known = r.ask(f, now, nil, false)
	if known {
		other = r.keep(settled{flow: f, way: w, seen: now})
	}
	return w, known, other
}

// Settle is Of by what the system has said of f since, or of all there are. What it does not have is nobody's, or
// goes on as it did: its program has closed it.
func (r *Router) Settle(f Flow, whose *procmatch.Table) (w Way, other bool) {
	now := r.now()
	r.mu.Lock()
	if s := r.goesOn(f, !f.UDP, now, whose); s != nil {
		w = s.way
		r.mu.Unlock()
		return w, false
	}
	r.mu.Unlock()
	w, program, there := r.ask(f, now, whose, true)
	if !there {
		if was, ok := r.kept(f); ok {
			w = was.way
		}
	}
	return w, r.keep(settled{flow: f, way: w, asked: true, program: program, seen: now})
}

// goesOn is what was said of f, if a packet of it is of the same as those before, and has it seen. (The
// caller holds r.mu.)
func (r *Router) goesOn(f Flow, begins bool, now time.Time, whose *procmatch.Table) *settled {
	e := r.cache[f]
	if e == nil || begins {
		return nil
	}
	was := e.Value.(*settled)
	switch idle := now.Sub(was.seen); {
	case idle > cacheIdle && was.way.Wish == Wish{}: // what was asked about may go by more than would be found again
		return nil
	case f.UDP && idle > ceased && was.asked:
		if p, has := r.program(f, whose); !has || p.Name != was.program.Name || p.Exe != was.program.Exe || p.Script != was.program.Script {
			return nil
		}
	}
	was.seen = now
	r.recent.MoveToFront(e)
	return was
}

// program is what f is of. has is false where whose, which may be nil, does not have it.
func (r *Router) program(f Flow, whose *procmatch.Table) (program procmatch.Process, has bool) {
	if r.find.Match == nil || !r.ours(f) {
		return program, true
	}
	return whose.Find(f.Src.Addr(), f.Src.Port(), protoOf(f.UDP))
}

// ask is what the lines say of f, and whose it is, if all is known that they come to. With last there is
// no more to be found out: known then says that whose has it.
func (r *Router) ask(f Flow, now time.Time, whose *procmatch.Table, last bool) (w Way, program procmatch.Process, known bool) {
	k, device := Known{For: r.find.At(f.Dst.Addr())}, netip.Addr{}
	if r.find.Who != nil && last {
		device = r.find.Who(f)
	}
	if r.find.Who == nil || last {
		k.Device = &device
	}
	program, has := r.program(f, whose)
	if device.IsValid() {
		program, has = procmatch.Process{}, true
	}
	if has || last {
		k.Program = &program
	}
	w, lacks := r.lines.Of(f, k, r.find.Where, r.here(now))
	if (w.To == Ask || w.To == Wait) && !f.UDP {
		w.Began = Ask
	}
	if lacks && last { // it is where its name is, which nobody has said yet
		return Way{To: Block, Failed: "it is not known yet where it goes to"}, program, true
	}
	return w, program, !lacks && (has || !last)
}

func protoOf(udp bool) procmatch.Proto {
	if udp {
		return procmatch.UDP
	}
	return procmatch.TCP
}

// keep has it be as s says from now on, and says whether its flow went another way.
func (r *Router) keep(s settled) (other bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if w := s.way; w.Failed != "" && w.By != "" {
		if r.failed[w.By] == "" {
			log.Printf("yamabiko: rule %q fails, and what it is asked about is refused: %s", w.By, w.Failed)
		}
		r.failed[w.By] = w.Failed
	}
	if e := r.cache[s.flow]; e != nil {
		was := e.Value.(*settled)
		other = was.way.To != s.way.To
		*was = s
		r.recent.MoveToFront(e)
		return other
	}
	if len(r.cache) >= maxCache {
		delete(r.cache, r.recent.Remove(r.recent.Back()).(*settled).flow)
	}
	fresh := s // so that only one that is not there yet is allocated
	r.cache[s.flow] = r.recent.PushFront(&fresh)
	return false
}
