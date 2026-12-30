// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// homeward opens what goes direct by a rule about who connects. Whoever asked for its address was not known by then, and
// was told what is near the exit. A site that is in the home country as well is tried there too, and whichever of the two answers
// first is taken: no connection takes longer for that.
type homeward struct {
	netstack.Dialer
	apps *appsRouter
}

var errNotAtHome = errors.New("the site is not in the home country")

func (d homeward) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	name := ""
	at, err := netip.ParseAddrPort(addr)
	if err == nil && network[0] == 't' {
		name = d.apps.abroad(ctx, flowKey{Src: netstack.Source(ctx), Dst: at})
	}
	if name == "" {
		return d.Dialer.DialContext(ctx, network, addr)
	}
	type made struct {
		net.Conn
		err error
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	both := make(chan made, 2) // the arbiter: of the two the first that is connected is taken
	go func() { c, err := d.Dialer.DialContext(ctx, network, addr); both <- made{c, err} }()
	go func() {
		for _, a := range d.apps.desk.AtHome(ctx, name) {
			if c, err := d.Dialer.DialContext(ctx, network, netip.AddrPortFrom(a, at.Port()).String()); err == nil {
				both <- made{c, nil}
				return
			}
		}
		both <- made{nil, errNotAtHome}
	}()
	first := <-both
	if first.err != nil {
		if second := <-both; second.err == nil || first.err == errNotAtHome {
			return second.Conn, second.err
		}
		return nil, first.err
	}
	go func() {
		if late := <-both; late.err == nil {
			_ = late.Close()
		}
	}()
	return first.Conn, nil
}

// abroad is the name of the site that f goes to, if it is to go direct for who has begun it, and to an address that is not of the
// home country. Of the names that an address may have only the program can say which one it means.
func (a *appsRouter) abroad(ctx context.Context, f flowKey) string {
	if a.desk == nil {
		return ""
	}
	w, _ := a.way(f)
	kind, _, _, _ := approute.Fields(w.By)
	switch to := f.Dst.Addr(); {
	case w.To != approute.Direct || !approute.Reads(kind):
		return ""
	case names.StandIns.Contains(to):
		return a.desk.At(to).Name
	case f.Dst.Port() != 443 && f.Dst.Port() != 80 || a.desk.Outside(to):
		return ""
	}
	return nameSaid(ctx, netstack.Sent)
}
