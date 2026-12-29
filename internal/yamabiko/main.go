// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package yamabiko is tsubasa's client, the whole of the command of that name
// (cmd/yamabiko calls Main) and what other programs build on (RunProxy): a TUN
// split-tunnel VPN, or a SOCKS/HTTP proxy, configured from a
// TOML file. It carries the whole IP flow over the tsubasa wire (dodging the
// path's drop window, recovering loss with FEC), and keeps domestic addresses
// (a built-in list) on the direct path while sending everything else through
// the tunnel — so routing
// "just works" for the common case. Rules by application and by name refine
// it (see the README).
//
// Linux (/dev/net/tun) and Windows (Wintun) are supported; needs root on Linux
// or Administrator on Windows. On Windows, place wintun.dll (from wintun.net)
// next to yamabiko.exe.
//
//	TSUBASA_PASSWORD=… yamabiko -config /etc/tsubasa/yamabiko.toml
//
// (named after the Tōhoku Shinkansen やまびこ — a mountain echo — to match tsubasa.)
package yamabiko

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"github.com/AFK-in-RL/tsubasa/anew"
	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	"github.com/AFK-in-RL/tsubasa/tun"
	"github.com/AFK-in-RL/tsubasa/version"
	"github.com/AFK-in-RL/yamabiko/internal/flows"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// knownKeys is every config key yamabiko reads. Unknown keys are rejected so a
// typo cannot silently disable a security or routing setting.
var knownKeys = map[string]bool{
	"password": true, "server": true, "tun-addr": true, "tun": true,
	"tun-mtu": true, "mtu": true, "window": true, "policy": true,
	"calibrate": true, "pmtu": true, "keepalive": true, "report": true, "hop": true,
	"autotune": true, "verbose": true, "metrics": true, "max-rate": true, "conn-window": true,
	"exits": true, "active": true, "control": true, "nodes": true,
	"fec.enabled": true, "fec.gen": true, "fec.min": true, "fec.target": true, "fec.harq": true,
	"cc.enabled":   true,
	"cc.compete":   true, // read and not used: the panel wrote it into every file, until the rate control that had it was replaced
	"obfs.enabled": true, "obfs.prefix": true,
	"look": true, "look-name": true,
	"route.china-direct": true, "route.domestic": true, "route.direct": true, "route.rules": true, "route.refresh": true, "route.ipv6": true, "route.split": true,
	"dns":          true,
	"apps.enabled": true, "apps.smart-dns": true,
	"apps.direct": true, "apps.smart": true, "apps.proxy": true,
	"transport": true, "tcp-sni": true, "tcp-insecure": true, // the last two of the TCP channel that is gone: passed over
	"mode": true, "let-in": true, "socks-listen": true, "reorder": true, "reorder-hold": true, "reorder-depth": true, "paths": true,
	"subscription.url": true, "subscription.updated": true, "subscription.nodes": true,
	"names.enabled": true, "names.auto": true, "names.domestic": true, "names.probe": true, "names.subnet": true,
	"names.remember": true, "names.serve-stale": true, "names.at-once": true,
	"streams.tcp": true, "streams.udp": true, "streams.http3": true,
	"socks.allow": true, "socks.no-key": true, // and socks-keys.<device>, lanes.<lane>
	"gateway.enabled": true, "gateway.lan": true, "mesh.dir": true, "mesh.find": true,
}

// prepared is what a configuration comes to before anything is started.
type prepared struct {
	cfg             relay.Config
	nodes           []subscribe.Node
	exitNames       []string
	addrs           []*net.UDPAddr
	tunAddr         string
	tunName         string
	tp              string
	activeNode      subscribe.Node
	haveNode        bool
	activeNodeBuild nodeBuild
	active          string // the exit to begin with, by name; "": none
}

// sendBufferFor is how many bytes a stream may hold unsent in a process whose
// runtime was told to keep within limit bytes of memory (math.MaxInt64: it
// was told nothing). A phone's VPN service is told, because the system stops
// one that holds too much, and GOMEMLIMIT tells any run. An upload is written
// faster than the path carries, so each stream that uploads holds as much
// as it may: 8 MB by the stream layer's own setting, which 0 leaves in place.
// Here it is a thirty-second of the limit, so that eight uploads at once
// hold a quarter of it between them, and never less than the 64 kB the
// stream layer is tested with. The rate does not pay for it: over a
// simulated path of 100 Mbit/s and 160 ms, 96 MB went in 9.2 s with 64 kB,
// with 1.1 MB and with 8 MB alike.
func sendBufferFor(limit int64) int {
	const own = 8 << 20
	if limit/32 >= own {
		return 0
	}
	return int(max(limit/32, 64<<10))
}

// connWindowFor is how far ahead of what is read the streams of a stream
// connection may be sent, all together, in a process told to keep within
// limit bytes (see sendBufferFor): a quarter of the limit, where that is
// less than the stream layer's own 32 MB (0 leaves it), and never less than
// the least a configuration may set. Downloads run ahead of their readers
// by up to that much, half of it each at the most.
func connWindowFor(limit int64) uint64 {
	const own = 32 << 20
	if limit/4 >= own {
		return 0
	}
	return uint64(max(limit/4, 256<<10))
}

// cardOf puts the scorecards of the session with a node in the log, which is
// where the panel shows them; name is empty where the exits share a client.
func cardOf(name string) func(string) {
	of := "the path"
	if name != "" {
		of = fmt.Sprintf("the path to %q", name)
	}
	return func(card string) { log.Printf("yamabiko: %s:%s", of, card) }
}

// prepare checks a configuration and works out what it asks for: the relay's
// settings, the exits or nodes, the node in use. It starts nothing, and what
// is wrong with the configuration is returned, not printed: the command
// prints it and exits, a program using the package decides for itself.
func prepare(doc *conf.Doc, verbose bool) (*prepared, error) {
	if err := validateYamabikoDoc(doc); err != nil {
		return nil, fmt.Errorf("invalid config: %v", err)
	}
	oldTransport(doc)

	// Password: env wins over the file, so it can stay out of the config.
	pw := configPassword(doc)

	// Exits come from either the structured `nodes` list (each node self-contained
	// — its own server/password/transport/obfs) or the legacy `exits`/`server`
	// keys (sharing the global password). `nodes` takes precedence.
	nodes, err := nodesFromDoc(doc)
	if err != nil {
		return nil, err
	}
	psk := relay.NoClients()
	if pw != "" && !noExit(doc) {
		psk = pskFor(pw)
	}
	if pw == "" && !noExit(doc) { // each node has its own, then
		if len(nodes) == 0 {
			return nil, errors.New("password required (TSUBASA_PASSWORD env or password= in config)")
		}
		for _, n := range nodes {
			if n.Password == "" {
				return nil, fmt.Errorf("node %q has no password and no global password is configured", n.Name)
			}
		}
	}
	var exitNames []string
	var addrs []*net.UDPAddr
	if len(nodes) > 0 {
		for _, n := range nodes {
			exitNames = append(exitNames, n.Name)
		}
	} else {
		var err error
		exitNames, addrs, err = parseExits(doc)
		if err != nil {
			return nil, err
		}
	}
	tunAddr := doc.Str("tun-addr", "")
	if tunAddr == "" && proxyListen(doc) == "" {
		return nil, errors.New("tun-addr required (e.g. tun-addr = \"10.9.0.2/24\")")
	}

	win, err := relay.ParseWindowIPTotal(doc.Str("window", "auto"))
	if err != nil {
		return nil, fmt.Errorf("window: %v", err)
	}
	maxRate, err := relay.ParseRate(doc.Str("max-rate", ""))
	if err != nil {
		return nil, fmt.Errorf("max-rate: %v", err)
	}
	connWindow, err := relay.ParseConnWindow(doc.Str("conn-window", ""))
	if err != nil {
		return nil, fmt.Errorf("conn-window: %v", err)
	}
	hop, err := relay.ParseHop(doc.Str("hop", ""))
	if err != nil {
		return nil, fmt.Errorf("hop: %v", err)
	}
	pol, err := relay.ParsePolicy(doc.Str("policy", "auto"))
	if err != nil {
		return nil, fmt.Errorf("policy: %v", err)
	}
	tp, err := parseYamabikoTransport(doc.Str("transport", "udp"))
	if err != nil {
		return nil, err
	}

	cfg := relay.Config{
		PSK: psk, Win: win, MaxWire: doc.Int("mtu", 1452), Policy: pol, MaxRate: maxRate,
		Calibrate: doc.Bool("calibrate", true),
		FEC:       relay.FECConfig{Enabled: doc.Bool("fec.enabled", false), MaxGen: doc.Int("fec.gen", 16), MinRedundancy: doc.Int("fec.min", 0), ResidualTarget: doc.Float("fec.target", 0), HARQ: doc.Bool("fec.harq", true)},
		CC:        doc.Bool("cc.enabled", false),
		Obfs:      doc.Bool("obfs.enabled", false), ObfsPrefix: doc.Str("obfs.prefix", ""),
		Look: configLook(doc), LookName: configLookName(doc),
		Reorder:     doc.Bool("reorder", true),
		ReorderHold: doc.Dur("reorder-hold", 0), ReorderDepth: doc.Int("reorder-depth", 0),
		Paths:     doc.Int("paths", 1),
		Hop:       hop,
		Rests:     doc.Bool("streams.tcp", true), // no TCP goes as packets, and nobody asks for a UDP flow of ours
		BlockIPv6: blockIPv6(doc),
		Transport: relayTransportForYamabiko(tp),
		Autotune:  doc.Dur("autotune", 0), Report: doc.Dur("report", 0),
		News: &sessionNews, Hellos: &hellos, Sites: &sites,
	}
	cfg.Measure = cfg.CC || cfg.Autotune > 0 || cfg.Report > 0
	// A process told how much memory to keep within holds less of what its
	// streams have not sent: see sendBufferFor.
	cfg.StreamSendBuffer = sendBufferFor(debug.SetMemoryLimit(-1))
	if cfg.ConnWindow = connWindow; connWindow == 0 {
		cfg.ConnWindow = connWindowFor(debug.SetMemoryLimit(-1))
	}
	cfg.Calib.DiscoverMTU = doc.Bool("pmtu", true)
	if verbose || doc.Bool("verbose", false) {
		cfg.Logger = log.New(log.Writer(), "yamabiko ", log.LstdFlags|log.Lmsgprefix)
		cfg.Calib.Logger = cfg.Logger
	}
	if cfg.Report > 0 {
		cfg.OnReport = cardOf("")
	}
	if doc.Bool("streams.tcp", true) {
		cfg.OnSession = func(exit string, streams bool) {
			if !streams {
				relay.WarnPackets("yamabiko", "the exit ("+exit+") takes no streams",
					"run tsubasa-tun there, with -streams (streams = true in its config file); if that address is a relay's (tsubasa-middle), name it with via= in the node's link")
			}
		}
	} else {
		relay.WarnPackets("yamabiko", "streams.tcp = false in the config", "take that line out")
	}
	// With the adapter, the host's traffic goes into the tunnel, and the
	// tunnel's own wire must not: see wireControl.
	tunName := doc.Str("tun", "yamabiko0")
	if proxyListen(doc) == "" {
		cfg.Control = wireControl(tunName)
	}
	activeNode, haveNode := pickNode(nodes, configActive(doc))
	if len(nodes) > 0 && !haveNode {
		return nil, fmt.Errorf("active node %q does not exist", doc.Str("active", ""))
	}
	activeNodeBuild := nodeBuild{}
	// The adapter's addresses: an exit of several clients is told them when a
	// session is made, and sends this one what is for them from then.
	if v4, v6, err := netcfg.TunAddrs(tunAddr); tunAddr != "" && err == nil {
		for _, p := range []netip.Prefix{v4, v6} {
			if p.IsValid() {
				cfg.Inner = append(cfg.Inner, netip.PrefixFrom(p.Addr(), p.Addr().BitLen()))
			}
		}
	}
	if haveNode {
		activeNodeBuild = applyNode(cfg, activeNode, cfg.PSK)
		if err := activeNodeBuild.Cfg.Validate(); err != nil {
			return nil, fmt.Errorf("node %q config: %v", activeNode.Name, err)
		}
	} else if err := cfg.Validate(); err != nil {
		return nil, err
	}

	active := strings.TrimSpace(doc.Str("active", ""))
	switch {
	case goesInside(active) || noExit(doc):
	case haveNode:
		active = activeNode.Name
	default:
		active = exitNames[0]
	}
	return &prepared{cfg: cfg, nodes: nodes, exitNames: exitNames, addrs: addrs, tunAddr: tunAddr, tunName: tunName,
		tp: tp, activeNode: activeNode, haveNode: haveNode, activeNodeBuild: activeNodeBuild, active: active}, nil
}

func Main() {
	cfgPath := flag.String("config", "", "path to yamabiko.toml (default: ./yamabiko.toml then /etc/tsubasa/yamabiko.toml)")
	verbose := flag.Bool("v", false, "verbose logging (also config: verbose = true)")
	showVersion := flag.Bool("version", false, "print the version and the wire protocol it speaks, and exit")
	checkOnly := flag.Bool("check", false, "say what is wrong with the config, if anything, and exit: 0 if yamabiko would begin with it")
	fields := flag.Bool("fields", false, "print the config as the panel has it in its forms, in JSON, and exit: that is where the panel has it from while no yamabiko runs")
	newest := flag.Bool("update", false, "put the newest release in the place of this program, and exit; what runs goes on until it is started again")
	logPath := flag.String("log", "", "keep the log in this file as well, a crash's account with it; at a megabyte it begins again, the one before kept as FILE.old")
	newKey := flag.String("new-key", "", "make a key for the named device to use the SOCKS/HTTP proxy from the local network, add it to the config, print it, and exit")
	first := flag.Bool("init", false, "write a first configuration to the file -config names, from what is given on standard input: the links of servers (tsubasa://…), or the address of a subscription, or nothing, for a machine that is to have no exit. A file that is there is left as it is")
	home := flag.String("home", domesticNone, "with -init: the country whose networks stay outside the tunnel, by its code")
	gateway := flag.Bool("gateway", false, "with -init: this machine is a router, or to be one for the devices at home ([gateway])")
	join := flag.Bool("join", false, "have the yamabiko that runs with this config come into a network of your machines, by the invitation given on standard input; the panel on another of them can then drive it")
	service := serviceFlags()
	flag.Parse()
	if *showVersion {
		version.Print("yamabiko")
		return
	}
	if !*checkOnly && service() {
		return
	}
	if *newest {
		anew.Updated("yamabiko")
		return
	}
	var kept *logFile
	if *logPath != "" && !*checkOnly {
		var err error
		if kept, err = openLogFile(*logPath); err != nil {
			log.Printf("yamabiko: the log is not kept in a file: %v", err)
			kept = nil
		}
	}
	log.SetOutput(logOutput(kept, os.Stderr))

	path := *cfgPath
	if *first {
		pasted, err := readPasted(os.Stdin)
		if err == nil && path == "" {
			path = "yamabiko.toml"
		}
		if err == nil {
			err = tun.Ready()
		}
		if err == nil {
			err = firstConfig(context.Background(), path, pasted, *home, *gateway)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "yamabiko: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if path == "" {
		path = findConfig()
	}
	if path == "" {
		log.Fatal("yamabiko: no config found (pass -config, or put yamabiko.toml in . or /etc/tsubasa/)")
	}
	if *join {
		pasted, err := readPasted(os.Stdin)
		if err == nil {
			err = joinBy(path, pasted)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "yamabiko: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if *newKey != "" {
		if err := newSocksKey(path, *newKey); err != nil {
			log.Fatalf("yamabiko: -new-key: %v", err)
		}
		return
	}
	if *fields {
		doc, err := conf.ParseFile(path)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(fieldsFromDoc(doc))
		}
		if err != nil {
			log.Fatalf("yamabiko: %v", err)
		}
		return
	}
	if *checkOnly {
		doc, err := conf.ParseFile(path)
		if err == nil {
			_, err = prepare(doc, false)
		}
		if err != nil {
			log.Fatalf("yamabiko: %v", err)
		}
		return
	}
	lives(path, *verbose)
}

// lives is run as the program's own, which can begin again.
func lives(path string, verbose bool) {
	thisRun = anew.Begin("yamabiko", path)
	thisRun.Check = []string{"-check", "-config", path}
	run(path, verbose)
	thisRun.Over()
}

// thisRun is the program's, where it is the command: it can begin again. nil where it is
// part of another.
var thisRun *anew.Run

// untilStopped is the context of a run: it ends when the run is told to stop,
// from outside or by POST /quit.
var untilStopped = func() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, func() {
		if why := context.Cause(ctx); why != context.Canceled {
			log.Printf("yamabiko: stopping: %v", why) // "terminated signal received"
		}
	})
	return ctx, stop
}

// stops says what ends the run, for it to begin again.
func stops(ctx context.Context, stop func()) {
	if thisRun != nil {
		thisRun.Stops(ctx, stop)
	}
}

func run(path string, verbose bool) {
	relay.GoFirst()
	log.Print(version.String("yamabiko"))
	doc, err := conf.ParseFile(path)
	if err != nil {
		anew.Fatalf("yamabiko: %v", err)
	}
	pre, err := prepare(doc, verbose)
	if no := new(net.DNSError); serviceRun.user != "" && errors.As(err, &no) {
		// Started with the system, before there is a network to resolve a server's name by.
		ctx, _ := untilStopped()
		if waitForNetwork(ctx, "") != nil {
			return
		}
		pre, err = prepare(doc, verbose)
	}
	if err != nil {
		anew.Fatalf("yamabiko: %v", err)
	}
	keepHellos(&hellos, filepath.Join(cacheDir(), "servers"))
	keepSites(&sites, filepath.Join(cacheDir(), "sites"))
	cfg, nodes, exitNames, addrs := pre.cfg, pre.nodes, pre.exitNames, pre.addrs
	tunAddr, tunName := pre.tunAddr, pre.tunName
	haveNode := pre.haveNode
	probeControl = cfg.Control

	// SOCKS/HTTP "system proxy" mode: no TUN, no admin — a netstack originates
	// proxied connections over the tunnel. Mutually exclusive with the TUN path.
	if socksAddr := proxyListen(doc); socksAddr != "" {
		ctx, stop := untilStopped()
		defer stop()
		stops(ctx, stop)
		go settle(ctx)
		if err := runSocksMode(ctx, doc, cfg, addrs, exitNames, socksAddr, path, nil, log.Printf, nil); err != nil {
			anew.Fatalf("yamabiko: socks mode: %v", err)
		}
		return
	}

	dev, err := tun.Open(tunName)
	if err != nil {
		anew.Fatalf("yamabiko: open TUN (needs root on Linux / Administrator on Windows): %v", err)
	}
	defer dev.Close()
	within := tunMTU(doc)
	mtu := adapterMTU(doc, within)
	if err := netcfg.SetupTun(dev.Name(), tunAddr, mtu); err != nil {
		anew.Fatalf("yamabiko: configure %s: %v", dev.Name(), err)
	}
	log.Printf("yamabiko: %s up, addr %s mtu %d", dev.Name(), tunAddr, mtu)

	ctx, stop := untilStopped()
	defer stop()
	stops(ctx, stop)
	if err := waitForNetwork(ctx, dev.Name()); err != nil {
		return
	}
	go settle(ctx)

	// What a part of the run is set up by now, it is by the configurations saved later as well.
	eff := newEffect(doc)
	begin := func(set func(*conf.Doc) error, of ...string) {
		if err := eff.begin(set, of...); err != nil {
			anew.Fatalf("yamabiko: %v", err)
		}
	}
	own4, own6 := tunAddrs(doc)
	view := newFlowsView(own4.Addr(), own6.Addr())
	toDevice := func(p []byte) error { _, e := dev.Write(p); return e }
	// The physical interface is found now, before the split routes make the
	// TUN the default route, so that the lookup still resolves to it.
	physIdx, physName := physicalInterface()
	routes, err := netcfg.NewRoutes(dev.Name())
	if err != nil {
		anew.Fatalf("yamabiko: routes: %v", err)
	}
	defer routes.Close()
	defer netcfg.Shelter(dev.Name(), own4.Addr(), own6.Addr())()
	outside := besideTunnel(routes.Out)
	var desk *names.Desk
	stands := func(a netip.Addr) (s names.Stand, ok bool) {
		if desk != nil {
			s, ok = desk.Stand(a)
		}
		return s, ok
	}

	apps := &appsRouter{open: func() (*netstack.Engine, error) {
		if physIdx <= 0 {
			return nil, errors.New("no physical interface found")
		}
		return netstack.New(uint32(mtu), bookedDialer{toNames{outside, stands}, view, netstack.Source, func(string) flows.Way { return flows.Way{} }}, toDevice)
	}}
	defer apps.Close()
	begin(func(d *conf.Doc) error { return apps.goBy(ctx, d) }, ofApps...)

	// What the split routes keep outside the tunnel, and the names desk leaves
	// alone: the exits, or every node that resolves now, by each of its ways. One
	// that does not is kept outside when it is reached (newMovingTunnel's pin).
	pinned := slices.Clone(addrs)
	if haveNode {
		pinned = nodeAddrs(ctx, nodes, dev.Name())
	}
	servers := newAddrSet(pinned)
	cfg.Servers = servers.has
	// Split tunnel: the domestic networks and the config's own stay direct;
	// everything else goes through the tunnel.
	directOf := func(d *conf.Doc) []string { return append(domesticCIDRs(d), d.Strs("route.direct")...) }

	// New TCP connections bound for the tunnel go as streams when the exit
	// takes them: a userspace stack ends them here and the exit opens its own.
	// streams.tcp / streams.udp: false keeps TCP / UDP in the tunnel as packets,
	// as before streams, whatever the exit takes. UDP stays a packet by default:
	// with an exit up to 312.25 QUIC is a tenth as fast on a stream.
	streams := newStreamRouter(nil, false, false)
	streams.toApps = toDevice
	streams.own = own4.Masked()
	if own6.IsValid() {
		streams.own6 = own6.Masked()
	}
	streams.stray = func(a netip.Addr) bool { return a != own4.Addr() && a != own6.Addr() }

	// The names desk reads the DNS questions on the adapter and sends each name
	// the way its rule or a probe says (internal/names).
	var waitDesk = func() {}
	var cache *namesCache
	var hosts *netcfg.HostRoutes
	deskOf := func(d *conf.Doc, rules *names.Rules) (p deskParts, err error) {
		nc, err := parseNamesConfig(d)
		if err != nil {
			return p, err
		}
		if nc.SystemDomestic {
			nc.Domestic = systemDomestic(physIdx, physName)
		}
		return deskParts{
			cfg: nc, rules: rules, direct: directOf(d), refuse6: blockIPv6(d), carry6: carryIPv6(d),
			skip: append(resolverAddrs(nc.Domestic, nc.Probe), dnsOrNone(d)...), server: servers.has,
			physIndex: physIdx, physName: physName, out: routes.Out, domesticDial: outside.DialContext,
			write: toDevice, hosts: hosts, logf: log.Printf,
			byName: func(from netip.Addr, lane string, resolver netip.Addr) bool {
				// (Another machine may ask here and go out by itself.)
				return from == own4.Addr() && slices.Contains(dnsOrNone(d), resolver) && streams.takesNames(lane) && !apps.has(names.StandIns.Addr())
			},
			ask: streams.askFor,
		}, nil
	}
	if doc.Bool("names.enabled", true) {
		rules, err := nameRules(doc, path)
		if err != nil {
			anew.Fatalf("yamabiko: %v", err)
		}
		hosts = routes.Hosts() // which a move to a new node shares
		p, err := deskOf(doc, rules)
		if err == nil {
			desk, err = newDesk(p)
		}
		if err != nil {
			anew.Fatalf("yamabiko: names: %v", err)
		}
		view.desk = desk
		streams.stand, streams.system = desk.Stand, &net.Dialer{}
		streams.elsewhere = func(a netip.Addr) bool { return desk.Outside(a) || apps.has(a) }
		cacheData, cacheKeyPath := cachePaths(dev.Name())
		cache = openNamesCache(desk, p.cfg, p.direct, startExits(doc, exitNames), cacheData, cacheKeyPath)
		waitDesk = runDesk(ctx, desk, hosts, cache)
		log.Printf("yamabiko: names desk ON — %d rules, domestic %v, %s, tunnel answers kept %v past their TTL",
			rules.Len(), p.cfg.Domestic, p.cfg.probing(), p.cfg.ServeStale)
	}
	defer func() { stop(); waitDesk() }()
	eff.has(func(d *conf.Doc) error {
		if desk == nil {
			return nil
		}
		p, err := deskOf(d, nil)
		if err != nil {
			return err
		}
		opt, err := deskOptions(p)
		if err != nil {
			return err
		}
		cache.of(cacheFingerprint(p.cfg, p.direct))
		desk.GoBy(opt)
		return nil
	}, ofDesk...)

	begin(streams.goBy, ofStreams...)
	streamEngine, err := netstack.New(uint32(mtu), bookedDialer{streams, view, netstack.Source, streams.wayTo}, toDevice)
	if err != nil {
		anew.Fatalf("yamabiko: stream engine: %v", err)
	}
	streams.engine = streamEngine
	go streamEngine.Run(ctx)
	defer streamEngine.Close()
	// The desk sees a question before the per-application engine may steer it,
	// and an answer after the engine has undone that; the streams take what
	// both leave for the tunnel, and what of the rest is for a stand-in goes to
	// its name (names.Packets).
	routers := relay.Routers{}
	node := newMeshNode(ctx, doc, path, dev.Name(), relay.Adapter{Addr: own4.Addr(), MTU: mtu, Write: toDevice}, cfg)
	node.by = machineResolvers(physIdx, physName)
	eff.has(node.goBy, ofMesh...)
	routers = append(routers, node) // what is for another of the owner's machines goes by no exit
	routers = append(routers, linkOnly{own4})
	if desk != nil {
		routers = append(routers, desk)
	}
	streams.before = append(routers, apps)
	routers = append(streams.before, streams)
	if mtu > within {
		streams.fit = fit{within: within, toApp: streams.toApps}
		routers = append(routers, streams.fit)
	}
	gate := new(onlyAnswers)
	begin(func(d *conf.Doc) error { gate.open.Store(d.Bool("let-in", false)); return nil }, "let_in")
	routers = append(routers, gate)
	var mux *tunMux
	if desk != nil {
		routers = append(routers, desk.Packets(func(pkt []byte) { mux.send(pkt) }))
	}
	cfg.Router = routers

	// One reader of the device for every client this run will have: a move
	// to another exit or node leaves the connections under way on the client
	// they began on (tunMux, liveClient).
	mux = newTunMux(relay.TunPacketIO(dev, cfg))
	go func() {
		if err := mux.Run(ctx); err != nil && ctx.Err() == nil {
			thisRun.Now(fmt.Sprintf("reading %s: %v", dev.Name(), err)) // without it nothing gets out
		}
	}()

	if !haveNode && len(addrs) > 0 { // a node's client says so itself (nodeClient)
		if w := relay.ObfsWarning(cfg.Obfs || cfg.Look != "", addrs[0].String()); w != "" {
			log.Printf("yamabiko: %s", w)
		}
		if w := relay.PrefixWarning(cfg.Transport, cfg.Obfs, cfg.ObfsPrefix, cfg.Look, addrs[0].String()); w != "" {
			log.Printf("yamabiko: %s", w)
		}
	}
	if pre.active == "" {
		log.Printf("yamabiko: %s <-> no exit: the other machines of the network are reached by it, and the rest is left as the system has it until one of them is chosen as an exit", dev.Name())
	} else {
		log.Printf("yamabiko: %s <-> exits %v (active %s, calibrate=%v fec=%v obfs=%v)", dev.Name(), exitNames, pre.active, cfg.Calibrate, cfg.FEC.Enabled, cfg.Obfs)
	}
	live := newMovingTunnel(ctx, mux, movingParts{
		doc: doc, cfg: cfg, nodes: nodes, haveNode: haveNode, active: pre.active,
		exitNames: exitNames, addrs: addrs, servers: servers, keepalive: doc.Dur("keepalive", defaultKeepalive),
		keep: routes.Keep, devName: dev.Name(),
	})
	cache.from(live.exits)
	live.view, live.effect = view, eff
	eff.has(func(d *conf.Doc) error {
		pre, err := prepare(d, verbose)
		if err != nil {
			return err
		}
		if err := live.goByDoc(d, pre); err != nil {
			return err
		}
		node.speaks(pre.cfg)
		return nil
	}, append(served, spoken...)...)
	eff.has(func(*conf.Doc) error { return nil }, ofRules...)
	streams.setOpener(live) // the streams of the client a connection goes by
	node.keepOutside(live.pin4)
	control := newControl(live, live.names(), path, apps, desk, stop)
	node.keeper = keeps(control)
	node.start()
	defer node.stop()
	live.goOutBy(node)
	// Lanes: each is set to a node whose client runs beside the active
	// one, and a rule that names a lane sends its names there. Without
	// lanes the desk's lists may still name networks to refuse.
	lanes, routing, _ := laneRoutingOf(doc, desk) // validated at startup
	if len(lanes) > 0 && desk == nil && len(routing.nets) == 0 {
		log.Print("yamabiko: [lanes]: names are not read (names.enabled = false) and no address rule names a lane: nothing goes by one")
	}
	if desk != nil {
		live.moved = func(string) { desk.DropAnswers() } // asked from the lane's old exit
	}
	live.setLanes(lanes, routing)
	mux.Place(live.place)
	for _, name := range laneNames(lanes) {
		log.Printf("yamabiko: lane %q is set to %q", name, lanes[name])
	}
	// The control plane answers before the first session is up: an exit that
	// does not answer is then said, and another can be chosen.
	if addr := controlOf(doc); addr != "" {
		stopControl, where, err := serveControl(addr, path, control)
		if err != nil {
			anew.Fatalf("yamabiko: control: %v", err)
		}
		defer stopControl()
		log.Printf("yamabiko: control plane at %s (/status · POST /switch?exit=NAME · /logs · POST /quit)", where)
	}
	up, err := live.await()
	if err != nil {
		return // told to stop first
	}
	if so, ok := up.t.(streamOpener); ok {
		if so.StreamsAvailable() {
			do, _ := so.(datagramOpener)
			tcp, udp := streams.takes()
			log.Printf("yamabiko: the exit takes streams: new TCP connections %s; UDP flows %s",
				map[bool]string{true: "end here and the exit opens them", false: "go as packets (streams.tcp = false)"}[tcp],
				map[bool]string{true: "go as datagrams on streams", false: "go as packets"}[udp && do != nil && do.DatagramsAvailable()])
		}
	}
	setMetrics, endMetrics := serveMetrics(live.Stats, live.Hops)
	defer endMetrics()
	begin(setMetrics, "metrics")
	// Existing on-link routes (LAN, the tun subnet) are more specific than the
	// tunnel's /1 halves, so they keep working untouched.
	var ranges *netcfg.RangeRoutes
	defer routes.Close()
	begin(func(d *conf.Doc) error {
		direct := directOf(d)
		if ranges != nil {
			if err := routes.Direct(direct); err != nil {
				return err
			}
		} else if err := routes.Split(direct, pinned); err != nil {
			return fmt.Errorf("split-route setup: %v", err)
		}
		home, _ := domesticOf(d)
		log.Printf("yamabiko: split tunnel up — %d direct CIDRs (domestic: %s), default via %s", len(direct), home, dev.Name())
		if ranges == nil {
			if desk != nil {
				desk.TunnelUp()
			}
			for _, a := range pinned {
				logWirePath(cfg.Control, a, dev.Name())
			}
			ranges = routes.Ranges()
		}
		if desk != nil {
			// The networks of the lists have routes of their own beside these,
			// set again whenever a list changes.
			rulesMu.Lock()
			defer rulesMu.Unlock()
			listRoutes.Store(&listRouting{routes: ranges, through: throughResolvers(d), inside: []netip.Prefix{names.StandIns}})
			routeLists(desk)
		}
		return nil
	}, ofRoutes...)
	defer listRoutes.Store(nil)
	routes.AnswerBack()

	// Unless told otherwise, keep the host's IPv6 from leaving beside the
	// tunnel: route it into the TUN, where the client refuses it and
	// applications fall back to IPv4, or, with route.ipv6 = "tunnel", carries
	// it. The route is the same one.
	if blockIPv6(doc) || carryIPv6(doc) {
		if undo, err := routes.SinkIPv6(); err != nil {
			if leak := ipv6Leak(err, dev.Name(), netcfg.IPv6WayOut); leak != nil {
				anew.Fatalf("yamabiko: %v", leak)
			}
			log.Printf("yamabiko: IPv6 is not kept off the physical interface (%v); this host has no IPv6 way out, so none bypasses the tunnel", err)
		} else {
			defer undo()
			if carryIPv6(doc) {
				log.Printf("yamabiko: IPv6 (%s) goes through the tunnel, from %v; what goes direct goes by IPv4", netcfg.GlobalIPv6, own6.Addr())
			} else {
				log.Printf("yamabiko: IPv6 (%s) is refused while the tunnel is up; route.ipv6 = \"direct\" lets it bypass the tunnel instead", netcfg.GlobalIPv6)
			}
		}
	}
	// And names must resolve through the tunnel, or a wrong answer from the
	// local resolver is all the tunnel ever gets to connect to.
	var undoDNS func() // nil: the system's resolvers are as they were
	defer func() {
		if undoDNS != nil {
			undoDNS()
		}
	}()
	begin(func(d *conf.Doc) error {
		to := dnsOrNone(d)
		if len(to) > 0 { // in the place of those before, with no moment without
			undo, err := netcfg.SetupDNS(dev.Name(), to)
			if err != nil {
				log.Printf("yamabiko: DNS is left as the system has it (%v); names resolve through the tunnel only if the system's resolver is an address routed into it", err)
				return nil
			}
			undoDNS = undo
			log.Printf("yamabiko: DNS via the tunnel: %v (dns = [] leaves the system's resolvers alone)", to)
			return nil
		}
		if desk != nil {
			log.Printf("yamabiko: names: dns = [] leaves the system's resolvers as they are; names are sorted only for questions asked of a resolver the tunnel carries")
		}
		if undoDNS != nil && runtime.GOOS == "windows" {
			return errAtStart // they are the adapter's, and go with it
		} else if undoDNS != nil {
			undoDNS()
			undoDNS = nil
		}
		return nil
	}, "dns")
	if desk != nil {
		go keepLists(ctx, listKeeper{cfgPath: path, desk: desk}) // lists named by their addresses, fetched now that names resolve
	}
	// A gateway for the devices at home: those that use this machine as their
	// gateway go into the tunnel, or out directly, as this machine's own
	// traffic does, their DNS through the names desk.
	setGateway, endGateway := renewed(func(d *conf.Doc) (func(), error) {
		if !d.Bool("gateway.enabled", false) {
			return nil, nil
		}
		undo, err := setupLANGateway(d, dev.Name(), tunAddr, desk, routes.Out)
		if err != nil {
			return nil, fmt.Errorf("gateway: %v", err)
		}
		return undo, nil
	})
	defer endGateway()
	begin(setGateway, ofGateway...)
	defer eff.end()

	<-ctx.Done()
	waitDesk() // its resolvers' connections close while the routes still stand
	waitWires(live.transports()...)
}

// parseExits builds the ordered exit list from the config: either `exits`
// ("name=host:port" entries) or a plain `server` (scalar/array; name = addr).
// If `active` names one of them, it is moved first so the client starts there.
func parseExits(d *conf.Doc) (names []string, addrs []*net.UDPAddr, err error) {
	type ex struct{ name, addr string }
	var list []ex
	if d.Has("exits") {
		for _, e := range d.Strs("exits") {
			name, addr, ok := strings.Cut(e, "=")
			name, addr = strings.TrimSpace(name), strings.TrimSpace(addr)
			if !ok || name == "" || addr == "" {
				return nil, nil, fmt.Errorf("exit %q must be name=host:port", e)
			}
			list = append(list, ex{name, addr})
		}
	} else {
		for _, s := range d.Strs("server") {
			if s = strings.TrimSpace(s); s != "" {
				list = append(list, ex{s, s}) // name = address
			}
		}
	}
	if noExit(d) {
		return nil, nil, nil
	}
	if len(list) == 0 {
		return nil, nil, fmt.Errorf(`no exits configured (set exits=["name=host:port",...] or server="host:port")`)
	}
	if active := configActive(d); active != "" {
		found := false
		for i := range list {
			if list[i].name == active {
				list[0], list[i] = list[i], list[0]
				found = true
				break
			}
		}
		if !found {
			return nil, nil, fmt.Errorf("active exit %q does not exist", active)
		}
	}
	for _, e := range list {
		a, rerr := serverAddr(e.addr)
		if rerr != nil {
			return nil, nil, fmt.Errorf("resolve exit %q (%s): %w", e.name, e.addr, rerr)
		}
		names = append(names, e.name)
		addrs = append(addrs, a)
	}
	return names, addrs, nil
}

// physicalInterface finds the interface index and name that currently reaches
// the internet — used to pin the native direct engine's sockets to the physical
// NIC. It must be called before the TUN becomes the default route. Returns
// index 0 if it cannot be determined.
func physicalInterface() (index int, name string) {
	c, err := net.Dial("udp", "8.8.8.8:80") // no packets sent; just picks a source
	if err != nil {
		return 0, ""
	}
	defer c.Close()
	local := c.LocalAddr().(*net.UDPAddr).IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return 0, ""
	}
	for _, ifc := range ifaces {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil && ip.Equal(local) {
				return ifc.Index, ifc.Name
			}
		}
	}
	return 0, ""
}

// defaultDNS are the resolvers the TUN adapter is given when the config names
// none: two public resolvers, which are cut out of the domestic networks
// (domesticCIDRs), so queries to them are routed into the tunnel.
var defaultDNS = []string{"1.1.1.1", "8.8.8.8"}

// dnsOrNone is dnsServers for a config already validated.
func dnsOrNone(d *conf.Doc) []netip.Addr {
	s, _ := dnsServers(d)
	return s
}

// dnsServers is the `dns` key: the resolvers to hand the TUN adapter. Unset means
// defaultDNS; an empty list leaves the system's DNS alone.
func dnsServers(d *conf.Doc) ([]netip.Addr, error) {
	raw := defaultDNS
	if d.Has("dns") {
		raw = d.Strs("dns")
	}
	var out []netip.Addr
	for _, s := range raw {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		a, err := parseIPv4ConfigAddr("dns", s, "")
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

const (
	routeIPv6Block  = "block"  // refuse IPv6 while the tunnel is up (the default)
	routeIPv6Direct = "direct" // leave IPv6 to the physical interface, outside the tunnel
	routeIPv6Tunnel = "tunnel" // carry it: tun-addr has the adapter's IPv6 address
)

// parseRouteIPv6 is the `route.ipv6` key.
func parseRouteIPv6(raw string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "", routeIPv6Block:
		return routeIPv6Block, nil
	case routeIPv6Direct, routeIPv6Tunnel:
		return v, nil
	default:
		return "", fmt.Errorf("route.ipv6 must be %q, %q or %q, got %q", routeIPv6Block, routeIPv6Direct, routeIPv6Tunnel, raw)
	}
}

func blockIPv6(d *conf.Doc) bool {
	v, _ := parseRouteIPv6(d.Str("route.ipv6", "")) // validated at startup
	return v == routeIPv6Block
}

func carryIPv6(d *conf.Doc) bool {
	v, _ := parseRouteIPv6(d.Str("route.ipv6", ""))
	return v == routeIPv6Tunnel
}

// ipv6Leak is why yamabiko does not start when the host's IPv6 could not be
// kept off the physical interface (sinkErr): the host sends IPv6 out by
// another interface than the tunnel's, and it would go beside the tunnel. A
// host with no IPv6 way out has nothing to keep in.
func ipv6Leak(sinkErr error, tun string, wayOut func(string) (string, bool)) error {
	if sinkErr == nil {
		return nil
	}
	via, ok := wayOut(tun)
	if !ok {
		return nil
	}
	if via == "" {
		via = "an interface outside the tunnel"
	}
	return fmt.Errorf("IPv6 cannot be kept off the physical interface (%v), and this host sends IPv6 out by %s: it would go beside the tunnel. route.ipv6 = \"direct\" lets it, knowingly", sinkErr, via)
}

// tunAddrs are the adapter's addresses, as validated: the IPv4 one and,
// where IPv6 is carried, the IPv6 one.
func tunAddrs(d *conf.Doc) (v4, v6 netip.Prefix) {
	raw := strings.TrimSpace(d.Str("tun-addr", ""))
	if raw == "" {
		raw = socksTunAddr
	}
	v4, v6, _ = netcfg.TunAddrs(raw)
	return v4, v6
}

// linkOnly drops what the system says to its adapter's link -- multicast, broadcasts, and
// what is for a link-local IPv6 address: nobody beyond the link can answer it, and an idle
// machine says it all the time.
type linkOnly struct{ own netip.Prefix }

func (l linkOnly) RouteOutbound(pkt []byte) bool {
	switch {
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		return pkt[24] != 0xff && (pkt[24] != 0xfe || pkt[25]&0xc0 != 0x80)
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		dst := [4]byte(pkt[16:20])
		last := l.own.Addr().As4()
		for i := l.own.Bits(); i < 32; i++ {
			last[i/8] |= 0x80 >> (i % 8)
		}
		return dst[0] < 224 && (dst != last || l.own.Bits() > 30)
	}
	return true
}

func (linkOnly) RouteInbound([]byte) bool { return true }

func parseIPv4ConfigAddr(key, raw, def string) (netip.Addr, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = def
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil || !addr.Is4() {
		return netip.Addr{}, fmt.Errorf("%s must be an IPv4 address, got %q", key, raw)
	}
	return addr, nil
}

const (
	yamabikoTransportUDP         = "udp"
	yamabikoTransportFakeTCP     = "faketcp"
	yamabikoTransportFakeTCPAuto = "faketcp-auto"
)

// oldTransport says what became of the TCP channel, if the configuration asks for it.
func oldTransport(d *conf.Doc) {
	const gone = "asks for the TCP channel, which is gone: UDP is used. Where UDP does not get through, make it faketcp-auto"
	if tp := strings.ToLower(strings.TrimSpace(d.Str("transport", ""))); tp == "tcp" || tp == "auto" {
		log.Printf("yamabiko: transport = %q %s", tp, gone)
	}
	for _, n := range d.Strs("nodes") {
		if strings.Contains(n, "transport=tcp") {
			_, name, _ := strings.Cut(n, "#")
			log.Printf("yamabiko: the link of node %q %s", name, gone)
		}
	}
}

func parseYamabikoTransport(raw string) (string, error) {
	tp := strings.ToLower(strings.TrimSpace(raw))
	if tp == "" {
		tp = yamabikoTransportUDP
	}
	switch tp {
	case yamabikoTransportUDP, yamabikoTransportFakeTCP, yamabikoTransportFakeTCPAuto:
		return tp, nil
	case "tcp", "auto": // the TCP channel of releases before 312 (oldTransport says so)
		return yamabikoTransportUDP, nil
	default:
		return "", fmt.Errorf("invalid transport %q (want udp, faketcp, or faketcp-auto)", raw)
	}
}

// configTransport is the config's transport as it is used, or as it stands where it is none.
func configTransport(d *conf.Doc) string {
	raw := d.Str("transport", "")
	if tp, err := parseYamabikoTransport(raw); err == nil {
		return tp
	}
	return raw
}

// configLook is the config's look: "quic", or "" for none (which may be written
// "none", as the panel's form does).
func configLook(d *conf.Doc) string {
	switch v := strings.ToLower(strings.TrimSpace(d.Str("look", ""))); v {
	case "none":
		return ""
	case "tls":
		if configTransport(d) == yamabikoTransportUDP {
			return "quic" // of the TCP channel, whose place UDP takes
		}
		return v
	default:
		return v
	}
}

// configLookName is the server name the config's look asks for. Without a look
// there is none, whatever the file keeps under look-name: the panel's form
// leaves what was typed there when the look is turned off.
func configLookName(d *conf.Doc) string {
	if configLook(d) == "" {
		return ""
	}
	return strings.TrimSpace(d.Str("look-name", ""))
}

func relayTransportForYamabiko(tp string) string {
	switch tp {
	case yamabikoTransportFakeTCP:
		return "faketcp"
	case yamabikoTransportFakeTCPAuto:
		return "auto"
	default:
		return "udp"
	}
}

// findConfig looks for yamabiko.toml in the cwd, then /etc/tsubasa.
func findConfig() string {
	for _, p := range []string{"yamabiko.toml", "/etc/tsubasa/yamabiko.toml"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
