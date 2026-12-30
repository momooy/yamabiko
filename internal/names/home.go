// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"time"
)

// A program that goes direct has asked for its sites as all others do, and been given what is near the exit. AtHome is what it
// would have been given without a tunnel: a site that is served in the home country too is reached there.

// home is what the resolvers there have said of a name.
type home struct {
	*answer
	until time.Time
}

const (
	maxHomes  = 1024
	homeAtMin = time.Minute // for which an answer counts at least, whatever its TTL
	homeAtMax = time.Hour
)

// AtHome is where name is in the home country, as the resolvers for that say: none if it is not, or if they have not said by
// the time that ctx is over.
func (d *Desk) AtHome(ctx context.Context, name string) []netip.Addr {
	opt, now := d.opt(), d.opt().Now()
	if opt.Domestic == nil || name == "" || opt.home() == nil || len(opt.home().lo) == 0 {
		return nil
	}
	d.mu.Lock()
	h, ok := d.homes[name]
	if !ok || h.isKnown() && !now.Before(h.until) {
		if d.homes == nil || len(d.homes) >= maxHomes {
			d.homes = map[string]*home{}
		}
		h = &home{answer: &answer{known: make(chan struct{})}}
		d.homes[name] = h
		go d.askHome(opt, name, h)
	}
	d.mu.Unlock()
	select {
	case <-h.known:
		return h.addrs
	case <-ctx.Done():
		return nil
	}
}

func (d *Desk) askHome(opt *Options, name string, h *home) {
	defer close(h.known) // the doorbell of who waits (AtHome)
	h.until = opt.Now().Add(homeAtMin)
	msg, ok := buildQuery(uint16(rand.Uint32()), name, typeA, netip.Prefix{})
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerTimeout)
	defer cancel()
	resp, err := opt.Domestic.Exchange(ctx, msg)
	if err != nil {
		return
	}
	_, _, _, _, addrs, _ := parseResponse(resp)
	for _, a := range addrs {
		if opt.home().Contains(a.Addr) {
			h.addrs = append(h.addrs, a.Addr)
			h.until = opt.Now().Add(min(max(time.Duration(a.TTL)*time.Second, homeAtMin), homeAtMax))
		}
	}
}
