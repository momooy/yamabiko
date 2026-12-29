// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	"github.com/AFK-in-RL/tsubasa/tun"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// The adapter mode where the adapter is the system's: a phone's VPN service owns it, hands the
// application every packet that goes into it and takes back the packets for it, and is told once
// which address, routes and resolvers it is to have. RunTunnel has the same tunnel, names,
// streams and lanes as the command, over a device that is only read and written, with no call
// that changes the system. And the phone is one of its owner's machines as any other is
// (meshnode.go), by what is in the directory "mesh" of the program's own.
//
// What differs for want of routes of its own:
//
//   - The system is asked to keep the direct networks outside the adapter
//     (TunnelSettings.Outside). A packet for one of them that arrives all the same is sent out
//     from here: a userspace stack ends the connection and opens it again on a socket of this
//     program's, which a VPN service keeps outside its own adapter.
//   - A single address that the names desk sends outside goes in the same manner. One it sends
//     into the tunnel can be honoured only where the packet arrives: where the system keeps its
//     network outside, the desk is told so, and it goes where its network goes.
//   - The probes of the names desk are asked from a stack of this program's inside the tunnel,
//     for its own sockets would go outside.

// TunnelSettings is what the system's adapter is to be given before packets
// flow.
type TunnelSettings struct {
	Address string   `json:"address"` // the adapter's IPv4 address
	Prefix  int      `json:"prefix"`  // the length of its network's prefix
	MTU     int      `json:"mtu"`
	DNS     []string `json:"dns"`     // resolvers the system is to ask, by way of the adapter; none leaves the system's as they are
	Outside []string `json:"outside"` // IPv4 networks to keep outside the adapter: the servers, and the direct networks unless route.split = "client"
	IPv6    bool     `json:"ipv6"`    // take IPv6 into the adapter as well, so that nothing goes beside the tunnel: refused there, or carried
	// Address6 and Prefix6 are the adapter's IPv6 address where IPv6 is
	// carried (route.ipv6 = "tunnel"); without them, what comes in is refused
	// and any address will do.
	Address6 string `json:"address6,omitempty"`
	Prefix6  int    `json:"prefix6,omitempty"`
	// Inside, if there is any, is all that is to come into the adapter, the other machines of
	// this one's owner and what is behind them: there is no exit for the rest, and the system
	// is to leave that as it has it. DNS is then to be asked for what ends in one of Names,
	// and nothing else.
	Inside []string `json:"inside,omitempty"`
	Names  []string `json:"names,omitempty"`
}

// given is what the system's adapter is to be given, as that changes.
type given struct {
	mu     sync.Mutex
	all    TunnelSettings // with an exit
	alone  TunnelSettings // without, but for the networks
	nets   []netip.Prefix // of the other machines
	exit   bool
	last   TunnelSettings
	change func(TunnelSettings) // nil until it has been given something
}

func (g *given) now() TunnelSettings {
	if g.exit {
		return g.all
	}
	s := g.alone
	s.Inside = slices.Clone(s.Inside)
	for _, p := range g.nets {
		s.Inside = append(s.Inside, p.String())
	}
	return s
}

// set has do change it, and the system be told if that makes a difference.
func (g *given) set(do func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	do()
	if s := g.now(); g.change != nil && !reflect.DeepEqual(s, g.last) {
		g.last = s
		g.change(s)
	}
}

// begin has first told what the system is given to begin with, and change of each that comes
// after that, which may be nil.
func (g *given) begin(first, change func(TunnelSettings)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.last, g.change = g.now(), change; change == nil {
		g.change = func(TunnelSettings) {}
	}
	first(g.last)
}

// TunnelOptions is what the program that holds the adapter says of itself.
type TunnelOptions struct {
	// StateDir is a directory of the program's own where what the names
	// desk's probes found, and the copies of the lists named by address,
	// are kept between runs, and what this phone has of its owner's network.
	// Empty keeps nothing, and fetches no list.
	StateDir string
	// Changed is called when the system's adapter is to be given something else than
	// before: an exit was chosen where there was none, or none in its place, or without one
	// the machines of the network are others.
	Changed func(TunnelSettings)
}

// Tunnel is a running tunnel, as RunTunnel's ready is given it.
type Tunnel struct {
	ctx     context.Context // ends with the tunnel, and what waits on Control with it
	control http.Handler
}

// Control asks the control plane as a local program would over HTTP -- GET
// /status, POST /switch?exit=NAME, POST /switch?exit=NAME&lane=LANE, GET
// /names, GET /logs -- without a port being open: it returns the status code
// and the answer's body. A run in a phone's VPN service is asked this way by
// its application; a port on the loopback would answer every application on
// the phone.
func (t *Tunnel) Control(method, target string, body []byte) (status int, answer []byte) {
	req, err := http.NewRequestWithContext(t.ctx, method, "http://127.0.0.1"+target, bytes.NewReader(body))
	if err != nil {
		return http.StatusBadRequest, []byte(err.Error())
	}
	req.RemoteAddr = "127.0.0.1:0"
	w := &answerWriter{header: http.Header{}, status: http.StatusOK}
	t.control.ServeHTTP(w, req)
	return w.status, w.body.Bytes()
}

// runsElsewhere stands for the yamabiko that goes by a configuration, where that runs in another
// process or not at all.
type runsElsewhere struct{ relay.Transport }

// Settings is what a control plane says of the configuration in the file at path, and what it changes
// in it -- /config, /subscription, /nodes, /switch, and /qr -- for the program that keeps the file while
// what goes by it runs in another process, or not at all: a phone's application, whose VPN service is
// handed what has changed (POST /take, of Tunnel.Control).
func Settings(path string) *Tunnel {
	all := newControl(runsElsewhere{}, nil, path, nil, nil, nil)
	return &Tunnel{ctx: context.Background(), control: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config", "/config/fields", "/subscription", "/nodes", "/switch", "/qr":
			all.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})}
}

type answerWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *answerWriter) Header() http.Header         { return w.header }
func (w *answerWriter) WriteHeader(code int)        { w.status = code }
func (w *answerWriter) Write(p []byte) (int, error) { return w.body.Write(p) }

// Ways route.split may be set.
const (
	splitSystem = "system" // the system keeps the direct networks outside the adapter (the default)
	splitClient = "client" // every packet comes in, and the client sends the direct ones out itself
)

// exitGrace is how long the tunnel waits for its first session before it is up
// without. Applications send into it from then on, and what they send meanwhile is
// lost: most sessions are there in a fraction of that.
var exitGrace = 3 * time.Second

func parseRouteSplit(raw string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "", splitSystem:
		return splitSystem, nil
	case splitClient:
		return splitClient, nil
	default:
		return "", fmt.Errorf("route.split must be %q or %q, got %q", splitSystem, splitClient, raw)
	}
}

// prepareForSystem is prepare where the adapter is the system's, with which some things cannot be had.
func prepareForSystem(doc *conf.Doc) (*prepared, error) {
	switch {
	case proxyListen(doc) != "":
		return nil, errors.New("the configuration sets socks-listen: that is the proxy mode, which has no adapter")
	case doc.Bool("gateway.enabled", false):
		return nil, errors.New("gateway.enabled needs an adapter of yamabiko's own")
	case doc.Bool("apps.enabled", false):
		return nil, errors.New("rules by application ([apps]) need a system that says whose a connection is: not where the adapter is the system's")
	}
	pre, err := prepare(doc, false)
	if err != nil {
		return nil, err
	}
	if pre.tp != yamabikoTransportUDP {
		return nil, fmt.Errorf("transport = %q is not available where the adapter is the system's: udp", pre.tp)
	}
	overUDP(pre.nodes)
	if _, err := parseRouteSplit(doc.Str("route.split", "")); err != nil {
		return nil, err
	}
	_, err = directNets(doc)
	return pre, err
}

// overUDP has the nodes be spoken with over UDP where nothing can be sent under TCP headers: a server that
// takes those takes UDP beside.
func overUDP(nodes []subscribe.Node) {
	for i := range nodes {
		if n := &nodes[i]; n.Transport == yamabikoTransportFakeTCP || n.Transport == yamabikoTransportFakeTCPAuto {
			if n.Transport = yamabikoTransportUDP; n.Look != "" {
				n.Look = "quic"
			}
		}
	}
}

// directNets is the networks that are reached outside an adapter of the system's: the built-in list, the
// config's own, and the address rules that say direct. Rules that name a lane are the lanes'.
func directNets(doc *conf.Doc) ([]string, error) {
	direct := append(domesticCIDRs(doc), doc.Strs("route.direct")...)
	lanes, _ := lanesFromDoc(doc) // validated by prepare
	addrRules, _ := splitRules(doc.Strs("route.rules"))
	_, addrRules, _ = splitLaneRules(addrRules, lanes)
	for _, line := range addrRules {
		parts := strings.SplitN(line, ",", 3)
		if len(parts) != 3 || !strings.EqualFold(strings.TrimSpace(parts[2]), "direct") {
			return nil, fmt.Errorf("route rule %q: where the adapter is the system's an address rule says direct or names a lane", line)
		}
		direct = append(direct, strings.TrimSpace(parts[1]))
	}
	return direct, nil
}

// RunTunnel runs the adapter mode of a configuration given as text over dev,
// an adapter the system owns: what goes into the adapter is read from dev and
// what is for it is written to dev. It opens no adapter and changes no route
// and no resolver; ready is called once the tunnel is up, with what the
// system's adapter must be given and with the tunnel to ask about itself.
//
// It is up once it has a session, or after exitGrace without one: the exit is
// reached for as long as it takes, the tunnel says meanwhile which it waits
// for, and another can be chosen (Tunnel.Control). With no exit (exits = []) it is up
// at once, for the other machines of the network.
//
// It returns when ctx is done (nil) or when the tunnel cannot start or go on
// (the reason). Messages go to the standard logger.
//
// The configuration is the command's for the adapter mode, with these limits:
// no socks-listen, no gateway, no rules by application ([apps], and address
// rules that say smart or proxy); the transports are udp and tcp; control and
// metrics are not listened on (Tunnel.Control answers instead); and the
// password comes from the text.
func RunTunnel(ctx context.Context, config []byte, dev relay.PacketIO, opt TunnelOptions, ready func(TunnelSettings, *Tunnel)) error {
	doc, err := conf.Parse(config)
	if err != nil {
		return err
	}
	pre, err := prepareForSystem(doc)
	if err != nil {
		return err
	}
	direct, _ := directNets(doc)
	split, _ := parseRouteSplit(doc.Str("route.split", ""))
	// The system keeps this program's own sockets outside its adapter: none is
	// bound to an interface, and none needs a route.
	cfg := pre.cfg
	cfg.Control, probeControl = nil, nil
	nodes, exitNames, addrs := pre.nodes, pre.exitNames, pre.addrs
	activeNode, haveNode := pre.activeNode, pre.haveNode

	tunPrefix, tun6 := tunAddrs(doc) // validated by prepare
	mtu := tunMTU(doc)

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	servers := slices.Clone(addrs)
	var known map[string]*net.UDPAddr
	if haveNode {
		known = resolveNodes(ctx, nodes)
		if known[activeNode.Server] == nil { // it takes longer, or there is a reason to give
			a, err := net.ResolveUDPAddr("udp", activeNode.Server)
			if err != nil {
				return fmt.Errorf("node %q address %q: %v", activeNode.Name, activeNode.Server, err)
			}
			known[activeNode.Server] = a
		}
		servers = slices.Collect(maps.Values(known))
	}

	// What a part of the run is set up by now, it is by the configurations handed on later as well.
	eff := newEffect(doc)
	at := newAddrSet(servers)
	view := newFlowsView(tunPrefix.Addr(), tun6.Addr())
	view.match = nobodys{}

	sys := newSystemDevice(dev, blockIPv6(doc), carryIPv6(doc))
	toApps := sys.toApps

	// Direct connections end in a stack here and are opened again outside.
	outside, err := netstack.New(uint32(mtu), bookedDialer{outsideDialer, view, netstack.Source, func(string) flows.Way { return flows.Way{} }}, toApps)
	if err != nil {
		return fmt.Errorf("direct engine: %v", err)
	}
	go outside.Run(ctx)
	defer outside.Close()
	dr := &directRouter{engine: outside, system: split == splitSystem, hosts: map[netip.Addr]bool{}}
	ofDirect := append([]string{"route_rules", "lanes"}, ofRoutes...)
	if err := eff.begin(dr.goBy, ofDirect...); err != nil {
		return err
	}

	// TCP for the tunnel as streams, as with an adapter of yamabiko's own.
	streams := newStreamRouter(nil, false, false)
	if err := eff.begin(streams.goBy, ofStreams...); err != nil {
		return err
	}
	streams.toApps = toApps
	streams.own = tunPrefix.Masked()
	if tun6.IsValid() {
		streams.own6 = tun6.Masked()
	}

	// The names desk, its probes asked from a stack of this program's inside
	// the tunnel.
	var desk *names.Desk
	waitDesk := func() {}
	var cache *namesCache
	// Lists are found, and the copies of those named by address kept, in the
	// state directory: here no config file has a folder to be beside.
	if opt.StateDir != "" {
		eff.beside = filepath.Join(opt.StateDir, "yamabiko.toml")
	}
	var inside *netstack.Originator // asks from inside the tunnel: the desk's probes, and the lists
	deskOf := func(d *conf.Doc, rules *names.Rules) (p deskParts, err error) {
		nc, err := parseNamesConfig(d)
		if err != nil {
			return p, err
		}
		direct, err := directNets(d)
		if err != nil {
			return p, err
		}
		if nc.SystemDomestic {
			nc.Domestic = systemDomestic(0, "") // an adapter of the system's: its resolvers are not this program's to read
		}
		return deskParts{
			cfg: nc, rules: rules, direct: direct, refuse6: blockIPv6(d), carry6: carryIPv6(d),
			skip: append(resolverAddrs(nc.Domestic, nc.Probe), dnsOrNone(d)...), server: at.has,
			write: toApps, hosts: dr, logf: log.Printf,
			domesticDial: (&net.Dialer{}).DialContext,
			probeDial: func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := inside.DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				return sys.own(c), nil
			},
			byName: func(from netip.Addr, lane string, resolver netip.Addr) bool {
				return from == tunPrefix.Addr() && slices.Contains(dnsOrNone(d), resolver) && streams.takesNames(lane)
			},
			ask: streams.askFor,
		}, nil
	}
	if doc.Bool("names.enabled", true) {
		rules, err := nameRules(doc, eff.beside)
		if err != nil {
			return err
		}
		inside, err = netstack.NewOriginator(uint32(mtu), tunPrefix.Addr(), netip.Addr{}, sys.fromHere)
		if err != nil {
			return fmt.Errorf("names: %v", err)
		}
		go inside.Run(ctx)
		defer inside.Close()
		sys.toHere = inside.Inject
		p, err := deskOf(doc, rules)
		if err == nil {
			desk, err = newDesk(p)
		}
		if err != nil {
			return fmt.Errorf("names: %v", err)
		}
		view.desk = desk
		dr.listed = desk.Net
		streams.stand, streams.system = desk.Stand, outsideDialer
		streams.elsewhere = func(a netip.Addr) bool { return desk.Outside(a) || dr.outside(a) }
		if opt.StateDir != "" {
			cache = openNamesCache(desk, p.cfg, direct, startExits(doc, exitNames), filepath.Join(opt.StateDir, "names.cache"), filepath.Join(opt.StateDir, "names.key"))
		}
		waitDesk = runDesk(ctx, desk, nil, cache)
		log.Printf("yamabiko: names desk ON — %d rules, domestic %v, %s", rules.Len(), p.cfg.Domestic, p.cfg.probing())
	}
	defer func() { stop(); waitDesk() }()
	eff.has(func(d *conf.Doc) error {
		if desk == nil {
			return nil
		}
		p, err := deskOf(d, nil)
		if err != nil {
			return err
		}
		opt, err := deskOptions(p)
		if err != nil {
			return err
		}
		cache.of(cacheFingerprint(p.cfg, p.direct))
		desk.GoBy(opt)
		return nil
	}, append([]string{"route_rules", "lanes"}, ofDesk...)...)

	node := newMeshNode(ctx, doc, "", "", relay.Adapter{Addr: tunPrefix.Addr(), MTU: mtu, Write: toApps}, cfg)
	var adapter given
	node.ofSystem(opt.StateDir, func(nets []netip.Prefix) { adapter.set(func() { adapter.nets = nets }) })
	eff.has(node.goBy, ofMesh...)
	sys.routers = append(sys.routers, node, linkOnly{tunPrefix})
	streamEngine, err := netstack.New(uint32(mtu), bookedDialer{streams, view, netstack.Source, streams.wayTo}, toApps)
	if err != nil {
		return fmt.Errorf("stream engine: %v", err)
	}
	streams.engine = streamEngine
	go streamEngine.Run(ctx)
	defer streamEngine.Close()

	// The desk reads a question first; what is direct leaves next; the streams
	// take what both leave for the tunnel.
	if desk != nil {
		sys.routers = append(sys.routers, desk)
	}
	streams.before = append(sys.routers, dr)
	sys.routers = append(streams.before, streams)
	gate := new(onlyAnswers)
	if err := eff.begin(func(d *conf.Doc) error { gate.open.Store(d.Bool("let-in", false)); return nil }, "let_in"); err != nil {
		return err
	}
	sys.routers = append(sys.routers, gate)
	if desk != nil {
		sys.routers = append(sys.routers, desk.Packets(sys.toTunnel))
	}
	go sys.pump(ctx)

	mux := newTunMux(sys)
	muxEnded := make(chan error, 1)
	go func() { muxEnded <- mux.Run(ctx) }()

	active := pre.active
	live := newMovingTunnel(ctx, mux, movingParts{
		doc: doc, cfg: cfg, nodes: nodes, haveNode: haveNode, active: active,
		exitNames: exitNames, addrs: addrs, servers: at, keepalive: doc.Dur("keepalive", defaultKeepalive),
		systemAdapter: true, known: known,
	})
	live.view, live.effect = view, eff
	eff.has(func(d *conf.Doc) error {
		pre, err := prepareForSystem(d)
		if err != nil {
			return err
		}
		if err := live.goByDoc(d, pre); err != nil {
			return err
		}
		node.speaks(pre.cfg)
		return nil
	}, append(served, spoken...)...)
	eff.has(func(*conf.Doc) error { return nil }, ofRules...)
	defer eff.end()
	defer func() { // an exit is told that this client goes, and the system may end the program as soon as this returns
		stop()
		waitWires(live.transports()...)
	}()
	cache.from(live.exits)
	streams.setOpener(live)
	apps := new(appsRouter) // no program is told from another here
	apps.direct.Store(outside)
	control := newControl(live, live.names(), "", apps, desk, stop)
	node.keeper = keeps(control)
	node.start()
	defer node.stop()
	live.goOutBy(node)
	lanes, routing, _ := laneRoutingOf(doc, desk) // validated by prepare
	if desk != nil {
		live.moved = func(string) { desk.DropAnswers() }
	}
	live.setLanes(lanes, routing)
	mux.Place(live.place)
	for _, name := range laneNames(lanes) {
		log.Printf("yamabiko: lane %q is set to %q", name, lanes[name])
	}

	if desk != nil && eff.beside != "" {
		// A program's own sockets do not go by an adapter of the system's, so
		// the lists are asked for from inside the tunnel: their host's name of
		// a resolver there, the connection as a stream where the exit takes
		// them and as packets where it does not.
		nc, _ := parseNamesConfig(doc)
		if resolver := insideResolver(dnsOrNone(doc), nc.Probe); resolver.IsValid() {
			dial := insideDial(inside, sys.own, live, resolver)
			go keepLists(ctx, listKeeper{cfgPath: eff.beside, now: eff.now, desk: desk,
				client: &http.Client{Transport: &http.Transport{DialContext: dial, TLSClientConfig: listsTLS}}})
		} else {
			log.Print("yamabiko: names: lists named by address are not fetched: there is no resolver through the tunnel to ask for their hosts (dns is empty, and every probe resolver is one over HTTPS)")
		}
	}

	settings := TunnelSettings{Address: tunPrefix.Addr().String(), Prefix: tunPrefix.Bits(), MTU: mtu}
	if err := eff.begin(func(d *conf.Doc) error {
		all, alone := settings, settings
		all.DNS, all.Outside, all.IPv6 = []string{}, []string{}, blockIPv6(doc) || carryIPv6(doc)
		if tun6.IsValid() {
			all.Address6, all.Prefix6 = tun6.Addr().String(), tun6.Bits()
		}
		for _, a := range dnsOrNone(d) {
			all.DNS = append(all.DNS, a.String())
		}
		for _, a := range servers {
			if ip, ok := netip.AddrFromSlice(a.IP.To4()); ok {
				all.Outside = append(all.Outside, netip.PrefixFrom(ip, 32).String())
			}
		}
		if split == splitSystem {
			direct, _ := directNets(d)
			all.Outside = append(all.Outside, direct...)
		}
		alone.DNS, alone.Outside, alone.Inside = []string{}, []string{}, []string{tunPrefix.Masked().String()}
		if node.asked.IsValid() && desk != nil {
			alone.DNS, alone.Names = []string{node.asked.String()}, []string{insideSuffix}
		}
		adapter.set(func() { adapter.all, adapter.alone = all, alone })
		return nil
	}, ofDirect...); err != nil {
		return err
	}
	adapter.set(func() { adapter.exit = active != "" })
	up := make(chan struct{})
	go func() {
		for first := true; ; first = false {
			if _, err := live.await(); err != nil {
				return
			}
			if first {
				close(up)
			}
			adapter.set(func() { adapter.exit = true })
			if live.left(ctx) != nil {
				return
			}
			adapter.set(func() { adapter.exit = false })
		}
	}()
	if active == "" {
		log.Printf("yamabiko: the system's adapter: %s/%d mtu %d, for the other machines of the network and nothing else until an exit is chosen",
			settings.Address, settings.Prefix, settings.MTU)
	} else {
		select {
		case <-up:
		case <-time.After(exitGrace):
			name, _, _ := live.Waiting()
			log.Printf("yamabiko: %q has not answered yet: the tunnel is up, and nothing goes through it until an exit does", name)
		case <-ctx.Done():
			return nil
		}
		log.Printf("yamabiko: the system's adapter: %s/%d mtu %d, %d networks to keep outside (route.split = %q), resolvers %v",
			settings.Address, settings.Prefix, settings.MTU, len(direct), split, dnsOrNone(doc))
	}
	adapter.begin(func(s TunnelSettings) {
		if ready != nil {
			ready(s, &Tunnel{ctx: ctx, control: control})
		}
	}, opt.Changed)

	select {
	case <-ctx.Done():
		return nil
	case err := <-muxEnded:
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("the system's adapter: %v", err)
	}
}

// systemDevice is the system's adapter as the tunnel's clients read and write
// it: what the applications send, after the routers have had it, and beside
// it what this program asks from inside the tunnel itself.
type systemDevice struct {
	dev     relay.PacketIO
	routers relay.Routers
	refuse6 bool
	carry6  bool
	v6      tun.Refuser6

	fromApps chan []byte // read from the adapter, for the tunnel
	inside   chan []byte // sent from a stack of this program's, for the tunnel
	failed   chan error
	wake     chan struct{} // WakeRead: a read that waits returns now

	wmu    sync.Mutex
	toHere func(pkt []byte) // gives that stack a packet from the tunnel
	ports  sync.Map         // the ports its sockets send from: protocol<<16 | port
}

func newSystemDevice(dev relay.PacketIO, refuse6, carry6 bool) *systemDevice {
	return &systemDevice{dev: dev, refuse6: refuse6, carry6: carry6, fromApps: make(chan []byte, 512), inside: make(chan []byte, 64), failed: make(chan error, 1), wake: make(chan struct{}, 1)}
}

// pump reads the adapter until ctx ends or the adapter fails. IPv6 is
// carried, refused or dropped, as the config says.
func (d *systemDevice) pump(ctx context.Context) {
	defer relay.WakeAtEnd(ctx, d.dev)()
	for ctx.Err() == nil {
		pkt, err := d.dev.ReadPacket()
		if err != nil {
			if errors.Is(err, relay.ErrNoPacket) {
				continue
			}
			select {
			case d.failed <- err:
			default:
			}
			return
		}
		if len(pkt) == 0 {
			continue
		}
		if pkt[0]>>4 == 6 && !d.carry6 {
			if d.refuse6 {
				if reply := d.v6.Refuse(pkt, time.Now()); reply != nil {
					_ = d.toApps(reply)
				}
			}
			continue
		}
		if d.routers.RouteOutbound(pkt) {
			d.toTunnel(pkt)
		}
	}
}

// toTunnel has a packet that the routers have let go sent through the tunnel.
func (d *systemDevice) toTunnel(pkt []byte) {
	select {
	case d.fromApps <- append([]byte(nil), pkt...):
	default: // the tunnel is not keeping up: dropped, as a full queue would
	}
}

// fromHere takes a packet a stack of this program's sends into the tunnel.
func (d *systemDevice) fromHere(pkt []byte) error {
	select {
	case d.inside <- append([]byte(nil), pkt...):
	default:
	}
	return nil
}

// own notes the port of a socket opened inside the tunnel from here, so that
// its answers come back to here and not to the applications.
func (d *systemDevice) own(c net.Conn) net.Conn {
	var key int
	switch a := c.LocalAddr().(type) {
	case *net.UDPAddr:
		key = 17<<16 | a.Port
	case *net.TCPAddr:
		key = 6<<16 | a.Port
	default:
		return c
	}
	d.ports.Store(key, struct{}{})
	owned := &ownedConn{Conn: c, release: func() { d.ports.Delete(key) }}
	if pc, ok := c.(net.PacketConn); ok {
		// Still a socket of datagrams to whoever is handed it: Go's resolver
		// frames its questions as for a stream on one that is not.
		return &ownedPacketConn{ownedConn: owned, pc: pc}
	}
	return owned
}

type ownedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *ownedConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}

type ownedPacketConn struct {
	*ownedConn
	pc net.PacketConn
}

func (c *ownedPacketConn) ReadFrom(b []byte) (int, net.Addr, error)  { return c.pc.ReadFrom(b) }
func (c *ownedPacketConn) WriteTo(b []byte, a net.Addr) (int, error) { return c.pc.WriteTo(b, a) }

func (d *systemDevice) ReadPacket() ([]byte, error) {
	select {
	case p := <-d.inside:
		return p, nil
	case p := <-d.fromApps:
		return p, nil
	default:
	}
	select {
	case p := <-d.inside:
		return p, nil
	case p := <-d.fromApps:
		return p, nil
	case err := <-d.failed:
		return nil, err
	case <-d.wake:
		return nil, relay.ErrNoPacket
	}
}

// WakeRead ends the wait of a ReadPacket under way, or of the next
// (relay.ReadWaker).
func (d *systemDevice) WakeRead() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// WritePacket takes a packet from the tunnel: for the stack of this program's
// when it answers one of its sockets, else for the applications, after the
// routers.
func (d *systemDevice) WritePacket(pkt []byte) error {
	if d.toHere != nil && d.forHere(pkt) {
		d.toHere(pkt)
		return nil
	}
	if !d.routers.RouteInbound(pkt) {
		return nil
	}
	return d.toApps(pkt)
}

// forHere reports whether pkt is a UDP datagram or a TCP segment to a port a
// socket of this program's sends from.
func (d *systemDevice) forHere(pkt []byte) bool {
	if len(pkt) < 20 || pkt[0]>>4 != 4 || pkt[9] != 17 && pkt[9] != 6 {
		return false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl+4 {
		return false
	}
	_, ok := d.ports.Load(int(pkt[9])<<16 | int(pkt[ihl+2])<<8 | int(pkt[ihl+3]))
	return ok
}

// insideResolver is the resolver asked, through the tunnel, for the hosts of
// the lists: the adapter's first, or the first probe's that is asked over
// UDP; none where there is neither.
func insideResolver(dns []netip.Addr, probe []names.Server) netip.AddrPort {
	if len(dns) > 0 {
		return netip.AddrPortFrom(dns[0], 53)
	}
	if i := slices.IndexFunc(probe, func(s names.Server) bool { return s.URL == "" }); i >= 0 {
		return probe[i].Addr
	}
	return netip.AddrPort{}
}

// outsideDialer opens what a tunnel sends out from here. A variable for the
// tests, whose site is on this host's loopback.
var outsideDialer netstack.Dialer = &net.Dialer{Timeout: 15 * time.Second}

// listsTLS is what the keeper of the lists trusts, where the adapter is the
// system's; nil is what the system trusts. Tests set it.
var listsTLS *tls.Config

// insideDial opens connections from inside the tunnel for a program that asks
// by name: the name is asked of resolver through the tunnel, and the
// connection goes as a stream where the exit takes them, as packets from the
// stack inside where it does not. own marks a socket of that stack's so that
// its answers come back to it.
func insideDial(inside *netstack.Originator, own func(net.Conn) net.Conn, streams streamOpener, resolver netip.AddrPort) func(context.Context, string, string) (net.Conn, error) {
	packets := dialFunc(func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := inside.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return own(c), nil
	})
	names := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return packets(ctx, network, resolver.String())
	}}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if _, err := netip.ParseAddr(host); err != nil {
			ips, err := names.LookupNetIP(ctx, "ip4", host)
			if err != nil {
				return nil, err
			}
			host = ips[0].Unmap().String()
		}
		return streamDialer{streams: streams, fallback: packets}.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	}
}

// dialFunc is a func as a socks.Dialer.
type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

func (f dialFunc) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

// toApps writes a packet to the adapter, towards the applications: the
// tunnel, the desk and the stacks all do.
func (d *systemDevice) toApps(pkt []byte) error {
	d.wmu.Lock()
	defer d.wmu.Unlock()
	return d.dev.WritePacket(pkt)
}

func (d *systemDevice) Close() error { return nil } // the adapter is the system's to close

// directRouter sends out from here what is not for the tunnel, and holds the
// names desk's single addresses, which on a desktop are routes of the system:
// where the system's routes cannot be changed, the address a name is to go by
// is looked up here for each packet.
type directRouter struct {
	listed func(netip.Addr) (*names.Rule, int) // the rule of a list's network that holds an address; nil without the desk
	engine interface{ Inject(pkt []byte) }
	system bool // the system keeps the direct networks outside the adapter: their packets do not come here

	mu      sync.Mutex
	static  *names.Set          // the direct networks
	through []netip.Addr        // resolvers asked through the tunnel: they stay in it, whatever list's network holds one
	hosts   map[netip.Addr]bool // single addresses: true through the tunnel, false outside
}

// goBy has the direct networks be those of d.
func (r *directRouter) goBy(d *conf.Doc) error {
	direct, err := directNets(d)
	if err != nil {
		return err
	}
	set, err := names.NewSet(direct)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.static, r.through = set, throughResolvers(d)
	return nil
}

// Set is names.HostRouter: addr goes through the tunnel, or outside it.
func (r *directRouter) Set(addr netip.Addr, viaTunnel bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if viaTunnel && r.system && r.static.Contains(addr) {
		return fmt.Errorf("the system keeps the network of %v outside the adapter (route.split = %q sends everything in)", addr, splitClient)
	}
	r.hosts[addr] = viaTunnel
	return nil
}

// Clear is names.HostRouter.
func (r *directRouter) Clear(addr netip.Addr) error {
	r.mu.Lock()
	delete(r.hosts, addr)
	r.mu.Unlock()
	return nil
}

func (r *directRouter) outside(addr netip.Addr) bool {
	if names.StandIns.Contains(addr) {
		return false // it stands for a name, whatever a list says of its network
	}
	r.mu.Lock()
	via, single := r.hosts[addr]
	static, through := r.static, r.through
	r.mu.Unlock()
	if single {
		return !via
	}
	if r.listed != nil && !slices.Contains(through, addr) {
		// A list's network stands over the direct networks: those are the
		// wide ones, a country's, and a list's the exception written into them.
		if rule, _ := r.listed(addr); rule != nil {
			return rule.Verdict == names.Direct
		}
	}
	return static.Contains(addr)
}

func (r *directRouter) RouteOutbound(pkt []byte) bool {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return true
	}
	if !r.outside(netip.AddrFrom4([4]byte(pkt[16:20]))) {
		return true
	}
	r.engine.Inject(pkt) // TCP and UDP; anything else for an address outside is dropped
	return false
}

func (r *directRouter) RouteInbound([]byte) bool { return true }
