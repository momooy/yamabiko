// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

const (
	listsEvery = 24 * time.Hour // how old a list's copy may grow, where route.refresh does not say
	listsLook  = time.Hour      // how often the copies are looked at, at the least
	// listsRetry is the wait after a first fetch that failed. The system may take a moment to ask
	// the resolvers that it was just given (Windows), and the rules have none of the names meanwhile.
	listsRetry  = 2 * time.Second
	maxListBody = 32 << 20
)

// listsPoke is the doorbell of keepLists: a config was saved, and may name a new address.
var listsPoke = make(chan struct{}, 1)

// rulesMu is held by whoever gives the desk the rules of the config as it is
// on disk: a save and a fetch that end together leave the later file's rules.
var rulesMu sync.Mutex

// rangeRoutes is netcfg.RangeRoutes, as much of it as the lists use.
type rangeRoutes interface {
	Set(outside, inside []netip.Prefix) (kept int, err error)
	Len() int
}

// listRouting is the routes of the rules' networks, and the resolvers that
// are asked through the tunnel: a list that goes direct may hold one, as the
// home country's networks may (domesticCIDRs), and no route takes it outside.
type listRouting struct {
	routes  rangeRoutes
	direct  map[netip.Prefix]bool // the networks that go outside but for the rules
	through []netip.Addr
	inside  []netip.Prefix // what goes into the tunnel whatever a list says
}

// over is inside with two halves for each network that goes direct but for its rule: there is one route for a
// network, and the narrower come first.
func (l *listRouting) over(inside []netip.Prefix) (out []netip.Prefix) {
	for _, p := range inside {
		if l.direct[p] && p.Bits() < 32 {
			lo := netip.PrefixFrom(p.Addr(), p.Bits()+1)
			out = append(append(out, lo), besides(p, lo)...)
		} else {
			out = append(out, p)
		}
	}
	return append(out, l.inside...)
}

// listRoutes is set where the adapter is yamabiko's own; nil where it is the
// system's, which has no routes to set.
var listRoutes atomic.Pointer[listRouting]

// without is nets less what is in out: every network that has one of those in it is
// cut into those beside it.
func without(nets, out []netip.Prefix) []netip.Prefix {
	for _, q := range out {
		var cut []netip.Prefix
		for _, p := range nets {
			if p.Bits() <= q.Bits() && p.Contains(q.Addr()) {
				cut = append(cut, besides(p, q)...)
			} else {
				cut = append(cut, p)
			}
		}
		nets = cut
	}
	return nets
}

// prefixesOf is networks as they are written, which are valid, and cidrsOf writes them.
func prefixesOf(cidrs []string) (nets []netip.Prefix) {
	for _, s := range cidrs {
		nets = append(nets, netip.MustParsePrefix(s))
	}
	return nets
}

func cidrsOf(nets []netip.Prefix) []string {
	cidrs := make([]string, len(nets))
	for i, p := range nets {
		cidrs[i] = p.String()
	}
	return cidrs
}

// alone is each of addrs as a network of its own.
func alone(addrs []netip.Addr) (nets []netip.Prefix) {
	for _, a := range addrs {
		nets = append(nets, netip.PrefixFrom(a, a.BitLen()))
	}
	return nets
}

// routeLists gives the networks of the rules their routes: outside the
// tunnel those that go direct, into it the rest, where the lanes and the
// refusal see them. The caller holds rulesMu, or is the start.
func routeLists(rules interface {
	Networks() (outside, inside []netip.Prefix)
}) {
	held := listRoutes.Load()
	if held == nil {
		return
	}
	routes := held.routes
	outside, inside := rules.Networks()
	outside = without(outside, alone(held.through))
	before := routes.Len()
	kept, err := routes.Set(outside, held.over(inside))
	if err != nil {
		log.Printf("yamabiko: the rules' networks: %v", err)
	}
	if before-len(held.inside)+len(outside)+len(inside) > 0 {
		log.Printf("yamabiko: the rules' networks: %d kept outside the tunnel, %d sent into it; %d of them have a route already and keep it", len(outside), len(inside), kept)
	}
}

// listKeeper keeps the copies of the lists that route.rules names by address,
// and gives the desk the rules again when one has changed.
type listKeeper struct {
	cfgPath string           // lists are found beside it, and the copies kept there
	now     func() *conf.Doc // the config, where it is not a file to be read again at each look
	desk    *names.Desk
	apps    *appsRouter
	client  *http.Client
	said    map[string]string // what was last logged of each list, so that one that keeps failing says so once
}

// keepLists runs a keeper until ctx ends. It is started once the tunnel, its
// routes and its resolvers are up. With no client of the caller's a list is
// fetched as any program on the machine would fetch it, its name sorted by
// the rules, and no proxy is taken from the environment.
func keepLists(ctx context.Context, k listKeeper) {
	if k.client == nil {
		k.client = &http.Client{Transport: &http.Transport{}}
	}
	k.client.Timeout = 5 * time.Minute
	k.said = map[string]string{}
	retry := listsRetry
	for {
		every, failed := k.look(ctx)
		var wait time.Duration
		wait, retry = listsPause(every, failed, retry)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-listsPoke:
		}
	}
}

// listsPause is how long the keeper waits before it looks again -- the age a
// copy may grow, within a minute and listsLook, and after a fetch that failed
// no longer than retry -- and the retry after the next failure: twice this
// one's, listsRetry again once a look has gone well.
func listsPause(every time.Duration, failed bool, retry time.Duration) (wait, next time.Duration) {
	wait = listsLook
	if every > 0 {
		wait = max(time.Minute, min(wait, every))
	}
	if !failed {
		return wait, listsRetry
	}
	return min(wait, retry), min(2*retry, listsLook)
}

// look fetches the lists whose copy is missing or older than route.refresh
// allows, and takes away the copies no rule names any more. It returns that
// age, and whether a fetch failed.
func (k *listKeeper) look(ctx context.Context) (every time.Duration, failed bool) {
	every = listsEvery
	d, err := k.config()
	if err != nil {
		return every, false
	}
	if every = d.Dur("route.refresh", listsEvery); every < 0 {
		every = listsEvery
	}
	r := names.NewRules()
	r.Categories = categoriesAt(d)
	lines := ruleLines(d)
	if rs, err := readRules(d, k.cfgPath, true); err == nil {
		lines = append(lines, rs.who.Lists...) // those that scripts ask about
	}
	lists, err := r.ListsIn(lines, listsDir(k.cfgPath))
	if err != nil {
		return every, false
	}
	changed := false
	inUse := map[string]bool{}
	for _, l := range lists {
		if !l.Remote || inUse[filepath.Base(l.Path)] { // several rules may be of one file
			continue
		}
		inUse[filepath.Base(l.Path)] = true
		// With no age to grow past, a copy is fetched once and kept.
		if fi, err := os.Stat(l.Path); err == nil && (every == 0 || time.Since(fi.ModTime()) < every) {
			continue
		}
		note := ""
		if has, fresh, err := fetchList(ctx, k.client, l); err != nil {
			failed = true
			note = fmt.Sprintf("not fetched (%v); ", err)
			if l.Missing {
				note += "it has no names until it is"
			} else {
				note += "the copy it has is used"
			}
		} else if fresh {
			changed = true
			note = "fetched: " + has
		}
		if note != "" && k.said[l.Value] != note {
			k.said[l.Value] = note
			log.Printf("yamabiko: names: list %s %s", l.Value, note)
		}
	}
	k.sweep(filepath.Join(filepath.Dir(k.cfgPath), "fetched"), inUse)
	if !changed {
		return every, failed
	}
	// The config as it is now: one saved while the lists were on their way
	// has its own rules, and they are not to be put back by the old ones.
	rulesMu.Lock()
	defer rulesMu.Unlock()
	if d, err = k.config(); err != nil {
		return every, failed
	}
	if rs, others, err := takeRules(d, k.cfgPath, k.apps, k.desk, false); err != nil {
		log.Printf("yamabiko: the rules, with the lists as fetched: %v", err)
	} else if others {
		log.Printf("yamabiko: names: %d rules, with the lists as fetched", rs.where.Len())
	}
	return every, failed
}

func (k *listKeeper) config() (*conf.Doc, error) {
	if k.now != nil {
		return k.now(), nil
	}
	return conf.ParseFile(k.cfgPath)
}

// sweep removes the copies in dir that no rule names any more: files named as
// a copy is named, and nothing else that may lie there.
func (k *listKeeper) sweep(dir string, inUse map[string]bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		i := strings.LastIndexByte(name, '-')
		if e.IsDir() || inUse[name] || i < 0 || len(name)-i-1 != 8 || strings.Trim(name[i+1:], "0123456789abcdef") != "" {
			continue
		}
		if os.Remove(filepath.Join(dir, name)) == nil {
			log.Printf("yamabiko: names: the copy %s is of a list no rule names any more, and is removed", name)
		}
	}
}

// fetchList replaces the copy of l with what its address gives, when that is a
// list, or a file of categories, and differs; has says what is in it. What is
// neither -- an error page, a sign-in page -- leaves the copy as it is.
func fetchList(ctx context.Context, client *http.Client, l names.ListUse) (has string, fresh bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.Value, nil)
	if err != nil {
		return "", false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("the answer was %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListBody+1))
	if err != nil {
		return "", false, err
	}
	if len(body) > maxListBody {
		return "", false, fmt.Errorf("more than %d MiB", maxListBody>>20)
	}
	if l.Category != "" {
		words, err := names.CategoriesIn(bytes.NewReader(body))
		if err != nil {
			return "", false, err
		}
		has = fmt.Sprintf("%d categories", len(words))
	} else {
		list, err := names.ParseList("the answer", body)
		if err != nil {
			return "", false, err
		}
		has = fmt.Sprintf("%d names, %d keywords, %d patterns, %d networks, %d lines of other kinds passed over", len(list.Names), len(list.Keywords), len(list.Patterns), len(list.Nets), list.Skipped)
	}
	if old, err := os.ReadFile(l.Path); err == nil && bytes.Equal(old, body) {
		now := time.Now()
		return has, false, os.Chtimes(l.Path, now, now)
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o755); err != nil {
		return "", false, err
	}
	return has, true, conf.Replace(l.Path, body, 0o644)
}
