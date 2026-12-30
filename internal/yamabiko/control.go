// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/anew"
	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/link"
	"github.com/AFK-in-RL/tsubasa/local"
	"github.com/AFK-in-RL/tsubasa/metrics"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/subscribe"
	"github.com/AFK-in-RL/tsubasa/version"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/localtime"
	"github.com/AFK-in-RL/yamabiko/internal/names"
	"github.com/AFK-in-RL/yamabiko/internal/qr"
)

// nodeStat is one node's probe result (GET /nodes).
type nodeStat struct {
	Name      string `json:"name"`
	Server    string `json:"server"`
	Transport string `json:"transport"`
	RTTms     int64  `json:"rtt_ms"`
	OK        bool   `json:"ok"`
}

// connView is one row of the live connections table (GET /connections).
type connView struct {
	Proto  string `json:"proto"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
	PID    uint32 `json:"pid"`
	App    string `json:"app"`
}

// runControl starts yamabiko's local control plane (and the seed of its GUI): a
// small HTTP server exposing status, seamless exit switching, and metrics.
//
//	GET  /            -> JSON status (active exit, exits, path stats)
//	GET  /status      -> same
//	POST /switch?exit=NAME -> seamlessly switch the exit, returns new status; without a
//	                    name, where the config has no exit of its own, begin anew by none (202)
//	GET  /metrics     -> Prometheus text
//	GET  /healthz     -> "ok"
//
// checkTargets is every exit the configuration names, as something /nodes can
// try: the `nodes` links, each with its own settings, or failing those the
// `exits` (or `server`) list, which share the file's. valid[i] is false for a
// link that does not parse: its place in the answer is kept, empty.
func checkTargets(d *conf.Doc) (targets []subscribe.Node, valid []bool, err error) {
	uris := d.Strs("nodes")
	if len(uris) > maxConfiguredNodes {
		return nil, nil, fmt.Errorf("nodes exceeds limit of %d", maxConfiguredNodes)
	}
	if len(uris) > 0 {
		targets, valid = make([]subscribe.Node, len(uris)), make([]bool, len(uris))
		for i, uri := range uris {
			if n, perr := subscribe.ParseURI(uri); perr == nil {
				targets[i], valid[i] = n, true
			}
		}
		return targets, valid, nil
	}
	var exits []string
	if d.Has("exits") {
		exits = d.Strs("exits")
	} else {
		for _, s := range d.Strs("server") {
			exits = append(exits, s+"="+s) // its address is its name
		}
	}
	if len(exits) > maxConfiguredNodes {
		return nil, nil, fmt.Errorf("exits exceeds limit of %d", maxConfiguredNodes)
	}
	for _, e := range exits {
		name, addr, ok := strings.Cut(e, "=")
		name, addr = strings.TrimSpace(name), strings.TrimSpace(addr)
		targets = append(targets, subscribe.Node{
			Name: name, Server: addr,
			Transport:  configTransport(d),
			Obfs:       d.Bool("obfs.enabled", false),
			ObfsPrefix: d.Str("obfs.prefix", ""),
			SNI:        configLookName(d),
			Look:       configLook(d),
		})
		valid = append(valid, ok && name != "" && addr != "")
	}
	return targets, valid, nil
}

// pathsJSON is the status entry for a session with several paths: for each,
// whether this end sends the session's traffic on it and the other end does
// (active_in), what each of those ways loses (loss, loss_in), and the round
// trip it has measured there. loss is absent until there is a figure.
func pathsJSON(paths []link.PathStat) []map[string]any {
	out := make([]map[string]any, len(paths))
	for i, p := range paths {
		e := map[string]any{"id": p.ID, "active": p.CarriesOut(), "dead": p.Dead, "rtt_ms": p.MinRTT.Milliseconds(), "sent": p.Sent, "received": p.Recv}
		if p.Known {
			e["loss"] = p.Loss
		}
		if p.InKnown {
			e["loss_in"] = p.LossIn
		}
		if p.CarriesIn() {
			e["active_in"] = true
		}
		out[i] = e
	}
	return out
}

// It returns a stop func. The listener is bound synchronously so a bad addr
// fails fast. quit, when there is one, ends yamabiko as an interrupt would
// (POST /quit): the panel has no other way to stop a core it started with
// rights it does not have itself.
func runControl(addr string, cli relay.Transport, exits []string, cfgPath string, apps *appsRouter, desk *names.Desk, quit func()) (stop func(), where string, err error) {
	return serveControl(addr, cfgPath, newControl(cli, exits, cfgPath, apps, desk, quit))
}

// serveControl has control answer at addr: all of it at a socket file, and at an address and port
// what may be looked at, with the rest at the file beside the configuration then.
func serveControl(addr, cfgPath string, control http.Handler) (stop func(), where string, err error) {
	ln, where, err := controlListen(addr, cfgPath)
	if err != nil {
		return nil, "", err
	}
	doors, open := []net.Listener{ln}, lookable
	if !strings.HasPrefix(addr, "unix:") {
		if file, at, err := controlListen(socketOf(cfgPath), cfgPath); err != nil {
			open = []string{"/"} // or nobody could drive it
			log.Printf("yamabiko: control: anybody on this machine can drive yamabiko at %s, for there is no socket file to do it by: %v", addr, err)
		} else {
			doors, where = append(doors, file), at+", and to look at "+where
		}
	}
	return answers(local.Guard(control, open...), cfgPath, doors...), where, nil
}

// answers has h answer at each of doors, until it is stopped.
func answers(h http.Handler, cfgPath string, doors ...net.Listener) (stop func()) {
	watched, unwatch := context.WithCancel(context.Background())
	if cfgPath != "" {
		watchConfig(watched, cfgPath)
	}
	srv := &http.Server{
		Handler:           h,
		BaseContext:       func(net.Listener) context.Context { return watched },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second, // subscription fetch is bounded to 15s
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	for _, ln := range doors {
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("yamabiko: control server stopped: %v", err)
			}
		}()
	}
	return func() {
		unwatch() // a question that waits for news is not waited for
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		for _, ln := range doors {
			ln.Close() // and a socket's file with it, now: Serve may not have begun to close it
		}
	}
}

// newControl is the control plane without its listener: what answers the
// requests. A run with no address to listen on -- inside a phone's VPN
// service, where another application could reach a local port -- asks it
// directly (Tunnel.Control).
func newControl(cli relay.Transport, exits []string, cfgPath string, apps *appsRouter, desk *names.Desk, quit func()) http.Handler {
	var configMu sync.Mutex // serializes config read-modify-write operations
	var eff *effect
	if c, ok := cli.(interface{ inEffect() *effect }); ok {
		eff = c.inEffect()
	}
	beside := cfgPath // the lists of the rules are found beside it
	if cfgPath == "" && eff != nil {
		beside = eff.beside
	}
	_, elsewhere := cli.(runsElsewhere)
	valid := func(d *conf.Doc) error {
		err := validateYamabikoDoc(d)
		if err == nil && elsewhere { // with an adapter of the system's
			_, err = prepareForSystem(d)
		}
		return err
	}
	status := func() map[string]any {
		active, exits, twins := "", exits, map[string]string(nil)
		if i := cli.ActiveServer(); i >= 0 && i < len(exits) {
			active = exits[i]
		}
		if l, ok := cli.(*liveClient); ok {
			active = l.ActiveExit()
			exits, twins = l.all()
		}
		m := map[string]any{
			"active":  active,
			"version": version.Version,
			"exits":   exits,
			"stats":   metrics.Snapshot(cli.Stats(), cli.Hops()),
		}
		if len(twins) > 0 {
			m["machines"] = twins // the exits of the config that are machines of the network, and their names there
		}
		if serviceRun.user != "" {
			m["service"] = map[string]bool{"auto": serviceRun.auto.Load()}
		}
		// Until the first session is up: whose, and what came of the last try.
		if w, ok := cli.(interface {
			Waiting() (name, problem string, waiting bool)
		}); ok {
			if name, problem, waiting := w.Waiting(); waiting {
				m["waiting"] = map[string]string{"name": name, "problem": problem}
			}
		}
		if p, ok := cli.(interface{ Paths() []link.PathStat }); ok {
			if paths := p.Paths(); len(paths) > 1 {
				m["paths"] = pathsJSON(paths)
			}
		}
		apps.status(m)
		if eff != nil { // what is saved and not in effect: until yamabiko starts again, or for a reason
			left := *eff.left.Load()
			if b, ok := cli.(interface{ Behind() string }); ok && left.problem == "" {
				left.problem = b.Behind()
			}
			m["settings"] = map[string]any{"restart": append([]string{}, left.restart...), "problem": left.problem}
		}
		if desk != nil {
			m["names"] = desk.Snapshot()
		}
		if f, ok := cli.(interface{ Finishing() []map[string]any }); ok {
			if old := f.Finishing(); len(old) > 0 {
				m["finishing"] = old // exits or nodes moved from, their connections finishing there
			}
		}
		if lv, ok := cli.(interface{ Lanes() []laneView }); ok {
			if lanes := lv.Lanes(); len(lanes) > 0 {
				m["lanes"] = lanes // each lane, the node it is set to and how that node is doing
			}
		}
		if sv, ok := cli.(interface{ Servers() []serverView }); ok {
			m["servers"] = sv.Servers() // each client that runs, and its session's paths
		} else if s := scoreOf(cli); s != nil {
			m["score"] = s // of the one server a proxy has
		}
		return m
	}
	// takesRules has the run go by the rules of a config just written, at once.
	// It returns what to add to the answer.
	takesRules := func(d *conf.Doc) string {
		rulesMu.Lock()
		defer rulesMu.Unlock()
		rs, others, err := takeRules(d, beside, apps, desk, true)
		if apps != nil {
			apps.scriptsAre(err)
		}
		if err != nil {
			return "; the rules were NOT applied: " + err.Error()
		}
		select { // the doorbell of the lists: one named by an address is fetched now, not at the next look
		case listsPoke <- struct{}{}:
		default:
		}
		// The lanes with the rules that name them: a lane that is new is
		// closed until its node answers, one set to another node moves there
		// once it does.
		if l, ok := cli.(*liveClient); ok {
			l.setLanes(rs.lanes, rs.routing(apps, desk))
			if moved := apps.moved(); moved != nil {
				l.beginAgain(moved)
			}
		}
		if !others {
			return "" // the same rules: nothing to say, nothing disturbed
		}
		return "; the rules about names took effect at once"
	}
	if apps != nil {
		apps.reread = func() {
			d, err := (*conf.Doc)(nil), error(nil)
			if eff != nil {
				d = eff.now()
			} else if d, err = conf.ParseFile(cfgPath); err != nil {
				return
			}
			if err = checkRules(d, beside); err != nil {
				apps.scriptsAre(err)
				return
			}
			log.Printf("yamabiko: a script of the rules is another now%s", takesRules(d))
		}
	}
	// takes has the run go by a configuration that was just written, and says what came of it.
	takes := func(w http.ResponseWriter, d *conf.Doc) string {
		if elsewhere { // what goes by it is given it by whoever keeps the file, and says itself
			return ""
		}
		if eff == nil {
			return ": restart yamabiko to go by it" + takesRules(d)
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute)) // it may be thousands of routes
		left := eff.take(d)
		note := ": in effect"
		if len(left.restart) > 0 {
			note = ": in effect, but once yamabiko starts again for " + strings.Join(left.restart, ", ")
		}
		if left.problem != "" {
			note += "; not as saved: " + left.problem
		}
		return note + takesRules(d)
	}
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = io.WriteString(w, metrics.Prometheus(cli.Stats(), cli.Hops()))
	})
	mux.HandleFunc("/switch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := r.URL.Query().Get("exit")
		// ?lane= sets that lane to the node, and not the exit in use.
		if lane := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lane"))); lane != "" {
			if elsewhere {
				configMu.Lock()
				defer configMu.Unlock()
				if err := setLaneInConfig(cfgPath, lane, name); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				w.WriteHeader(http.StatusAccepted)
				return
			}
			lm, ok := cli.(laneMover)
			if !ok {
				http.Error(w, "this run has no lanes", http.StatusBadRequest)
				return
			}
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(liveStartTimeout + 10*time.Second))
			res, err := lm.MoveLane(lane, name)
			switch {
			case errors.Is(err, errUnknownLane):
				http.Error(w, "unknown lane "+lane, http.StatusBadRequest)
				return
			case errors.Is(err, errUnknownTarget):
				http.Error(w, "unknown exit "+name, http.StatusBadRequest)
				return
			case err != nil:
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			if !res.Already && cfgPath != "" {
				configMu.Lock()
				perr := setLaneInConfig(cfgPath, lane, name) // the next run has it there too
				configMu.Unlock()
				if perr != nil {
					log.Printf("yamabiko: lane %q is on %q, but the config still sets it elsewhere: %v", lane, name, perr)
				}
			}
			m := status()
			m["moved"] = res
			writeJSON(w, m)
			return
		}
		if l, ok := cli.(*liveClient); ok && name == "" && cfgPath == "" && l.Leave() { // a phone's (RunTunnel): its system is told
			writeJSON(w, status())
			return
		}
		// A run that can move does so without a restart: the new exit or node
		// is reached beside the one in use, and taken only once it answers.
		if mv, ok := cli.(mover); ok {
			// A move waits up to liveStartTimeout for the new session: the
			// answer may come later than the server's usual write timeout.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(liveStartTimeout + 10*time.Second))
			res, err := mv.Move(name)
			if err == nil {
				if res.Node && !res.Already && cfgPath != "" {
					configMu.Lock()
					_, _, perr := startOnNode(cfgPath, name) // the next run starts there too
					configMu.Unlock()
					if perr != nil {
						log.Printf("yamabiko: moved to %q, but the config still names the old node: %v", name, perr)
					}
				}
				m := status()
				m["moved"] = res
				writeJSON(w, m)
				return
			}
			if !errors.Is(err, errUnknownTarget) {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
		idx := -1
		for i, n := range exits {
			if n == name {
				idx = i
				break
			}
		}
		if idx < 0 {
			// Not an exit this run can move to. A node in the config is one
			// the next run can start on: nodes each have their own password
			// and transport, so moving between them is a restart. Record the
			// choice and say that it waits for one (202).
			if cfgPath == "" || goesInside(name) && !elsewhere {
				http.Error(w, "unknown exit "+name, http.StatusBadRequest)
				return
			}
			configMu.Lock()
			defer configMu.Unlock()
			note, code, err := startOnNode(cfgPath, name)
			if err != nil {
				http.Error(w, err.Error(), code)
				return
			}
			if name == "" && thisRun != nil { // the end of a run undoes what an exit had it do to the system
				note = "yamabiko begins anew, without an exit"
				thisRun.Soon("no exit is to be used")
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, note)
			return
		}
		if err := cli.SwitchTo(idx); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, status())
	})
	mux.HandleFunc("/config", func(w http.ResponseWriter, r *http.Request) {
		if cfgPath == "" {
			http.Error(w, "no config file (yamabiko was started without -config)", http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			b, err := os.ReadFile(cfgPath)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write(b)
		case http.MethodPost:
			b, err := readLimited(r.Body, 1<<20)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			d, err := conf.Parse(b) // validate before persisting
			if err == nil {
				err = valid(d)
			}
			if err == nil {
				err = checkRules(d, beside)
			}
			if err != nil {
				http.Error(w, "invalid config: "+err.Error(), http.StatusBadRequest)
				return
			}
			if tries(w, r, b) {
				return
			}
			// The write and the reload under one lock: two saves at once leave
			// the desk on the rules of the file that won.
			configMu.Lock()
			err = conf.Replace(cfgPath, b, 0o600)
			note := ""
			if err == nil {
				note = takes(w, d)
			}
			configMu.Unlock()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintf(w, "saved %d bytes to %s%s", len(b), cfgPath, note)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	// formed is the configuration that the fields of a form make, which it is asked to save or to try. The
	// caller holds configMu.
	formed := func(w http.ResponseWriter, r *http.Request) (toml string, d *conf.Doc, ok bool) {
		no := func(code int, err error) (string, *conf.Doc, bool) {
			http.Error(w, err.Error(), code)
			return "", nil, false
		}
		b, err := readLimited(r.Body, 1<<20)
		if err != nil {
			return no(http.StatusBadRequest, err)
		}
		var f cfgFields
		if err := decodeJSONStrict(b, &f); err != nil {
			return no(http.StatusBadRequest, fmt.Errorf("bad JSON: %v", err))
		}
		existing, err := conf.ParseFile(cfgPath)
		if err != nil {
			return no(http.StatusInternalServerError, fmt.Errorf("read existing config: %v", err))
		}
		pw := existing.Str("password", "")
		if f.Password != "" {
			pw = f.Password
		}
		if f.NodeSpecs != nil {
			f.Nodes = nodeLinks(*f.NodeSpecs, existing.Strs("nodes"), f.Nodes)
		}
		toml = composeTOML(f, pw)
		if d, err = conf.Parse([]byte(toml)); err != nil {
			return no(http.StatusInternalServerError, fmt.Errorf("composed config invalid: %v", err))
		}
		if err = valid(d); err == nil {
			err = checkRules(d, beside)
		}
		if err != nil {
			return no(http.StatusBadRequest, fmt.Errorf("composed config invalid: %v", err))
		}
		return toml, d, true
	}
	mux.HandleFunc("/config/fields", func(w http.ResponseWriter, r *http.Request) {
		if cfgPath == "" {
			http.Error(w, "no config file (started without -config)", http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			d, err := conf.ParseFile(cfgPath)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			f := fieldsFromDoc(d)
			f.LookCut = slices.Sorted(maps.Keys(sites.Cut()))
			writeJSON(w, f)
		case http.MethodPost:
			configMu.Lock()
			defer configMu.Unlock()
			toml, d, ok := formed(w, r)
			if !ok {
				return
			}
			if tries(w, r, []byte(toml)) {
				return
			}
			if err := conf.Replace(cfgPath, []byte(toml), 0o600); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			note := takes(w, d)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprintf(w, "saved %d bytes to %s%s", len(toml), cfgPath, note)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	if cfgPath == "" && eff != nil {
		// The configuration is kept by the program that this run is part of, which hands on one that has
		// changed. Nothing is written.
		mux.HandleFunc("POST /take", func(w http.ResponseWriter, r *http.Request) {
			b, err := readLimited(r.Body, 1<<20)
			var d *conf.Doc
			if err == nil {
				d, err = conf.Parse(b)
			}
			if err == nil {
				err = valid(d)
			}
			if err != nil {
				http.Error(w, "invalid config: "+err.Error(), http.StatusBadRequest)
				return
			}
			configMu.Lock()
			defer configMu.Unlock()
			_, _ = io.WriteString(w, strings.TrimPrefix(takes(w, d), ": "))
		})
	}
	// GET: the subscription the config remembers. POST: fetch it (?url= or the
	// body names it; with neither, the remembered one is fetched again) and
	// replace the nodes it gave before with the ones it gives now.
	mux.HandleFunc("/subscription", func(w http.ResponseWriter, r *http.Request) {
		if cfgPath == "" {
			http.Error(w, "no config file (started without -config)", http.StatusNotFound)
			return
		}
		if r.Method == http.MethodGet {
			configMu.Lock()
			d, err := conf.ParseFile(cfgPath)
			configMu.Unlock()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, map[string]any{
				"url":     d.Str("subscription.url", ""),
				"updated": d.Str("subscription.updated", ""),
				"nodes":   len(d.Strs("subscription.nodes")),
			})
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		url := strings.TrimSpace(r.URL.Query().Get("url"))
		if url == "" {
			b, err := readLimited(r.Body, 4096)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			url = strings.TrimSpace(string(b))
		}
		if url == "" {
			configMu.Lock()
			d, err := conf.ParseFile(cfgPath)
			configMu.Unlock()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			url = strings.TrimSpace(d.Str("subscription.url", ""))
		}
		if url == "" {
			http.Error(w, "no subscription to fetch: name one with ?url= or in the request body", http.StatusBadRequest)
			return
		}
		nodes, err := subscribe.Fetch(r.Context(), url)
		if err != nil {
			http.Error(w, "fetch: "+err.Error(), http.StatusBadGateway)
			return
		}
		configMu.Lock()
		defer configMu.Unlock()
		d, err := conf.ParseFile(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		before := len(d.Strs("nodes"))
		f, dropped := applySubscription(d, url, nodes, time.Now())
		toml := composeTOML(f, d.Str("password", ""))
		d2, err := conf.Parse([]byte(toml))
		if err != nil {
			http.Error(w, "composed config invalid: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err := valid(d2); err != nil {
			http.Error(w, "composed config invalid: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := conf.Replace(cfgPath, []byte(toml), 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		note := fmt.Sprintf("%d nodes from the subscription, %d in all (%d before)%s",
			len(nodes), len(f.Nodes), before, takes(w, d2))
		if dropped != "" {
			note += fmt.Sprintf(". The exit to start on, %q, is no longer listed: yamabiko will start on the first node", dropped)
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, note)
	})
	mux.HandleFunc("/connections", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		t, err := procmatch.New().Read()
		if err != nil {
			http.Error(w, "refresh process connections: "+err.Error(), http.StatusInternalServerError)
			return
		}
		flows := t.All()
		out := make([]connView, 0, len(flows))
		for _, f := range flows {
			remote := ""
			if f.Proto == procmatch.TCP {
				remote = fmt.Sprintf("%s:%d", f.RemoteIP, f.RemotePort)
			}
			out = append(out, connView{
				Proto:  f.Proto.String(),
				Local:  fmt.Sprintf("%s:%d", f.LocalIP, f.LocalPort),
				Remote: remote,
				PID:    f.Process.PID,
				App:    f.Process.Name,
			})
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/flows", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		fv, ok := cli.(interface {
			Flows() []flowView
			FlowNews() *news.News
		})
		if !ok {
			http.Error(w, "this run keeps no book of its connections", http.StatusNotFound)
			return
		}
		// What goes by the system's routes alone nobody tells of.
		answer(w, r, fv.FlowNews(), 2*time.Second, func() map[string]any {
			return map[string]any{"flows": fv.Flows()}
		})
	})
	mux.HandleFunc("/flows/cut", func(w http.ResponseWriter, r *http.Request) {
		c, ok := cli.(interface{ CutFlows(name string) int })
		name := r.URL.Query().Get("name")
		switch {
		case r.Method != http.MethodPost:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case !ok || name == "":
			http.Error(w, "name= says whose connections to close", http.StatusBadRequest)
		default:
			writeJSON(w, map[string]int{"closed": c.CutFlows(name)})
		}
	})
	mux.HandleFunc("/nodes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var d *conf.Doc
		var err error
		switch {
		case cfgPath != "":
			d, err = conf.ParseFile(cfgPath)
		case eff != nil:
			d = eff.now()
		default:
			http.Error(w, "no config file", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		targets, valid, err := checkTargets(d)
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		if elsewhere || cfgPath == "" { // a phone's
			overUDP(targets)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		out := make([]nodeStat, len(targets))
		type probeJob struct {
			i int
			n subscribe.Node
		}
		jobs := make(chan probeJob)
		var wg sync.WaitGroup
		workers, times := min(len(targets), 16), 3 // a path may hold one packet up by as much again: the least of three is how far it is
		if len(targets) > workers {
			times = 1
		}
		globalPassword := configPassword(d)
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobs {
					n := job.n
					// Under TCP headers too it is asked over UDP, which a server commonly takes
					// beside: a check is not to load a driver. One that does not answer so may
					// be there all the same.
					if n.Transport != yamabikoTransportUDP && n.Look != "" {
						continue
					}
					password := n.Password
					if password == "" {
						password = globalPassword
					}
					if password == "" || ctx.Err() != nil { // a key not yet derived costs a fraction of a second: not past the deadline
						continue
					}
					pcfg := relay.Config{PSK: pskFor(password), MaxWire: 1452, Obfs: n.Obfs, Control: probeControl, Hellos: &hellos, Sites: &sites}
					if n.Look != "" { // the node takes sessions from the look's handshake alone
						pcfg.Look, pcfg.LookName, pcfg.Obfs, pcfg.TwoKeys = n.Look, n.SNI, false, n.Hello == "browser"
					}
					for range times {
						var rtt time.Duration
						var err error
						if n.Via != "" {
							// Through its chain, as the client goes: the first relay
							// under the chain's key, the server under its own.
							var first *net.UDPAddr
							if first, err = net.ResolveUDPAddr("udp", n.Server); err == nil {
								hop := pcfg
								hop.PSK = pskFor(n.Via)
								rtt, err = relay.ProbeVia(ctx, first, hop, pcfg)
							}
						} else {
							rtt, err = relay.Probe(ctx, n.Server, pcfg)
						}
						if err != nil {
							break
						}
						if o := &out[job.i]; !o.OK || rtt.Milliseconds() < o.RTTms {
							o.RTTms, o.OK = rtt.Milliseconds(), true
						}
					}
				}
			}()
		}
		for i, n := range targets {
			if !valid[i] {
				continue
			}
			out[i] = nodeStat{Name: n.Name, Server: n.Server, Transport: n.Transport}
			jobs <- probeJob{i: i, n: n}
		}
		close(jobs)
		wg.Wait()
		writeJSON(w, append(out, theNode.Load().stats()...))
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if requireGET(w, r) {
			answer(w, r, &sessionNews, 0, status)
		}
	})
	mux.Handle("/logs", coreLog)
	// GET /names: the desk's counters and what became of the names seen lately.
	mux.HandleFunc("/names", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		if desk == nil {
			writeJSON(w, map[string]any{"enabled": false})
			return
		}
		answer(w, r, &desk.News, 0, func() map[string]any {
			return map[string]any{"enabled": true, "stats": desk.Snapshot(), "recent": desk.Recent()}
		})
	})
	// GET /names/try?name=N: which way a name would go and why, asking nobody.
	mux.HandleFunc("/names/try", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if desk == nil {
			http.Error(w, "the names desk is off", http.StatusNotFound)
			return
		}
		if name == "" {
			http.Error(w, "name= is missing", http.StatusBadRequest)
			return
		}
		verdict, by := desk.Try(name)
		writeJSON(w, map[string]string{"name": name, "verdict": verdict, "by": by})
	})
	// GET /route/try?host=N&addr=A&port=P&udp=1&app=X&device=D&time=21:30 (approute.Case; name= is host=): where such a
	// connection would go, and by which rule, asking nobody. POST, with the fields of a form (/config/fields): where it
	// would if they were saved.
	mux.HandleFunc("/route/try", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && !requireGET(w, r) {
			return
		}
		l, ok := cli.(*liveClient)
		if !ok || apps == nil || r.Method == http.MethodPost && cfgPath == "" {
			http.Error(w, "this run goes by no rules", http.StatusNotFound)
			return
		}
		q := r.URL.Query()
		if q.Has("name") {
			q.Set("host", q.Get("name"))
			q.Del("name")
		}
		for word := range q {
			if !slices.Contains(approute.CaseWords, word) {
				http.Error(w, fmt.Sprintf("%s= says nothing of a connection; there are %s", word, strings.Join(approute.CaseWords, ", ")), http.StatusBadRequest)
				return
			}
		}
		f, known, at, err := approute.Case(func(word string) string { return strings.TrimSpace(q.Get(word)) }, localtime.Of(time.Now()))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rs := apps.inForce()
		var d *conf.Doc
		if r.Method == http.MethodPost {
			configMu.Lock()
			_, d, ok = formed(w, r)
			configMu.Unlock()
			if !ok {
				return
			}
			if rs, err = readRules(d, beside, true); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			far := l.far()
			rs.who.Exits = func(way string) (time.Duration, bool, bool) {
				rtt, up, _ := far.of(way)
				return rtt, up || l.exitOf(way) == "", true // of one that is none yet it is taken that it will answer
			}
			if apps.asks != nil {
				rs.who.Said = apps.asks.answer
			}
		}
		way, printed := apps.try(rs, d, f, known, at)
		exit := ""
		switch way.To {
		case approute.Direct, approute.Block, approute.Ask:
		case approute.Wait:
			way.Failed = "it waits for the first answer of a server"
		default:
			lane := laneOfWay(way)
			exit = l.exitOf(lane)
			if on := rs.lanes[lane]; d != nil && len(on) == 1 {
				exit = on[0]
			} else if d != nil && len(on) > 1 && !slices.Contains(on, exit) {
				exit = "" // which is the nearest is known once it runs
			}
		}
		// line is that of a script where it says so, and printed what it has printed.
		writeJSON(w, map[string]any{"way": way.To, "by": way.By, "exit": exit, "problem": way.Failed, "line": way.Line, "at": at.Format("2006-01-02 15:04 -07:00"), "printed": append([]string{}, printed...)})
	})
	mux.HandleFunc("/asks", apps.asksHandler)
	mux.HandleFunc("/service", serviceHandler)
	meshHandlers(mux, &configMu)
	new(afar).handle(mux)
	if thisRun != nil {
		thisRun.Handle(mux, nil)
	}
	var quitOnce sync.Once
	// The devices that may use the SOCKS/HTTP proxy from the local network:
	// GET lists the keys with the links a device imports them by, POST
	// ?name=N makes one, DELETE ?name=N revokes one. A SOCKS-mode run takes
	// the change within seconds; the config file is kept as it is but for
	// the key's line.
	mux.HandleFunc("/socks/keys", func(w http.ResponseWriter, r *http.Request) {
		if cfgPath == "" {
			http.Error(w, "no config file", http.StatusNotFound)
			return
		}
		name, err := r.URL.Query().Get("name"), error(nil)
		configMu.Lock()
		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			_, err = addSocksKey(cfgPath, name)
		case http.MethodDelete:
			err = removeSocksKey(cfgPath, name)
		default:
			configMu.Unlock()
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		configMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		see := func() (map[string]any, error) {
			configMu.Lock()
			defer configMu.Unlock()
			d, err := conf.ParseFile(cfgPath)
			if err != nil {
				return nil, err
			}
			keys := socksKeys(d)
			list := make([]map[string]any, 0, len(keys))
			for _, n := range slices.Sorted(maps.Keys(keys)) {
				list = append(list, map[string]any{"name": n, "links": socksLinks(d, n, keys[n])})
			}
			return map[string]any{"listen": proxyListen(d), "keys": list}, nil
		}
		last, err := see()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		answer(w, r, &configNews, 0, func() map[string]any {
			if now, err := see(); err == nil { // one that cannot be read just now is as it was
				last = now
			}
			return last
		})
	})
	// GET /socks/qr?name=N&i=K: the K-th link of the key N as a QR code (PNG).
	mux.HandleFunc("/socks/qr", func(w http.ResponseWriter, r *http.Request) {
		if !requireGET(w, r) {
			return
		}
		d, err := conf.ParseFile(cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		name := r.URL.Query().Get("name")
		key, ok := socksKeys(d)[name]
		i, _ := strconv.Atoi(r.URL.Query().Get("i"))
		links := socksLinks(d, name, key)
		if !ok || i < 0 || i >= len(links) {
			http.Error(w, "no such key or link", http.StatusNotFound)
			return
		}
		drawQR(w, links[i])
	})
	// POST /qr: the text it is sent, an invitation, as a QR code (PNG).
	mux.HandleFunc("POST /qr", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<10))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		drawQR(w, string(b))
	})
	mux.HandleFunc("/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if quit == nil {
			http.Error(w, "this yamabiko cannot be stopped through the control plane", http.StatusNotImplemented)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "stopping\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		quitOnce.Do(func() {
			log.Printf("yamabiko: stopping, asked through the control plane")
			go quit()
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if requireGET(w, r) {
			writeJSON(w, status())
		}
	})

	return mux
}

// tries is of a configuration sent with try=: this yamabiko begins again with it, on trial
// until somebody says that it stays (anew.Run). false: it was not to be tried.
func tries(w http.ResponseWriter, r *http.Request, config []byte) bool {
	if !r.URL.Query().Has("try") {
		return false
	}
	if thisRun == nil {
		http.Error(w, "this yamabiko is part of another program, and does not begin again by itself", http.StatusNotImplemented)
		return true
	}
	trial, err := thisRun.Try(string(config))
	anew.Say(w, map[string]any{"trial_ms": trial.Milliseconds()}, err)
	return true
}

func decodeJSONStrict(b []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("request body exceeds %d bytes", max)
	}
	return b, nil
}

// drawQR answers with a text as a QR code.
func drawQR(w http.ResponseWriter, text string) {
	c, err := qr.Encode([]byte(text))
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	b, err := c.PNG(8, 4)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func requireGET(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}
