// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import "sync"

// Rest is how a program that runs a proxy inside itself, on a phone, says
// that the screen is off (Set) or on again, or that the network has changed
// (Check): the tunnels of the proxies it is given to (ProxyOptions.Rest), those
// that are up and those that come up later, do as relay.Client.SetResting and
// Check say. The zero Rest is ready to use, and its proxies do not rest.
type Rest struct {
	mu    sync.Mutex
	on    bool
	users map[rester]struct{}
}

// rester is what can rest: a relay.Client. The stream transport cannot, and
// goes on as ever.
type rester interface {
	SetResting(on bool)
	Check()
}

// Set has the tunnels rest, or go on as ever.
func (r *Rest) Set(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on = on
	for u := range r.users {
		u.SetResting(on)
	}
}

// Check has every tunnel see at once whether it still carries, and be made
// again if it does not. It returns at once.
func (r *Rest) Check() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for u := range r.users {
		u.Check()
	}
}

// join has x told from now on, until leave is called. A nil Rest tells nobody
// anything.
func (r *Rest) join(x any) (leave func()) {
	u, ok := x.(rester)
	if r == nil || !ok {
		return func() {}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.users == nil {
		r.users = make(map[rester]struct{})
	}
	r.users[u] = struct{}{}
	u.SetResting(r.on)
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.users, u)
	}
}
