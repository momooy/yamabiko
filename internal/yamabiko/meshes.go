// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/mesh"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/version"
)

// The networks that this machine is of.
//
// One is its owner's ([mesh] dir). Beside it there is one for each line by which somebody
// shares something with it (mesh, guest.go), in a directory of its own among sharedFiles, and
// in the configuration none: there this machine has another key, sees what it was given and no
// more, and gives nothing. What is on those machines is had as what is on one's own, by the
// machine's name; of two with one name the one that was here first keeps it, and the other is
// NAME-2.
const sharedFiles = "shared"

// member is this machine's part in one of them.
type member struct {
	dir  mesh.Dir        // "": none
	x    *relay.Mesh     // nil: not of a network
	of   context.Context // done when x ends
	err  error           // why
	end  func()          // has x end, and waits for that
	nets []netip.Prefix  // what of the adapter's is for it (relay.Mesh.Nets)
	exit bool

	routed bool // and the system has been told of that
}

// members is all of them, this machine's owner's first (mu).
func (n *meshNode) members() []*member { return append([]*member{&n.member}, n.shares...) }

// begins has the node run in a network, if this machine is in it or was invited to it (mu).
func (n *meshNode) begins(m *member) {
	if m.dir == "" {
		return
	}
	held, err := m.dir.Open(time.Now())
	if m.err = err; err != nil {
		log.Printf("yamabiko: %v", err)
		return
	}
	m.routed = held.In() // of one that was in it before that is no news
	cfg := n.cfg
	cfg.Users = relay.NewUsers()
	x := relay.NewMesh(held, m.dir.Keep, cfg)
	x.Adapter, x.Outside = n.adapter, n.outside
	x.Nets = func(others []netip.Prefix, exit bool) { n.sends(m, others, exit) }
	x.Taken = func(a netip.Addr, by mesh.ID) bool {
		for _, o := range *n.runs.Load() {
			if o == x {
				break
			}
			if id, is := o.Inside(a); is && id != by {
				return true
			}
		}
		return false
	}
	if m == &n.member {
		x.Keeper = n.keeper
	}
	if n.finds {
		x.Find = &relay.Finder{Known: m.dir.Table(), Keep: m.dir.KeepTable, Names: n.lookup, Seldom: n.dev == ""} // a phone's
		if n.dev != "" && netstack.BindControl(0, "") == nil {                                                    // the routes alone say where it goes
			x.Find.Beside = n.goesBeside
		}
	}
	x.Runs = "yamabiko " + version.Version
	ctx, cancel := context.WithCancel(n.ctx)
	ended := make(chan struct{})
	m.x, m.of, m.end = x, ctx, func() { cancel(); <-ended }
	n.settles()
	log.Printf("yamabiko: node %v of a network of %d", held.Self(), len(held.Nodes()))
	go func() {
		defer close(ended)
		if err := x.RunAlone(ctx); err != nil && ctx.Err() == nil {
			log.Printf("yamabiko: the network of this machine's node: %v", err)
		}
	}()
	go func() {
		for ctx.Err() == nil {
			told := x.News().Next()
			n.told.Tell()
			select {
			case <-told:
			case <-ctx.Done():
			}
		}
	}()
}

// ends has this machine be of a network no longer.
func (n *meshNode) ends(m *member) {
	n.mu.Lock()
	x, end := m.x, m.end
	m.x, m.err = nil, nil
	n.settles()
	n.mu.Unlock()
	if x != nil {
		end()
		n.sends(m, nil, false)
	}
	n.told.Tell()
}

// settles has the packets, and the names, go by the networks there are now (mu).
func (n *meshNode) settles() {
	runs := []*relay.Mesh{}
	for _, m := range n.members() {
		if m.x != nil {
			runs = append(runs, m.x)
		}
	}
	had := len(*n.runs.Load()) > 0
	if n.runs.Store(&runs); had == (len(runs) > 0) {
		return
	}
	err := n.names(!had)
	n.asks.Store(!had && err == nil)
	if err != nil && !had {
		log.Printf("yamabiko: names under .%s are looked up here only while every name is: %v", insideSuffix, err)
	}
}

// sends takes what is to be sent to the adapter for one of the networks, as it stands.
func (n *meshNode) sends(m *member, others []netip.Prefix, exit bool) {
	n.routing.Lock()
	defer n.routing.Unlock()
	var all []netip.Prefix
	n.mu.Lock()
	m.nets, m.exit = others, exit
	for _, o := range append(n.members(), m) { // which is among them, or was
		for _, p := range o.nets {
			if !slices.Contains(all, p) {
				all = append(all, p)
			}
		}
		exit = exit || o.exit
	}
	n.mu.Unlock()
	if err := n.routes(all, exit); err != nil {
		log.Printf("yamabiko: the routes to the other nodes: %v", err)
	}
	n.mu.Lock()
	m.routed = true
	n.mu.Unlock()
	n.told.Tell()
}

// in says whether what is on the others in a network is to be had from here now.
func (n *meshNode) in(m *member, st relay.MeshState) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return st.In && (m.routed || len(st.Inside) == 0)
}

// sharedDirs is the directories of what was shared with this machine.
func sharedDirs(cfgPath string) (dirs []mesh.Dir) {
	if cfgPath == "" {
		return nil
	}
	in := besideConfig(sharedFiles, cfgPath)
	all, _ := os.ReadDir(in)
	for _, d := range all {
		if dir := mesh.Dir(filepath.Join(in, d.Name())); d.IsDir() && !strings.Contains(d.Name(), ".") && dir.In() {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// accepts takes what somebody shares, by its line.
func (n *meshNode) accepts(line, name string) error {
	if n.path == "" {
		return errors.New("there is no directory to keep it in")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, m := range n.shares {
		if m.x != nil && m.x.CameBy(line) {
			return nil // it was pasted twice
		}
	}
	b := binary.BigEndian.AppendUint32(nil, uint32(time.Now().Unix())) // the first has the first name (machines)
	b = append(b, 0, 0)
	_, _ = rand.Read(b[4:])
	m := &member{dir: mesh.Dir(filepath.Join(besideConfig(sharedFiles, n.path), hex.EncodeToString(b)))}
	if err := m.dir.Join(line, name); err != nil {
		_ = os.RemoveAll(string(m.dir))
		return err
	}
	n.shares = append(n.shares, m)
	n.begins(m)
	n.told.Tell()
	return m.err
}

// gives back what somebody shared: this machine has it no longer.
func (n *meshNode) givesBack(id string) error {
	n.mu.Lock()
	i := slices.IndexFunc(n.shares, func(m *member) bool { return m.name() == id })
	n.mu.Unlock()
	if i < 0 {
		return fmt.Errorf("nothing is shared with this machine as %q", id)
	}
	m := n.shares[i]
	n.ends(m)
	n.mu.Lock()
	n.shares = slices.DeleteFunc(slices.Clone(n.shares), func(o *member) bool { return o == m })
	n.mu.Unlock()
	n.told.Tell()
	return putAside(string(m.dir))
}

// name is what tells one that is shared from the others.
func (m *member) name() string { return filepath.Base(string(m.dir)) }

// putAside keeps what this machine had of a network it has left. If it is ever in one again it
// is as another machine.
func putAside(dir string) error {
	if err := os.Rename(dir, dir+time.Now().Format(".left-20060102-150405")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// machine is one that this machine knows by a name: itself, one of its owner's, or one that
// something is shared from.
type machine struct {
	mesh.Node
	name string // which is not the certificate's where another had that first
	self bool
	by   []*member // whose it is: more than one, if more than one line was given for what is on it
	xs   []*relay.Mesh
	rtt  time.Duration // as this end or the other measured it; 0: there is no session
	exit bool          // this machine may go out by it
}

// machines is all of those.
func (n *meshNode) machines() (all []machine) {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	members := n.members()
	xs := make([]*relay.Mesh, len(members))
	for i, m := range members {
		xs[i] = m.x
	}
	n.mu.Unlock()
	for i, x := range xs {
		if x == nil {
			continue
		}
		st := x.State()
		if st.Late {
			continue
		}
		for _, m := range known(st, i == 0) {
			m.by, m.xs = []*member{members[i]}, []*relay.Mesh{x}
			if j := slices.IndexFunc(all, func(o machine) bool { return o.ID == m.ID }); j >= 0 {
				if o := &all[j]; o.by[0] != &n.member { // else it is this machine's owner's, with all there is on it
					o.by, o.xs, o.exit, o.rtt = append(o.by, m.by...), append(o.xs, x), o.exit || m.exit, max(o.rtt, m.rtt)
				}
				continue
			}
			if i > 0 {
				m.name = n.calls(m, all)
			}
			all = append(all, m)
		}
	}
	return all
}

// called is what a machine of somebody else's has as its name here, and what it was named for.
type called struct{ cert, name string }

// calls is the name of such a machine beside all: its own, if no other has that. A name that was
// given to one stays its alone, whoever comes and goes, for an exit is chosen by it; but one's own
// machines have theirs before any other.
func (n *meshNode) calls(m machine, all []machine) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	file := filepath.Join(besideConfig(sharedFiles, n.path), "names")
	if n.called == nil {
		n.called = map[mesh.ID]called{}
		if b, err := os.ReadFile(file); err == nil && n.path != "" {
			for line := range strings.Lines(string(b)) {
				if f := strings.Fields(line); len(f) == 3 {
					if id, err := hex.DecodeString(f[0]); err == nil && len(id) == len(mesh.ID{}) {
						n.called[mesh.ID(id)] = called{f[1], f[2]}
					}
				}
			}
		}
	}
	here := func(name string) bool {
		return slices.ContainsFunc(all, func(o machine) bool { return o.name == name })
	}
	if was, is := n.called[m.ID]; is && was.cert == m.Cert.Name && !here(was.name) {
		return was.name
	}
	name := m.Cert.Name
	another := func() bool {
		for id, o := range n.called {
			if id != m.ID && o.name == name {
				return true
			}
		}
		return here(name)
	}
	for k := 2; another(); k++ {
		end := "-" + strconv.Itoa(k)
		name = m.Cert.Name[:min(len(m.Cert.Name), 63-len(end))] + end
	}
	if n.called[m.ID] = (called{m.Cert.Name, name}); n.path != "" {
		var b strings.Builder
		for _, id := range slices.SortedFunc(maps.Keys(n.called), func(a, b mesh.ID) int { return bytes.Compare(a[:], b[:]) }) {
			fmt.Fprintln(&b, id, n.called[id].cert, n.called[id].name)
		}
		if err := conf.Replace(file, []byte(b.String()), 0o600); err != nil {
			log.Printf("yamabiko: the names of others' machines were not written down: %v", err)
		}
	}
	return name
}

// known is the machines of one network: of its owner's all, and of another's those that this one
// has something of. How far each is is by the session there is with it: of either end's measuring,
// for one leaves it to the other.
func known(st relay.MeshState, own bool) (all []machine) {
	me := st.Nodes[slices.IndexFunc(st.Nodes, func(n mesh.Node) bool { return n.ID == st.Self })]
	far := map[mesh.ID]time.Duration{}
	for _, m := range st.Nodes {
		for _, l := range m.Said.Links {
			if m.ID == st.Self {
				far[l.To] = max(far[l.To], l.RTT)
			} else if l.To == st.Self {
				far[m.ID] = max(far[m.ID], l.RTT)
			}
		}
	}
	for _, n := range st.Nodes {
		given := slices.ContainsFunc(me.Cert.Only, func(g mesh.Grant) bool { return g.Of == n.ID })
		if n.Cert.Can&mesh.Revoked != 0 || n.Cert.Guest() && n.ID != st.Self || !own && !given {
			continue
		}
		m := machine{Node: n, name: n.Cert.Name, self: n.ID == st.Self, rtt: far[n.ID]}
		m.exit = !m.self && n.Cert.Can&mesh.Exit != 0 && (own || slices.Contains(me.Cert.Only, mesh.Grant{Of: n.ID, What: mesh.Anywhere}))
		all = append(all, m)
	}
	return all
}

// find is a machine by the name it has here.
func (n *meshNode) find(name string) (machine, error) {
	all := n.machines()
	if i := slices.IndexFunc(all, func(m machine) bool { return m.name == name }); i >= 0 {
		return all[i], nil
	}
	if len(all) == 0 {
		return machine{}, errors.New("this machine is of no network")
	}
	return machine{}, fmt.Errorf("there is no machine %q in the network", name)
}

// sharedView is what was shared with this machine, for GET /mesh.
func (n *meshNode) sharedView() []map[string]any {
	n.mu.Lock()
	shares := slices.Clone(n.shares)
	xs := make([]*relay.Mesh, len(shares))
	errs := make([]error, len(shares))
	for i, m := range shares {
		xs[i], errs[i] = m.x, m.err
	}
	n.mu.Unlock()
	machines, out := n.machines(), []map[string]any{}
	for i, m := range shares {
		v := map[string]any{"id": m.name(), "state": meshComing, "machines": []map[string]any{}}
		out = append(out, v)
		if xs[i] == nil {
			v["state"], v["error"] = meshOff, fmt.Sprint(errs[i])
			continue
		}
		st := xs[i].State()
		me := st.Nodes[slices.IndexFunc(st.Nodes, func(n mesh.Node) bool { return n.ID == st.Self })]
		v["as"] = me.Cert.Name
		for _, why := range st.Lost {
			v["lost"] = why
		}
		switch {
		case me.Cert.Can&mesh.Revoked != 0:
			v["state"] = meshOut
			continue
		case st.Late:
			v["state"] = meshLate
			continue
		case len(me.Cert.Only) > 0 && n.in(m, st):
			v["state"] = meshIn
		}
		var has []map[string]any
		for _, o := range machines {
			if !slices.Contains(o.by, m) {
				continue
			}
			var only []string
			for _, g := range me.Cert.Only {
				if g.Of == o.ID {
					only = append(only, g.What)
				}
			}
			has = append(has, map[string]any{"id": o.ID.String(), "name": o.name, "inside": o.In.String(), "only": only, "rtt_ms": float64(o.rtt.Microseconds()) / 1000})
		}
		if has != nil {
			v["machines"] = has
		}
	}
	return out
}
