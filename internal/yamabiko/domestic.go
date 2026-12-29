// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// route.domestic names the country that is home: its networks (internal/
// countries) stay outside the tunnel, and what the names desk takes for
// domestic goes by it. "none" is no country. Not given, it is "cn", as the
// key it takes the place of had it: route.china-direct, still read, where
// true is "cn" and false "none".
const (
	domesticDefault = "cn"
	domesticNone    = "none"
)

func domesticOf(d *conf.Doc) (string, error) {
	v := strings.ToLower(strings.TrimSpace(d.Str("route.domestic", "")))
	if d.Has("route.china-direct") {
		if v != "" {
			return "", errors.New("route.china-direct is the older way to write route.domestic: give one of the two")
		}
		if d.Bool("route.china-direct", true) {
			return "cn", nil
		}
		return domesticNone, nil
	}
	switch {
	case v == "":
		return domesticDefault, nil
	case v == domesticNone, countries.Has(v):
		return v, nil
	}
	return "", fmt.Errorf("route.domestic is a country's code, as \"cn\" or \"jp\", or \"none\": the table has no %q", v)
}

// domesticCIDRs is the networks route.domestic keeps outside the tunnel, less
// the resolvers that are asked through it. A country may hold one of those
// (8.8.8.8 is registered in the United States): its questions would leave
// beside the tunnel, in the clear and unseen by the names desk.
func domesticCIDRs(d *conf.Doc) []string {
	home, _ := domesticOf(d) // validated at startup
	return carve(countries.CIDRs(home), throughResolvers(d))
}

// throughResolvers are the resolvers that are asked through the tunnel.
func throughResolvers(d *conf.Doc) []netip.Addr {
	through := dnsOrNone(d)
	if nc, err := parseNamesConfig(d); err == nil {
		through = append(through, resolverAddrs(nc.Probe)...)
	}
	if a, err := netip.ParseAddr(strings.TrimSpace(d.Str("apps.smart-dns", "1.1.1.1"))); err == nil {
		through = append(through, a)
	}
	return through
}

// carve is the networks of cidrs without the addresses of out: a network
// that holds one is cut into those beside it.
func carve(cidrs []string, out []netip.Addr) []string {
	for _, a := range out {
		for i, s := range cidrs {
			p, err := netip.ParsePrefix(s)
			if err != nil || !a.Is4() || !p.Contains(a) {
				continue
			}
			var beside []string
			for _, b := range besides(p, a) {
				beside = append(beside, b.String())
			}
			cidrs = append(append(append([]string{}, cidrs[:i]...), beside...), cidrs[i+1:]...)
			break
		}
	}
	return cidrs
}

// besides are the networks p is cut into to leave the IPv4 address a out.
func besides(p netip.Prefix, a netip.Addr) []netip.Prefix {
	var out []netip.Prefix
	for p = p.Masked(); p.Bits() < 32; {
		lo := netip.PrefixFrom(p.Addr(), p.Bits()+1)
		b := lo.Addr().As4()
		binary.BigEndian.PutUint32(b[:], binary.BigEndian.Uint32(b[:])|1<<(32-lo.Bits()))
		hi := netip.PrefixFrom(netip.AddrFrom4(b), lo.Bits())
		if lo.Contains(a) {
			out, p = append(out, hi), lo
		} else {
			out, p = append(out, lo), hi
		}
	}
	return out
}

// publicResolvers answer for the names that go direct where the system's own
// resolvers cannot be read: asked outside the tunnel, they answer as for here.
var publicResolvers = []string{"1.1.1.1", "8.8.8.8"}

// systemDomestic is the resolvers a run took for names.domestic where the
// config gives none and the country is not one with resolvers named here:
// those of the machine's own network. The form shows them (domesticTaken).
func systemDomestic(physIndex int, physName string) []names.Server {
	out := machineResolvers(physIndex, physName)
	domesticTaken.Store(&out)
	return plainResolvers(out)
}

// domesticNow is systemDomestic by the way out that the machine has at the
// time: one that has joined another network asks that one's resolvers.
func domesticNow(list []names.Server, out func() (iface, gateway string)) func() []names.Server {
	var mu sync.Mutex
	by, via := out()
	return func() []names.Server {
		mu.Lock()
		defer mu.Unlock()
		if iface, gw := out(); iface != "" && (iface != by || gw != via) {
			index, _ := strconv.Atoi(iface) // Windows goes by it, the others by the name
			by, via, list = iface, gw, systemDomestic(max(index, 1), iface)
		}
		return list
	}
}

// machineResolvers is the resolvers of the machine's own network or, where
// they cannot be read, the public ones.
func machineResolvers(physIndex int, physName string) []netip.Addr {
	out := netcfg.SystemResolvers(physIndex, physName)
	if physIndex <= 0 || len(out) == 0 {
		out = nil
		for _, s := range publicResolvers {
			out = append(out, netip.MustParseAddr(s))
		}
	}
	return out
}

var domesticTaken atomic.Pointer[[]netip.Addr]

// domesticResolversShown is what a form shows for names.domestic left out.
func domesticResolversShown(home string) []string {
	if home == "cn" {
		return append([]string{}, defaultDomesticDNS...)
	}
	out := []string{}
	if taken := domesticTaken.Load(); taken != nil {
		for _, a := range *taken {
			out = append(out, a.String())
		}
	}
	return out
}
