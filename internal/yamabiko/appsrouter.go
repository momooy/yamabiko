// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// appsRouter says where a connection goes where a rule is about who connects. What is to go direct is
// opened by a stack here, out of the physical interface, or goes through the tunnel where that cannot be
// found; which lane the rest is of is asked as it is placed (laneRouting). With no such rule everything
// passes.
//
// Whose a new connection is, the system says when it is asked. What is sent on it waits for that, and
// nothing else does.
type appsRouter struct {
	router atomic.Pointer[approute.Router]
	direct atomic.Pointer[netstack.Engine] // made when it is first needed, and kept
	open   func() (*netstack.Engine, error)
	run    context.Context          // the run's
	desk   *names.Desk              // what is known of an address; nil: names are not read
	own    func(netip.Addr) bool    // whether a packet from there is a program's of this machine; nil: whose it is nobody says
	self   uint32                   // approute.Lines.Self
	on     func(pkt []byte)         // has one that waited go on from here
	anew   func(flowKey)            // has a flow that is another program's by now begin again
	far    atomic.Pointer[exitsFar] // for the lines that go by it (liveClient.weigh)

	outside netstack.Dialer // opens what goes beside the tunnel
	inside  netstack.Dialer // and what goes by it, as a stream
	asks    *asks           // nil: there is nobody to ask
	view    *flowsView      // where it is seen what is refused; nil: nobody looks
	asking  atomic.Bool     // a line may have something wait: to be asked about, or for an exit's first answer
	awaits  atomic.Bool     // something does wait for one

	leads atomic.Pointer[func()] // has what devices send come in as the rules in force have it (ruleSet.led); nil: there are none

	reread  func()                 // has the rules read again, as a script is another by now
	scripts atomic.Bool            // there are any
	looked  atomic.Int64           // when they were last looked at
	looking sync.Mutex             // while they are
	tried   []approute.File        // as they were when they were last read again
	wrong   atomic.Pointer[string] // what is wrong with them since: what was before holds

	reading atomic.Bool // while any waits
	next    time.Time   // read's: the next reading begins no sooner
	mu      sync.Mutex
	waiting map[flowKey][][]byte // the skid buffers: what has come while whose it is was asked
	rules   ruleSet              // the router's
	gateway bool                 // and whether there are other devices
	was     *approute.Router     // the one before
	changed bool                 // since moved was last asked
}

const (
	maxWaiting   = 4096 // connections; the first packet of one more is lost, and sent again
	maxWaitingOf = 16   // packets, in the skid buffer of each
)

// handsOn gives it those that it hands on to: the routers behind it, send for what they leave, and mux, which has the
// connections that go as packets.
func (a *appsRouter) handsOn(behind relay.Routers, send func(pkt []byte), mux *tunMux) {
	a.on = func(pkt []byte) {
		if behind.RouteOutbound(pkt) {
			send(pkt)
		}
	}
	a.anew = func(k flowKey) {
		that := func(f flowKey) bool { return f == k }
		a.view.cutThose(that)
		mux.forget(that)
	}
}

func (a *appsRouter) RouteOutbound(pkt []byte) bool {
	r := a.router.Load()
	if r == nil {
		return true
	}
	f, begins, ok := approute.FlowOf(pkt)
	if !ok || a.reading.Load() && a.skid(f, pkt, false) {
		return !ok
	}
	to, known, other := r.Packet(f, begins)
	if (begins || !known) && a.scripts.Load() {
		a.look()
	}
	if !known {
		a.skid(f, pkt, true)
		return false
	}
	if other {
		a.anew(f)
	}
	if to == approute.Ask {
		if w, _, _ := r.Of(f, false); w.To == approute.Ask {
			a.put(w, f)
		}
	}
	return !a.takes(to, f, pkt)
}

func (a *appsRouter) RouteInbound([]byte) bool { return true }

// takes has pkt leave beside the tunnel, if it is to, or be lost while f, which it is of, waits to be asked about.
func (a *appsRouter) takes(to string, f flowKey, pkt []byte) bool {
	if to == approute.Ask || to == approute.Wait {
		return f.UDP // a connection begins, and waits then (asksFirst)
	}
	ns := a.direct.Load()
	if to != approute.Direct || ns == nil {
		return false
	}
	ns.Inject(pkt)
	return true
}

// skid has pkt wait in the skid buffer of f, if others do or if it is the first.
func (a *appsRouter) skid(f flowKey, pkt []byte, first bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	q, others := a.waiting[f]
	if !others && !first {
		return false
	}
	if !others && len(a.waiting) >= maxWaiting || len(q) >= maxWaitingOf {
		return true
	}
	if a.waiting == nil {
		a.waiting = map[flowKey][][]byte{}
	}
	a.waiting[f] = append(q, bytes.Clone(pkt))
	if !a.reading.Swap(true) {
		go a.read()
	}
	return true
}

// read reads the system's table for those that wait, and has them go on. Half of the time is spent on
// it at most, but for a second reading right after the first: of many that begin at once one is known
// by that, and the rest by this.
func (a *appsRouter) read() {
	for {
		time.Sleep(time.Until(a.next))
		a.mu.Lock()
		these := slices.Collect(maps.Keys(a.waiting))
		if len(these) == 0 {
			a.reading.Store(false)
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()
		began := time.Now()
		way := settler(a.router.Load(), these...)
		ended := time.Now()
		if a.next = a.next.Add(2 * ended.Sub(began)); a.next.Before(ended) {
			a.next = ended
		}
		for _, f := range these {
			w, other := way(f)
			if other {
				a.anew(f)
			}
			if w.To == approute.Ask {
				a.put(w, f)
			}
			a.mu.Lock() // these are the beats of one burst, and what is sent on f meanwhile goes on after them
			for _, pkt := range a.waiting[f] {
				if !a.takes(cmp.Or(w.Began, w.To), f, pkt) {
					a.on(pkt)
				}
			}
			delete(a.waiting, f)
			a.mu.Unlock()
		}
	}
}

// settler is where r, which may be nil, has these go, or whatever there is with none given
// (approute.Router.Settle).
func settler(r *approute.Router, these ...flowKey) func(flowKey) (approute.Way, bool) {
	if r == nil {
		return func(flowKey) (approute.Way, bool) { return approute.Way{}, false }
	}
	whose := r.Whose(these...)
	return func(f flowKey) (approute.Way, bool) { return r.Settle(f, whose) }
}

// way is where f goes; ok is false where that is for its name or its address alone to say.
func (a *appsRouter) way(f flowKey) (w approute.Way, ok bool) {
	if a == nil || !f.Src.IsValid() {
		return w, false
	}
	r := a.router.Load()
	if r == nil {
		return w, false
	}
	w, known, _ := r.Of(f, false)
	if !known {
		w, _ = settler(r, f)(f)
	}
	return w, true
}

// status is what the control plane says of it.
func (a *appsRouter) status(m map[string]any) {
	if a == nil {
		return
	}
	if ns := a.direct.Load(); ns != nil {
		m["direct_engine"] = ns.Snapshot() // native direct: tcp/udp/dial-fail
	}
	if wrong := a.wrong.Load(); wrong != nil {
		m["rules_wrong"] = *wrong // as they are now: those before hold
	}
	if a.asking.Load() {
		m["asked"] = a.asks.asked() // questions that wait for an answer (GET /asks)
	}
	if r := a.router.Load(); r != nil {
		if failed := r.Failed(); len(failed) > 0 {
			m["rules_failed"] = failed
		}
	}
}

// goBy has it go by rs. gateway says that there are other devices, whose traffic comes in too, and saved
// that somebody has other rules now: what goes another way by them begins again (moved). Otherwise, as
// where a list was fetched, what there is goes on as it did.
func (a *appsRouter) goBy(rs ruleSet, gateway, saved bool) error {
	if a == nil {
		return nil
	}
	who := rs.who
	who.Exits = func(way string) (rtt time.Duration, up, known bool) {
		if rtt, up, known = a.far.Load().of(way); !known {
			a.awaits.Store(true)
		}
		return rtt, up, known
	}
	if who.Self = a.self; a.asks != nil {
		who.Said = a.asks.answer
	}
	switch asks := who.Reads["app"]; {
	case asks && !procmatch.Supported():
		return fmt.Errorf("rules about programs are not available on %s", runtime.GOOS)
	case who.Reads[approute.Ask] && a.asks == nil:
		return errors.New("there is nobody here to ask, as a rule wants")
	case rs.out && a.direct.Load() == nil && netstack.BindControl(0, "") == nil:
		return fmt.Errorf("on %s only what is ruled by its name or its network can go direct, by rules that come before those about who connects", runtime.GOOS)
	}
	a.mu.Lock()
	had, was := a.rules, a.gateway
	a.rules, a.gateway = rs, gateway
	a.mu.Unlock()
	if had.each == rs.each && had.who.Same(who) && was == gateway && (!rs.each || had.where.Same(rs.where)) {
		return nil
	}
	if rs.out && a.direct.Load() == nil && a.open != nil {
		ns, err := a.open()
		if err != nil {
			log.Printf("yamabiko: %v; what a rule about who connects sends direct goes through the tunnel", err)
		} else {
			log.Print("yamabiko: what goes direct by a rule about who connects is opened by a stack here, out of the physical interface")
			a.direct.Store(ns)
			go ns.Run(a.run)
		}
	}
	var r *approute.Router
	if rs.each {
		r = approute.NewRouter(who, a.finder(rs, gateway))
	}
	a.mu.Lock()
	before := a.router.Load()
	if !saved {
		r.GoOn(before)
	}
	a.was, a.changed = before, saved && had.who != nil
	asking := rs.each && (who.Reads[approute.Ask] || who.Reads["rtt"]) && a.asks != nil
	a.asking.Store(asking || a.asking.Load()) // while either may have one wait
	a.router.Store(r)
	a.asking.Store(asking)
	a.mu.Unlock()
	if a.asks != nil {
		a.asks.again()
	}
	if lead := a.leads.Load(); lead != nil && !slices.Equal(had.led, rs.led) {
		(*lead)()
	}
	a.scripts.Store(len(who.Files) > 0)
	if r != nil && who.Timed() {
		go a.clock(r)
	}
	if len(who.Text) > 0 {
		log.Printf("yamabiko: rules about who connects: %d", len(who.Text))
	}
	if who.Reads["app"] && !procmatch.SeesOthers() {
		log.Print("yamabiko: it cannot tell which program a connection is of, and the rules about programs do nothing: yamabiko lacks CAP_SYS_PTRACE and CAP_DAC_READ_SEARCH, which its systemd unit has given it since 312.25")
	}
	if who.Reads["device"] && !gateway {
		log.Print("yamabiko: a rule is about a device, and this machine is the gateway of none ([gateway])")
	}
	return nil
}

// clock has what a line lets go nowhere by the time end as that comes, for as long as r is gone by.
func (a *appsRouter) clock(r *approute.Router) {
	for {
		now := time.Now()
		select {
		case <-a.run.Done():
			return
		case <-time.After(now.Truncate(time.Minute).Add(time.Minute + 20*time.Millisecond).Sub(now)):
		}
		if a.router.Load() != r {
			return
		}
		for _, f := range r.Past() {
			a.anew(f)
		}
	}
}

// exitsAre notes how far the exits are by now, and has go on what has waited for the first answer of one.
// awaits is W1C: what begins to wait meanwhile has it set again.
func (a *appsRouter) exitsAre(far *exitsFar) {
	if a.far.Store(far); a.awaits.Swap(false) {
		a.router.Load().Again(func(w approute.Way) bool { return w.To == approute.Wait })
		if a.asks != nil {
			a.asks.news.Tell()
		}
	}
}

// look has the rules read again if a script is another by now. It is called as connections begin, and looks once a second at
// most: somebody who has changed one has it gone by without having to say so.
func (a *appsRouter) look() {
	now, last := time.Now().UnixNano(), a.looked.Load()
	if now-last < int64(time.Second) || a.reread == nil || !a.looked.CompareAndSwap(last, now) {
		return
	}
	go func() {
		if !a.looking.TryLock() {
			return
		}
		defer a.looking.Unlock()
		had := a.inForce().who.Files
		now := make([]approute.File, len(had))
		for i, f := range had {
			now[i] = approute.FileAt(f.Path)
		}
		if !slices.Equal(now, had) && !slices.Equal(now, a.tried) {
			a.tried = now
			a.reread()
		}
	}()
}

// scriptsAre notes what is wrong with the rules as they were read last, if anything.
func (a *appsRouter) scriptsAre(err error) {
	if err == nil {
		a.wrong.Store(nil)
		return
	}
	said := err.Error()
	a.wrong.Store(&said)
	log.Printf("yamabiko: the rules cannot be gone by as they are now, and those before hold: %v", err)
}

// asksWhere says whether a condition is about the address that a connection goes to: one to a stand-in, whose
// name has no answer yet, would have to wait for that, and names are answered when they are known.
func (a *appsRouter) asksWhere() bool {
	who := a.inForce().who
	return who != nil && (who.Reads["addr"] || who.Reads["country"])
}

// inForce is what it goes by.
func (a *appsRouter) inForce() ruleSet {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rules
}

// finder is how what rs asks of a connection is found out.
func (a *appsRouter) finder(rs ruleSet, gateway bool) approute.Finder {
	f := approute.Finder{Where: rs.where, Own: a.own, At: func(to netip.Addr) names.For { return names.For{Addr: to} }}
	if a.desk != nil {
		f.At = a.desk.At
	}
	if rs.who.Reads["app"] || rs.who.Reads[approute.Ask] && a.own != nil && procmatch.Supported() {
		f.Match = procmatch.New(rs.who.Programs...)
	}
	if rs.who.Reads["device"] && gateway {
		f.Who = func(f flowKey) netip.Addr {
			if who := netcfg.Behind(f.UDP, f.Src, f.Dst); who != f.Src.Addr() {
				return who
			}
			return netip.Addr{}
		}
	}
	return f
}

// moved tells what goes another way by the rules of now than by those before, once after they have
// changed; nil otherwise.
func (a *appsRouter) moved() func(flowKey) bool {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	changed, was := a.changed, a.was
	a.changed, a.was = false, nil
	a.mu.Unlock()
	if !changed {
		return nil
	}
	before, now := settler(was), settler(a.router.Load())
	return func(f flowKey) bool {
		b, _ := before(f)
		n, _ := now(f)
		return b.To != n.To
	}
}

func (a *appsRouter) Close() {
	if ns := a.direct.Load(); ns != nil {
		ns.Close()
	}
}
