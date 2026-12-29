// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package socks

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestKeysAreReadForgivingly(t *testing.T) {
	var k string
	for k == "" || !strings.Contains(k[len(keyPrefix):len(keyPrefix)+20], "0") || !strings.Contains(k[len(keyPrefix):len(keyPrefix)+20], "1") {
		var err error
		if k, err = NewKey(); err != nil { // until one has a 0 and a 1 to mistype
			t.Fatal(err)
		}
	}
	if len(k) != keyLen || !strings.HasPrefix(k, keyPrefix) {
		t.Fatalf("key %q: length %d, want %d", k, len(k), keyLen)
	}
	k2, _ := NewKey()
	if k == k2 {
		t.Fatal("two keys alike")
	}
	want, err := keySum(k)
	if err != nil {
		t.Fatal(err)
	}
	// Upper case, dashes, and the look-alikes of 0 and 1 read the same.
	body := k[len(keyPrefix):]
	loose := strings.NewReplacer("0", "O", "1", "l").Replace(strings.ToUpper(keyPrefix)+body[:20]) + "-" + body[20:]
	if got, err := keySum(loose); err != nil || got != want {
		t.Fatalf("%q read as %x, %v; want %x", loose, got, err, want)
	}
	// One letter wrong is caught by the check digits; a short key is no key.
	b := []byte(k)
	i := len(keyPrefix) + 5
	b[i] = map[bool]byte{true: 'a', false: 'b'}[b[i] != 'a']
	if _, err := keySum(string(b)); err != errKeyTypo {
		t.Fatalf("a mistyped key gave %v, want %v", err, errKeyTypo)
	}
	for _, bad := range []string{"", k[:keyLen-1], "sk_" + body, k + "0"} {
		if _, err := keySum(bad); err == nil {
			t.Errorf("%q read as a key", bad)
		}
	}
}

// keyedServer is a server whose private networks are 192.168.1.0/24, with
// one key, and peer addresses taken from fakeIP rather than the connection
// (every test connection comes from 127.0.0.1).
func keyedServer(t *testing.T, a Access) (s *Server, key string) {
	t.Helper()
	key, _ = NewKey()
	if a.Keys == nil {
		a.Keys = map[string]string{"phone": key}
	}
	s = &Server{dialTO: time.Second, localNets: func() []netip.Prefix {
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}}
	if err := s.SetAccess(a); err != nil {
		t.Fatal(err)
	}
	return s, key
}

func TestWhoIsAdmitted(t *testing.T) {
	s, _ := keyedServer(t, Access{
		Allow: []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10")},
		NoKey: []netip.Prefix{netip.MustParsePrefix("192.168.1.50/32")},
	})
	for _, c := range []struct {
		ip        string
		ok, keyed bool
	}{
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"192.168.1.23", true, true},
		{"192.168.1.50", true, false}, // a device that cannot give a key
		{"192.168.2.23", false, true}, // a private network this machine is not on
		{"100.100.1.1", true, true},   // named in Allow
		{"203.0.113.9", false, true},  // the internet, even with a key
		{"10.0.0.1", false, true},
	} {
		ok, keyed := s.admitted(netip.MustParseAddr(c.ip))
		if ok != c.ok || (ok && keyed != c.keyed) {
			t.Errorf("%s: admitted %v keyed %v, want %v %v", c.ip, ok, keyed, c.ok, c.keyed)
		}
	}
	// Without keys, the local network needs none.
	open := &Server{localNets: s.localNets}
	if ok, keyed := open.admitted(netip.MustParseAddr("192.168.1.23")); !ok || keyed {
		t.Errorf("without keys: admitted %v keyed %v", ok, keyed)
	}
}

func TestAccessRefusesWhatWouldOpenTheProxy(t *testing.T) {
	k, _ := NewKey()
	for name, a := range map[string]Access{
		"a public network without keys":   {Allow: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}},
		"the whole internet without keys": {Allow: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}},
		"a public network needing no key": {Keys: map[string]string{"a": k}, NoKey: []netip.Prefix{netip.MustParsePrefix("203.0.113.9/32")}},
		"the same key twice":              {Keys: map[string]string{"a": k, "b": k}},
		"a malformed key":                 {Keys: map[string]string{"a": "hunter2"}},
	} {
		if err := (&Server{}).SetAccess(a); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := (&Server{}).SetAccess(Access{Keys: map[string]string{"a": k}, Allow: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}}); err != nil {
		t.Errorf("a public network with keys: %v", err)
	}
}

// serveOne runs s.handle on one end of a pipe, as for a client at ip.
func serveOne(t *testing.T, s *Server, ip string) (net.Conn, *fakeDialer) {
	t.Helper()
	fd := newFakeDialer()
	s.dialer = fd
	a, b := net.Pipe()
	addr := netip.MustParseAddr(ip)
	ok, keyed := s.admitted(addr)
	if !ok {
		t.Fatalf("%s not admitted", ip)
	}
	go s.handle(context.Background(), a, addr, keyed)
	t.Cleanup(func() { b.Close() })
	return b, fd
}

func socks5Connect(c net.Conn, user, pass string, methods ...byte) (authReply []byte, err error) {
	br := bufio.NewReader(c)
	if _, err := c.Write(append([]byte{5, byte(len(methods))}, methods...)); err != nil {
		return nil, err
	}
	sel := make([]byte, 2)
	if _, err := io.ReadFull(br, sel); err != nil {
		return nil, err
	}
	if sel[1] == 0xFF {
		return sel, nil
	}
	if sel[1] == 0x02 {
		msg := append([]byte{1, byte(len(user))}, user...)
		msg = append(append(msg, byte(len(pass))), pass...)
		if _, err := c.Write(msg); err != nil {
			return nil, err
		}
		r := make([]byte, 2)
		if _, err := io.ReadFull(br, r); err != nil {
			return nil, err
		}
		if r[1] != 0 {
			return r, nil
		}
	}
	req := []byte{5, 1, 0, 3, byte(len("example.com"))}
	req = append(append(req, "example.com"...), 1, 187)
	if _, err := c.Write(req); err != nil {
		return nil, err
	}
	rep := make([]byte, 10)
	_, err = io.ReadFull(br, rep)
	return rep, err
}

func TestSocks5Keys(t *testing.T) {
	authFailDelay = 0
	defer func() { authFailDelay = time.Second }()
	s, key := keyedServer(t, Access{})
	wrong, _ := NewKey()
	for _, c := range []struct {
		name, user, pass string
		methods          []byte
		ok               bool
	}{
		{"the key as the password", "phone", key, []byte{0, 2}, true},
		{"the key as the user name", key, "x", []byte{2}, true},
		{"a wrong key", "phone", wrong, []byte{0, 2}, false},
		{"no key offered", "", "", []byte{0}, false},
	} {
		conn, fd := serveOne(t, s, "192.168.1.23")
		rep, err := socks5Connect(conn, c.user, c.pass, c.methods...)
		got := err == nil && len(rep) == 10 && rep[1] == 0
		if got != c.ok {
			t.Errorf("%s: connected %v (reply %v, %v), want %v", c.name, got, rep, err, c.ok)
		}
		select {
		case target := <-fd.target:
			if !c.ok {
				t.Errorf("%s: dialed %s", c.name, target)
			}
		default:
			if c.ok {
				t.Errorf("%s: nothing dialed", c.name)
			}
		}
	}
	// This machine needs no key.
	conn, _ := serveOne(t, s, "127.0.0.1")
	if rep, err := socks5Connect(conn, "", "", 0); err != nil || rep[1] != 0 {
		t.Errorf("loopback without a key: %v, %v", rep, err)
	}
	// Without keys, a client set up with a user name and password is let in
	// whatever it gives.
	open := &Server{dialTO: time.Second, localNets: s.localNets}
	conn, _ = serveOne(t, open, "192.168.1.23")
	if rep, err := socks5Connect(conn, "me", "anything", 2); err != nil || rep[1] != 0 {
		t.Errorf("credentials where none are needed: %v, %v", rep, err)
	}
}

func TestHTTPConnectKeys(t *testing.T) {
	authFailDelay = 0
	defer func() { authFailDelay = time.Second }()
	s, key := keyedServer(t, Access{})
	basic := func(u, p string) string { return base64.StdEncoding.EncodeToString([]byte(u + ":" + p)) }
	for _, c := range []struct {
		name, header string
		want         string
	}{
		{"the key", "Proxy-Authorization: Basic " + basic("phone", key) + "\r\n", "200"},
		{"no key", "", "407"},
		{"a wrong key", "Proxy-Authorization: Basic " + basic("phone", "yb_x") + "\r\n", "407"},
	} {
		conn, _ := serveOne(t, s, "192.168.1.23")
		go func() {
			_, _ = conn.Write([]byte("CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n" + c.header + "\r\n"))
		}()
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil || !strings.Contains(line, c.want) {
			t.Errorf("%s: %q, %v; want %s", c.name, line, err, c.want)
		}
	}
}

// A key added while the proxy runs lets its device in at once, a revoked one
// keeps it out; rules that fail to apply leave the ones in force.
func TestAccessChangesWhileRunning(t *testing.T) {
	authFailDelay = 0
	defer func() { authFailDelay = time.Second }()
	s, key := keyedServer(t, Access{})
	newKey, _ := NewKey()
	try := func(k string) bool {
		conn, _ := serveOne(t, s, "192.168.1.23")
		rep, err := socks5Connect(conn, "dev", k, 2)
		return err == nil && len(rep) == 10 && rep[1] == 0
	}
	if try(newKey) {
		t.Fatal("a key not yet added was let in")
	}
	if err := s.SetAccess(Access{Keys: map[string]string{"phone": key, "tablet": newKey}}); err != nil {
		t.Fatal(err)
	}
	if !try(newKey) || !try(key) {
		t.Fatal("keys in force after the change were refused")
	}
	if err := s.SetAccess(Access{Keys: map[string]string{"tablet": newKey, "bad": "hunter2"}}); err == nil {
		t.Fatal("a malformed key was accepted")
	}
	if !try(key) {
		t.Fatal("a change that failed took the phone's key away")
	}
	conn, _ := serveOne(t, s, "192.168.1.23")
	if rep, err := socks5Connect(conn, "", "", 0); err == nil && len(rep) == 10 && rep[1] == 0 {
		t.Fatal("a change that failed left the proxy without keys")
	}
	if err := s.SetAccess(Access{Keys: map[string]string{"tablet": newKey}}); err != nil {
		t.Fatal(err)
	}
	if try(key) {
		t.Fatal("a revoked key still lets its device in")
	}
}

// The networks this machine is on are listed once each, in the order found.
func TestLocalNetsAreListedOnce(t *testing.T) {
	p := netip.MustParsePrefix
	got := uniquePrefixes([]netip.Prefix{p("fe80::/64"), p("192.168.1.0/24"), p("fe80::/64"), p("169.254.0.0/16"), p("192.168.1.0/24"), p("10.0.0.0/8"), p("fe80::/64")})
	want := []netip.Prefix{p("fe80::/64"), p("192.168.1.0/24"), p("169.254.0.0/16"), p("10.0.0.0/8")}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	seen := map[netip.Prefix]bool{}
	for _, n := range LocalNets() {
		if seen[n] {
			t.Errorf("LocalNets lists %v twice", n)
		}
		seen[n] = true
	}
}

// fakeDialer records the dialed target and returns one end of a pipe; the test
// holds the other end (peer) to verify the splice.
type fakeDialer struct {
	target chan string
	peer   chan net.Conn
}

func (f *fakeDialer) DialContext(_ context.Context, _, addr string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	f.target <- addr
	f.peer <- c2
	return c1, nil
}

func newFakeDialer() *fakeDialer {
	return &fakeDialer{target: make(chan string, 1), peer: make(chan net.Conn, 1)}
}
