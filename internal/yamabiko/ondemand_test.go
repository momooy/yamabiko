// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AFK-in-RL/yamabiko/internal/socks"
)

// pipeDialer is a tunnel's dialer that opens pipes.
type pipeDialer struct{ far chan net.Conn }

func (p pipeDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	near, far := net.Pipe()
	p.far <- far
	return near, nil
}

type fakeTunnels struct {
	opened, closed atomic.Int32
	takes          time.Duration // to come up; more than demandWait: it does not
	fail           error
	far            chan net.Conn
}

func (f *fakeTunnels) open(ctx context.Context) (*socksSession, string, error) {
	f.opened.Add(1)
	select {
	case <-time.After(f.takes):
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	if f.fail != nil {
		return nil, "", f.fail
	}
	return &socksSession{dialer: streamDialer{fallback: socks.Dialer(pipeDialer{f.far})}, close: func() { f.closed.Add(1) }}, "exit:1", nil
}

func newDemand(t *testing.T, f *fakeTunnels) *demandDialer {
	f.far = make(chan net.Conn, 100)
	ctx, stop := context.WithCancel(context.Background())
	d := &demandDialer{ctx: ctx, idle: time.Minute, logf: t.Logf, open: f.open}
	t.Cleanup(func() { stop(); d.tunnels.Wait() })
	return d
}

func (d *demandDialer) dial(t *testing.T) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "udp", "192.0.2.1:1")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fakeTunnels) want(t *testing.T, opened, closed int32) {
	t.Helper()
	synctest.Wait()
	if o, c := f.opened.Load(), f.closed.Load(); o != opened || c != closed {
		t.Fatalf("%d tunnels opened and %d closed, want %d and %d", o, c, opened, closed)
	}
}

func TestDemandOneTunnelForAllThatWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeTunnels{takes: 300 * time.Millisecond}
		d := newDemand(t, f)
		time.Sleep(time.Hour)
		f.want(t, 0, 0) // not used: none

		var wg sync.WaitGroup
		conns := make(chan net.Conn, 20)
		for range 20 {
			wg.Go(func() { conns <- d.dial(t) })
		}
		wg.Wait()
		f.want(t, 1, 0)

		// Held as long as any one is open, however quiet.
		for range 19 {
			(<-conns).Close()
		}
		time.Sleep(time.Hour)
		f.want(t, 1, 0)

		last := <-conns
		last.Close()
		last.Close() // twice counts once
		time.Sleep(59 * time.Second)
		f.want(t, 1, 0)
		time.Sleep(61 * time.Second)
		f.want(t, 1, 1)

		// And made again.
		d.dial(t).Close()
		f.want(t, 2, 1)
		// Used again and again with less than the limit between: kept.
		for range 10 {
			time.Sleep(50 * time.Second)
			d.dial(t).Close()
		}
		f.want(t, 2, 1)
	})
}

func TestDemandFailureIsToldAndTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeTunnels{fail: errors.New("no such exit")}
		d := newDemand(t, f)
		try := func() (time.Duration, error) {
			began := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := d.DialContext(ctx, "tcp", "192.0.2.1:1")
			if err == nil {
				t.Fatal("a connection by a tunnel that is not there")
			}
			return time.Since(began), err
		}
		if _, err := try(); !strings.Contains(err.Error(), "no such exit") {
			t.Fatal(err)
		}
		if took, _ := try(); took != 0 {
			t.Fatalf("failed after %v, want at once", took)
		}
		f.want(t, 1, 0)
		time.Sleep(demandPause)
		try()
		f.want(t, 2, 0)
		for range 10 {
			time.Sleep(demandPauseMost) // never longer than this
			try()
		}
		f.want(t, 12, 0)

		// An exit that says nothing.
		synctest.Wait()
		f.fail, f.takes = nil, time.Hour
		time.Sleep(demandPauseMost)
		if took, err := try(); took != 10*time.Second || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%v after %v", err, took)
		}
		time.Sleep(demandWait)
		if _, err := try(); !strings.Contains(err.Error(), "did not come up") && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}

		// It is back, and so is the short pause.
		time.Sleep(time.Minute)
		synctest.Wait()
		f.takes = 0
		d.dial(t).Close()
		synctest.Wait()
		if d.fails != 0 {
			t.Fatal("the failures are still counted")
		}
	})
}

func TestDemandHalfClosedConnectionDoesNotHoldForGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeTunnels{}
		d := newDemand(t, f)
		c := d.dial(t).(*demandConn)
		c.Conn = halfConn{c.Conn}
		far := <-f.far
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		// A far end that goes on sending is heard out.
		for range 5 {
			time.Sleep(50 * time.Second)
			go far.Write([]byte("x"))
			if _, err := c.Read(make([]byte, 1)); err != nil {
				t.Fatal(err)
			}
		}
		f.want(t, 1, 0)
		time.Sleep(4 * time.Minute)
		f.want(t, 1, 1)
	})
}

type halfConn struct{ net.Conn }

func (halfConn) CloseWrite() error { return nil }

func TestDemandEndsWithTheProxy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeTunnels{far: make(chan net.Conn, 1)}
		ctx, stop := context.WithCancel(context.Background())
		d := &demandDialer{ctx: ctx, idle: time.Minute, logf: t.Logf, open: f.open}
		d.dial(t)
		stop()
		d.tunnels.Wait()
		f.want(t, 1, 1)
		if _, err := d.DialContext(context.Background(), "tcp", "192.0.2.1:1"); err == nil {
			t.Fatal("a proxy that has ended still dials")
		}
	})
}

// Told that the network is back, a proxy does not sit out the pause that the
// exit's silence before had earned it.
func TestDemandCheckEndsThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeTunnels{fail: errors.New("no network")}
		d := newDemand(t, f)
		for range 6 {
			_, _ = d.DialContext(context.Background(), "tcp", "192.0.2.1:1")
			time.Sleep(demandPauseMost)
		}
		_, _ = d.DialContext(context.Background(), "tcp", "192.0.2.1:1")
		f.fail = nil
		if _, err := d.DialContext(context.Background(), "tcp", "192.0.2.1:1"); err == nil {
			t.Fatal("tried in the pause")
		}
		var rest Rest
		defer rest.join(d)()
		rest.Check()
		d.dial(t).Close()
	})
}
