// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// serviceRun is what a run knows of being a service of the system, which it
// can be on Windows (service_windows.go), on a Mac and on Linux (service_unix.go).
var serviceRun struct {
	user string      // the user it is for, by the SID or the uid; "": it is no service
	auto atomic.Bool // it starts with the system
}

const serviceControl = "unix:yamabiko.sock"

// controlOf is where the control plane listens. A service's has one place,
// beside its configuration: the panel looks there, and only its user may
// connect.
func controlOf(d *conf.Doc) string {
	if serviceRun.user != "" {
		return serviceControl
	}
	return strings.TrimSpace(d.Str("control", ""))
}

// serviceHandler serves POST /service?auto=0|1: whether the service starts with
// the system.
func serviceHandler(w http.ResponseWriter, r *http.Request) {
	auto := r.URL.Query().Get("auto")
	switch {
	case r.Method != http.MethodPost:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	case serviceRun.user == "":
		http.Error(w, "this yamabiko is not a service", http.StatusNotFound)
	case auto != "0" && auto != "1":
		http.Error(w, "auto= is 0 or 1", http.StatusBadRequest)
	default:
		if err := startWithSystem(auto == "1"); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}
}
