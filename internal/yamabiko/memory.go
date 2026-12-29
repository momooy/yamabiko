// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"runtime/debug"
	"time"
)

// settle gives back what the start of a run took and the run has no use for, once
// the start is over: the runtime would hold on to it for minutes, and the system
// counts what was touched once as the program's until it is short of memory.
func settle(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(15 * time.Second):
		debug.FreeOSMemory()
		untouched()
	}
}
