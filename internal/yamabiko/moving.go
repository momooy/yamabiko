// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/subscribe"
)

// movingParts is what a move needs of the run that started.
type movingParts struct {
	doc       *conf.Doc
	how       string       // spokenWith(doc)
	cfg       relay.Config // the base: routers, FEC, ...; a node's own settings go over it
	nodes     []subscribe.Node
	haveNode  bool
	active    string
	exitNames []string
	addrs     []*net.UDPAddr // the exits, in order
	servers   *addrSet       // outside the tunnel since the start; and those that are kept there since
	keepalive time.Duration
	keep      func(server netip.Addr) error // makes a route that keeps it outside
	devName   string
	// systemAdapter: the adapter is the system's, as a phone's VPN service
	// has it. The system keeps this program's own sockets outside it, so a
	// server needs no route to stay outside, and this program has none to give.
	systemAdapter bool
	known         map[string]*net.UDPAddr // the nodes' servers as they were resolved at the start: with such an adapter, whose names these are to be asked of
}

// addrSet is a set of addresses, kept and asked at once by several.
type addrSet struct{ sync.Map }

func newAddrSet(list []*net.UDPAddr) *addrSet {
	s := new(addrSet)
	for _, a := range list {
		if ip, ok := netip.AddrFromSlice(a.IP); ok {
			s.Store(ip.Unmap(), true)
		}
	}
	return s
}

func (s *addrSet) has(a netip.Addr) bool {
	_, ok := s.Load(a)
	return ok
}

// newMovingTunnel is a client that can move while the run lasts: between
// the exits (one password and transport), or between the nodes (each its
// own), as the config has them.
func newMovingTunnel(ctx context.Context, mux *tunMux, p movingParts) *liveClient {
	l := newLiveClient(ctx, mux, p.names(), p.haveNode, p.active)
	p.how = spokenWith(p.doc)
	l.parts.Store(&p)
	l.chosen = !p.haveNode || strings.TrimSpace(p.doc.Str("active", "")) != "" // the exits try one another by themselves

	var pinMu sync.Mutex
	outside := func(ip netip.Addr) bool {
		return p.systemAdapter || p.servers.has(ip) || netcfg.Near(p.devName, ip)
	}
	pin := func(a *net.UDPAddr) error {
		ip := a.AddrPort().Addr().Unmap().WithZone("")
		if !ip.IsValid() {
			return fmt.Errorf("bad address %v", a)
		}
		pinMu.Lock()
		defer pinMu.Unlock()
		if p.systemAdapter {
			p.servers.Store(ip, true) // the desk is not to have it go anywhere
		}
		if outside(ip) {
			return nil
		}
		if err := p.keep(ip); err != nil {
			return err
		}
		p.servers.Store(ip, true)
		return nil
	}
	l.pin = pin
	l.pin4 = func(a *net.UDPAddr) error {
		if ip := a.AddrPort().Addr().Unmap().WithZone(""); !ip.Is4() && !outside(ip) {
			return fmt.Errorf("no route is made for %v", ip)
		}
		return pin(a)
	}
	l.links = func() map[netip.AddrPort][]string { return l.parts.Load().links(ctx) }
	l.build = func(name string, port *tunPort) (relay.Transport, []string, error) {
		return l.parts.Load().client(name, port, pin)
	}
	return l
}

// names is the exits or the nodes, in the order of the configuration.
func (p *movingParts) names() []string {
	if !p.haveNode {
		return slices.Clone(p.exitNames)
	}
	var names []string
	for _, n := range p.nodes {
		names = append(names, n.Name)
	}
	return names
}

func (p *movingParts) node(name string) (n subscribe.Node, ok bool) {
	i := slices.IndexFunc(p.nodes, func(n subscribe.Node) bool { return n.Name == name })
	if i < 0 {
		return n, false
	}
	return p.nodes[i], true
}

// said is the exit that the configuration says is in use.
func (p *movingParts) said() string { return strings.TrimSpace(p.doc.Str("active", "")) }

// rotated is the exits from that of name on: the others stay its fall-backs.
func (p *movingParts) rotated(name string) (names []string, at []*net.UDPAddr) {
	i := slices.Index(p.exitNames, name)
	if i < 0 || i >= len(p.addrs) {
		return nil, nil
	}
	return append(slices.Clone(p.exitNames[i:]), p.exitNames[:i]...), append(slices.Clone(p.addrs[i:]), p.addrs[:i]...)
}

// made is of what the client for name is; the zero value for a name that is none here.
func (p *movingParts) made(name string) made {
	how := p.how
	if p.haveNode {
		n, ok := p.node(name)
		if !ok {
			return made{}
		}
		with := fmt.Sprintf("%q %q %q", n.Server, cmp.Or(n.Password, configPassword(p.doc)), n.Via)
		n.Name, n.Server, n.Password, n.Via = "", "", "", ""
		return made{with, fmt.Sprintf("%+v ", n) + how}
	}
	_, to := p.rotated(name)
	if to == nil {
		return made{}
	}
	return made{fmt.Sprintf("%v %q", to, configPassword(p.doc)), how}
}

// config is what the client for name goes by.
func (p *movingParts) config(name string, pin func(*net.UDPAddr) error) (relay.Config, error) {
	if !p.haveNode {
		return p.cfg, nil
	}
	n, ok := p.node(name)
	if !ok {
		return relay.Config{}, errors.New("no such node in the config")
	}
	nb := p.shaped(n, pin)
	return nb.Cfg, nb.Cfg.Validate()
}

// shaped is what the client for a node is made with, less the further ways to it that cannot be
// kept outside the tunnel.
func (p *movingParts) shaped(n subscribe.Node, pin func(*net.UDPAddr) error) nodeBuild {
	nb := applyNode(p.cfg, n, p.cfg.PSK)
	nb.Cfg.Also = slices.DeleteFunc(nb.Cfg.Also, func(a netip.AddrPort) bool {
		err := pin(net.UDPAddrFromAddrPort(a))
		if err != nil {
			log.Printf("yamabiko: node %q goes without its way by %v: %v", n.Name, a, err)
		}
		return err != nil
	})
	return nb
}

// client makes the client for name, on port.
func (p *movingParts) client(name string, port *tunPort, pin func(*net.UDPAddr) error) (t relay.Transport, exits []string, err error) {
	if !p.haveNode {
		names, to := p.rotated(name)
		if to == nil {
			return nil, nil, errUnknownTarget
		}
		for _, a := range to {
			if err := pin(a); err != nil {
				return nil, nil, err
			}
		}
		if err := wireOutside(p.cfg.Control, to[0], p.devName); err != nil {
			return nil, nil, err
		}
		return relay.NewPacketClient(port, to, p.cfg, p.keepalive), names, nil
	}
	n, ok := p.node(name)
	if !ok {
		return nil, nil, errors.New("no such node in the config")
	}
	nb := applyNode(p.cfg, n, p.cfg.PSK)
	if err := nb.Cfg.Validate(); err != nil {
		return nil, nil, err
	}
	a := p.known[nb.Addr]
	if a == nil {
		if a, err = serverAddr(nb.Addr); err != nil {
			return nil, nil, err
		}
	}
	if err := pin(a); err != nil {
		return nil, nil, err
	}
	if err := wireOutside(nb.Cfg.Control, a, p.devName); err != nil {
		return nil, nil, err
	}
	nb = p.shaped(n, pin)
	log.Printf("yamabiko: reaching node %q via %s (transport=%s obfs=%v)", name, a, n.Transport, nb.Cfg.Obfs)
	return nodeClient(nb, a, port, p.keepalive), nil, nil
}

// goByDoc has the clients be those of d, which comes to pre.
func (l *liveClient) goByDoc(d *conf.Doc, pre *prepared) error {
	p := *l.parts.Load()
	run := p.cfg
	p.doc, p.cfg, p.nodes, p.haveNode, p.active = d, pre.cfg, pre.nodes, pre.haveNode, pre.active
	p.exitNames, p.addrs, p.keepalive = pre.exitNames, pre.addrs, d.Dur("keepalive", defaultKeepalive)
	p.cfg.Router, p.cfg.Servers, p.cfg.Control = run.Router, run.Servers, run.Control
	if err := l.goBy(p); err != nil {
		return err
	}
	go func() { // what is new is outside the tunnel from now on, as what there was at the start is
		for _, a := range nodeAddrs(l.ctx, p.nodes, p.devName) {
			if err := l.pin(a); err != nil && l.ctx.Err() == nil {
				log.Printf("yamabiko: %v is not kept outside the tunnel: %v", a, err)
			}
		}
	}()
	return nil
}

// defaultKeepalive is how often a session that says nothing is kept alive, if no other time is set.
const defaultKeepalive = 15 * time.Second

// lookupServer finds the addresses of a server's name: beside the tunnel, where yamabiko has an
// adapter up. The system asks through that by then, and the server may be the one that is to carry it.
func lookupServer(ctx context.Context, host string) ([]netip.Addr, error) {
	if n := theNode.Load(); n != nil {
		if a, err := n.lookup(ctx, host); err == nil {
			return a, nil
		}
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// serverAddr is the address of a server, as host:port.
func serverAddr(server string) (*net.UDPAddr, error) {
	host, port, err := net.SplitHostPort(server)
	if _, literal := netip.ParseAddr(host); err != nil || literal == nil || host == "" {
		return net.ResolveUDPAddr("udp", server)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ips, err := lookupServer(ctx, host)
	if err != nil {
		return nil, err
	}
	return net.ResolveUDPAddr("udp", net.JoinHostPort(first4(ips).String(), port))
}

// first4 is the first IPv4 address of ips, or the first.
func first4(ips []netip.Addr) netip.Addr {
	if i := slices.IndexFunc(ips, func(a netip.Addr) bool { return a.Unmap().Is4() }); i >= 0 {
		return ips[i].Unmap()
	}
	return ips[0]
}

// links is the names by the addresses that their links go to.
func (p *movingParts) links(ctx context.Context) map[netip.AddrPort][]string {
	if p.haveNode {
		return linksOf(p.nodes, resolveNodes(ctx, p.nodes))
	}
	at := map[netip.AddrPort][]string{}
	for i, a := range p.addrs {
		to := netip.AddrPortFrom(a.AddrPort().Addr().Unmap(), uint16(a.Port))
		at[to] = append(at[to], p.exitNames[i])
	}
	return at
}

// linksOf is the nodes by the addresses their links go to, their servers resolved. A link by way
// of relays goes to the first of those, and says nothing of where its server is.
func linksOf(nodes []subscribe.Node, servers map[string]*net.UDPAddr) map[netip.AddrPort][]string {
	at := map[netip.AddrPort][]string{}
	for _, n := range nodes {
		a := servers[n.Server]
		if a == nil || n.Via != "" {
			continue
		}
		for _, w := range append(n.Ways(), a.AddrPort()) {
			to := netip.AddrPortFrom(w.Addr().Unmap(), cmp.Or(w.Port(), uint16(a.Port)))
			at[to] = append(at[to], n.Name)
		}
	}
	return at
}

// nodeClient is the client for a node at a resolved address.
func nodeClient(nb nodeBuild, a *net.UDPAddr, port *tunPort, keepalive time.Duration) relay.Transport {
	if w := relay.ObfsWarning(nb.Cfg.Obfs || nb.Cfg.Look != "", a.String()); w != "" {
		log.Printf("yamabiko: %s", w)
	}
	if w := relay.PrefixWarning(nb.Cfg.Transport, nb.Cfg.Obfs, nb.Cfg.ObfsPrefix, nb.Cfg.Look, a.String()); w != "" {
		log.Printf("yamabiko: %s", w)
	}
	if nb.Via != nil {
		// The node's wire settings are for the hop to the first relay.
		hop, inner := nb.Cfg, nb.Cfg
		hop.PSK = nb.Via
		inner.MaxWire, _ = relay.CarriedSizes(nb.Cfg.MostUp())
		return relay.NewCarriedClientVia(port, []*net.UDPAddr{a}, hop, inner, keepalive)
	}
	return relay.NewPacketClient(port, []*net.UDPAddr{a}, nb.Cfg, keepalive)
}

// resolveNodes resolves the nodes' servers, in three seconds at most: those
// that do not resolve now are kept outside the tunnel by a single-address
// route if the run moves to them.
func resolveNodes(ctx context.Context, nodes []subscribe.Node) map[string]*net.UDPAddr {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var mu sync.Mutex
	out := map[string]*net.UDPAddr{}
	var wg sync.WaitGroup
	for _, n := range nodes {
		wg.Add(1)
		go func(server string) {
			defer wg.Done()
			host, port, err := net.SplitHostPort(server)
			if err != nil {
				return
			}
			ips, err := []netip.Addr(nil), error(nil)
			if ip, literal := netip.ParseAddr(host); literal == nil {
				ips = append(ips, ip)
			} else if ips, err = lookupServer(ctx, host); err != nil || len(ips) == 0 {
				return
			}
			a, err := net.ResolveUDPAddr("udp", net.JoinHostPort(first4(ips).String(), port))
			if err != nil {
				return
			}
			mu.Lock()
			out[server] = a
			mu.Unlock()
		}(n.Server)
	}
	wg.Wait()
	return out
}

var ipv6WayOut = netcfg.IPv6WayOut // a test's

// nodeAddrs is the addresses of the nodes' servers that resolve now, and of the further
// ways to them (also= in a link): of IPv6 where this host has it by another interface than
// tunName. Elsewhere no route can be made to one, and one such node kept all from starting.
func nodeAddrs(ctx context.Context, nodes []subscribe.Node, tunName string) []*net.UDPAddr {
	out := slices.Collect(maps.Values(resolveNodes(ctx, nodes)))
	for _, n := range nodes {
		for _, w := range n.Ways() {
			out = append(out, net.UDPAddrFromAddrPort(w))
		}
	}
	if _, six := ipv6WayOut(tunName); !six {
		out = slices.DeleteFunc(out, func(a *net.UDPAddr) bool { return a.IP.To4() == nil })
	}
	return out
}
