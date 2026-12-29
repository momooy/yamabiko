// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/relay"
)

// recordingControl is a ProxyOptions.Control that records the sockets it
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

// The relay's own sockets to the server are opened through Config.Control,
// which RunProxyWith fills from ProxyOptions.Control. A refusal fails them.
func TestRelaySocketsGoThroughControl(t *testing.T) {
	// UDP probe of a node (the checks of exits and nodes): the socket is
	// opened through Control, and a refusal is the probe's error.
	probeRec := &recordingControl{}
	cfg := relay.Config{PSK: pskFor("protect-test"), MaxWire: 1452, Control: probeRec.control}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, _ = relay.Probe(ctx, "127.0.0.1:9", cfg) // nothing answers; the dial is what matters
	cancel()
	if got := probeRec.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "udp") {
		t.Fatalf("probe Control called with %v, want one udp call", got)
	}

	probeRefusing := &recordingControl{refuse: true}
	cfg.Control = probeRefusing.control
	_, err := relay.Probe(context.Background(), "127.0.0.1:9", cfg)
	if err == nil || !strings.Contains(err.Error(), "protect refused") {
		t.Fatalf("probe with refusing protect: err = %v, want the refusal", err)
	}
}
