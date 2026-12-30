// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// effect is the configuration that a run goes by. Each part of the run is set up by what is its own
// of it, and in the same way again when another is saved, while the rest goes on. What no part has
// is as it was when yamabiko started, until it starts again, and that is said.
//
// Settings go by their names in the panel's form (cfgFields).
type effect struct {
	beside string // what the lists of the rules are found beside, where there is no such file

	mu    sync.Mutex
	doc   *conf.Doc                  // what the parts go by
	began map[string]json.RawMessage // the form of what yamabiko started with
	first map[string]string          // what that comes to
	saved map[string]string          // and what the last one saved does
	parts []*part
	left  atomic.Pointer[remains]
}

type part struct {
	of  []string
	set func(d *conf.Doc) error // after an error it goes on as it did; errAtStart: it can be so from the start alone
	by  map[string]string       // what it goes by
	err error                   // why not by what is saved
}

// remains is what has been saved and is not in effect.
type remains struct {
	restart []string // until yamabiko starts again
	problem string   // and what a part could not have
}

var errAtStart = errors.New("taken when yamabiko starts")

// The settings by what goes by them. A test sees to it that each has its place.
var (
	// of how a server is spoken with, and of which there are
	spoken = []string{"transport", "look", "look_name", "obfs_enabled", "obfs_prefix", "paths", "hop", "mtu", "window", "policy",
		"calibrate", "pmtu", "keepalive", "report", "autotune", "verbose", "fec_enabled", "fec_gen", "fec_min", "fec_target", "fec_harq",
		"cc_enabled", "reorder", "reorder_hold", "reorder_depth", "max_rate", "streams_tcp", "renew_flows"}
	served = []string{"nodes", "exits", "password", "active"}

	ofRules   = []string{"route_rules", "lanes", "route_refresh", "route_geosite"} // takeRules
	ofDesk    = []string{"names_auto", "names_domestic", "names_probe", "names_subnet", "names_serve_stale", "names_at_once", "domestic", "direct", "dns", homeIn}
	ofRoutes  = []string{"domestic", "direct", "dns", "names_probe", homeIn}
	ofStreams = []string{"streams_tcp", "streams_udp", "streams_http3", "gateway_enabled", "let_in"}
	ofGateway = []string{"gateway_enabled", "gateway_lan", "dns"}
	ofMesh    = []string{"mesh_dir", "mesh_find"}
	ofAccess  = []string{"socks_allow", "socks_no_key", "socks_keys"} // watchSocksAccess
	ofProxy   = append([]string{"apps_smart_dns"}, ofAccess...)       // of a proxy alone

	// what a proxy, which has no adapter, does not go by
	ofNoProxy = []string{"tun", "let_in", "domestic", "direct", "dns", "route_rules", "route_refresh", "route_geosite", "lanes",
		"names_enabled", "names_auto", "names_remember", "names_domestic", "names_probe", "names_subnet", "names_serve_stale", "names_at_once",
		"streams_http3", "gateway_enabled", "gateway_lan", "mesh_dir", "mesh_find"}

	// what the adapter and the program are made with
	atStart = []string{"mode", "socks_listen", "tun", "tun_addr", "tun_mtu", "route_ipv6", "conn_window", "control", "names_enabled", "names_remember"}
	// what nothing in a run goes by
	idle = []string{"defaults", "has_password", "node_specs", "look_cut", "route_split", "sub_url", "sub_updated", "sub_nodes"}
)

// homeIn is no setting, but what the rules come to for the networks that go direct (homeComesIn).
const homeIn = "home_in"

// unsaid are the defaults of those that the form leaves out where the file does.
var unsaid = map[string]string{
	"let_in": "false", "names_enabled": "true", "names_auto": "true", "names_remember": "true", "names_at_once": "true",
	"renew_flows": "true", "streams_tcp": "true", "streams_udp": "false", "streams_http3": "false", "gateway_enabled": "false", "mesh_find": "true",
}

func formOf(d *conf.Doc) (form map[string]json.RawMessage) {
	b, _ := json.Marshal(fieldsFromDoc(d))
	_ = json.Unmarshal(b, &form)
	return form
}

// comesTo is what each setting comes to in d: what is not said there is as if its default were.
func comesTo(d *conf.Doc) map[string]string {
	out := maps.Clone(unsaid)
	for k, v := range formOf(d) {
		if s := string(v); s != "null" && s != "[]" && s != "{}" && s != `""` {
			out[k] = s
		}
	}
	proxy := proxyListen(d)
	out["password"], out["dns"], out["mode"], out["socks_listen"] = configPassword(d), fmt.Sprint(dnsOrNone(d)), fmt.Sprint(proxy != ""), proxy
	for _, k := range idle {
		delete(out, k)
	}
	if proxy == "" {
		for _, k := range ofProxy {
			delete(out, k)
		}
		out[homeIn] = fmt.Sprint(homeComesIn(d))
	}
	return out
}

func newEffect(d *conf.Doc) *effect {
	at := comesTo(d)
	e := &effect{doc: d, began: formOf(d), first: at, saved: at}
	e.left.Store(new(remains))
	return e
}

// now is what the parts go by.
func (e *effect) now() *conf.Doc {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.doc
}

// has has a part that was set up by what yamabiko started with.
func (e *effect) has(set func(*conf.Doc) error, of ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.parts = append(e.parts, &part{of: of, set: set, by: e.first})
}

// begin sets a part up by what is in effect now, which may have been saved since yamabiko started.
func (e *effect) begin(set func(*conf.Doc) error, of ...string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := set(e.doc); err != nil {
		return err
	}
	e.parts = append(e.parts, &part{of: of, set: set, by: e.saved})
	e.tell()
	return nil
}

// end has nothing set up any more.
func (e *effect) end() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.parts = nil
}

// take has the run go by d, which has been saved.
func (e *effect) take(d *conf.Doc) *remains {
	e.mu.Lock()
	defer e.mu.Unlock()
	now, err := e.withStart(d)
	if err != nil { // the form's own text does not parse
		log.Printf("yamabiko: what was saved: %v", err)
		return &remains{problem: err.Error()}
	}
	e.doc, e.saved = now, comesTo(d)
	for _, p := range e.parts {
		others := slices.DeleteFunc(slices.Clone(p.of), func(k string) bool { return p.by[k] == e.saved[k] })
		if p.err = nil; len(others) == 0 {
			continue
		}
		if p.err = p.set(now); p.err == nil {
			p.by = e.saved
			if others = slices.DeleteFunc(others, func(k string) bool { return k == homeIn }); len(others) > 0 {
				log.Printf("yamabiko: in effect as saved: %s", strings.Join(others, ", "))
			}
		} else if !errors.Is(p.err, errAtStart) {
			log.Printf("yamabiko: %s: not as saved, but as before: %v", strings.Join(others, ", "), p.err)
		}
	}
	left := e.tell()
	if len(left.restart) > 0 {
		log.Printf("yamabiko: saved, and in effect once yamabiko starts again: %s", strings.Join(left.restart, ", "))
	}
	return left
}

// tell works out what remains. (mu)
func (e *effect) tell() *remains {
	taken, waits, problems := map[string]bool{}, map[string]bool{}, []string(nil)
	for _, p := range e.parts {
		atStart := errors.Is(p.err, errAtStart)
		if p.err != nil && !atStart {
			problems = append(problems, p.err.Error())
		}
		for _, k := range p.of {
			taken[k] = true
			waits[k] = waits[k] || atStart && p.by[k] != e.saved[k]
		}
	}
	for _, m := range []map[string]string{e.first, e.saved} {
		for k := range m {
			waits[k] = waits[k] || !taken[k] && e.first[k] != e.saved[k]
		}
	}
	maps.DeleteFunc(waits, func(_ string, waits bool) bool { return !waits })
	left := &remains{slices.Sorted(maps.Keys(waits)), strings.Join(problems, "; ")}
	e.left.Store(left)
	sessionNews.Tell()
	return left
}

// withStart is d but for the settings that a run has from its start on.
func (e *effect) withStart(d *conf.Doc) (*conf.Doc, error) {
	form := formOf(d)
	for _, k := range atStart {
		delete(form, k)
		if v, ok := e.began[k]; ok {
			form[k] = v
		}
	}
	b, err := json.Marshal(form)
	var f cfgFields
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		return nil, err
	}
	return conf.Parse([]byte(composeTOML(f, d.Str("password", ""))))
}

// spokenWith is how d has a server spoken with, to tell one from another.
func spokenWith(d *conf.Doc) string {
	at, out := comesTo(d), ""
	for _, k := range spoken {
		out += k + "=" + at[k] + " "
	}
	return out
}

// renewed is a part of which set makes something, and gives what undoes that: it is undone before it
// is made otherwise, and made as it was where that cannot be. end undoes the last.
func renewed(set func(d *conf.Doc) (undo func(), err error)) (take func(*conf.Doc) error, end func()) {
	var was *conf.Doc
	undo := func() {}
	return func(d *conf.Doc) error {
		undo()
		next, err := set(d)
		if err == nil {
			was = d
		} else if was != nil {
			next, _ = set(was)
		}
		if undo = next; undo == nil {
			undo = func() {}
		}
		return err
	}, func() { undo() }
}
