// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Resolver asks a DNS question and returns the answer to it.
type Resolver interface {
	Exchange(ctx context.Context, msg []byte) ([]byte, error)
}

// Server is a resolver to ask: at Addr over UDP or, with URL, at that https
// address as RFC 8484 has it (DNS over HTTPS). Addr is then the URL's host
// where that is an address, and unset where it is a name.
type Server struct {
	Addr netip.AddrPort
	URL  string
}

func (s Server) String() string {
	if s.URL != "" {
		return s.URL
	}
	return s.Addr.Addr().String()
}

// Upstream asks servers, each UDP question from a socket of its own. The
// first server is asked at once and each next one Stagger later, while no
// answer has come; the first answer that is one to the question is returned.
type Upstream struct {
	Servers []Server
	Current func() []Server // if set, what Servers is at the time
	// Dial opens the socket to a server. A dialer bound to the physical
	// interface keeps the question outside the tunnel; a plain one lets the
	// system route it, which for an address abroad is through the tunnel.
	Dial    func(ctx context.Context, network, address string) (net.Conn, error)
	Stagger time.Duration // 0: 400 ms
	// Lookup finds the addresses of a URL's host that is a name. It must not
	// come back to this resolver, nor to anyone who asks it.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	TLS    *tls.Config // tests: the roots an https server is checked against

	keepFor, reopenGap, pingAfter time.Duration // tests; 0: the constants
	opened                        func()        // tests: an opening has ended

	ports   sync.Map // local port -> struct{}: the UDP sockets open just now
	clients sync.Map // URL -> *httpsServer
	conns   sync.Map // *keptConn -> struct{}: the connections to https servers that are open
	stopped atomic.Bool
	once    sync.Once
	life    context.Context // ends when the resolver is closed
	end     context.CancelFunc
}

func (r *Upstream) lifetime() context.Context {
	r.once.Do(func() { r.life, r.end = context.WithCancel(context.Background()) })
	return r.life
}

// An https server's connection is kept ready for keepFor after the server
// last answered a question. One that the server closes meanwhile, as some do
// after half a minute without a question, has another opened in its place:
// the next question then finds a connection and waits one round trip, as it
// would over UDP, and not three. reopenGap is the least time between two
// such openings.
//
// pingAfter: a connection nothing has come on for this long is pinged, and
// dropped when a third as long brings no answer. One whose path has gone, as
// when the machine changes networks, is so found out before a question waits
// on it.
const (
	keepFor   = 3 * time.Minute
	reopenGap = 10 * time.Second
	pingAfter = 15 * time.Second
)

type httpsServer struct {
	client   *http.Client
	answered atomic.Int64 // when it last answered a question, in Unix nanoseconds
	reopened atomic.Int64 // when a connection was last opened in another's place
}

// keptConn tells when the transport lets a connection go.
type keptConn struct {
	net.Conn
	once   sync.Once
	closed func()
}

func (c *keptConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.closed)
	return err
}

// rootQuestion asks for the root's name servers: every resolver has the
// answer, and the question tells it nothing. Asking it opens a connection.
var rootQuestion = []byte{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 1}

// Owns reports whether a local UDP port is one of this resolver's open sockets.
// The desk uses it to tell its own questions, coming back to it through the
// adapter, from an application's.
func (r *Upstream) Owns(port uint16) bool {
	_, ok := r.ports.Load(port)
	return ok
}

var errNoServers = errors.New("names: no resolver configured")

// Exchange sends msg and returns the first reply that answers it: one with the
// same ID and the same question.
func (r *Upstream) Exchange(ctx context.Context, msg []byte) ([]byte, error) {
	servers := r.Servers
	if r.Current != nil {
		servers = r.Current()
	}
	if len(servers) == 0 {
		return nil, errNoServers
	}
	id, q, ok := parseQuery(msg)
	if !ok {
		return nil, errors.New("names: not a query")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		resp []byte
		err  error
	}
	results := make(chan result, len(servers))
	ask := func(server Server) {
		resp, err := r.askOne(ctx, server, msg, id, q)
		results <- result{resp, err}
	}
	stagger := r.Stagger
	if stagger <= 0 {
		stagger = 400 * time.Millisecond
	}
	next := time.NewTimer(0)
	defer next.Stop()
	asked, pending := 0, 0
	var firstErr error
	for {
		select {
		case <-next.C:
			if asked < len(servers) {
				go ask(servers[asked])
				asked++
				pending++
				next.Reset(stagger)
			}
		case res := <-results:
			pending--
			if res.err == nil {
				return res.resp, nil
			}
			if firstErr == nil {
				firstErr = res.err
			}
			if asked == len(servers) && pending == 0 {
				return nil, firstErr
			}
			if pending == 0 { // nobody left to wait for: ask the next now
				next.Reset(0)
			}
		case <-ctx.Done():
			if firstErr != nil {
				return nil, firstErr
			}
			return nil, ctx.Err()
		}
	}
}

func (r *Upstream) dial() func(ctx context.Context, network, address string) (net.Conn, error) {
	if r.Dial != nil {
		return r.Dial
	}
	return (&net.Dialer{}).DialContext
}

// answers says whether resp is an answer to the question asked.
func answers(resp []byte, id uint16, q question) bool {
	rid, rq, _, _, _, ok := parseResponse(resp)
	return ok && rid == id && rq.Name == q.Name && rq.Type == q.Type && rq.Class == q.Class
}

// dialHost opens a connection to an https server: through Dial, the same way
// a UDP question goes, to the host's address or, for a name, to the first of
// those Lookup finds that takes it.
func (r *Upstream) dialHost(ctx context.Context, _, address string) (net.Conn, error) {
	if _, err := netip.ParseAddrPort(address); err == nil {
		return closedByReset(r.dial()(ctx, "tcp4", address))
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if r.Lookup == nil {
		return nil, fmt.Errorf("names: nobody to ask where %s is", host)
	}
	addrs, err := r.Lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("names: where %s is: %w", host, err)
	}
	for _, a := range addrs {
		var conn net.Conn
		if conn, err = closedByReset(r.dial()(ctx, "tcp4", net.JoinHostPort(a.String(), port))); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

// closedByReset has a connection end with a reset, which is sent once. A FIN,
// and what was written before it, is sent again until it is acknowledged: by
// a connection through the tunnel that would be after the tunnel's routes
// have gone, and so beside it.
func closedByReset(c net.Conn, err error) (net.Conn, error) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
	return c, err
}

func (r *Upstream) https(url string) *httpsServer {
	if h, ok := r.clients.Load(url); ok {
		return h.(*httpsServer)
	}
	h := &httpsServer{}
	conf := r.TLS.Clone()
	if conf == nil {
		conf = &tls.Config{}
	}
	conf.ClientSessionCache = tls.NewLRUClientSessionCache(4) // a reopened connection resumes
	keep, ping := r.keepFor, r.pingAfter
	if keep <= 0 {
		keep = keepFor
	}
	if ping <= 0 {
		ping = pingAfter
	}
	h.client = &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if r.stopped.Load() {
				return nil, errClosed // before a packet of the dial goes out
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(r.lifetime(), cancel)() // Close ends a dial under way
			conn, err := r.dialHost(ctx, network, address)
			if err != nil {
				return nil, err
			}
			k := &keptConn{Conn: conn}
			k.closed = func() { r.conns.Delete(k); r.reopen(h, url, keep) }
			r.conns.Store(k, struct{}{})
			if r.stopped.Load() { // closed while this was dialed
				k.Close()
				return nil, errClosed
			}
			return k, nil
		},
		TLSClientConfig:     conf,
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 2,
		// Let go by this end a quarter past the time it is kept ready for:
		// a connection closed at that time exactly was now and then taken
		// for one the server had closed within it, and opened again.
		IdleConnTimeout: keep + keep/4,
		HTTP2:           &http.HTTP2Config{SendPingTimeout: ping, PingTimeout: ping / 3},
	}}
	actual, _ := r.clients.LoadOrStore(url, h)
	return actual.(*httpsServer)
}

// post sends a question as RFC 8484 has it, on a connection kept from the
// question before where there is one. body is nil unless the status is 200.
func (h *httpsServer) post(ctx context.Context, url string, msg []byte) (body []byte, status string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(msg))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	// Asked again when a kept connection turns out to have been closed: the
	// key's empty value says the request may be, and sends no header.
	req.Header["Idempotency-Key"] = []string{}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<16)); err != nil {
		return nil, "", err
	}
	if resp.StatusCode != http.StatusOK {
		body = nil
	}
	return body, resp.Status, nil
}

func (r *Upstream) askHTTPS(ctx context.Context, server Server, msg []byte, id uint16, q question) ([]byte, error) {
	h := r.https(server.URL)
	body, status, err := h.post(ctx, server.URL, msg)
	if err != nil {
		return nil, err
	}
	if !answers(body, id, q) {
		return nil, fmt.Errorf("names: %s answered %s with what is no answer to the question", server.URL, status)
	}
	h.answered.Store(time.Now().UnixNano())
	return body, nil
}

// open has a connection to the server made, in the background. use: it is
// the start of a time the server is to be kept ready for.
func (r *Upstream) open(h *httpsServer, url string, use bool) {
	go func() {
		if r.opened != nil {
			defer r.opened()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if body, _, err := h.post(ctx, url, rootQuestion); err == nil && body != nil && use {
			h.answered.Store(time.Now().UnixNano())
		}
	}()
}

// reopen is called when a connection to the server has closed.
func (r *Upstream) reopen(h *httpsServer, url string, keep time.Duration) {
	gap := r.reopenGap
	if gap <= 0 {
		gap = reopenGap
	}
	now, last := time.Now().UnixNano(), h.reopened.Load()
	if r.stopped.Load() || now-h.answered.Load() > int64(keep) || now-last < int64(gap) || !h.reopened.CompareAndSwap(last, now) {
		return
	}
	r.open(h, url, false)
}

// Warm opens a connection to each https server, ahead of the first question.
func (r *Upstream) Warm() {
	for _, s := range r.Servers {
		if s.URL != "" {
			r.open(r.https(s.URL), s.URL, true)
		}
	}
}

var errClosed = errors.New("names: the resolver is closed")

// Close ends every connection to an https server, a question on its way or
// not, and every dial under way; none is made afterwards. A resolver asked
// through the tunnel is closed while the tunnel's routes still stand: what
// its connections send from then on would leave beside it.
func (r *Upstream) Close() {
	r.stopped.Store(true)
	r.lifetime()
	r.end()
	r.conns.Range(func(k, _ any) bool {
		k.(*keptConn).Close()
		return true
	})
}

// Addrs asks for a name's IPv4 addresses.
func (r *Upstream) Addrs(ctx context.Context, name string) ([]netip.Addr, error) {
	msg, ok := buildQuery(uint16(rand.Uint32()), name, typeA, netip.Prefix{})
	if !ok {
		return nil, fmt.Errorf("names: %q is not a name", name)
	}
	resp, err := r.Exchange(ctx, msg)
	if err != nil {
		return nil, err
	}
	_, _, rcode, _, found, _ := parseResponse(resp)
	if len(found) == 0 {
		return nil, fmt.Errorf("names: no address for %s (result code %d)", name, rcode)
	}
	out := make([]netip.Addr, len(found))
	for i, a := range found {
		out[i] = a.Addr
	}
	return out, nil
}

func (r *Upstream) askOne(ctx context.Context, server Server, msg []byte, id uint16, q question) ([]byte, error) {
	if server.URL != "" {
		return r.askHTTPS(ctx, server, msg, id, q)
	}
	conn, err := r.dial()(ctx, "udp4", server.Addr.String())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if la, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		port := uint16(la.Port)
		r.ports.Store(port, struct{}{})
		defer r.ports.Delete(port)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := conn.Write(msg); err != nil {
		return nil, err
	}
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("names: no answer from %v", server.Addr)
			}
			return nil, err
		}
		if answers(buf[:n], id, q) {
			return append([]byte(nil), buf[:n]...), nil
		}
		// Something else on the port: not an answer to this. Keep waiting.
	}
}
