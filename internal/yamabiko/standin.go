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

// toItsName opens a connection to what a program has at, a stand-in, for. If the name's addresses
// are not known yet it begins by the name, and else, or where the exit takes none, it goes to one
// of them.
func (r *streamRouter) toItsName(ctx context.Context, network string, s names.Stand, at netip.AddrPort) (net.Conn, error) {
	toOne := func(ctx context.Context) (net.Conn, error) {
		return eachOf(ctx, s, at.Port(), func(to netip.AddrPort) (net.Conn, error) {
			if r.elsewhere(to.Addr()) {
				return r.system.DialContext(ctx, network, to.String())
			}
			return r.opens(network, to.String())
		})
	}
	if _, known := s.Known(); !known && s.Inside && network[0] == 't' {
		if o, ok := r.openerAt(at.Addr()).(namedOpener); ok && o.NamesAvailable() {
			if c, err := o.OpenNamed(s.Resolver, net.JoinHostPort(s.Name, strconv.Itoa(int(at.Port())))); err == nil {
				return newBegun(c, toOne), nil
			}
		}
	}
	return toOne(ctx)
}

// eachOf has dial try the addresses of a stand-in's name, once they are known, until one is
// connected to.
func eachOf(ctx context.Context, s names.Stand, port uint16, dial func(to netip.AddrPort) (net.Conn, error)) (net.Conn, error) {
	err := errNoAddress
	for _, a := range s.Addrs(ctx) {
		if !a.Is4() || a.IsUnspecified() || names.StandIns.Contains(a) {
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
// begins again by the answer that the program asked for, with what was written so far.
type begun struct {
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
	maxSent  = 64 << 10 // a program that writes more waits until it is sure
	againFor = 10 * time.Second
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
		if _, err := b.c.Read(nil); relay.NoAddress(err) {
			ctx, cancel := context.WithTimeout(b.ctx, againFor)
			c, _ = b.again(ctx)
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

func closeWrite(c net.Conn) {
	if half, ok := c.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	}
}

func (b *begun) isSure() bool {
	select {
	case <-b.sure:
		return true
	default:
		return false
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
	if !b.isSure() && len(b.sent)+len(p) <= maxSent {
		defer b.mu.Unlock()
		b.sent = append(b.sent, p...)
		_, _ = b.c.Write(p) // if it has failed, who reads finds why
		return len(p), nil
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
