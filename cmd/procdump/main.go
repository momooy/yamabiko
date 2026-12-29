// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Command procdump prints the OS connection table with each flow's owning
// process — a manual check that internal/procmatch resolves flows to the right
// app. It is a diagnostic, not part of yamabiko.
//
//	go run ./cmd/procdump            # all flows
//	go run ./cmd/procdump chrome     # only flows whose app name contains "chrome"
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/AFK-in-RL/tsubasa/procmatch"
)

func main() {
	filter := ""
	if len(os.Args) > 1 {
		filter = strings.ToLower(os.Args[1])
	}
	m := procmatch.New()
	if err := m.Refresh(); err != nil {
		fmt.Fprintln(os.Stderr, "procdump: refresh:", err)
		os.Exit(1)
	}
	flows := m.All()
	sort.Slice(flows, func(i, j int) bool {
		if flows[i].Process.Name != flows[j].Process.Name {
			return flows[i].Process.Name < flows[j].Process.Name
		}
		return flows[i].LocalPort < flows[j].LocalPort
	})

	fmt.Printf("%-5s  %-21s  %-21s  %-7s  %s\n", "PROTO", "LOCAL", "REMOTE", "PID", "APP")
	shown := 0
	for _, f := range flows {
		name := f.Process.Name
		if name == "" {
			name = "?"
		}
		if filter != "" && !strings.Contains(name, filter) {
			continue
		}
		remote := "-"
		if f.Proto == procmatch.TCP {
			remote = fmt.Sprintf("%s:%d", f.RemoteIP, f.RemotePort)
		}
		fmt.Printf("%-5s  %-21s  %-21s  %-7d  %s\n",
			f.Proto, fmt.Sprintf("%s:%d", f.LocalIP, f.LocalPort), remote, f.Process.PID, name)
		shown++
	}
	fmt.Printf("\n%d flows", len(flows))
	if filter != "" {
		fmt.Printf(" (%d matching %q)", shown, filter)
	}
	fmt.Println()
}
