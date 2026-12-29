// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Command approbe classifies the machine's live connections with the real
// per-app router (internal/procmatch + internal/approute) and prints the bucket
// each would get. It is how you check, on real traffic, that an app-bucket
// config does what you expect — before the data plane enforces it. Read-only;
// needs no privilege.
//
//	approbe -direct cs2.exe,steam.exe -smart chrome.exe -proxy telegram.exe
//	approbe -config yamabiko.toml      # take the [apps] buckets from a config
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/procmatch"
	"github.com/AFK-in-RL/yamabiko/internal/approute"
)

func main() {
	cfgPath := flag.String("config", "", "yamabiko.toml to read [apps] buckets from")
	directF := flag.String("direct", "", "comma-separated exe names for the direct bucket")
	smartF := flag.String("smart", "", "comma-separated exe names for the smart bucket")
	proxyF := flag.String("proxy", "", "comma-separated exe names for the proxy bucket")
	flag.Parse()

	direct, smart, proxy := splitList(*directF), splitList(*smartF), splitList(*proxyF)
	if *cfgPath != "" {
		d, err := conf.ParseFile(*cfgPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "approbe:", err)
			os.Exit(1)
		}
		direct = append(direct, d.Strs("apps.direct")...)
		smart = append(smart, d.Strs("apps.smart")...)
		proxy = append(proxy, d.Strs("apps.proxy")...)
	}

	m := procmatch.New()
	if err := m.Refresh(); err != nil {
		fmt.Fprintln(os.Stderr, "approbe: refresh:", err)
		os.Exit(1)
	}
	router := approute.NewRouter(approute.NewPolicy(direct, smart, proxy), m)

	flows := m.All()
	sort.Slice(flows, func(i, j int) bool { return flows[i].Process.Name < flows[j].Process.Name })

	type agg struct {
		bucket approute.Bucket
		listed bool
		flows  int
	}
	byApp := map[string]*agg{}
	counts := map[approute.Bucket]int{}
	for _, f := range flows {
		if f.Process.Name == "" {
			continue // unattributable (system/elevated/TIME_WAIT)
		}
		t := approute.Tuple{
			Proto: f.Proto, SrcIP: f.LocalIP, SrcPort: f.LocalPort,
			DstIP: f.RemoteIP, DstPort: f.RemotePort,
		}
		d := router.Decide(t)
		counts[d.Bucket]++
		a := byApp[f.Process.Name]
		if a == nil {
			a = &agg{bucket: d.Bucket, listed: d.Listed}
			byApp[f.Process.Name] = a
		}
		a.flows++
	}

	names := make([]string, 0, len(byApp))
	for n := range byApp {
		names = append(names, n)
	}
	sort.Strings(names)

	fmt.Printf("%-22s  %-7s  %-6s  %s\n", "APP", "BUCKET", "FLOWS", "SOURCE")
	for _, n := range names {
		a := byApp[n]
		src := "default"
		if a.listed {
			src = "configured"
		}
		fmt.Printf("%-22s  %-7s  %-6d  %s\n", n, a.bucket, a.flows, src)
	}
	fmt.Printf("\n%d apps · direct=%d smart=%d proxy=%d flows\n",
		len(byApp), counts[approute.Direct], counts[approute.Smart], counts[approute.Proxy])
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
