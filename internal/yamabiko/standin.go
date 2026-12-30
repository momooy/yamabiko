// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/ferry"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// What a program opens to an address that stands for a name (names/stand.go).

// namedOpener is a transport that opens streams by a name (relay.Client.OpenNamed).
type namedOpener interface {
	NamesAvailable() bool
	OpenNamed(resolver netip.AddrPort, addr string) (net.Conn, error)
}

// standsFor is names.Desk.Stand.
type standsFor func(netip.Addr) (names.Stand, bool)

var errNoAddress = errors.New("the name has no address")

// toItsName opens k, a connection to a stand-in, to what the program has that for. If the name's addresses
// are not known yet it begins by the name, and else, or where the exit takes none, it goes to one
// of them. By a rule about addresses that may be another way than it began: it begins again there, then.
func (r *streamRouter) toItsName(ctx context.Context, network string, s names.Stand, k flowKey) (net.Conn, error) {
	toOne := func(ctx context.Context) (net.Conn, error) {
		return eachOf(ctx, s, k.Dst.Port(), func(to netip.AddrPort) (net.Conn, error) {
			k := k
			k.Dst = to
			if d := r.elsewhere(k); d != nil {
				return d.DialContext(ctx, network, to.String())
			}
			return r.opens(k, to)
		})
	}
	if _, known := s.Known(); !known && s.Inside && !k.UDP {
		if o, ok := r.openerAt(k, k.Dst.Addr()).(namedOpener); ok && o.NamesAvailable() {
			if c, err := o.OpenNamed(s.Resolver, net.JoinHostPort(s.Name, strconv.Itoa(int(k.Dst.Port())))); err == nil {
				b := newBegun(c, toOne)
				if s.ByAddress {
					b.known, b.other = s.WhenKnown(), func() bool { return r.elseThan(o, s, k) }
				}
				return b, nil
			}
		}
	}
	return toOne(ctx)
}

// elseThan says whether k, which o has opened by its name, s, goes another way by its address.
func (r *streamRouter) elseThan(o namedOpener, s names.Stand, k flowKey) bool {
	addrs, _ := s.Known()
	for _, a := range addrs {
		if standable(a) {
			k.Dst = netip.AddrPortFrom(a, k.Dst.Port())
			return r.elsewhere(k) != nil || r.openerAt(k, a) != any(o)
		}
	}
	return false
}

// standable says whether something can be connected to at a, which a name's answer has.
func standable(a netip.Addr) bool {
	return a.Is4() && !a.IsUnspecified() && !names.StandIns.Contains(a)
}

// eachOf has dial try the addresses of a stand-in's name, once they are known, until one is
// connected to.
func eachOf(ctx context.Context, s names.Stand, port uint16, dial func(to netip.AddrPort) (net.Conn, error)) (net.Conn, error) {
	err := errNoAddress
	for _, a := range s.Addrs(ctx) {
		if !standable(a) {
			continue
		}
		var c net.Conn
		if c, err = dial(netip.AddrPortFrom(a, port)); err == nil {
			return c, nil
		}
	}
	return nil, err
}

// toNames has a dialer take a stand-in for one of the addresses of its name.
type toNames struct {
	netstack.Dialer
	stand standsFor
}

func (d toNames) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if at, err := netip.ParseAddrPort(addr); err == nil {
		if s, ok := d.stand(at.Addr()); ok {
			return eachOf(ctx, s, at.Port(), func(to netip.AddrPort) (net.Conn, error) { return d.Dialer.DialContext(ctx, network, to.String()) })
		}
	}
	return d.Dialer.DialContext(ctx, network, addr)
}

// begun is a connection that began by a name before it was known here where that is. Where the exit
// finds no address for it on the internet it has connected to nothing (relay.NoAddress): then it
// begins again by the answer that the program asked for, with what was written so far. So it does where
// other says, once that is known, that it goes another way: the program has been given nothing till then.
type begun struct {
	known <-chan struct{}
	other func() bool // nil: it goes this way whatever its address is
	again func(context.Context) (net.Conn, error)
	ctx   context.Context
	stop  context.CancelFunc
	once  sync.Once // settle
	sure  chan struct{}

	mu     sync.Mutex
	c      net.Conn
	sent   []byte // what was written, until it is sure
	ended  bool   // and that it was all
	closed bool
}

const (
	maxSent  = 64 << 10 // of more there is backpressure: a program that writes it waits until it is sure
	againFor = 10 * time.Second
	knownIn  = 2 * time.Second // what a site has said waits for its address no longer
)

func newBegun(c net.Conn, again func(context.Context) (net.Conn, error)) *begun {
	b := &begun{c: c, again: again, sure: make(chan struct{})}
	b.ctx, b.stop = context.WithCancel(context.Background())
	return b
}

// settle waits for the first that comes of it, and has it begin again if that is that there is no
// address. It is for who reads.
func (b *begun) settle() {
	b.once.Do(func() {
		defer b.stop()
		var c net.Conn
		if b.isElsewhere() {
			ctx, cancel := context.WithTimeout(b.ctx, againFor)
			var err error
			if c, err = b.again(ctx); err != nil {
				c = nowhere{b.c, err}
			}
			cancel()
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if c != nil {
			b.c = c
			if len(b.sent) > 0 {
				_, _ = c.Write(b.sent) // if it cannot be, the next Read says so
			}
			if b.ended {
				closeWrite(c)
			}
			if b.closed {
				_ = c.Close()
			}
		}
		b.sent = nil
		close(b.sure)
	})
}

// nowhere is a connection that was not to be made: whoever reads is told so, and not that it is over, as it may be.
type nowhere struct {
	net.Conn
	why error
}

func (c nowhere) Read([]byte) (int, error) { return 0, c.why }

// isElsewhere waits until something has come of it, and says whether it is to begin again.
func (b *begun) isElsewhere() bool {
	if b.other == nil {
		_, err := b.c.Read(nil)
		return relay.NoAddress(err)
	}
	first, c := make(chan error, 1), b.c // which settle may have changed by the time that this begins
	go func() { _, err := c.Read(nil); first <- err }()
	var err error
	came := false
	select {
	case err = <-first:
		if came = true; relay.NoAddress(err) {
			return true
		}
		select { // it was asked before this began, and is here as soon, or was lost on its way
		case <-b.known:
		case <-time.After(knownIn):
			return false
		case <-b.ctx.Done():
			return false
		}
	case <-b.known:
	case <-b.ctx.Done():
	}
	if b.ctx.Err() == nil && b.other() {
		ferry.Cut(b.c)
		return true
	}
	if !came {
		err = <-first
	}
	return relay.NoAddress(err)
}

func closeWrite(c net.Conn) {
	if half, ok := c.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	}
}

// by is what it goes by now.
func (b *begun) by() net.Conn {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.c
}

func (b *begun) Read(p []byte) (int, error) {
	b.settle()
	return b.by().Read(p)
}

// WaitRead is ferry.Waiter's.
func (b *begun) WaitRead() bool {
	b.settle()
	return ferry.Wait(b.by())
}

func (b *begun) Write(p []byte) (int, error) {
	b.mu.Lock()
	select {
	case <-b.sure:
	default:
		if len(b.sent)+len(p) <= maxSent {
			defer b.mu.Unlock()
			b.sent = append(b.sent, p...)
			_, _ = b.c.Write(p) // if it has failed, who reads finds why
			return len(p), nil
		}
	}
	b.mu.Unlock()
	<-b.sure
	return b.by().Write(p)
}

func (b *begun) CloseWrite() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ended = true
	closeWrite(b.c)
	return nil
}

func (b *begun) Close() error { return b.end(net.Conn.Close) }

// Cut is ferry.Cut's.
func (b *begun) Cut() { _ = b.end(func(c net.Conn) error { ferry.Cut(c); return nil }) }

func (b *begun) end(how func(net.Conn) error) error {
	b.stop()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return how(b.c)
}

func (b *begun) LocalAddr() net.Addr                { return b.by().LocalAddr() }
func (b *begun) RemoteAddr() net.Addr               { return b.by().RemoteAddr() }
func (b *begun) SetDeadline(t time.Time) error      { return b.by().SetDeadline(t) }
func (b *begun) SetReadDeadline(t time.Time) error  { return b.by().SetReadDeadline(t) }
func (b *begun) SetWriteDeadline(t time.Time) error { return b.by().SetWriteDeadline(t) }
