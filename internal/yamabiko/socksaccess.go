// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"sort"
	"strings"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/qr"
	"github.com/AFK-in-RL/yamabiko/internal/socks"
)

// Who may use the SOCKS/HTTP inbound beyond this machine:
//
//	socks-listen = "0.0.0.0:1080"   # listen where the local network can reach it
//	[socks]
//	allow  = ["100.64.0.0/10"]       # networks beside the private ones this machine is on
//	no-key = ["192.168.1.50"]        # devices that need no key even when there are keys
//	[socks-keys]
//	phone = "yb_…"                   # a key per device, given as the proxy password
//
// See internal/socks for the rules.

const socksKeysTable = "socks-keys."

// socksKeys reads [socks-keys]: device name -> key.
func socksKeys(d *conf.Doc) map[string]string {
	keys := map[string]string{}
	for _, k := range d.Keys() {
		if name, ok := strings.CutPrefix(k, socksKeysTable); ok {
			keys[name] = strings.TrimSpace(d.Str(k, ""))
		}
	}
	return keys
}

// prefixList reads a list of networks or single addresses.
func prefixList(d *conf.Doc, key string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range d.Strs(key) {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is neither a network nor an address", key, s)
		}
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// socksAccess reads the config's access rules for the inbound.
func socksAccess(d *conf.Doc) (socks.Access, error) {
	allow, err := prefixList(d, "socks.allow")
	if err != nil {
		return socks.Access{}, err
	}
	noKey, err := prefixList(d, "socks.no-key")
	if err != nil {
		return socks.Access{}, err
	}
	return socks.Access{Keys: socksKeys(d), Allow: allow, NoKey: noKey}, nil
}

// validateSocksAccess checks the rules as the inbound will apply them.
func validateSocksAccess(d *conf.Doc) error {
	a, err := socksAccess(d)
	if err != nil {
		return err
	}
	return (&socks.Server{}).SetAccess(a)
}

// describeSocksAccess is the startup log's account of who may use the inbound.
func describeSocksAccess(listen string, a socks.Access) string {
	host, _, _ := net.SplitHostPort(listen)
	if ip, err := netip.ParseAddr(host); (err == nil && ip.IsLoopback()) || strings.EqualFold(host, "localhost") {
		return "this machine only"
	}
	var nets []string
	for _, p := range socks.LocalNets() {
		nets = append(nets, p.String())
	}
	for _, p := range a.Allow {
		nets = append(nets, p.String()+" (socks.allow)")
	}
	who := "this machine and " + strings.Join(nets, ", ")
	if len(nets) == 0 {
		who = "this machine (it is on no private network now)"
	}
	if len(a.Keys) == 0 {
		return who + "; no keys"
	}
	names := make([]string, 0, len(a.Keys))
	for n := range a.Keys {
		names = append(names, n)
	}
	sort.Strings(names)
	s := who + "; others give a key (" + strings.Join(names, ", ") + ")"
	if len(a.NoKey) > 0 {
		var nk []string
		for _, p := range a.NoKey {
			nk = append(nk, p.String())
		}
		s += ", except " + strings.Join(nk, ", ")
	}
	return s
}

// addSocksKey makes a key for a device and adds it to the config, keeping
// the file as it is (comments too) and adding a [socks-keys] table at its
// end. A running SOCKS mode picks it up within seconds (watchSocksAccess).
func addSocksKey(cfgPath, name string) (string, error) {
	if !validKeyName(name) {
		return "", fmt.Errorf("a key's name is letters, digits, - and _ (the device it is for: phone, tv)")
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	d, err := conf.Parse(raw)
	if err != nil {
		return "", err
	}
	if d.Has(socksKeysTable + name) {
		return "", fmt.Errorf("there is a key named %q already: revoke it first to make a new one", name)
	}
	key, err := socks.NewKey()
	if err != nil {
		return "", err
	}
	text := string(raw)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += fmt.Sprintf("\n[socks-keys]\n%s = %q\n", name, key)
	return key, writeCheckedConfig(cfgPath, text)
}

// removeSocksKey takes a device's key out of the config, line by line: the
// rest of the file stays as it is.
func removeSocksKey(cfgPath, name string) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(raw), "\n")
	table, removed := "", 0
	var out strings.Builder
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			table = strings.TrimSpace(t[1 : len(t)-1])
		}
		if table == "socks-keys" {
			if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(k) == name {
				removed++
				continue
			}
		}
		out.WriteString(line)
	}
	if removed == 0 {
		return fmt.Errorf("no key named %q", name)
	}
	return writeCheckedConfig(cfgPath, out.String())
}

// writeCheckedConfig writes text as the config if it is a valid one.
func writeCheckedConfig(cfgPath, text string) error {
	d, err := conf.Parse([]byte(text))
	if err == nil {
		err = validateYamabikoDoc(d)
	}
	if err != nil {
		return fmt.Errorf("the config would be invalid: %w", err)
	}
	return conf.Replace(cfgPath, []byte(text), 0o600)
}

// socksLinks are the links a device on this network imports a key with:
// socks5:// and http:// for each of this machine's LAN addresses, or none
// when the proxy listens on loopback alone.
func socksLinks(d *conf.Doc, name, key string) []string {
	listen := proxyListen(d)
	host, port, err := net.SplitHostPort(listen)
	if listen == "" || err != nil {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
		return nil
	}
	var out []string
	for _, a := range lanAddrs() {
		hp := net.JoinHostPort(a.String(), port)
		out = append(out, fmt.Sprintf("socks5://%s:%s@%s", name, key, hp), fmt.Sprintf("http://%s:%s@%s", name, key, hp))
	}
	return out
}

// newSocksKey is -new-key: it adds a key and prints it, its links, and the
// first link as a QR code a phone's camera can read off the terminal.
func newSocksKey(cfgPath, name string) error {
	key, err := addSocksKey(cfgPath, name)
	if err != nil {
		return err
	}
	fmt.Printf("Added key %q to %s.\n\n  %s\n\n", name, cfgPath, key)
	fmt.Println("Give it as the proxy password (any user name). A running yamabiko takes it within seconds;")
	fmt.Println("to revoke it, delete its line from [socks-keys] (or use the panel).")
	d, err := conf.ParseFile(cfgPath)
	if err != nil {
		return err
	}
	links := socksLinks(d, name, key)
	if len(links) == 0 {
		fmt.Println(`socks-listen is unset or on loopback: set it (e.g. "0.0.0.0:1080") for other devices to reach the proxy.`)
		return nil
	}
	fmt.Println("\nLinks for a device on this network (scan or paste into its proxy app):")
	for _, l := range links {
		fmt.Println("  " + l)
	}
	if c, err := qr.Encode([]byte(links[0])); err == nil {
		fmt.Println("\n" + links[0] + ":")
		fmt.Print(c.Terminal())
	}
	return nil
}

func validKeyName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// lanAddrs are this machine's addresses that other devices at home can use:
// private, not link-local (fe80::/10 needs a zone, 169.254/16 is a network
// that found no DHCP server), on an interface other devices are on
// (lanInterface), each once, IPv4 first.
func lanAddrs() []netip.Addr {
	ifaces, _ := net.Interfaces()
	seen := map[netip.Addr]bool{}
	var v4, v6 []netip.Addr
	for _, ifc := range ifaces {
		if !lanInterface(ifc.Flags, len(ifc.HardwareAddr) > 0) {
			continue
		}
		ifaddrs, _ := ifc.Addrs()
		for _, a := range ifaddrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if ip = ip.Unmap(); !ok || seen[ip] || !ip.IsPrivate() || ip.IsLinkLocalUnicast() {
				continue
			}
			seen[ip] = true
			if ip.Is4() {
				v4 = append(v4, ip)
			} else {
				v6 = append(v6, ip)
			}
		}
	}
	return append(v4, v6...)
}

// lanInterface says whether an interface is one other devices share:
// connected, and a broadcast network with a hardware address (Ethernet,
// Wi-Fi, a bridge). A tunnel's adapter -- another VPN's, or tsubasa's own,
// which on FreeBSD is a broadcast one too -- has an address that is private
// and that nothing on the LAN reaches, and no hardware address; an adapter
// with no cable or no network is not running.
func lanInterface(f net.Flags, hardwareAddr bool) bool {
	const want = net.FlagUp | net.FlagRunning | net.FlagBroadcast
	return hardwareAddr && f&want == want && f&(net.FlagLoopback|net.FlagPointToPoint) == 0
}

// watchSocksAccess applies the config's access rules again whenever the file
// changes -- a key added with -new-key or from the panel, one revoked, a
// network allowed -- so that no restart is needed. Rules that do not apply
// (a malformed key) leave those in force, and say why.
func watchSocksAccess(ctx context.Context, changed <-chan struct{}, cfgPath string, s *socks.Server, listen string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
		d, err := conf.ParseFile(cfgPath)
		if err != nil {
			log.Printf("yamabiko: the config changed and does not read (%v): the SOCKS access rules stay", err)
			continue
		}
		a, err := socksAccess(d)
		if err == nil {
			a.Logf = log.Printf
			err = s.SetAccess(a)
		}
		if err != nil {
			log.Printf("yamabiko: the config changed, and its SOCKS access rules do not apply (%v): the old ones stay", err)
			continue
		}
		log.Printf("yamabiko: SOCKS access rules reloaded: serves %s", describeSocksAccess(listen, a))
	}
}
