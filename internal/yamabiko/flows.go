// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"hash/maphash"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// flowsView is what is under way just now, for the panel (GET /flows). It has
// it from three places: the book of what this program opens itself (TCP as
// streams, what an application sends beside the tunnel, a proxy's
// connections), the connections carried as packets, and the system's own
// table, which says whose each one is and has what goes direct by the
// system's routes, of which nothing passes here.
type flowsView struct {
	book  flows.Book
	desk  *names.Desk  // knows which name an address was the answer for; nil without one
	own   []netip.Addr // the adapter's: a connection from one goes into the tunnel
	match *procmatch.Latest
	now   func() time.Time

	mu   sync.Mutex
	seen map[uint64]*seenFlow // what the last look had, by flowView.ID
	salt maphash.Seed
}

// seenFlow is what is kept of a connection from one look to the next.
type seenFlow struct {
	since      time.Time
	name, site string
	proc       procmatch.Process
}

// flowView is one connection.
type flowView struct {
	ID      uint64 `json:"id,string"` // the same at every look
	Proto   string `json:"proto"`
	App     string `json:"app,omitempty"`
	Exe     string `json:"exe,omitempty"`
	PID     uint32 `json:"pid,omitempty"`
	From    string `json:"from,omitempty"` // another machine's address, where it is not of this one
	Name    string `json:"name,omitempty"`
	Site    string `json:"site,omitempty"`
	Addr    string `json:"addr"`
	Exit    string `json:"exit,omitempty"` // none: outside the tunnel
	Lane    string `json:"lane,omitempty"`
	By      string `json:"by,omitempty"`      // the rule that it went by
	Line    int    `json:"line,omitempty"`    // and where in that, of a script
	Refused bool   `json:"refused,omitempty"` // it was let go nowhere, by that
	Counted bool   `json:"counted"`           // up and down are known
	Up      uint64 `json:"up"`
	Down    uint64 `json:"down"`
	AgeMS   int64  `json:"age_ms"`
	IdleMS  int64  `json:"idle_ms"`
	Problem string `json:"problem,omitempty"`
}

// openingFor is how long a connection may be unanswered before that is said.
const (
	openingFor  = 3 * time.Second
	noAnswerYet = "no answer"
)

func newFlowsView(own ...netip.Addr) *flowsView {
	v := &flowsView{match: &procmatch.Latest{Matcher: procmatch.New()}, now: time.Now, seen: map[uint64]*seenFlow{}, salt: maphash.MakeSeed()}
	for _, a := range own {
		if a.IsValid() {
			v.own = append(v.own, a)
		}
	}
	// A connection that comes to nothing is over before the next look: whose
	// it is, is found out as it opens.
	v.book.Opened = func(f *flows.Flow) {
		if p, ok := v.match.Find(procmatch.End{Proto: protoOf(f.UDP), Local: f.Src, Remote: f.Dst}); ok {
			f.Note(p)
		}
	}
	return v
}

// nobodys finds no program: with an adapter of the system's, that says of no connection whose it is.
type nobodys struct{}

func (nobodys) Read(...procmatch.End) (*procmatch.Table, error) { return nil, nil }

func protoOf(udp bool) procmatch.Proto {
	if udp {
		return procmatch.UDP
	}
	return procmatch.TCP
}

func (v *flowsView) id(udp bool, src, dst netip.AddrPort, host string) uint64 {
	if dst.Addr().IsValid() {
		host = "" // the ends say which it is, and the system's table has no names
	}
	var h maphash.Hash
	h.SetSeed(v.salt)
	maphash.WriteComparable(&h, struct {
		udp      bool
		src, dst netip.AddrPort
		host     string
	}{udp, src, dst, host})
	return h.Sum64()
}

// name is what addr was the answer for.
func (v *flowsView) name(addr netip.Addr) (name, site string) {
	if v.desk == nil {
		return "", ""
	}
	return v.desk.NameOf(addr)
}

// bookedDialer keeps the book of the connections it opens.
type bookedDialer struct {
	netstack.Dialer
	view *flowsView
	from func(context.Context) netip.AddrPort // the application's end
	way  func(flowKey) flows.Way
}

// beside is the way of what goes outside the tunnel by a rule about who connects.
func (a *appsRouter) beside(k flowKey) flows.Way {
	w, _ := a.way(k)
	return flows.Way{By: w.By, Line: w.Line}
}

var errRefused = errors.New("a rule has it go nowhere")

// refused has it be seen that k is let go nowhere, by w.
func (v *flowsView) refused(k flowKey, w approute.Way, apps *appsRouter) {
	if v == nil {
		return
	}
	var of procmatch.Process
	name, why := "", errRefused
	if apps != nil {
		of, name = apps.router.Load().Is(k)
	}
	if name == "" {
		name, _ = v.name(k.Dst.Addr())
	}
	if w.Failed != "" {
		why = errors.New(w.Failed)
	} else if w.Wish != (approute.Wish{}) {
		why = errMayNot
	}
	if f := v.book.Refuse(k.UDP, k.Src, k.Dst, name, flows.Way{By: w.By, Line: w.Line}, why); f != nil && of.PID != 0 {
		f.Note(of)
	}
}

func (d bookedDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, _ := net.SplitHostPort(addr)
	pn, _ := strconv.ParseUint(port, 10, 16)
	dst, err := netip.ParseAddr(host)
	if err == nil {
		host, _ = d.view.name(dst)
	}
	k := flowKey{UDP: network[0] == 'u', Src: d.from(ctx), Dst: netip.AddrPortFrom(dst.Unmap(), uint16(pn))}
	f := d.view.book.Open(k.UDP, k.Src, k.Dst, host, d.way(k))
	c, err := d.Dialer.DialContext(ctx, network, addr)
	if err != nil {
		f.End(err)
		return nil, err
	}
	return f.Over(c), nil
}

// cut closes the connections to name and to what is under it, those this
// program opened: a rule about it that has changed is for the next ones.
func (v *flowsView) cut(name string) int {
	return v.book.Cut(func(f *flows.Flow) bool {
		return f.Host == name || strings.HasSuffix(f.Host, "."+name)
	})
}

// cutThose closes those of the connections that this program opened that are.
func (v *flowsView) cutThose(are func(flowKey) bool) int {
	return v.book.Cut(func(f *flows.Flow) bool { return are(flowKey{UDP: f.UDP, Src: f.Src, Dst: f.Dst}) })
}

// packets is one connection that is carried as packets.
type packets struct {
	flow  flowKey
	entry muxEntry
	way   flows.Way
}

// look puts it together. It is a monitor, and changes nothing of what is under way.
func (v *flowsView) look(carried []packets, inUse string) []flowView {
	now := v.now()
	all, _ := v.match.Read() // without it nobody is named, and what is here is listed all the same
	table := all.All()
	type end struct {
		udp bool
		at  netip.AddrPort
	}
	owner := make(map[end]procmatch.Process, len(table))
	for _, t := range table {
		owner[end{t.Proto == procmatch.UDP, netip.AddrPortFrom(t.LocalIP, t.LocalPort)}] = t.Process
	}
	// The socket at the address itself, or else one at every address: at the
	// IPv6 ones too, which takes IPv4 as well where it was told to.
	whose := func(udp bool, src netip.AddrPort) (p procmatch.Process, ok bool) {
		for _, a := range []netip.Addr{src.Addr(), netip.IPv4Unspecified(), netip.IPv6Unspecified()} {
			if p, ok = owner[end{udp, netip.AddrPortFrom(a, src.Port())}]; ok {
				break
			}
		}
		return p, ok
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	seen := make(map[uint64]*seenFlow, len(v.seen))
	out := make([]flowView, 0, len(carried)+len(table))
	// add enters one, with what is remembered of it.
	add := func(udp bool, src, dst netip.AddrPort, host string, began time.Time, proc procmatch.Process, f flowView) {
		f.ID = v.id(udp, src, dst, host)
		if seen[f.ID] != nil {
			return // of two places the first had it
		}
		s := v.seen[f.ID]
		if s == nil {
			s = &seenFlow{since: now, name: host}
			if s.name == "" {
				s.name, s.site = v.name(dst.Addr())
			}
		}
		if !began.IsZero() {
			s.since = began
		}
		if s.site == "" && s.name != "" {
			s.site = names.Site(s.name)
		}
		if proc.PID != 0 {
			s.proc = proc
		}
		seen[f.ID] = s
		f.Proto = protoOf(udp).String()
		f.Name, f.Site = s.name, s.site
		f.App, f.Exe, f.PID = s.proc.Name, s.proc.Exe, s.proc.PID
		f.Addr = dst.String()
		if !dst.Addr().IsValid() {
			f.Addr = net.JoinHostPort(host, strconv.Itoa(int(dst.Port())))
		}
		if f.PID == 0 && !v.here(src.Addr()) {
			f.From = src.Addr().String()
		}
		f.AgeMS = now.Sub(s.since).Milliseconds()
		out = append(out, f)
	}

	for _, f := range v.book.Look() {
		up, down, last := f.Amounts()
		proc, _ := f.Noted().(procmatch.Process)
		if p, ok := whose(f.UDP, f.Src); ok && f.Problem() == "" {
			proc = p
		}
		add(f.UDP, f.Src, f.Dst, f.Host, f.Began, proc, flowView{Exit: f.Way.Exit, Lane: f.Way.Lane, By: f.Way.By, Line: f.Way.Line, Refused: f.Refused,
			Counted: true, Up: up, Down: down, IdleMS: now.Sub(last).Milliseconds(), Problem: f.Problem()})
	}
	for _, c := range carried {
		if c.flow.Dst.Port() == 53 || c.entry.closing {
			continue // the names page has the questions; and one that is over is over
		}
		proc, _ := whose(c.flow.UDP, c.flow.Src)
		f := flowView{Exit: c.way.Exit, Lane: c.way.Lane, By: c.way.By, Line: c.way.Line, Counted: true, Up: c.entry.up, Down: c.entry.down,
			IdleMS: now.Sub(c.entry.last).Milliseconds()}
		if !c.flow.UDP && c.entry.down == 0 && now.Sub(c.entry.began) > openingFor {
			f.Problem = noAnswerYet
		}
		add(c.flow.UDP, c.flow.Src, c.flow.Dst, "", c.entry.began, proc, f)
	}
	me := uint32(os.Getpid())
	for _, t := range table {
		if t.Proto != procmatch.TCP || t.Process.PID == 0 || t.Process.PID == me || t.RemotePort == 0 ||
			t.RemoteIP.IsLoopback() || t.RemoteIP.IsUnspecified() {
			continue
		}
		f := flowView{}
		if v.mine(t.LocalIP) {
			f.Exit = inUse // one from before this run, or on its way in
		}
		src, dst := netip.AddrPortFrom(t.LocalIP, t.LocalPort), netip.AddrPortFrom(t.RemoteIP, t.RemotePort)
		if s := v.seen[v.id(false, src, dst, "")]; t.Opening && s != nil && now.Sub(s.since) > openingFor {
			f.Problem = noAnswerYet
		}
		add(false, src, dst, "", time.Time{}, t.Process, f)
	}
	v.seen = seen
	return out
}

// mine says whether a is the adapter's address; here, whether it is this
// machine's.
func (v *flowsView) mine(a netip.Addr) bool { return slices.Contains(v.own, a) }
func (v *flowsView) here(a netip.Addr) bool { return !a.IsValid() || a.IsLoopback() || v.mine(a) }
