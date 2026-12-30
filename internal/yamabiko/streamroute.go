// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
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
// stays where it was placed: one that began in the tunnel, while the session
// carried no streams, goes on in the tunnel.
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
	letIn   bool // connections may begin at the server's side, which go as packets

	// stand is what an address stands for that a program was given for a name (standin.go); nil: none does.
	stand standsFor
	// asked says of a connection that it is to begin here whatever becomes of it (appsRouter.asksAbout); nil: none is.
	asked func(flowKey) bool
	// elsewhere is what opens a connection that does not go as a stream from here; nil: it does.
	elsewhere func(flowKey) netstack.Dialer

	mu        sync.Mutex
	flows     map[flowKey]*flowState
	lastSweep time.Time
	now       func() time.Time
}

type openerBox struct{ streamOpener }

type injector interface {
	Inject(pkt []byte)
	Has(src, dst netip.AddrPort) bool
}

// flowKey is what a packet is of.
type flowKey = approute.Flow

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

	flowIdle    = 30 * time.Minute // a connection silent this long is forgotten, unless the engine has it
	flowClosing = time.Minute      // and one whose eop went by, a FIN or RST, after this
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
	r.gateway, r.letIn = d.Bool("gateway.enabled", false), d.Bool("let-in", false)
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
// the one that k goes by, whose far end is at to, openerOf the one that pkt does, which is of
// none, and openerBy the one of a lane; nil when there is none to carry it.
type placedOpener interface {
	openerTo(k flowKey, to netip.Addr) relay.Transport
	openerOf(pkt []byte) relay.Transport
	openerBy(lane string) relay.Transport
}

// openerAt is the client that k goes by, nil where nobody carries it.
func (r *streamRouter) openerAt(k flowKey, to netip.Addr) any {
	return r.openerFor(func(p placedOpener) relay.Transport { return p.openerTo(k, to) })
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

// wayTo is where a connection goes (bookedDialer).
func (r *streamRouter) wayTo(k flowKey) flows.Way {
	if b := r.opener.Load(); b != nil {
		if w, ok := b.streamOpener.(interface{ wayTo(flowKey) flows.Way }); ok {
			return w.wayTo(k)
		}
	}
	return flows.Way{}
}

// available says whether the client that has k carries what is of TCP, or of
// UDP, as streams.
func (r *streamRouter) available(k flowKey, udp bool) bool {
	if r.within(k.Dst.Addr()) {
		return false
	}
	if !udp && r.asked != nil && r.asked(k) {
		return r.tcp // by whom, is known after that
	}
	o := r.openerAt(k, k.Dst.Addr()) // nobody: it goes on as a packet, to be refused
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
	if _, udp := r.takes(); !udp || r.within(k.Dst.Addr()) {
		return false
	}
	return r.asks(k, pkt)
}

// askFor has a question of the names desk's own asked so, whatever goes as streams.
func (r *streamRouter) askFor(pkt []byte) {
	if k, b, ok := flowIn(pkt); ok && k.UDP && len(b) >= 8 {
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
		f, err := d.OpenUDP(k.Dst.String())
		if err != nil {
			return // it is asked again, as one that was lost is
		}
		defer f.Close()
		_ = f.SetReadDeadline(time.Now().Add(askedFor))
		if f.SendDatagram(q) != nil {
			return
		}
		if a, err := f.ReadDatagram(); err == nil {
			if pkt, ok := names.Packet(k.Dst, k.Src, a); ok && r.before.RouteInbound(pkt) {
				_ = r.toApps(pkt)
			}
		}
	}()
	return true
}

// unreached says whether the exit that k goes by has had no session yet.
func (r *streamRouter) unreached(k flowKey) bool {
	b := r.opener.Load()
	if b == nil {
		return false
	}
	u, ok := b.streamOpener.(interface{ unreached(flowKey) bool })
	return ok && u.unreached(k)
}

// DialContext opens a stream for a connection the engine terminated, or for
// datagrams for a UDP flow it did.
func (r *streamRouter) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	k := flowKey{UDP: strings.HasPrefix(network, "udp"), Src: netstack.Source(ctx), Dst: at}
	if r.stand != nil {
		if s, ok := r.stand(at.Addr()); ok {
			return r.toItsName(ctx, network, s, k)
		}
	}
	return r.opens(k, at)
}

// opens opens what k is, to to, by the client that has it.
func (r *streamRouter) opens(k flowKey, to netip.AddrPort) (net.Conn, error) {
	switch o := r.openerAt(k, to.Addr()).(type) {
	case nil:
		return nil, errLaneClosed
	case streamOpener:
		if !k.UDP {
			return o.OpenStream(to.String())
		}
		if d, ok := o.(datagramOpener); ok {
			f, err := d.OpenUDP(to.String())
			if err != nil {
				return nil, err
			}
			return &datagramConn{f: f, remote: to.String()}, nil
		}
	}
	return nil, relay.ErrNoStreams
}

func (r *streamRouter) RouteOutbound(pkt []byte) bool {
	k, b, ok := flowIn(pkt)
	if !ok || len(b) < 8 || !k.UDP && len(b) < 14 {
		return true
	}
	flags := byte(tcpSYN) // a UDP flow is placed at its first packet, which is its sop whatever it is
	if !k.UDP {
		flags = b[13]
	} else if k.Dst.Port() == 53 {
		return !r.ask(k, pkt)
	}
	now := r.now()
	r.mu.Lock()
	f := r.flows[k]
	if f == nil {
		if flags&tcpSYN == 0 || flags&tcpACK != 0 {
			over := !r.gateway && r.stray != nil && r.stray(k.Src.Addr()) ||
				flags&tcpSYN == 0 && !r.letIn && r.available(k, false)
			r.mu.Unlock()
			if over {
				// It went out beside the tunnel until its address was routed
				// into it, or was a stream of the run before this one. The engine
				// resets what it does not know, and the program opens another
				// connection now and not at a timeout.
				if flags&tcpRST == 0 {
					r.engine.Inject(pkt)
				}
				return false
			}
			return true // a connection that goes as packets: it stays in the tunnel
		}
		if k.UDP && !r.http3 && r.toApps != nil && r.available(k, false) {
			if no := noHTTP3(pkt); no != nil {
				r.mu.Unlock()
				_ = r.toApps(no)
				return false
			}
		}
		stream := r.available(k, k.UDP)
		if !stream && r.unreached(k) {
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
	if !stream || k.UDP && r.fit.within > 0 && r.fit.refuse(pkt) {
		return !stream
	}
	r.engine.Inject(pkt)
	return false
}

func (r *streamRouter) RouteInbound([]byte) bool { return true }

func (r *streamRouter) sweepLocked(now time.Time) {
	r.lastSweep = now
	for k, f := range r.flows {
		limit := flowIdle
		if k.UDP {
			limit = udpIdle
		} else if f.closing {
			limit = flowClosing
		}
		if now.Sub(f.last) > limit && !r.engine.Has(k.Src, k.Dst) {
			delete(r.flows, k)
		}
	}
}

// datagramConn is a UDP flow's datagrams as the engine's connection to its
// destination. A datagram is its flit: one to a Read or a Write.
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

// flowIn reads what a packet is of, TCP or UDP, and what there is of it behind the IP header; ok is
// false for anything else, and where its ports cannot be read (IPv4 fragments past the first, IPv6 with
// extension headers).
func flowIn(pkt []byte) (k flowKey, b []byte, ok bool) {
	var src, dst netip.Addr
	var proto byte
	switch {
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		head := int(pkt[0]&0x0f) * 4
		if head < 20 || head > len(pkt) || binary.BigEndian.Uint16(pkt[6:])&0x1fff != 0 {
			return k, nil, false
		}
		proto, b = pkt[9], pkt[head:]
		src, dst = netip.AddrFrom4([4]byte(pkt[12:])), netip.AddrFrom4([4]byte(pkt[16:]))
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		proto, b = pkt[6], pkt[40:]
		src, dst = netip.AddrFrom16([16]byte(pkt[8:])), netip.AddrFrom16([16]byte(pkt[24:]))
	}
	if proto != protoTCP && proto != protoUDP || len(b) < 4 {
		return k, nil, false
	}
	k = flowKey{UDP: proto == protoUDP, Src: netip.AddrPortFrom(src, binary.BigEndian.Uint16(b)), Dst: netip.AddrPortFrom(dst, binary.BigEndian.Uint16(b[2:]))}
	return k, b, true
}

var _ relay.PacketRouter = (*streamRouter)(nil)
