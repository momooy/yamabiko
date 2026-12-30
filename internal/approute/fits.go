// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package approute

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/condition"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// What is wrong with a line of Lua is said as it is saved, and not left to be found out by somebody who wonders why it does
// nothing, or why nothing goes any more.

var (
	aTime    = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	aName    = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	inAClass = regexp.MustCompile(`%.`)
)

// fits says why a word is never what it is set against, if it never is (condition.Machine.Fits).
func fits(word string, against any, how condition.How) error {
	text, isText := against.(string)
	n, isNumber := against.(float64)
	_, isBool := against.(bool)
	number := func(from, till int, besides string) error {
		if v, err := strconv.Atoi(strings.TrimSpace(text)); isText && err == nil {
			return fmt.Errorf("%s is a number: %d, without quotes", word, v)
		}
		if !isNumber || how == condition.Equal && (n < float64(from) || n > float64(till) || n != math.Trunc(n)) {
			return fmt.Errorf("%s is a number from %d to %d%s", word, from, till, besides)
		}
		return nil
	}
	switch word {
	case "port":
		if isNumber && n == 53 && how == condition.Equal {
			return errNames
		}
		return number(1, 65535, "")
	case "hour":
		return number(0, 23, "")
	case "minute":
		return number(0, 59, "")
	case "weekday":
		return number(1, 7, ", and Monday is 1")
	case "tcp", "udp":
		if !isBool {
			return fmt.Errorf("%s is true or false: say %s, or not %s", word, word, word)
		}
		return nil
	}
	if !isText {
		return fmt.Errorf("%s is a text, in quotes", word)
	} else if text == "" {
		return nil // it is not known
	}
	letters := text
	if how == condition.Pattern {
		letters = inAClass.ReplaceAllString(text, "")
	}
	if small := strings.ToLower(letters); small != letters {
		return fmt.Errorf("%s is all in small letters: '%s'", word, strings.ToLower(text))
	}
	_, noAddr := netip.ParseAddr(text)
	_, noNet := netip.ParsePrefix(text)
	isAddr, isNet, equal := noAddr == nil, noNet == nil, how == condition.Equal
	switch {
	case word == "path" && strings.Contains(text, `\`):
		return errors.New("path has / between its parts, on Windows too")
	case word == "app" && equal && strings.ContainsAny(text, `/\`):
		return errors.New("app is the name of the program's file alone; path has where that is")
	case word == "time" && !aTime.MatchString(text) && how != condition.Pattern && how != condition.Within:
		return errors.New("time is as '07:30' is, with two digits each")
	case word == "country" && equal && !countries.Has(text):
		return fmt.Errorf("there is no country '%s'; one is two letters, as 'jp' is", text)
	case word == "addr" && equal && isNet:
		return fmt.Errorf("addr is one address; cidr('%s') is all of a network", text)
	case word == "device" && equal && isNet:
		return fmt.Errorf("device is one address; for a network of them there is a rule of its own, device,%s,WAY", text)
	case (word == "addr" || word == "device") && equal && !isAddr:
		return fmt.Errorf("%s is an address, as '192.168.1.50' is", word)
	case (word == "host" || word == "site") && strings.ContainsFunc(text, func(c rune) bool { return c >= utf8.RuneSelf }):
		return fmt.Errorf("%s is as it is asked for, where a name of other letters begins with 'xn--'", word)
	case word == "host" && equal && strings.HasPrefix(text, "*."):
		return fmt.Errorf("a * is nothing but that; suffix('%s') is that name and all under it", text[2:])
	case word == "host" && equal && !isAddr && strings.ContainsAny(text, "/:"):
		return errors.New("host is a name alone, as 'www.example.com' is")
	case word == "site" && equal && !isAddr && names.Site(text) != text:
		return fmt.Errorf("site is '%s' of that; host == '%s' is that name alone, and suffix('%s') all under it too", names.Site(text), text, text)
	case (word == "host" || word == "site") && how == condition.Pattern && aName.MatchString(text):
		return fmt.Errorf("a . in a pattern is any character; suffix('%s') is that name and all under it", text)
	}
	return nil
}

// rehearsed is where coverage ends, in steps: some hundred times what a script takes for all of it that is no longer than a page,
// and a tenth of a second.
const rehearsed = 300_000

// Rehearse has each condition say where connections of all sorts go: so one that fails for some of them, or says a name that is no
// way, is known before any comes.
func (r *Lines) Rehearse() error {
	was, up := r.Exits, false
	defer func() { r.Exits = was }()
	r.Exits = func(string) (time.Duration, bool, bool) { return 50 * time.Millisecond, up, true }
	for _, l := range r.looks {
		if l.is == nil {
			continue
		}
		began := r.lua.Taken()
		for _, c := range r.driver(l.is.Texts) {
			for _, up = range []bool{true, false} {
				if _, err := l.to(c); err != nil {
					return fmt.Errorf("rule %q fails for %s: %w", l.text, c.called(), err)
				}
			}
			if r.lua.Taken()-began > rehearsed {
				break
			}
		}
	}
	return nil
}

// driver is what is put in for that: a connection of each sort, and one for each of texts, which a condition has in it, that has
// that for its program, its name, its country or its device.
func (r *Lines) driver(texts []string) (all []*conn) {
	at := netip.MustParseAddr("198.51.100.1")
	add := func(name, app, device string) *conn {
		program := procmatch.Process{Name: strings.ToLower(app), Exe: `C:\Programs\` + app}
		if app == "" {
			program = procmatch.Process{}
		}
		from, _ := netip.ParseAddr(device)
		all = append(all, &conn{Flow: Flow{Dst: netip.AddrPortFrom(at, 443)}, lines: r, now: time.Date(2026, 6, 3, 12, 0, 0, 0, time.Local),
			Known: Known{For: names.For{Name: name, Addr: at}, Program: &program, Device: &from}})
		return all[len(all)-1]
	}
	sites, apps, devices := [2]string{"", "www.example.com"}, [2]string{"", "program.exe"}, [2]string{"", "192.168.1.50"}
	for i := range 1 << 4 {
		for day, at := range [][2]int{{3, 0}, {12, 30}, {21, 45}} { // of a Monday and the days after it
			c := add(sites[i&1], apps[i>>1&1], devices[i>>2&1])
			c.UDP, c.now = i>>3 == 1, time.Date(2026, 6, 1+2*day, at[0], at[1], 0, 0, time.Local)
		}
	}
	for _, text := range texts[:min(len(texts), 1000)] {
		if aName.MatchString(text) {
			add(text, apps[1], "")
		}
		add(sites[1], text, "")
		if d, err := netip.ParseAddr(text); err == nil {
			add(sites[1], "", d.String())
		}
		if nets := countries.CIDRs(text); len(nets) > 0 {
			add(sites[1], apps[1], "").Addr = netip.MustParsePrefix(nets[0]).Addr()
		}
	}
	return all
}

// called is what to call c.
func (c *conn) called() string {
	of, to := "one of no program that is known", c.Name
	switch {
	case c.Device.IsValid():
		of = "one of " + c.Device.String() + ", a device's,"
	case c.Program.Name != "":
		of = "one of " + c.Program.Name
	}
	if to == "" {
		to = c.Addr.String() + ", of no name"
	}
	return of + " to " + to + " at " + c.now.Format("15:04")
}
