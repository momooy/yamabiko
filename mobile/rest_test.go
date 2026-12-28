// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"testing"
	"time"
)

// Told at any time that the screen is off or on, a proxy carries what it is
// given: before it runs, between tunnels, and with one up.
func TestAProxyAtRestCarries(t *testing.T) {
	for name, exit := range map[string]func(*testing.T, string) (*namedExit, string){"obfs": obfsExit, "quic": quicExit} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, more := exit(t, "exit-"+name)
			x, log := newProxy(t)
			at := freeTCP(t)
			x.SetResting(true)
			x.Check()
			if err := x.StartOnDemand(e.config(at, more), &fakeProtector{allow: true}, 60); err != nil {
				t.Fatal(err)
			}
			want := func(when string) {
				t.Helper()
				began := time.Now()
				got, err := through(x.Listening())
				if err != nil || got != e.name {
					t.Fatalf("%s: %q, %v\n%s", when, got, err, log)
				}
				if d := time.Since(began); d > time.Second {
					t.Errorf("%s: took %v", when, d)
				}
			}
			want("at rest from the start")
			time.Sleep(4 * time.Second) // everything has come to rest
			want("at rest for a while")
			x.SetResting(false)
			x.Check()
			want("awake")
			x.SetResting(true)
			x.Stop()
			if err := x.StartOnDemand(e.config(at, more), &fakeProtector{allow: true}, 60); err != nil {
				t.Fatal(err)
			}
			want("started again, at rest still")
			began := time.Now()
			x.Stop()
			if d := time.Since(began); d > 2*time.Second {
				t.Errorf("%v to stop at rest", d)
			}
		})
	}
}
