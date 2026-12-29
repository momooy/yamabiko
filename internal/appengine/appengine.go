// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package appengine is the data plane of routing by application. It sits
// between the TUN device and the tunnel: every outbound packet is classified
// (internal/approute) and goes by its bucket --
//
//	proxy  -> through the tunnel
//	direct -> to the direct sink, which sends it out of the physical
//	          interface (internal/netstack), beside the tunnel
//	smart  -> through the tunnel, its DNS turned to a resolver beyond it, so
//	          that the application is given the addresses a client at the
//	          tunnel's far end would be (dnsSteer)
package appengine

import (
	"net/netip"
	"sync/atomic"

	"github.com/AFK-in-RL/yamabiko/internal/approute"
)

// Stats is a snapshot of per-bucket activity for the control plane / GUI.
type Stats struct {
	Proxy      uint64 `json:"proxy"`
	Direct     uint64 `json:"direct"`
	Smart      uint64 `json:"smart"`
	DNSSteered uint64 `json:"dns_steered"`
}

// Engine is what the tunnel's client asks of each packet (relay.PacketRouter).
type Engine struct {
	router *approute.Router
	dns    *dnsSteer          // nil if no resolver (smart == plain proxy)
	direct func([]byte) error // nil: direct flows go through the tunnel

	cProxy, cDirect, cSmart, cDNSSteer atomic.Uint64
}

// New builds an engine. dnsResolver is the resolver beyond the tunnel for the
// smart bucket (zero: its DNS is left alone); direct takes the packets of
// direct flows (nil: they go through the tunnel).
func New(router *approute.Router, dnsResolver netip.Addr, direct func([]byte) error) *Engine {
	if router == nil {
		router = approute.NewRouter(nil, nil)
	}
	e := &Engine{router: router, direct: direct}
	if dnsResolver.Is4() {
		e.dns = newDNSSteer(dnsResolver)
	}
	return e
}

// RouteOutbound classifies a packet read from the TUN and reports whether
// the caller should send it through the tunnel: a direct flow's is given to
// the direct sink instead, unless there is none or it fails, and a smart
// flow's DNS is turned to the resolver in place.
func (e *Engine) RouteOutbound(pkt []byte) (forward bool) {
	d, _ := e.router.DecidePacket(pkt)
	switch d.Bucket {
	case approute.Direct:
		e.cDirect.Add(1)
		return e.direct == nil || e.direct(pkt) != nil
	case approute.Smart:
		e.cSmart.Add(1)
		if e.dns != nil && e.dns.Query(pkt) {
			e.cDNSSteer.Add(1)
		}
	default:
		e.cProxy.Add(1)
	}
	return true
}

// RouteInbound sees to a packet from the tunnel before the caller writes it
// to the TUN: a turned DNS answer gets the source its question was sent to.
// It always lets the packet through.
func (e *Engine) RouteInbound(pkt []byte) bool {
	if e.dns != nil {
		e.dns.Reply(pkt)
	}
	return true
}

// Has says whether a rule about addresses has addr.
func (e *Engine) Has(addr netip.Addr) bool { return e.router.Has(addr) }

// Snapshot returns current counters for the control plane.
func (e *Engine) Snapshot() Stats {
	return Stats{Proxy: e.cProxy.Load(), Direct: e.cDirect.Load(), Smart: e.cSmart.Load(), DNSSteered: e.cDNSSteer.Load()}
}
