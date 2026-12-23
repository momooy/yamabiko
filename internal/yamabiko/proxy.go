// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// RunProxy runs the proxy mode of a configuration given as text: what the
// command does for a file that sets socks-listen. A tunnel to the exit, and a
// SOCKS5/HTTP proxy on the address the configuration names that sends what
// it is given through it. No adapter is opened, no route or setting of the
// system changed, and no rights beyond opening sockets are needed: this is
// the part of the client a program on a phone can run inside itself.
//
// It returns when ctx is done (nil) or when the proxy cannot start or go on
// (the reason). ready, when not nil, is called once the proxy is listening,
// with its address. Messages go to the standard logger, as the command's do.
//
// The configuration is the command's, with these limits: it must set
// socks-listen and name its exit under exits (nodes are not taken yet), the
// keys of the proxy for other devices are read once (there is no file to
// watch), and the password comes from the text or from TSUBASA_PASSWORD.
func RunProxy(ctx context.Context, config []byte, ready func(listening net.Addr)) error {
	return RunProxyWith(ctx, config, ProxyOptions{}, ready)
}

// ProxyOptions is what a program that runs the proxy inside itself can add
// to the configuration.
type ProxyOptions struct {
	// Control, where the system does not by itself keep this program's own
	// sockets outside an adapter it has (Android: VpnService.protect, in an
	// application that is itself the VPN), is called for every socket the
	// proxy opens towards the exit -- the UDP session and the TCP stream --
	// before it connects. An error from it fails that connection: a socket
	// that cannot be kept outside must not silently loop into the adapter.
	// Nil changes nothing (iOS, desktops).
	Control func(network, address string, c syscall.RawConn) error
}

// RunProxyWith is RunProxy with opt.
func RunProxyWith(ctx context.Context, config []byte, opt ProxyOptions, ready func(listening net.Addr)) error {
	doc, err := conf.Parse(config)
	if err != nil {
		return err
	}
	listen := strings.TrimSpace(doc.Str("socks-listen", ""))
	if listen == "" {
		return errors.New("the configuration sets no socks-listen: only the proxy mode runs this way")
	}
	pre, err := prepare(doc, false)
	if err != nil {
		return err
	}
	cfg := pre.cfg
	if opt.Control != nil {
		cfg.Control = opt.Control
	}
	return runSocksMode(ctx, doc, cfg, pre.addrs, pre.exitNames, listen, "", ready)
}
