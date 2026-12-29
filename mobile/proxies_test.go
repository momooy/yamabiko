// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/sizing"
)

// namedExit is an exit that takes streams and answers every connection asked
// of it itself, with its name: what comes back says which exit it went by.
type namedExit struct {
	name, password string
	addr           string
	dialled        atomic.Int32
}

func newNamedExit(t *testing.T, name string, shape func(*relay.Config)) *namedExit {
	t.Helper()
	e := &namedExit{name: name, password: "only for this test: " + name}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	sink, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	cfg := relay.Config{
		PSK: crypto.DerivePSK(e.password), Win: sizing.Window{}, MaxWire: 1452, Policy: sizing.Auto, Streams: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			e.dialled.Add(1)
			near, far := net.Pipe()
			go func() {
				defer far.Close()
				_, _ = far.Read(make([]byte, 4096))
				_, _ = fmt.Fprintf(far, "HTTP/1.0 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(name), name)
			}()
			return near, nil
		},
	}
	if shape != nil {
		shape(&cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); conn.Close(); <-done; sink.Close() })
	srv := relay.NewServer(conn, sink.LocalAddr().(*net.UDPAddr), cfg)
	go func() { _ = srv.Run(ctx); close(done) }()
	e.addr = conn.LocalAddr().String()
	return e
}

func (e *namedExit) config(listen, more string) string {
	return fmt.Sprintf("password = %q\nexits = [\"%s=%s\"]\nsocks-listen = %q\n%s", e.password, e.name, e.addr, listen, more)
}

// The two shapes an Android subscription uses beside each other.
func obfsExit(t *testing.T, name string) (*namedExit, string) {
	return newNamedExit(t, name, func(c *relay.Config) {
			c.Obfs, c.ObfsPrefix = true, "tls"
			c.FEC = relay.FECConfig{Enabled: true}
		}),
		"[fec]\nenabled = true\n[obfs]\nenabled = true\nprefix = \"tls\"\n"
}

func quicExit(t *testing.T, name string) (*namedExit, string) {
	return newNamedExit(t, name, func(c *relay.Config) {
			c.Look = "quic"
			c.FEC = relay.FECConfig{Enabled: true}
		}),
		"tun-addr = \"10.43.0.2/24\"\ntransport = \"udp\"\nlook = \"quic\"\nlook-name = \"example.com\"\n[fec]\nenabled = true\n"
}

type lines struct {
	mu  sync.Mutex
	all []string
}

func (l *lines) Log(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = append(l.all, line)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.all, "\n")
}

func newProxy(t *testing.T) (*Proxy, *lines) {
	t.Helper()
	l := &lines{}
	x, err := NewProxy(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Stop)
	return x, l
}

// through is what answers a request sent through the proxy at listen.
func through(listen string) (string, error) {
	proxy, _ := url.Parse("socks5://" + listen)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 10 * time.Second}
	resp, err := client.Get("http://192.0.2.80/")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func wantThrough(t *testing.T, listen, want string) {
	t.Helper()
	if got, err := through(listen); err != nil || got != want {
		t.Fatalf("through %s: %q, %v; want %q", listen, got, err, want)
	}
}

func TestProxiesRunBesideEachOther(t *testing.T) {
	a, moreA := obfsExit(t, "exit-a")
	b, moreB := quicExit(t, "exit-b")
	x, logX := newProxy(t)
	y, logY := newProxy(t)
	px, py := &fakeProtector{allow: true}, &fakeProtector{allow: true}
	atX, atY := freeTCP(t), freeTCP(t)

	// Both at once: neither start waits for the other.
	errs := make(chan error, 2)
	go func() { errs <- x.StartProtected(a.config(atX, moreA), px) }()
	go func() { errs <- y.StartProtected(b.config(atY, moreB), py) }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if x.Listening() != atX || y.Listening() != atY || !x.Running() || !y.Running() {
		t.Fatalf("listening on %q and %q, want %q and %q", x.Listening(), y.Listening(), atX, atY)
	}
	if len(px.calls()) == 0 || len(py.calls()) == 0 {
		t.Fatalf("protected %d and %d sockets, want some of each", len(px.calls()), len(py.calls()))
	}
	if Running() {
		t.Fatal("the package's own proxy says it runs")
	}

	var wg sync.WaitGroup
	for range 8 {
		for at, want := range map[string]string{atX: "exit-a", atY: "exit-b"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if got, err := through(at); err != nil || got != want {
					t.Errorf("through %s: %q, %v; want %q", at, got, err, want)
				}
			}()
		}
	}
	wg.Wait()
	if a.dialled.Load() != 8 || b.dialled.Load() != 8 {
		t.Fatalf("the exits opened %d and %d connections, want 8 each", a.dialled.Load(), b.dialled.Load())
	}

	// Each speaks for itself.
	if s := logX.String(); !strings.Contains(s, atX) || strings.Contains(s, atY) || strings.Contains(s, b.addr) {
		t.Errorf("the log of the first:\n%s", s)
	}
	if s := logY.String(); !strings.Contains(s, atY) || strings.Contains(s, atX) || strings.Contains(s, a.addr) {
		t.Errorf("the log of the second:\n%s", s)
	}

	// One stops, and its address is free at once; the other goes on.
	x.Stop()
	x.Wait()
	if x.Running() || x.Listening() != "" {
		t.Fatal("still running after Stop")
	}
	ln, err := net.Listen("tcp", atX)
	if err != nil {
		t.Fatalf("the address is not free after Stop: %v", err)
	}
	ln.Close()
	wantThrough(t, atY, "exit-b")

	// And comes back on the same address.
	if err := x.StartProtected(a.config(atX, moreA), px); err != nil {
		t.Fatal(err)
	}
	wantThrough(t, atX, "exit-a")
	wantThrough(t, atY, "exit-b")
}

func TestProxyFindsATakenAddressBeforeTheExitHearsOfIt(t *testing.T) {
	a, more := obfsExit(t, "exit-a")
	x, _ := newProxy(t)
	y, _ := newProxy(t)
	p, q := &fakeProtector{allow: true}, &fakeProtector{allow: true}
	at := freeTCP(t)
	if err := x.StartProtected(a.config(at, more), p); err != nil {
		t.Fatal(err)
	}
	if err := y.StartProtected(a.config(at, more), q); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("a second proxy on %s: %v, want that it is in use", at, err)
	}
	if n := len(q.calls()); n != 0 {
		t.Fatalf("it opened %d sockets to the exit first", n)
	}
	if y.Running() || y.LastError() == "" {
		t.Fatalf("running=%v, last error %q", y.Running(), y.LastError())
	}
	wantThrough(t, at, "exit-a")
}

func TestStopEndsAStartUnderWay(t *testing.T) {
	silent, err := net.ListenPacket("udp", "127.0.0.1:0") // answers nothing
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	x, _ := newProxy(t)
	p := &fakeProtector{allow: true}
	started := make(chan error, 1)
	go func() {
		started <- x.StartProtected(fmt.Sprintf("password = \"x\"\nexits = [\"e=%s\"]\nsocks-listen = %q\n", silent.LocalAddr(), freeTCP(t)), p)
	}()
	for len(p.calls()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	x.Stop()
	if err := <-started; err == nil {
		t.Fatal("the start that was stopped says it came up")
	}
	if x.Running() {
		t.Fatal("still running")
	}
}

func TestProxyNeedsALoggerAndAProtector(t *testing.T) {
	if _, err := NewProxy(nil); err == nil {
		t.Error("NewProxy with no logger did not fail")
	}
	x, _ := newProxy(t)
	if err := x.StartProtected("password = \"x\"\n", nil); err == nil {
		t.Error("StartProtected with no protector did not fail")
	}
}

func TestCheckProxy(t *testing.T) {
	const good = "password = \"x\"\nexits = [\"vps=no-such-name.invalid:15300\"]\nsocks-listen = \"127.0.0.1:7899\"\n"
	for name, c := range map[string]struct{ config, want string }{
		"good, and no name is looked up": {good, ""},
		"quic":                           {good + "look = \"quic\"\nlook-name = \"example.com\"\n", ""},
		"no address":                     {"password = \"x\"\nexits = [\"vps=192.0.2.1:1\"]\n", "socks-listen"},
		"no password":                    {strings.Replace(good, "password = \"x\"\n", "", 1), "password"},
		"not TOML":                       {good + "nonsense\n", "line 4"},
		"unknown key":                    {good + "[obsf]\nenabled = true\n", "obsf"},
		"quic, any site":                 {good + "look = \"quic\"\n", ""},
		"unknown look":                   {good + "look = \"ssh\"\n", "look"},
		"exit without a port":            {strings.Replace(good, ":15300", "", 1), "exit"},
		"nodes":                          {"nodes = [\"tsubasa://x@192.0.2.1:1#n\"]\nsocks-listen = \"127.0.0.1:7899\"\n", "nodes"},
	} {
		err := CheckProxy(c.config)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func demandProxy(t *testing.T, config string, idle int) (*Proxy, *fakeProtector, *lines) {
	t.Helper()
	x, l := newProxy(t)
	p := &fakeProtector{allow: true}
	if err := x.StartOnDemand(config, p, idle); err != nil {
		t.Fatal(err)
	}
	return x, p, l
}

// Two nodes there to be chosen: neither costs anything until it is, both can
// carry at once, and the one left alone goes quiet again.
func TestOnDemandTunnelsComeAndGoWithTheirUse(t *testing.T) {
	a, moreA := obfsExit(t, "exit-a")
	b, moreB := quicExit(t, "exit-b")
	atX, atY := freeTCP(t), freeTCP(t)
	x, px, logX := demandProxy(t, a.config(atX, moreA), 2)
	_, py, _ := demandProxy(t, b.config(atY, moreB), 2)
	if x.Listening() != atX {
		t.Fatalf("listening on %q", x.Listening())
	}
	time.Sleep(1500 * time.Millisecond)
	if len(px.calls())+len(py.calls()) != 0 {
		t.Fatal("a proxy nobody uses opened a socket to its exit")
	}

	wantThrough(t, atX, "exit-a")
	if len(py.calls()) != 0 {
		t.Fatal("using one woke the other")
	}
	var wg sync.WaitGroup
	for range 10 {
		for at, want := range map[string]string{atX: "exit-a", atY: "exit-b"} {
			wg.Go(func() {
				if got, err := through(at); err != nil || got != want {
					t.Errorf("through %s: %q, %v; want %q", at, got, err, want)
				}
			})
		}
	}
	wg.Wait()

	quiet := func(p *fakeProtector) bool {
		n := len(p.calls())
		time.Sleep(2500 * time.Millisecond) // a tunnel that is up asks for its way out every second
		return len(p.calls()) == n
	}
	deadline := time.Now().Add(15 * time.Second)
	for !quiet(px) || !quiet(py) {
		if time.Now().After(deadline) {
			t.Fatalf("sockets are still opened with nothing to carry; the log:\n%s", logX)
		}
	}
	if s := logX.String(); !strings.Contains(s, "closed until it is used") || !strings.Contains(s, a.addr) {
		t.Errorf("the log:\n%s", s)
	}
	wantThrough(t, atX, "exit-a")
	wantThrough(t, atY, "exit-b")
}

func TestOnDemandKeepsATunnelThatHasAConnection(t *testing.T) {
	a, more := obfsExit(t, "exit-a")
	at := freeTCP(t)
	_, _, log := demandProxy(t, a.config(at, more), 1)
	c, err := net.Dial("tcp", at)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "CONNECT 192.0.2.80:80 HTTP/1.1\r\n\r\n")
	buf := make([]byte, 4096)
	if n, err := c.Read(buf); err != nil || !strings.Contains(string(buf[:n]), "200") {
		t.Fatalf("%q, %v", buf[:n], err)
	}
	time.Sleep(4 * time.Second)
	if s := log.String(); strings.Contains(s, "closed until") {
		t.Fatalf("closed under a connection:\n%s", s)
	}
	fmt.Fprintf(c, "GET / HTTP/1.0\r\n\r\n")
	got, _ := io.ReadAll(c)
	if !strings.Contains(string(got), "exit-a") {
		t.Fatalf("got %q after the wait", got)
	}
}

// A refused socket fails what was to go through it, and the proxy stays to be
// used when it is not refused any more.
func TestOnDemandRefusedCarriesNothing(t *testing.T) {
	a, more := obfsExit(t, "exit-a")
	at := freeTCP(t)
	x, p, log := demandProxy(t, a.config(at, more), 2)
	p.mu.Lock()
	p.allow = false
	p.mu.Unlock()
	if got, err := through(at); err == nil {
		t.Fatalf("got %q though every socket was refused", got)
	}
	if a.dialled.Load() != 0 || len(p.calls()) == 0 {
		t.Fatalf("the exit was reached (%d), or protect not asked (%d)", a.dialled.Load(), len(p.calls()))
	}
	if !strings.Contains(log.String(), "protect refused") || !x.Running() {
		t.Fatalf("running=%v, the log:\n%s", x.Running(), log)
	}
	p.mu.Lock()
	p.allow = true
	p.mu.Unlock()
	deadline := time.Now().Add(40 * time.Second)
	for {
		if got, _ := through(at); got == "exit-a" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("does not come back; the log:\n%s", log)
		}
	}
}

func TestOnDemandSaysAtOnceWhatIsWrongHere(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	p := &fakeProtector{allow: true}
	for name, c := range map[string]struct {
		config string
		idle   int
		want   string
	}{
		"address taken": {"password = \"x\"\nexits = [\"e=192.0.2.1:1\"]\nsocks-listen = \"" + taken.Addr().String() + "\"\n", 1, "in use"},
		"bad config":    {"password = \"x\"\nexits = [\"e=192.0.2.1:1\"]\nsocks-listen = \"127.0.0.1:7899\"\nlook = \"ssh\"\n", 1, "look"},
		"no idle time":  {"", 0, "idleSeconds"},
	} {
		x, _ := newProxy(t)
		if err := x.StartOnDemand(c.config, p, c.idle); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if x.Running() {
			t.Errorf("%s: running", name)
		}
	}
}

// Tunnels that come and go leave nothing behind.
func TestOnDemandLeavesNothingBehind(t *testing.T) {
	a, more := obfsExit(t, "exit-a")
	at := freeTCP(t)
	x, _, _ := demandProxy(t, a.config(at, more), 1)
	cycle := func() {
		wantThrough(t, at, "exit-a")
		x.Stop()
		if err := x.StartOnDemand(a.config(at, more), &fakeProtector{allow: true}, 1); err != nil {
			t.Fatal(err)
		}
	}
	cycle()
	// The exit is in this process too, and keeps its sessions for a while.
	ours := func() (n int, all string) {
		buf := make([]byte, 1<<22)
		for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			if strings.Contains(g, "relay.(*Client)") || strings.Contains(g, "/gvisor") || strings.Contains(g, "yamabiko/internal/") {
				n++
				all += g + "\n\n"
			}
		}
		return n, all
	}
	settle := func() (n int, all string) {
		n, all = ours()
		for range 20 {
			time.Sleep(100 * time.Millisecond)
			if m, a := ours(); m < n {
				n, all = m, a
			}
		}
		return n, all
	}
	before, _ := settle()
	for range 15 {
		cycle()
	}
	if after, all := settle(); after > before {
		t.Fatalf("%d goroutines before and %d after 15 tunnels:\n%s", before, after, all)
	}
}
