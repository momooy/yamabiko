// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package socks is a local inbound proxy: a combined SOCKS5 and HTTP-CONNECT
// server on one port. It is the "system proxy" mode — apps that speak SOCKS/HTTP
// proxy (browsers, most tools) point here, no TUN or admin needed. Each accepted
// connection's target is opened through a Dialer (which routes it via tsubasa)
// and the two streams are spliced.
//
// It handles TCP CONNECT for both protocols (covers HTTPS and any SOCKS5 TCP
// client) and SOCKS5 UDP ASSOCIATE (udp.go); plain (non-CONNECT) HTTP
// forwarding is not implemented yet.
//
// Who may use it (Access): this machine always; the private networks it is on
// (10/8, 172.16/12, 192.168/16, fc00::/7 and link-local), so that the devices
// at home can, when it listens on them; and networks named in Access.Allow.
// No one else, whatever they send: it is a proxy for one's own network, never
// an open one. With keys (key.go), clients other than this machine must give
// one as the proxy password -- devices in Access.NoKey excepted, for those
// that cannot (a television, a console).
package socks

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/ferry"
)

const (
	maxHTTPRequestLine = 8 << 10
	maxHTTPHeaders     = 64 << 10
	handshakeTimeout   = 10 * time.Second
)

var errHTTPLineTooLong = fmt.Errorf("socks: HTTP line too long")

// Dialer opens the outbound connection for a proxied target. The production
// dialer routes it through the tsubasa tunnel; tests inject a fake.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Server accepts SOCKS5 / HTTP-CONNECT clients and proxies them via Dialer.
type Server struct {
	ln     net.Listener
	dialer Dialer
	dialTO time.Duration

	acc       atomic.Pointer[accessState] // nil: this machine and its private networks, no keys
	localNets func() []netip.Prefix       // the private networks this machine is on
	refused   refusals                    // clients turned away at the door
	badKey    refusals                    // and those that gave no key, or a wrong one
}

// accessState is an Access made ready for use; SetAccess replaces it whole,
// so a client sees one rule set or the next, never a mix.
type accessState struct {
	keys  []namedKey
	allow []netip.Prefix
	noKey []netip.Prefix
	logf  func(format string, args ...any)
}

var openAccess = &accessState{}

func (s *Server) access() *accessState {
	if a := s.acc.Load(); a != nil {
		return a
	}
	return openAccess
}

type namedKey struct {
	name string
	sum  [sha256.Size]byte
}

// Access says who may use the proxy beyond this machine (see the package
// comment).
type Access struct {
	Keys  map[string]string // device name -> key, given as the proxy password
	Allow []netip.Prefix    // networks admitted beside the private ones this machine is on
	NoKey []netip.Prefix    // admitted clients that need no key even when there are keys
	// Logf, if set, reports clients turned away, a line every ten seconds at
	// most for each reason.
	Logf func(format string, args ...any)
}

// authFailDelay is how long a client that gave no key or a wrong one waits
// for the connection to close.
var authFailDelay = time.Second

// NewServer builds an inbound on ln, dialing targets via d. Until SetAccess,
// it serves this machine and the private networks it is on, without keys.
func NewServer(ln net.Listener, d Dialer) *Server {
	return &Server{ln: ln, dialer: d, dialTO: handshakeTimeout, localNets: cachedInterfaceNets()}
}

// SetAccess sets who may use the proxy, before Run or while it runs (a key
// added or revoked takes effect for the next connection). Networks in Allow
// beyond the private ranges need keys, as do NoKey's (which must be
// private): a proxy reachable from the internet without one would be an
// open proxy. On an error the rules in force stay.
func (s *Server) SetAccess(a Access) error {
	names := make([]string, 0, len(a.Keys))
	for name := range a.Keys {
		names = append(names, name)
	}
	sort.Strings(names)
	st := &accessState{allow: a.Allow, noKey: a.NoKey, logf: a.Logf}
	seen := map[[sha256.Size]byte]string{}
	for _, name := range names {
		sum, err := keySum(a.Keys[name])
		if err != nil {
			return fmt.Errorf("socks: key %q: %w", name, err)
		}
		if other, dup := seen[sum]; dup {
			return fmt.Errorf("socks: keys %q and %q are the same key; make one for each device", other, name)
		}
		seen[sum] = name
		st.keys = append(st.keys, namedKey{name, sum})
	}
	for _, p := range a.Allow {
		if !isPrivatePrefix(p) && len(st.keys) == 0 {
			return fmt.Errorf("socks: %s is beyond the private ranges: it needs keys", p)
		}
	}
	for _, p := range a.NoKey {
		if !isPrivatePrefix(p) {
			return fmt.Errorf("socks: %s needs no key but is beyond the private ranges", p)
		}
	}
	s.acc.Store(st)
	return nil
}

// admitted says whether a client at ip may use the proxy at all, and
// keyed whether it must give a key.
func (s *Server) admitted(ip netip.Addr) (ok, keyed bool) {
	if ip.IsLoopback() {
		return true, false
	}
	a := s.access()
	ok = inAny(ip, a.allow) || inAny(ip, s.localNets())
	return ok, len(a.keys) > 0 && !inAny(ip, a.noKey)
}

// keyName finds the key given, comparing its SHA-256 with every key's in
// constant time, and gives its name or "".
func (s *Server) keyName(given string) string {
	sum, err := keySum(given)
	if err != nil {
		return ""
	}
	found := ""
	for _, k := range s.access().keys {
		if subtle.ConstantTimeCompare(sum[:], k.sum[:]) == 1 {
			found = k.name
		}
	}
	return found
}

// keyOf checks the credentials a client gave: the key is the password, or,
// for clients with one field, the user name.
func (s *Server) keyOf(user, pass string) string {
	if name := s.keyName(pass); name != "" {
		return name
	}
	return s.keyName(user)
}

// refusals counts clients turned away and reports them now and then.
type refusals struct {
	n    atomic.Int64
	last atomic.Int64 // unix nanoseconds of the last report
}

func (r *refusals) note(logf func(string, ...any), format string, peer netip.Addr) {
	r.n.Add(1)
	if logf == nil {
		return
	}
	now := time.Now().UnixNano()
	last := r.last.Load()
	if now-last < int64(10*time.Second) || !r.last.CompareAndSwap(last, now) {
		return
	}
	logf(format, r.n.Swap(0), peer)
}

func inAny(ip netip.Addr, ps []netip.Prefix) bool {
	for _, p := range ps {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// isPrivatePrefix says whether all of p lies in one private range.
func isPrivatePrefix(p netip.Prefix) bool {
	for _, r := range privateRanges {
		if r.Bits() <= p.Bits() && r.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

// interfaceNets lists the private networks this machine's interfaces are on.
// A public one is left out even when it is on a link: on a rented server the
// neighbours there are other people's machines.
func interfaceNets() []netip.Prefix {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ones, bits := n.Mask.Size()
		if bits == 0 {
			continue
		}
		if ip.Is4In6() && bits == 32 {
			ip = ip.Unmap()
		}
		if ip.IsLoopback() || bits != ip.BitLen() {
			continue
		}
		if p := netip.PrefixFrom(ip, ones).Masked(); isPrivatePrefix(p) {
			out = append(out, p)
		}
	}
	return uniquePrefixes(out)
}

// uniquePrefixes is ps without its repeats, in order: every interface has
// the same link-local network, and two may be on one LAN.
func uniquePrefixes(ps []netip.Prefix) []netip.Prefix {
	seen := make(map[netip.Prefix]bool, len(ps))
	out := ps[:0]
	for _, p := range ps {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// cachedInterfaceNets reads the interfaces at most every 30 seconds, so that
// an address the machine gains (DHCP, a cable plugged in) counts soon.
func cachedInterfaceNets() func() []netip.Prefix {
	var mu sync.Mutex
	var at time.Time
	var nets []netip.Prefix
	return func() []netip.Prefix {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(at) > 30*time.Second {
			nets, at = interfaceNets(), time.Now()
		}
		return nets
	}
}

// LocalNets lists the private networks this machine is on: the clients a
// proxy listening on them admits without Access.Allow.
func LocalNets() []netip.Prefix { return interfaceNets() }

// Run accepts connections until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	var handlers sync.WaitGroup
	defer func() {
		cancel()
		handlers.Wait()
	}()
	stopCancel := context.AfterFunc(runCtx, func() { _ = s.ln.Close() })
	defer stopCancel()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if runCtx.Err() != nil {
				return nil
			}
			return err
		}
		ip := peerIP(c.RemoteAddr())
		ok, keyed := s.admitted(ip)
		if !ok {
			_ = c.Close() // a proxy for one's own network, never an open one
			s.refused.note(s.access().logf, "socks: turned away %d connection(s), the last from %s: not this machine, a private network it is on, or socks.allow", ip)
			continue
		}
		handlers.Add(1)
		go func(conn net.Conn) {
			defer handlers.Done()
			s.handle(runCtx, conn, ip, keyed)
		}(c)
	}
}

type clientKey struct{}

// Client is the end of the connection a Dialer is asked for on the client's
// side: the proxied application's own socket, or, for UDP, the one it asked
// for the association with.
func Client(ctx context.Context) netip.AddrPort {
	a, _ := ctx.Value(clientKey{}).(netip.AddrPort)
	return a
}

func (s *Server) handle(ctx context.Context, c net.Conn, ip netip.Addr, keyed bool) {
	defer c.Close()
	if a, ok := c.RemoteAddr().(*net.TCPAddr); ok {
		ctx = context.WithValue(ctx, clientKey{}, netip.AddrPortFrom(ip, uint16(a.Port)))
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stopCancel()
	if err := c.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return
	}
	br := bufio.NewReader(c)
	first, err := br.Peek(1)
	if err != nil {
		return
	}
	switch first[0] {
	case 0x05: // SOCKS5
		s.handleSocks5(ctx, c, br, ip, keyed)
	default: // assume HTTP
		s.handleHTTP(ctx, c, br, ip, keyed)
	}
}

// --- SOCKS5 (RFC 1928) ---

func (s *Server) handleSocks5(ctx context.Context, c net.Conn, br *bufio.Reader, ip netip.Addr, keyed bool) {
	// Greeting: ver, nmethods, methods[nmethods]. "No authentication" (0x00)
	// where no key is needed, else username/password (0x02, RFC 1929); a
	// client that offers only 0x02 where none is needed is let in whatever it
	// gives.
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(br, hdr); err != nil || hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	var none, password bool
	for _, m := range methods {
		none = none || m == 0x00
		password = password || m == 0x02
	}
	method := byte(0xFF) // no acceptable methods
	switch {
	case !keyed && none:
		method = 0x00
	case password:
		method = 0x02
	}
	if method == 0xFF {
		_, _ = c.Write([]byte{0x05, 0xFF})
		s.badKey.note(s.access().logf, "socks: %d client(s) offered no key, the last from %s (a key is the proxy password)", ip)
		return
	}
	if _, err := c.Write([]byte{0x05, method}); err != nil {
		return
	}
	if method == 0x02 && !s.socks5Auth(c, br, ip, keyed) {
		return
	}

	// Request: ver, cmd, rsv, atyp, addr, port.
	req := make([]byte, 4)
	if _, err := io.ReadFull(br, req); err != nil || req[0] != 0x05 {
		return
	}
	if req[1] != 0x01 && req[1] != 0x03 { // CONNECT and UDP ASSOCIATE
		_, _ = c.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // command not supported
		return
	}
	host, err := readSocksAddr(br, req[3])
	if err != nil {
		_, _ = c.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // addr type not supported
		return
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(br, portBuf); err != nil {
		return
	}
	port := int(portBuf[0])<<8 | int(portBuf[1])
	if req[1] == 0x03 {
		// The address is where the client will send from, often 0.0.0.0:0
		// (not known yet); only its port is used.
		s.udpAssociate(ctx, c, br, ip, port)
		return
	}
	if host == "" || port == 0 {
		_, _ = c.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))

	remote, err := s.dial(ctx, target)
	if err != nil {
		_, _ = c.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // connection refused
		return
	}
	defer remote.Close()
	stopRemote := context.AfterFunc(ctx, func() { _ = remote.Close() })
	defer stopRemote()
	// Success, bound address 0.0.0.0:0 (clients ignore it for CONNECT).
	if _, err := c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	if err := c.SetDeadline(time.Time{}); err != nil {
		return
	}
	ferry.Join(clientRW{br, c}, remote)
}

// readSocksAddr reads the address part for the given atyp.
// socks5Auth reads a username/password request (RFC 1929) and answers it.
func (s *Server) socks5Auth(c net.Conn, br *bufio.Reader, ip netip.Addr, keyed bool) bool {
	ver, err := br.ReadByte()
	if err != nil || ver != 0x01 {
		return false
	}
	field := func() (string, error) {
		n, err := br.ReadByte()
		if err != nil {
			return "", err
		}
		b := make([]byte, int(n))
		_, err = io.ReadFull(br, b)
		return string(b), err
	}
	user, err := field()
	if err != nil {
		return false
	}
	pass, err := field()
	if err != nil {
		return false
	}
	if keyed && s.keyOf(user, pass) == "" {
		s.badKey.note(s.access().logf, "socks: %d client(s) gave a wrong key, the last from %s", ip)
		time.Sleep(authFailDelay)
		_, _ = c.Write([]byte{0x01, 0x01})
		return false
	}
	_, err = c.Write([]byte{0x01, 0x00})
	return err == nil
}

func readSocksAddr(br *bufio.Reader, atyp byte) (string, error) {
	switch atyp {
	case 0x01: // IPv4
		b := make([]byte, 4)
		if _, err := io.ReadFull(br, b); err != nil {
			return "", err
		}
		return net.IP(b).String(), nil
	case 0x04: // IPv6
		b := make([]byte, 16)
		if _, err := io.ReadFull(br, b); err != nil {
			return "", err
		}
		return net.IP(b).String(), nil
	case 0x03: // domain
		l, err := br.ReadByte()
		if err != nil {
			return "", err
		}
		if l == 0 {
			return "", fmt.Errorf("socks: empty domain")
		}
		b := make([]byte, int(l))
		if _, err := io.ReadFull(br, b); err != nil {
			return "", err
		}
		return string(b), nil
	default:
		return "", fmt.Errorf("socks: bad atyp %d", atyp)
	}
}

// --- HTTP CONNECT ---

func (s *Server) handleHTTP(ctx context.Context, c net.Conn, br *bufio.Reader, ip netip.Addr, keyed bool) {
	line, err := readHTTPLimitedLine(br, maxHTTPRequestLine)
	if err != nil {
		if err == errHTTPLineTooLong {
			_, _ = c.Write([]byte("HTTP/1.1 431 Request Header Fields Too Large\r\n\r\n"))
		}
		return
	}
	parts := strings.Fields(strings.TrimSpace(line))
	if len(parts) != 3 || !strings.EqualFold(parts[0], "CONNECT") ||
		(parts[2] != "HTTP/1.0" && parts[2] != "HTTP/1.1") {
		_, _ = c.Write([]byte("HTTP/1.1 501 Not Implemented\r\n\r\n"))
		return
	}
	target := parts[1] // host:port
	if !strings.Contains(target, ":") {
		target += ":443"
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(host) == "" {
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		return
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber <= 0 || portNumber > 0xffff {
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		return
	}
	// Drain the remaining request headers, reading the proxy authorization.
	remaining := maxHTTPHeaders
	authorized := !keyed
	for {
		h, err := readHTTPLimitedLine(br, remaining)
		if err != nil {
			if err == errHTTPLineTooLong {
				_, _ = c.Write([]byte("HTTP/1.1 431 Request Header Fields Too Large\r\n\r\n"))
			}
			return
		}
		remaining -= len(h)
		if strings.TrimSpace(h) == "" {
			break
		}
		if name, value, ok := strings.Cut(h, ":"); ok && keyed && strings.EqualFold(strings.TrimSpace(name), "Proxy-Authorization") {
			authorized = authorized || s.basicKey(strings.TrimSpace(value)) != ""
		}
	}
	if !authorized {
		s.badKey.note(s.access().logf, "socks: %d HTTP client(s) gave no key or a wrong one, the last from %s", ip)
		time.Sleep(authFailDelay)
		_, _ = c.Write([]byte("HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"yamabiko\"\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	remote, err := s.dial(ctx, target)
	if err != nil {
		_, _ = c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer remote.Close()
	stopRemote := context.AfterFunc(ctx, func() { _ = remote.Close() })
	defer stopRemote()
	if _, err := c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	if err := c.SetDeadline(time.Time{}); err != nil {
		return
	}
	ferry.Join(clientRW{br, c}, remote)
}

// basicKey reads a Proxy-Authorization value of the Basic scheme and gives
// the name of the key in it, or "".
func (s *Server) basicKey(v string) string {
	scheme, enc, ok := strings.Cut(v, " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return ""
	}
	user, pass, _ := strings.Cut(string(raw), ":")
	return s.keyOf(user, pass)
}

// peerIP is a client's address; the zero Addr, which nothing admits, for an
// address that is not TCP's.
func peerIP(addr net.Addr) netip.Addr {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return netip.Addr{}
	}
	ip, _ := netip.AddrFromSlice(tcp.IP)
	return ip.Unmap()
}

func readHTTPLimitedLine(br *bufio.Reader, max int) (string, error) {
	if max <= 0 {
		return "", errHTTPLineTooLong
	}
	var out []byte
	for {
		part, more, err := br.ReadLine()
		if err != nil {
			return "", err
		}
		if len(out)+len(part) > max {
			return "", errHTTPLineTooLong
		}
		out = append(out, part...)
		if !more {
			return string(out), nil
		}
	}
}

func (s *Server) dial(ctx context.Context, target string) (net.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, s.dialTO)
	defer cancel()
	return s.dialer.DialContext(dctx, "tcp", target)
}

// clientRW reads from a bufio.Reader (so bytes buffered during the handshake are
// not lost) and writes to the underlying conn. It has no Cut: a system does not send
// a reset behind what was written before, and Windows throws away for one what has not
// been read. Where the far end breaks off, the client has all that came of it, and an end.
type clientRW struct {
	r *bufio.Reader
	c net.Conn
}

func (rw clientRW) Read(p []byte) (int, error)  { return rw.r.Read(p) }
func (rw clientRW) Write(p []byte) (int, error) { return rw.c.Write(p) }
func (rw clientRW) Close() error                { return rw.c.Close() }
func (rw clientRW) WaitRead() bool              { return rw.r.Buffered() > 0 || ferry.Wait(rw.c) }
