// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// streamRouter carries the TUN's new TCP connections as streams when the exit
// takes them: the connection ends here, in a userspace TCP stack (a
// netstack.Engine whose dialer opens streams), and the exit opens its own to
// the destination. The long way between is the stream layer's, repaired by
// retransmission at the stream layer's rate, not the application's TCP end to
// end across a lossy path.
//
// UDP flows go the same way when the exit takes datagrams (relay.OpenUDP): the
// engine ends each flow here and the exit keeps a socket to its destination;
// the datagrams between share the stream connection's rate control and have
// repairs of their own (stream/brief.go). A question about a name is no flow: the exit
// asks it, and the answer comes as if it had been a packet's (ask).
//
// A connection is placed when its first packet (for TCP, a SYN) is seen and
// stays where it was placed: one that began in the tunnel -- before this
// router, or while the session carried no streams -- goes on in the tunnel.
// ICMP and IPv6 with extension headers are the tunnel's as before; so are
// TCP and UDP when the config says (streams.tcp, streams.udp). It is the last
// router in the chain, so it only sees what the others leave for the tunnel.
type streamRouter struct {
	opener atomic.Pointer[openerBox] // set once the client exists
	engine injector
	tcp    bool // TCP goes as streams
	udp    bool // UDP goes as datagrams on streams
	http3  bool // HTTP/3 goes like other UDP; if not, it is turned down where TCP goes as streams (noHTTP3)
	toApps func([]byte) error
	// before are those that see what is for the tunnel first, and so the answers to questions.
	before relay.Routers
	own    netip.Prefix // the adapter's network: what is for it goes as packets, from this end's own address
	own6   netip.Prefix // and its IPv6 one, where IPv6 is carried
	fit    fit          // what a datagram has to fit, where the adapter takes larger (within 0: it does not)
	// stray says of a source that nothing can be answered to it through the
	// tunnel: an address of this machine's other interfaces. nil: of none.
	stray   func(netip.Addr) bool
	gateway bool // other machines' traffic comes in too, and none is

	// stand is what an address stands for that a program was given for a name (standin.go); nil: none does.
	stand standsFor
	// elsewhere says of an address that a connection to it does not go as a stream from here, and
	// system opens one that does not, as the system does a program's.
	elsewhere func(netip.Addr) bool
	system    netstack.Dialer

	mu        sync.Mutex
	flows     map[flowKey]*flowState
	lastSweep time.Time
	now       func() time.Time
}

type openerBox struct{ streamOpener }

type injector interface{ Inject(pkt []byte) }

type flowKey struct {
	src, dst netip.AddrPort
	udp      bool
}

type flowState struct {
	stream  bool
	closing bool
	last    time.Time
}

// datagramOpener is a transport that carries UDP as datagrams on streams.
type datagramOpener interface {
	DatagramsAvailable() bool
	OpenUDP(addr string) (relay.DatagramFlow, error)
}

const (
	tcpFIN = 0x01
	tcpSYN = 0x02
	tcpRST = 0x04
	tcpACK = 0x10

	flowIdle    = 30 * time.Minute // a connection silent this long is forgotten
	flowClosing = time.Minute      // and one that has sent FIN or RST, after this
	udpIdle     = 2 * time.Minute  // a UDP flow silent this long (the engine lets go of it in one)
	askedFor    = 10 * time.Second // an answer to a question about a name is waited for this long
	flowSweep   = 30 * time.Second
)

func newStreamRouter(engine injector, tcp, udp bool) *streamRouter {
	return &streamRouter{engine: engine, tcp: tcp, udp: udp, flows: make(map[flowKey]*flowState), now: time.Now}
}

// goBy has the connections that begin from now on go as d says.
func (r *streamRouter) goBy(d *conf.Doc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tcp, r.udp, r.http3 = d.Bool("streams.tcp", true), d.Bool("streams.udp", false), d.Bool("streams.http3", false)
	r.gateway = d.Bool("gateway.enabled", false)
	return nil
}

// takes says whether TCP, and UDP, are to go as streams.
func (r *streamRouter) takes() (tcp, udp bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tcp, r.udp
}

// setOpener gives the router the client that opens streams.
func (r *streamRouter) setOpener(o streamOpener) { r.opener.Store(&openerBox{o}) }

// placedOpener is an opener with more than one client behind it: openerTo is
// the one a connection to addr goes by, openerOf the one that pkt does, which is of
// none, and openerBy the one of a lane; nil when there is none to carry it.
type placedOpener interface {
	openerTo(addr netip.Addr) relay.Transport
	openerOf(pkt []byte) relay.Transport
	openerBy(lane string) relay.Transport
}

// openerAt is the client that a connection to dst goes by, nil where nobody carries it.
func (r *streamRouter) openerAt(dst netip.Addr) any {
	return r.openerFor(func(p placedOpener) relay.Transport { return p.openerTo(dst) })
}

func (r *streamRouter) openerFor(which func(placedOpener) relay.Transport) any {
	b := r.opener.Load()
	if b == nil {
		return nil
	}
	if p, ok := b.streamOpener.(placedOpener); ok {
		if t := which(p); t != nil {
			return t
		}
		return nil
	}
	return b.streamOpener
}

// takesNames says whether a connection by a lane can begin by a name.
func (r *streamRouter) takesNames(lane string) bool {
	tcp, _ := r.takes()
	o, ok := r.openerFor(func(p placedOpener) relay.Transport { return p.openerBy(lane) }).(namedOpener)
	return tcp && ok && o.NamesAvailable()
}

// wayTo is where a connection to addr goes (bookedDialer).
func (r *streamRouter) wayTo(addr string) flows.Way {
	if b := r.opener.Load(); b != nil {
		if w, ok := b.streamOpener.(interface{ wayTo(string) flows.Way }); ok {
			return w.wayTo(addr)
		}
	}
	return flows.Way{}
}

// available says whether a new connection to dst goes as a stream: whether
// the client that has it carries them.
func (r *streamRouter) available(udp bool, dst netip.Addr) bool {
	if r.within(dst) {
		return false
	}
	o := r.openerAt(dst) // nobody: it goes on as a packet, to be refused
	if udp {
		d, ok := o.(datagramOpener)
		return r.udp && ok && d.DatagramsAvailable()
	}
	so, ok := o.(streamOpener)
	return r.tcp && ok && so.StreamsAvailable()
}

// within says whether dst is in the adapter's own networks.
func (r *streamRouter) within(dst netip.Addr) bool {
	return r.own.IsValid() && r.own.Contains(dst) || r.own6.IsValid() && r.own6.Contains(dst)
}

// ask has the exit that a question about a name goes by ask it itself, and says whether it does.
func (r *streamRouter) ask(k flowKey, pkt []byte) bool {
	if _, udp := r.takes(); !udp || r.within(k.dst.Addr()) {
		return false
	}
	return r.asks(k, pkt)
}

// askFor has a question of the names desk's own asked so, whatever goes as streams.
func (r *streamRouter) askFor(pkt []byte) {
	if k, ok := udpFlow(pkt); ok {
		r.asks(k, pkt)
	}
}

func (r *streamRouter) asks(k flowKey, pkt []byte) bool {
	d, ok := r.openerFor(func(p placedOpener) relay.Transport { return p.openerOf(pkt) }).(datagramOpener)
	if !ok || !d.DatagramsAvailable() {
		return false
	}
	_, q, _ := behindIP(pkt)
	q = bytes.Clone(q[8:])
	go func() {
		f, err := d.OpenUDP(k.dst.String())
		if err != nil {
			return // it is asked again, as one that was lost is
		}
		defer f.Close()
		_ = f.SetReadDeadline(time.Now().Add(askedFor))
		if f.SendDatagram(q) != nil {
			return
		}
		if a, err := f.ReadDatagram(); err == nil {
			if pkt, ok := names.Packet(k.dst, k.src, a); ok && r.before.RouteInbound(pkt) {
				_ = r.toApps(pkt)
			}
		}
	}()
	return true
}

// unreached says whether the exit a connection to dst goes by has had no session yet.
func (r *streamRouter) unreached(dst netip.Addr) bool {
	b := r.opener.Load()
	if b == nil {
		return false
	}
	u, ok := b.streamOpener.(interface{ unreached(netip.Addr) bool })
	return ok && u.unreached(dst)
}

// DialContext opens a stream for a connection the engine terminated, or for
// datagrams for a UDP flow it did.
func (r *streamRouter) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if at, err := netip.ParseAddrPort(addr); err == nil && r.stand != nil {
		if s, ok := r.stand(at.Addr()); ok {
			return r.toItsName(ctx, network, s, at)
		}
	}
	return r.opens(network, addr)
}

func (r *streamRouter) opens(network, addr string) (net.Conn, error) {
	b := r.opener.Load()
	if b == nil {
		return nil, errors.New("yamabiko: no streams for " + network)
	}
	switch network {
	case "tcp", "tcp4", "tcp6":
		return b.OpenStream(addr)
	case "udp", "udp4", "udp6":
		if d, ok := b.streamOpener.(datagramOpener); ok {
			f, err := d.OpenUDP(addr)
			if err != nil {
				return nil, err
			}
			return &datagramConn{f: f, remote: addr}, nil
		}
	}
	return nil, errors.New("yamabiko: no streams for " + network)
}

func (r *streamRouter) RouteOutbound(pkt []byte) bool {
	k, flags, ok := tcpFlow(pkt)
	if !ok {
		var udp bool
		if k, udp = udpFlow(pkt); !udp {
			return true
		}
		if k.dst.Port() == 53 {
			return !r.ask(k, pkt)
		}
		flags = tcpSYN // a UDP flow is placed at its first packet, whatever it is
	}
	now := r.now()
	r.mu.Lock()
	f := r.flows[k]
	if f == nil {
		if flags&tcpSYN == 0 || flags&tcpACK != 0 {
			stray := !k.udp && !r.gateway && r.stray != nil && r.stray(k.src.Addr())
			r.mu.Unlock()
			if stray {
				// It went out beside the tunnel until its address was routed
				// into it. The engine resets what it does not know, and the
				// program opens another connection now and not at a timeout.
				if flags&tcpRST == 0 {
					r.engine.Inject(pkt)
				}
				return false
			}
			return true // a connection from before: it stays in the tunnel
		}
		if k.udp && !r.http3 && r.toApps != nil && r.available(false, k.dst.Addr()) {
			if no := noHTTP3(pkt); no != nil {
				r.mu.Unlock()
				_ = r.toApps(no)
				return false
			}
		}
		stream := r.available(k.udp, k.dst.Addr())
		if !stream && r.unreached(k.dst.Addr()) {
			r.mu.Unlock()
			return true // lost, there being nobody to carry it: it is placed when it is sent again
		}
		f = &flowState{stream: stream}
		r.flows[k] = f
	}
	f.last = now
	if flags&(tcpFIN|tcpRST) != 0 {
		f.closing = true
	}
	stream := f.stream
	if now.Sub(r.lastSweep) >= flowSweep {
		r.sweepLocked(now)
	}
	r.mu.Unlock()
	if !stream || k.udp && r.fit.within > 0 && r.fit.refuse(pkt) {
		return !stream
	}
	r.engine.Inject(pkt)
	return false
}

func (r *streamRouter) RouteInbound([]byte) bool { return true }

func (r *streamRouter) sweepLocked(now time.Time) {
	r.lastSweep = now
	for k, f := range r.flows {
		idle := now.Sub(f.last)
		if idle > flowIdle || (f.closing && idle > flowClosing) || (k.udp && idle > udpIdle) {
			delete(r.flows, k)
		}
	}
}

// udpFlow reads a UDP packet's addresses and ports; ok is false for anything
// else, as tcpFlow.
func udpFlow(pkt []byte) (k flowKey, ok bool) {
	if len(pkt) < 1 {
		return k, false
	}
	var src, dst netip.Addr
	var off int
	switch pkt[0] >> 4 {
	case 4:
		if len(pkt) < 20 || pkt[9] != 17 {
			return k, false
		}
		ihl := int(pkt[0]&0x0f) * 4
		if ihl < 20 || binary.BigEndian.Uint16(pkt[6:8])&0x1fff != 0 {
			return k, false
		}
		src, dst = netip.AddrFrom4([4]byte(pkt[12:16])), netip.AddrFrom4([4]byte(pkt[16:20]))
		off = ihl
	case 6:
		if len(pkt) < 40 || pkt[6] != 17 {
			return k, false
		}
		src, dst = netip.AddrFrom16([16]byte(pkt[8:24])), netip.AddrFrom16([16]byte(pkt[24:40]))
		off = 40
	default:
		return k, false
	}
	if len(pkt) < off+8 {
		return k, false
	}
	sp := binary.BigEndian.Uint16(pkt[off : off+2])
	dp := binary.BigEndian.Uint16(pkt[off+2 : off+4])
	return flowKey{netip.AddrPortFrom(src, sp), netip.AddrPortFrom(dst, dp), true}, true
}

// datagramConn is a UDP flow's datagrams as the engine's connection to its
// destination: one datagram to a Read or a Write.
type datagramConn struct {
	f      relay.DatagramFlow
	remote string
}

func (c *datagramConn) Read(p []byte) (int, error) {
	b, err := c.f.ReadDatagram()
	if err != nil {
		return 0, err
	}
	return copy(p, b), nil
}

// Write sends p as one datagram. One too large for a packet is lost, as a
// datagram past a path's MTU would be, without ending the flow.
func (c *datagramConn) Write(p []byte) (int, error) {
	if err := c.f.SendDatagram(p); err != nil && !errors.Is(err, relay.ErrDatagramTooLarge) {
		return 0, err
	}
	return len(p), nil
}

func (c *datagramConn) Close() error                       { return c.f.Close() }
func (c *datagramConn) LocalAddr() net.Addr                { return dgAddr("local") }
func (c *datagramConn) RemoteAddr() net.Addr               { return dgAddr(c.remote) }
func (c *datagramConn) SetDeadline(t time.Time) error      { return c.f.SetReadDeadline(t) }
func (c *datagramConn) SetReadDeadline(t time.Time) error  { return c.f.SetReadDeadline(t) }
func (c *datagramConn) SetWriteDeadline(t time.Time) error { return nil }

type dgAddr string

func (a dgAddr) Network() string { return "udp" }
func (a dgAddr) String() string  { return string(a) }

// tcpFlow reads a TCP packet's addresses, ports and flags; ok is false for
// anything else, or for a packet it cannot read whole (IPv4 fragments past
// the first, IPv6 with extension headers).
func tcpFlow(pkt []byte) (k flowKey, flags byte, ok bool) {
	if len(pkt) < 1 {
		return k, 0, false
	}
	var src, dst netip.Addr
	var off int
	switch pkt[0] >> 4 {
	case 4:
		if len(pkt) < 20 || pkt[9] != 6 {
			return k, 0, false
		}
		ihl := int(pkt[0]&0x0f) * 4
		if ihl < 20 || binary.BigEndian.Uint16(pkt[6:8])&0x1fff != 0 {
			return k, 0, false
		}
		src, dst = netip.AddrFrom4([4]byte(pkt[12:16])), netip.AddrFrom4([4]byte(pkt[16:20]))
		off = ihl
	case 6:
		if len(pkt) < 40 || pkt[6] != 6 {
			return k, 0, false
		}
		src, dst = netip.AddrFrom16([16]byte(pkt[8:24])), netip.AddrFrom16([16]byte(pkt[24:40]))
		off = 40
	default:
		return k, 0, false
	}
	if len(pkt) < off+14 {
		return k, 0, false
	}
	sp := binary.BigEndian.Uint16(pkt[off : off+2])
	dp := binary.BigEndian.Uint16(pkt[off+2 : off+4])
	return flowKey{src: netip.AddrPortFrom(src, sp), dst: netip.AddrPortFrom(dst, dp)}, pkt[off+13], true
}

var _ relay.PacketRouter = (*streamRouter)(nil)
