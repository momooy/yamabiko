// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package approute

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// CaseWords are those by which somebody describes a connection, to see where it goes (Case).
var CaseWords = []string{"host", "addr", "port", "udp", "app", "path", "script", "device", "time", "weekday"}

// Case is a connection as it is described: what of says for each of CaseWords, "" for nothing. What is not said is not known of
// it, but for the port, 443, and the time, which is now's.
func Case(of func(word string) string, now time.Time) (f Flow, known Known, at time.Time, err error) {
	path := cmp.Or(of("path"), of("app"))
	device := netip.Addr{}
	known = Known{For: names.For{Name: strings.ToLower(strings.TrimSuffix(of("host"), "."))}, Device: &device,
		Program: &procmatch.Process{Name: Program(cmp.Or(of("app"), path)), Exe: path, Script: strings.ToLower(of("script"))}}
	for word, to := range map[string]*netip.Addr{"addr": &known.Addr, "device": &device} {
		if text := of(word); text != "" {
			if *to, err = netip.ParseAddr(text); err != nil {
				return f, known, at, fmt.Errorf("%s=%s is no address, as 192.168.1.50 is", word, text)
			}
		}
	}
	if known.Name == "" && !known.Addr.IsValid() {
		return f, known, at, errors.New("host= or addr= says where to")
	}
	port, err := strconv.ParseUint(cmp.Or(of("port"), "443"), 10, 16)
	if err != nil || port == 0 {
		return f, known, at, fmt.Errorf("port=%s is no port", of("port"))
	}
	if at = now; of("time") != "" {
		t, err := time.Parse("15:04", of("time"))
		if err != nil {
			return f, known, at, fmt.Errorf("time=%s is no time, as 21:30 is", of("time"))
		}
		at = time.Date(at.Year(), at.Month(), at.Day(), t.Hour(), t.Minute(), 0, 0, at.Location())
	}
	if text := of("weekday"); text != "" {
		day, err := strconv.Atoi(text)
		if err != nil || day < 1 || day > 7 {
			return f, known, at, fmt.Errorf("weekday=%s is no day: Monday is 1, and Sunday 7", text)
		}
		at = at.AddDate(0, 0, (day%7-int(at.Weekday())+7)%7)
	}
	udp := of("udp") != "" && of("udp") != "false" && of("udp") != "0"
	return Flow{UDP: udp, Dst: netip.AddrPortFrom(known.Addr, uint16(port))}, known, at, nil
}

// Hold is a script's scoreboard: it says which connection does not go where the script has it go. One may have such lines
// among its comments,
//
//	-- app=mail.exe host=mail.example.com time=23:00 -> Home
//
// and they hold for as long as the script is gone by, whatever else is changed in it, or in the rules above. ways is what a
// way is by its name, also that of an exit which no line names.
func (r *Lines) Hold(where Where, now time.Time, ways func(name string) (way string, ok bool)) error {
	was := r.Exits
	defer func() { r.Exits = was }()
	r.Exits = func(string) (time.Duration, bool, bool) { return 50 * time.Millisecond, true, true }
	for _, l := range r.looks {
		for n, line := range strings.Split(l.lua, "\n") {
			says, to, is := strings.Cut(strings.TrimSpace(line), "->")
			said := strings.Fields(strings.TrimLeft(says, "-"))
			if !is || !strings.HasPrefix(says, "--") || len(said) == 0 || slices.ContainsFunc(said, func(s string) bool { return !strings.Contains(s, "=") }) {
				continue // it is any other
			}
			wrong := func(form string, a ...any) error {
				return fmt.Errorf("rule %q, line %d: %s", l.text, n+1, fmt.Sprintf(form, a...))
			}
			of := map[string]string{}
			for _, s := range said {
				word, text, _ := strings.Cut(s, "=")
				if !slices.Contains(CaseWords, word) {
					return wrong("%s= is nothing that a connection is described by; there are %s", word, strings.Join(CaseWords, ", "))
				}
				of[word] = text
			}
			to = strings.TrimSpace(to)
			want, ok := ways(to)
			if !ok {
				return wrong("%q is no exit and no lane", to)
			}
			f, known, at, err := Case(func(word string) string { return of[word] }, now)
			if err != nil {
				return wrong("%v", err)
			}
			w, lacks := r.Of(f, known, where, at, new([]string))
			switch goes := cmp.Or(w.To, Proxy); {
			case lacks:
				return wrong("where that goes is for its address to say: add addr=")
			case w.Failed != "":
				return wrong("that is to go by %s, and %s", to, w.Failed)
			case goes != want:
				by := ""
				if w.By != "" {
					by = fmt.Sprintf(", by the rule %q", w.By)
				}
				if w.Line > 0 {
					by += fmt.Sprintf(", line %d", w.Line)
				}
				return wrong("that is to go by %s, and goes by %s%s", to, goes, by)
			}
		}
	}
	return nil
}
