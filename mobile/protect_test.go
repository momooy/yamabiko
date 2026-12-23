// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"net"
	"strings"
	"sync"
	"testing"
)

// fakeProtector is a VpnService.protect that records what it was given.
type fakeProtector struct {
	mu    sync.Mutex
	fds   []int
	allow bool
}

func (f *fakeProtector) Protect(fd int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fds = append(f.fds, fd)
	return f.allow
}

func (f *fakeProtector) calls() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.fds...)
}

func TestProtectControlCalledForTCPAndUDP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()

	p := &fakeProtector{allow: true}
	d := net.Dialer{Control: protectControl(p)}
	for _, tc := range []struct{ network, addr string }{
		{"tcp", ln.Addr().String()},
		{"udp", udp.LocalAddr().String()},
	} {
		c, err := d.Dial(tc.network, tc.addr)
		if err != nil {
			t.Fatalf("dial %s: %v", tc.network, err)
		}
		c.Close()
	}
	fds := p.calls()
	if len(fds) != 2 {
		t.Fatalf("Protect called %d times, want 2 (tcp and udp)", len(fds))
	}
	for _, fd := range fds {
		if fd < 0 {
			t.Fatalf("Protect given fd %d", fd)
		}
	}
}

func TestProtectControlRefusalFailsTheDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	p := &fakeProtector{allow: false}
	d := net.Dialer{Control: protectControl(p)}
	c, err := d.Dial("tcp", ln.Addr().String())
	if err == nil {
		c.Close()
		t.Fatal("dial succeeded although protect refused the socket")
	}
	if !strings.Contains(err.Error(), "protect refused") {
		t.Fatalf("dial error %q does not say protect refused it", err)
	}
	if len(p.calls()) != 1 {
		t.Fatalf("Protect called %d times, want 1", len(p.calls()))
	}
}

func TestProtectControlNilProtector(t *testing.T) {
	if protectControl(nil) != nil {
		t.Fatal("protectControl(nil) is not nil: the iOS path would change")
	}
}

func TestStartTunnelProtectedNeedsAProtector(t *testing.T) {
	flow := flowFunc(func([]byte) {})
	if _, err := StartTunnelProtected("password = \"x\"\n", "", flow, nil); err == nil {
		t.Fatal("StartTunnelProtected with no protector did not fail")
	}
}

type flowFunc func([]byte)

func (f flowFunc) WritePacket(p []byte) { f(p) }
