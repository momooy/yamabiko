// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/link"
	"github.com/AFK-in-RL/tsubasa/metrics"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/socks"
)

// originatorApp bridges the tsubasa client's packet I/O to a netstack Originator:
// packets the originator emits (toward proxied targets) are tunnelled, and
// tunnelled replies are injected back into the stack.
type originatorApp struct {
	ns   *netstack.Originator
	q    chan []byte
	wake chan struct{} // WakeRead: a read that waits returns now
}

// WakeRead ends the wait of a ReadPacket under way, or of the next
// (relay.ReadWaker).
func (a *originatorApp) WakeRead() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (a *originatorApp) ReadPacket() ([]byte, error) {
	select {
	case p := <-a.q:
		return p, nil
	case <-a.wake:
		return nil, relay.ErrNoPacket
	}
}
func (a *originatorApp) WritePacket(p []byte) error { a.ns.Inject(p); return nil }
func (a *originatorApp) Close() error               { return nil }

// streamOpener is a transport that carries streams (relay.Client over UDP).
type streamOpener interface {
	StreamsAvailable() bool
	OpenStream(addr string) (net.Conn, error)
}

// streamDialer sends a proxied TCP connection as a stream when the session
// carries them -- the exit opens the connection, and the long way is the
// stream layer's, repaired by retransmission -- and through the netstack,
// TCP inside the tunnel, when it does not.
type streamDialer struct {
	streams  streamOpener
	udp      datagramOpener // nil: UDP goes as packets (streams.udp = false, the default)
	fallback socks.Dialer
}

func (d streamDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if d.udp != nil && (network == "udp" || network == "udp4" || network == "udp6") && d.udp.DatagramsAvailable() {
		f, err := d.udp.OpenUDP(addr)
		if err == nil {
			return &datagramConn{f: f, remote: addr}, nil
		}
		if !errors.Is(err, relay.ErrNoStreams) {
			return nil, err
		}
	}
	if d.streams != nil && (network == "tcp" || network == "tcp4" || network == "tcp6") && d.streams.StreamsAvailable() {
		c, err := d.streams.OpenStream(addr)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, relay.ErrNoStreams) {
			return nil, err
		}
	}
	return d.fallback.DialContext(ctx, network, addr)
}

// proxyResolver is the one that a proxy asks through the tunnel, where it has to know an address itself.
func proxyResolver(d *conf.Doc) (netip.Addr, error) {
	return parseIPv4ConfigAddr("apps.smart-dns", d.Str("apps.smart-dns", defaultProxyDNS), defaultProxyDNS)
}

const defaultProxyDNS = "1.1.1.1"

// newOriginator is the netstack that originates each proxied connection's IP
// packets out over the tunnel where the exit takes no streams, and what bridges
// it to a client. It runs until ctx is done, and is then to be closed.
func newOriginator(ctx context.Context, doc *conf.Doc) (*netstack.Originator, *originatorApp, error) {
	localPfx, local6 := tunAddrs(doc) // validated at startup

	resolver, err := proxyResolver(doc)
	if err != nil {
		return nil, nil, err
	}
	mtu := uint32(tunMTU(doc))

	q := make(chan []byte, 512)
	ns, err := netstack.NewOriginator(mtu, localPfx.Addr(), resolver, func(p []byte) error {
		select {
		case q <- append([]byte(nil), p...):
		default: // drop on overflow rather than stall the stack
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if local6.IsValid() { // IPv6 is carried: a target that is an IPv6 address is reached as packets too
		if err := ns.AddAddress(local6.Addr()); err != nil {
			ns.Close()
			return nil, nil, err
		}
	}
	go ns.Run(ctx)
	return ns, &originatorApp{ns: ns, q: q, wake: make(chan struct{}, 1)}, nil
}

// dialerBy is how doc has a proxied connection go: by client's streams, and by
// ns where not.
func dialerBy(doc *conf.Doc, client *relay.Client, ns *netstack.Originator, logf func(string, ...any)) streamDialer {
	dialer := streamDialer{fallback: ns}
	if doc.Bool("streams.udp", false) {
		dialer.udp = client // SOCKS5 UDP as datagrams on streams, when the config says so
	}
	if doc.Bool("streams.tcp", true) {
		dialer.streams = client
		if client.StreamsAvailable() {
			logf("yamabiko: the exit takes streams: proxied TCP ends here and the exit opens the connection")
		}
	}
	return dialer
}

var errNoExit = errors.New("socks-listen needs exits/server (nodes not supported in socks mode yet)")

// runSocksMode runs yamabiko as a local SOCKS5/HTTP proxy with NO TUN (no admin
// needed): a gVisor netstack originates each proxied connection's IP packets out
// over the tsubasa tunnel, and the SOCKS/HTTP inbound feeds it. v1 uses the
// legacy exits/server (addrs[0]) and all non-node transports.
//
// It runs until parent is done or the inbound fails. ready, when not nil, is
// called once the inbound is listening, with the address it listens on.
// logf takes its messages; only those of the control plane and the metrics,
// where they are asked for, go to the standard logger all the same.
func runSocksMode(parent context.Context, doc *conf.Doc, cfg relay.Config, addrs []*net.UDPAddr, exitNames []string, socksAddr, cfgPath string, rest *Rest, logf func(string, ...any), ready func(net.Addr)) error {
	if len(addrs) == 0 {
		return errNoExit
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()
	ns, app, err := newOriginator(ctx, doc)
	if err != nil {
		return err
	}
	defer ns.Close()

	tp, err := parseYamabikoTransport(doc.Str("transport", "udp"))
	if err != nil {
		return err
	}
	cfg.Transport = relayTransportForYamabiko(tp)
	client := relay.NewPacketClient(app, addrs, cfg, doc.Dur("keepalive", defaultKeepalive))
	defer rest.join(client)()
	var changed <-chan struct{} // from here on, for it may be long until the exit answers
	if cfgPath != "" {
		changed = conf.Changes(ctx, cfgPath)
	}
	// The control plane answers before the first session is up, and says
	// which exit is waited for.
	view := newFlowsView()
	eff := newEffect(doc)
	seen := &firstSession{Client: client, exits: exitNames, view: view, effect: eff}
	verbose := cfg.Logger != nil && !doc.Bool("verbose", false) // it was asked for beside the file
	eff.has(func(d *conf.Doc) error {
		pre, err := prepare(d, verbose)
		if err != nil {
			return err
		}
		if fmt.Sprint(pre.exitNames, pre.addrs, configPassword(d)) != fmt.Sprint(exitNames, addrs, configPassword(doc)) {
			return errAtStart
		}
		seen.goBy(ctx, pre.cfg, d.Dur("keepalive", defaultKeepalive))
		return nil
	}, append(served, spoken...)...)
	eff.has(func(*conf.Doc) error { return nil }, ofAccess...)
	eff.has(func(*conf.Doc) error { return nil }, ofNoProxy...)
	if addr := controlOf(doc); addr != "" {
		controlExits := exitNames
		if n := client.ServerCount(); n >= 0 && n < len(controlExits) {
			controlExits = controlExits[:n]
		}
		stopControl, where, err := runControl(addr, seen, controlExits, cfgPath, nil, nil, stop)
		if err != nil {
			return errors.New("control plane: " + err.Error())
		}
		defer stopControl()
		log.Printf("yamabiko: control plane at %s", where)
	}
	if err := client.Start(ctx); err != nil {
		if ctx.Err() != nil {
			return nil // told to stop first
		}
		return err
	}
	seen.up.Store(true)

	ln, err := net.Listen("tcp", socksAddr)
	if err != nil {
		return err
	}
	defer ln.Close()
	socksDone := make(chan error, 1)
	var by atomic.Pointer[streamDialer]
	_ = eff.begin(func(d *conf.Doc) error {
		dialer := dialerBy(d, client, ns, logf)
		by.Store(&dialer)
		return nil
	}, "streams_tcp", "streams_udp")
	dialer := dialFunc(func(ctx context.Context, network, addr string) (net.Conn, error) {
		return by.Load().DialContext(ctx, network, addr)
	})
	access, err := socksAccess(doc)
	if err != nil {
		return err
	}
	access.Logf = logf
	inbound := socks.NewServer(ln, bookedDialer{dialer, view, socks.Client, func(flowKey) flows.Way {
		return flows.Way{Exit: exitNames[max(0, min(client.ActiveServer(), len(exitNames)-1))]}
	}})
	if err := inbound.SetAccess(access); err != nil {
		return err
	}
	go func() { socksDone <- inbound.Run(ctx) }()
	if ready != nil {
		ready(ln.Addr())
	}
	go watchSocksAccess(ctx, changed, cfgPath, inbound, socksAddr)
	logf("yamabiko: SOCKS5/HTTP inbound on %s -> tsubasa exit %s (system-proxy mode, no TUN); serves %s", socksAddr, addrs[client.ActiveServer()], describeSocksAccess(socksAddr, access))

	setMetrics, endMetrics := serveMetrics(client.Stats, client.Hops)
	defer endMetrics()
	if err := eff.begin(setMetrics, "metrics"); err != nil {
		return err
	}
	defer eff.end()
	select {
	case <-ctx.Done():
		waitWires(client)
		return nil
	case err := <-socksDone:
		if err == nil {
			return errors.New("SOCKS/HTTP server stopped unexpectedly")
		}
		return err
	}
}

// socksSession is a tunnel to the exit and what sends a proxied connection
// through it, for a proxy that has one while there is use for it (runOnDemand).
type socksSession struct {
	dialer streamDialer
	close  func() // ends it, and returns when its wire is closed
}

// openSocksSession makes one, and returns once the exit has answered. It lasts
// until parent is done or close is called.
func openSocksSession(parent context.Context, doc *conf.Doc, cfg relay.Config, addrs []*net.UDPAddr, rest *Rest, logf func(string, ...any)) (*socksSession, error) {
	if len(addrs) == 0 {
		return nil, errNoExit
	}
	tp, err := parseYamabikoTransport(doc.Str("transport", "udp"))
	if err != nil {
		return nil, err
	}
	cfg.Transport = relayTransportForYamabiko(tp)
	ctx, stop := context.WithCancel(parent)
	ns, app, err := newOriginator(ctx, doc)
	if err != nil {
		stop()
		return nil, err
	}
	client := relay.NewPacketClient(app, addrs, cfg, doc.Dur("keepalive", defaultKeepalive))
	leave := rest.join(client)
	end := func() {
		leave()
		stop()
		waitWires(client)
		ns.Close()
	}
	if err := client.Start(ctx); err != nil {
		end()
		return nil, err
	}
	return &socksSession{dialer: dialerBy(doc, client, ns, logf), close: end}, nil
}

// serveMetrics is the part of a run that answers at [metrics].
func serveMetrics(stats func() relay.Stats, hops func() []link.HopStatus) (set func(*conf.Doc) error, end func()) {
	return renewed(func(d *conf.Doc) (func(), error) {
		addr := strings.TrimSpace(d.Str("metrics", ""))
		if addr == "" {
			return nil, nil
		}
		undo, err := metrics.Serve(addr, stats, hops)
		if err != nil {
			return nil, fmt.Errorf("metrics: %v", err)
		}
		log.Printf("yamabiko: metrics at http://%s/ (Prometheus at /metrics)", addr)
		return undo, nil
	})
}

// firstSession is a proxy's client as the control plane sees it: until its
// first session is up it is waiting for an exit.
type firstSession struct {
	*relay.Client
	exits  []string
	up     atomic.Bool
	view   *flowsView
	effect *effect

	last   func() // gives up what goBy has begun
	behind atomic.Pointer[string]
}

func (f *firstSession) inEffect() *effect { return f.effect }

// goBy has the client go by cfg: from when the exit answers to that, which it may be set to later.
func (f *firstSession) goBy(ctx context.Context, cfg relay.Config, keepalive time.Duration) {
	if f.last != nil {
		f.last()
	}
	ctx, f.last = context.WithCancel(ctx)
	f.behind.Store(nil)
	go func() {
		for wait := time.Second; ctx.Err() == nil; wait = min(2*wait, liveRetryMax) {
			err := f.Take(cfg, keepalive)
			if ctx.Err() != nil {
				return
			}
			var why *string
			if err != nil {
				why = new(err.Error())
			}
			f.behind.Store(why)
			if sessionNews.Tell(); err == nil {
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	}()
}

// Behind says why the client goes on as before, and not as it is set.
func (f *firstSession) Behind() string {
	if why := f.behind.Load(); why != nil {
		return *why
	}
	return ""
}

// Flows is what is under way (flowsView).
func (f *firstSession) Flows() []flowView    { return f.view.look(nil, "") }
func (f *firstSession) FlowNews() *news.News { return &f.view.book.News }

// CutFlows closes the connections to name and to what is under it.
func (f *firstSession) CutFlows(name string) int { return f.view.cut(name) }

func (f *firstSession) Waiting() (name, problem string, waiting bool) {
	if f.up.Load() {
		return "", "", false
	}
	if i := f.ActiveServer(); i < len(f.exits) {
		name = f.exits[i]
	}
	return name, "", true
}

// socksTunAddr is the inner source address of a proxy whose config names none.
const socksTunAddr = "10.9.0.2/24"
