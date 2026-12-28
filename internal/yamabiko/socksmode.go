// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/metrics"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/streamconn"
	"github.com/AFK-in-RL/yamabiko/internal/netstack"
	"github.com/AFK-in-RL/yamabiko/internal/socks"
)

// originatorApp bridges the tsubasa client's packet I/O to a netstack Originator:
// packets the originator emits (toward proxied targets) are tunnelled, and
// tunnelled replies are injected back into the stack.
type originatorApp struct {
	ns   *netstack.Originator
	q    chan []byte
	wake chan struct{}   // WakeRead: a read that waits returns now; nil where none is asked for
	done <-chan struct{} // the session's end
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
	case <-a.done: // and no clock beside it: a look every second would keep a phone from sleeping
		return nil, relay.ErrNoPacket // the relay loop checks its context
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

// socksSession is a tunnel to the exit and what sends a proxied connection
// through it.
type socksSession struct {
	client relay.Transport
	dialer streamDialer
	close  func() // ends it, and returns when its wire is closed
}

// openSocksSession makes the session of the proxy mode, and returns once the
// exit has answered. It lasts until parent is done or close is called. A
// gVisor netstack originates each proxied connection's IP packets out over the
// tunnel where the exit takes no streams. logf takes its messages.
func openSocksSession(parent context.Context, doc *conf.Doc, cfg relay.Config, addrs []*net.UDPAddr, rest *Rest, logf func(string, ...any)) (_ *socksSession, err error) {
	if len(addrs) == 0 {
		return nil, errors.New("socks-listen needs exits/server (nodes not supported in socks mode yet)")
	}
	ctx, stop := context.WithCancel(parent)
	leave := func() {}
	var ns *netstack.Originator
	defer func() {
		if err != nil {
			leave()
			stop()
			if ns != nil {
				ns.Close()
			}
		}
	}()

	localPfx, local6 := tunAddrs(doc) // validated at startup

	resolver, err := parseIPv4ConfigAddr("apps.smart-dns", doc.Str("apps.smart-dns", "1.1.1.1"), "1.1.1.1")
	if err != nil {
		return nil, err
	}
	mtu := uint32(tunMTU(doc))

	q := make(chan []byte, 512)
	ns, err = netstack.NewOriginator(mtu, localPfx.Addr(), resolver, func(p []byte) error {
		select {
		case q <- append([]byte(nil), p...):
		default: // drop on overflow rather than stall the stack
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if local6.IsValid() { // IPv6 is carried: a target that is an IPv6 address is reached as packets too
		if err := ns.AddAddress(local6.Addr()); err != nil {
			return nil, err
		}
	}
	go ns.Run(ctx)
	app := &originatorApp{ns: ns, q: q, wake: make(chan struct{}, 1), done: ctx.Done()}

	var client relay.Transport
	started := false
	tp, err := parseYamabikoTransport(doc.Str("transport", "udp"))
	if err != nil {
		return nil, err
	}
	cfg.Transport = relayTransportForYamabiko(tp)
	if tp == yamabikoTransportTCP {
		var tlsConf *tls.Config
		if sni := strings.TrimSpace(doc.Str("tcp-sni", "")); sni != "" {
			tlsConf = streamconn.ClientTLSConfig(sni, doc.Bool("tcp-insecure", false))
		}
		client = relay.NewStreamPacketClient(app, relay.StreamDialerControl(addrs[0].String(), tlsConf, cfg.Control), cfg)
	} else if tp == yamabikoTransportAutoTCP {
		udpCtx, udpCancel := context.WithCancel(ctx)
		stopAll := stop
		stop = func() { udpCancel(); stopAll() } // where UDP is what carries, it ends with the session
		udpCli := relay.NewPacketClient(app, addrs, cfg, doc.Dur("keepalive", 15*time.Second))
		leave = rest.join(udpCli)
		udpDone := make(chan error, 1)
		go func() { udpDone <- udpCli.Start(udpCtx) }()
		select {
		case err := <-udpDone:
			if err != nil {
				return nil, err
			}
			client = udpCli
			logf("yamabiko: socks transport=auto -> UDP established (%s)", addrs[0])
		case <-time.After(8 * time.Second):
			leave()
			udpCancel()
			<-udpDone
			app.WakeRead() // its reader, had it just come up
			udpCli.Wait()
			var tlsConf *tls.Config
			if sni := strings.TrimSpace(doc.Str("tcp-sni", "")); sni != "" {
				tlsConf = streamconn.ClientTLSConfig(sni, doc.Bool("tcp-insecure", false))
			}
			sc := relay.NewStreamPacketClient(app, relay.StreamDialerControl(addrs[0].String(), tlsConf, cfg.Control), cfg)
			if err := sc.Start(ctx); err != nil {
				return nil, err
			}
			client = sc
			logf("yamabiko: socks transport=auto -> UDP timed out, using TCP (tls=%v) -> %s", tlsConf != nil, addrs[0])
		}
		started = true
	} else {
		client = relay.NewPacketClient(app, addrs, cfg, doc.Dur("keepalive", 15*time.Second))
	}
	if !started {
		leave = rest.join(client)
		if err := client.Start(ctx); err != nil {
			return nil, err
		}
	}

	dialer := streamDialer{fallback: ns}
	if do, ok := client.(datagramOpener); ok && doc.Bool("streams.udp", false) {
		dialer.udp = do // SOCKS5 UDP as datagrams on streams, when the config says so
	}
	if so, ok := client.(streamOpener); ok && doc.Bool("streams.tcp", true) {
		dialer.streams = so
		if so.StreamsAvailable() {
			logf("yamabiko: the exit takes streams: proxied TCP ends here and the exit opens the connection")
		}
	}
	return &socksSession{client: client, dialer: dialer, close: func() {
		leave()
		stop()
		waitWires(client)
		ns.Close()
	}}, nil
}

// runSocksMode runs yamabiko as a local SOCKS5/HTTP proxy with NO TUN (no admin
// needed): the SOCKS/HTTP inbound feeds a socksSession. v1 uses the legacy
// exits/server (addrs[0]) and all non-node transports.
//
// It runs until parent is done or the inbound fails. ready, when not nil, is
// called once the inbound is listening, with the address it listens on.
// logf takes its messages; only those of the control plane, where one is asked
// for, go to the standard logger all the same.
func runSocksMode(parent context.Context, doc *conf.Doc, cfg relay.Config, addrs []*net.UDPAddr, exitNames []string, socksAddr, cfgPath string, rest *Rest, logf func(string, ...any), ready func(net.Addr)) error {
	ctx, stop := context.WithCancel(parent)
	defer stop()
	session, err := openSocksSession(ctx, doc, cfg, addrs, rest, logf)
	if err != nil {
		return err
	}
	defer session.close()
	client := session.client

	ln, err := net.Listen("tcp", socksAddr)
	if err != nil {
		return err
	}
	defer ln.Close()
	socksDone := make(chan error, 1)
	access, err := socksAccess(doc)
	if err != nil {
		return err
	}
	access.Logf = logf
	inbound := socks.NewServer(ln, session.dialer)
	if err := inbound.SetAccess(access); err != nil {
		return err
	}
	go func() { socksDone <- inbound.Run(ctx) }()
	if ready != nil {
		ready(ln.Addr())
	}
	go watchSocksAccess(ctx, cfgPath, inbound, socksAddr)
	logf("yamabiko: SOCKS5/HTTP inbound on %s -> tsubasa exit %s (system-proxy mode, no TUN); serves %s", socksAddr, addrs[0], describeSocksAccess(socksAddr, access))

	if addr := strings.TrimSpace(doc.Str("metrics", "")); addr != "" {
		stopMetrics, err := metrics.Serve(addr, client.Stats, client.Hops)
		if err != nil {
			return errors.New("metrics: " + err.Error())
		}
		defer stopMetrics()
		logf("yamabiko: metrics at http://%s/", addr)
	}
	if addr := strings.TrimSpace(doc.Str("control", "")); addr != "" {
		controlExits := exitNames
		if n := client.ServerCount(); n >= 0 && n < len(controlExits) {
			controlExits = controlExits[:n]
		}
		stopControl, where, err := runControl(addr, client, controlExits, cfgPath, nil, nil, nil, stop)
		if err != nil {
			return errors.New("control plane: " + err.Error())
		}
		defer stopControl()
		logf("yamabiko: control plane at %s", where)
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-socksDone:
		if err == nil {
			return errors.New("SOCKS/HTTP server stopped unexpectedly")
		}
		return err
	}
}

// socksTunAddr is the inner source address of a proxy whose config names none.
const socksTunAddr = "10.9.0.2/24"
