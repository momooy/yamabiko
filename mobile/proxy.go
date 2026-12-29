// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/AFK-in-RL/yamabiko/internal/yamabiko"
)

// startWait is how long Start waits for the tunnel and the proxy to come up.
const startWait = 20 * time.Second

// Protector keeps one of this program's own sockets outside the adapter, on
// a system that does not do so by itself: Android's VpnService.protect. It
// is called with the socket's file descriptor before the socket connects,
// for every socket the proxy opens towards the exit. Returning false
// fails that connection rather than letting it ride in the tunnel.
type Protector interface {
	Protect(fd int) bool
}

// protectControl is a Protector as the net.Dialer.Control a proxy's
// sockets are opened through.
func protectControl(p Protector) func(network, address string, c syscall.RawConn) error {
	return protectControlLog(p, log.Printf)
}

// protectControlLog is protectControl, telling logf of what was refused.
func protectControlLog(p Protector, logf func(string, ...any)) func(network, address string, c syscall.RawConn) error {
	if p == nil {
		return nil
	}
	return func(network, address string, c syscall.RawConn) error {
		var refused bool
		err := c.Control(func(fd uintptr) {
			refused = !p.Protect(int(fd))
		})
		if err != nil {
			logf("yamabiko: protect: %s socket to %s: %v", network, address, err)
			return err
		}
		if refused {
			err = fmt.Errorf("protect refused the %s socket to %s: it would ride in the tunnel", network, address)
			logf("yamabiko: %v", err)
			return err
		}
		return nil
	}
}

// Logger takes what a Proxy says, a line a call and without a time. It is
// called from several goroutines at once, and is not to call the Proxy.
type Logger interface {
	Log(line string)
}

// Proxy is one proxy: a tunnel to one exit, and the address on this device
// that sends what it is given through it. Any number run at once, each with a
// configuration that names a socks-listen of its own; each is started, stopped
// and asked by itself, and one that fails or stops touches no other.
//
// A Proxy that has ended, or was stopped, can be started again.
type Proxy struct {
	logf func(format string, args ...any) // nil: the standard logger, as the command does
	rest yamabiko.Rest

	mu        sync.Mutex
	cancel    context.CancelFunc
	done      chan struct{} // closed when the proxy has returned
	listening string
	lastErr   string
}

// NewProxy is a proxy that is not running yet. What it says goes to l, and is
// not in Logs; l must not be nil.
func NewProxy(l Logger) (*Proxy, error) {
	if l == nil {
		return nil, errors.New("no logger was given")
	}
	return &Proxy{logf: func(format string, args ...any) { l.Log(fmt.Sprintf(format, args...)) }}, nil
}

// CheckProxy says what is wrong with a configuration for a Proxy, or for
// Start, without starting it: it opens no socket, resolves no name and derives
// no key. The error may quote the configuration, password and all.
func CheckProxy(config string) error { return yamabiko.CheckProxy([]byte(config)) }

// Start is the package's Start for this proxy.
func (x *Proxy) Start(config string) error { return x.start(config, nil, 0) }

// StartProtected is the package's StartProtected for this proxy. p must not
// be nil.
func (x *Proxy) StartProtected(config string, p Protector) error {
	if p == nil {
		return errors.New("no protector was given")
	}
	return x.start(config, p, 0)
}

// StartOnDemand is StartProtected for a proxy that is there to be chosen and
// may not be used for days. It returns as soon as the address is listened on,
// and leaves the exit alone: the first connection makes the tunnel, and once
// it has carried none for idleSeconds the tunnel is closed, until the next.
// While there is no tunnel, no socket is opened towards the exit and no timer
// runs. An exit that cannot be reached is no error here: the connections given
// to the proxy fail, and the log says why.
func (x *Proxy) StartOnDemand(config string, p Protector, idleSeconds int) error {
	if p == nil {
		return errors.New("no protector was given")
	}
	if idleSeconds <= 0 {
		return errors.New("idleSeconds must be more than 0")
	}
	return x.start(config, p, time.Duration(idleSeconds)*time.Second)
}

func (x *Proxy) start(config string, p Protector, idle time.Duration) error {
	x.mu.Lock()
	if x.cancel != nil {
		x.mu.Unlock()
		return errors.New("a proxy is running already: stop it first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	x.cancel, x.done, x.listening, x.lastErr = cancel, done, "", ""
	x.mu.Unlock()

	ready := make(chan string, 1)
	failed := make(chan error, 1)
	control := protectControl(p)
	if x.logf != nil {
		control = protectControlLog(p, x.logf)
	}
	go func() {
		defer cancel()
		err := yamabiko.RunProxyWith(ctx, []byte(config), yamabiko.ProxyOptions{Control: control, Logf: x.logf, IdleAfter: idle, Rest: &x.rest},
			func(a net.Addr) { ready <- a.String() })
		x.mu.Lock()
		if x.done == done { // not stopped and started again meanwhile
			x.cancel, x.listening = nil, ""
			if err != nil {
				x.lastErr = err.Error()
			}
		}
		x.mu.Unlock()
		failed <- err
		close(done)
	}()

	timeout := time.NewTimer(startWait)
	defer timeout.Stop()
	select {
	case at := <-ready:
		x.mu.Lock()
		if x.done == done && x.cancel != nil {
			x.listening = at
		}
		x.mu.Unlock()
		return nil
	case err := <-failed:
		if err == nil {
			err = errors.New("the proxy ended before it was listening")
		}
		return err
	case <-timeout.C:
		cancel()
		<-done
		return errors.New("the tunnel did not come up in " + startWait.String())
	}
}

// Stop ends the proxy and returns when it has ended, its address free again.
// It does nothing when the proxy is not running. A Start under way returns an
// error.
func (x *Proxy) Stop() {
	x.mu.Lock()
	cancel, done := x.cancel, x.done
	x.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// SetResting says whether the tunnel is to rest: for a phone whose screen is
// off. It stays up, and what is sent and what arrives goes through as it
// comes; but with nothing to carry it wakes the phone once in most of a
// minute, and not many times a second. What the carrier's address translator
// forgets the tunnel for sooner than that arrives with the next such time.
// It holds for tunnels yet to come, and when the proxy is started again.
func (x *Proxy) SetResting(on bool) { x.rest.Set(on) }

// Check has the tunnel see at once whether it still carries, and be made again
// if it does not: for when the screen comes on, or the system says that the
// network is another. It returns at once, and costs one question when all is
// well.
func (x *Proxy) Check() { x.rest.Check() }

// Wait returns when the proxy has ended, by itself or by Stop; at once when it
// is not running.
func (x *Proxy) Wait() {
	x.mu.Lock()
	done := x.done
	x.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Running reports whether the proxy is running or being started.
func (x *Proxy) Running() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.cancel != nil
}

// Listening is the address the proxy listens on (SOCKS5 and HTTP CONNECT), or
// nothing when it is not running.
func (x *Proxy) Listening() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.listening
}

// LastError says why the proxy last ended by itself, or nothing if it has not.
func (x *Proxy) LastError() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.lastErr
}
