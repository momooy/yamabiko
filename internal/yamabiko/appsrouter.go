// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"fmt"
	"log"
	"net/netip"
	"reflect"
	"runtime"
	"sync/atomic"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/appengine"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
)

// appsRouter is where a packet is classified by the application it is of, and by the rules about
// addresses: smart flows get their DNS steered to an overseas resolver, and direct ones bypass the
// tunnel through a native netstack. (Where the physical interface cannot be found they fall back to
// the tunnel.) With neither [apps] nor such a rule it passes everything.
type appsRouter struct {
	engine atomic.Pointer[appengine.Engine]
	direct atomic.Pointer[netstack.Engine] // made when it is first needed, and kept
	open   func() (*netstack.Engine, error)
	by     []any // what the engine was made by, to tell another
}

func (a *appsRouter) RouteOutbound(pkt []byte) bool {
	e := a.engine.Load()
	return e == nil || e.RouteOutbound(pkt)
}

func (a *appsRouter) RouteInbound(pkt []byte) bool {
	e := a.engine.Load()
	return e == nil || e.RouteInbound(pkt)
}

// has says whether a rule about addresses has a.
func (a *appsRouter) has(addr netip.Addr) bool {
	e := a.engine.Load()
	return e != nil && e.Has(addr)
}

// status is what the control plane says of it.
func (a *appsRouter) status(m map[string]any) {
	if a == nil {
		return
	}
	if e := a.engine.Load(); e != nil {
		m["apps"] = e.Snapshot() // live per-bucket counters
	}
	if ns := a.direct.Load(); ns != nil {
		m["direct_engine"] = ns.Snapshot() // native direct: tcp/udp/dial-fail
	}
}

// goBy has it classify as d says. What is under way of an application that goes another way now is
// cut, and begins again there.
func (a *appsRouter) goBy(ctx context.Context, d *conf.Doc) error {
	rules, _ := splitRules(d.Strs("route.rules"))
	lanes, _ := lanesFromDoc(d)                // validated
	_, rules, _ = splitLaneRules(rules, lanes) // the address rules that name a lane are not the engine's
	pol, err := appPolicy(d, rules)
	if err != nil {
		return err
	}
	if pol.Empty() {
		a.engine.Store(nil)
		a.by = nil
		return nil
	}
	if !procmatch.Supported() {
		// Without a way to tell whose a connection is, and without a way to
		// send one out of the physical interface, the rules would be
		// ignored or loop back into the tunnel. Say so now.
		return fmt.Errorf("routing by application ([apps], and the rules in route.rules that are not about names) is not available on %s; route.direct keeps networks off the tunnel", runtime.GOOS)
	}
	resolver, err := parseIPv4ConfigAddr("apps.smart-dns", d.Str("apps.smart-dns", "1.1.1.1"), "1.1.1.1")
	if err != nil {
		return err
	}
	by := []any{pol, resolver}
	if reflect.DeepEqual(by, a.by) {
		return nil // a rule about names was another
	}
	a.by = by
	if a.direct.Load() == nil && a.open != nil {
		ns, err := a.open()
		if err != nil {
			log.Printf("yamabiko: %v; direct -> proxy", err)
		} else {
			log.Print("yamabiko: what goes direct is opened by a stack here, out of the physical interface")
			a.direct.Store(ns)
			go ns.Run(ctx)
		}
	}
	var toDirect func([]byte) error
	if ns := a.direct.Load(); ns != nil {
		toDirect = func(p []byte) error { ns.Inject(p); return nil }
	}
	a.engine.Store(appengine.New(approute.NewRouter(pol, procmatch.New()), resolver, toDirect))
	log.Printf("yamabiko: per-app routing ON — smart-dns=%s", resolver)
	if d.Bool("apps.enabled", false) && !procmatch.SeesOthers() {
		log.Print("yamabiko: [apps] cannot tell which program a connection is of, and sends all by the default group: yamabiko lacks CAP_SYS_PTRACE and CAP_DAC_READ_SEARCH, which its systemd unit has given it since 312.25")
	}
	return nil
}

func (a *appsRouter) Close() {
	if ns := a.direct.Load(); ns != nil {
		ns.Close()
	}
}
