// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Command trialexit is an exit for trying a client against: a tunnel server
// that takes streams, with no adapter and no privileges, a page behind it to
// fetch, an echo of the UDP packets a client's adapter sends it, and a resolver
// at whatever address one is asked, that has one address for every name. CI runs
// it beside the iOS simulator and under a client on macOS and on Windows; it serves as well
// for a first try on a desk, with a phone on the same network.
//
//	trialexit -listen :15300 -password 'only for this test'
//
// It prints the address the page is served at. An exit opens no connection to
// its own loopback, so the page listens on another address of the host.
package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/AFK-in-RL/tsubasa/checksum"
	"github.com/AFK-in-RL/tsubasa/crypto"
	"github.com/AFK-in-RL/tsubasa/relay"
	"github.com/AFK-in-RL/tsubasa/sizing"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:15300", "UDP address the exit listens on")
	password := flag.String("password", "", "the tunnel's password (or TSUBASA_PASSWORD)")
	pageSize := flag.Int("page", 256<<10, "bytes of the page served behind the exit")
	any := flag.Bool("any", false, "whatever address a stream asks for is the page's: for a client on this machine, whose connection to any other the exit would send into the client's own adapter")
	flag.Parse()
	if *password == "" {
		*password = os.Getenv("TSUBASA_PASSWORD")
	}
	if *password == "" {
		log.Fatal("trialexit: a password is needed (-password or TSUBASA_PASSWORD)")
	}
	own, err := ownAddress()
	if err != nil {
		log.Fatalf("trialexit: %v", err)
	}
	site, err := net.Listen("tcp", net.JoinHostPort(own, "0"))
	if err != nil {
		log.Fatalf("trialexit: %v", err)
	}
	page := strings.Repeat("the page behind the exit.\n", *pageSize/26+1)[:*pageSize]
	go func() {
		log.Fatal(http.Serve(site, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, page) })))
	}()

	addr, err := net.ResolveUDPAddr("udp", *listen)
	if err != nil {
		log.Fatalf("trialexit: %v", err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Fatalf("trialexit: %v", err)
	}
	// What is not a stream is a packet from a client's adapter, and comes to
	// this socket: a UDP packet is sent back as it came, its addresses and
	// ports changed about, so that a test can see a packet go through an
	// adapter and return.
	sink, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		log.Fatalf("trialexit: %v", err)
	}
	go echo(sink)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Printf("exit %s\npage http://%s/ (%d bytes)\n", conn.LocalAddr(), site.Addr(), len(page))
	cfg := relay.Config{PSK: crypto.DerivePSK(*password), Win: sizing.Window{}, MaxWire: 1452, Policy: sizing.Auto, Streams: true}
	if *any {
		names, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			log.Fatalf("trialexit: %v", err)
		}
		go resolve(names)
		cfg.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			if network == "udp" { // a resolver, for a stream that is opened by a name
				return d.DialContext(ctx, network, names.LocalAddr().String())
			}
			return d.DialContext(ctx, network, site.Addr().String())
		}
	}
	srv := relay.NewServer(conn, sink.LocalAddr().(*net.UDPAddr), cfg)
	if err := srv.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatalf("trialexit: %v", err)
	}
}

func resolve(c *net.UDPConn) {
	buf := make([]byte, 65536)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		_, _ = c.WriteToUDP(answer(buf[:n]), from)
	}
}

// answer is what the resolver says: 203.0.113.50, for any name.
func answer(question []byte) []byte {
	var m dnsmessage.Message
	if m.Unpack(question) != nil || len(m.Questions) != 1 {
		return nil
	}
	q := m.Questions[0]
	r := dnsmessage.Message{Header: dnsmessage.Header{ID: m.ID, Response: true, RecursionDesired: true, RecursionAvailable: true}, Questions: m.Questions}
	if q.Type == dnsmessage.TypeA {
		r.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 50}}}}
	}
	b, _ := r.Pack()
	return b
}

// echo answers every IPv4 UDP packet with itself, or as a resolver where it
// is for one, from the address and port it was for. The header's checksum is over the same words in another order
// and stands; the UDP checksum is left out, as IPv4 allows.
func echo(sink *net.UDPConn) {
	buf := make([]byte, 65536)
	for {
		n, from, err := sink.ReadFromUDP(buf)
		if err != nil {
			return
		}
		p := buf[:n]
		if n < 28 || p[0]>>4 != 4 || p[9] != 17 {
			continue
		}
		h := int(p[0]&0x0f) * 4
		if n < h+8 {
			continue
		}
		if binary.BigEndian.Uint16(p[h+2:]) == 53 {
			p = append(p[:h+8], answer(p[h+8:])...)
			binary.BigEndian.PutUint16(p[2:], uint16(len(p)))
			binary.BigEndian.PutUint16(p[h+4:], uint16(len(p)-h))
			checksum.Header(p)
		}
		var src [4]byte
		copy(src[:], p[12:16])
		copy(p[12:16], p[16:20])
		copy(p[16:20], src[:])
		p[h], p[h+1], p[h+2], p[h+3] = p[h+2], p[h+3], p[h], p[h+1]
		p[h+6], p[h+7] = 0, 0
		_, _ = sink.WriteToUDP(p, from)
	}
}

// ownAddress is an address of this host that is not its loopback.
func ownAddress() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String(), nil
		}
	}
	return "", fmt.Errorf("this host has no address but its loopback")
}
