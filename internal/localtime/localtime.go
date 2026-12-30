// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package localtime has the time as the clock of this machine shows it now. The program's own (time.Local) is by the zone that
// was set as it began; and on a phone, and on a router that has its zone in /etc/TZ, by none.
package localtime

import (
	"sync"
	"time"
)

const again = 10 * time.Second // after which the system is asked once more

var last struct {
	sync.Mutex
	at   time.Time
	zone *time.Location
}

// Of is t by that clock.
func Of(t time.Time) time.Time {
	last.Lock()
	defer last.Unlock()
	if last.zone == nil || time.Since(last.at) > again {
		if last.at, last.zone = time.Now(), zone(); last.zone == nil {
			last.zone = time.Local
		}
	}
	return t.In(last.zone)
}
