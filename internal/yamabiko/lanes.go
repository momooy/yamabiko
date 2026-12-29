// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// Lanes: the config's [lanes] names choices of exit, each set to a node, and
// a rule of route.rules that names one in place of "proxy" sends what it
// rules through the tunnel by that node:
//
//	[lanes]
//	work = "backup"
//
//	[route]
//	rules = ["suffix,example.org,work", "cidr,203.0.113.0/24,work"]
//
// Which lane a name goes by is decided where every other rule about names is,
// at the DNS question (internal/names): the question itself goes by the
// lane's exit, and the addresses it is answered with are the lane's. Which
// client has a lane's connections is liveClient's.

// lanesTable is the config table of the lanes: lanes.<name> = "<node>".
const lanesTable = "lanes."

// lanesFromDoc reads [lanes]: lane -> the node it is set to.
func lanesFromDoc(d *conf.Doc) (map[string]string, error) {
	var out map[string]string
	for _, key := range d.Keys() {
		raw, ok := strings.CutPrefix(key, lanesTable)
		if !ok {
			continue
		}
		name, err := names.LaneName(raw)
		if err != nil {
			return nil, fmt.Errorf("[lanes]: %v", err)
		}
		exit := strings.TrimSpace(d.Str(key, ""))
		if exit == "" {
			return nil, fmt.Errorf("[lanes]: lane %q is set to no node", name)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("[lanes]: lane %q is there twice", name)
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = exit
	}
	return out, nil
}

// laneNames lists the lanes, in order.
func laneNames(lanes map[string]string) []string {
	out := make([]string, 0, len(lanes))
	for name := range lanes {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// validateLanes checks [lanes] as far as a config alone can say: the names,
// and that the mode is one lanes work in. A lane set to a node the config
// does not have is not refused here: a subscription may drop a node, and the
// lane is then closed, and says so, while the rest of the tunnel runs.
func validateLanes(d *conf.Doc) (map[string]string, error) {
	lanes, err := lanesFromDoc(d)
	if err != nil || len(lanes) == 0 {
		return nil, err
	}
	if proxyListen(d) != "" {
		return nil, fmt.Errorf("[lanes] needs the network adapter (tun-addr), not socks-listen")
	}
	if len(d.Strs("nodes")) == 0 {
		return nil, fmt.Errorf("[lanes] sets each lane to a node: list the exits in nodes, as tsubasa:// links")
	}
	return lanes, nil
}

// setLaneInConfig records the node a lane is set to, for the next run. The
// caller holds the config lock.
func setLaneInConfig(cfgPath, lane, node string) error {
	return editFields(cfgPath, func(f *cfgFields) error {
		if _, ok := f.Lanes[lane]; !ok {
			return fmt.Errorf("the config has no lane %q", lane)
		}
		f.Lanes[lane] = node
		return nil
	})
}

// laneNet is an address rule that names a lane.
type laneNet struct {
	net  netip.Prefix
	lane string
}

// splitLaneRules parts the rules about addresses into those that name a lane
// and the rest, which are the per-application engine's.
func splitLaneRules(addrRules []string, lanes map[string]string) (nets []laneNet, rest []string, err error) {
	for _, line := range addrRules {
		parts := strings.SplitN(line, ",", 3)
		if len(parts) == 3 {
			lane := strings.ToLower(strings.TrimSpace(parts[2]))
			if _, ok := lanes[lane]; ok {
				switch strings.ToLower(strings.TrimSpace(parts[0])) {
				case "cidr", "ip-cidr", "ip":
				default:
					return nil, nil, fmt.Errorf("route rule %q has invalid type %q", line, strings.TrimSpace(parts[0]))
				}
				// Of either family: an IPv6 one is met where IPv6 is carried.
				pfx, perr := netip.ParsePrefix(strings.TrimSpace(parts[1]))
				if perr != nil {
					return nil, nil, fmt.Errorf("route rule %q has invalid CIDR %q", line, strings.TrimSpace(parts[1]))
				}
				nets = append(nets, laneNet{pfx.Masked(), lane})
				continue
			}
		}
		rest = append(rest, line)
	}
	// The narrowest first: the first that holds an address is the one that
	// names it most closely.
	sort.SliceStable(nets, func(i, j int) bool { return nets[i].net.Bits() > nets[j].net.Bits() })
	return nets, rest, nil
}

// blockedLane is where a network a list blocks goes: a lane no config can
// name, which is therefore never open, and whose connections are refused as a
// closed lane's are.
const blockedLane = "block"

// laneRouting is which lane a packet, or a destination, goes by: the lane of
// its name where the names desk knows one, or else of the narrowest network
// that holds its address, in an address rule or in a list.
type laneRouting struct {
	desk *names.Desk // nil: names are not read (names.enabled = false)
	nets []laneNet
}

func (r *laneRouting) ofPacket(pkt []byte) string {
	if r.desk != nil {
		if lane := r.desk.Lane(pkt); lane != "" {
			return lane
		}
	}
	if dst, ok := names.Destination(pkt); ok {
		return r.ofNet(dst)
	}
	return ""
}

func (r *laneRouting) ofAddr(addr netip.Addr) string {
	if r.desk != nil {
		if lane := r.desk.LaneOf(addr); lane != "" {
			return lane
		}
	}
	return r.ofNet(addr)
}

// ofNet is the lane of the narrowest network that holds addr. A rule written
// out stands over a list's network of the same width.
func (r *laneRouting) ofNet(addr netip.Addr) string {
	if names.StandIns.Contains(addr) {
		return "" // a list may have them among a machine's own networks, and it is for the name that one is
	}
	lane, bits := "", -1
	for _, n := range r.nets {
		if n.net.Contains(addr) {
			lane, bits = n.lane, n.net.Bits()
			break
		}
	}
	if r.desk == nil {
		return lane
	}
	rule, width := r.desk.Net(addr)
	switch {
	case rule == nil || width <= bits:
		return lane
	case rule.Verdict == names.Block:
		return blockedLane
	case rule.Verdict == names.Proxy:
		return rule.Lane
	}
	return "" // direct, and here all the same: its route was not made
}

// laneRoutingOf reads a config's lanes and the address rules that name them.
func laneRoutingOf(d *conf.Doc, desk *names.Desk) (lanes map[string]string, routing *laneRouting, err error) {
	if lanes, err = lanesFromDoc(d); err != nil {
		return nil, nil, err
	}
	addrRules, _ := splitRules(d.Strs("route.rules"))
	nets, _, err := splitLaneRules(addrRules, lanes)
	if err != nil {
		return nil, nil, err
	}
	return lanes, &laneRouting{desk: desk, nets: nets}, nil
}
