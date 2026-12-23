// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/relay"
)

// recordingControl is a TunnelOptions.Control that records the sockets it
// was given, as Android's VpnService.protect would be.
type recordingControl struct {
	mu       sync.Mutex
	networks []string
	refuse   bool
}

func (r *recordingControl) control(network, address string, c syscall.RawConn) error {
	r.mu.Lock()
	r.networks = append(r.networks, network)
	r.mu.Unlock()
	if r.refuse {
		return errors.New("protect refused")
	}
	return nil
}

func (r *recordingControl) calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.networks...)
}

func loopbackTCP(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return ln
}

// The dialer direct connections leave by carries the tunnel's Control, and
// a refusal fails the connection.
func TestOutsideDialerForCarriesControl(t *testing.T) {
	ln := loopbackTCP(t)

	rec := &recordingControl{}
	c, err := outsideDialerFor(rec.control).DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial out: %v", err)
	}
	c.Close()
	if got := rec.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "tcp") {
		t.Fatalf("Control called with %v, want one tcp call", got)
	}

	refusing := &recordingControl{refuse: true}
	if c, err := outsideDialerFor(refusing.control).DialContext(context.Background(), "tcp", ln.Addr().String()); err == nil {
		c.Close()
		t.Fatal("dial out succeeded although protect refused the socket")
	}

	if outsideDialerFor(nil) != outsideDialer {
		t.Fatal("outsideDialerFor(nil) is not the shared dialer: the iOS path would change")
	}
}

// The relay's own sockets -- the UDP session to the server and the TCP
// stream to it -- are opened through Config.Control, which RunTunnel now
// fills from TunnelOptions.Control. A refusal fails both.
func TestRelaySocketsGoThroughControl(t *testing.T) {
	ln := loopbackTCP(t)

	// TCP stream to the server.
	rec := &recordingControl{}
	dial := relay.StreamDialerControl(ln.Addr().String(), nil, rec.control)
	c, err := dial(context.Background())
	if err != nil {
		t.Fatalf("stream dial: %v", err)
	}
	c.Close()
	if got := rec.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "tcp") {
		t.Fatalf("Control called with %v, want one tcp call", got)
	}

	refusing := &recordingControl{refuse: true}
	if c, err := relay.StreamDialerControl(ln.Addr().String(), nil, refusing.control)(context.Background()); err == nil {
		c.Close()
		t.Fatal("stream dial succeeded although protect refused the socket")
	}

	// UDP probe of a node (the checks of exits and nodes): the socket is
	// opened through Control, and a refusal is the probe's error.
	probeRec := &recordingControl{}
	cfg := relay.Config{PSK: pskFor("protect-test"), MaxWire: 1452, Control: probeRec.control}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, _ = relay.Probe(ctx, "127.0.0.1:9", cfg, "udp", nil) // nothing answers; the dial is what matters
	cancel()
	if got := probeRec.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "udp") {
		t.Fatalf("probe Control called with %v, want one udp call", got)
	}

	probeRefusing := &recordingControl{refuse: true}
	cfg.Control = probeRefusing.control
	_, err = relay.Probe(context.Background(), "127.0.0.1:9", cfg, "udp", nil)
	if err == nil || !strings.Contains(err.Error(), "protect refused") {
		t.Fatalf("probe with refusing protect: err = %v, want the refusal", err)
	}
}
