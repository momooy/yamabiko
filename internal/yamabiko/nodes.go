// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

const maxConfiguredNodes = 4096

// derived remembers the key each password gave. Deriving one takes a fraction
// of a second and 64 MiB by design (crypto.DerivePSK), and a config with many
// nodes names many passwords, again on every probe of them: each is derived
// once, and one at a time, so the memory is never held twice over.
var derived = struct {
	sync.Mutex
	keys map[string][]byte
}{keys: make(map[string][]byte)}

// deriveKey is the derivation pskFor remembers; tests count its calls.
var deriveKey = crypto.DerivePSK

// pskFor is crypto.DerivePSK, remembered.
func pskFor(password string) []byte {
	derived.Lock()
	defer derived.Unlock()
	k, ok := derived.keys[password]
	if !ok {
		k = deriveKey(password)
		derived.keys[password] = k
	}
	return k
}

// Structured per-node config. The legacy model (one global password + obfs, and
// an `exits = ["name=addr"]` list that all share them) can't express a
// subscription where each node has its own credentials and transport. The
// `nodes = ["tsubasa://…", …]` key fixes that: each entry is a self-contained
// node (server, password, transport, obfs, sni). When present it takes
// precedence, and `active` selects which node to connect to.

// nodesFromDoc parses the optional `nodes` list (tsubasa:// URIs) into specs.
func nodesFromDoc(d *conf.Doc) ([]subscribe.Node, error) {
	var out []subscribe.Node
	for i, uri := range d.Strs("nodes") {
		if strings.TrimSpace(uri) == "" {
			continue
		}
		n, err := subscribe.ParseURI(uri)
		if err != nil {
			return nil, fmt.Errorf("node %d: %w", i+1, err)
		}
		out = append(out, n)
		if len(out) > maxConfiguredNodes {
			return nil, fmt.Errorf("nodes exceeds limit of %d", maxConfiguredNodes)
		}
	}
	return out, nil
}

// tunMTU is the largest packet that goes through the tunnel as one: tun-mtu, or
// else what a session carries in one
// datagram over one hop, less where any node is behind a chain (via), as the
// hop's mtu allows: the adapter stands while nodes change, so it fits every
// node from the start.
func tunMTU(d *conf.Doc) int {
	mtu := 1380
	if nodes, err := nodesFromDoc(d); err == nil {
		for _, n := range nodes {
			if n.Via != "" {
				_, mtu = relay.CarriedSizes(d.Int("mtu", 1452))
				break
			}
		}
	}
	return d.Int("tun-mtu", mtu)
}

// pickNode returns the node named by active, or the first node if active is
// empty. A missing explicit selection is rejected instead of silently routing
// through a different node.
func pickNode(nodes []subscribe.Node, active string) (subscribe.Node, bool) {
	active = strings.TrimSpace(active)
	if len(nodes) == 0 {
		return subscribe.Node{}, false
	}
	if active != "" {
		for _, n := range nodes {
			if n.Name == active {
				return n, true
			}
		}
		return subscribe.Node{}, false
	}
	return nodes[0], true
}

// configPassword applies the same credential precedence everywhere that reads
// or probes nodes: the environment wins so the secret can stay out of the file.
func configPassword(d *conf.Doc) string {
	if pw := os.Getenv("TSUBASA_PASSWORD"); pw != "" {
		return pw
	}
	return d.Str("password", "")
}

// nodeBuild is everything needed to bring up the active node: a config with the
// node's credentials/obfs overlaid, where to reach it, and how.
type nodeBuild struct {
	Cfg  relay.Config
	Addr string // host:port
	// Via is the key of the chain of relays that carries the session, if any:
	// Addr is then its first relay, and Cfg the session's with the server at
	// its end.
	Via []byte
}

// applyNode overlays a node's per-node settings onto base: the PSK comes from
// the node's password (or globalPSK if the node carries none), and obfs/
// transport come from the node. Everything else (FEC, CC, MTU, Router, …) is
// inherited from base.
func applyNode(base relay.Config, n subscribe.Node, globalPSK []byte) nodeBuild {
	if n.Password != "" {
		globalPSK = pskFor(n.Password)
	}
	nb := shapeNode(base, n, globalPSK)
	if n.Via != "" {
		nb.Via = pskFor(n.Via)
	}
	return nb
}

// shapeNode is applyNode with the key already in hand: validating a config
// checks every node's shape and must not pay for every node's key.
func shapeNode(base relay.Config, n subscribe.Node, psk []byte) nodeBuild {
	cfg := base
	if cfg.OnReport != nil {
		cfg.OnReport = cardOf(n.Name)
	}
	cfg.PSK = psk
	cfg.Obfs, cfg.ObfsPrefix = n.Obfs, "" // a link says that it is on, and the wire how it begins
	// The look is the node's too: one node may have it and the next not.
	cfg.Look, cfg.LookName, cfg.TwoKeys = n.Look, "", n.Hello == "browser"
	if n.Look != "" {
		cfg.LookName, cfg.Obfs = n.SNI, false // in the obfuscation's place
	}
	cfg.Transport = relayTransportForYamabiko(n.Transport)
	cfg.Also = n.Ways()
	return nodeBuild{Cfg: cfg, Addr: n.Server}
}

// appPolicy is the policy of [apps], whose lists count where it is enabled, and
// of the rules about addresses, which need no [apps].
func appPolicy(d *conf.Doc, addrRules []string) (*approute.Policy, error) {
	p := approute.NewPolicy(nil, nil, nil)
	if d.Bool("apps.enabled", false) {
		p = approute.NewPolicy(d.Strs("apps.direct"), d.Strs("apps.smart"), d.Strs("apps.proxy"))
	}
	return p, applyRules(p, addrRules)
}

// applyRules loads the rules about addresses into a policy, one per line:
// "cidr,8.8.8.0/24,direct" sends a destination range to a bucket. The rules
// about names (domain, suffix, keyword, list) are the names desk's, and are
// passed over here.
func applyRules(p *approute.Policy, raw []string) error {
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || names.IsNameRule(ruleKind(line)) {
			continue
		}
		parts := strings.SplitN(line, ",", 3)
		if len(parts) != 3 {
			return fmt.Errorf("route rule %q must be type,value,bucket", line)
		}
		val := strings.TrimSpace(parts[1])
		b, ok := parseBucket(strings.TrimSpace(parts[2]))
		if !ok {
			return fmt.Errorf("route rule %q has invalid bucket %q", line, strings.TrimSpace(parts[2]))
		}
		switch strings.ToLower(strings.TrimSpace(parts[0])) {
		case "cidr", "ip-cidr", "ip":
			pfx, err := netip.ParsePrefix(val)
			if err != nil {
				return fmt.Errorf("route rule %q has invalid CIDR %q", line, val)
			}
			p.AddCIDRRule(pfx, b)
		default:
			return fmt.Errorf("route rule %q has invalid type %q", line, strings.TrimSpace(parts[0]))
		}
	}
	return nil
}

func parseBucket(s string) (approute.Bucket, bool) {
	switch strings.ToLower(s) {
	case "direct":
		return approute.Direct, true
	case "smart":
		return approute.Smart, true
	case "proxy":
		return approute.Proxy, true
	}
	return approute.Proxy, false
}

// mergeNodeURIs appends fetched node URIs to existing, de-duplicating by URI so
// re-importing a subscription doesn't pile up duplicates. Order is preserved
// (existing first, then new arrivals).
func mergeNodeURIs(existing, fetched []string) []string {
	seen := make(map[string]bool, len(existing)+len(fetched))
	out := make([]string, 0, len(existing)+len(fetched))
	add := func(list []string) {
		for _, u := range list {
			if u = strings.TrimSpace(u); u != "" && !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	add(existing)
	add(fetched)
	return out
}

// applySubscription gives the fields of d after its subscription was fetched
// from url: the nodes the subscription gave last time are replaced by the ones
// it gives now, and nodes that were never the subscription's stay, first. The
// config then remembers the address, the time and what was fetched. If the
// exit to start on was one the subscription no longer lists, the choice is
// cleared (yamabiko then starts on the first node) and dropped names it.
func applySubscription(d *conf.Doc, url string, fetched []subscribe.Node, now time.Time) (f cfgFields, dropped string) {
	was := make(map[string]bool)
	for _, u := range d.Strs("subscription.nodes") {
		was[strings.TrimSpace(u)] = true
	}
	var own []string
	for _, u := range d.Strs("nodes") {
		if !was[strings.TrimSpace(u)] {
			own = append(own, u)
		}
	}
	uris := make([]string, 0, len(fetched))
	for _, n := range fetched {
		uris = append(uris, n.URI())
	}
	f = fieldsFromDoc(d)
	f.Nodes = mergeNodeURIs(own, uris)
	f.SubURL, f.SubUpdated, f.SubNodes = url, now.UTC().Format(time.RFC3339), uris
	if active := strings.TrimSpace(f.Active); active != "" {
		found := false
		for _, u := range f.Nodes {
			if n, err := subscribe.ParseURI(u); err == nil && n.Name == active {
				found = true
			}
		}
		if !found {
			f.Active, dropped = "", active
		}
	}
	return f, dropped
}

// startOnNode records name as the node yamabiko starts on, for POST /switch
// with a node that the running yamabiko cannot move to; "" is for no exit, where the
// config names none. The caller holds the config lock. On failure code is the HTTP status
// that says why.
func startOnNode(cfgPath, name string) (note string, code int, err error) {
	d, err := conf.ParseFile(cfgPath)
	if err != nil {
		return "", http.StatusInternalServerError, err
	}
	if _, err := nodesFromDoc(d); err != nil {
		return "", http.StatusInternalServerError, err
	}
	all, _, _ := checkTargets(d) // the nodes, or without any the exits
	found := goesInside(name) || name == "" && noExit(d) || slices.ContainsFunc(all, func(n subscribe.Node) bool { return n.Name == name })
	if !found {
		return "", http.StatusBadRequest, fmt.Errorf("unknown exit %s", name)
	}
	f := fieldsFromDoc(d)
	f.Active = name
	toml := composeTOML(f, d.Str("password", ""))
	d2, err := conf.Parse([]byte(toml))
	if err == nil {
		err = validateYamabikoDoc(d2)
	}
	if err != nil {
		return "", http.StatusInternalServerError, fmt.Errorf("composed config invalid: %w", err)
	}
	if err := conf.Replace(cfgPath, []byte(toml), 0o600); err != nil {
		return "", http.StatusInternalServerError, err
	}
	return fmt.Sprintf("yamabiko starts on %q the next time it starts", name), http.StatusAccepted, nil
}
