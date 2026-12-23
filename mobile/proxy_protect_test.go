// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/sizing"
)

// ownAddr is an address of this host that is not its loopback: an exit opens
// no connection to its own loopback.
func ownAddr(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("this host has no address but its loopback")
	return ""
}

// freeTCP is a loopback address with a port nothing listens on just now.
func freeTCP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// testExit is an exit that takes streams, with no adapter, and a page behind
// it. It returns the exit's UDP address and the page's URL.
func testExit(t *testing.T, password, page string) (string, string) {
	t.Helper()
	site, err := net.Listen("tcp", net.JoinHostPort(ownAddr(t), "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { site.Close() })
	go http.Serve(site, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, page) }))

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	sink, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sink.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); conn.Close(); <-done })
	srv := relay.NewServer(conn, sink.LocalAddr().(*net.UDPAddr), relay.Config{
		PSK: crypto.DerivePSK(password), Win: sizing.Window{}, MaxWire: 1452, Policy: sizing.Auto, Streams: true,
	})
	go func() { _ = srv.Run(ctx); close(done) }()
	return conn.LocalAddr().String(), "http://" + site.Addr().String() + "/"
}

// The proxy an Android VPN application runs inside itself gives its own
// sockets to the protector, and still carries what it is given.
func TestStartProtectedProtectsTheWire(t *testing.T) {
	const password = "only for this test"
	page := strings.Repeat("the page behind the exit.\n", 100)
	exit, pageURL := testExit(t, password, page)

	p := &fakeProtector{allow: true}
	config := fmt.Sprintf("password = %q\nexits = [\"test=%s\"]\nsocks-listen = \"%s\"\n[obfs]\nenabled = false\n", password, exit, freeTCP(t))
	if err := StartProtected(config, p); err != nil {
		t.Fatalf("StartProtected: %v", err)
	}
	t.Cleanup(Stop)
	if !Running() || Listening() == "" {
		t.Fatalf("not running after StartProtected: running=%v listening=%q", Running(), Listening())
	}
	if len(p.calls()) == 0 {
		t.Fatal("the proxy came up without giving any socket to the protector")
	}

	proxy, _ := url.Parse("socks5://" + Listening())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}, Timeout: 10 * time.Second}
	resp, err := client.Get(pageURL)
	if err != nil {
		t.Fatalf("fetch through the proxy: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != page {
		t.Fatalf("fetch through the proxy: %d bytes, err %v; want the page", len(body), err)
	}
}

// A protector that refuses keeps the proxy from coming up: nothing goes out
// unprotected.
func TestStartProtectedRefusedDoesNotComeUp(t *testing.T) {
	const password = "only for this test"
	exit, _ := testExit(t, password, "x")
	p := &fakeProtector{allow: false}
	config := fmt.Sprintf("password = %q\nexits = [\"test=%s\"]\nsocks-listen = \"%s\"\n[obfs]\nenabled = false\n", password, exit, freeTCP(t))
	err := StartProtected(config, p)
	if err == nil {
		Stop()
		t.Fatal("StartProtected came up although the protector refused every socket")
	}
	if Running() {
		Stop()
		t.Fatal("a proxy is left running after a failed start")
	}
	if len(p.calls()) == 0 {
		t.Fatal("the protector was never asked")
	}
}

func TestStartProtectedNeedsAProtector(t *testing.T) {
	if err := StartProtected("password = \"x\"\n", nil); err == nil {
		Stop()
		t.Fatal("StartProtected with no protector did not fail")
	}
}
