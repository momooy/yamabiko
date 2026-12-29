// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// The names desk: DNS questions read on the adapter, and each name sent the way
// its rule, or a probe, says. See internal/names.
//
// What it takes for domestic goes by route.domestic where the config does
// not say. The resolvers for names that go direct: for "cn" the two below,
// otherwise the machine's own network's (systemDomestic). The network a
// probe asks as for, and not the user's own, so that the resolver learns only
// the country: for "cn" 101.80.0.0/24, a consumer network there and, of the
// networks tried, the one CDNs answer most like a domestic resolver does;
// for another country its sample in the table (countries.Sample); for none,
// none, and then nothing is probed.
var (
	defaultDomesticDNS = []string{"223.5.5.5", "119.29.29.29"}
	defaultProbeDNS    = []string{"8.8.8.8", "8.8.4.4"}
)

const defaultProbeSubnet = "101.80.0.0/24"

func probeSubnetOf(home string) string {
	if home == "cn" {
		return defaultProbeSubnet
	}
	if p, ok := countries.Sample(home); ok {
		return p.String()
	}
	return ""
}

type namesConfig struct {
	Enabled  bool
	Auto     bool
	Remember bool // keep what probes found across restarts, encrypted
	Domestic []names.Server
	Probe    []names.Server
	Subnet   netip.Prefix
	// ServeStale keeps answers that come through the tunnel and gives them
	// again, for this long past their TTL while they are renewed; 0 keeps none.
	ServeStale time.Duration
	// AtOnce answers a name that was not asked for lately at once, by an address
	// that stands for it until its own is known (names/stand.go).
	AtOnce bool
	// SystemDomestic: Domestic is to be the machine's own resolvers, read
	// when the run starts.
	SystemDomestic bool
}

// probing says what the desk does with a name no rule names, for the log.
func (c namesConfig) probing() string {
	switch {
	case c.Auto:
		return fmt.Sprintf("probes ask %v as for %v", c.Probe, c.Subnet)
	case !c.Subnet.IsValid():
		return "nothing is probed (no country is home, and names.subnet names no network)"
	}
	return "nothing is probed (names.auto is off)"
}

// defaultServeStale: RFC 8767 suggests keeping stale answers a day or three
// for when no resolver answers; given at once on every question, as here, an
// hour bounds how long an address a name has left may be handed out.
const defaultServeStale = time.Hour

// resolverOf reads a resolver: an IPv4 address, asked over UDP, or an https
// address, asked as DNS over HTTPS. named says its host may be a name.
func resolverOf(key, raw string, named bool) (names.Server, error) {
	if !strings.Contains(raw, "://") {
		a, err := netip.ParseAddr(raw)
		if err != nil || !a.Is4() {
			return names.Server{}, fmt.Errorf("%s takes IPv4 addresses and addresses of DNS over HTTPS (as \"https://223.5.5.5/dns-query\"), got %q", key, raw)
		}
		return names.Server{Addr: netip.AddrPortFrom(a, 53)}, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return names.Server{}, fmt.Errorf("%s: %q is not an address of DNS over HTTPS, as \"https://223.5.5.5/dns-query\"", key, raw)
	}
	port := uint64(443)
	if u.Port() != "" {
		if port, err = strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return names.Server{}, fmt.Errorf("%s: %q has no port a server listens on", key, raw)
		}
	}
	a, err := netip.ParseAddr(u.Hostname())
	switch {
	case err == nil && a.Is4():
		return names.Server{Addr: netip.AddrPortFrom(a, uint16(port)), URL: raw}, nil
	case err == nil:
		return names.Server{}, fmt.Errorf("%s: %q is at an IPv6 address, and resolvers are asked over IPv4", key, raw)
	case !named:
		return names.Server{}, fmt.Errorf("%s: the host of %q must be an address, as \"https://8.8.8.8/dns-query\": its name could only be looked up outside the tunnel", key, raw)
	}
	return names.Server{URL: raw}, nil
}

func resolverList(d *conf.Doc, key string, def []string, named bool) ([]names.Server, error) {
	raw := def
	if d.Has(key) {
		raw = d.Strs(key)
	}
	var out []names.Server
	for _, s := range raw {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		r, err := resolverOf(key, s, named)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func plainResolvers(list []netip.Addr) []names.Server {
	out := make([]names.Server, len(list))
	for i, a := range list {
		out[i] = names.Server{Addr: netip.AddrPortFrom(a, 53)}
	}
	return out
}

// resolverAddrs is the addresses the resolvers are at, of those that are
// written by one.
func resolverAddrs(lists ...[]names.Server) []netip.Addr {
	var out []netip.Addr
	for _, list := range lists {
		for _, r := range list {
			if r.Addr.IsValid() {
				out = append(out, r.Addr.Addr())
			}
		}
	}
	return out
}

func parseNamesConfig(d *conf.Doc) (namesConfig, error) {
	c := namesConfig{Enabled: d.Bool("names.enabled", true), Auto: d.Bool("names.auto", true), Remember: d.Bool("names.remember", true), AtOnce: d.Bool("names.at-once", true)}
	home, err := domesticOf(d)
	if err != nil {
		return c, err
	}
	if c.SystemDomestic = home != "cn" && !d.Has("names.domestic"); !c.SystemDomestic {
		if c.Domestic, err = resolverList(d, "names.domestic", defaultDomesticDNS, true); err != nil {
			return c, err
		}
	}
	if c.Probe, err = resolverList(d, "names.probe", defaultProbeDNS, false); err != nil {
		return c, err
	}
	if raw := strings.TrimSpace(d.Str("names.subnet", probeSubnetOf(home))); raw == "" {
		c.Auto = false // no network to ask as for
	} else {
		c.Subnet, err = netip.ParsePrefix(raw)
		if err != nil || !c.Subnet.Addr().Is4() || c.Subnet.Bits() < 16 || c.Subnet.Bits() > 24 {
			// No narrower than a /24 (RFC 7871 section 11.1): a probe is not to
			// name anyone's address. No wider than a /16, or a CDN answers for a
			// province rather than a network.
			return c, fmt.Errorf("names.subnet must be an IPv4 network from /16 to /24, got %q", raw)
		}
		c.Subnet = c.Subnet.Masked()
	}
	c.ServeStale = defaultServeStale
	if raw := strings.TrimSpace(d.Str("names.serve-stale", "")); raw != "" {
		v, err := time.ParseDuration(raw)
		if err != nil || v < 0 {
			return c, fmt.Errorf("names.serve-stale must be a duration of 0 or more (0 keeps no answers), got %q", raw)
		}
		c.ServeStale = v
	}
	if c.Enabled && len(c.Domestic) == 0 && !c.SystemDomestic {
		return c, fmt.Errorf("names.domestic is empty: names to go direct have nobody to ask")
	}
	if c.Enabled && c.Auto && len(c.Probe) == 0 {
		return c, fmt.Errorf("names.probe is empty: with names.auto on, probes have nobody to ask")
	}
	return c, nil
}

// ruleKind is a route.rules line's first field.
func ruleKind(line string) string {
	kind, _, _ := strings.Cut(strings.TrimSpace(line), ",")
	return strings.TrimSpace(kind)
}

// splitRules parts route.rules into the rules about addresses and those about
// names.
func splitRules(raw []string) (addrRules, nameRules []string) {
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if names.IsNameRule(ruleKind(line)) {
			nameRules = append(nameRules, line)
		} else {
			addrRules = append(addrRules, line)
		}
	}
	return addrRules, nameRules
}

// nameRules reads the rules about names in a config whose file is at cfgPath:
// list files are found beside it.
func nameRules(d *conf.Doc, cfgPath string) (*names.Rules, error) {
	_, lines := splitRules(d.Strs("route.rules"))
	lanes, err := lanesFromDoc(d)
	if err != nil {
		return nil, err
	}
	r := names.NewRules(laneNames(lanes)...)
	for _, line := range lines {
		if err := r.Add(line, listsDir(cfgPath)); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// listsDir is where the lists its rules name are found: beside the config.
func listsDir(cfgPath string) string {
	if cfgPath == "" {
		return "."
	}
	return filepath.Dir(cfgPath)
}

// deskParts is what main hands the desk.
type deskParts struct {
	cfg       namesConfig
	rules     *names.Rules
	direct    []string              // the prefixes the split routes send outside the tunnel
	skip      []netip.Addr          // addresses never to route: resolvers, and servers
	server    func(netip.Addr) bool // of the servers that come to be known; nil: none do
	refuse6   bool
	carry6    bool
	physIndex int
	physName  string
	out       func() (iface, gateway string) // the way out of the machine now (netcfg.Routes.Out); nil: not known
	write     func([]byte) error
	byName    func(from netip.Addr, lane string, resolver netip.Addr) bool // names.Options.ByName; nil: nothing is answered at once
	ask       func(pkt []byte)
	hosts     names.HostRouter
	logf      func(string, ...any)
	// Where the two resolvers' sockets are opened: domestic ones outside the
	// tunnel whatever the routes say; probes, if nil, as the system routes them
	// (a run whose adapter is the system's opens them inside it itself).
	domesticDial, probeDial func(ctx context.Context, network, address string) (net.Conn, error)
}

// domesticUpstream is the resolvers for names that go direct.
func domesticUpstream(p deskParts) *names.Upstream {
	up := &names.Upstream{Servers: p.cfg.Domestic, Stagger: 300 * time.Millisecond, Dial: p.domesticDial}
	if p.cfg.SystemDomestic && p.out != nil {
		up.Current = domesticNow(p.cfg.Domestic, p.out)
	}
	for _, r := range p.cfg.Domestic {
		if r.URL != "" && !r.Addr.IsValid() {
			// A resolver's own name is asked of the machine's network's, the
			// same way out. Read now: later the system is pointed at the desk.
			boot := &names.Upstream{Servers: plainResolvers(machineResolvers(p.physIndex, p.physName)), Dial: up.Dial}
			up.Lookup = boot.Addrs
			break
		}
	}
	return up
}

// newDesk builds the desk and the two resolvers it asks.
func newDesk(p deskParts) (*names.Desk, error) {
	opt, err := deskOptions(p)
	if err != nil {
		return nil, err
	}
	return names.New(opt), nil
}

func deskOptions(p deskParts) (names.Options, error) {
	set, err := names.NewSet(p.direct)
	if err != nil {
		return names.Options{}, err
	}
	skip := make(map[netip.Addr]bool, len(p.skip))
	for _, a := range p.skip {
		skip[a] = true
	}
	domestic := domesticUpstream(p)
	// Asked through the tunnel: a plain socket, which the system routes in.
	probe := &names.Upstream{Servers: p.cfg.Probe, Stagger: 500 * time.Millisecond,
		Dial: (&net.Dialer{}).DialContext}
	if p.probeDial != nil {
		probe.Dial = p.probeDial
	}
	if !p.cfg.AtOnce {
		p.byName = nil
	}
	return names.Options{
		Rules:      p.rules,
		Direct:     set,
		Skip:       func(a netip.Addr) bool { return skip[a] || p.server != nil && p.server(a) },
		Auto:       p.cfg.Auto,
		Refuse6:    p.refuse6,
		Carry6:     p.carry6,
		Domestic:   domestic,
		Tunnel:     probe,
		Subnet:     p.cfg.Subnet,
		Findings:   cacheFingerprint(p.cfg, p.direct),
		Own:        func(port uint16) bool { return probe.Owns(port) || domestic.Owns(port) },
		Routes:     p.hosts,
		Hosts:      insideNamed,
		HostsAt:    func(a netip.Addr) bool { return insideAsked(a) && !skip[a] }, // a resolver may be there as well
		ServeStale: p.cfg.ServeStale,
		ByName:     p.byName,
		Ask:        p.ask,
		ToApp:      p.write,
		Logf:       p.logf,
	}, nil
}

// runDesk runs the desk until ctx ends, then takes out its routes; the
// returned func waits for that. With a cache, what the desk's probes find is
// kept ten minutes after there is something new, and when it stops.
func runDesk(ctx context.Context, desk *names.Desk, hosts *netcfg.HostRoutes, cache *namesCache) (wait func()) {
	done := make(chan struct{})
	if cache != nil {
		go func() {
			for more := desk.Learned.Next(); ; {
				select {
				case <-ctx.Done():
					return
				case <-more:
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(10 * time.Minute):
				}
				more = desk.Learned.Next()
				if err := cache.save(desk, false); err != nil {
					log.Printf("yamabiko: names: what the probes found could not be kept: %v", err)
				}
			}
		}()
	}
	go func() {
		desk.Run(ctx)
		if cache != nil {
			if err := cache.save(desk, false); err != nil {
				log.Printf("yamabiko: names: what the probes found could not be kept: %v", err)
			}
		}
		if hosts != nil {
			hosts.Close()
		}
		close(done)
	}()
	return func() { <-done }
}

// openNamesCache gives the desk what an earlier run's kept, its answers only
// where they were asked from the same exits, and
// returns the cache to keep this run's in. With names.remember off it keeps
// nothing, and removes what an earlier run kept: turned off, nothing of the
// sites visited is left on disk.
func openNamesCache(desk *names.Desk, nc namesConfig, direct []string, exits, data, key string) *namesCache {
	if !nc.Remember {
		for _, p := range []string{data, key} {
			if err := os.Remove(p); err == nil {
				log.Printf("yamabiko: names: names.remember is off; removed %s", p)
			}
		}
		return nil
	}
	c := &namesCache{data: data, keyPath: key, fingerprint: cacheFingerprint(nc, direct)}
	c.from(func() string { return exits })
	n, err := c.load(desk)
	switch {
	case err != nil:
		log.Printf("yamabiko: names: what an earlier run kept is not used (%v); starting afresh", err)
	case n > 0:
		log.Printf("yamabiko: names: %d names, sites and answers of an earlier run, kept encrypted in %s", n, data)
	}
	return c
}
