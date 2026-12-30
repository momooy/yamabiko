// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// Lanes: the config's [lanes] names choices of exit, each set to a node, and
// a rule of route.rules that names one in place of "proxy" sends what it
// rules through the tunnel by that node:
//
//	[lanes]
//	work = "backup"
//	video = ["here", "there"]   # the nearest of them (among.go)
//
//	[route]
//	rules = ["suffix,example.org,work", "app,game.exe,work", "cidr,203.0.113.0/24,work"]
//
// Which lane a name goes by is decided where every other rule about names is,
// at the DNS question (internal/names): the question itself goes by the
// lane's exit, and the addresses it is answered with are the lane's. A program's
// is said of each connection as it begins (appsRouter). Which client has a
// lane's connections is liveClient's.

// lanesTable is the config table of the lanes: lanes.<name> = "<node>", or several.
const lanesTable = "lanes."

// lanesFromDoc reads [lanes]: lane -> the nodes it is set to.
func lanesFromDoc(d *conf.Doc) (map[string]laneExits, error) {
	out := map[string]laneExits{}
	for _, key := range d.Keys() {
		raw, ok := strings.CutPrefix(key, lanesTable)
		if !ok {
			continue
		}
		name, err := names.LaneName(raw)
		if err != nil {
			return nil, fmt.Errorf("[lanes]: %v", err)
		}
		var exits laneExits
		for _, exit := range d.Strs(key) {
			if exit = strings.TrimSpace(exit); slices.Contains(exits, exit) {
				return nil, fmt.Errorf("[lanes]: lane %q has %q twice", name, exit)
			}
			exits = append(exits, exit)
		}
		if len(exits) == 0 || slices.Contains(exits, "") {
			return nil, fmt.Errorf("[lanes]: lane %q is set to no node", name)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("[lanes]: lane %q is there twice", name)
		}
		out[name] = exits
	}
	return out, nil
}

// laneNames lists the lanes, in order.
func laneNames(lanes map[string]laneExits) []string { return slices.Sorted(maps.Keys(lanes)) }

// validateLanes checks [lanes] as far as a config alone can say: the names,
// and that the mode is one lanes work in. A lane set to a node the config
// does not have is not refused here: a subscription may drop a node, and the
// lane is then closed, and says so, while the rest of the tunnel runs.
func validateLanes(d *conf.Doc) error {
	lanes, err := lanesFromDoc(d)
	if err != nil || len(lanes) == 0 {
		return err
	}
	if proxyListen(d) != "" {
		return fmt.Errorf("[lanes] needs the network adapter (tun-addr), not socks-listen")
	}
	if len(d.Strs("nodes")) == 0 {
		return fmt.Errorf("[lanes] sets each lane to a node: list the exits in nodes, as tsubasa:// links")
	}
	return nil
}

// setLaneInConfig records the node a lane is set to, for the next run. The
// caller holds the config lock.
func setLaneInConfig(cfgPath, lane, node string) error {
	return editFields(cfgPath, func(f *cfgFields) error {
		if _, ok := f.Lanes[lane]; !ok {
			return fmt.Errorf("the config has no lane %q", lane)
		}
		f.Lanes[lane] = laneExits{node}
		return nil
	})
}

// blockedLane is where a network a list blocks goes: a lane no config can
// name, which is therefore never open, and whose connections are refused as a
// closed lane's are.
const blockedLane = approute.Block

// laneRouting is which lane a connection, or a packet of none, goes by: as the rules about who connects
// say of it (appsRouter), or, where there are none, those about where it is to.
type laneRouting struct {
	apps  *appsRouter
	desk  *names.Desk     // nil: names are not read (names.enabled = false)
	alone *names.Rules    // and the rules are these
	own   map[string]bool // the lanes that are an exit's, which a rule names itself
	// weighs is whether a line of Lua goes by how far the exits are, which apps is told then.
	weighs bool
}

func (r *laneRouting) ofPacket(pkt []byte) string {
	if f, _, ok := approute.FlowOf(pkt); ok && !(f.UDP && f.Dst.Port() == 53) {
		return laneOfWay(r.way(f, f.Dst.Addr()))
	}
	if r.desk != nil {
		if lane := r.desk.Lane(pkt); lane != "" {
			return lane
		}
	}
	if dst, ok := names.Destination(pkt); ok {
		return r.ofAddr(dst)
	}
	return ""
}

func (r *laneRouting) ofAddr(addr netip.Addr) string { return laneOfWay(r.way(flowKey{}, addr)) }

// way is where the rules have a connection go whose far end is at to: with a name's stand-in, not where it
// was sent. The zero one is this program's own.
func (r *laneRouting) way(f flowKey, to netip.Addr) approute.Way {
	if w, ok := r.apps.way(f); ok {
		return w
	}
	where, known := approute.Where(r.alone), approute.Known{For: names.For{Addr: to}}
	if r.desk != nil {
		where, known.For = r.desk, r.desk.At(to)
	}
	w, _ := (*approute.Lines)(nil).Of(flowKey{}, known, where, time.Time{})
	return w
}

// laneOfWay is the lane that goes w's way. What goes direct, and comes here all the same, goes by the exit
// in use: nothing here can send it out.
func laneOfWay(w approute.Way) string {
	if w.To == approute.Direct || w.To == approute.Proxy {
		return defaultLane
	}
	return w.To
}
