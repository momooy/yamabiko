// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/mesh"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// This machine as a node of its owner's network ([mesh], relay.Mesh).
//
// What a program opens to another of the owner's machines is taken as its packets come
// from the adapter, before anything else sees them (RouteOutbound), and goes as a stream
// to that machine and by no exit. The adapter keeps the one address it has, and nothing
// on this machine is told of a second: a phone's adapter, which has the one it was made
// with, will do.

// theNode is this machine's node, for the control plane; nil without an adapter.
var theNode atomic.Pointer[meshNode]

type meshNode struct {
	ctx     context.Context // the run's
	path    string          // the configuration's
	dev     string          // the adapter
	adapter relay.Adapter
	cfg     relay.Config                            // what its wires are made with
	routes  func(nets []netip.Prefix, _ bool) error // has the system send what is for these here, and let in what is from them
	names   func(on bool) error                     // and ask here, at asked, for the names of the machines
	asked   netip.Addr
	asks    atomic.Bool            // it does so
	set     func(dir string) error // writes [mesh] dir down
	keeper  http.Handler           // what answers the machines that may see to this one's yamabiko
	finds   bool                   // [mesh] find: whether it looks for machines that have moved (relay.Finder)
	by      []netip.Addr           // the resolvers of this machine's network, as they were at the start
	told    news.News              // that a network is another, or anything of one

	called  map[mesh.ID]called            // the names here of others' machines (calls); nil: not read yet
	runs    atomic.Pointer[[]*relay.Mesh] // of all the networks, for the packets
	routing sync.Mutex                    // held while the system is told (sends)

	mu     sync.Mutex
	member // of its owner's network
	shares []*member
}

// meshDir is [mesh] dir, from the configuration file's own directory; "" without.
func meshDir(d *conf.Doc, cfgPath string) string { return besideConfig(d.Str("mesh.dir", ""), cfgPath) }

func besideConfig(name, cfgPath string) string {
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(filepath.Dir(cfgPath), name)
}

// newMeshNode is this machine's node, on an adapter named dev. Without [mesh] it is of no
// network until the panel says (meshHandlers).
func newMeshNode(ctx context.Context, d *conf.Doc, cfgPath, dev string, adapter relay.Adapter, cfg relay.Config) *meshNode {
	n := &meshNode{ctx: ctx, path: cfgPath, dev: dev, finds: d.Bool("mesh.find", true), member: member{dir: mesh.Dir(meshDir(d, cfgPath))}, adapter: adapter,
		cfg: relay.Config{PSK: relay.NoClients(), Idle: 2 * time.Minute, ConnWindow: cfg.ConnWindow, StreamSendBuffer: cfg.StreamSendBuffer, Reorder: true, Control: cfg.Control}}
	n.speaks(cfg)
	if !n.dir.In() { // with a key alone in it: that is no network
		n.dir = ""
	}
	n.runs.Store(new([]*relay.Mesh))
	own, _ := tunAddrs(d)
	n.asked = beside(own)
	n.names = func(on bool) error {
		switch {
		case !on:
			return netcfg.SetNames(dev, insideSuffix, netip.Addr{})
		case !d.Bool("names.enabled", true):
			return errors.New("names.enabled = false")
		case !n.asked.IsValid():
			return fmt.Errorf("tun-addr %v has no address beside its own to ask at", own)
		}
		return netcfg.SetNames(dev, insideSuffix, n.asked)
	}
	n.routes = netcfg.InsideNets(dev, adapter.Addr, nil, nil)
	n.set = func(dir string) error {
		return editFields(cfgPath, func(f *cfgFields) error { f.MeshDir = dir; return nil })
	}
	theNode.Store(n)
	return n
}

// speaks has the sessions with the other machines that are made from now on be made as cfg says.
func (n *meshNode) speaks(cfg relay.Config) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.cfg.MaxWire, n.cfg.Policy, n.cfg.FEC, n.cfg.Paths, n.cfg.Transport, n.cfg.Logger = cfg.MaxWire, cfg.Policy, cfg.FEC, cfg.Paths, cfg.Transport, cfg.Logger
	for _, m := range n.members() {
		if m.x != nil {
			m.x.GoBy(n.cfg)
		}
	}
}

// goBy has the node be in the network that d says, which it is in, if this machine came into it, or
// left it, by the panel: another is for the next start.
func (n *meshNode) goBy(d *conf.Doc) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if string(n.dir) != meshDir(d, n.path) || n.finds != d.Bool("mesh.find", true) {
		return errAtStart
	}
	return nil
}

// ofSystem is for an adapter that is the system's (RunTunnel): routes is told what is to be sent
// to it. And no configuration file says which network this machine is in: it is in the one that
// is in state, the program's own directory.
func (n *meshNode) ofSystem(state string, routes func(nets []netip.Prefix)) {
	n.names = func(bool) error { return nil }
	n.routes = func(nets []netip.Prefix, _ bool) error { routes(nets); return nil }
	n.set = func(string) error { return nil }
	if n.dir = ""; state == "" {
		n.set = func(string) error { return errors.New("there is no directory to keep the network in") }
		return
	}
	n.path = filepath.Join(state, "yamabiko.toml")
	if dir := mesh.Dir(besideConfig(meshFiles, n.path)); dir.In() {
		n.dir = dir
	}
}

// beside is an address the system sends to an adapter with the address p, and is
// not the adapter's own; the zero address where there is none.
func beside(p netip.Prefix) netip.Addr {
	for a := p.Masked().Addr().Next(); p.Contains(a.Next()); a = a.Next() {
		if a != p.Addr() {
			return a
		}
	}
	return netip.Addr{}
}

// start has the node run in the networks that this machine is in, or was invited to.
func (n *meshNode) start() {
	_ = n.names(false) // a run that was killed may have left it so
	n.mu.Lock()
	defer n.mu.Unlock()
	n.begins(&n.member)
	for _, dir := range sharedDirs(n.path) {
		m := &member{dir: dir}
		n.shares = append(n.shares, m)
		n.begins(m)
	}
	n.told.Tell()
}

// stop has it be of none.
func (n *meshNode) stop() {
	n.mu.Lock()
	all := n.members()
	n.mu.Unlock()
	for _, m := range all {
		n.ends(m)
	}
}

// keepOutside has the node's wires leave beside the tunnel. Where a socket is not bound
// to the way out (wireControl) pin makes the route that keeps an address outside; and
// as it makes none for IPv6, a socket that may carry that is bound all the same where
// the system can say to what: one to an IPv6 address, and the door's, which is of both.
func (n *meshNode) keepOutside(pin func(*net.UDPAddr) error) {
	bind := n.cfg.Control
	n.cfg.Control = func(network, address string, c syscall.RawConn) error {
		a, err := net.ResolveUDPAddr("udp", address)
		if err == nil {
			err = pin(a)
		}
		if bind != nil {
			return bind(network, address, c)
		}
		if out := netcfg.InterfaceOutside(n.dev, address); out != 0 && strings.HasSuffix(network, "6") {
			return netstack.BindControl(out, "")(network, address, c)
		}
		return err
	}
}

// outside has what is opened here for another machine go by this one's own line, whatever
// exit it goes out by itself.
func (n *meshNode) outside(network, address string, c syscall.RawConn) error {
	if n.dev == "" {
		return nil // the system keeps all that is opened here outside its adapter
	}
	if out := netcfg.InterfaceOutside(n.dev, address); out != 0 {
		if bind := netstack.BindControl(out, ""); bind != nil {
			return bind(network, address, c)
		}
	}
	return nil // as the table has it
}

// goesBeside says whether the system sends what is for anywhere by this machine's own line now.
func (n *meshNode) goesBeside() bool {
	c, err := net.Dial("udp4", "198.51.100.1:9") // nothing is sent
	if err != nil {
		return false
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr() != n.adapter.Addr
}

// lookup finds a name's addresses beside the tunnel: the system may be asking the names desk, which
// has some of its own making.
func (n *meshNode) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	by := slices.Clone(n.by)
	for _, s := range publicResolvers { // for a machine that is in another network by now
		by = append(by, netip.MustParseAddr(s))
	}
	return (&names.Upstream{Servers: plainResolvers(by), Dial: (&net.Dialer{Control: n.outside}).DialContext}).Addrs(ctx, host)
}

// RouteOutbound takes a packet for another machine, or for what is behind one.
func (n *meshNode) RouteOutbound(pkt []byte) bool {
	var of *relay.Mesh
	for _, x := range *n.runs.Load() {
		is, may := x.Has(pkt)
		if is && (of == nil || may) {
			of = x // of what is given to this one by none, the first says so
		}
		if may {
			break
		}
	}
	return of == nil || !of.FromHere(pkt)
}

func (n *meshNode) RouteInbound([]byte) bool { return true }

// insideSuffix is what the names of the network's machines end in.
const insideSuffix = "internal"

// insideNamed says whether name is that of a machine that this one knows, with its suffix or
// without, and where it is: this one itself, at its adapter.
func insideNamed(name string) (at []netip.Addr, ok bool) {
	n := theNode.Load()
	host := strings.TrimSuffix(name, insideName)
	if n == nil || strings.Contains(host, ".") {
		return nil, false
	}
	m, err := n.find(host)
	switch {
	case err != nil:
		return nil, false
	case m.self:
		return []netip.Addr{n.adapter.Addr}, true
	}
	return []netip.Addr{m.In}, true
}

// insideAsked says whether a is where the system asks for those names alone.
func insideAsked(a netip.Addr) bool {
	n := theNode.Load()
	return n != nil && n.asks.Load() && a == n.asked
}

// states of this machine's node, for GET /mesh.
const (
	meshNone   = "none"   // no adapter to have one on
	meshOff    = "off"    // it is in no network
	meshComing = "coming" // it was invited to one, and has yet to reach it
	meshIn     = "in"
	meshOut    = "out"  // it was put out
	meshLate   = "late" // the line it came by is good no longer: used, or of another day, or taken back
)

func (n *meshNode) view() map[string]any {
	if n == nil {
		return map[string]any{"state": meshNone}
	}
	n.mu.Lock()
	x, err, dir := n.x, n.err, n.dir
	n.mu.Unlock()
	shared := n.sharedView()
	if dir == "" {
		return map[string]any{"state": meshOff, "shared": shared}
	}
	if x == nil {
		return map[string]any{"state": meshOff, "error": fmt.Sprint(err), "shared": shared}
	}
	st := x.State()
	out := st.View()
	out["state"], out["shared"] = meshIn, shared
	for _, node := range st.Nodes {
		switch {
		case node.ID != st.Self:
		case node.Cert.Can&mesh.Revoked != 0:
			out["state"] = meshOut
		case st.Late:
			out["state"] = meshLate
		case node.Cert.Can == 0 || !n.in(&n.member, st):
			out["state"] = meshComing
		}
	}
	return out
}

// meshHandlers puts the node on the control plane. configMu is held while the
// configuration is written.
func meshHandlers(mux *http.ServeMux, configMu *sync.Mutex) {
	mux.HandleFunc("GET /mesh", func(w http.ResponseWriter, r *http.Request) {
		n := theNode.Load()
		if n == nil {
			answer(w, r, new(news.News), 0, n.view)
			return
		}
		answer(w, r, n.News(), 0, n.view)
	})
	// Each is done at once. new makes a network of this machine alone, and says its key, which is
	// kept nowhere; join has it come into another's by an invitation, or have what somebody shares,
	// by the line of that; leave has it in none, or without what is shared as Shared; and what is
	// asked of the network itself (mesh.Ask) goes to /mesh.
	post := func(path string, do func(n *meshNode, a meshAsk) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			n := theNode.Load()
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err == nil && n == nil {
				err = errors.New("a node of a network needs yamabiko's adapter (tun-addr)")
			}
			var a meshAsk
			if err == nil && len(b) > 0 {
				err = json.Unmarshal(b, &a)
			}
			var said any
			if err == nil {
				said, err = do(n, a)
			}
			switch {
			case errors.Is(err, mesh.ErrName):
				http.Error(w, err.Error(), http.StatusConflict)
			case err != nil:
				http.Error(w, err.Error(), http.StatusBadRequest)
			default:
				_ = json.NewEncoder(w).Encode(said)
			}
		})
	}
	post("/mesh", func(n *meshNode, a meshAsk) (any, error) {
		n.mu.Lock()
		x := n.x
		n.mu.Unlock()
		if x == nil {
			return nil, mesh.ErrNone
		}
		return x.Do(a.Ask)
	})
	configured := func(path string, do func(n *meshNode, a meshAsk) (any, error)) {
		post(path, func(n *meshNode, a meshAsk) (any, error) {
			configMu.Lock()
			defer configMu.Unlock()
			return do(n, a)
		})
	}
	configured("/mesh/new", func(n *meshNode, a meshAsk) (any, error) {
		var key mesh.Owner
		if err := n.enter(func(dir mesh.Dir) (err error) { key, err = dir.Found(a.Name, mesh.Own, time.Now()); return err }); err != nil {
			return nil, err
		}
		return map[string]string{"key": key.String()}, nil
	})
	configured("/mesh/join", func(n *meshNode, a meshAsk) (any, error) {
		if mesh.IsShare(a.Line) {
			return struct{}{}, n.accepts(a.Line, a.Name)
		}
		return struct{}{}, n.enter(func(dir mesh.Dir) error { return dir.Join(a.Line, a.Name) })
	})
	configured("/mesh/leave", func(n *meshNode, a meshAsk) (any, error) {
		if a.Shared != "" {
			return struct{}{}, n.givesBack(a.Shared)
		}
		return struct{}{}, n.leave()
	})
}

type meshAsk struct {
	mesh.Ask
	Line   string // the invitation's, of join
	Shared string // what is given back, of leave: its id in GET /mesh
}

// meshFiles is [mesh] dir where it is not set.
const meshFiles = "mesh"

// enter has the machine in a network that do puts in its directory.
func (n *meshNode) enter(do func(mesh.Dir) error) error {
	n.mu.Lock()
	dir := n.dir
	n.mu.Unlock()
	if dir != "" {
		return errors.New("this machine has a network already: leave it first")
	}
	if err := do(mesh.Dir(besideConfig(meshFiles, n.path))); err != nil {
		return err
	}
	return n.configure(meshFiles)
}

// leave has the machine in no network of its owner's.
func (n *meshNode) leave() error {
	n.mu.Lock()
	dir := string(n.dir)
	n.mu.Unlock()
	if err := n.configure(""); err != nil || dir == "" {
		return err
	}
	return putAside(dir)
}

// configure sets [mesh] dir, and has the node go by it.
func (n *meshNode) configure(dir string) error {
	if err := n.set(dir); err != nil {
		return err
	}
	n.ends(&n.member)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.dir = mesh.Dir(besideConfig(dir, n.path))
	n.begins(&n.member)
	n.told.Tell()
	return nil
}
