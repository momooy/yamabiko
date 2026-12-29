// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/maphash"
	"net/http"
	"strconv"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/news"
)

// What the control plane shows says when it has changed: the session here,
// the names desk, the book of connections and the log each their own.
var (
	sessionNews news.News // of what GET /status has
	configNews  news.News // of the configuration file, and of this machine's network
)

// watchConfig tells configNews until ctx ends.
func watchConfig(ctx context.Context, path string) {
	file, network := conf.Changes(ctx, path), netcfg.Changes(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-file:
			case <-network:
			}
			configNews.Tell()
		}
	}()
}

// markSeed makes the marks of one run none of another's.
var markSeed = maphash.MakeSeed()

// answer gives what see does, as JSON, with a mark of it in "since". Asked with
// since=, the mark of the answer before, it says nothing until there is
// something else to say, and says that. So who watches is told as it happens,
// and asks nothing while nothing does. look, if not zero, is how often to look
// all the same, for what nobody tells of.
func answer(w http.ResponseWriter, r *http.Request, n *news.News, look time.Duration, see func() map[string]any) {
	since := r.URL.Query().Get("since")
	if since != "" {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // it may be long
	}
	for {
		next := n.Next()
		b, err := json.MarshalIndent(see(), "", "  ")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if mark := strconv.FormatUint(maphash.Bytes(markSeed, b), 36); mark != since {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			fmt.Fprintf(w, "{\n  \"since\": %q,\n  \"at_ms\": %d,%s\n", mark, time.Now().UnixMilli(), b[1:])
			return
		}
		var again <-chan time.Time
		if look > 0 {
			again = time.After(look)
		}
		select {
		case <-r.Context().Done():
			return
		case <-next:
		case <-again:
		}
		time.Sleep(20 * time.Millisecond) // for what comes together to have come
	}
}
