// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/link"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
)

// A lane may be set to several exits, and then goes by the one of them that answers and is the nearest.
// Each has a client all the while, held by a lane of its own that no rule can name (spare): so the way to
// it is known, by what its session measures anyway, and nothing is waited for when the lane goes there.

// laneExits are the exits that a lane is set to. One is written as itself, in a form too.
type laneExits []string

func (e laneExits) MarshalJSON() ([]byte, error) {
	if len(e) == 1 {
		return json.Marshal(e[0])
	}
	return json.Marshal([]string(e))
}

func (e *laneExits) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*e = laneExits{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(e))
}

const spareOf = "\x00"

func spare(lane, exit string) string { return lane + spareOf + exit }
func isSpare(lane string) bool       { return strings.Contains(lane, spareOf) }

// felt is what a way has to be shorter by for a lane to leave another for it: a site that is gone on
// with sees another address then, which is not worth what nobody can tell.
const felt = 10 * time.Millisecond

// chooseEvery is how often the ways are compared, at most.
var chooseEvery = time.Second

// wayTo is how far an exit is.
type wayTo struct {
	exit        string
	rtt, varies time.Duration // no rtt: it is not known yet
	cut         bool          // the network cuts each flow there after a few datagrams (relay.FlowsCut)
}

// wayOf is that of the exit r runs for. answers is false while nothing gets through to it.
func (r *liveRun) wayOf() (w wayTo, answers bool) {
	w.exit = r.name
	p, ok := r.t.(interface{ Paths() []link.PathStat })
	if !ok {
		w.rtt = r.t.Stats().LastRTT
		return w, true
	}
	for _, x := range p.Paths() {
		if x.Dead {
			continue
		}
		rtt := cmp.Or(x.SRTT, x.MinRTT)
		if answers = true; rtt > 0 && (w.rtt == 0 || rtt < w.rtt) {
			w.rtt, w.varies = rtt, x.RTTVar
		}
	}
	if f, ok := r.t.(interface{ FlowsCut() bool }); ok && answers {
		w.cut = f.FlowsCut()
	}
	return w, answers
}

// nearest is the exit that a lane goes by, which goes by now's: of those that answer the nearest, but
// for one that is so by no more than what either varies by. One whose flows are cut is farther than any.
func nearest(now string, of []wayTo) string {
	at := slices.IndexFunc(of, func(w wayTo) bool { return w.exit == now })
	best := -1
	for i, w := range of {
		if w.rtt > 0 && (best < 0 || w.cut == of[best].cut && w.rtt < of[best].rtt || !w.cut && of[best].cut) {
			best = i
		}
	}
	switch {
	case at < 0 && best < 0 && len(of) > 0:
		return of[0].exit
	case best < 0, at >= 0 && (of[best].cut || !of[at].cut) && (of[at].rtt == 0 || of[at].rtt-of[best].rtt <= max(felt, of[at].varies+of[best].varies)):
		return now
	}
	return of[best].exit
}

// choose has each lane that is set to several exits go by the nearest.
func (l *liveClient) choose() {
	l.mu.Lock()
	runs := map[string][]*liveRun{}
	for lane, exits := range l.among {
		for _, exit := range exits {
			if r := l.at[spare(lane, exit)]; r != nil {
				runs[lane] = append(runs[lane], r)
			}
		}
	}
	l.mu.Unlock()
	ways := map[string][]wayTo{}
	for lane, rs := range runs { // outside the lock: these ask the clients
		for _, r := range rs {
			if w, answers := r.wayOf(); answers {
				ways[lane] = append(ways[lane], w)
			}
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	moved := false
	for lane, exits := range l.among {
		now := l.want[lane]
		if l.at[lane] == nil {
			now = "" // it is set to one that has not answered yet
		}
		if exit := nearest(now, ways[lane]); slices.Contains(exits, exit) && l.want[lane] != exit {
			l.want[lane], moved = exit, true
		}
	}
	if moved {
		l.reconcileLocked()
	}
}

// exitsFar is the scoreboard of the exits: how far those are that answer, by the lanes that they have and by their names
// in small letters; and until when one is waited for that has had no time to answer.
type exitsFar struct {
	at    map[string]wayTo
	until map[string]time.Time
}

// firstAnswer is how long an exit has to answer for the first time before it is taken not to.
const firstAnswer = 5 * time.Second

// of is how far that is which has a way, and whether it answers, if that is known (approute.Lines.Exits).
func (e *exitsFar) of(way string) (rtt time.Duration, up, known bool) {
	if e == nil {
		return 0, false, false // there is none yet
	}
	if way == approute.Proxy {
		way = defaultLane
	}
	to, up := e.at[way]
	return to.rtt, up, up || !time.Now().Before(e.until[way])
}

// first is until when the first of those is waited for that are; zero: none is.
func (e *exitsFar) first() (until time.Time) {
	for _, t := range e.until {
		if time.Now().Before(t) && (until.IsZero() || t.Before(until)) {
			until = t
		}
	}
	return until
}

func (l *liveClient) far() *exitsFar {
	l.mu.Lock()
	at := maps.Clone(l.at)
	far, lanes := &exitsFar{map[string]wayTo{}, map[string]time.Time{}}, map[string]wayTo{}
	for lane, exit := range l.want {
		if st := l.starting[exit]; at[lane] == nil && st != nil && st.err == nil {
			until := st.since.Add(l.first)
			far.until[lane], far.until[strings.ToLower(exit)] = until, until
		}
	}
	l.mu.Unlock()
	for lane, r := range at {
		if to, answers := r.wayOf(); answers {
			lanes[lane], far.at[strings.ToLower(r.name)] = to, to
		}
	}
	maps.Copy(far.at, lanes) // a lane's name has the first say
	return far
}

// weigh tells the rules how far the exits are, if any goes by that, and says until when one is waited for.
func (l *liveClient) weigh() (until time.Time) {
	routing := l.routing.Load()
	if routing == nil || !routing.weighs || routing.apps == nil {
		return until
	}
	far := l.far()
	routing.apps.exitsAre(far)
	return far.first()
}

// arbiter chooses again as the ways change, while there is anything to choose.
func (l *liveClient) arbiter() {
	every := chooseEvery
	for l.ctx.Err() == nil {
		next := sessionNews.Next()
		l.choose()
		pause, late := every, (<-chan time.Time)(nil)
		if until := l.weigh(); !until.IsZero() {
			pause, late = 50*time.Millisecond, time.After(time.Until(until)) // something may wait for that
		}
		l.mu.Lock()
		if routing := l.routing.Load(); len(l.among) == 0 && (routing == nil || !routing.weighs) {
			l.choosing = false
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(pause):
		}
		select {
		case <-l.ctx.Done():
		case <-next:
		case <-late:
		}
	}
}

// unspareLocked has a lane be set to the one that it goes by, and no more.
func (l *liveClient) unspareLocked(lane string) {
	for _, exit := range l.among[lane] {
		delete(l.want, spare(lane, exit))
	}
	delete(l.among, lane)
	l.reconcileLocked()
}
