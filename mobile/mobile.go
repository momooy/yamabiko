// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mobile is yamabiko's proxy mode behind the few calls a phone
// application makes: start it with a configuration, ask how it is doing, stop
// it. It is written to be bound with gomobile (the calls take and return only
// strings, numbers and errors), and it is the same code the command runs:
// yamabiko.RunProxy.
//
// One proxy runs at a time. It opens no adapter and changes nothing of the
// system: the application sends its own traffic to the address it listens on.
package mobile

import (
	"context"
	"errors"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/version"
	"github.com/AFK-in-RL/yamabiko/internal/yamabiko"
)

// startWait is how long Start waits for the tunnel and the proxy to come up.
const startWait = 20 * time.Second

var state struct {
	sync.Mutex
	cancel    context.CancelFunc
	done      chan struct{} // closed when the proxy has returned
	listening string
	lastErr   string
}

// Start runs the proxy the configuration describes (yamabiko's own TOML, with
// socks-listen set) and returns once it is listening. It returns an error,
// and leaves nothing running, if the configuration is wrong, if a proxy is
// running already, or if the tunnel has not come up within twenty seconds.
func Start(config string) error {
	return start(config, nil)
}

// StartProtected is Start inside an application that is itself the system's
// VPN and is not kept outside its own adapter (Android's VpnService, as in a
// Clash client that runs this proxy beside its own engine): every socket the
// proxy opens towards the exit is first given to p.Protect, and a refusal
// fails that connection rather than letting it loop into the adapter. p must
// not be nil.
func StartProtected(config string, p Protector) error {
	if p == nil {
		return errors.New("no protector was given")
	}
	return start(config, p)
}

func start(config string, p Protector) error {
	state.Lock()
	if state.cancel != nil {
		state.Unlock()
		return errors.New("a proxy is running already: stop it first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	state.cancel, state.done, state.listening, state.lastErr = cancel, done, "", ""
	state.Unlock()

	ready := make(chan string, 1)
	failed := make(chan error, 1)
	go func() {
		err := yamabiko.RunProxyWith(ctx, []byte(config), yamabiko.ProxyOptions{Control: protectControl(p)},
			func(a net.Addr) { ready <- a.String() })
		state.Lock()
		if state.done == done { // not stopped and started again meanwhile
			state.cancel, state.listening = nil, ""
			if err != nil {
				state.lastErr = err.Error()
			}
		}
		state.Unlock()
		failed <- err
		close(done)
	}()

	select {
	case at := <-ready:
		state.Lock()
		if state.done == done {
			state.listening = at
		}
		state.Unlock()
		return nil
	case err := <-failed:
		if err == nil {
			err = errors.New("the proxy ended before it was listening")
		}
		return err
	case <-time.After(startWait):
		cancel()
		<-done
		return errors.New("the tunnel did not come up in " + startWait.String())
	}
}

// Stop ends the proxy and returns when it has ended. It does nothing when
// none is running.
func Stop() {
	state.Lock()
	cancel, done := state.cancel, state.done
	state.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// Running reports whether a proxy is running.
func Running() bool {
	state.Lock()
	defer state.Unlock()
	return state.cancel != nil
}

// Listening is the address the proxy listens on (SOCKS5 and HTTP CONNECT), or
// nothing when none is running.
func Listening() string {
	state.Lock()
	defer state.Unlock()
	return state.listening
}

// LastError says why the proxy last ended by itself, or nothing if it has not.
func LastError() string {
	state.Lock()
	defer state.Unlock()
	return state.lastErr
}

// Version is the release, the wire protocol and what does the error
// correction's arithmetic on this processor.
func Version() string { return version.String("yamabiko") }

// logs keeps the last of what the client logged, for an application that has
// no terminal to show it on.
var logs struct {
	sync.Mutex
	lines []string
}

const keepLines = 500

type logSink struct{}

func (logSink) Write(p []byte) (int, error) {
	logs.Lock()
	logs.lines = append(logs.lines, strings.TrimRight(string(p), "\n"))
	if over := len(logs.lines) - keepLines; over > 0 {
		logs.lines = append(logs.lines[:0], logs.lines[over:]...)
	}
	logs.Unlock()
	return len(p), nil
}

func init() { log.SetOutput(logSink{}) }

// Logs returns what the client has logged since the last call, a line each,
// and forgets it; the last 500 lines are kept between calls.
func Logs() string {
	logs.Lock()
	defer logs.Unlock()
	out := strings.Join(logs.lines, "\n")
	logs.lines = logs.lines[:0]
	return out
}
