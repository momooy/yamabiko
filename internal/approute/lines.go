// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package approute

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/condition"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// Lines are those of route.rules that are not about where a connection goes to (internal/names):
//
//	app,chrome.exe,WAY        a program, or a script by its own name
//	tree,claude.exe,WAY       either, and whatever it has started
//	port,22,WAY               a port that is connected to; tcp and udp: of that alone
//	device,192.168.1.50,WAY   who of those that this machine is the gateway of
//	lua,CONDITION,WAY         what Lua says of it (internal/condition)
//	lua,TEXT                  where Lua has it go: a way, several of which the first that answers, or none
//
// The way may be to ask first, of all of these (Ask).
//
// They are an arbiter: of all lines the first that fits a connection, from the top, says where it goes. Those
// about where to count for one here, in the place of the first of them that fits: the closest of them has it.
type Lines struct {
	Text       []string        // as they are written
	Programs   []string        // that have a line; none where any may be asked for
	Reads      map[string]bool // what they ask: "app", "device", Ask, and the words of the conditions
	Unread     bool            // a condition's file is not read, and holds of nothing
	Files      []File          // the conditions' that were read
	Lists      []string        // the lines of names.Rules that have the lists that conditions ask about
	Categories string          // names.Rules.Categories, for those

	// Ways is what a name is that a line of Lua says: a way, if there is such a one; and Exits how far the exit is
	// that has a way, and whether it answers, once that is known.
	Ways func(name string) (way string, ok bool)
	// Meant is condition.Machine's.
	Meant func(name string, there []string) string
	Exits func(way string) (rtt time.Duration, up, known bool)
	// Said is what somebody has said of a wish: whether it may be, if anything (nil: nothing); and Above what a process
	// comes from (nil: procmatch.Above).
	Said  func(Wish) (yes, said bool)
	Above func(pid uint32) []string
	Self  uint32 // a process that no line is about: this one, which fetches lists

	looks []look
	any   bool
	lua   *condition.Machine
	sets  map[string]*names.Rules // of one line each, by the question that it answers

	prints atomic.Int64 // lines printed in the minute that began at since
	since  atomic.Int64
}

// look is one of them. It may come to something that is not known yet, which c then says (lacks).
type look struct {
	at   int
	text string
	lua  string                                // what is in it, or in its file
	is   *condition.Condition                  // and that as it was read
	who  string                                // whose wishes it asks about; "": whoever connects
	to   func(c *conn) (way string, err error) // "": it is not about c
}

// Reads says whether Add reads a line with this for its first field.
func Reads(kind string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	return slices.Contains([]string{"app", "process-name", "tree", "port", "tcp", "udp", "device", "lua"}, kind)
}

// Timed says whether one looks at the time.
func (r *Lines) Timed() bool {
	return r != nil && slices.ContainsFunc([]string{"time", "hour", "minute", "weekday"}, func(word string) bool { return r.Reads[word] })
}

// Same says whether o has the same lines, in the same places among the others.
func (r *Lines) Same(o *Lines) bool {
	return r == o || r != nil && o != nil && slices.EqualFunc(r.looks, o.looks, func(a, b look) bool { return a.at == b.at && a.text == b.text && a.lua == b.lua }) &&
		maps.EqualFunc(r.sets, o.sets, func(a, b *names.Rules) bool { return a.Same(b) })
}

// Fields are the three of a line. What is in the middle may have commas. One of Lua may be without a way.
func Fields(line string) (kind, value, way string, ok bool) {
	kind, rest, _ := strings.Cut(line, ",")
	kind = strings.ToLower(strings.TrimSpace(kind))
	last := strings.LastIndexByte(rest, ',')
	if last < 0 {
		return kind, strings.TrimSpace(rest), "", kind == "lua" && strings.TrimSpace(rest) != ""
	}
	return kind, strings.TrimSpace(rest[:last]), strings.TrimSpace(rest[last+1:]), true
}

// Fields is the function of that name, and knows a comma of Lua's own from the one before a way: with that one the whole
// can be read.
func (r *Lines) Fields(line string) (kind, value, way string, ok bool) {
	kind, value, way, ok = Fields(line)
	if kind == "lua" && way != "" {
		_, all, _ := strings.Cut(line, ",")
		if _, _, err := r.Lua(all, ""); err == nil {
			return kind, strings.TrimSpace(all), "", true
		}
	}
	return kind, value, way, ok
}

// Add reads a line, the one that is at of all: its kind, what it is about, and its way, "" where Lua says that. A file
// of Lua is found beside dir.
func (r *Lines) Add(at int, kind, value, to, dir string) (err error) {
	line := kind + "," + value
	if to != "" || kind != "lua" {
		line += "," + to
	}
	if value == "" || to == "" && kind != "lua" {
		return fmt.Errorf("rule %q must be %s,WHAT,WAY", line, kind)
	}
	if strings.EqualFold(to, Ask) {
		to = Ask
	}
	l := look{at: at, text: line}
	var fits func(c *conn) bool
	switch kind {
	case "app", "process-name", "tree":
		name := Program(value)
		l.who, fits = name, func(c *conn) bool { return c.program().Is(name) }
		if r.reads("app"); kind == "tree" {
			r.anyProgram()
			fits = func(c *conn) bool { return r.from(c.program(), name) }
		} else if !r.any {
			r.Programs = append(r.Programs, name)
		}
	case "port", "tcp", "udp":
		var from, till uint16
		from, till, err = ports(value)
		fits = func(c *conn) bool {
			return c.Dst.Port() >= from && c.Dst.Port() <= till && (kind == "port" || c.UDP == (kind == "udp"))
		}
	case "device":
		r.reads("device")
		fits, err = deviceLine(value)
	case "lua":
		l.lua, l.is, l.to, err = r.says(value, to, dir)
	default:
		err = fmt.Errorf("there is no kind of rule %q", kind)
	}
	if err != nil {
		return fmt.Errorf("rule %q: %v", line, err)
	}
	if fits != nil {
		l.to = func(c *conn) (string, error) {
			if fits(c) {
				return to, nil
			}
			return "", nil
		}
	}
	if to == Ask {
		r.asks(l.who)
	}
	r.Text, r.looks = append(r.Text, line), append(r.looks, l)
	return nil
}

// from says whether p is the program called name, or comes from it.
func (r *Lines) from(p procmatch.Process, name string) bool {
	above := r.Above
	if above == nil {
		above = procmatch.Above
	}
	return p.Is(name) || p.PID != 0 && slices.Contains(above(p.PID), name)
}

// asks notes that a line may have something asked about, of whoever connects if who is not known: whose
// that is will be said then, where the system says it (Finder.Match).
func (r *Lines) asks(who string) {
	if r.reads(Ask); who == "" {
		r.anyProgram()
	}
}

// anyProgram notes that a line may be about any.
func (r *Lines) anyProgram() { r.any, r.Programs = true, nil }

func (r *Lines) reads(what string) {
	if r.Reads == nil {
		r.Reads = map[string]bool{}
	}
	r.Reads[what] = true
}

// ports reads "22", "6881-6999" or "*".
func ports(s string) (from, till uint16, err error) {
	if s == "*" {
		return 0, 65535, nil
	}
	a, b, two := strings.Cut(s, "-")
	if !two {
		b = a
	}
	f, err1 := strconv.ParseUint(strings.TrimSpace(a), 10, 16)
	t, err2 := strconv.ParseUint(strings.TrimSpace(b), 10, 16)
	if err1 != nil || err2 != nil || f == 0 || f > t {
		return 0, 0, fmt.Errorf("%q is no port; one is 22, several are 6881-6999, and * is any", s)
	} else if f == 53 && t == 53 {
		return 0, 0, errNames
	}
	return uint16(f), uint16(t), nil
}

// errNames is said of rules about port 53, which are never asked (Of).
var errNames = errors.New("port 53 is that of questions about names, which are all answered here: rules about the names say how")

func deviceLine(value string) (func(*conn) bool, error) {
	if net, err := netip.ParsePrefix(value); err == nil {
		return func(c *conn) bool { return net.Contains(c.device()) }, nil
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return nil, fmt.Errorf("%q is not an address of a device's, as 192.168.1.50 is, nor a network of theirs", value)
	}
	return func(c *conn) bool { return c.device() == addr }, nil
}

// words are those that Lua has here, and questions what it may ask: of an exit whether it answers (up), and how far it is
// (rtt); and of the connection whether a line of another kind, with that, would be about it.
var (
	words     = []string{"host", "site", "addr", "country", "port", "tcp", "udp", "app", "path", "script", "device", "time", "hour", "minute", "weekday"}
	questions = []string{"up", "rtt", "suffix", "list", "geosite", "cidr", "tree"}
)

// Lua reads what is in a line of Lua, or in its file. It is nil where files are not read, and it is one.
func (r *Lines) Lua(value, dir string) (is *condition.Condition, text string, err error) {
	var file File
	if text = value; strings.HasSuffix(strings.ToLower(text), ".lua") {
		if r.Unread {
			return nil, "", nil
		}
		if !filepath.IsAbs(text) {
			text = filepath.Join(dir, text)
		}
		file = FileAt(text)
		b, err := os.ReadFile(text)
		if err != nil {
			return nil, "", err
		}
		text = string(b)
	}
	if r.lua == nil {
		r.lua, r.sets = condition.New(words...), map[string]*names.Rules{}
		r.lua.Asks(questions...)
		r.lua.Fits, r.lua.Meant = fits, r.Meant
	}
	if is, err = r.lua.Read(text); err != nil {
		return nil, text, err
	}
	for _, q := range is.Questions {
		kind, of, _ := condition.AsQuestion(q)
		if !names.Reads(kind) || r.sets[q] != nil {
			continue
		}
		set, line := names.NewRules(), kind+","+of+","+Block
		if set.Categories = r.Categories; r.Unread {
			err = set.Check(line, dir)
		} else {
			err = set.Add(line, dir)
		}
		if err != nil {
			return nil, text, fmt.Errorf("%s('%s'): %w", kind, of, err)
		}
		if r.sets[q] = set; kind == "list" || kind == "geosite" {
			r.Lists = append(r.Lists, line)
		}
	}
	if file.Path != "" && !slices.Contains(r.Files, file) {
		r.Files = append(r.Files, file)
	}
	return is, text, nil
}

// File is a file as it was at a time.
type File struct {
	Path string
	mod  time.Time
	size int64
}

// FileAt is the one at path as it is now.
func FileAt(path string) File {
	f := File{Path: path}
	if fi, err := os.Stat(path); err == nil {
		f.mod, f.size = fi.ModTime(), fi.Size()
	}
	return f
}

// says is where a line of Lua has a connection go: to where it holds, or with none where it says itself.
func (r *Lines) says(value, to, dir string) (text string, is *condition.Condition, way func(*conn) (string, error), err error) {
	if is, text, err = r.Lua(value, dir); err != nil {
		return "", nil, nil, err
	}
	if is == nil {
		return "", nil, func(*conn) (string, error) { return "", nil }, nil
	}
	for _, w := range is.Reads {
		switch r.reads(w); w {
		case "app", "path", "script", "tree":
			r.reads("app")
			r.anyProgram()
		case "up":
			r.reads("rtt")
		}
	}
	for _, q := range is.Questions {
		if set := r.sets[q]; set != nil && set.HasNets() {
			r.reads("addr")
		}
	}
	if to != "" {
		return text, is, func(c *conn) (string, error) {
			holds, line, _, err := is.Is(c.word)
			if c.line = line; !holds || err != nil {
				return "", err
			}
			return to, nil
		}, nil
	}
	if is.YesNo {
		return "", nil, nil, fmt.Errorf("it says yes or no: where to goes behind it, as in ,direct")
	}
	r.reads("rtt") // of several it takes the first that answers
	if slices.ContainsFunc(is.Says, func(way string) bool { return strings.EqualFold(strings.TrimSpace(way), Ask) }) {
		r.asks("")
	}
	return text, is, func(c *conn) (string, error) {
		names, line, _, err := is.Where(c.word)
		if c.line = line; err != nil {
			return "", err
		}
		return r.first(c, names)
	}, nil
}

// first is the arbiter of these ways: c goes by the first whose exit answers, and by the first of all if none does. An exit
// that has had no time to answer yet is waited for.
func (r *Lines) first(c *conn, names []string) (first string, err error) {
	for _, name := range names {
		way, ok := r.Ways(name)
		if !ok {
			return "", fmt.Errorf("it says %q, which is no exit and no lane that is written out in it", name)
		}
		first = cmp.Or(first, way)
		if way == Direct || way == Block || way == Ask || r.Exits == nil {
			return way, nil
		} else if _, up, known := r.Exits(way); up || !known && len(names) > 1 {
			c.waits = c.waits || !up
			return way, nil
		}
	}
	return first, nil
}

// Known is what is known of a connection. What is nil, or the zero address, is not.
type Known struct {
	names.For
	Program *procmatch.Process
	Device  *netip.Addr // the zero one: this machine
}

// conn is a connection as the lines see it.
type conn struct {
	Flow
	Known
	lines   *Lines
	now     time.Time
	lacks   bool      // a line has come to something that is not known
	waits   bool      // or to an exit of which it is not known yet whether it answers
	asked   Wish      // what one has asked about, the last if there are several
	timed   bool      // one has looked at the time
	of      string    // the program that it comes from, as a condition has found
	line    int       // where a condition of several lines has ended
	printed []string  // and what one has printed
	prints  *[]string // where that goes; nil: into the log
}

func (c *conn) program() procmatch.Process {
	if c.Program == nil {
		c.lacks = true
		return procmatch.Process{}
	}
	return *c.Program
}

func (c *conn) device() netip.Addr {
	if c.Device == nil {
		c.lacks = true
		return netip.Addr{}
	}
	return *c.Device
}

// wish is what is asked about for it, by a line about who. What was said of one script is not said of another of the same
// interpreter's, though the line may be about that.
func (c *conn) wish(who string) Wish {
	w := Wish{cmp.Or(who, c.of), names.Site(c.Name)}
	if w.Who == "" && c.device().IsValid() {
		w.Who = c.device().String()
	} else if p := c.program(); w.Who == "" || w.Who == p.Name {
		w.Who = p.Itself()
	}
	if c.Name == "" {
		c.lacks = c.lacks || !c.Addr.IsValid()
		w.What = c.Addr.String()
	}
	return w
}

// word is what a condition is told of w, one of words or a question, if all is known that this comes to.
func (c *conn) word(w string) (v any, known bool) {
	v = c.value(w)
	return v, !c.lacks && !c.waits
}

func (c *conn) value(w string) any {
	switch name, of, _ := condition.AsQuestion(w); name {
	case "host":
		return c.Name
	case "site":
		if c.Name == "" {
			return ""
		}
		return names.Site(c.Name)
	case "addr", "country":
		if c.lacks = c.lacks || !c.Addr.IsValid(); w == "country" {
			return countries.Of(c.Addr)
		}
		return c.Addr.String()
	case "port":
		return int(c.Dst.Port())
	case "tcp":
		return !c.UDP
	case "udp":
		return c.UDP
	case "app":
		return c.program().Name
	case "path":
		return strings.ToLower(strings.ReplaceAll(c.program().Exe, `\`, "/"))
	case "script":
		return c.program().Script
	case "device":
		if d := c.device(); d.IsValid() {
			return d.String()
		}
		return ""
	case "time":
		return c.clock().Format("15:04")
	case "hour":
		return c.clock().Hour()
	case "minute":
		return c.clock().Minute()
	case "weekday":
		return (int(c.clock().Weekday())+6)%7 + 1 // Monday is the first
	case condition.Print:
		c.printed = append(c.printed, of)
	case "tree":
		is := c.lines.from(c.program(), Program(of))
		if is {
			c.of = Program(of)
		}
		return is
	case "up", "rtt":
		rtt, up, known := time.Duration(0), false, true
		if way, ok := c.lines.Ways(of); ok && c.lines.Exits != nil {
			rtt, up, known = c.lines.Exits(way)
		}
		if c.waits = c.waits || !known; name == "up" {
			return up
		} else if !up || rtt <= 0 {
			return math.Inf(1) // as far as can be
		}
		return float64(rtt) / float64(time.Millisecond)
	case "suffix", "list", "geosite", "cidr":
		is, known := c.lines.sets[w].About(c.Name, c.Addr)
		c.lacks = c.lacks || !known
		return is
	}
	return nil
}

func (c *conn) clock() time.Time {
	c.timed = true
	return c.now
}

// monitor hands on what the line has printed: into the log some lines a minute, for a connection may come at any time.
func (r *Lines) monitor(c *conn, line string) {
	if c.prints != nil {
		*c.prints = append(*c.prints, c.printed...)
		return
	}
	const most = 300
	for _, text := range c.printed {
		if now, since := time.Now().Unix(), r.since.Load(); now-since >= 60 && r.since.CompareAndSwap(since, now) {
			r.prints.Store(0) // the credit return: there is room for that many again
		}
		switch n := r.prints.Add(1); {
		case n <= most:
			log.Printf("yamabiko: %s: %s", line, text)
		case n == most+1:
			log.Printf("yamabiko: %s: what else it prints within this minute is left out", line)
		}
	}
}

// Where says where connections go by where they are to: a names.Desk, or the rules of one.
type Where interface {
	Closest(name string, addr netip.Addr, home bool) (rule *names.Rule, first int)
}

// Of is where f goes, of which known is known; lacks says that this is not enough. What the lines print goes to prints, if
// that is given.
func (r *Lines) Of(f Flow, known Known, where Where, now time.Time, prints ...*[]string) (w Way, lacks bool) {
	c := &conn{Flow: f, Known: known, lines: r, now: now}
	if len(prints) > 0 {
		c.prints = prints[0]
	}
	rule, first := where.Closest(known.Name, known.Addr, known.Home)
	defer func() { w.Wish, w.Timed = c.asked, c.timed }()
	own := r != nil && r.Self != 0 && known.Program != nil && known.Program.PID == r.Self
	if r != nil && !own && f.Dst.Port() != 53 { // a question about a name is the names desk's, whoever asks: on Windows one program asks for all
		for _, l := range r.looks {
			if l.at > first {
				break
			}
			c.printed, c.of, c.line = nil, "", 0
			to, err := l.to(c)
			if len(c.printed) > 0 && !c.lacks && !c.waits {
				r.monitor(c, l.text)
			}
			switch {
			case c.waits:
				return Way{To: Wait, By: l.text}, false
			case err != nil:
				return Way{To: Block, By: l.text, Line: c.line, Failed: err.Error()}, false
			case to == Ask && !c.lacks:
				if c.asked = c.wish(l.who); r.Said != nil && !c.lacks {
					if yes, said := r.Said(c.asked); yes {
						to = "" // the lines below say where
					} else if said {
						to = Block
					}
				}
			}
			if c.lacks {
				return Way{}, true
			} else if to != "" {
				return Way{To: to, By: l.text, Line: c.line}, false
			}
		}
	}
	switch {
	case rule != nil:
		w = Way{To: cmp.Or(rule.Lane, rule.Verdict.String()), By: rule.Text}
		if known.Shared && w.To == Direct {
			w.To = Proxy // it may be another's, which is not to be seen outside
		}
	case known.Out && known.Device != nil && known.Device.IsValid():
		w.To = Direct // it has come here for the lines alone
	}
	return w, false
}
