// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build unix

package yamabiko

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// keeper is the service of a system that starts one for nobody but an
// administrator. It is there all the time, and has a socket that the service's
// user may connect to: told so there (POST /start), it starts yamabiko, as a
// process of its own, of which nothing is left once it has stopped. One that
// fails is started again; one that ends was told to.
type keeper struct {
	command func() *exec.Cmd
	waits   []time.Duration // before the first time that one that failed is started again, the second, and every one after
	asked   chan chan error
}

// steady is how long one has to run for the next failure to count as the first.
const steady = time.Hour

func newKeeper(command func() *exec.Cmd) *keeper {
	return &keeper{command: command, waits: []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}, asked: make(chan chan error)}
}

var errRuns = errors.New("yamabiko runs")

// ServeHTTP starts yamabiko. Where one runs that says so (409): one that was told
// to stop does until its adapter is closed.
func (k *keeper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/start" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	answer := make(chan error, 1)
	select {
	case k.asked <- answer:
	case <-r.Context().Done():
		return
	}
	switch err := <-answer; err {
	case nil:
		w.WriteHeader(http.StatusNoContent)
	case errRuns:
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// keep does what the keeper is for until ctx ends, and then stops the one that
// runs. now says that one is to be started at once.
func (k *keeper) keep(ctx context.Context, now bool) {
	var (
		runs  *exec.Cmd
		began time.Time
		again <-chan time.Time
		fails int
	)
	ended := make(chan error, 1)
	failed := func(why error) {
		if !began.IsZero() && time.Since(began) >= steady {
			fails = 0
		}
		wait := k.waits[min(fails, len(k.waits)-1)]
		fails++
		log.Printf("yamabiko: the service's yamabiko failed (%v), and is started again in %v", why, wait)
		again = time.After(wait)
	}
	start := func() error {
		again = nil
		cmd := k.command()
		if err := cmd.Start(); err != nil {
			began = time.Time{}
			failed(err)
			return err
		}
		runs, began = cmd, time.Now()
		go func() { ended <- cmd.Wait() }()
		return nil
	}
	if now {
		_ = start()
	}
	for {
		select {
		case <-ctx.Done():
			if runs != nil {
				_ = runs.Process.Signal(syscall.SIGTERM)
				<-ended
			}
			return
		case answer := <-k.asked:
			if runs != nil {
				answer <- errRuns
				continue
			}
			fails = 0
			answer <- start()
		case <-again:
			_ = start()
		case err := <-ended:
			if runs = nil; err != nil {
				failed(err)
			}
		}
	}
}

// appendTo is a log that is opened for each line: another process writes to it
// as well, and has it begin again when it is long.
type appendTo string

func (p appendTo) Write(b []byte) (int, error) {
	if f, err := os.OpenFile(string(p), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.Write(b)
		f.Close()
	}
	return len(b), nil
}
