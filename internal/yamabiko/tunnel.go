// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/streamconn"
	"github.com/AFK-in-RL/tsubasa/tun"
	"github.com/AFK-in-RL/yamabiko/internal/names"
	"github.com/AFK-in-RL/yamabiko/internal/netstack"
)

// The adapter mode where the adapter is the system's.
//
// On a desktop yamabiko opens the adapter, and changes the system's routes and
// resolvers itself. A phone lets an application do neither: its VPN service
// owns the adapter, hands the application every packet that goes into it and
// takes back the packets for it, and is told once which address, routes and
// resolvers the adapter is to have. RunTunnel is the client for that: the same
// tunnel, names, streams and lanes as the command has with its own adapter,
// over a device that is only read and written, with no call that changes the
// system.
//
// What differs for want of routes of its own:
//
//   - What goes outside the tunnel. The system is asked to keep the direct
//     networks outside the adapter (TunnelSettings.Outside), and a packet for
//     one of them that arrives all the same -- the system did not take the
//     list, or route.split = "client" asked for none -- is sent out from here:
//     a userspace stack ends the connection and opens it again on a socket of
//     this program's, which a VPN service keeps outside its own adapter.
//   - A single address the names desk sends the other way than its network.
//     Towards the outside, it is sent out from here in the same manner.
//     Towards the tunnel, it can be honoured only where the packet arrives:
//     with the system keeping the network outside it does not, the desk is
//     told so, and the address goes where its network goes.
//   - The probes of the names desk are asked from a stack of this program's
//     inside the tunnel: its own sockets would go outside.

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
}

// TunnelOptions is what the program that holds the adapter says of itself.
type TunnelOptions struct {
	// StateDir is a directory of the program's own where what the names
	// desk's probes found, and the copies of the lists named by address,
	// are kept between runs. Empty keeps nothing, and fetches no list.
	StateDir string
	// Control, where the system does not by itself keep this program's own
	// sockets outside the adapter (Android: VpnService.protect), is called
	// for every socket the tunnel opens outside the adapter -- to the
	// server, for the checks of exits and nodes, for what goes direct, and
	// for the domestic resolvers -- before it connects. An error from it
	// fails that connection: a socket that cannot be kept outside must not
	// silently ride in the tunnel. Nil where the system keeps the program's
	// sockets outside on its own (iOS).
	Control func(network, address string, c syscall.RawConn) error
}

// Tunnel is a running tunnel, as RunTunnel's ready is given it.
type Tunnel struct {
	control http.Handler
}

// Control asks the control plane as a local program would over HTTP -- GET
// /status, POST /switch?exit=NAME, POST /switch?exit=NAME&lane=LANE, GET
// /names, GET /logs -- without a port being open: it returns the status code
// and the answer's body. A run in a phone's VPN service is asked this way by
// its application; a port on the loopback would answer every application on
// the phone.
func (t *Tunnel) Control(method, target string, body []byte) (status int, answer []byte) {
	req, err := http.NewRequest(method, "http://127.0.0.1"+target, bytes.NewReader(body))
	if err != nil {
		return http.StatusBadRequest, []byte(err.Error())
	}
	req.RemoteAddr = "127.0.0.1:0"
	w := &answerWriter{header: http.Header{}, status: http.StatusOK}
	t.control.ServeHTTP(w, req)
	return w.status, w.body.Bytes()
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

// RunTunnel runs the adapter mode of a configuration given as text over dev,
// an adapter the system owns: what goes into the adapter is read from dev and
// what is for it is written to dev. It opens no adapter and changes no route
// and no resolver; ready is called once the tunnel is up, with what the
// system's adapter must be given and with the tunnel to ask about itself.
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
	if strings.TrimSpace(doc.Str("socks-listen", "")) != "" {
		return errors.New("the configuration sets socks-listen: that is the proxy mode, which has no adapter")
	}
	if doc.Bool("gateway.enabled", false) {
		return errors.New("gateway.enabled needs an adapter of yamabiko's own")
	}
	if doc.Bool("apps.enabled", false) {
		return errors.New("rules by application ([apps]) need a system that says whose a connection is: not where the adapter is the system's")
	}
	pre, err := prepare(doc, false)
	if err != nil {
		return err
	}
	switch pre.tp {
	case yamabikoTransportUDP, yamabikoTransportTCP:
	default:
		return fmt.Errorf("transport = %q is not available where the adapter is the system's: udp or tcp", pre.tp)
	}
	split, err := parseRouteSplit(doc.Str("route.split", ""))
	if err != nil {
		return err
	}
	// The sockets this program opens outside the adapter -- to the server,
	// for the checks, for what goes direct -- go through opt.Control where
	// the system does not keep them outside on its own (Android's
	// VpnService.protect); where it does (iOS), Control is nil and none is
	// bound to an interface or needs a route.
	cfg := pre.cfg
	cfg.Control = opt.Control
	prevProbeControl := probeControl
	probeControl = opt.Control
	defer func() { probeControl = prevProbeControl }()
	nodes, exitNames, addrs := pre.nodes, pre.exitNames, pre.addrs
	activeNode, haveNode, activeNodeBuild := pre.activeNode, pre.haveNode, pre.activeNodeBuild
	activeNodeBuild.Cfg.Control = opt.Control

	tunPrefix, tun6 := tunAddrs(doc) // validated by prepare
	mtu := tunMTU(doc)

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	if haveNode {
		a, rerr := net.ResolveUDPAddr("udp", activeNodeBuild.Addr)
		if rerr != nil {
			return fmt.Errorf("node %q address %q: %v", activeNode.Name, activeNodeBuild.Addr, rerr)
		}
		addrs = []*net.UDPAddr{a}
	}
	servers := slices.Clone(addrs)
	if haveNode {
		servers = append(servers, resolveNodes(ctx, nodes, activeNode.Name)...)
	}

	// The direct networks: the built-in list, the config's own, and the
	// address rules that say direct. Rules that name a lane are the lanes'.
	direct := append(domesticCIDRs(doc), doc.Strs("route.direct")...)
	lanes, _ := lanesFromDoc(doc) // validated by prepare
	addrRules, _ := splitRules(doc.Strs("route.rules"))
	_, addrRules, _ = splitLaneRules(addrRules, lanes)
	for _, line := range addrRules {
		parts := strings.SplitN(line, ",", 3)
		if len(parts) != 3 || !strings.EqualFold(strings.TrimSpace(parts[2]), "direct") {
			return fmt.Errorf("route rule %q: where the adapter is the system's an address rule says direct or names a lane", line)
		}
		direct = append(direct, strings.TrimSpace(parts[1]))
	}
	directSet, err := names.NewSet(direct)
	if err != nil {
		return err
	}

	sys := newSystemDevice(dev, blockIPv6(doc), carryIPv6(doc))
	toApps := sys.toApps

	// Direct connections end in a stack here and are opened again outside.
	outside, err := netstack.New(uint32(mtu), outsideDialerFor(opt.Control), toApps)
	if err != nil {
		return fmt.Errorf("direct engine: %v", err)
	}
	go outside.Run(ctx)
	defer outside.Close()
	dr := &directRouter{static: directSet, engine: outside, hosts: map[netip.Addr]bool{}}
	if split == splitSystem {
		dr.kept = directSet // the system keeps these outside: an address among them cannot be brought in
	}

	// The names desk, its probes asked from a stack of this program's inside
	// the tunnel.
	var desk *names.Desk
	waitDesk := func() {}
	nc, err := parseNamesConfig(doc)
	if err != nil {
		return err
	}
	if nc.SystemDomestic {
		nc.Domestic = systemDomestic(0, "") // an adapter of the system's: its resolvers are not this program's to read
	}
	// Lists are found, and the copies of those named by address kept, in the
	// state directory: here no config file has a folder to be beside.
	listsBeside := ""
	if opt.StateDir != "" {
		listsBeside = filepath.Join(opt.StateDir, "yamabiko.toml")
	}
	var inside *netstack.Originator // asks from inside the tunnel: the desk's probes, and the lists
	if nc.Enabled {
		rules, err := nameRules(doc, listsBeside)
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
		skip := append(resolverAddrs(nc.Domestic, nc.Probe), dnsOrNone(doc)...)
		for _, a := range servers {
			if ip, ok := netip.AddrFromSlice(a.IP.To4()); ok {
				skip = append(skip, ip)
			}
		}
		desk, err = newDesk(deskParts{
			cfg: nc, rules: rules, direct: direct, skip: skip, refuse6: blockIPv6(doc), carry6: carryIPv6(doc),
			write: toApps, hosts: dr, logf: log.Printf,
			domesticDial: (&net.Dialer{Control: opt.Control}).DialContext,
			probeDial: func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := inside.DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				return sys.own(c), nil
			},
		})
		if err != nil {
			return fmt.Errorf("names: %v", err)
		}
		// A resolver asked through the tunnel stays in it, whatever list's
		// network holds its address.
		through := throughResolvers(doc)
		dr.listed = func(a netip.Addr) (*names.Rule, int) {
			if slices.Contains(through, a) {
				return nil, 0
			}
			return desk.Net(a)
		}
		var cache *namesCache
		if opt.StateDir != "" {
			cache = openNamesCache(desk, nc, direct, filepath.Join(opt.StateDir, "names.cache"), filepath.Join(opt.StateDir, "names.key"))
		}
		waitDesk = runDesk(ctx, desk, nil, cache)
		log.Printf("yamabiko: names desk ON — %d rules, domestic %v, %s", rules.Len(), nc.Domestic, nc.probing())
	}
	defer func() { stop(); waitDesk() }()

	// TCP for the tunnel as streams, as with an adapter of yamabiko's own.
	streams := newStreamRouter(nil, doc.Bool("streams.tcp", true), doc.Bool("streams.udp", false))
	streams.own = tunPrefix.Masked()
	if tun6.IsValid() {
		streams.own6 = tun6.Masked()
		sys.routers = append(sys.routers, linkOnly6{})
	}
	streamEngine, err := netstack.New(uint32(mtu), streams, toApps)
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
	sys.routers = append(sys.routers, dr, streams)
	go sys.pump(ctx)

	mux := newTunMux(sys)
	port := mux.Port()
	mux.Activate(port)
	muxEnded := make(chan error, 1)
	go func() { muxEnded <- mux.Run(ctx) }()

	clientCtx, stopFirst := context.WithCancel(ctx)
	keepalive := doc.Dur("keepalive", 15*time.Second)
	insecure := doc.Bool("tcp-insecure", false)
	var client relay.Transport
	switch {
	case haveNode:
		client = nodeClient(activeNodeBuild, addrs[0], port, insecure, keepalive)
		exitNames = []string{activeNode.Name}
		log.Printf("yamabiko: node %q via %s (tcp=%v obfs=%v)", activeNode.Name, activeNodeBuild.Addr, activeNodeBuild.UseTCP, activeNodeBuild.Cfg.Obfs)
	case pre.tp == yamabikoTransportTCP:
		var tlsConf *tls.Config
		if sni := strings.TrimSpace(doc.Str("tcp-sni", "")); sni != "" {
			tlsConf = streamconn.ClientTLSConfig(sni, insecure)
		}
		client = relay.NewStreamPacketClient(port, relay.StreamDialerControl(addrs[0].String(), tlsConf, cfg.Control), cfg)
	default:
		client = relay.NewPacketClient(port, addrs, cfg, keepalive)
	}
	if err := client.Start(clientCtx); err != nil {
		stopFirst()
		return err
	}
	live := newMovingTunnel(ctx, mux, client, port, stopFirst, movingParts{
		doc: doc, cfg: cfg, nodes: nodes, haveNode: haveNode, active: exitNames[0],
		exitNames: exitNames, addrs: addrs, pinned: servers, keepalive: keepalive,
		hosts: func() *netcfg.HostRoutes { return nil }, systemAdapter: true,
	})
	streams.setOpener(live)
	if len(lanes) > 0 || desk != nil { // without lanes, a list may still name networks to refuse
		_, routing, _ := laneRoutingOf(doc, desk) // validated by prepare
		if desk != nil {
			live.moved = func(string) { desk.DropAnswers() }
		}
		live.setLanes(lanes, routing)
		mux.Place(live.place)
		for _, name := range laneNames(lanes) {
			log.Printf("yamabiko: lane %q is set to %q", name, lanes[name])
		}
	}

	if desk != nil && listsBeside != "" {
		// A program's own sockets do not go by an adapter of the system's, so
		// the lists are asked for from inside the tunnel: their host's name of
		// a resolver there, the connection as a stream where the exit takes
		// them and as packets where it does not.
		if resolver := insideResolver(dnsOrNone(doc), nc.Probe); resolver.IsValid() {
			dial := insideDial(inside, sys.own, live, resolver)
			go keepLists(ctx, listKeeper{cfgPath: listsBeside, doc: doc, desk: desk,
				client: &http.Client{Transport: &http.Transport{DialContext: dial, TLSClientConfig: listsTLS}}})
		} else {
			log.Print("yamabiko: names: lists named by address are not fetched: there is no resolver through the tunnel to ask for their hosts (dns is empty, and every probe resolver is one over HTTPS)")
		}
	}

	settings := TunnelSettings{
		Address: tunPrefix.Addr().String(), Prefix: tunPrefix.Bits(), MTU: mtu,
		DNS: []string{}, Outside: []string{}, IPv6: blockIPv6(doc) || carryIPv6(doc),
	}
	if tun6.IsValid() {
		settings.Address6, settings.Prefix6 = tun6.Addr().String(), tun6.Bits()
	}
	for _, a := range dnsOrNone(doc) {
		settings.DNS = append(settings.DNS, a.String())
	}
	for _, a := range servers {
		if ip, ok := netip.AddrFromSlice(a.IP.To4()); ok {
			settings.Outside = append(settings.Outside, netip.PrefixFrom(ip, 32).String())
		}
	}
	if split == splitSystem {
		settings.Outside = append(settings.Outside, direct...)
	}
	log.Printf("yamabiko: the system's adapter: %s/%d mtu %d, %d networks to keep outside (route.split = %q), resolvers %v",
		settings.Address, settings.Prefix, settings.MTU, len(settings.Outside), split, settings.DNS)
	if ready != nil {
		ready(settings, &Tunnel{control: newControl(live, live.names, "", nil, outside, desk, stop)})
	}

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
	wait     *time.Timer

	wmu    sync.Mutex
	toHere func(pkt []byte) // gives that stack a packet from the tunnel
	ports  sync.Map         // the ports its sockets send from: protocol<<16 | port
}

func newSystemDevice(dev relay.PacketIO, refuse6, carry6 bool) *systemDevice {
	t := time.NewTimer(time.Hour)
	t.Stop()
	return &systemDevice{dev: dev, refuse6: refuse6, carry6: carry6, fromApps: make(chan []byte, 512), inside: make(chan []byte, 64), failed: make(chan error, 1), wait: t}
}

// pump reads the adapter until ctx ends or the adapter fails. IPv6 is
// carried, refused or dropped, as the config says.
func (d *systemDevice) pump(ctx context.Context) {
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
		if !d.routers.RouteOutbound(pkt) {
			continue
		}
		select {
		case d.fromApps <- append([]byte(nil), pkt...):
		default: // the tunnel is not keeping up: dropped, as a full queue would
		}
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
	d.wait.Reset(time.Second)
	defer func() {
		if !d.wait.Stop() {
			select {
			case <-d.wait.C:
			default:
			}
		}
	}()
	select {
	case p := <-d.inside:
		return p, nil
	case p := <-d.fromApps:
		return p, nil
	case err := <-d.failed:
		return nil, err
	case <-d.wait.C:
		return nil, relay.ErrNoPacket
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

// outsideDialerFor is the dialer a tunnel sends direct connections out with:
// its own, carrying control, where the system needs each socket kept outside
// the adapter by hand; the shared one where it does not.
func outsideDialerFor(control func(network, address string, c syscall.RawConn) error) netstack.Dialer {
	if control == nil {
		return outsideDialer
	}
	return &net.Dialer{Timeout: 15 * time.Second, Control: control}
}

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
	static *names.Set                          // the direct networks
	kept   *names.Set                          // those the system keeps outside the adapter: their packets do not come here
	listed func(netip.Addr) (*names.Rule, int) // the rule of a list's network that holds an address; nil without the desk
	engine interface{ Inject(pkt []byte) }

	mu    sync.Mutex
	hosts map[netip.Addr]bool // single addresses: true through the tunnel, false outside
}

// Set is names.HostRouter: addr goes through the tunnel, or outside it.
func (r *directRouter) Set(addr netip.Addr, viaTunnel bool) error {
	if viaTunnel && r.kept.Contains(addr) {
		return fmt.Errorf("the system keeps the network of %v outside the adapter (route.split = %q sends everything in)", addr, splitClient)
	}
	r.mu.Lock()
	r.hosts[addr] = viaTunnel
	r.mu.Unlock()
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
	r.mu.Lock()
	via, single := r.hosts[addr]
	r.mu.Unlock()
	if single {
		return !via
	}
	if r.listed != nil {
		// A list's network stands over the direct networks: those are the
		// wide ones, a country's, and a list's the exception written into them.
		if rule, _ := r.listed(addr); rule != nil {
			return rule.Verdict == names.Direct
		}
	}
	return r.static.Contains(addr)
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
