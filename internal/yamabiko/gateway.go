// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// The gateway for the devices at home ([gateway]): a device that takes this
// machine for its gateway (and, best, for its DNS server) has its traffic
// carried as this machine's own -- into the tunnel, or out directly for
// what is routed so -- and its DNS, to whatever server it was sent, answered
// by way of the names desk: by the resolver that this machine has itself, as a
// router has, where that asks others so. Linux only. They are carried by IPv4:
// IPv6 that another router gives them, by which they would go out beside this
// machine, is kept from them as it is from this machine itself (route.ipv6).
//
//	[gateway]
//	enabled = true
//	lan = ["192.168.1.0/24"]  # by default the private networks this machine is on
func setupLANGateway(doc *conf.Doc, tunName, tunAddr string, desk *names.Desk, apps *appsRouter, out func() (iface, gateway string)) (func(), error) {
	given, err := prefixList(doc, "gateway.lan")
	if err != nil {
		return nil, err
	}
	tunSubnet, _, _ := netcfg.TunAddrs(tunAddr) // the devices at home are carried by IPv4
	dns := netip.MustParseAddr("1.1.1.1")
	if servers, _ := dnsServers(doc); len(servers) > 0 {
		dns = servers[0]
	}
	ipv6, _ := parseRouteIPv6(doc.Str("route.ipv6", ""))
	var seen string  // what of this machine it goes by
	var was []string // the networks it was last made for, and the way out
	undo := func() {}
	var leading sync.Mutex
	unlead := func() {}
	lead := func() {
		leading.Lock()
		defer leading.Unlock()
		var err error
		led := apps.inForce().led
		if unlead, err = netcfg.LeadIn(tunName, led); err != nil {
			log.Printf("yamabiko: gateway: rules about %v do not hold for what goes direct: %v", led, err)
		} else if len(led) > 0 {
			log.Printf("yamabiko: gateway: all that %v send comes in, for rules may refuse it", led)
		}
	}
	set := func() error {
		wan, _ := out()
		addrs, _ := net.InterfaceAddrs()
		here := fmt.Sprint(wan, addrs)
		if here == seen { // the doorbell rings at every route that comes
			return nil
		}
		seen = here
		lans := netcfg.LANGatewayNets(given, tunSubnet.Masked(), wan)
		now := append(slices.Clone(lans), wan)
		if slices.Equal(now, was) {
			return nil
		}
		was = now
		undo()
		undo = func() {}
		if len(lans) == 0 || wan == "" {
			log.Print("yamabiko: gateway: this machine is on no private network yet, or has no way out by IPv4, and waits for it")
			return nil
		}
		asked := asksByDesk(desk, lans)
		takeOut, err := netcfg.SetupLANGateway(lans, tunName, wan, dns, asked)
		if err != nil {
			return err
		}
		undo = takeOut
		log.Printf("yamabiko: gateway for %v: devices that use this machine as their gateway go the way its own traffic goes; their DNS goes to %v, through the names desk", lans, dns)
		if asked {
			log.Printf("yamabiko: gateway: what they ask this machine, its own resolver answers, and asks others through the names desk")
		}
		if ipv6 != routeIPv6Direct {
			end := netcfg.OnlyLANGateway(lans, tunSubnet.Addr())
			undo = func() { end(); takeOut() }
		}
		lead()
		return nil
	}
	ctx, stop := context.WithCancel(context.Background())
	news := netcfg.Changes(ctx)
	if err := set(); err != nil {
		stop()
		return nil, err
	}
	apps.leads.Store(&lead)
	done := make(chan struct{})
	go func() { // a network comes later than this, as one by Wi-Fi does, or the way out is another
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-news:
				if err := set(); err != nil {
					log.Printf("yamabiko: gateway: %v", err)
				}
			}
		}
	}()
	return func() {
		apps.leads.Store(nil)
		stop()
		<-done
		leading.Lock()
		defer leading.Unlock()
		unlead()
		undo()
	}, nil
}

// asksByDesk says whether this machine has a resolver for the devices on lans that asks others
// by way of the desk. It is asked for a name that is nobody's.
func asksByDesk(desk *names.Desk, lans []string) bool {
	at := hereIn(lans)
	if desk == nil || !at.IsValid() {
		return false
	}
	name := strings.ToLower(rand.Text()[:12]) + ".com"
	came := desk.Await(name)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = (&names.Upstream{Servers: plainResolvers([]netip.Addr{at})}).Addrs(ctx, name)
	select {
	case <-came:
		return true
	default:
		return false
	}
}

// hereIn is this machine's address in the first of nets that it is in.
func hereIn(nets []string) netip.Addr {
	own, _ := net.InterfaceAddrs()
	for _, n := range nets {
		for _, a := range own {
			p, _ := netip.ParsePrefix(n)
			if o, err := netip.ParsePrefix(a.String()); err == nil && p.Contains(o.Addr()) {
				return o.Addr()
			}
		}
	}
	return netip.Addr{}
}
