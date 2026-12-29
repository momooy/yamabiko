// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/AFK-in-RL/tsubasa/mesh"
	"github.com/AFK-in-RL/tsubasa/news"
	"github.com/AFK-in-RL/tsubasa/relay"
)

// An exit that is a machine of the owner's network (relay.NodeExit). It is named as it is
// for everything else, NAME.internal, wherever an exit of the configuration has its name:
// in active, in [lanes], in POST /switch; and BY>NAME.internal is the same exit by way of
// another machine and no other way, in at the one and out at the other. There is one for
// each machine whose owner lets it take the others' traffic out, for as long as that
// stands. One that is gone is an exit that does not answer: what was to go by it goes by
// no other.
//
// An exit of the configuration may be such a machine too: its link goes to an address at
// which the network says that the machine is reached, and there is one program at an address
// and port. It is listed once then, as the configuration has it. That name goes on meaning
// the way the link says, and NAME.internal the machine by whichever way the network finds.

// insideName ends the name of a machine of the network.
const insideName = "." + insideSuffix

// goesInside says whether an exit is a machine of the network.
func goesInside(exit string) bool { return strings.HasSuffix(exit, insideName) }

// News is told when a network that this machine is of may be another, or anything of it.
func (n *meshNode) News() *news.News {
	if n == nil {
		return nil
	}
	return &n.told
}

// exits is the machines that take this one's traffic out.
func (n *meshNode) exits() (names []string) {
	for _, m := range n.machines() {
		if m.exit {
			names = append(names, m.name+insideName)
		}
	}
	return names
}

// all is every exit there is, each once: the configuration's, then the machines of the network
// that are exits. twins says which of the first are such a machine too, and its name there.
func (l *liveClient) all() (exits []string, twins map[string]string) {
	names, links := l.names(), l.linked.Load()
	exits, twins = slices.Clone(names), map[string]string{}
	for _, m := range l.node.machines() {
		if !m.exit {
			continue
		}
		listed := false
		for _, a := range m.places() {
			for _, name := range (*links)[a] {
				if _, is := twins[name]; slices.Contains(names, name) && (!is || m.rtt > 0) { // one that has gone may have had the address before
					twins[name], listed = m.name, true
				}
			}
		}
		if !listed {
			exits = append(exits, m.name+insideName)
		}
	}
	return exits, twins
}

// places is where the machine is reached from outside.
func (m machine) places() []netip.AddrPort {
	at := slices.Clone(m.Cert.At)
	for _, p := range m.Said.At {
		if !p.Near { // that is an address of others too, elsewhere
			at = append(at, p.Addr)
		}
	}
	return at
}

// keepLinked keeps it known where the links go: while there is a machine to be known by that.
func (l *liveClient) keepLinked() {
	for l.ctx.Err() == nil {
		changed, told := configNews.Next(), l.node.News().Next()
		if len(l.node.exits()) > 0 {
			at := l.links()
			l.linked.Store(&at)
			sessionNews.Tell()
			told = nil
		}
		select {
		case <-l.ctx.Done():
		case <-changed:
		case <-told:
		}
	}
}

// stats is what a check of the exits (GET /nodes) says of those: how far each is, by
// the session there is with it.
func (n *meshNode) stats() []nodeStat { return insideStats(n.machines()) }

func insideStats(all []machine) (out []nodeStat) {
	for _, m := range all {
		if !m.exit {
			continue
		}
		s := nodeStat{Name: m.name + insideName, Transport: yamabikoTransportUDP, RTTms: m.rtt.Milliseconds(), OK: m.rtt > 0}
		if len(m.Cert.At) > 0 {
			s.Server = m.Cert.At[0].String()
		}
		out = append(out, s)
	}
	return out
}

// way is the machines of an exit's name -- the one it is, and the one it is by, if any -- and
// this one's node in their network, which is done with it when of is.
func (n *meshNode) way(exit string) (x *relay.Mesh, of context.Context, to, by mesh.ID, err error) {
	if n == nil {
		return nil, nil, to, by, errors.New("this machine is of no network")
	}
	name := strings.TrimSuffix(exit, insideName)
	if strings.Contains(name, ">") { // both of its owner's: of others' machines a guest has none to go by
		n.mu.Lock()
		x, of = n.x, n.of
		n.mu.Unlock()
		if x == nil {
			return nil, nil, to, by, errors.New("this machine is of no network")
		}
		to, by, err = x.ByName(name)
		return x, of, to, by, err
	}
	m, err := n.find(name)
	if err != nil {
		return nil, nil, to, by, err
	}
	i := 0
	for j := range m.xs { // the line by which it was given to go out there, of more than one
		if m.xs[j].MayLeaveBy(m.ID) {
			i = j
		}
	}
	return m.xs[i], m.by[i].of, m.ID, by, nil
}

// client is one that goes out by such a machine.
func (n *meshNode) client(exit string, port *tunPort) (relay.Transport, error) {
	x, of, to, by, err := n.way(exit)
	if err != nil {
		return nil, err
	}
	e, err := x.Exit(to, by, port)
	if err != nil {
		return nil, err
	}
	return insideExit{e, of}, nil
}

// insideExit ends with this machine's part in the network.
type insideExit struct {
	*relay.NodeExit
	of context.Context
}

// Gone says that it is an exit no longer: it was taken back, or this machine has left the network.
func (e insideExit) Gone() bool { return e.of.Err() != nil || e.NodeExit.Gone() }

func (e insideExit) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	context.AfterFunc(e.of, cancel)
	return e.NodeExit.Start(ctx)
}
