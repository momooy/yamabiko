// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/local"
)

// socketOf is the socket file by which yamabiko is driven where its configuration names an
// address and port, which is there to look alone (lookable): beside it, and called as it is.
func socketOf(cfgPath string) string {
	return "unix:" + strings.TrimSuffix(filepath.Base(cfgPath), filepath.Ext(cfgPath)) + ".sock"
}

// lookable is what anybody on this machine is told at an address and port: how yamabiko does. The
// last two end an update, which the panel of 313.05 may have begun there: it hears that what it
// put on trial runs, and has it stay.
var lookable = []string{"GET /{$}", "GET /status", "GET /healthz", "GET /metrics", "GET /names", "GET /names/try", "GET /route/try", "GET /flows", "GET /connections",
	"GET /v1/about", "POST /v1/settings/keep"}

// controlListen opens what `control` names (local.Listen). The configuration of a service is not
// for its user to write, and he has the socket all the same.
func controlListen(addr, cfgPath string) (ln net.Listener, where string, err error) {
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		addr = "unix:" + besideConfig(path, cfgPath)
	}
	ln, where, err = local.Listen(addr, cfgPath)
	if err != nil || serviceRun.user == "" {
		return ln, where, err
	}
	if err := giveToUser(strings.TrimPrefix(where, "unix:")); err != nil {
		ln.Close()
		return nil, "", fmt.Errorf("the socket %s: %w", where, err)
	}
	return ln, where, nil
}

// overControl is a client of the yamabiko that runs with a configuration whose control is addr,
// whatever host it is given: by the socket file, or if there is none, as with one up to 313.05,
// at the address.
func overControl(addr, cfgPath string) *http.Client {
	path, only := strings.CutPrefix(addr, "unix:")
	if !only {
		path = strings.TrimPrefix(socketOf(cfgPath), "unix:")
	}
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := new(net.Dialer).DialContext(ctx, "unix", besideConfig(path, cfgPath))
		if err != nil && !only {
			c, err = new(net.Dialer).DialContext(ctx, "tcp", addr)
		}
		return c, err
	}}}
}
