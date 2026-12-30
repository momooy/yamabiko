// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// fieldDefaults is what the program takes for the keys a config may leave
// out and a form shows a value for.
type fieldDefaults struct {
	DNS           []string `json:"dns"`
	NamesDomestic []string `json:"names_domestic"`
	NamesProbe    []string `json:"names_probe"`
	NamesSubnet   string   `json:"names_subnet"`
	NamesStale    string   `json:"names_serve_stale"`
	RouteRefresh  string   `json:"route_refresh"`
	// Countries is every code route.domestic takes, for a form's choice.
	Countries    []string `json:"countries"`
	RouteGeosite string   `json:"route_geosite"`
	// Kinds are those of rules that there can be on this system (route_rules), and Ways where one may send what it
	// is about without a lane or an exit.
	Kinds []string `json:"kinds"`
	Ways  []string `json:"ways"`
}

// cfgFields is the structured, GUI-friendly view of a yamabiko config. The
// control plane serves it as JSON (GET /config/fields) so the GUI can render a
// per-feature form, and accepts it back (POST /config/fields) to compose the
// TOML. The password is never sent out (HasPassword says whether there is one);
// one sent in sets it, and none keeps the file's.
type cfgFields struct {
	Exits []string `json:"exits"`
	Nodes []string `json:"nodes"` // structured per-node URIs (tsubasa://…)
	// NodeSpecs is Nodes with each link taken apart, for a form that edits a
	// node as fields and reads no links. Sent back, it is what the nodes are
	// (see nodeLinks), and the links in Nodes are then ones to add: links
	// pasted in whole. Absent in what is sent back, Nodes is the list, as for
	// a form that knows nothing of this.
	NodeSpecs *[]subscribe.Node `json:"node_specs,omitempty"`
	// HasPassword says the file has a password. Password is never sent out;
	// one sent in takes the file's place, and none leaves the file's.
	HasPassword bool   `json:"has_password,omitempty"`
	Password    string `json:"password,omitempty"`
	// Defaults is what holds where a key is absent, for a form to say so in
	// the program's own figures; it is not read back.
	Defaults    *fieldDefaults `json:"defaults,omitempty"`
	Active      string         `json:"active"`
	TunAddr     string         `json:"tun_addr"`
	Tun         string         `json:"tun"`
	TunMTU      int            `json:"tun_mtu"`
	LetIn       *bool          `json:"let_in,omitempty"` // what begins at the server's side may come in
	MTU         int            `json:"mtu"`
	MaxRate     string         `json:"max_rate"`    // the uplink's speed, as 30M: what the streams yamabiko sends keep under
	ConnWindow  string         `json:"conn_window"` // as 32M: how far downloads run ahead of what is read, all together
	Transport   string         `json:"transport"`
	Mode        string         `json:"mode"` // adapter or proxy; empty: a proxy where socks_listen is set
	SocksListen string         `json:"socks_listen"`
	Window      string         `json:"window"`
	Policy      string         `json:"policy"`
	Calibrate   bool           `json:"calibrate"`
	PMTU        bool           `json:"pmtu"`
	Keepalive   string         `json:"keepalive"`
	Hop         string         `json:"hop"`
	Report      string         `json:"report"`
	Autotune    string         `json:"autotune"`
	Verbose     bool           `json:"verbose"`
	FECEnabled  bool           `json:"fec_enabled"`
	FECGen      int            `json:"fec_gen"`
	FECMin      int            `json:"fec_min"`
	FECTarget   float64        `json:"fec_target"` // 0: unset, the relay default applies
	FECHARQ     bool           `json:"fec_harq"`
	CCEnabled   bool           `json:"cc_enabled"`
	ObfsEnabled bool           `json:"obfs_enabled"`
	ObfsPrefix  string         `json:"obfs_prefix"`
	Look        string         `json:"look"`      // "none", "quic" or "tls"
	LookName    string         `json:"look_name"` // the server name the look asks for; "": chosen
	LookCut     []string       `json:"look_cut"`  // to read: the names that are cut off on the way, and not asked for
	Domestic    string         `json:"domestic"`  // route.domestic: a country's code, or "none"
	Direct      []string       `json:"direct"`
	RouteRules  []string       `json:"route_rules"`
	// RouteIPv6 is "block" (refuse IPv6 while the tunnel is up; the default) or
	// "direct". DNS lists the resolvers handed to the TUN adapter: absent means
	// the defaults, and an empty list leaves the system's DNS alone, so the two
	// must stay apart on the way through the form.
	RouteIPv6 string   `json:"route_ipv6"`
	DNS       []string `json:"dns"`
	// RouteSplit is route.split, read where the adapter is the system's;
	// absent stays absent.
	RouteSplit string `json:"route_split,omitempty"`
	// RouteRefresh is route.refresh, how old the copy of a list at an address
	// may grow; absent stays absent.
	RouteRefresh string `json:"route_refresh,omitempty"`
	// RouteGeosite is route.geosite, where the file is had from that geosite rules are of; "": where they
	// are kept (names.Categories).
	RouteGeosite string `json:"route_geosite,omitempty"`
	Control      string `json:"control"`
	Metrics      string `json:"metrics"`
	Reorder      bool   `json:"reorder"`
	ReorderHold  string `json:"reorder_hold"`  // as 40ms: how long a missing datagram is waited for
	ReorderDepth int    `json:"reorder_depth"` // how many datagrams ahead of a missing one are held
	Paths        int    `json:"paths"`
	RenewFlows   *bool  `json:"renew_flows,omitempty"`    // whether a path goes on by another flow when its own is cut
	AppsSmartDNS string `json:"apps_smart_dns,omitempty"` // the resolver a proxy asks; absent stays absent
	// The names desk ([names]). Absent fields leave the key out of the file,
	// so that its default holds; a client that does not know them does not
	// turn the desk off by leaving them out.
	NamesEnabled  *bool    `json:"names_enabled,omitempty"`
	NamesAuto     *bool    `json:"names_auto,omitempty"`
	NamesRemember *bool    `json:"names_remember,omitempty"`
	NamesAtOnce   *bool    `json:"names_at_once,omitempty"`
	NamesDomestic []string `json:"names_domestic,omitempty"`
	NamesProbe    []string `json:"names_probe,omitempty"`
	NamesSubnet   string   `json:"names_subnet,omitempty"`
	NamesStale    string   `json:"names_serve_stale,omitempty"`
	// [streams] and the inbound's access ([socks], [socks-keys]); absent
	// stays absent, as for the names desk.
	StreamsTCP *bool             `json:"streams_tcp,omitempty"`
	StreamsUDP *bool             `json:"streams_udp,omitempty"`
	StreamsH3  *bool             `json:"streams_http3,omitempty"`
	SocksAllow []string          `json:"socks_allow,omitempty"`
	SocksNoKey []string          `json:"socks_no_key,omitempty"`
	SocksKeys  map[string]string `json:"socks_keys,omitempty"`
	// [lanes]: lane -> the node it is set to.
	Lanes map[string]laneExits `json:"lanes,omitempty"`
	// [gateway]: absent stays absent.
	GatewayEnabled *bool    `json:"gateway_enabled,omitempty"`
	GatewayLAN     []string `json:"gateway_lan,omitempty"`
	MeshDir        string   `json:"mesh_dir,omitempty"`
	MeshFind       *bool    `json:"mesh_find,omitempty"`
	// The subscription the nodes were last fetched from: its address, when
	// (RFC 3339, UTC), and the nodes it gave then. Those are what the next
	// update replaces; nodes added by hand are not among them and stay.
	SubURL     string   `json:"sub_url"`
	SubUpdated string   `json:"sub_updated"`
	SubNodes   []string `json:"sub_nodes"`
}

// fieldsFromDoc reads a parsed config into the structured field set.
func fieldsFromDoc(d *conf.Doc) cfgFields {
	exits := d.Strs("exits")
	if len(exits) == 0 {
		// The form persists this field as named `exits`, so convert legacy
		// server= entries to the equivalent name=address representation. Keeping
		// the address as the name also preserves an `active = "host:port"` value.
		for _, server := range d.Strs("server") {
			server = strings.TrimSpace(server)
			if server != "" {
				exits = append(exits, server+"="+server)
			}
		}
	}
	home, err := domesticOf(d)
	if err != nil {
		home = strings.TrimSpace(d.Str("route.domestic", "")) // as written, for the form to show and the save to refuse
	}
	return cfgFields{
		Exits:       exits,
		Nodes:       d.Strs("nodes"),
		NodeSpecs:   nodeSpecs(d.Strs("nodes")),
		HasPassword: d.Str("password", "") != "",
		Defaults: &fieldDefaults{
			DNS:           append([]string{}, defaultDNS...),
			NamesDomestic: domesticResolversShown(home),
			NamesProbe:    append([]string{}, defaultProbeDNS...),
			NamesSubnet:   probeSubnetOf(home),
			NamesStale:    defaultServeStale.String(),
			RouteRefresh:  listsEvery.String(),
			Countries:     countries.Codes(),
			RouteGeosite:  names.Categories,
			Kinds:         ruleKinds(),
			Ways:          ways,
		},
		Active:         d.Str("active", ""),
		TunAddr:        d.Str("tun-addr", ""),
		LetIn:          boolField(d, "let-in"),
		Tun:            d.Str("tun", "yamabiko0"),
		TunMTU:         tunMTU(d),
		MTU:            d.Int("mtu", 1452),
		MaxRate:        d.Str("max-rate", ""),
		ConnWindow:     d.Str("conn-window", ""),
		Transport:      configTransport(d),
		Mode:           d.Str("mode", ""),
		SocksListen:    d.Str("socks-listen", ""),
		Window:         d.Str("window", "auto"),
		Policy:         d.Str("policy", "auto"),
		Calibrate:      d.Bool("calibrate", true),
		PMTU:           d.Bool("pmtu", true),
		Keepalive:      d.Str("keepalive", "15s"),
		Hop:            d.Str("hop", ""),
		Report:         d.Str("report", ""),
		Autotune:       d.Str("autotune", ""),
		Verbose:        d.Bool("verbose", false),
		FECEnabled:     d.Bool("fec.enabled", false),
		FECGen:         d.Int("fec.gen", 16),
		FECMin:         d.Int("fec.min", 0),
		FECTarget:      d.Float("fec.target", 0),
		FECHARQ:        d.Bool("fec.harq", true),
		CCEnabled:      d.Bool("cc.enabled", false),
		ObfsEnabled:    d.Bool("obfs.enabled", false),
		ObfsPrefix:     d.Str("obfs.prefix", ""),
		Look:           lookField(d),
		LookName:       strings.TrimSpace(d.Str("look-name", "")),
		Domestic:       home,
		Direct:         d.Strs("route.direct"),
		RouteRules:     ruleLines(d),
		RouteIPv6:      d.Str("route.ipv6", routeIPv6Block),
		RouteSplit:     d.Str("route.split", ""),
		RouteRefresh:   d.Str("route.refresh", ""),
		RouteGeosite:   d.Str("route.geosite", ""),
		DNS:            dnsField(d),
		Control:        d.Str("control", ""),
		Metrics:        d.Str("metrics", ""),
		Reorder:        d.Bool("reorder", true),
		ReorderHold:    d.Str("reorder-hold", ""),
		ReorderDepth:   d.Int("reorder-depth", 0),
		Paths:          d.Int("paths", 1),
		RenewFlows:     boolField(d, "renew-flows"),
		AppsSmartDNS:   proxyDNSField(d),
		NamesEnabled:   boolField(d, "names.enabled"),
		NamesAuto:      boolField(d, "names.auto"),
		NamesRemember:  boolField(d, "names.remember"),
		NamesAtOnce:    boolField(d, "names.at-once"),
		NamesDomestic:  strsField(d, "names.domestic"),
		NamesProbe:     strsField(d, "names.probe"),
		NamesSubnet:    d.Str("names.subnet", ""),
		NamesStale:     d.Str("names.serve-stale", ""),
		StreamsTCP:     boolField(d, "streams.tcp"),
		StreamsUDP:     boolField(d, "streams.udp"),
		StreamsH3:      boolField(d, "streams.http3"),
		SocksAllow:     strsField(d, "socks.allow"),
		SocksNoKey:     strsField(d, "socks.no-key"),
		GatewayEnabled: boolField(d, "gateway.enabled"),
		GatewayLAN:     strsField(d, "gateway.lan"),
		MeshDir:        d.Str("mesh.dir", ""),
		MeshFind:       boolField(d, "mesh.find"),
		SubURL:         d.Str("subscription.url", ""),
		SubUpdated:     d.Str("subscription.updated", ""),
		SubNodes:       d.Strs("subscription.nodes"),
		SocksKeys:      socksKeys(d),
		Lanes:          lanesField(d),
	}
}

// nodeSpecs is each of links taken apart; nil when one of them cannot be
// read, and the form then has the links themselves to show.
func nodeSpecs(links []string) *[]subscribe.Node {
	specs := make([]subscribe.Node, 0, len(links))
	for _, l := range links {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n, err := subscribe.ParseURI(l)
		if err != nil {
			return nil
		}
		specs = append(specs, n)
	}
	return &specs
}

// nodeLinks is the nodes a form sent back as fields, as links. A node whose
// fields are those of a link the file has keeps that link as it is written:
// the subscription knows its own nodes by their links, and one written anew
// in other words would stay behind at the next update as if added by hand. A
// node that was changed, or is new, is written from its fields. added are
// links given whole, put after them; one the list already has is not put
// twice.
func nodeLinks(specs []subscribe.Node, existing, added []string) []string {
	written := make(map[subscribe.Node]string, len(existing))
	for _, l := range existing {
		if n, err := subscribe.ParseURI(l); err == nil {
			if _, ok := written[n]; !ok {
				written[n] = l
			}
		}
	}
	out := make([]string, 0, len(specs)+len(added))
	have := make(map[string]bool, len(specs)+len(added))
	put := func(l string) {
		if l = strings.TrimSpace(l); l != "" && !have[l] {
			have[l] = true
			out = append(out, l)
		}
	}
	for _, n := range specs {
		if l, ok := written[n]; ok {
			put(l)
		} else {
			put(n.URI())
		}
	}
	for _, l := range added {
		put(l)
	}
	return out
}

// lanesField is [lanes] for the form; a table that cannot be read is left
// out, and the validation of what the form sends back says why.
func lanesField(d *conf.Doc) map[string]laneExits {
	lanes, _ := lanesFromDoc(d)
	return lanes
}

// proxyDNSField is the resolver a proxy asks, where it is another than it asks anyway: up to
// 313.43 the form wrote that one out.
func proxyDNSField(d *conf.Doc) string {
	if v := strings.TrimSpace(d.Str("apps.smart-dns", "")); v != defaultProxyDNS {
		return v
	}
	return ""
}

// boolField is a boolean key that is in the file, or nil when it is not.
func boolField(d *conf.Doc, key string) *bool {
	if !d.Has(key) {
		return nil
	}
	v := d.Bool(key, false)
	return &v
}

// strsField is a list key that is in the file (never nil then, even empty), or
// nil when it is not.
func strsField(d *conf.Doc, key string) []string {
	if !d.Has(key) {
		return nil
	}
	return append([]string{}, d.Strs(key)...)
}

// dnsField is the `dns` key for the form: the configured list, or the defaults
// spelled out when the key is absent. Never nil, so a form that sends it back
// unchanged keeps what it was shown.
func dnsField(d *conf.Doc) []string {
	if d.Has("dns") {
		return append([]string{}, d.Strs("dns")...)
	}
	return append([]string{}, defaultDNS...)
}

// editFields changes the configuration by its fields. The caller holds the config
// lock.
func editFields(cfgPath string, change func(*cfgFields) error) error {
	d, err := conf.ParseFile(cfgPath)
	if err != nil {
		return err
	}
	f := fieldsFromDoc(d)
	if err := change(&f); err != nil {
		return err
	}
	return writeCheckedConfig(cfgPath, composeTOML(f, d.Str("password", "")))
}

// composeTOML renders the field set as a yamabiko.toml. password (read from the
// existing file) is re-emitted so editing via the form never drops it.
func composeTOML(f cfgFields, password string) string {
	var b strings.Builder
	q := strconv.Quote
	arr := func(items []string) string {
		parts := make([]string, 0, len(items))
		for _, s := range items {
			if s = strings.TrimSpace(s); s != "" {
				parts = append(parts, q(s))
			}
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	b.WriteString("# yamabiko.toml — written by the yamabiko control panel\n")
	if password != "" {
		fmt.Fprintf(&b, "password = %s\n", q(password))
	}
	if len(f.Exits) > 0 {
		fmt.Fprintf(&b, "exits  = %s\n", arr(f.Exits))
	}
	if len(f.Nodes) > 0 || len(f.Exits) == 0 { // an empty list says that there is to be no exit
		fmt.Fprintf(&b, "nodes  = %s\n", arr(f.Nodes))
	}
	if f.Active != "" {
		fmt.Fprintf(&b, "active = %s\n", q(f.Active))
	}
	fmt.Fprintf(&b, "tun-addr = %s\n", q(f.TunAddr))
	if f.LetIn != nil {
		fmt.Fprintf(&b, "let-in = %v\n", *f.LetIn)
	}
	fmt.Fprintf(&b, "tun      = %s\n", q(f.Tun))
	fmt.Fprintf(&b, "tun-mtu  = %d\n", f.TunMTU)
	fmt.Fprintf(&b, "mtu      = %d\n", f.MTU)
	if r := strings.TrimSpace(f.MaxRate); r != "" {
		fmt.Fprintf(&b, "max-rate = %s\n", q(r))
	}
	if w := strings.TrimSpace(f.ConnWindow); w != "" {
		fmt.Fprintf(&b, "conn-window = %s\n", q(w))
	}
	tp := strings.TrimSpace(f.Transport)
	if tp == "" {
		tp = "udp"
	}
	fmt.Fprintf(&b, "transport = %s\n", q(tp))
	if look := strings.ToLower(strings.TrimSpace(f.Look)); look != "" && look != "none" {
		fmt.Fprintf(&b, "look = %s\n", q(look))
	}
	if name := strings.TrimSpace(f.LookName); name != "" { // kept though the look is off, as a form keeps what was typed
		fmt.Fprintf(&b, "look-name = %s\n", q(name))
	}
	if f.Mode != "" {
		fmt.Fprintf(&b, "mode = %s\n", q(f.Mode))
	}
	if f.SocksListen != "" { // kept though yamabiko is an adapter
		fmt.Fprintf(&b, "socks-listen = %s\n", q(f.SocksListen))
	}
	if f.DNS != nil { // absent stays absent: the defaults apply; empty is written, and turns it off
		fmt.Fprintf(&b, "dns = %s\n", arr(f.DNS))
	}
	fmt.Fprintf(&b, "window   = %s\n", q(f.Window))
	fmt.Fprintf(&b, "policy   = %s\n", q(f.Policy))
	fmt.Fprintf(&b, "calibrate = %v\n", f.Calibrate)
	fmt.Fprintf(&b, "pmtu      = %v\n", f.PMTU)
	fmt.Fprintf(&b, "reorder   = %v\n", f.Reorder)
	if h := strings.TrimSpace(f.ReorderHold); h != "" {
		fmt.Fprintf(&b, "reorder-hold = %s\n", q(h))
	}
	if f.ReorderDepth > 0 {
		fmt.Fprintf(&b, "reorder-depth = %d\n", f.ReorderDepth)
	}
	if f.Paths > 1 {
		fmt.Fprintf(&b, "paths     = %d\n", f.Paths)
	}
	if f.RenewFlows != nil {
		fmt.Fprintf(&b, "renew-flows = %v\n", *f.RenewFlows)
	}
	if f.Keepalive != "" {
		fmt.Fprintf(&b, "keepalive = %s\n", q(f.Keepalive))
	}
	if f.Hop != "" {
		fmt.Fprintf(&b, "hop       = %s\n", q(f.Hop))
	}
	if f.Report != "" {
		fmt.Fprintf(&b, "report   = %s\n", q(f.Report))
	}
	if f.Autotune != "" {
		fmt.Fprintf(&b, "autotune = %s\n", q(f.Autotune))
	}
	if f.Verbose {
		fmt.Fprintf(&b, "verbose  = true\n")
	}
	if f.Control != "" {
		fmt.Fprintf(&b, "control  = %s\n", q(f.Control))
	}
	if f.Metrics != "" {
		fmt.Fprintf(&b, "metrics  = %s\n", q(f.Metrics))
	}
	fmt.Fprintf(&b, "\n[fec]\nenabled = %v\ngen = %d\nmin = %d\n", f.FECEnabled, f.FECGen, f.FECMin)
	if f.FECTarget != 0 { // unset stays unset, so the default applies
		fmt.Fprintf(&b, "target = %v\n", f.FECTarget)
	}
	fmt.Fprintf(&b, "harq = %v\n", f.FECHARQ) // on unless turned off, so an off must be written out
	fmt.Fprintf(&b, "\n[cc]\nenabled = %v\n", f.CCEnabled)
	fmt.Fprintf(&b, "\n[obfs]\nenabled = %v\n", f.ObfsEnabled)
	if f.ObfsPrefix != "" { // unset it goes by the wire
		fmt.Fprintf(&b, "prefix = %s\n", q(f.ObfsPrefix))
	}
	fmt.Fprintf(&b, "\n[route]\n")
	if home := strings.ToLower(strings.TrimSpace(f.Domestic)); home != "" { // left out, it is the default
		fmt.Fprintf(&b, "domestic = %s\n", q(home))
	}
	if len(f.Direct) > 0 {
		fmt.Fprintf(&b, "direct = %s\n", arr(f.Direct))
	}
	if len(f.RouteRules) > 0 {
		fmt.Fprintf(&b, "rules = %s\n", arr(f.RouteRules))
	}
	if v := strings.TrimSpace(f.RouteIPv6); v != "" {
		fmt.Fprintf(&b, "ipv6 = %s\n", q(v))
	}
	if v := strings.TrimSpace(f.RouteRefresh); v != "" {
		fmt.Fprintf(&b, "refresh = %s\n", q(v))
	}
	if v := strings.TrimSpace(f.RouteGeosite); v != "" {
		fmt.Fprintf(&b, "geosite = %s\n", q(v))
	}
	if v := strings.TrimSpace(f.RouteSplit); v != "" {
		fmt.Fprintf(&b, "split = %s\n", q(v))
	}
	if v := strings.TrimSpace(f.AppsSmartDNS); v != "" {
		fmt.Fprintf(&b, "\n[apps]\nsmart-dns = %s\n", q(v))
	}
	if f.NamesEnabled != nil || f.NamesAuto != nil || f.NamesRemember != nil || f.NamesAtOnce != nil || f.NamesDomestic != nil || f.NamesProbe != nil || strings.TrimSpace(f.NamesSubnet) != "" || strings.TrimSpace(f.NamesStale) != "" {
		b.WriteString("\n[names]\n")
		if f.NamesEnabled != nil {
			fmt.Fprintf(&b, "enabled = %v\n", *f.NamesEnabled)
		}
		if f.NamesAuto != nil {
			fmt.Fprintf(&b, "auto = %v\n", *f.NamesAuto)
		}
		if f.NamesRemember != nil {
			fmt.Fprintf(&b, "remember = %v\n", *f.NamesRemember)
		}
		if f.NamesAtOnce != nil {
			fmt.Fprintf(&b, "at-once = %v\n", *f.NamesAtOnce)
		}
		if f.NamesDomestic != nil {
			fmt.Fprintf(&b, "domestic = %s\n", arr(f.NamesDomestic))
		}
		if f.NamesProbe != nil {
			fmt.Fprintf(&b, "probe = %s\n", arr(f.NamesProbe))
		}
		if v := strings.TrimSpace(f.NamesSubnet); v != "" {
			fmt.Fprintf(&b, "subnet = %s\n", q(v))
		}
		if v := strings.TrimSpace(f.NamesStale); v != "" {
			fmt.Fprintf(&b, "serve-stale = %s\n", q(v))
		}
	}
	if f.StreamsTCP != nil || f.StreamsUDP != nil || f.StreamsH3 != nil {
		b.WriteString("\n[streams]\n")
		if f.StreamsTCP != nil {
			fmt.Fprintf(&b, "tcp = %v\n", *f.StreamsTCP)
		}
		if f.StreamsUDP != nil {
			fmt.Fprintf(&b, "udp = %v\n", *f.StreamsUDP)
		}
		if f.StreamsH3 != nil {
			fmt.Fprintf(&b, "http3 = %v\n", *f.StreamsH3)
		}
	}
	if f.SocksAllow != nil || f.SocksNoKey != nil {
		b.WriteString("\n[socks]\n")
		if f.SocksAllow != nil {
			fmt.Fprintf(&b, "allow = %s\n", arr(f.SocksAllow))
		}
		if f.SocksNoKey != nil {
			fmt.Fprintf(&b, "no-key = %s\n", arr(f.SocksNoKey))
		}
	}
	if f.GatewayEnabled != nil || f.GatewayLAN != nil {
		b.WriteString("\n[gateway]\n")
		if f.GatewayEnabled != nil {
			fmt.Fprintf(&b, "enabled = %v\n", *f.GatewayEnabled)
		}
		if f.GatewayLAN != nil {
			fmt.Fprintf(&b, "lan = %s\n", arr(f.GatewayLAN))
		}
	}
	if f.MeshDir != "" || f.MeshFind != nil {
		b.WriteString("\n[mesh]\n")
	}
	if f.MeshFind != nil {
		fmt.Fprintf(&b, "find = %v\n", *f.MeshFind)
	}
	if f.MeshDir != "" {
		fmt.Fprintf(&b, "dir = %s\n", q(f.MeshDir))
	}
	if len(f.Lanes) > 0 {
		b.WriteString("\n[lanes]\n")
		for _, n := range laneNames(f.Lanes) {
			if on := f.Lanes[n]; len(on) == 1 {
				fmt.Fprintf(&b, "%s = %s\n", conf.Key(n), q(strings.TrimSpace(on[0])))
			} else {
				fmt.Fprintf(&b, "%s = %s\n", conf.Key(n), arr(on))
			}
		}
	}
	if len(f.SocksKeys) > 0 {
		names := make([]string, 0, len(f.SocksKeys))
		for n := range f.SocksKeys {
			names = append(names, n)
		}
		sort.Strings(names)
		b.WriteString("\n[socks-keys]\n")
		for _, n := range names {
			fmt.Fprintf(&b, "%s = %s\n", n, q(f.SocksKeys[n]))
		}
	}
	if strings.TrimSpace(f.SubURL) != "" {
		fmt.Fprintf(&b, "\n[subscription]\nurl = %s\n", q(strings.TrimSpace(f.SubURL)))
		if f.SubUpdated != "" {
			fmt.Fprintf(&b, "updated = %s\n", q(f.SubUpdated))
		}
		fmt.Fprintf(&b, "nodes = %s\n", arr(f.SubNodes))
	}
	return b.String()
}

// lookField is the config's look as the form shows it: "quic", or "none".
func lookField(d *conf.Doc) string {
	if l := configLook(d); l != "" {
		return l
	}
	return "none"
}
