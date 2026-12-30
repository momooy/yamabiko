// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package flows keeps a book of connections, their scoreboard: each one yamabiko
// ends here and opens again elsewhere, by which way it went, and how much has
// gone each way.
package flows

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/ferry"
	"github.com/AFK-in-RL/tsubasa/news"
)

const (
	failedFor = time.Minute // a connection that came to nothing is in the book this long after
	failedMax = 256
	lookedFor = 5 * time.Second // and somebody is looking this long after a look, or while he waits for News
)

// Book is the connections open now, and those of the last minute that came to
// nothing. The zero value is an empty one, and nil keeps none.
type Book struct {
	// Opened is called for each new connection while somebody looks at the
	// book, on a goroutine of its own. Set before the book is used.
	Opened func(*Flow)
	// News is told when a connection opens, ends or carries something.
	News news.News

	mu     sync.Mutex
	open   map[*Flow]bool
	failed []*Flow // oldest first
	looked atomic.Int64
}

// Flow is one connection. Its methods do nothing on nil.
type Flow struct {
	UDP      bool
	Src, Dst netip.AddrPort // the application's end, and where it asked to go
	Host     string         // the name it asked for, where it gave one
	Way      Way
	Refused  bool // it was let go nowhere (Refuse)
	Began    time.Time

	book     *Book
	up, down atomic.Uint64
	last     atomic.Int64         // when bytes last went either way, unix nanoseconds
	note     atomic.Value         // what the book's owner keeps of it
	far      atomic.Pointer[conn] // its far side, once there is one
	problem  string
	ended    time.Time
}

// Way is where a connection went: the exit that opened it, and the lane that
// said so. Neither: outside the tunnel. By is the rule by which it did, if one had it, and Line where in that, of a script.
type Way struct {
	Exit, Lane, By string
	Line           int
}

// Open enters a connection, which goes by way.
func (b *Book) Open(udp bool, src, dst netip.AddrPort, host string, way Way) *Flow {
	if b == nil {
		return nil
	}
	f := &Flow{UDP: udp, Src: src, Dst: dst, Host: host, Way: way, Began: time.Now(), book: b}
	f.last.Store(f.Began.UnixNano())
	b.mu.Lock()
	if b.open == nil {
		b.open = map[*Flow]bool{}
	}
	b.open[f] = true
	b.mu.Unlock()
	watched := b.News.Watched()
	b.News.Tell()
	if b.Opened != nil && (watched || time.Since(time.Unix(0, b.looked.Load())) < lookedFor) {
		go b.Opened(f)
	}
	return f
}

// Refuse enters a connection that is let go nowhere, and why: once, whatever is sent on it.
func (b *Book) Refuse(udp bool, src, dst netip.AddrPort, host string, way Way, why error) *Flow {
	if b == nil {
		return nil
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.forget(now)
	for _, f := range b.failed {
		if f.UDP == udp && f.Src == src && f.Dst == dst {
			return f
		}
	}
	f := &Flow{UDP: udp, Src: src, Dst: dst, Host: host, Way: way, Refused: true, Began: now, book: b, problem: why.Error(), ended: now}
	f.last.Store(now.UnixNano())
	b.failed = append(b.failed, f)
	b.News.Tell()
	return f
}

// Look is what the book has: the connections open now, and the ones that came
// to nothing.
func (b *Book) Look() []*Flow {
	if b == nil {
		return nil
	}
	now := time.Now()
	b.looked.Store(now.UnixNano())
	b.mu.Lock()
	defer b.mu.Unlock()
	b.forget(now)
	out := make([]*Flow, 0, len(b.open)+len(b.failed))
	for f := range b.open {
		out = append(out, f)
	}
	return append(out, b.failed...)
}

// Cut closes the connections which says, so that who had one opens another,
// and counts them.
func (b *Book) Cut(which func(*Flow) bool) int {
	b.mu.Lock()
	var cut []*conn
	for f := range b.open {
		if c := f.far.Load(); c != nil && which(f) {
			cut = append(cut, c)
		}
	}
	b.mu.Unlock()
	for _, c := range cut {
		ferry.Cut(c)
	}
	return len(cut)
}

func (b *Book) forget(now time.Time) {
	n := max(0, len(b.failed)-failedMax)
	for n < len(b.failed) && now.Sub(b.failed[n].ended) > failedFor {
		n++
	}
	b.failed = append(b.failed[:0], b.failed[n:]...)
}

// Note and Noted keep something with the connection for the book's owner.
func (f *Flow) Note(v any) { f.note.Store(v) }
func (f *Flow) Noted() any { return f.note.Load() }

// Amounts is how many bytes the application has sent and been given, and when
// the last of them went.
func (f *Flow) Amounts() (up, down uint64, last time.Time) {
	return f.up.Load(), f.down.Load(), time.Unix(0, f.last.Load())
}

// Problem is why the connection came to nothing; "" while it is open.
func (f *Flow) Problem() string {
	f.book.mu.Lock()
	defer f.book.mu.Unlock()
	return f.problem
}

// End takes the connection out of the book. One that ends for why with nothing
// ever come from the far end stays a while, with that for its problem.
func (f *Flow) End(why error) {
	if f == nil {
		return
	}
	b := f.book
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.open[f] {
		return
	}
	delete(b.open, f)
	b.News.Tell()
	if why == nil || f.down.Load() > 0 {
		return
	}
	f.problem, f.ended = why.Error(), time.Now()
	b.failed = append(b.failed, f)
	b.forget(f.ended)
}

// Over is c, the connection's far side, with what is read from it and written
// to it counted, and the connection over when c is closed.
func (f *Flow) Over(c net.Conn) net.Conn {
	if f == nil {
		return c
	}
	far := &conn{Conn: c, f: f}
	f.far.Store(far)
	return far
}

type conn struct {
	net.Conn
	f   *Flow
	why atomic.Pointer[error] // what a read failed with, while c was open
}

func (c *conn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.count(&c.f.down, n)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrDeadlineExceeded) {
		c.why.CompareAndSwap(nil, &err)
	}
	return n, err
}

// WaitRead is ferry.Waiter, where the connection is one or can be waited for.
func (c *conn) WaitRead() bool { return ferry.Wait(c.Conn) }

// Cut is ferry.Cut's. The connection is over first: a Read that waits there fails of it, and
// that is no problem of the far end's.
func (c *conn) Cut() {
	c.over()
	ferry.Cut(c.Conn)
}

func (c *conn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.count(&c.f.up, n)
	return n, err
}

func (c *conn) count(to *atomic.Uint64, n int) {
	if n > 0 {
		to.Add(uint64(n))
		c.f.last.Store(time.Now().UnixNano())
		c.f.book.News.Tell()
	}
}

// CloseWrite passes a half-close on, or closes a connection that has none.
func (c *conn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}

func (c *conn) Close() error {
	c.over()
	return c.Conn.Close()
}

func (c *conn) over() {
	var why error
	if e := c.why.Load(); e != nil {
		why = *e
	}
	c.f.End(why)
}
