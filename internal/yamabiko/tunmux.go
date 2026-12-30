// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/relay"
)

// tunMux shares one TUN device among clients, so that a VPN can move to
// another exit without cutting what is under way. The device is read once
// (through the routers, as a TUN client would); each connection -- TCP or UDP,
// by its addresses and ports -- stays with the client that carried its first
// packet, and new ones go to the active client; whatever comes back from any
// client is written to the device. A client that is no longer active keeps
// its connections until they go quiet and is then retired (Retire); a packet
// of a connection whose client has been retired goes to the active one.
//
// A client is built on a Port (relay.NewPacketClient, relay.NewStreamPacketClient), which
// is its device: inactive, it reads nothing.
//
// More than one client may carry new connections at once: a placer (Place)
// says, for each new connection, which port has it, and the active port has
// those it says nothing of.
type tunMux struct {
	app relay.PacketIO // the device, through the routers

	mu        sync.Mutex
	active    *tunPort
	place     tunPlacer
	flows     map[flowKey]*muxEntry // the scoreboard: what is under way, and by which port
	lastSweep time.Time

	wmu  sync.Mutex // the routers' inbound side, and the device, one writer at a time
	pool sync.Pool
}

// tunPort is one client's side of a tunMux.
type tunPort struct {
	m       *tunMux
	in      chan *[]byte
	prev    *[]byte       // the packet last returned, back to the pool on the next read
	wake    chan struct{} // WakeRead: a read that waits returns now
	retired atomic.Bool
	lastUse atomic.Int64 // unix nanoseconds: the last packet of a connection it carries
}

// tunPlacer says which port a connection goes to, given its first packet.
// placed false leaves it to the active port; placed with no port drops the
// packet, for a connection whose client is not there to carry it. It is asked
// once for a connection (TCP or UDP), which then stays where it was put, and
// for every packet that belongs to none: ICMP, and DNS questions, each of
// which may be about a name that goes another way than the last.
type tunPlacer func(pkt []byte) (p *tunPort, placed bool)

type muxEntry struct {
	port     *tunPort
	last     time.Time
	closing  bool // its eop went by
	began    time.Time
	up, down uint64 // bytes, headers and all
}

const (
	muxQueue      = 1024
	muxBufSize    = 2048 // a TUN packet (its MTU is well under); larger ones get their own
	muxMaxFlows   = 1 << 16
	muxIdleTCP    = 10 * time.Minute
	muxIdleUDP    = 2 * time.Minute
	muxClosingTCP = 30 * time.Second
	muxSweepEvery = 10 * time.Second
)

// newTunMux shares app out: what it reads goes to the ports, and what they
// write goes to it. For a device, app is relay.TunPacketIO, where the routers
// see every packet and IPv6 is refused, once for all the clients.
func newTunMux(app relay.PacketIO) *tunMux {
	m := &tunMux{app: app, flows: make(map[flowKey]*muxEntry)}
	m.pool.New = func() any { b := make([]byte, muxBufSize); return &b }
	return m
}

// Port is a new port, inactive until Activate.
func (m *tunMux) Port() *tunPort {
	return &tunPort{m: m, in: make(chan *[]byte, muxQueue), wake: make(chan struct{}, 1)}
}

// Activate sends new connections to p from now on; those under way stay
// where they are.
func (m *tunMux) Activate(p *tunPort) {
	m.mu.Lock()
	m.active = p
	m.mu.Unlock()
}

// Retire takes p out: the connections it carried are placed anew with their
// next packet.
func (m *tunMux) Retire(p *tunPort) {
	p.retired.Store(true)
}

// Place sets the placer; nil leaves every new connection to the active port.
func (m *tunMux) Place(f tunPlacer) {
	m.mu.Lock()
	m.place = f
	m.mu.Unlock()
}

// Run reads the device until ctx ends or the device fails.
func (m *tunMux) Run(ctx context.Context) error {
	defer relay.WakeAtEnd(ctx, m.app)()
	for ctx.Err() == nil {
		pkt, err := m.app.ReadPacket()
		if err != nil {
			if errors.Is(err, relay.ErrNoPacket) {
				continue
			}
			return err
		}
		m.send(pkt)
	}
	return ctx.Err()
}

// send has pkt go by the client that carries what it is of.
func (m *tunMux) send(pkt []byte) {
	p := m.portFor(pkt, time.Now())
	if p == nil {
		return // no client yet
	}
	var bp *[]byte
	if len(pkt) <= muxBufSize {
		bp = m.pool.Get().(*[]byte)
		*bp = append((*bp)[:0], pkt...)
	} else {
		b := append([]byte(nil), pkt...)
		bp = &b
	}
	select {
	case p.in <- bp:
	default: // the client is not keeping up: dropped, as a full queue would
		m.put(bp)
	}
}

func (m *tunMux) put(bp *[]byte) {
	if cap(*bp) == muxBufSize {
		m.pool.Put(bp)
	}
}

// portFor is the port a packet read from the device goes to; nil, none.
func (m *tunMux) portFor(pkt []byte, now time.Time) *tunPort {
	k, b, ok := flowIn(pkt)
	closing := closes(k.UDP, b)
	m.mu.Lock()
	if now.Sub(m.lastSweep) > muxSweepEvery {
		m.sweepLocked(now)
	}
	place := m.place
	if !ok || (place != nil && k.UDP && k.Dst.Port() == 53) {
		// ICMP and the like: no connection to keep. Nor, with a placer, a
		// DNS question: the next from the same socket may go another way.
		m.mu.Unlock()
		p := m.placed(place, pkt)
		if p != nil {
			p.lastUse.Store(now.UnixNano())
		}
		return p
	}
	if e := m.flows[k]; e != nil && !e.port.retired.Load() {
		e.last = now
		e.up += uint64(len(pkt))
		e.closing = e.closing || closing
		e.port.lastUse.Store(now.UnixNano())
		m.mu.Unlock()
		return e.port
	}
	// A new connection, or one whose client has been retired. The placer is
	// asked outside the lock: it has locks of its own. Of what was held up on its
	// way (names.Packets) another may be placed meanwhile, and is put where this is.
	m.mu.Unlock()
	p := m.placed(place, pkt)
	if p == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.flows[k]
	if e == nil {
		if len(m.flows) >= muxMaxFlows {
			return p // too many to remember: new ones are not kept apart
		}
		e = &muxEntry{began: now}
		m.flows[k] = e
	}
	e.port = p
	e.last = now
	e.up += uint64(len(pkt))
	e.closing = e.closing || closing
	p.lastUse.Store(now.UnixNano())
	return p
}

// placed is where a packet that belongs to no connection yet goes: where the
// placer says, or to the active port.
func (m *tunMux) placed(place tunPlacer, pkt []byte) *tunPort {
	if place != nil {
		if p, ok := place(pkt); ok && (p == nil || !p.retired.Load()) {
			return p
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

// sweepLocked forgets the connections that are over. It is done as packets
// come, now and then, and before anyone is told of them.
func (m *tunMux) sweepLocked(now time.Time) {
	m.lastSweep = now
	for k, e := range m.flows {
		limit := muxIdleTCP
		if k.UDP {
			limit = muxIdleUDP
		} else if e.closing {
			limit = muxClosingTCP
		}
		if now.Sub(e.last) > limit || e.port.retired.Load() {
			delete(m.flows, k)
		}
	}
}

// inbound notes a packet from the tunnel: the answer of a connection p
// carries keeps it from being quiet, and the connection from being
// forgotten. Packets of no such connection -- a router solicitation from
// the far end's device, sent every half minute -- do neither: counted, they
// kept a client moved from alive for good.
func (m *tunMux) inbound(p *tunPort, pkt []byte, now time.Time) {
	k, b, ok := flowIn(pkt)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.flows[flowKey{UDP: k.UDP, Src: k.Dst, Dst: k.Src}]
	if e == nil || e.port != p {
		return
	}
	e.last = now
	e.down += uint64(len(pkt))
	e.closing = e.closing || closes(k.UDP, b)
	p.lastUse.Store(now.UnixNano())
}

// each gives f every connection carried as packets.
func (m *tunMux) each(f func(flowKey, muxEntry)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweepLocked(time.Now())
	for k, e := range m.flows {
		f(k, *e)
	}
}

// forget has the connections that are place their next packets as if those were their first.
func (m *tunMux) forget(are func(flowKey) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.flows, func(k flowKey, _ *muxEntry) bool { return are(k) })
}

// Flows counts the connections p carries.
func (m *tunMux) Flows(p *tunPort) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweepLocked(time.Now())
	n := 0
	for _, e := range m.flows {
		if e.port == p {
			n++
		}
	}
	return n
}

// ReadPacket is the next packet for this port's client, or none once it is
// woken.
func (p *tunPort) ReadPacket() ([]byte, error) {
	if p.prev != nil {
		p.m.put(p.prev)
		p.prev = nil
	}
	select {
	case bp := <-p.in:
		p.prev = bp
		return *bp, nil
	default:
	}
	select {
	case bp := <-p.in:
		p.prev = bp
		return *bp, nil
	case <-p.wake:
		return nil, relay.ErrNoPacket
	}
}

// WakeRead ends the wait of a ReadPacket under way, or of the next
// (relay.ReadWaker): the stream client makes a session that ended again
// once the loop reading the port has seen it end.
func (p *tunPort) WakeRead() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// WritePacket hands a packet from the tunnel to the device.
func (p *tunPort) WritePacket(pkt []byte) error {
	p.m.inbound(p, pkt, time.Now())
	return p.m.write(pkt)
}

func (m *tunMux) write(pkt []byte) error {
	m.wmu.Lock()
	defer m.wmu.Unlock()
	return m.app.WritePacket(pkt)
}

// refuse has pkt answered as by a machine that has nothing there.
func (m *tunMux) refuse(pkt []byte) {
	if no := refusal(pkt); no != nil {
		_ = m.write(no)
	}
}

// Close does not close the device, which the other ports share.
func (p *tunPort) Close() error { return nil }

// LastUse is when something of p's connections last went either way.
func (p *tunPort) LastUse() time.Time { return time.Unix(0, p.lastUse.Load()) }

// closes says whether a packet that has b behind its IP header is the eop of its connection: a FIN or RST.
func closes(udp bool, b []byte) bool {
	return !udp && len(b) >= 14 && b[13]&(tcpFIN|tcpRST) != 0
}
