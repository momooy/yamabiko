// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"encoding/binary"
	"time"
)

// A question asked through the tunnel costs the tunnel's round trip, and the system asks again
// each time an answer's TTL runs out. So the desk keeps the answers the tunnel brings back and
// gives them again:
//
//   - while one holds, at once, its TTLs less the time it has been kept; in its last tenth the
//     question also goes on through the tunnel, and what comes back renews it;
//   - for ServeStale after it has run out, at once too, saying it holds 30 seconds (RFC 8767,
//     section 4), while the question goes on to renew it.
//
// Every address given is still one a resolver gave, and goes to the application after the routes
// it calls for. One kept too long costs a connection to an address the name has since left, once.
// Answers of the domestic resolvers, which are near, are not kept. The others are kept across
// restarts too (Remember): of the names of forty pages opened a second time, 92 in 100 had been
// asked for the first.

const (
	maxCached   = 4096
	staleTTL    = 30 // seconds: what a stale answer says it holds
	prefetchAt  = 10 // a holding answer is renewed in its last 1/prefetchAt
	maxRenewals = 256
)

type cacheKey struct {
	name string
	typ  uint16
}

// cached is an answer kept: the resolver's message as it came.
type cached struct {
	msg     []byte
	qend    int   // where its question ends
	ttls    []int // where its records' TTLs are (not the OPT record's)
	ttl     uint32
	at      time.Time
	renewal time.Time // a question renewing it is out until then
}

// renewal is a question let through the tunnel to renew an answer already
// given: what comes back goes into the cache, not to the application.
type renewal struct {
	key   cacheKey
	until time.Time
}

// keptTTLs finds the TTLs of the records of a response whose question ends at
// qend, OPT left out, and the least of them.
func keptTTLs(msg []byte, qend int) (offs []int, least uint32, ok bool) {
	n := int(binary.BigEndian.Uint16(msg[6:])) + int(binary.BigEndian.Uint16(msg[8:])) + int(binary.BigEndian.Uint16(msg[10:]))
	off := qend
	least = ^uint32(0)
	for ; n > 0; n-- {
		_, next, ok := readName(msg, off)
		if !ok || next+10 > len(msg) {
			return nil, 0, false
		}
		typ := binary.BigEndian.Uint16(msg[next:])
		rdlen := int(binary.BigEndian.Uint16(msg[next+8:]))
		if next+10+rdlen > len(msg) {
			return nil, 0, false
		}
		if typ != typeOPT {
			offs = append(offs, next+4)
			least = min(least, binary.BigEndian.Uint32(msg[next+4:]))
		}
		off = next + 10 + rdlen
	}
	return offs, least, len(offs) > 0
}

// keepLocked keeps msg, the tunnel's answer to q, if it is one worth keeping:
// a full answer, with records, that says it holds at all.
func (d *Desk) keepLocked(q question, msg []byte, now time.Time) {
	if d.opt().ServeStale <= 0 || len(msg) < dnsHeader {
		return
	}
	flags := binary.BigEndian.Uint16(msg[2:])
	if flags&0xF != rcodeOK || flags&0x0200 != 0 || binary.BigEndian.Uint16(msg[6:]) == 0 {
		return
	}
	offs, least, ok := keptTTLs(msg, q.end)
	if !ok || least == 0 {
		return
	}
	key := cacheKey{q.Name, q.Type}
	if _, ok := d.cache[key]; !ok && len(d.cache) >= maxCached {
		d.sweepCacheLocked(now)
		for len(d.cache) >= maxCached { // still full: the one kept longest goes
			var oldest cacheKey
			var at time.Time
			for k, c := range d.cache {
				if at.IsZero() || c.at.Before(at) {
					oldest, at = k, c.at
				}
			}
			delete(d.cache, oldest)
		}
	}
	d.cache[key] = &cached{msg: append([]byte(nil), msg...), qend: q.end, ttls: offs, ttl: least, at: now}
	d.expireLocked(d.staleAt(d.cache[key]))
	d.learned++
	d.Learned.Tell()
}

// Answer is a kept answer as Remember gives it: a resolver's message, and when
// it came.
type Answer struct {
	Msg []byte    `json:"m"`
	At  time.Time `json:"t"`
}

// recallLocked takes back an answer an earlier run kept, unless it is past
// giving or this run has one, and says whether it did.
func (d *Desk) recallLocked(a Answer, now time.Time) bool {
	_, q, _, _, _, ok := parseResponse(a.Msg)
	if !ok || d.cache[cacheKey{q.Name, q.Type}] != nil || a.At.After(now) {
		return false
	}
	d.keepLocked(q, a.Msg, a.At)
	c := d.cache[cacheKey{q.Name, q.Type}]
	if c != nil && !d.staleAt(c).After(now) {
		delete(d.cache, cacheKey{q.Name, q.Type})
		return false
	}
	return c != nil
}

// staleAt is when an answer is past giving.
func (d *Desk) staleAt(c *cached) time.Time {
	return c.at.Add(time.Duration(c.ttl)*time.Second + d.opt().ServeStale)
}

// sweepCacheLocked lets go of answers past giving and renewals past waiting for.
func (d *Desk) sweepCacheLocked(now time.Time) {
	for k, c := range d.cache {
		if !d.staleAt(c).After(now) {
			delete(d.cache, k)
		}
	}
	for k, r := range d.renewals {
		if !r.until.After(now) {
			delete(d.renewals, k)
		}
	}
}

// fromCache answers u's question, q, from the cache when it may, after the
// routes the answer calls for; dec says what became of the name. served says
// it did; forward that the question is to go on through the tunnel all the
// same, to renew the answer.
func (d *Desk) fromCache(u datagram, q question, dec Decision, now time.Time) (served, forward bool) {
	if d.opt().ServeStale <= 0 {
		return false, false
	}
	key := cacheKey{q.Name, q.Type}
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.cache[key]
	if c == nil {
		return false, false
	}
	age := now.Sub(c.at)
	life := time.Duration(c.ttl) * time.Second
	stale := age >= life
	if (stale && age >= life+d.opt().ServeStale) || q.end != c.qend {
		return false, false
	}
	msg := append([]byte(nil), c.msg...)
	copy(msg[:2], u.Payload[:2])                           // the question's ID
	copy(msg[dnsHeader:q.end], u.Payload[dnsHeader:q.end]) // and the question as it was asked, letter case and all
	secs := uint32(age / time.Second)
	for _, off := range c.ttls {
		ttl := uint32(staleTTL)
		if !stale {
			ttl = max(binary.BigEndian.Uint32(c.msg[off:])-secs, 1)
		}
		binary.BigEndian.PutUint32(msg[off:], ttl)
	}
	if (stale || age >= life-life/prefetchAt) && !c.renewal.After(now) && len(d.renewals) < maxRenewals {
		c.renewal = now.Add(answerTimeout)
		d.renewals[holdKey{u.Src, u.Dst, binaryID(u.Payload)}] = renewal{key, c.renewal}
		d.expireLocked(c.renewal)
		forward = true
	}
	pkt, ok := buildUDP(u.Dst, u.Src, msg)
	if !ok {
		return false, false
	}
	if stale {
		d.stats.Stale++
		dec.Asked = "stale"
	} else {
		d.stats.Cached++
		dec.Asked = "cache"
	}
	_, _, _, _, addrs, _ := parseResponse(msg)
	rules := d.rules.Load()
	verdict, rule := rules.Match(q.Name)
	lane := ""
	if verdict != Proxy {
		verdict = None // as RouteInbound learns a tunnel answer
	} else {
		lane = rule.Lane
		dec.Lane = lane
	}
	changes := d.table.learn(now, q.Name, verdict, rules.direct > 0, addrs)
	d.expireLocked(now.Add(d.table.hold))
	d.table.place(now, lane, addrs)
	d.noteLocked(now, q, dec, addrs, changes)
	d.enqueue(changes, func() { _ = d.opt().ToApp(pkt) })
	return true, forward
}

// renewedLocked takes the answer to a question let through to renew one
// already given: kept, and not for the application. It says whether pkt's
// answer, msg to q, was one.
func (d *Desk) renewedLocked(key holdKey, q question, msg []byte, now time.Time) bool {
	r, ok := d.renewals[key]
	if !ok || r.key.name != q.Name || r.key.typ != q.Type {
		return false
	}
	delete(d.renewals, key)
	if c := d.cache[r.key]; c != nil {
		c.renewal = time.Time{}
	}
	d.keepLocked(q, msg, now)
	d.stats.Renewed++
	return true
}
