// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/link"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// liveClient is the tunnel the rest of yamabiko talks to: the clients that carry it, one for
// each exit or node in use, on their ports of the shared device (tunMux), and which of them has
// each new connection.
//
// A lane is a name for a choice of exit. There is always the default one, set to the exit in use;
// the config's [lanes] names more, and a rule that names a lane sends its names by that lane's
// exit. Lanes set to the same exit share its client.
//
// A lane is set to another exit before anything is broken: a client for the new one is built
// beside those in use and has the lane's new connections once its session is up. The connections
// under way stay with the client they began on, which is stopped, once no lane is set to it, when
// they have gone quiet or after ten minutes. Names, routes and DNS stay as they are throughout.
//
// A lane whose exit has not answered yet is closed: its connections are refused, and go by no
// other exit meanwhile, for a rule names a lane where the exit matters.
type liveClient struct {
	pin  func(*net.UDPAddr) error // keeps an address outside the tunnel
	pin4 func(*net.UDPAddr) error // and none of IPv6 that is not there already

	ctx    context.Context
	mux    *tunMux
	listed atomic.Pointer[listed]
	node   *meshNode // whose network has more exits (meshexit.go); nil: none
	// links says which of the listed there are by where their links go, which may be to look names
	// up; and linked is what it said last.
	links  func() map[netip.AddrPort][]string
	linked atomic.Pointer[map[netip.AddrPort][]string]
	parts  atomic.Pointer[movingParts] // what the clients are made of (newMovingTunnel, goBy); nil: a test's
	effect *effect                     // of the run, if it can go by another configuration
	// build makes the client for a name on a port; exits is what each of its servers is called, if
	// it has several.
	build func(name string, port *tunPort) (t relay.Transport, exits []string, err error)
	// With lanes in the config: routing says which lane a packet read from
	// the device, or a destination, goes by, and moved is told that a lane
	// has another client.
	routing atomic.Pointer[laneRouting]
	moved   func(lane string)
	view    *flowsView // what is under way, for the panel; nil: not kept

	retry time.Duration // liveRetryMax

	mu       sync.Mutex
	chosen   bool                  // the default lane's exit was chosen, in the config or since
	beside   []string              // what else is tried for its first client, where it was not (orNext)
	want     map[string]string     // lane -> the exit it is set to
	asked    map[string]string     // lane -> the exit its names were asked from last, in this run or the one before (moved)
	at       map[string]*liveRun   // lane -> the client that has its new connections; none: closed
	starting map[string]*liveStart // exit -> the client being brought up for it
	old      []*liveRun            // no lane's any more, finishing their connections
	refused  map[string]uint64     // lane -> packets refused while it was closed
	first    time.Duration         // firstAnswer
	among    map[string][]string   // lane -> the exits it is set to, where those are several (among.go)
	choosing bool                  // the arbiter runs
	changed  news.News             // the doorbell for when at changes or a start fails
}

// listed is the exits or the nodes of the configuration, in its order.
type listed struct {
	names []string
	nodes bool // each has its own password and transport
}

func (l *liveClient) names() []string { return l.listed.Load().names }

// defaultLane is the lane of every connection no rule sends by another.
const defaultLane = ""

type liveRun struct {
	t      relay.Transport
	port   *tunPort
	cancel context.CancelFunc
	name   string
	exits  []string // what each of its servers is called, if it has several
	since  time.Time
	made   made
}

// made says of what a client is: with whom, which is so for good, and how, which it can have
// otherwise while it runs (relay.Client.Take).
type made struct{ with, how string }

// liveStart is a client being brought up for an exit some lane is set to.
type liveStart struct {
	since  time.Time
	cancel context.CancelFunc
	err    error // why the last try came to nothing
	made   made
}

// moveResult is what a move did, for the panel.
type moveResult struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Lane    string `json:"lane,omitempty"`   // the lane moved; none: the default
	TookMS  int64  `json:"took_ms"`          // from asking to the new session being up
	Carried int    `json:"carried"`          // connections finishing on the old one
	RTTMS   int64  `json:"rtt_ms,omitempty"` // the new exit's round trip, once measured
	Node    bool   `json:"node"`             // a node: the config's `active` follows it
	Already bool   `json:"already"`          // it was the one in use
}

var (
	errUnknownTarget = errors.New("not an exit or node of this run")
	errUnknownLane   = errors.New("not a lane of this run")
	errLaneClosed    = errors.New("yamabiko: the lane's exit has not answered")
)

// mover is a tunnel that can move to another exit or node by name.
type mover interface {
	Move(name string) (moveResult, error)
}

// laneMover is one that has lanes to set, too.
type laneMover interface {
	MoveLane(lane, name string) (moveResult, error)
}

var (
	besideAfter      = time.Second // where no node was chosen, how long after one the next is tried (orNext)
	liveStartTimeout = 20 * time.Second
	liveQuiet        = time.Minute
	liveMaxLinger    = 10 * time.Minute
	liveRetireCheck  = 5 * time.Second
	liveRetryMax     = 30 * time.Second // between tries to bring up a client that fails at once
)

func newLiveClient(ctx context.Context, mux *tunMux, names []string, nodes bool, firstName string) *liveClient {
	l := &liveClient{ctx: ctx, mux: mux, retry: liveRetryMax,
		want:     map[string]string{defaultLane: firstName},
		asked:    map[string]string{defaultLane: firstName},
		at:       map[string]*liveRun{},
		starting: map[string]*liveStart{},
		refused:  map[string]uint64{},
		first:    firstAnswer,
	}
	l.listed.Store(&listed{names, nodes})
	l.linked.Store(new(map[netip.AddrPort][]string))
	return l
}

// orNext has the other exits tried beside the first, one more after each wait, for a
// configuration that names several and chose none: the first to answer is the one. It
// ends once the default lane has a client; while somebody's choice is tried it waits for
// what comes of that.
func (l *liveClient) orNext(wait time.Duration) {
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(wait):
		}
		l.mu.Lock()
		names := l.names()
		if l.at[defaultLane] != nil || len(l.beside) >= len(names)-1 {
			l.mu.Unlock()
			return
		}
		if l.chosen {
			l.mu.Unlock()
			continue
		}
		exit := names[1+len(l.beside)]
		log.Printf("yamabiko: %q has not answered in %v: trying %q too", names[len(l.beside)], wait, exit)
		l.beside = append(l.beside, exit)
		if r, _ := l.runningLocked(exit); r != nil {
			l.want[defaultLane] = exit // a lane has it already
		}
		l.reconcileLocked()
		l.mu.Unlock()
	}
}

// await brings up the first client of the default lane, where there is none
// yet, and returns it once it is up: that of the exit the lane is set to by
// then, which may be another than the one it began with.
func (l *liveClient) await() (*liveRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reconcileLocked()
	if l.at[defaultLane] == nil && !l.chosen && len(l.names()) > 1 {
		go l.orNext(besideAfter)
	}
	for l.at[defaultLane] == nil {
		ch := l.changed.Next()
		l.mu.Unlock()
		select {
		case <-ch:
		case <-l.ctx.Done():
		}
		l.mu.Lock()
		if err := l.ctx.Err(); err != nil {
			return nil, err
		}
	}
	return l.at[defaultLane], nil
}

func (l *liveClient) inEffect() *effect { return l.effect }

// Waiting says which exit the default lane waits for while its first client
// is not up, and why the last try came to nothing. A run without an exit waits for none.
func (l *liveClient) Waiting() (name, problem string, waiting bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at[defaultLane] != nil || l.want[defaultLane] == "" {
		return "", "", false
	}
	name = l.want[defaultLane]
	if st := l.starting[name]; st != nil && st.err != nil {
		problem = st.err.Error()
	}
	return name, problem, true
}

// Leave has what goes by no lane go by no exit any more, where the config names none; the
// connections under way finish on the one there was. false: this run is to have one.
func (l *liveClient) Leave() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.names()) > 0 {
		return false
	}
	r := l.at[defaultLane]
	l.want[defaultLane], l.chosen = "", true
	delete(l.at, defaultLane)
	l.mux.Activate(nil)
	l.reconcileLocked()
	l.releaseLocked(r)
	l.tell()
	return true
}

// left waits until there is no exit any more (Leave), or ctx ends.
func (l *liveClient) left(ctx context.Context) error {
	for {
		l.mu.Lock()
		next, none := l.changed.Next(), l.want[defaultLane] == ""
		l.mu.Unlock()
		if none {
			return nil
		}
		select {
		case <-next:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// run is the default lane's client. Before its first is up it is one that
// has nothing to say, for the exit that is waited for.
func (l *liveClient) run() *liveRun {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.at[defaultLane]; r != nil {
		return r
	}
	return &liveRun{t: noClient{}, name: l.want[defaultLane]}
}

type noClient struct{}

func (noClient) Start(context.Context) error { return errors.New("no client") }
func (noClient) Stats() relay.Stats          { return relay.Stats{} }
func (noClient) Hops() []link.HopStatus      { return nil }
func (noClient) ActiveServer() int           { return 0 }
func (noClient) ServerCount() int            { return 0 }
func (noClient) SwitchTo(int) error          { return errors.New("no client") }

// Move makes name the exit or node in use: the default lane's.
func (l *liveClient) Move(name string) (moveResult, error) {
	return l.MoveLane(defaultLane, name)
}

// MoveLane sets a lane to the exit or node name and waits for it: until the
// lane's new connections go there, or it is plain that they will not, when
// the lane is left as it was.
func (l *liveClient) MoveLane(lane, name string) (moveResult, error) {
	if !l.knows(name) || l.build == nil {
		return moveResult{}, errUnknownTarget
	}
	start := time.Now()
	res := moveResult{To: name, Lane: lane, Node: l.listed.Load().nodes || goesInside(name)}
	l.mu.Lock()
	was, had := l.want[lane]
	if !had {
		l.mu.Unlock()
		return moveResult{}, errUnknownLane
	}
	prev := l.at[lane]
	if prev != nil {
		res.From = prev.name
	}
	l.want[lane] = name
	chosen, beside := l.chosen, l.beside
	if lane == defaultLane {
		l.chosen, l.beside = true, nil
	}
	l.reconcileLocked()
	if st := l.starting[name]; st != nil {
		st.err = nil // it may have been tried for a while: what came of that is no answer to this
	}
	var failed error
	for failed == nil {
		if r := l.at[lane]; r != nil && r.name == name {
			break
		}
		st := l.starting[name]
		switch {
		case l.want[lane] != name:
			failed = errors.New("the lane was set elsewhere meanwhile")
		case st == nil:
			failed = errors.New("gave up")
		case st.err != nil:
			failed = st.err
		case time.Since(start) >= liveStartTimeout:
			failed = fmt.Errorf("no session in %v", liveStartTimeout)
			st.err = failed
		case l.ctx.Err() != nil:
			failed = l.ctx.Err()
		}
		if failed != nil {
			break
		}
		ch := l.changed.Next()
		l.mu.Unlock()
		t := time.NewTimer(liveStartTimeout - time.Since(start))
		select {
		case <-ch:
		case <-t.C:
		case <-l.ctx.Done():
		}
		t.Stop()
		l.mu.Lock()
	}
	if failed != nil {
		if l.want[lane] == name {
			l.want[lane] = was // as it was: the client for name is given up, unless another lane wants it
			if lane == defaultLane {
				l.chosen, l.beside = chosen, beside
			}
			l.reconcileLocked()
			l.tell()
		}
		l.mu.Unlock()
		still := "still closed"
		if prev != nil {
			still = "still on " + prev.name
		}
		log.Printf("yamabiko: %scould not reach %q (%v); %s", lanePrefix(lane), name, failed, still)
		return res, fmt.Errorf("could not reach %s (%v); %s", name, failed, still)
	}
	now := l.at[lane]
	l.unspareLocked(lane) // it is the one that somebody chose
	l.mu.Unlock()
	if prev == now {
		res.Already = true
		return res, nil
	}
	res.TookMS = time.Since(start).Milliseconds()
	if prev != nil {
		res.Carried = l.underWay(prev)
	}
	res.RTTMS = now.t.Stats().MinRTT.Milliseconds()
	return res, nil
}

func lanePrefix(lane string) string {
	if lane == defaultLane {
		return ""
	}
	return fmt.Sprintf("lane %q: ", lane)
}

// beginBy has a run begin with the lanes of rs: each is set to a node whose client runs beside the active one,
// and a rule that names it sends there what it is about. Without lanes the rules may still have networks to refuse.
func (l *liveClient) beginBy(rs ruleSet, apps *appsRouter, desk *names.Desk) {
	if desk != nil {
		l.moved = func(string) { desk.DropAnswers() } // asked from the lane's old exit
	}
	l.setLanes(rs.lanes, rs.routing(apps, desk))
	l.mux.Place(l.place)
	for _, name := range laneNames(rs.lanes) {
		if !rs.own[name] {
			log.Printf("yamabiko: lane %q is set to %s", name, strings.Join(rs.lanes[name], ", "))
		}
	}
}

// setLanes makes the lanes those of the config, each set to its exit and
// routed as routing says, and returns at once: a lane's client is brought up
// beside the others, for as long as it takes. A lane that is new is closed
// until then; one set to another exit stays where it was. The default lane is
// not among them.
func (l *liveClient) setLanes(set map[string]laneExits, routing *laneRouting) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lanes := map[string]string{} // with those that hold the spares
	l.among = map[string][]string{}
	for lane, exits := range set {
		if lanes[lane] = exits[0]; len(exits) == 1 {
			continue
		}
		if l.among[lane] = exits; slices.Contains(exits, l.want[lane]) {
			lanes[lane] = l.want[lane]
		}
		for _, exit := range exits {
			lanes[spare(lane, exit)] = exit
		}
	}
	weighs := routing.weighs
	if routing.desk == nil && routing.apps == nil && routing.alone == nil {
		routing = nil // nothing to go by
	}
	l.routing.Store(routing)
	if (len(l.among) > 0 || weighs) && !l.choosing {
		l.choosing = true
		go l.arbiter()
	}
	for lane, exit := range lanes {
		if l.want[lane] != exit && !l.knows(exit) && !isSpare(lane) {
			log.Printf("yamabiko: lane %q is set to %q, which is no node of the config, nor one of the network that takes traffic out: it is closed, and its connections are refused, until it is set to one", lane, exit)
		}
	}
	for lane := range l.want {
		if _, keep := lanes[lane]; !keep && lane != defaultLane {
			delete(l.want, lane)
		}
	}
	for lane, exit := range lanes {
		if lane != defaultLane {
			l.want[lane] = exit
			if l.asked[lane] == "" {
				l.asked[lane] = exit
			}
		}
	}
	l.reconcileLocked()
}

// reconcileLocked brings what runs to what the lanes are set to. A lane goes
// at once to a client that already runs for its exit; for an exit with none,
// one is started. A start nobody wants any more is given up, and a client no
// lane has is left to finish. The caller holds l.mu.
func (l *liveClient) reconcileLocked() {
	l.dropLocked()
	wanted := map[string]bool{}
	start := func(exit string) {
		wanted[exit] = true
		of := l.madeOf(exit)
		if st := l.starting[exit]; st != nil && st.made != of {
			st.cancel()
			delete(l.starting, exit)
		}
		if _, asSet := l.runningLocked(exit); !asSet && l.starting[exit] == nil && l.knows(exit) && l.build != nil {
			ctx, cancel := context.WithCancel(l.ctx)
			st := &liveStart{since: time.Now(), cancel: cancel, made: of}
			l.starting[exit] = st
			go l.bringUp(ctx, exit, st)
		}
	}
	for lane, exit := range l.want {
		on := l.at[lane]
		if there := on != nil && on.name == exit; !there || on.made != l.madeOf(exit) {
			if r, asSet := l.runningLocked(exit); r != nil && (asSet || !there) {
				l.assignLocked(lane, r)
			}
		}
		start(exit)
	}
	if l.at[defaultLane] != nil {
		l.beside = nil
	}
	for _, exit := range l.beside {
		start(exit)
	}
	for exit, st := range l.starting {
		if !wanted[exit] {
			st.cancel()
			delete(l.starting, exit)
		}
	}
	for lane, r := range l.at {
		if _, ok := l.want[lane]; !ok {
			delete(l.at, lane)
			delete(l.refused, lane)
			l.releaseLocked(r)
		}
	}
}

// dropLocked takes out the clients of exits that are none any more. What is called the same may be
// given anew, by another line, and has a client of its own then; until it is the lane is closed.
func (l *liveClient) dropLocked() {
	gone := func(r *liveRun) bool {
		e, ok := r.t.(insideExit)
		return ok && e.Gone()
	}
	drop := func(r *liveRun) {
		l.mux.Retire(r.port)
		r.cancel()
		log.Printf("yamabiko: %q is an exit no longer", r.name)
	}
	for _, r := range l.old {
		if gone(r) {
			drop(r)
		}
	}
	l.old = slices.DeleteFunc(l.old, gone)
	dropped := map[*liveRun]bool{}
	for lane, r := range l.at {
		if !gone(r) {
			continue
		}
		if delete(l.at, lane); lane == defaultLane {
			l.mux.Activate(nil)
		}
		if !dropped[r] {
			drop(r)
		}
		dropped[r] = true
	}
	if len(dropped) > 0 {
		l.tell()
	}
}

// exits says which exits each lane is set to (exitsOf).
func (l *liveClient) exits() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	set := map[string]laneExits{}
	for lane, exit := range l.want {
		if among := l.among[lane]; among != nil {
			set[lane] = among
		} else if !isSpare(lane) {
			set[lane] = laneExits{exit}
		}
	}
	return exitsOf(set)
}

// runningLocked is a client that runs for an exit, whether a lane has it or it is finishing: the
// one that is as the exit is set now, if there is one.
func (l *liveClient) runningLocked(exit string) (r *liveRun, asSet bool) {
	of := l.madeOf(exit)
	for _, on := range append(slices.Collect(maps.Values(l.at)), l.old...) {
		switch {
		case on.name != exit:
		case on.made == of:
			return on, true
		case r == nil:
			r = on
		}
	}
	return r, false
}

func (l *liveClient) madeOf(exit string) made {
	if p := l.parts.Load(); p != nil {
		return p.made(exit)
	}
	return made{}
}

// goBy has the clients be those of p: its exits or nodes, spoken with as it says. What is under way
// goes on, and by the client that there is until one is had as it is set now, however long that
// takes: a server may be set to the same after this.
func (l *liveClient) goBy(p movingParts) error {
	p.how = spokenWith(p.doc)
	is := &listed{p.names(), p.haveNode}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.want[defaultLane]
	if p.active == "" && now != "" && !goesInside(now) {
		return errAtStart // the end of a run undoes what an exit had it do to the system
	}
	was, had := l.parts.Swap(&p), l.listed.Swap(is)
	renamed := map[*liveRun]*liveRun{}
	for lane, r := range l.at {
		if renamed[r] == nil && !slices.Contains(is.names, r.name) {
			if i := slices.IndexFunc(is.names, func(n string) bool { return !slices.Contains(had.names, n) && p.made(n).with == r.made.with }); i >= 0 {
				again := *r // it is called otherwise, and is the same
				again.name, renamed[r] = is.names[i], &again
			}
		}
		if again := renamed[r]; again != nil {
			l.at[lane] = again
			if l.want[lane] == r.name {
				l.want[lane] = again.name
			}
		}
	}
	now = l.want[defaultLane]
	if said := p.said(); said != "" && said != was.said() || !goesInside(now) && !slices.Contains(is.names, now) {
		l.want[defaultLane], l.chosen = p.active, true
	}
	l.beside = nil
	l.reconcileLocked()
	configNews.Tell() // and with it where the links go
	sessionNews.Tell()
	return nil
}

// Behind says why what goes by no lane goes on as it did before, while its exit cannot be had as
// it is set now; "" while it is, or nothing has come of the first try yet.
func (l *liveClient) Behind() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	exit := l.want[defaultLane]
	if st := l.starting[exit]; st != nil && st.err != nil && l.at[defaultLane] != nil {
		return fmt.Sprintf("%s: %v", exit, st.err)
	}
	return ""
}

// assignLocked gives a lane's new connections to r.
func (l *liveClient) assignLocked(lane string, r *liveRun) {
	prev := l.at[lane]
	l.at[lane] = r
	l.old = slices.DeleteFunc(l.old, func(o *liveRun) bool { return o == r }) // back in use: retire lets it be
	if lane == defaultLane {
		l.mux.Activate(r.port)
	}
	switch {
	case isSpare(lane):
		l.releaseLocked(prev)
		l.tell()
		return
	case prev == nil:
		log.Printf("yamabiko: %son %q", lanePrefix(lane), r.name)
	case prev.name == r.name:
		log.Printf("yamabiko: %son %q as it is set now; connections under way finish as they were", lanePrefix(lane), r.name)
	default:
		log.Printf("yamabiko: %smoved to %q; connections under way finish on %q", lanePrefix(lane), r.name, prev.name)
	}
	l.releaseLocked(prev)
	l.tell()
	if l.asked[lane] != r.name {
		l.asked[lane] = r.name
		if l.moved != nil {
			go l.moved(lane)
		}
	}
}

// tell says that a lane has another client, or none could be had.
func (l *liveClient) tell() {
	l.changed.Tell()
	sessionNews.Tell()
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// releaseLocked leaves r to finish its connections, if no lane has it.
func (l *liveClient) releaseLocked(r *liveRun) {
	if r == nil || slices.Contains(l.old, r) {
		return
	}
	for _, o := range l.at {
		if o == r {
			return
		}
	}
	l.old = append(l.old, r)
	go l.retire(r)
}

// bringUp has a client for an exit as it is set, trying again and again while some lane is set to
// that exit: the one that a lane has there already, if it can be so, or else another, which the
// lanes set to it are given once its session is up.
func (l *liveClient) bringUp(ctx context.Context, exit string, st *liveStart) {
	late := time.AfterFunc(liveStartTimeout, func() {
		if ctx.Err() == nil {
			meanwhile := "a lane set to it that has no other client is closed until it does"
			if name, _, waiting := l.Waiting(); waiting && name == exit {
				meanwhile = "nothing goes through the tunnel until it does or another is chosen"
			}
			log.Printf("yamabiko: %q has not answered in %v; %s", exit, liveStartTimeout, meanwhile)
			l.mu.Lock()
			if st.err == nil {
				st.err = fmt.Errorf("no answer in %v", liveStartTimeout)
				l.tell()
			}
			l.mu.Unlock()
		}
	})
	defer late.Stop()
	for wait := min(time.Second, l.retry); ctx.Err() == nil; wait = min(2*wait, l.retry) {
		err := l.took(exit, st)
		if errors.Is(err, errors.ErrUnsupported) {
			err = l.built(ctx, exit, st)
		}
		if err == nil || ctx.Err() != nil {
			return
		}
		l.mu.Lock()
		if st.err == nil {
			log.Printf("yamabiko: could not bring up %q: %v", exit, err)
		}
		st.err = err
		l.tell()
		l.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// took has the client that a lane has for an exit, of the server that is set, go by what else is.
// What is open on it goes on. errors.ErrUnsupported: there is none that can.
func (l *liveClient) took(exit string, st *liveStart) error {
	var r *liveRun
	l.mu.Lock()
	for _, on := range l.at {
		if on.name == exit && on.made.with == st.made.with {
			r = on
		}
	}
	l.mu.Unlock()
	if r == nil {
		return errors.ErrUnsupported
	}
	t, ok := r.t.(interface {
		Take(relay.Config, time.Duration) error
	})
	if !ok {
		return errors.ErrUnsupported
	}
	p := l.parts.Load()
	cfg, err := p.config(exit, l.pin)
	if err == nil {
		err = t.Take(cfg, p.keepalive)
	}
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.made = p.made(exit); l.starting[exit] == st {
		delete(l.starting, exit)
		st.cancel()
	}
	log.Printf("yamabiko: %q goes by what is set now, and what was open goes on", exit)
	l.reconcileLocked()
	l.tell()
	return nil
}

// built makes a client for an exit and starts it.
func (l *liveClient) built(ctx context.Context, exit string, st *liveStart) error {
	port := l.mux.Port()
	t, exits, err := l.build(exit, port)
	if err == nil {
		cctx, cancel := context.WithCancel(l.ctx)
		stop := context.AfterFunc(ctx, cancel) // giving the start up gives the client up
		if err = t.Start(cctx); err == nil {
			l.mu.Lock()
			defer l.mu.Unlock()
			if stop() && l.starting[exit] == st {
				delete(l.starting, exit)
				st.cancel() // the start is over; the client has its own context now
				r := &liveRun{t: t, port: port, cancel: cancel, name: exit, exits: exits, since: time.Now(), made: st.made}
				if l.at[defaultLane] == nil && slices.Contains(l.beside, exit) {
					l.want[defaultLane] = exit
				}
				for lane, e := range l.want {
					if e == exit {
						l.assignLocked(lane, r)
					}
				}
				l.releaseLocked(r)  // no lane took it after all: it is left to stop
				l.reconcileLocked() // what was tried beside it is not wanted any more
				return nil
			}
			err = context.Canceled
		}
		stop()
		cancel()
	}
	l.mux.Retire(port)
	return err
}

// retire stops a client no lane has once its connections have gone quiet.
func (l *liveClient) retire(r *liveRun) {
	quiet, check := liveQuiet, liveRetireCheck
	for deadline := time.Now().Add(liveMaxLinger); ; {
		next, open := sessionNews.Next(), 0
		if s, ok := r.t.(interface{ StreamsOpen() int }); ok {
			open = s.StreamsOpen()
		}
		l.mu.Lock()
		if !slices.Contains(l.old, r) {
			l.mu.Unlock()
			return // a lane has it again
		}
		until := deadline
		if open == 0 { // nothing is missing but time
			next, until = nil, earlier(deadline, r.port.LastUse().Add(quiet))
		}
		if left := time.Until(until); left > 0 {
			l.mu.Unlock()
			select {
			case <-l.ctx.Done():
				return
			case <-time.After(left):
			case <-next: // a stream may have ended
				select {
				case <-l.ctx.Done():
					return
				case <-time.After(check):
				}
			}
			continue
		}
		l.old = slices.DeleteFunc(l.old, func(o *liveRun) bool { return o == r })
		now := l.want[defaultLane]
		if r := l.at[defaultLane]; r != nil {
			now = r.name
		}
		l.mu.Unlock()
		left := l.mux.Flows(r.port)
		l.mux.Retire(r.port)
		r.cancel()
		sessionNews.Tell()
		log.Printf("yamabiko: %q stopped; %d quiet connection(s) of it go on %q if they wake", r.name, left, now)
		return
	}
}

// Finishing says which clients no lane has are still carrying connections.
func (l *liveClient) Finishing() []map[string]any {
	l.mu.Lock()
	old := slices.Clone(l.old)
	l.mu.Unlock()
	out := make([]map[string]any, 0, len(old))
	for _, r := range old {
		out = append(out, map[string]any{"name": r.name, "connections": l.underWay(r)})
	}
	return out
}

// underWay is how many connections r still carries: the flows the adapter
// gave it as packets, and the streams open on it. TCP that ends here and is
// opened by the exit (streams.tcp) is a stream and no flow, so the flows
// alone would call a run with downloads on it idle.
func (l *liveClient) underWay(r *liveRun) int {
	n := l.mux.Flows(r.port)
	if s, ok := r.t.(interface{ StreamsOpen() int }); ok {
		n += s.StreamsOpen()
	}
	return n
}

// place is the mux's placer (tunPlacer): a packet of a lane goes to
// that lane's client, or nowhere while the lane is closed; the rest are the
// default lane's, which the mux has already.
func (l *liveClient) place(pkt []byte) (*tunPort, bool) {
	routing := l.routing.Load()
	if routing == nil {
		return nil, false
	}
	lane := routing.ofPacket(pkt)
	if lane == defaultLane {
		return nil, false
	}
	if lane == blockedLane {
		l.mux.refuse(pkt)
		if k, _, ok := approute.FlowOf(pkt); ok {
			l.view.refused(k, routing.way(k, k.Dst.Addr()), routing.apps)
		}
		return nil, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.at[lane]; r != nil {
		return r.port, true
	}
	if lane != approute.Ask && lane != approute.Wait { // what waits is lost, and sent again
		l.refused[lane]++
		sessionNews.Tell()
	}
	return nil, true
}

// saidOf is where the rules have k go, whose far end is at to. What yamabiko itself opens is of no
// program: the zero k.
func (l *liveClient) saidOf(k flowKey, to netip.Addr) (w approute.Way) {
	if routing := l.routing.Load(); routing != nil {
		w = routing.way(k, to.Unmap())
	}
	return w
}

func (l *liveClient) laneOf(k flowKey, to netip.Addr) string { return laneOfWay(l.saidOf(k, to)) }

// wayTo is where k goes now.
func (l *liveClient) wayTo(k flowKey) flows.Way {
	w := l.saidOf(k, k.Dst.Addr())
	return l.shown(w, l.exitOf(laneOfWay(w)))
}

// exitOf is the exit that has a lane's new connections, or that it waits for.
func (l *liveClient) exitOf(lane string) string {
	l.mu.Lock()
	r, exit := l.at[lane], l.want[lane]
	l.mu.Unlock()
	if r != nil {
		exit = r.exit()
	}
	return exit
}

// shown is w, by exit, as somebody is to see it: the lane that is an exit's own is not one that anybody named.
func (l *liveClient) shown(w approute.Way, exit string) flows.Way {
	lane := laneOfWay(w)
	if routing := l.routing.Load(); routing != nil && routing.own[lane] {
		lane = defaultLane
	}
	return flows.Way{Exit: exit, Lane: lane, By: w.By, Line: w.Line}
}

// exit is the one r's session is with: with a list of exits one client has
// them all, and moves among them.
func (r *liveRun) exit() string {
	if i := r.t.ActiveServer(); i >= 0 && i < len(r.exits) {
		return r.exits[i]
	}
	return r.name
}

// knows says whether there is an exit of this name.
func (l *liveClient) knows(exit string) bool {
	if by, last, ok := strings.Cut(exit, ">"); ok && goesInside(exit) { // of the network, by way of one of its machines
		_, _, _, _, err := l.node.way(by + insideName)
		return err == nil && slices.Contains(l.node.exits(), last)
	}
	return slices.Contains(l.names(), exit) || slices.Contains(l.node.exits(), exit)
}

// ActiveExit is the one in use.
func (l *liveClient) ActiveExit() string { return l.run().exit() }

// goOutBy has the machines of n's network be exits as well, as they come and go.
func (l *liveClient) goOutBy(n *meshNode) {
	l.mu.Lock()
	defer l.mu.Unlock()
	build := l.build
	l.node, l.build = n, func(name string, port *tunPort) (relay.Transport, []string, error) {
		if goesInside(name) {
			t, err := n.client(name, port)
			return t, nil, err
		}
		return build(name, port)
	}
	go func() {
		for l.ctx.Err() == nil {
			told := n.News().Next()
			l.mu.Lock()
			l.reconcileLocked()
			l.mu.Unlock()
			sessionNews.Tell() // the exits there are may be others
			select {
			case <-l.ctx.Done():
			case <-told:
			}
		}
	}()
	if l.links != nil {
		go l.keepLinked()
	}
}

// FlowNews is told when what Flows has has changed.
func (l *liveClient) FlowNews() *news.News {
	if l.view == nil {
		return new(news.News)
	}
	return &l.view.book.News
}

// Flows is what is under way (flowsView).
func (l *liveClient) Flows() []flowView {
	if l.view == nil {
		return []flowView{}
	}
	l.mu.Lock()
	exits := map[*tunPort]*liveRun{}
	for _, r := range l.at {
		exits[r.port] = r
	}
	for _, r := range l.old {
		exits[r.port] = r
	}
	l.mu.Unlock()
	var carried []packets
	l.mux.each(func(k flowKey, e muxEntry) { carried = append(carried, packets{flow: k, entry: e}) })
	for i := range carried {
		c := &carried[i]
		if r := exits[c.entry.port]; r != nil {
			c.way = l.shown(l.saidOf(c.flow, c.flow.Dst.Addr()), r.exit())
		}
	}
	return l.view.look(carried, l.ActiveName())
}

// CutFlows closes the connections to name and to what is under it.
func (l *liveClient) CutFlows(name string) int {
	if l.view == nil {
		return 0
	}
	return l.view.cut(name)
}

// beginAgain has the connections that moved are begin again, by the way that they have now: those
// that this program opened are closed, and the datagrams that go as packets are placed anew. (A TCP
// connection that goes so stays with the exit that has it.)
func (l *liveClient) beginAgain(moved func(flowKey) bool) {
	n := 0
	if l.view != nil {
		n = l.view.cutThose(moved)
	}
	l.mux.forget(func(k flowKey) bool { return k.UDP && moved(k) })
	if n > 0 {
		log.Printf("yamabiko: by the rules saved now %d of the connections under way go another way, and begin again", n)
	}
}

// runTo is the client that k goes by, whose far end is at to.
func (l *liveClient) runTo(k flowKey, to netip.Addr) (*liveRun, error) {
	lane := l.laneOf(k, to)
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.at[lane]; r != nil {
		return r, nil
	}
	l.refused[lane]++
	sessionNews.Tell()
	return nil, errLaneClosed
}

// laneView is one lane, for the control plane.
type laneView struct {
	Name        string   `json:"name"`
	Exit        string   `json:"exit"`               // the exit it is set to
	Among       []string `json:"among,omitempty"`    // or the several, of which that is the nearest
	Own         bool     `json:"own,omitempty"`      // it is this exit's own, which a rule names itself
	On          string   `json:"on,omitempty"`       // the exit that has its new connections; none: closed
	Closed      bool     `json:"closed"`             // its connections are refused
	RTTMS       int64    `json:"rtt_ms,omitempty"`   // that exit's round trip, as its session measures it
	Loss        float64  `json:"loss"`               // and the loss its session sees (0 without FEC)
	Connections int      `json:"connections"`        // carried by that exit's client, this lane's and others'
	Refused     uint64   `json:"refused"`            // packets refused while it was closed
	Problem     string   `json:"problem,omitempty"`  // why its exit's client is not up
	Starting    bool     `json:"starting,omitempty"` // a client for the exit it is set to is being brought up
}

// Lanes lists the lanes the config named, by name; none without [lanes].
func (l *liveClient) Lanes() []laneView {
	type row struct {
		v laneView
		r *liveRun
	}
	l.mu.Lock()
	rows := make([]row, 0, len(l.want))
	for lane, exit := range l.want {
		if lane == defaultLane || isSpare(lane) {
			continue
		}
		v := laneView{Name: lane, Exit: exit, Among: l.among[lane], Refused: l.refused[lane]}
		if routing := l.routing.Load(); routing != nil {
			v.Own = routing.own[lane]
		}
		r := l.at[lane]
		if r != nil {
			v.On = r.name
		} else {
			v.Closed = true
		}
		if st := l.starting[exit]; st != nil {
			v.Starting = true
			if st.err != nil {
				v.Problem = st.err.Error()
			}
		} else if !l.knows(exit) {
			v.Problem = "not a node of the config"
			if goesInside(exit) {
				v.Problem = "no machine of the network that takes traffic out"
			}
		}
		rows = append(rows, row{v, r})
	}
	l.mu.Unlock()
	out := make([]laneView, 0, len(rows))
	for _, x := range rows {
		if x.r != nil { // outside the lock: these ask the client and the mux
			st := x.r.t.Stats()
			x.v.RTTMS, x.v.Loss = st.MinRTT.Milliseconds(), st.Loss
			x.v.Connections = l.underWay(x.r)
		}
		out = append(out, x.v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// serverView is one exit or node a client runs for -- the one in use, a
// lane's, or both -- with its session's paths, for the panel.
type serverView struct {
	Name        string           `json:"name"`
	InUse       bool             `json:"in_use"`          // what no rule sends by a lane goes by it
	Lanes       []string         `json:"lanes,omitempty"` // the lanes set to it
	RTTMS       int64            `json:"rtt_ms"`
	Loss        float64          `json:"loss"`
	Connections int              `json:"connections"`
	Score       *int             `json:"score,omitempty"` // of the last two minutes; none while nothing has been measured
	Paths       []map[string]any `json:"paths"`
}

// scoreOf is how t's session has been, if t keeps count and has any.
func scoreOf(t any) *int {
	if c, ok := t.(interface{ Score() (int, bool) }); ok {
		if s, ok := c.Score(); ok {
			return &s
		}
	}
	return nil
}

// Servers lists the clients that run for the lanes, each once: the one in
// use first, then by name.
func (l *liveClient) Servers() []serverView {
	routing := l.routing.Load()
	l.mu.Lock()
	views := map[*liveRun]*serverView{}
	for lane, r := range l.at {
		if r == nil {
			continue
		}
		v := views[r]
		if v == nil {
			v = &serverView{Name: r.name, Paths: []map[string]any{}}
			views[r] = v
		}
		if lane == defaultLane {
			v.InUse = true
		} else if !isSpare(lane) && (routing == nil || !routing.own[lane]) {
			v.Lanes = append(v.Lanes, lane)
		}
	}
	l.mu.Unlock()
	out := make([]serverView, 0, len(views))
	for r, v := range views { // outside the lock: these ask the client and the mux
		st := r.t.Stats()
		v.RTTMS, v.Loss, v.Connections = st.MinRTT.Milliseconds(), st.Loss, l.underWay(r)
		if p, ok := r.t.(interface{ Paths() []link.PathStat }); ok {
			v.Paths = pathsJSON(p.Paths())
		}
		v.Score = scoreOf(r.t)
		sort.Strings(v.Lanes)
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].InUse != out[j].InUse {
			return out[i].InUse
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ActiveName is the exit or node in use.
func (l *liveClient) ActiveName() string { return l.run().name }

// relay.Transport, for the control plane and metrics: the active client's.
func (l *liveClient) Start(context.Context) error {
	return errors.New("yamabiko: liveClient starts its clients itself")
}
func (l *liveClient) Stats() relay.Stats     { return l.run().t.Stats() }
func (l *liveClient) Hops() []link.HopStatus { return l.run().t.Hops() }
func (l *liveClient) ServerCount() int       { return len(l.names()) }
func (l *liveClient) ActiveServer() int      { return slices.Index(l.names(), l.ActiveExit()) }

// SwitchTo moves to exit i.
func (l *liveClient) SwitchTo(i int) error {
	names := l.names()
	if i < 0 || i >= len(names) {
		return fmt.Errorf("exit index %d out of range", i)
	}
	_, err := l.Move(names[i])
	return err
}

func (l *liveClient) Paths() []link.PathStat {
	if p, ok := l.run().t.(interface{ Paths() []link.PathStat }); ok {
		return p.Paths()
	}
	return nil
}

// Streams go on the client the destination's lane has: the active one's,
// for a destination of no lane.
func (l *liveClient) StreamsAvailable() bool {
	so, ok := l.run().t.(streamOpener)
	return ok && so.StreamsAvailable()
}

// openerTo is the client that opens streams for k, whose far end is at to; nil
// when its lane is closed.
func (l *liveClient) openerTo(k flowKey, to netip.Addr) relay.Transport {
	r, err := l.runTo(k, to)
	if err != nil {
		return nil
	}
	return r.t
}

func (l *liveClient) openerOf(pkt []byte) relay.Transport {
	lane := defaultLane
	if routing := l.routing.Load(); routing != nil {
		lane = routing.ofPacket(pkt)
	}
	return l.openerBy(lane)
}

func (l *liveClient) openerBy(lane string) relay.Transport {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.at[lane]; r != nil {
		return r.t
	}
	return nil
}

// unreached says whether k is the default lane's before that has had
// its first client. (Another lane without one is closed, and refuses it.)
func (l *liveClient) unreached(k flowKey) bool {
	lane := l.laneOf(k, k.Dst.Addr())
	l.mu.Lock()
	defer l.mu.Unlock()
	return lane == defaultLane && l.at[lane] == nil
}

// OpenStream opens one that is of no program.
func (l *liveClient) OpenStream(addr string) (net.Conn, error) {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	r, err := l.runTo(flowKey{}, at.Addr())
	if err != nil {
		return nil, err
	}
	if so, ok := r.t.(streamOpener); ok {
		return so.OpenStream(addr)
	}
	return nil, relay.ErrNoStreams
}

func (l *liveClient) DatagramsAvailable() bool {
	do, ok := l.run().t.(datagramOpener)
	return ok && do.DatagramsAvailable()
}

func (l *liveClient) OpenUDP(addr string) (relay.DatagramFlow, error) {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	r, err := l.runTo(flowKey{}, at.Addr())
	if err != nil {
		return nil, err
	}
	if do, ok := r.t.(datagramOpener); ok {
		return do.OpenUDP(addr)
	}
	return nil, relay.ErrNoStreams
}
