// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/netcfg"
	"github.com/AFK-in-RL/tsubasa/subscribe"
)

// firstConfig writes the configuration of a first start to path (FirstConfig). A file
// that is there stays as it is.
func firstConfig(ctx context.Context, path, pasted, home string, gateway bool) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s is there already", path)
	}
	text, err := firstText(ctx, pasted, home, serviceControl, gateway)
	if err != nil {
		return err
	}
	return conf.Replace(path, []byte(text), 0o600)
}

// FirstConfig is the configuration of a first start, from what was pasted: the links of
// servers, or the address of a subscription; or nothing, for a machine that is to have
// no exit. home is the country whose networks stay outside the tunnel, and control what
// the control plane listens at, "" for nothing.
func FirstConfig(ctx context.Context, pasted, home, control string) (string, error) {
	return firstText(ctx, pasted, home, control, false)
}

// firstText is FirstConfig, for a router if gateway.
func firstText(ctx context.Context, pasted, home, control string, gateway bool) (string, error) {
	d, err := conf.Parse(nil)
	if err != nil {
		return "", err
	}
	pasted = strings.TrimSpace(pasted)
	var nodes []subscribe.Node
	var f cfgFields
	if strings.HasPrefix(pasted, "https://") || strings.HasPrefix(pasted, "http://") {
		if nodes, err = subscribe.Fetch(ctx, pasted); err != nil {
			return "", err
		}
		f, _ = applySubscription(d, pasted, nodes, time.Now())
	} else if f = fieldsFromDoc(d); pasted != "" {
		if nodes, err = subscribe.ParseSubscription([]byte(pasted)); err != nil {
			if strings.HasPrefix(pasted, "tsubasa-") {
				return "", errors.New("an invitation is taken by a yamabiko that runs: begin without it, then give it to the panel, or to yamabiko -join")
			}
			if !strings.Contains(pasted, "tsubasa://") {
				return "", errors.New("this is neither a server's link (tsubasa://…) nor the address of a subscription (https://…)")
			}
			return "", err
		}
		for _, n := range nodes {
			f.Nodes = append(f.Nodes, n.URI())
		}
	}
	if f.TunAddr = firstTunAddr(nodes); strings.Contains(f.TunAddr, ",") {
		f.RouteIPv6 = routeIPv6Tunnel // the adapter has an IPv6 address only then
	}
	f.Domestic = strings.ToLower(strings.TrimSpace(home))
	f.Control = control
	f.FECEnabled, f.FECTarget = true, 0.001
	if gateway {
		f.GatewayEnabled = &gateway
	}
	text := composeTOML(f, "")
	made, err := conf.Parse([]byte(text))
	if err != nil {
		return "", err
	}
	if _, err := prepare(made, false); err != nil {
		return "", err
	}
	return text, nil
}

// firstTunAddr is the address in the tunnel: what a link says its holder has
// (ip=), or one in the network it says, which is else the one the instructions
// give a server. One picked is clear of the low ones, handed out by hand. An IPv6
// network beside it gives the address of the same number.
func firstTunAddr(nodes []subscribe.Node) string {
	ip := "10.9.0.0/24"
	for _, n := range nodes {
		if n.IP != "" {
			ip = n.IP
			break
		}
	}
	p, p6, err := netcfg.TunAddrs(ip)
	if err != nil || !p.IsValid() || p.Bits() < 8 || p.Bits() > 29 {
		return ip // what prepare says is wrong
	}
	size := 1 << (32 - p.Bits())
	a := p.Addr().As4()
	n := int(binary.BigEndian.Uint32(a[:])) & (size - 1)
	if n == 0 { // no address, but a network
		from := min(64, size/2)
		n = from + rand.IntN(size-1-from)
		binary.BigEndian.PutUint32(a[:], binary.BigEndian.Uint32(a[:])|uint32(n))
		p = netip.PrefixFrom(netip.AddrFrom4(a), p.Bits())
	}
	if !p6.IsValid() {
		return p.String()
	}
	if p6 == p6.Masked() && p6.Bits() <= 96 {
		b := p6.Addr().As16()
		binary.BigEndian.PutUint32(b[12:], uint32(n))
		p6 = netip.PrefixFrom(netip.AddrFrom16(b), p6.Bits())
	}
	return p.String() + "," + p6.String()
}

// readPasted is what was pasted, given on standard input: a link has a
// password in it, and a command line is there for every program to read.
func readPasted(in io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(in, 1<<20))
	return string(b), err
}

// joinBy has the yamabiko that runs with the configuration at path come into a network of machines, or
// have what somebody shares, by the line that was pasted.
func joinBy(path, pasted string) error {
	doc, err := conf.ParseFile(path)
	if err != nil {
		return err
	}
	line, _ := json.Marshal(map[string]string{"Line": strings.TrimSpace(pasted)})
	resp, err := overControl(controlOf(doc), path).Post("http://localhost/mesh/join", "application/json", bytes.NewReader(line))
	if err != nil {
		return fmt.Errorf("no yamabiko answers that runs with %s: %w", path, err)
	}
	defer resp.Body.Close()
	if said, _ := io.ReadAll(io.LimitReader(resp.Body, 4096)); resp.StatusCode != http.StatusOK {
		return errors.New(strings.TrimSpace(string(said)))
	}
	return nil
}
