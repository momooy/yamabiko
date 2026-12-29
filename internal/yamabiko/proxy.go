// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"log"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/tsubasa/relay"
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
	// Logf, if set, takes this proxy's messages in place of the standard
	// logger, a message a call and without a time: a program that runs
	// several proxies tells by it which of them speaks. It is called from
	// several goroutines at once.
	Logf func(format string, args ...any)
	// IdleAfter, if not zero, makes the tunnel come and go with its use. The
	// proxy listens at once, before the exit has been heard of; the first
	// connection it is given makes the tunnel and waits for it, and once it
	// has carried no connection for this long the tunnel is closed. Until
	// then, and from then on, nothing is sent and no socket is opened towards
	// the exit: a tunnel that is up asks the way out of the system every
	// second and the exit every keepalive, used or not, and on a phone that
	// is the battery's. An exit that cannot be reached fails the connections
	// given to the proxy, and does not end it. The control plane and the
	// metrics are a tunnel's own: a configuration that asks for either keeps
	// its tunnel up, as without this.
	IdleAfter time.Duration
	// Rest, if set, is by which the program says when the tunnel is to rest,
	// and when to see whether it still carries.
	Rest *Rest
}

// CheckProxy says what RunProxyWith would find wrong with a configuration
// before it opens a socket: the text, the keys and their values, and that it
// is one for the proxy mode. It resolves no name, derives no key and logs
// nothing, so it is cheap enough for every reading of a subscription. An error
// may quote the configuration.
func CheckProxy(config []byte) error {
	doc, err := conf.Parse(config)
	if err != nil {
		return err
	}
	if proxyListen(doc) == "" {
		return errNoSocksListen
	}
	return validateYamabikoDoc(doc)
}

var errNoSocksListen = errors.New("the configuration sets no socks-listen: only the proxy mode runs this way")

// lineWriter hands what a log.Logger writes to a Logf.
type lineWriter func(format string, args ...any)

func (w lineWriter) Write(p []byte) (int, error) {
	w("%s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// RunProxyWith is RunProxy with opt. Any number of them can run at once in a
// process, each on an address of its own: what they share is the memory of the
// keys derived (pskFor), which is locked, and, without Logf, the log.
func RunProxyWith(ctx context.Context, config []byte, opt ProxyOptions, ready func(listening net.Addr)) error {
	doc, err := conf.Parse(config)
	if err != nil {
		return err
	}
	listen := proxyListen(doc)
	if listen == "" {
		return errNoSocksListen
	}
	if opt.IdleAfter > 0 && !doc.Has("control") && !doc.Has("metrics") {
		return runOnDemand(ctx, doc, opt, listen, ready)
	}
	// An address that is taken is found out here, and not only once a session
	// has been made with the exit: a program that tries again and again would
	// make one each time. The address is let go again, for it to refuse
	// connections until there is somewhere to send them.
	if ln, err := net.Listen("tcp", listen); err != nil {
		return err
	} else {
		_ = ln.Close()
	}
	cfg, pre, logf, err := opt.prepare(doc)
	if err != nil {
		return err
	}
	return runSocksMode(ctx, doc, cfg, pre.addrs, pre.exitNames, listen, "", opt.Rest, logf, ready)
}

// prepare is prepare for the proxy mode, with the sockets and the messages
// going where opt says.
func (opt ProxyOptions) prepare(doc *conf.Doc) (relay.Config, *prepared, func(string, ...any), error) {
	logf := opt.logf()
	pre, err := prepare(doc, false)
	if err != nil {
		return relay.Config{}, nil, logf, err
	}
	cfg := pre.cfg
	if opt.Control != nil {
		cfg.Control = opt.Control
	}
	if opt.Logf != nil {
		if cfg.Logger != nil { // verbose = true
			cfg.Logger = log.New(lineWriter(logf), "", 0)
			cfg.Calib.Logger = cfg.Logger
		}
		if cfg.OnReport != nil {
			cfg.OnReport = func(s string) { logf("%s", s) }
		}
		if cfg.OnSession != nil {
			// relay.WarnPackets, which says it at length and to the standard logger.
			cfg.OnSession = func(exit string, streams bool) {
				if !streams {
					logf("yamabiko: WARNING: the exit (%s) takes no streams: TCP goes as packets and will be slow; run tsubasa-tun there with -streams", exit)
				}
			}
		}
	}
	return cfg, pre, logf, nil
}

func (opt ProxyOptions) logf() func(string, ...any) {
	if opt.Logf != nil {
		return opt.Logf
	}
	return log.Printf
}

// proxyListen is where yamabiko listens as a proxy, and empty when it is a
// network adapter. mode says which of the two it is, and what is set for the
// other waits; without it an address in socks-listen makes a proxy.
func proxyListen(d *conf.Doc) string {
	if d.Str("mode", "") == "adapter" {
		return ""
	}
	return strings.TrimSpace(d.Str("socks-listen", ""))
}
