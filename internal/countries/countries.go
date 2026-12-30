// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package countries holds the IPv4 networks registered to each country, as the
// five regional registries' delegation tables have them: what yamabiko keeps
// outside the tunnel for the country route.domestic names. A registration says
// who holds a network, not where its hosts are. Refresh the table with
// `go run ./cmd/gencountries` and rebuild.
package countries

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// networks.gz, unpacked: for each country, in order of code,
//
//	code [2] | sample u32 | n u32 | n × (address u32 | bits u8)
//
//go:embed networks.gz
var packed []byte

type country struct {
	sample uint32 // a /24 of a large network there, 0 for none
	nets   []byte // n × 5 bytes
}

var table = sync.OnceValue(func() map[string]country {
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		panic("countries: " + err.Error())
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		panic("countries: " + err.Error())
	}
	t := make(map[string]country)
	for len(b) >= 10 {
		n := int(binary.BigEndian.Uint32(b[6:10]))
		t[strings.ToLower(string(b[:2]))] = country{binary.BigEndian.Uint32(b[2:6]), b[10 : 10+5*n]}
		b = b[10+5*n:]
	}
	return t
})

func code(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Has says whether the table has networks for the country code ("cn", "jp").
func Has(cc string) bool { _, ok := table()[code(cc)]; return ok }

// Codes is every country code in the table, sorted.
func Codes() []string {
	out := make([]string, 0, len(table()))
	for c := range table() {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// CIDRs is the country's networks, in order of address.
func CIDRs(cc string) []string {
	b := table()[code(cc)].nets
	out := make([]string, 0, len(b)/5)
	for ; len(b) >= 5; b = b[5:] {
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte(b[:4])), int(b[4])).String())
	}
	return out
}

// Sample is a /24 inside a large network of the country's that was registered
// since 2000, when the large ones went to carriers: a network to name where a
// question is to be answered as for a client there.
func Sample(cc string) (netip.Prefix, bool) {
	c, ok := table()[code(cc)]
	if !ok || c.sample == 0 {
		return netip.Prefix{}, false
	}
	var a [4]byte
	binary.BigEndian.PutUint32(a[:], c.sample)
	return netip.PrefixFrom(netip.AddrFrom4(a), 24), true
}

type network struct {
	lo   uint32
	bits uint8
	code [2]byte
}

// all is every network, in order of address, with its country.
var all = sync.OnceValue(func() (out []network) {
	for code, c := range table() {
		for b := c.nets; len(b) >= 5; b = b[5:] {
			out = append(out, network{binary.BigEndian.Uint32(b), b[4], [2]byte{code[0], code[1]}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].lo < out[j].lo })
	return out
})

// Of is the code of the country that a's network is registered in, "" for none.
func Of(a netip.Addr) string {
	if a = a.Unmap(); !a.Is4() {
		return ""
	}
	b := a.As4()
	v, nets := binary.BigEndian.Uint32(b[:]), all()
	i := sort.Search(len(nets), func(i int) bool { return nets[i].lo > v }) - 1
	if i < 0 || v-nets[i].lo > 1<<(32-nets[i].bits)-1 {
		return ""
	}
	return string(nets[i].code[:])
}
