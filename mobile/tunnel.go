// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mobile

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/AFK-in-RL/tsubasa/memory"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/yamabiko/internal/yamabiko"
)

// The adapter mode behind the calls a phone's VPN service makes. The system
// owns the adapter: the service tells the system what the adapter is to have
// (StartTunnel returns it), gives this package each packet the system reads
// from the adapter (InputPacket), and is given each packet for the adapter
// (PacketFlow.WritePacket). It is the same code the command runs with an
// adapter of its own: yamabiko.RunTunnel.
//
// One tunnel runs at a time, and not beside the proxy of Start.

// PacketFlow is the system's adapter, as the VPN service holds it.
type PacketFlow interface {
	// WritePacket gives the system one IP packet for the applications. The
	// bytes are valid during the call alone: an implementation that keeps
	// them copies them.
	WritePacket(packet []byte)
	// ChangeSettings says that the adapter is to be given these from now on, in place of
	// what StartTunnel returned: an exit was chosen where there was none, or none in its
	// place, or without one the machines of the owner's network are others. It is to
	// return soon.
	ChangeSettings(settings string)
	// MemoryLeft is how many more bytes the system lets this process have, 0 where it does not say.
	// It is asked often, and is to return at once.
	MemoryLeft() int64
}

var tunnel struct {
	sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	in      chan *[]byte
	run     *yamabiko.Tunnel
	lastErr string
}

// flowDevice is the adapter as yamabiko.RunTunnel reads and writes it.
type flowDevice struct {
	in   chan *[]byte // the skid buffer of what the system hands over, each from packets
	last *[]byte      // what ReadPacket gave, its caller's until it reads again
	flow PacketFlow
	wake chan struct{} // WakeRead: a read that waits returns now
}

func (d *flowDevice) ReadPacket() ([]byte, error) {
	if d.last != nil {
		packets.Put(d.last)
		d.last = nil
	}
	select {
	case d.last = <-d.in:
		return *d.last, nil
	case <-d.wake:
		return nil, relay.ErrNoPacket
	}
}

// WakeRead ends the wait of a ReadPacket under way, or of the next
// (relay.ReadWaker).
func (d *flowDevice) WakeRead() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *flowDevice) WritePacket(pkt []byte) error { d.flow.WritePacket(pkt); return nil }
func (d *flowDevice) Close() error                 { return nil }

// StartTunnel runs the tunnel a configuration describes (yamabiko's own TOML
// for the adapter mode: tun-addr and no socks-listen) over flow, and returns
// once the tunnel is up: with its exit reached, or without it after some
// seconds (yamabiko.RunTunnel). What the system's adapter is to be given it
// returns as JSON:
// {"address", "prefix", "mtu", "dns": [...], "outside": [...], "ipv6"},
// and "address6" and "prefix6" where the config has IPv6 carried.
// outside lists the IPv4 networks to keep outside the adapter. Where there is no exit
// (exits = []), "inside" lists all that is to come in: the other machines of the owner's
// network and what is behind them; and dns is to be asked for names that end in one of
// "names" alone. stateDir is a directory of the application's own where what the names
// desk's probes found, the copies of the lists named by address and what this phone has of
// the network are kept between runs; empty keeps nothing, and fetches no list.
//
// The network is seen to by TunnelControl, as from the panel: GET /mesh, POST /mesh/join,
// GET /at/NAME/... (docs/how-it-works.md).
//
// It returns an error, and leaves nothing running, if the configuration is
// wrong, if a tunnel is running already, or if the tunnel has not come up
// within twenty seconds.
func StartTunnel(config, stateDir string, flow PacketFlow) (string, error) {
	if flow == nil {
		return "", errors.New("no adapter was given")
	}
	tunnel.Lock()
	if tunnel.cancel != nil {
		tunnel.Unlock()
		return "", errors.New("a tunnel is running already: stop it first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	in := make(chan *[]byte, 512)
	tunnel.cancel, tunnel.done, tunnel.in, tunnel.run, tunnel.lastErr = cancel, done, in, nil, ""
	tunnel.Unlock()

	last := leaveWord(stateDir)
	stopWatching := watchMemory(flow.MemoryLeft, last.tell)
	dev := &flowDevice{in: in, flow: flow, wake: make(chan struct{}, 1)}
	type up struct {
		settings yamabiko.TunnelSettings
		run      *yamabiko.Tunnel
	}
	ready := make(chan up, 1)
	failed := make(chan error, 1)
	go func() {
		err := yamabiko.RunTunnel(ctx, []byte(config), dev, yamabiko.TunnelOptions{StateDir: stateDir, Changed: func(s yamabiko.TunnelSettings) {
			if b, err := json.Marshal(s); err == nil {
				flow.ChangeSettings(string(b))
			}
		}}, func(s yamabiko.TunnelSettings, t *yamabiko.Tunnel) { ready <- up{s, t} })
		tunnel.Lock()
		if tunnel.done == done { // not stopped and started again meanwhile
			tunnel.cancel, tunnel.in, tunnel.run = nil, nil, nil
			if err != nil {
				tunnel.lastErr = err.Error()
			}
		}
		tunnel.Unlock()
		stopWatching()
		last.ended()
		failed <- err
		close(done)
	}()

	select {
	case u := <-ready:
		tunnel.Lock()
		if tunnel.done == done {
			tunnel.run = u.run
		}
		tunnel.Unlock()
		b, err := json.Marshal(u.settings)
		if err != nil {
			cancel()
			<-done
			return "", err
		}
		return string(b), nil
	case err := <-failed:
		if err == nil {
			err = errors.New("the tunnel ended before it was up")
		}
		return "", err
	case <-time.After(startWait):
		cancel()
		<-done
		return "", errors.New("the tunnel did not come up in " + startWait.String())
	}
}

// InputPacket takes one IP packet the system read from the adapter. With no
// tunnel running, or one that is not keeping up, the packet is dropped.
func InputPacket(packet []byte) {
	if len(packet) == 0 {
		return
	}
	tunnel.Lock()
	in := tunnel.in
	tunnel.Unlock()
	if in == nil || len(packet) > brief && !memory.Take(len(packet)) {
		return
	}
	b := packets.Get().(*[]byte)
	*b = append((*b)[:0], packet...) // the caller's bytes are its own again after the call
	select {
	case in <- b:
	default:
		packets.Put(b)
	}
}

const brief = 256 // an acknowledgement, say, that lets go of more than it takes

// packets is room for those of the applications.
var packets = sync.Pool{New: func() any { b := make([]byte, 0, 1600); return &b }}

// StopTunnel ends the tunnel and returns when it has ended. It does nothing
// when none is running.
func StopTunnel() {
	tunnel.Lock()
	cancel, done := tunnel.cancel, tunnel.done
	tunnel.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// TunnelRunning reports whether a tunnel is running.
func TunnelRunning() bool {
	tunnel.Lock()
	defer tunnel.Unlock()
	return tunnel.cancel != nil
}

// TunnelLastError says why the tunnel last ended by itself, or nothing if it
// has not.
func TunnelLastError() string {
	tunnel.Lock()
	defer tunnel.Unlock()
	return tunnel.lastErr
}

// TunnelControl asks the running tunnel about itself, or tells it to change,
// as a local program asks yamabiko's control address: method and target are
// those of the request ("GET", "/status"; "POST", "/switch?exit=NAME";
// "POST", "/switch?exit=NAME&lane=LANE"; "GET", "/names"), body its body. No
// port is opened for this. With no tunnel running the status is 503.
func TunnelControl(method, target, body string) *Answer {
	tunnel.Lock()
	run := tunnel.run
	tunnel.Unlock()
	if run == nil {
		return &Answer{503, []byte("no tunnel is running")}
	}
	return answerOf(run, method, target, body)
}

// Answer is what was answered: the HTTP status, and the body.
type Answer struct {
	Status int
	Body   []byte
}

func answerOf(of *yamabiko.Tunnel, method, target, body string) *Answer {
	status, answer := of.Control(method, target, []byte(body))
	return &Answer{status, answer}
}

var settings struct {
	sync.Mutex
	path string
	of   *yamabiko.Tunnel
}

// Settings asks about the configuration that the application keeps in the file at path, or has it
// changed, as TunnelControl asks a tunnel: "/config", "/config/fields" (what a form has), "/subscription",
// "/nodes" (each server tried), "/switch?exit=NAME" and "&lane=LANE" (what is chosen for the next start),
// and "/qr". It is answered in the calling process, with a tunnel running in another or none: it derives
// the keys of the passwords, which a VPN service has not the memory for. One that runs is given what has
// changed by TunnelControl("POST", "/take", the configuration), and the keys before that (PrimeKeys); what
// that says is what of it waits for the next start, as "settings" of "/status" does.
func Settings(path, method, target, body string) *Answer {
	settings.Lock()
	if settings.of == nil || settings.path != path {
		settings.path, settings.of = path, yamabiko.Settings(path)
	}
	of := settings.of
	settings.Unlock()
	return answerOf(of, method, target, body)
}

// FirstConfig is a configuration made from what a person has pasted: the links of
// servers, the address of a subscription, which is fetched, or nothing, for a phone that
// goes out by no exit until one is chosen. home is the country whose networks stay
// outside the tunnel, as its two letters.
func FirstConfig(pasted, home string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), startWait)
	defer cancel()
	return yamabiko.FirstConfig(ctx, pasted, home, "")
}

// DeriveKeys derives the key of every password a configuration names and
// returns them as JSON, each password with its key in base64. A derivation
// takes 64 MiB, more than a VPN service may use: the application derives the
// keys and hands them to its service, which gives them to PrimeKeys before
// StartTunnel.
func DeriveKeys(config string) (string, error) {
	keys, err := yamabiko.DeriveKeys([]byte(config))
	if err != nil {
		return "", err
	}
	out := make(map[string]string, len(keys))
	for password, key := range keys {
		out[password] = base64.StdEncoding.EncodeToString(key)
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// PrimeKeys takes what DeriveKeys returned in another process: the passwords
// in it are not derived again in this one.
func PrimeKeys(keys string) error {
	var in map[string]string
	if err := json.Unmarshal([]byte(keys), &in); err != nil {
		return errors.New("the keys are not what DeriveKeys returns: " + err.Error())
	}
	out := make(map[string][]byte, len(in))
	for password, enc := range in {
		key, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return errors.New("a key is not in base64")
		}
		out[password] = key
	}
	return yamabiko.PrimeKeys(out)
}
