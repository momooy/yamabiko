// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/mesh"
	"github.com/AFK-in-RL/tsubasa/relay"
)

// Another machine of the network, seen to from here.
//
// What is asked of /at/NAME/PATH here is asked of that machine at /PATH, on what answers
// its own control interface (relay.Mesh.Keeper): another yamabiko's is as this one's, and
// a server's is in docs/how-it-works.md. So the panel shows and changes a machine that is
// somewhere else as it does this one. Whether it may is the other machine's to say, by the
// certificate of this one.
//
// Two things more are tried there, and kept: POST /at/NAME/set hands on settings -- to a
// server as POST /v1/settings has them, and to a yamabiko as POST /config/fields does --
// and POST /at/NAME/update has the machine become its newest release (POST /v1/update).
// Either waits until the machine that tries them can be reached, tells it that they stay,
// and only then answers. If it cannot be reached it goes back by itself.
//
// GET /at/NAME/things is what there is on it for this machine to open (relay.Mesh.ThingsOf),
// which any may ask, and GET /things what there is on this one for those that may open it.

// keeps is what other machines may ask of this yamabiko: all that its own panel may, but
// for its end, after which nobody would reach it.
func keeps(control http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains([]string{"/quit", "/service", "/take"}, r.URL.Path) {
			http.Error(w, "not from another machine", http.StatusForbidden)
			return
		}
		control.ServeHTTP(w, r)
	})
}

// afar reaches the machines that this one knows.
type afar struct {
	mu sync.Mutex
	by map[far]*http.Transport
}

type far struct {
	x  *relay.Mesh
	id mesh.ID
}

// to is the way to a machine, by its name.
func (a *afar) to(name string) (*http.Transport, error) {
	n := theNode.Load()
	if n == nil {
		return nil, errors.New("this yamabiko has no adapter, and is of no network")
	}
	m, err := n.find(name)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, t := range a.by {
		if !slices.Contains(*n.runs.Load(), k.x) {
			t.CloseIdleConnections()
			delete(a.by, k)
		}
	}
	at := far{m.xs[0], m.ID}
	t := a.by[at]
	if t == nil {
		if t = at.x.HTTP(at.id); a.by == nil {
			a.by = map[far]*http.Transport{}
		}
		a.by[at] = t
	}
	return t, nil
}

// things is what a machine has, by its name, and at "" this one.
func things(ctx context.Context, name string) (any, error) {
	n := theNode.Load()
	if n == nil {
		return nil, errors.New("this yamabiko has no adapter, and is of no network")
	}
	if name == "" {
		n.mu.Lock()
		x := n.x
		n.mu.Unlock()
		if x == nil {
			return nil, errors.New("this machine is of no network")
		}
		l, err := x.ThingsOf(ctx, x.State().Self)
		return map[string]any{"things": l}, err
	}
	m, err := n.find(name)
	if err != nil {
		return nil, err
	}
	l, err := m.xs[0].ThingsOf(ctx, m.ID)
	for _, x := range m.xs[1:] { // by another line, something else
		if err == nil {
			more, _ := x.ThingsOf(ctx, m.ID)
			l = append(l, more...)
		}
	}
	return map[string]any{"things": l}, err
}

// straight says whether there is a way to a machine with none between. One that has just
// begun anew may be had by way of another first: it is given a moment.
func (a *afar) straight(ctx context.Context, name string) bool {
	m, err := theNode.Load().find(name)
	if err != nil {
		return false
	}
	x, id := m.xs[0], m.ID
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		told := x.News().Next()
		if x.Straight(id) {
			return true
		}
		select {
		case <-told:
		case <-ctx.Done():
			return false
		}
	}
}

func (a *afar) handle(mux *http.ServeMux) {
	for _, path := range []string{"GET /things", "GET /at/{name}/things"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			l, err := things(r.Context(), r.PathValue("name"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(l)
		})
	}
	mux.HandleFunc("/at/{name}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		t, err := a.to(r.PathValue("name"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // it may be long, as a command's or one that waits for news
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
		(&httputil.ReverseProxy{
			Rewrite: func(p *httputil.ProxyRequest) {
				p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "http", "localhost", "localhost"
				p.Out.URL.Path, p.Out.URL.RawPath = "/"+r.PathValue("path"), ""
			},
			Transport:     t,
			FlushInterval: -1,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				http.Error(w, r.PathValue("name")+": "+err.Error(), http.StatusBadGateway)
			},
		}).ServeHTTP(w, r)
	})
	for _, what := range []string{"set", "update"} {
		mux.HandleFunc("POST /at/{name}/"+what, func(w http.ResponseWriter, r *http.Request) {
			t, err := a.to(r.PathValue("name"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			b, err := readLimited(r.Body, 64<<10)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
			release, err := tryAfar(r.Context(), t, what, string(b))
			if err != nil {
				code := http.StatusBadGateway
				if errors.Is(err, errNotForUs) {
					code = http.StatusForbidden
				}
				http.Error(w, r.PathValue("name")+": "+err.Error(), code)
				return
			}
			// It may be reached by way of another alone now: a port that is shut, say.
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{"release": release, "straight": a.straight(r.Context(), r.PathValue("name"))})
		})
	}
}

// errNotForUs is of a machine that this one may not see to.
var errNotForUs = errors.New("it is not for this machine to see to")

// tryAfar has a machine try settings, or its newest release, which it then gives, and has
// that stay once the machine is reached with it.
func tryAfar(ctx context.Context, t *http.Transport, what, settings string) (release string, err error) {
	c := http.Client{Transport: t, Timeout: 10 * time.Second}
	ask := func(method, path, body string) (out struct {
		Error, Began, Program, Release string
		Trying                         bool  `json:"on_trial"`
		Trial                          int64 `json:"trial_ms"`
	}, err error) {
		q, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, strings.NewReader(body))
		if err != nil {
			return out, err
		}
		got, err := c.Do(q)
		if err != nil {
			var u *url.Error
			if errors.As(err, &u) {
				err = u.Err
			}
			return out, err
		}
		defer got.Body.Close()
		b, err := readLimited(got.Body, 64<<10)
		if err != nil {
			return out, err
		}
		err = json.Unmarshal(b, &out)
		switch {
		case out.Error != "":
			err = errors.New(out.Error)
		case got.StatusCode == http.StatusForbidden:
			err = errNotForUs
		case got.StatusCode == http.StatusNotFound:
			err = errors.New("what runs there is too old for that")
		case got.StatusCode != http.StatusOK: // said in words
			err = errors.New(strings.TrimSpace(string(b)))
		}
		return out, err
	}
	was, err := ask("GET", "/v1/about", "")
	if err != nil {
		return "", err
	}
	path := "/v1/settings"
	switch {
	case what == "update":
		path, c.Timeout = "/v1/update", 0 // the machine has a limit to that
	case was.Program == "yamabiko":
		path = "/config/fields?try=1"
	}
	tried, err := ask("POST", path, settings)
	if err != nil || what == "update" && tried.Release == "" { // it is that already
		return "", err
	}
	for end := time.Now().Add(time.Duration(tried.Trial) * time.Millisecond); time.Now().Before(end); {
		c.Timeout = min(10*time.Second, time.Until(end))
		if now, err := ask("GET", "/v1/about", ""); err == nil && now.Began != was.Began {
			if !now.Trying {
				return "", errors.New("it did not get as far as to be reached with that, and has gone back to what it had; its log says why")
			}
			if _, err = ask("POST", "/v1/settings/keep", ""); err == nil {
				return tried.Release, nil
			}
		}
		select { // it is still ending, or beginning
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return "", fmt.Errorf("it was not reached again in %v with that, and goes back to what it had", time.Duration(tried.Trial)*time.Millisecond)
}
