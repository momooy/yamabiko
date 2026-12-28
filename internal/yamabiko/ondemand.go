// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/socks"
)

// The proxy mode with a tunnel that comes and goes with its use
// (ProxyOptions.IdleAfter).

// Variables for the tests, which cannot wait as a person can.
var (
	// demandWait is how long a tunnel is tried for before the connections that
	// wait for it are failed. Each of them gives up by itself before that
	// (socks.Server's own limit); the tunnel is tried on for those that follow.
	demandWait = 20 * time.Second
	// demandPause is how long connections are then failed at once, without the
	// exit being tried: this long after the first failure, twice as long after
	// each that follows, demandPauseMost at most. It is kept short, for a phone
	// that has just come back to a network not to wait on it.
	demandPause     = time.Second
	demandPauseMost = 10 * time.Second
)

func runOnDemand(parent context.Context, doc *conf.Doc, opt ProxyOptions, listen string, ready func(net.Addr)) error {
	if err := validateYamabikoDoc(doc); err != nil {
		return fmt.Errorf("invalid config: %v", err)
	}
	logf := opt.logf()
	access, err := socksAccess(doc)
	if err != nil {
		return err
	}
	access.Logf = logf
	ctx, stop := context.WithCancel(parent)
	defer stop()
	ln, err := listenTCP(ctx, listen)
	if err != nil {
		return err
	}
	defer ln.Close()

	d := &demandDialer{ctx: ctx, idle: opt.IdleAfter, logf: logf, open: func(ctx context.Context) (*socksSession, string, error) {
		// All of it each time: an exit given by name can have moved. The key is
		// derived once (pskFor).
		cfg, pre, logf, err := opt.prepare(doc)
		if err != nil {
			return nil, "", err
		}
		s, err := openSocksSession(ctx, doc, cfg, pre.addrs, opt.Rest, logf)
		return s, pre.addrs[0].String(), err
	}}
	defer d.tunnels.Wait() // each ends with ctx
	defer opt.Rest.join(d)()
	inbound := socks.NewServer(ln, d)
	if err := inbound.SetAccess(access); err != nil {
		return err
	}
	if ready != nil {
		ready(ln.Addr())
	}
	logf("yamabiko: SOCKS5/HTTP inbound on %s; the tunnel is made when it is used and closed after %v without use", listen, opt.IdleAfter)
	err = inbound.Run(ctx)
	stop()
	if parent.Err() != nil {
		return nil
	}
	if err == nil {
		err = errors.New("SOCKS/HTTP server stopped unexpectedly")
	}
	return err
}

// demandDialer is a socks.Dialer that has a tunnel while there is use for it.
type demandDialer struct {
	ctx  context.Context // the proxy's: every tunnel ends with it
	idle time.Duration
	logf func(string, ...any)
	open func(context.Context) (*socksSession, string, error) // and the exit's address, for the log

	tunnels sync.WaitGroup // those not wholly closed yet

	mu      sync.Mutex
	cur     *demandTunnel // the one new connections go by; nil: none
	fails   int           // tunnels that did not come up since the last that did
	retryAt time.Time     // no tunnel is tried before
	lastErr error         // what the last of them said
}

// SetResting implements rester: without a tunnel there is nothing to rest.
func (d *demandDialer) SetResting(bool) {}

// Check implements rester: the network is another than the one the exit did
// not answer on, or back, and the next connection tries the exit at once.
func (d *demandDialer) Check() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fails, d.retryAt = 0, time.Time{}
}

// listenTCP is net.Listen without the kernel's keepalives on the loopback,
// where no far end is ever gone without a word: every connection a phone holds
// open through the proxy would have them wake it four times a minute.
func listenTCP(ctx context.Context, listen string) (net.Listener, error) {
	var lc net.ListenConfig
	if ap, err := netip.ParseAddrPort(listen); err == nil && ap.Addr().IsLoopback() {
		lc.KeepAlive = -1
	}
	return lc.Listen(ctx, "tcp", listen)
}

// demandTunnel is one tunnel, from the connection that asked for it on.
type demandTunnel struct {
	ready   chan struct{} // closed when it is up, or has failed
	session *socksSession // when it is up
	err     error         // when it has failed
	stop    context.CancelFunc
	users   int       // connections that hold it, those waiting for it included
	quiet   time.Time // since when it has had none
}

// take is the tunnel to go by, held for the caller, and made if there is none.
func (d *demandDialer) take() (*demandTunnel, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil {
		return nil, net.ErrClosed
	}
	if d.cur == nil {
		if time.Now().Before(d.retryAt) {
			return nil, d.lastErr
		}
		ctx, stop := context.WithCancel(d.ctx)
		d.cur = &demandTunnel{ready: make(chan struct{}), stop: stop}
		d.tunnels.Add(1)
		go d.run(ctx, d.cur)
	}
	d.cur.users++
	return d.cur, nil
}

func (d *demandDialer) release(t *demandTunnel) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t.users--; t.users == 0 {
		t.quiet = time.Now()
	}
}

// run is a tunnel's life: made, kept while it is used, closed.
func (d *demandDialer) run(ctx context.Context, t *demandTunnel) {
	defer d.tunnels.Done()
	defer t.stop()

	began := time.Now()
	limit := time.AfterFunc(demandWait, t.stop)
	session, exit, err := d.open(ctx)
	if !limit.Stop() && err == nil && d.ctx.Err() == nil { // up in the moment it was given up
		session.close()
		err = context.Canceled
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			err = fmt.Errorf("the tunnel did not come up in %v", demandWait)
		}
		d.mu.Lock()
		d.cur, d.lastErr, t.err = nil, err, err
		pause := min(demandPause<<min(d.fails, 10), demandPauseMost)
		d.fails++
		d.retryAt = time.Now().Add(pause)
		d.mu.Unlock()
		if d.ctx.Err() == nil {
			d.logf("yamabiko: no tunnel to the exit: %v; tried again when it is next used, in %v at the earliest", err, pause)
		}
		close(t.ready)
		return
	}
	defer session.close()

	d.mu.Lock()
	d.fails = 0
	t.session, t.quiet = session, time.Now() // for one that has no user left
	d.mu.Unlock()
	d.logf("yamabiko: the tunnel to the exit %s is up, after %v", exit, time.Since(began).Round(time.Millisecond))
	close(t.ready)

	look := time.NewTimer(d.idle)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
		d.mu.Lock()
		left := d.idle // looked at again after this long: nothing is timed while it is used
		if t.users == 0 {
			if left = d.idle - time.Since(t.quiet); left <= 0 {
				d.cur = nil // the next connection makes another
				d.mu.Unlock()
				d.logf("yamabiko: the tunnel to the exit %s has carried nothing for %v: closed until it is used", exit, d.idle)
				return
			}
		}
		d.mu.Unlock()
		look.Reset(left)
	}
}

// DialContext implements socks.Dialer.
func (d *demandDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	t, err := d.take()
	if err != nil {
		return nil, err
	}
	select {
	case <-t.ready:
		err = t.err
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err == nil {
		var c net.Conn
		if c, err = t.session.dialer.DialContext(ctx, network, addr); err == nil {
			return &demandConn{Conn: c, release: sync.OnceFunc(func() { d.release(t) }), linger: d.idle}, nil
		}
	}
	d.release(t)
	return nil, err
}

// demandConn is a proxied connection that holds its tunnel until it is closed.
type demandConn struct {
	net.Conn
	release func()
	linger  time.Duration

	mu   sync.Mutex
	half *time.Timer // once the client has said all it will
}

// CloseWrite passes on that the client has said all it will. What it is then
// still sent it gets; but a far end that says nothing more and does not close
// either would hold the connection, and with it the tunnel, for good.
func (c *demandConn) CloseWrite() error {
	cw, ok := c.Conn.(interface{ CloseWrite() error })
	if !ok {
		return c.Close()
	}
	c.mu.Lock()
	if c.half == nil {
		c.half = time.AfterFunc(c.linger, func() { _ = c.Close() })
	}
	c.mu.Unlock()
	return cw.CloseWrite()
}

func (c *demandConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mu.Lock()
		if c.half != nil && c.half.Stop() {
			c.half.Reset(c.linger)
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *demandConn) Close() error {
	c.mu.Lock()
	if c.half != nil {
		c.half.Stop()
	}
	c.mu.Unlock()
	defer c.release()
	return c.Conn.Close()
}
