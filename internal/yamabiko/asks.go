// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netstack"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// What is asked about before it is made (approute.Ask). A line of route.rules says of which connections, and
// whoever looks answers: the panel, or yamabiko -ask in a terminal. It is asked once for a program and a site.
// What was said is kept, and holds until something else is.
//
// A TCP connection that waits has begun as far as its program can tell (asksFirst), so that it waits for
// as long as that has the patience, and not as the system has, which on Windows is 21 seconds. What it
// sends meanwhile is under backpressure; what goes as packets is lost. Nothing else waits, or is looked
// at for it.

// asks is what is asked, and what was said.
type asks struct {
	path string // the file that it is kept in; "": it is not
	said atomic.Pointer[map[approute.Wish]said]
	news news.News // the doorbell of what waits: something was said
	look news.News // and that of who looks: or something is asked, or more or fewer wait

	mu   sync.Mutex
	open map[approute.Wish]*question
	held int
}

type said struct {
	approute.Wish
	Yes bool      `json:"yes"`
	At  time.Time `json:"at"`
}

// question is a wish of which nothing was said yet, by the first connection that had it.
type question struct {
	approute.Wish
	By     string `json:"by"` // the line
	Host   string `json:"host,omitempty"`
	Port   uint16 `json:"port"`
	UDP    bool   `json:"udp,omitempty"`
	App    string `json:"app,omitempty"`
	Exe    string `json:"exe,omitempty"`
	Script string `json:"script,omitempty"`
	AtMS   int64  `json:"at_ms"`
	Held   int    `json:"held"` // the connections that wait for it now
}

const (
	maxAsked = 256 // questions; of more the oldest that nothing waits for is forgotten
	maxHeld  = 1024
	patience = 15 * time.Minute // for which one waits, at most
)

var (
	errMayNot      = errors.New("somebody has said that it may not be")
	errNotAnswered = errors.New("nobody has said whether it may be")
	errHeldEnough  = errors.New("too many wait already")
)

// askedFile is where what was said is kept, by a configuration.
func askedFile(cfgPath string) string {
	if cfgPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfgPath), "asked.json")
}

func openAsks(path string) *asks {
	q, all := &asks{path: path, open: map[approute.Wish]*question{}}, []said{}
	if b, err := os.ReadFile(path); path != "" && err == nil {
		err = json.Unmarshal(b, &all)
		if err != nil {
			log.Printf("yamabiko: %s cannot be read, and what it says is asked again: %v", path, err)
		}
	}
	m := make(map[approute.Wish]said, len(all))
	for _, s := range all {
		m[s.Wish] = s
	}
	q.said.Store(&m)
	return q
}

// answer is what was said of a wish (approute.Lines.Said).
func (q *asks) answer(w approute.Wish) (yes, ok bool) {
	s, ok := (*q.said.Load())[w]
	return s.Yes, ok
}

// put has it asked about.
func (q *asks) put(w approute.Way, f flowKey, host string, of procmatch.Process) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, was := q.answer(w.Wish); was || q.open[w.Wish] != nil { // it may have been answered since w was found
		return
	}
	if len(q.open) >= maxAsked {
		var oldest *question
		for _, o := range q.open {
			if o.Held == 0 && (oldest == nil || o.AtMS < oldest.AtMS) {
				oldest = o
			}
		}
		if oldest == nil {
			return
		}
		delete(q.open, oldest.Wish)
	}
	q.open[w.Wish] = &question{Wish: w.Wish, By: w.By, Host: host, Port: f.Dst.Port(), UDP: f.UDP, App: of.Name, Exe: of.Exe, Script: of.Script, AtMS: time.Now().UnixMilli()}
	log.Printf("yamabiko: it is asked whether %s may connect to %s, by the rule %q", cmp.Or(w.Wish.Who, "a program"), w.Wish.What, w.By)
	q.look.Tell()
}

// holds has one more connection wait for it, if there is a credit left of maxHeld; by = -1 is the credit return.
func (q *asks) holds(w approute.Wish, by int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if by > 0 && q.held >= maxHeld {
		return false
	}
	q.held += by
	if o := q.open[w]; o != nil {
		o.Held = max(o.Held+by, 0)
		q.look.Tell()
	}
	return true
}

// say notes whether a wish may be from now on, or with nil that nothing is said of it.
func (q *asks) say(w approute.Wish, yes *bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := maps.Clone(*q.said.Load())
	if delete(now, w); yes != nil {
		now[w] = said{w, *yes, time.Now().UTC().Truncate(time.Second)}
	}
	if q.path != "" {
		b, err := json.MarshalIndent(inOrder(now), "", " ")
		if err == nil {
			err = writePrivate(q.path, append(b, '\n'))
		}
		if err != nil {
			return err
		}
	}
	q.said.Store(&now)
	delete(q.open, w)
	return nil
}

func inOrder(m map[approute.Wish]said) []said {
	return slices.SortedFunc(maps.Values(m), func(a, b said) int {
		return cmp.Or(strings.Compare(a.Who, b.Who), strings.Compare(a.What, b.What))
	})
}

// again has what waits be asked about anew, by other rules.
func (q *asks) again() {
	q.mu.Lock()
	clear(q.open)
	q.mu.Unlock()
	q.doorbell()
}

// doorbell rings for what waits, and for who looks.
func (q *asks) doorbell() {
	q.news.Tell()
	q.look.Tell()
}

// asked is how many questions are open.
func (q *asks) asked() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.open)
}

// show is what the control interface says of it.
func (q *asks) show() map[string]any {
	q.mu.Lock()
	open := make([]question, 0, len(q.open))
	for _, o := range q.open {
		open = append(open, *o)
	}
	q.mu.Unlock()
	slices.SortFunc(open, func(a, b question) int {
		return cmp.Or(cmp.Compare(a.AtMS, b.AtMS), strings.Compare(a.Who, b.Who), strings.Compare(a.What, b.What))
	})
	return map[string]any{"asked": open, "said": append([]said{}, inOrder(*q.said.Load())...)}
}

// asksAbout says whether a connection waits, or is refused, by what a line has asked about: that is seen to once it has
// begun and has said the name of where it goes to (nod).
func (a *appsRouter) asksAbout(f flowKey) bool {
	if !a.asking.Load() {
		return false
	}
	w, _ := a.way(f)
	return w.To == approute.Ask || w.To == approute.Wait || w.To == approute.Block && w.Wish != approute.Wish{}
}

// put has it asked about f, which w says.
func (a *appsRouter) put(w approute.Way, f flowKey) {
	program, host := a.router.Load().Is(f)
	if host == "" && a.desk != nil {
		host = a.desk.At(f.Dst.Addr()).Name
	}
	a.asks.put(w, f, host, program)
}

// nod has f wait, if it is to be asked about, until something is said of it, or if it is for an exit to say that has not answered
// yet until that is known. began is the way by which it has come here: it stays, wherever it goes then.
func (a *appsRouter) nod(ctx context.Context, f flowKey, began string) error {
	if !a.asking.Load() {
		return nil
	}
	w, _ := a.way(f)
	if w.Wish == (approute.Wish{}) && w.To != approute.Wait {
		return nil
	}
	look := func() approute.Way {
		w, _ := a.way(f)
		a.router.Load().Goes(f, began)
		return w
	}
	look()
	if w.Wish != (approute.Wish{}) && !names.StandIns.Contains(f.Dst.Addr()) {
		if name := nameSaid(ctx, netstack.Sent); name != "" {
			a.router.Load().Called(f, name)
		}
	}
	until := time.Now().Add(patience)
	for {
		told := a.asks.news.Next()
		w := look()
		switch w.To {
		case approute.Ask:
			a.put(w, f)
		case approute.Wait:
		case approute.Block:
			a.view.refused(f, w, a)
			return errMayNot
		default:
			return nil
		}
		if !a.asks.holds(w.Wish, 1) {
			return errHeldEnough
		}
		var err error
		select {
		case <-told:
		case <-time.After(time.Until(until)):
			err = errNotAnswered
		case <-ctx.Done():
			err = ctx.Err()
		}
		if a.asks.holds(w.Wish, -1); err != nil {
			return err
		}
	}
}

// sayingFor is how long a connection has to say the name of where it goes to, where something hangs on that. With most
// protocols the program speaks first, and has said it at once.
const sayingFor = 200 * time.Millisecond

// nameSaid is the name of the site that a program says first: that in a TLS hello, or an HTTP request's host.
// It is a monitor: what it has seen is still to be sent on.
func nameSaid(ctx context.Context, first func(context.Context, int) []byte) string {
	ctx, cancel := context.WithTimeout(ctx, sayingFor)
	defer cancel()
	for b := first(ctx, 0); b != nil; b = first(ctx, len(b)) {
		if name, whole := nameIn(b); whole {
			if _, err := netip.ParseAddr(name); err == nil {
				return "" // that is said already
			}
			return strings.ToLower(strings.TrimSuffix(name, "."))
		}
	}
	return ""
}

// heard is the driver of a TLS server that is to read a hello and no more: a connection of which this is all that has
// come, and nothing goes back.
type heard struct {
	net.Conn
	all  *bytes.Reader
	more bool // was wanted
}

func (c *heard) Read(p []byte) (int, error) {
	n, err := c.all.Read(p)
	c.more = c.more || err != nil
	return n, err
}

func (c *heard) Write(p []byte) (int, error) { return len(p), nil }

// nameIn is nameSaid of these bytes; whole says that no more would say more.
func nameIn(b []byte) (name string, whole bool) {
	if b[0] == 0x16 { // a TLS handshake
		c := &heard{all: bytes.NewReader(b)}
		_ = tls.Server(c, &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			name = hello.ServerName
			return nil, io.EOF // which is all there is to it
		}}).Handshake()
		return name, !c.more || len(b) > 1<<16
	}
	if line, _, _ := bytes.Cut(b, []byte(" ")); len(line) > 16 || bytes.ContainsFunc(line, func(c rune) bool { return c < 'A' || c > 'Z' }) {
		return "", true
	}
	if !bytes.Contains(b, []byte("\r\n\r\n")) {
		return "", len(b) > 1<<14
	}
	r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(b)))
	if err != nil {
		return "", true
	}
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host, true
	}
	return r.Host, true
}

// say notes what somebody has said of a wish, and has what waited go on. What went by another word until
// now ends, and its program begins it again.
func (a *appsRouter) say(w approute.Wish, yes *bool) error {
	if err := a.asks.say(w, yes); err != nil {
		return err
	}
	for _, f := range a.router.Load().Again(func(of approute.Way) bool { return of.Wish == w }) {
		a.anew(f)
	}
	a.asks.doorbell()
	return nil
}

// asksFirst is a dialer for what programs have begun here, some of which waits to be asked about. By what is known
// after that it may go another way than it was to.
type asksFirst struct {
	netstack.Dialer
	apps  *appsRouter
	began string // the way of what comes here
}

func (d asksFirst) Wait(ctx context.Context, network, addr string) error {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return err
	}
	return d.apps.nod(ctx, flowKey{UDP: network[0] == 'u', Src: netstack.Source(ctx), Dst: at}, d.began)
}

func (d asksFirst) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	to := d.Dialer
	if d.apps.asking.Load() {
		if at, err := netip.ParseAddrPort(addr); err == nil {
			switch w, _ := d.apps.way(flowKey{UDP: network[0] == 'u', Src: netstack.Source(ctx), Dst: at}); {
			case w.Wish == approute.Wish{}:
			case w.To == approute.Direct && d.apps.direct.Load() != nil:
				to = d.apps.outside
			case d.apps.inside != nil:
				to = d.apps.inside
			}
		}
	}
	return to.DialContext(ctx, network, addr)
}

// asksHandler is GET /asks, with since= as elsewhere (answer): what is asked, and what was said; and POST
// /asks?who=W&what=S&say=yes, no or nothing: what is said of it from now on.
func (a *appsRouter) asksHandler(w http.ResponseWriter, r *http.Request) {
	if a == nil || a.asks == nil {
		http.Error(w, "this run goes by no rules", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		if requireGET(w, r) {
			answer(w, r, &a.asks.look, 0, a.asks.show)
		}
		return
	}
	q := r.URL.Query()
	wish := approute.Wish{Who: q.Get("who"), What: q.Get("what")}
	yes, ok := map[string]*bool{"yes": new(true), "no": new(false), "nothing": nil}[q.Get("say")]
	if !ok {
		http.Error(w, "say= is yes, no or nothing", http.StatusBadRequest)
		return
	}
	if wish.What == "" {
		http.Error(w, "who= and what= say of which", http.StatusBadRequest)
		return
	}
	if err := a.say(wish, yes); err != nil {
		http.Error(w, "it was not noted: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// askHere has whoever is at this terminal answer what the yamabiko that runs with the configuration at path
// asks, as it comes. It ends with in.
func askHere(path string, in io.Reader, out io.Writer) error {
	doc, err := conf.ParseFile(path)
	if err != nil {
		return err
	}
	c, lines, since, later := overControl(controlOf(doc), path), bufio.NewScanner(in), "", map[approute.Wish]bool{}
	means := map[string]string{"y": "yes", "yes": "yes", "n": "no", "no": "no", "": "later"}
	fmt.Fprintln(out, "What a rule has asked about comes here. y: from now on it may be. n: it may not. Enter: later.")
	for {
		resp, err := c.Get("http://localhost/asks?since=" + since)
		if err != nil {
			return fmt.Errorf("no yamabiko answers that runs with %s: %w", path, err)
		}
		var now struct {
			Since string     `json:"since"`
			Asked []question `json:"asked"`
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return errors.New(strings.TrimSpace(string(b)))
		}
		if err := json.Unmarshal(b, &now); err != nil {
			return err
		}
		since = now.Since
		for _, q := range now.Asked {
			if later[q.Wish] {
				continue
			}
			at := net.JoinHostPort(cmp.Or(q.Host, q.What), fmt.Sprint(q.Port))
			fmt.Fprintf(out, "%s: %s (%s%s) [y/n] ", cmp.Or(q.Who, "?"), q.What, at, map[bool]string{true: ", by " + q.App}[q.App != "" && q.App != q.Who])
			say := ""
			for say == "" {
				if !lines.Scan() {
					fmt.Fprintln(out)
					return lines.Err()
				}
				if say = means[strings.ToLower(strings.TrimSpace(lines.Text()))]; say == "" {
					fmt.Fprint(out, "[y/n] ")
				}
			}
			if say == "later" {
				later[q.Wish] = true
				continue
			}
			resp, err := c.Post("http://localhost/asks?"+url.Values{"who": {q.Who}, "what": {q.What}, "say": {say}}.Encode(), "", nil)
			if err != nil {
				return err
			}
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				return errors.New(strings.TrimSpace(string(b)))
			}
		}
	}
}

var _ netstack.Waiter = asksFirst{}
