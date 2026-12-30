// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"fmt"
	"log"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/condition"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/localtime"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// ruleSet is route.rules as it is read: each line by whoever reads its kind, those about where a
// connection goes to by internal/names, and those about who connects by internal/approute.
type ruleSet struct {
	where *names.Rules
	who   *approute.Lines
	lanes map[string]laneExits // the lanes, and for each exit that a line ends in one of its own
	own   map[string]bool      // which are those
	odd   []string             // what a line ends in that is no lane and no exit there is
	each  bool                 // it is for each connection to say where it goes, and not for its name or address alone
	out   bool                 // and one may go direct then
	led   []netip.Prefix       // the devices that a line may refuse something, or ask about it: all that they send comes in for that
}

// ways are where a rule may send what it is about without a lane or an exit.
var ways = []string{approute.Direct, approute.Proxy, approute.Block, approute.Ask}

// takeRules has a run go by the rules of d, by those about who connects (apps) and those about where to (desk),
// the lists that they name read. It says whether they are others than before. The caller holds rulesMu.
func takeRules(d *conf.Doc, cfgPath string, apps *appsRouter, desk *names.Desk, saved bool) (rs ruleSet, others bool, err error) {
	if rs, err = readRules(d, cfgPath, true); err != nil {
		return rs, false, err
	}
	if err = apps.goBy(rs, d.Bool("gateway.enabled", false), saved); err != nil {
		return rs, false, err
	}
	rs.say()
	if others = desk != nil && desk.SetRules(rs.where); others || desk == nil {
		routeLists(rs.where)
	}
	return rs, others, nil
}

// say says what of rs is to no purpose.
func (rs ruleSet) say() {
	for _, line := range rs.where.Absent {
		log.Printf("yamabiko: rule %q: its file has no such category, and it is about nothing", line)
	}
}

// routing is which lane a connection goes by by rs.
func (rs ruleSet) routing(apps *appsRouter, desk *names.Desk) *laneRouting {
	return &laneRouting{apps: apps, desk: desk, alone: rs.where, own: rs.own, weighs: rs.who.Reads["rtt"]}
}

// ruleLines are the rules of a configuration as they are written now. One of up to 313.43 has the
// programs that go direct in a list of their own, [apps] direct, which may be there and turned off.
// They were asked for before all others, but for what is said of a program here.
func ruleLines(d *conf.Doc) (lines []string) {
	said := map[string]bool{}
	for _, line := range d.Strs("route.rules") {
		if kind, name, _, ok := approute.Fields(line); ok && (kind == "app" || kind == "process-name") {
			said[approute.Program(name)] = true
		}
	}
	off := "# "
	if d.Bool("apps.enabled", false) {
		off = ""
	}
	for _, name := range d.Strs("apps.direct") {
		if name = approute.Program(name); name != "" && !said[name] {
			lines = append(lines, off+"app,"+name+","+approute.Direct)
		}
	}
	for _, line := range d.Strs("route.rules") {
		line = strings.TrimSpace(line)
		// Networks could go "smart" up to 313.43: with another resolver, which the names desk has made idle.
		if kind, net, way, ok := approute.Fields(line); ok && names.IsNet(kind) && strings.EqualFold(way, "smart") {
			line = kind + "," + net + "," + approute.Proxy
		}
		lines = append(lines, line)
	}
	return lines
}

// readRules reads the rules of d. The files that they name are beside cfgPath; without files those are
// not read: which line is which is said, and not what is in them.
func readRules(d *conf.Doc, cfgPath string, files bool) (rs ruleSet, err error) {
	if rs.lanes, err = lanesFromDoc(d); err != nil {
		return rs, err
	}
	rs.own = map[string]bool{}
	exits := map[string]string{}
	for _, name := range exitsNamed(d) {
		exits[strings.ToLower(name)] = name
	}
	rs.who = &approute.Lines{Unread: !files, Categories: categoriesAt(d)}
	rs.who.Ways = func(name string) (string, bool) {
		w := strings.ToLower(strings.TrimSpace(name))
		if w == "reject" {
			w = approute.Block
		}
		_, lane := rs.lanes[w]
		return w, lane || slices.Contains(ways, w)
	}
	// way is the last field of a line, or what a line of Lua says: one of those, or an exit, which has a lane then.
	way := func(field string) string {
		w, is := rs.who.Ways(field)
		if is || w == "smart" { // which nobody reads
			return w
		}
		name, there := exits[w]
		if !there {
			if name = strings.TrimSpace(field); !goesInside(name) {
				rs.odd = append(rs.odd, name)
			}
		}
		rs.lanes[w], rs.own[w] = laneExits{name}, true
		return w
	}
	rs.who.Meant = func(name string, there []string) string {
		if exit := exits[strings.ToLower(name)]; exit != "" {
			return fmt.Sprintf("a server's name is in quotes, '%s'", exit)
		} else if _, lane := rs.lanes[strings.ToLower(name)]; lane {
			return fmt.Sprintf("a lane's name is in quotes, '%s'", strings.ToLower(name))
		} else if i := slices.IndexFunc(there, func(is string) bool { return strings.EqualFold(is, name) }); i >= 0 {
			return fmt.Sprintf("it is %s, in small letters", there[i])
		}
		return strings.TrimPrefix(perhaps(name, there), "; ")
	}
	lines := slices.DeleteFunc(ruleLines(d), func(line string) bool { return line == "" || line[0] == '#' })
	kinds, whats, goes := make([]string, len(lines)), make([]string, len(lines)), make([]string, len(lines))
	for i, line := range lines {
		kind, what, field, ok := rs.who.Fields(line)
		if !ok || field == "" && kind != "lua" {
			return rs, fmt.Errorf("rule %q must be KIND,WHAT,WAY", line)
		}
		if kinds[i], whats[i] = kind, what; field != "" {
			goes[i] = way(field)
		}
	}
	rs.where = names.NewRules(laneNames(rs.lanes)...)
	rs.where.Home, _ = domesticOf(d) // validated
	rs.where.Categories = categoriesAt(d)
	var led []string
	for i, kind := range kinds {
		what, to := whats[i], goes[i]
		direct, holds := to == approute.Direct, to == approute.Block || to == approute.Ask
		if kind == "lua" {
			// The exits that it may name are those that are written out in it. Each has a lane then.
			is, _, err := rs.who.Lua(what, listsDir(cfgPath))
			if err != nil {
				return rs, fmt.Errorf("rule %q: %w", lines[i], err)
			}
			if is != nil {
				for _, q := range is.Questions {
					if of, name, _ := condition.AsQuestion(q); of == "up" || of == "rtt" {
						way(name)
					}
				}
				if to == "" { // it says where, itself
					for _, name := range is.Says {
						way(name)
					}
					for _, text := range is.Texts {
						switch w := strings.ToLower(strings.TrimSpace(text)); {
						case exits[w] != "":
							way(text)
						case w == approute.Direct:
							direct = true
						case w == approute.Block || w == "reject" || w == approute.Ask:
							holds = true
						}
					}
				}
				if holds && slices.Contains(is.Reads, "device") {
					led = append(led, is.Texts...)
				}
			}
		}
		if kind == "device" && holds {
			led = append(led, what)
		}
		// The system has no route outside for a network of IPv6: what is for one is sent out here.
		six := names.IsNet(kind) && strings.Contains(what, ":") && direct
		rs.each = rs.each || approute.Reads(kind) || six
		rs.out = rs.out || rs.each && direct
		switch line := kind + "," + what + "," + to; {
		case to == approute.Ask && !approute.Reads(kind):
			err = fmt.Errorf("rule %q: only a rule about who connects can have it asked about (app, tree, device, port, tcp, udp, lua)", line)
		case approute.Reads(kind):
			err = rs.who.Add(rs.where.Look(line), kind, what, to, listsDir(cfgPath))
		case !names.Reads(kind):
			err = fmt.Errorf("rule %q: there is no kind of rule %q", line, kind)
		case files:
			err = rs.where.Add(line, listsDir(cfgPath))
		default:
			err = rs.where.Check(line, listsDir(cfgPath))
		}
		if err != nil {
			return rs, err
		}
	}
	for _, text := range led {
		p, err := netip.ParsePrefix(text)
		if a, isAddr := netip.ParseAddr(text); isAddr == nil {
			p, err = a.Prefix(a.BitLen())
		}
		if err == nil && p.Addr().Is4() && p.Addr().IsPrivate() && d.Bool("gateway.enabled", false) && !slices.Contains(rs.led, p) {
			rs.led, rs.out = append(rs.led, p), true
		}
	}
	return rs, nil
}

// ruleKinds are the kinds of rules that there can be on this system.
func ruleKinds() []string {
	kinds := []string{"suffix", "domain", "keyword", "list", "geosite", "cidr", "country", "port", "tcp", "udp", "lua"}
	if procmatch.Supported() {
		kinds = append(kinds, "app", "tree")
	}
	if runtime.GOOS == "linux" { // which others may have for their gateway
		kinds = append(kinds, "device")
	}
	return kinds
}

// categoriesAt is where the file is that geosite rules are of.
func categoriesAt(d *conf.Doc) string {
	if at := strings.TrimSpace(d.Str("route.geosite", "")); at != "" {
		return at
	}
	return names.Categories
}

// try is a driver for the rules in force, or for those of d, which may be saved: it says where a connection would go
// of which this is known, asking nobody. A site that no rule is about, and that was not asked for yet, goes by the exit in use
// as far as is known.
func (a *appsRouter) try(rs ruleSet, d *conf.Doc, f flowKey, known approute.Known, at time.Time) (w approute.Way, printed []string) {
	desk := a.desk
	if d != nil {
		direct, _ := names.NewSet(outsideNets(d)) // validated
		desk = names.New(names.Options{Rules: rs.where, Direct: direct})
	}
	led := known.Device != nil && slices.ContainsFunc(rs.led, func(p netip.Prefix) bool { return p.Contains(*known.Device) })
	if a.desk != nil && known.Name != "" {
		verdict, by := a.desk.Found(known.Name)
		known.Home = verdict == "domestic"
		if rule, _ := rs.where.Closest(known.Name, netip.Addr{}, known.Home); known.Home && rule == nil && !led {
			return approute.Way{To: approute.Direct, By: by}, nil
		}
		known.Out = known.Home
	} else if desk != nil && desk.Outside(known.Addr) {
		if known.Out = true; !led {
			return approute.Way{To: approute.Direct, By: homeRule(d, known.Addr)}, nil
		}
	}
	w, lacks := rs.who.Of(f, known, rs.where, at, &printed)
	if lacks {
		w.Failed = "it is for its address to say"
	}
	return w, printed
}

// homeRule is the one that sends the home country's networks direct, if to is in one. By d it is there without being written.
func homeRule(d *conf.Doc, to netip.Addr) string {
	if d != nil {
		if home, _ := domesticOf(d); countries.Of(to) == home { // validated
			return "country," + home + "," + approute.Direct
		}
	}
	return ""
}

// homeComesIn says whether the home country's networks come into the tunnel's adapter. They go direct, and the
// system sends them out itself, before any rule about who connects has a say; but where a line is about
// that country they have its place among the others, and its way.
func homeComesIn(d *conf.Doc) bool {
	home, _ := domesticOf(d) // validated
	looked := false
	for _, line := range ruleLines(d) {
		switch kind, what, way, ok := approute.Fields(line); {
		case !ok || strings.HasPrefix(line, "#"):
		case approute.Reads(kind):
			looked = true
		case kind == "country" && strings.EqualFold(what, home):
			return looked || !strings.EqualFold(way, approute.Direct)
		}
	}
	return false
}

// exitsNamed are the nodes of d.
func exitsNamed(d *conf.Doc) (out []string) {
	nodes, _ := nodesFromDoc(d) // validated
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return out
}

// checkRules says what is wrong with rules that somebody saves. An exit that is none is, too: one that is gone
// since, as a subscription may have it, has its connections refused (setLanes). For coverage each condition is
// put to connections of all sorts; and the examples that a script gives are its scoreboard, held against where they go.
func checkRules(d *conf.Doc, cfgPath string) error {
	rs, err := readRules(d, cfgPath, true)
	if err == nil && len(rs.where.Absent) > 0 {
		err = fmt.Errorf("rule %q: there is no such category", rs.where.Absent[0])
	}
	if err == nil && len(rs.odd) > 0 {
		err = fmt.Errorf("a rule goes by %q, which is no exit and no lane%s", rs.odd[0], perhaps(rs.odd[0], slices.Concat(exitsNamed(d), ways, laneNames(rs.lanes))))
	}
	if err == nil {
		err = rs.who.Rehearse()
	}
	if err == nil {
		err = rs.who.Hold(rs.where, localtime.Of(time.Now()), func(name string) (way string, ok bool) {
			if way, ok = rs.who.Ways(name); !ok {
				way = strings.ToLower(name)
				ok = slices.ContainsFunc(exitsNamed(d), func(exit string) bool { return strings.EqualFold(exit, name) })
			}
			return way, ok
		})
	}
	return err
}

// perhaps is what somebody may have meant who wrote name, of those there are.
func perhaps(name string, of []string) string {
	for _, is := range of {
		if !strings.EqualFold(is, name) && apart(strings.ToLower(is), strings.ToLower(name)) <= max(1, len(name)/4) {
			return fmt.Sprintf("; is it %q?", is)
		}
	}
	return ""
}

// apart is how many letters have to be put in, taken out or changed for a to be b.
func apart(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		at := row[0]
		row[0]++
		for j := range len(b) {
			if a[i] != b[j] {
				at++
			}
			at, row[j+1] = row[j+1], min(at, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}
