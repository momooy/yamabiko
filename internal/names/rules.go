// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"iter"
	"math"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/countries"
)

// Verdict is what a rule says of a name.
type Verdict uint8

const (
	None   Verdict = iota // no rule names it
	Direct                // resolved outside the tunnel, and reached outside it
	Proxy                 // resolved and reached through the tunnel
	Block                 // does not exist
)

func (v Verdict) String() string {
	switch v {
	case Direct:
		return "direct"
	case Proxy:
		return "proxy"
	case Block:
		return "block"
	}
	return ""
}

// ParseVerdict reads a rule's last field.
func ParseVerdict(s string) (Verdict, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "direct":
		return Direct, true
	case "proxy":
		return Proxy, true
	case "block", "reject":
		return Block, true
	}
	return None, false
}

// Rule is one line that decided a name, kept to say so afterwards.
type Rule struct {
	Verdict Verdict
	Text    string // the rule as written, or the list and the entry in it
	// Lane is the lane a name ruled into the tunnel goes by, when the rule
	// names one ("suffix,example.com,work"): the exit that lane is set to
	// carries it. Empty, the name goes by the exit in use.
	Lane string
	at   int // which of the lines it is
}

// Rules are the lines of route.rules that say where a connection goes by where it is to: by its
// name, or by the network that its address is in. Their arbiter is how closely they name it, whatever
// order they are written in: a rule for the name itself, then the rule for the longest suffix of it,
// then the first keyword it contains or pattern it fits; then the narrowest network, and a country
// last. Between a rule written out and an entry of a list for the same, the rule written out wins.
//
// The other lines, about who connects and to which port, are not read here, but which of them comes
// before these is known (Look): it is for each connection to say, and not for its name, where it goes
// then.
type Rules struct {
	Categories string   // where the file is that geosite rules are of: an https address, or a file
	Home       string   // the home country's code (route.domestic)
	Absent     []string // the rules about a category that the file has not: they have no names

	line     int             // how many there are so far
	looks    []int           // and which of those Look was told of
	lanes    map[string]bool // the lanes a rule may name
	exact    map[string]*Rule
	suffix   map[string]*Rule // those written out; the lists' are in listed
	keywords []keywordRule
	listed   listed
	count    int
	direct   int       // how many of them say direct
	sum      hash.Hash // of every rule added and every list entry read, in order
	lists    []ListUse
	// The IPv4 networks, each with its rule's place in netRules, by how many bits long
	// they are and by their address: the narrowest that holds an address is found
	// by asking for each length in turn.
	nets      [33]map[uint32]uint16
	netRules  []*Rule
	nets6     []netRule // those of IPv6, the narrowest first
	countries []countryRule
	home      *Rule // that of the home country, if a line has it
}

type netRule struct {
	net  netip.Prefix
	rule *Rule
}

type countryRule struct {
	code string
	nets *Set
	rule *Rule
}

// Look says that the next line, text, is about something else.
func (r *Rules) Look(text string) (line int) {
	fmt.Fprintf(r.sum, "%s\n", text)
	r.line++
	r.looks = append(r.looks, r.line)
	return r.line
}

// ListUse is one list a rule named.
type ListUse struct {
	Value    string // as the rule writes it: a file, or an https address
	Path     string // the file read: for an address, the copy kept of it
	Remote   bool
	Missing  bool   // an address with no copy yet: the rule has no names until it is fetched
	Category string // of a file of categories (geosite.go), the one that the rule is about
	Rule     Rule   // what it says of the list, for its networks as for its names
}

func (u *ListUse) read() (List, error) {
	if u.Category != "" {
		return ReadCategory(u.Path, u.Category)
	}
	return ReadList(u.Path)
}

// Lists are the lists the rules named, in the order of their rules.
func (r *Rules) Lists() []ListUse { return r.lists }

type keywordRule struct {
	word string         // a name has it in it,
	re   *regexp.Regexp // or with this fits it
	rule *Rule
}

func (k *keywordRule) of(name string) bool {
	if k.re != nil {
		return k.re.MatchString(name)
	}
	return strings.Contains(name, k.word)
}

// NewRules returns an empty set: no name has a verdict. lanes are the lanes
// its rules may name in place of a verdict.
func NewRules(lanes ...string) *Rules {
	r := &Rules{Categories: Categories, lanes: map[string]bool{}, exact: map[string]*Rule{}, suffix: map[string]*Rule{}, sum: sha256.New()}
	for _, l := range lanes {
		r.lanes[strings.ToLower(strings.TrimSpace(l))] = true
	}
	return r
}

// LaneName reads the name of a lane as a config writes it: lower-cased, made
// of letters of any script, digits, '-' and '_', and none of the words a rule's
// last field already means.
func LaneName(s string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(s))
	if name == "" || utf8.RuneCountInString(name) > 32 {
		return "", fmt.Errorf("a lane's name is 1 to 32 characters, got %q", s)
	}
	if !conf.ValidName(name) {
		return "", fmt.Errorf("a lane's name is made of letters, digits, '-' and '_', got %q", s)
	}
	switch name {
	case "direct", "proxy", "block", "reject", "smart", "ask":
		return "", fmt.Errorf("%q is what a rule already says, and cannot name a lane", name)
	}
	return name, nil
}

// way reads a rule's last field: a verdict, or one of the lanes, which is the
// tunnel by that lane's exit.
func (r *Rules) way(s string) (Verdict, string, error) {
	if v, ok := ParseVerdict(s); ok {
		return v, "", nil
	}
	lane := strings.ToLower(strings.TrimSpace(s))
	if r.lanes[lane] {
		return Proxy, lane, nil
	}
	if len(r.lanes) == 0 {
		return None, "", fmt.Errorf("a name is direct, proxy or block, not %q", strings.TrimSpace(s))
	}
	return None, "", fmt.Errorf("a name is direct, proxy, block or a lane of [lanes], not %q", strings.TrimSpace(s))
}

// Len is how many names, suffixes and keywords have a rule.
func (r *Rules) Len() int {
	if r == nil {
		return 0
	}
	return r.count
}

// cleanName lower-cases a name and strips the dots and wildcard marks lists
// write around one ("*.example.com", "+.example.com", ".example.com").
func cleanName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimPrefix(s, "+")
	return strings.Trim(s, ".")
}

func validName(s string) bool {
	if s == "" || len(s) > maxNameLen {
		return false
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, c := range []byte(label) {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// Reads says whether Add reads a line of route.rules with this for its first field.
func Reads(kind string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	return IsNet(kind) || slices.Contains([]string{"domain", "full", "suffix", "domain-suffix", "keyword", "domain-keyword", "list", "geosite", "country"}, kind)
}

// IsNet says whether one with this is about a network.
func IsNet(kind string) bool {
	return slices.Contains([]string{"cidr", "ip-cidr", "ip"}, strings.ToLower(strings.TrimSpace(kind)))
}

// Add reads one rule, "kind,value,verdict":
//
//	domain,www.example.com,direct    the name itself
//	suffix,example.com,proxy         the name and everything under it
//	keyword,tracker,block            any name with the word in it
//	list,names.txt,direct            every name in a file, each as a suffix
//	list,https://example.org/a.txt,block    the same, of the copy kept of an address
//	geosite,netflix,proxy            a category of the file at r.Categories (geosite.go)
//	cidr,203.0.113.0/24,direct       the addresses in a network
//	country,jp,proxy                 the networks that are registered in a country
//	suffix,example.org,work          through the tunnel, by the lane "work"
//
// A list's path is taken from dir when it is not absolute; the copy of an
// address is under dir/fetched, and who keeps it fresh is the caller's affair.
func (r *Rules) Add(line, dir string) error { return r.add(line, dir, true) }

// Check is Add of a line whose list is not read: it has no names here.
func (r *Rules) Check(line, dir string) error { return r.add(line, dir, false) }

func (r *Rules) add(line, dir string, read bool) error {
	parts := strings.SplitN(line, ",", 3)
	if len(parts) != 3 {
		return fmt.Errorf("rule %q must be kind,value,verdict", line)
	}
	kind := strings.ToLower(strings.TrimSpace(parts[0]))
	value := strings.TrimSpace(parts[1])
	verdict, lane, err := r.way(parts[2])
	if err != nil {
		return fmt.Errorf("rule %q: %v", line, err)
	}
	text := kind + "," + value + "," + cmp.Or(lane, verdict.String())
	fmt.Fprintf(r.sum, "%s\n", text)
	r.line++
	rule := &Rule{verdict, text, lane, r.line}
	switch kind {
	case "domain", "full":
		name := cleanName(value)
		if !validName(name) {
			return fmt.Errorf("rule %q: %q is not a domain name", line, value)
		}
		r.counted(r.exact[name], rule)
		r.exact[name] = rule
	case "suffix", "domain-suffix":
		name := cleanName(value)
		if !validName(name) {
			return fmt.Errorf("rule %q: %q is not a domain name", line, value)
		}
		old := r.suffix[name]
		if of, ok := r.listed.find(name); ok && old == nil {
			old = &r.lists[of].Rule
		}
		r.counted(old, rule)
		r.suffix[name] = rule
	case "keyword", "domain-keyword":
		word := strings.ToLower(value)
		if word == "" || strings.ContainsAny(word, " \t") {
			return fmt.Errorf("rule %q: a keyword is a run of characters without spaces", line)
		}
		r.keyword(keywordRule{word: word, rule: rule})
	case "cidr", "ip-cidr", "ip":
		net, err := netip.ParsePrefix(value)
		if err != nil {
			return fmt.Errorf("rule %q: %q is not a network, as 203.0.113.0/24 is", line, value)
		}
		if net = net.Masked(); net.Addr().Is4() {
			r.net(net, r.netRule(rule))
			break
		}
		at := sort.Search(len(r.nets6), func(i int) bool { return r.nets6[i].net.Bits() < net.Bits() })
		r.nets6 = slices.Insert(r.nets6, at, netRule{net, rule})
		r.count++
	case "country":
		code := strings.ToLower(value)
		if !countries.Has(code) {
			return fmt.Errorf("rule %q: there is no country %q; one is two letters, as jp is", line, value)
		}
		nets, err := NewSet(countries.CIDRs(code))
		if err != nil {
			return err
		}
		if r.countries = append(r.countries, countryRule{code, nets, rule}); code == r.Home && r.home == nil {
			r.home = rule
		}
		r.count++
	case "list", "geosite":
		if value == "" && !read {
			return fmt.Errorf("rule %q names no list", line)
		}
		use, err := r.listUse(kind, value, dir)
		if err != nil {
			return fmt.Errorf("rule %q: %w", line, err)
		} else if !read {
			return nil
		}
		list, err := use.read()
		if use.Remote && errors.Is(err, fs.ErrNotExist) {
			use.Missing, err = true, nil
		} else if errors.Is(err, errNoCategory) { // it may have had one until it was fetched again
			r.Absent, err = append(r.Absent, text), nil
		}
		if err != nil {
			return fmt.Errorf("rule %q: %w", line, err)
		}
		of := uint16(len(r.lists))
		if int(of) != len(r.lists) {
			return fmt.Errorf("rule %q: more than %d lists", line, len(r.lists))
		}
		use.Rule = *rule
		r.lists = append(r.lists, use)
		var nets uint16
		if len(list.Nets) > 0 {
			nets = r.netRule(rule)
		}
		var entry []byte
		note := func(mark, what string) {
			entry = append(append(append(entry[:0], mark...), what...), '\n')
			r.sum.Write(entry)
		}
		for _, n := range list.Nets { // of two lists with a network, the later has it
			note("\t", n.String())
			r.net(n, nets)
		}
		for _, name := range list.Names {
			note("\t", name)
			if r.suffix[name] != nil {
				continue // a list does not overrule a rule written out
			}
			var old *Rule
			if was, ok := r.listed.put(name, of); ok {
				old = &r.lists[was].Rule
			}
			r.counted(old, &use.Rule)
		}
		for _, word := range list.Keywords {
			note("\t~", word)
			r.keyword(keywordRule{word: strings.Clone(word), rule: use.Rule.of(word)}) // the rest of the list is not kept with it
		}
		for _, re := range list.Patterns {
			note("\t/", re.String())
			r.keyword(keywordRule{re: re, rule: use.Rule.of(re.String())})
		}
	default:
		return fmt.Errorf("rule %q has no such kind %q", line, parts[0])
	}
	return nil
}

// of is a list's rule for one entry of it.
func (r *Rule) of(entry string) *Rule {
	return &Rule{r.Verdict, r.Text + " (" + entry + ")", r.Lane, r.at}
}

func (r *Rules) netRule(rule *Rule) (of uint16) {
	r.netRules = append(r.netRules, rule)
	return uint16(len(r.netRules) - 1)
}

// net has the IPv4 network n go by rule: a list's, or one written out, of which the first counts.
func (r *Rules) net(n netip.Prefix, rule uint16) {
	if r.nets[n.Bits()] == nil {
		r.nets[n.Bits()] = map[uint32]uint16{}
	}
	m, key := r.nets[n.Bits()], netKey(n.Addr())
	if was, there := m[key]; !there {
		r.count++
	} else if !strings.HasPrefix(r.netRules[was].Text, "list,") {
		return
	}
	m[key] = rule
}

func netKey(a netip.Addr) uint32 {
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// ofNet are the rules of the networks that hold addr, the narrowest first.
func (r *Rules) ofNet(addr netip.Addr) iter.Seq[*Rule] {
	return func(yield func(*Rule) bool) {
		if r == nil || !addr.IsValid() {
			return
		}
		if addr = addr.Unmap(); !addr.Is4() {
			for _, n := range r.nets6 {
				if n.net.Contains(addr) && !yield(n.rule) {
					return
				}
			}
			return
		}
		key := netKey(addr)
		for bits := 32; bits >= 0; bits-- {
			if m := r.nets[bits]; m != nil {
				if of, ok := m[key&^(1<<(32-bits)-1)]; ok && !yield(r.netRules[of]) {
					return
				}
			}
		}
		for _, c := range r.countries {
			if c.nets.Contains(addr) && !yield(c.rule) {
				return
			}
		}
	}
}

// About says whether one of the rules is about a name or an address. known is false where that is for the address to
// say, and it is not known yet.
func (r *Rules) About(name string, addr netip.Addr) (is, known bool) {
	rule, _ := r.Closest(name, addr, false)
	return rule != nil, rule != nil || addr.IsValid() || !r.HasNets()
}

// HasNets says whether one is about a network.
func (r *Rules) HasNets() bool { return len(r.netRules)+len(r.nets6)+len(r.countries) > 0 }

// Net is the rule of the narrowest network that holds addr; nil: none does.
func (r *Rules) Net(addr netip.Addr) *Rule {
	for rule := range r.ofNet(addr) {
		return rule
	}
	return nil
}

// Closest is the rule that has a connection to name at addr, of what is known of those, and the line of
// the first that fits it. home says that the name was sorted as one of the home country's.
func (r *Rules) Closest(name string, addr netip.Addr, home bool) (rule *Rule, first int) {
	if first = math.MaxInt; r == nil {
		return nil, first
	}
	for _, those := range []iter.Seq[*Rule]{r.ofName(name), r.ofNet(addr)} {
		for one := range those {
			if rule == nil {
				rule = one
			}
			if first = min(first, one.at); len(r.looks) == 0 {
				return rule, first
			}
		}
	}
	if rule == nil && home && r.home != nil {
		return r.home, r.home.at
	}
	return rule, first
}

// Open says that where a connection to name goes is for each to say, for a line about something else
// comes before those that name it. What is the home country's goes direct before any of them has a say,
// unless a line is about that country.
func (r *Rules) Open(name string, home bool) bool {
	if r == nil || len(r.looks) == 0 {
		return false
	}
	rule, first := r.Closest(name, netip.Addr{}, home)
	return r.looks[0] < first && (rule != nil || !home)
}

// out says whether a network of rule's is routed outside the tunnel.
func (r *Rules) out(rule *Rule) bool {
	return rule.Verdict == Direct && (len(r.looks) == 0 || rule.at < r.looks[0])
}

// Networks are those the rules have by where a route has to send them for
// their rule to see them: outside the tunnel those that go direct, into it
// the rest -- by a lane, by the exit in use, or to be refused there -- and
// those that are for each connection to say.
func (r *Rules) Networks() (outside, inside []netip.Prefix) {
	if r == nil {
		return nil, nil
	}
	for bits, m := range r.nets {
		for key, of := range m {
			p := netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(key >> 24), byte(key >> 16), byte(key >> 8), byte(key)}), bits)
			if r.out(r.netRules[of]) {
				outside = append(outside, p)
			} else {
				inside = append(inside, p)
			}
		}
	}
	for _, c := range r.countries { // what is of no country that goes direct is inside anyway
		if r.out(c.rule) && c.code != r.Home {
			for _, n := range countries.CIDRs(c.code) {
				outside = append(outside, netip.MustParsePrefix(n))
			}
		}
	}
	return outside, inside
}

func (r *Rules) keyword(k keywordRule) {
	r.keywords = append(r.keywords, k)
	r.count++
	if k.rule.Verdict == Direct {
		r.direct++
	}
}

// listUse is where the list that a rule of this kind names is read from.
func (r *Rules) listUse(kind, value, dir string) (use ListUse, err error) {
	if kind != "geosite" {
		return listAt(value, dir)
	}
	if value == "" || strings.ContainsAny(value, " \t") {
		return use, fmt.Errorf("a category is one word, netflix say")
	}
	use, err = listAt(r.Categories, dir)
	use.Category = value
	return use, err
}

// listAt is the list at value. An address is https: a list fetched in the clear is
// one anybody on the way can rewrite.
func listAt(value, dir string) (ListUse, error) {
	u, err := url.Parse(value)
	switch {
	case err == nil && u.Scheme == "https" && u.Host != "":
		sum := sha256.Sum256([]byte(value))
		base := strings.Map(func(c rune) rune {
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_' {
				return c
			}
			return -1
		}, path.Base(u.Path))
		return ListUse{Value: value, Path: filepath.Join(dir, "fetched", fmt.Sprintf("%.40s-%x", base, sum[:4])), Remote: true}, nil
	case strings.Contains(value, "://"):
		return ListUse{}, fmt.Errorf("a list at an address is fetched over https, not as %q", value)
	case filepath.IsAbs(value):
		return ListUse{Value: value, Path: value}, nil
	}
	return ListUse{Value: value, Path: filepath.Join(dir, value)}, nil
}

// ListsIn are the lists that lines of rules name, none of them read.
func (r *Rules) ListsIn(lines []string, dir string) (out []ListUse, err error) {
	for _, line := range lines {
		parts := strings.SplitN(line, ",", 3)
		kind := strings.ToLower(strings.TrimSpace(parts[0]))
		if len(parts) != 3 || kind != "list" && kind != "geosite" {
			continue
		}
		use, err := r.listUse(kind, strings.TrimSpace(parts[1]), dir)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", line, err)
		}
		if use.Remote {
			_, err := os.Stat(use.Path)
			use.Missing = errors.Is(err, fs.ErrNotExist)
		}
		out = append(out, use)
	}
	return out, nil
}

// Same reports whether r and o are the same rules, read the same way: the
// same lines in the same order, and lists of the same names.
func (r *Rules) Same(o *Rules) bool {
	if r == nil || o == nil {
		return r == o
	}
	return string(r.sum.Sum(nil)) == string(o.sum.Sum(nil))
}

// counted has rule be there for a name of which old was said, if anything.
func (r *Rules) counted(old, rule *Rule) {
	if old == nil {
		r.count++
	} else if old.Verdict == Direct {
		r.direct--
	}
	if rule.Verdict == Direct {
		r.direct++
	}
}

// Match returns the verdict on name and the rule that gave it, or None.
func (r *Rules) Match(name string) (Verdict, *Rule) {
	for rule := range r.ofName(name) {
		return rule.Verdict, rule
	}
	return None, nil
}

// ofName are the rules that have name, the closest first.
func (r *Rules) ofName(name string) iter.Seq[*Rule] {
	return func(yield func(*Rule) bool) {
		if r == nil || r.count == 0 || name == "" {
			return
		}
		name = strings.Trim(strings.ToLower(name), ".")
		if rule := r.exact[name]; rule != nil && !yield(rule) {
			return
		}
		for rest := name; rest != ""; {
			if rule := r.suffix[rest]; rule != nil {
				if !yield(rule) {
					return
				}
			} else if of, ok := r.listed.find(rest); ok && !yield(r.lists[of].Rule.of(rest)) {
				return
			}
			i := strings.IndexByte(rest, '.')
			if i < 0 {
				break
			}
			rest = rest[i+1:]
		}
		for _, k := range r.keywords {
			if k.of(name) && !yield(k.rule) {
				return
			}
		}
	}
}

// listNet reads an IPv4 network or address ('a'), or one of IPv6 ('s'): the
// tunnel's routes are IPv4.
func listNet(s string) (string, byte) {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return "", 0
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	if !p.Addr().Is4() {
		return "", 's'
	}
	return p.Masked().String(), 'a'
}

// maxListEntries bounds one list file.
const maxListEntries = 1 << 20

// List is what a list file holds for the rules.
type List struct {
	Names    []string // each a suffix
	Keywords []string
	Patterns []*regexp.Regexp
	Nets     []netip.Prefix // IPv4 networks and addresses: not names, and the caller's to route
	Skipped  int            // lines that are rules of another kind: about programs, IPv6, network numbers
}

func (l *List) entries() int { return len(l.Names) + len(l.Keywords) + len(l.Patterns) + len(l.Nets) }

// ReadList reads a file of domain names; see ParseList.
func ReadList(path string) (List, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return List{}, err
	}
	return ParseList(path, data)
}

// ParseList reads domain names, one to a line, in any of the forms such lists
// are published in:
//
//	example.com          .example.com        *.example.com      +.example.com
//	DOMAIN-SUFFIX,example.com               DOMAIN,example.com
//	DOMAIN-KEYWORD,tracker                  (a keyword, not a name)
//	DOMAIN-REGEX,^ads\d+\.                  (a pattern)
//	server=/example.com/114.114.114.114     (a dnsmasq configuration)
//	  - '+.example.com'                     (a YAML list)
//
// Blank lines, comments (#, //, ;) and a "payload:" heading are skipped. An
// IPv4 network or address (IP-CIDR, or bare) is kept apart in Nets. A line
// that is a rule of another kind (IP-CIDR6, PROCESS-NAME, IP-ASN) is passed
// over and counted. A line that is none of these fails the whole list: one
// half read would send the names it lost the wrong way without a word. from
// is said in the errors.
func ParseList(from string, data []byte) (List, error) {
	var out List
	n := 0
	for line := range strings.SplitSeq(string(data), "\n") { // the names are parts of that one string
		n++
		line = strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || line == "payload:" {
			continue
		}
		entry, kind := listEntry(line)
		switch kind {
		case 'n':
			out.Names = append(out.Names, entry)
		case 'k':
			out.Keywords = append(out.Keywords, entry)
		case 'r':
			re, err := regexp.Compile(entry)
			if err != nil {
				out.Skipped++ // one that looks ahead, say, which Go has not
				continue
			}
			out.Patterns = append(out.Patterns, re)
		case 'a':
			out.Nets = append(out.Nets, netip.MustParsePrefix(entry))
		case 's':
			out.Skipped++
		default:
			return List{}, fmt.Errorf("%s line %d: %q is not a domain name or a network in any form a list is written in", from, n, line)
		}
		if out.entries() > maxListEntries {
			return List{}, fmt.Errorf("%s holds more than %d entries", from, maxListEntries)
		}
	}
	if out.entries() == 0 {
		return List{}, fmt.Errorf("%s names no domain and no network", from)
	}
	return out, nil
}

// listEntry reads one line of a list: a name ('n'), a keyword ('k'), a pattern ('r'), an IPv4
// network ('a', as a prefix), a rule of another kind to pass over ('s'), or
// nothing a list holds (0).
func listEntry(line string) (string, byte) {
	if i := strings.Index(line, " #"); i >= 0 { // a comment after the entry
		line = strings.TrimSpace(line[:i])
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "- ")) // a YAML list item
	line = strings.Trim(line, `'"`)
	if rest, ok := strings.CutPrefix(line, "server=/"); ok { // dnsmasq
		name, _, found := strings.Cut(rest, "/")
		if !found {
			return "", 0
		}
		line = name
	} else if kind, rest, found := strings.Cut(line, ","); found {
		if strings.EqualFold(strings.TrimSpace(kind), "DOMAIN-REGEX") {
			return strings.TrimSpace(rest), 'r' // a comma may be of it
		}
		value, _, _ := strings.Cut(rest, ",") // a policy may follow
		value = strings.TrimSpace(value)
		switch kind = strings.ToUpper(strings.TrimSpace(kind)); {
		case kind == "DOMAIN-SUFFIX" || kind == "DOMAIN":
			line = value
		case kind == "DOMAIN-KEYWORD":
			word := strings.ToLower(value)
			if word == "" || strings.ContainsAny(word, " \t") {
				return "", 0
			}
			return word, 'k'
		case kind == "IP-CIDR":
			return listNet(value)
		case kind != "" && strings.Trim(kind, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") == "":
			return "", 's'
		default:
			return "", 0
		}
	} else if net, kind := listNet(line); kind != 0 {
		return net, kind
	}
	if name := cleanName(line); validName(name) {
		return name, 'n'
	}
	return "", 0
}
